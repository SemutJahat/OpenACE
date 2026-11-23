// Command openace orchestrates CLI AI agents.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"openace/internal/agentcli"
	"openace/internal/catalog"
	"openace/internal/home"
	"openace/internal/hookcli"
	"openace/internal/mdseed"
	"openace/internal/pipeline"
	"openace/internal/render"
	"openace/internal/secrets"
	"openace/internal/server"
	"openace/internal/session"
	"openace/internal/skills"
	"openace/internal/store"
	"openace/internal/tools/fetch"
	"openace/internal/tools/image"
	"openace/internal/tools/stt"
	"openace/internal/tools/youtube"
	"openace/web"
)

// defaultAddr is where `openace serve` listens unless --addr says otherwise.
const defaultAddr = "127.0.0.1:7878"

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch args[0] {
	case "version":
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		fmt.Fprintln(stdout, "openace dev")
		return 0
	case "serve":
		addr := fs.String("addr", defaultAddr, "alamat listen (hanya loopback)")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if err := checkLoopbackAddr(*addr); err != nil {
			fmt.Fprintf(stderr, "openace serve: %v\n", err)
			return 2
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := serve(ctx, *addr, stderr); err != nil {
			fmt.Fprintf(stderr, "openace serve: %v\n", err)
			return 1
		}
		return 0
	case "hook":
		// Agents' hooks run this: it takes its own flags, ignores others
		// and always succeeds.
		return hookcli.Run(args[1:], os.Getenv, os.Stdin, stdout)
	case "report", "ask", "artifact", "task", "skill", "tts", "image", "asset", "render", "fetch", "transcribe", "export", "frames", "copywriting", "visual", "plan", "say", "director":
		// Agent commands: unlike hooks they report failures.
		return agentcli.Run(args[0], args[1:], os.Getenv, stdout, stderr)
	default:
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: openace <serve|hook|version|report|ask|artifact|task|skill|tts|image|asset|render|fetch|transcribe|export|frames|copywriting|visual|plan|say|director> [flags]")
}

// checkLoopbackAddr accepts only host:port with host 127.0.0.1, ::1 or
// localhost: the server drives local shells and must not face the network.
func checkLoopbackAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("--addr %q tidak valid, pakai bentuk host:port (contoh 127.0.0.1:7878)", addr)
	}
	switch strings.ToLower(host) {
	case "127.0.0.1", "::1", "localhost":
		return nil
	}
	return fmt.Errorf("--addr %q ditolak: hanya alamat loopback (127.0.0.1, ::1, localhost) yang diizinkan", addr)
}

// listenSocket listens on the Unix socket sock (mode 0600), replacing a
// socket left by an earlier server. The returned remove deletes sock only
// while it is still this listener's file: an older server that is still
// shutting down when a newer one starts must not delete the newer socket, or
// the newer server's agents could no longer reach it.
func listenSocket(sock string) (net.Listener, func(), error) {
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return nil, nil, err
	}
	// Close would unlink sock by path, whoever owns it by then.
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	own, err := os.Lstat(sock)
	if err == nil {
		err = os.Chmod(sock, 0o600)
	}
	if err != nil {
		ln.Close()
		_ = os.Remove(sock)
		return nil, nil, err
	}
	remove := func() {
		if cur, err := os.Lstat(sock); err == nil && os.SameFile(own, cur) {
			_ = os.Remove(sock)
		}
	}
	return ln, remove, nil
}

// serve runs the server until ctx ends, then ends every session.
func serve(ctx context.Context, addr string, stderr io.Writer) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()

	if err := os.MkdirAll(home.Dir(), 0o700); err != nil {
		return err
	}
	sock := home.SocketPath()
	if c, err := net.DialTimeout("unix", sock, time.Second); err == nil {
		c.Close()
		return fmt.Errorf("server lain sudah berjalan (%s)", sock)
	}
	st, err := store.Open(home.DBPath())
	if err != nil {
		return err
	}
	defer st.Close()
	if _, err := st.MarkOrphansExited(ctx); err != nil {
		return err
	}
	if err := st.SeedImageEngines(ctx, image.Builtins()); err != nil {
		return err
	}
	if err := image.UpgradeBuiltins(ctx, st); err != nil {
		return err
	}
	bin, err := os.Executable()
	if err != nil {
		return err
	}

	box, err := secrets.Open(home.Dir())
	if err != nil {
		return err
	}
	// Built-in skills, roles and teams are added when missing; the owner's
	// edits are never overwritten. Built-in roles the owner never edited are
	// upgraded to their current version.
	sk, err := skills.Open(filepath.Join(home.Dir(), "skills"))
	if err != nil {
		return err
	}
	lib := catalog.NewLibrary(st, server.SkillExists(sk))
	if err := lib.Seed(ctx); err != nil {
		return err
	}
	// Built-in visual styles are added once; a failure is reported, not fatal.
	if _, err := mdseed.SeedVisual(ctx, st, filepath.Join(home.Dir(), "masterdata")); err != nil {
		fmt.Fprintf(stderr, "openace: gaya visual bawaan: %v\n", err)
	}
	if _, err := mdseed.UpgradeVisual(ctx, st); err != nil {
		fmt.Fprintf(stderr, "openace: pembaruan gaya visual bawaan: %v\n", err)
	}
	if err := lib.UpgradeBuiltinRoles(ctx); err != nil {
		return err
	}
	if err := lib.UpgradeBuiltinTeams(ctx); err != nil {
		return err
	}
	// Old Clone & Reproduce productions go first (rows, then folders), so
	// RetireBuiltins can drop the cloner role. A failure is only logged.
	cleanupCloneProductions(ctx, st, filepath.Join(home.Dir(), "productions"), stderr)
	if err := lib.RetireBuiltins(ctx); err != nil {
		return err
	}
	var srv *server.Server
	mgr := session.NewManager(func(s *session.Session) { srv.SessionChanged(s) })
	mgr.Socket = sock
	mgr.LogDir = filepath.Join(home.Dir(), "logs")
	// Productions live in <home>/productions; the server resolves it.
	engine := &pipeline.Engine{Store: st, Library: lib, SkillInfo: server.SkillInfo(sk), MaxParallel: 3}
	// The shared Remotion template is refreshed when OpenACE's copy changed;
	// rendering then waits for the owner's setup. A failure here only makes
	// render refuse until it is fixed: productions are still created, their
	// remotion/ folder is filled before each render.
	rm := &render.Manager{Home: home.Dir()}
	if err := rm.Install(); err != nil {
		fmt.Fprintf(stderr, "openace: template Remotion: %v\n", err)
	}
	// The video download (fetch) finds yt-dlp (managed in <home>/bin first) and
	// ffmpeg; the managed yt-dlp is installed only when the owner asks.
	// Reference videos wait in <home>/uploads until a production takes them.
	srv = server.New(server.Config{Store: st, Sessions: mgr, Bin: bin, Web: web.Dist, Pipeline: engine, Secrets: box,
		Library: lib, Skills: sk, AssetsRoot: filepath.Join(home.Dir(), "assets"), Render: rm,
		Fetch: &fetch.Tools{Home: home.Dir()}, Installer: &fetch.Installer{Home: home.Dir()}, STT: &stt.Client{},
		UploadsRoot: filepath.Join(home.Dir(), "uploads"), MasterDataRoot: filepath.Join(home.Dir(), "masterdata"), PersonasRoot: filepath.Join(home.Dir(), "personas"), YouTube: &youtube.Client{EP: youtube.Google}})
	defer srv.Close()

	hookLn, removeSock, err := listenSocket(sock)
	if err != nil {
		return err
	}
	defer removeSock()
	defer hookLn.Close()
	go func() {
		if err := srv.ServeHooks(hookLn); err != nil {
			fmt.Fprintf(stderr, "openace: socket hook: %v\n", err)
		}
	}()
	// Once agents can reach the socket: recover what the last run left,
	// start queued tasks, and check turns every few seconds.
	stopPipeline := srv.StartPipeline(ctx)
	defer stopPipeline()

	httpLn, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	httpSrv := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	served := make(chan error, 1)
	go func() { served <- httpSrv.Serve(httpLn) }()
	fmt.Fprintf(stderr, "openace: http://%s\n", addr)

	select {
	case <-ctx.Done():
		err = nil
	case err = <-served:
	}
	stop()
	// First nothing new comes in: agents' reports and the owner's requests
	// could otherwise start a task session that CloseAll never sees. (A
	// request already in flight on the socket may still call the pipeline;
	// once srv.Close ran, the server starts no more task sessions.)
	_ = hookLn.Close()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	// Tasks whose sessions end now are left to Recover at the next start,
	// rather than failed for exiting without a report.
	stopPipeline()
	srv.Close()
	mgr.CloseAll()
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}

// cloneTemplate is the retired Clone & Reproduce team whose productions are
// deleted at startup.
const cloneTemplate = "clone-reproduce"

// cleanupKey is the settings key that marks the one-time cleanup as done.
const cleanupKey = "cleanup.clone-reproduce"

// cleanupStore is what cleanupCloneProductions needs from the store.
type cleanupStore interface {
	GetSetting(ctx context.Context, key string) (string, error)
	PutSetting(ctx context.Context, key, value string) error
	GetTeam(ctx context.Context, id string) (store.Doc, error)
	DeleteProductionsByTemplate(ctx context.Context, templateID string) ([]string, error)
	ListProductions(ctx context.Context) ([]store.Production, error)
}

// cleanupCloneProductions deletes, once, every Clone & Reproduce production
// from the store, then removes each folder that is a real folder directly
// inside root and that no surviving production uses. The settings key
// cleanupKey is set after the database delete succeeds; while it is set the
// cleanup does nothing. A stored custom team with the id clone-reproduce
// blocks the cleanup (its productions are the owner's), without setting the
// key. Failures are logged to stderr and never stop the server; a failed
// delete leaves the key unset so the next start tries again.
func cleanupCloneProductions(ctx context.Context, st cleanupStore, root string, stderr io.Writer) {
	done, err := st.GetSetting(ctx, cleanupKey)
	if err != nil {
		fmt.Fprintf(stderr, "openace: hapus produksi Clone & Reproduce lama gagal: %v\n", err)
		return
	}
	if done != "" {
		return
	}
	custom, err := customCloneTeam(ctx, st)
	if err != nil {
		fmt.Fprintf(stderr, "openace: hapus produksi Clone & Reproduce lama gagal: %v\n", err)
		return
	}
	if custom {
		fmt.Fprintf(stderr, "openace: produksi Clone & Reproduce lama tidak dihapus: ada team buatanmu dengan id %s\n", cloneTemplate)
		return
	}
	dirs, err := st.DeleteProductionsByTemplate(ctx, cloneTemplate)
	if err != nil {
		fmt.Fprintf(stderr, "openace: hapus produksi Clone & Reproduce lama gagal: %v\n", err)
		return
	}
	if err := st.PutSetting(ctx, cleanupKey, time.Now().UTC().Format(time.RFC3339)); err != nil {
		fmt.Fprintf(stderr, "openace: tanda pembersihan Clone & Reproduce gagal disimpan: %v\n", err)
	}
	if len(dirs) == 0 {
		return
	}
	fmt.Fprintf(stderr, "openace: %d produksi Clone & Reproduce lama dihapus\n", len(dirs))
	prods, err := st.ListProductions(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "openace: folder produksi Clone & Reproduce dilewati: daftar produksi tak terbaca: %v\n", err)
		return
	}
	keep := make([]string, 0, len(prods))
	for _, p := range prods {
		if p.Dir != "" {
			keep = append(keep, p.Dir)
		}
	}
	removeProductionDirs(root, dirs, keep, stderr)
}

// customCloneTeam reports whether a stored team with the id cloneTemplate
// is not a built-in.
func customCloneTeam(ctx context.Context, st cleanupStore) (bool, error) {
	d, err := st.GetTeam(ctx, cloneTemplate)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var t struct {
		Builtin bool `json:"builtin"`
	}
	if err := json.Unmarshal(d.Data, &t); err != nil {
		return false, err
	}
	return !t.Builtin, nil
}

// removeProductionDirs removes each dir that is a real folder (not a
// symlink) directly inside root and is neither a surviving production's dir
// (keep) nor a parent of one, and returns the removed paths. Every other dir
// is skipped and logged.
func removeProductionDirs(root string, dirs, keep []string, stderr io.Writer) []string {
	removed := []string{}
	realRoot, err := filepath.Abs(root)
	if err == nil {
		realRoot, err = filepath.EvalSymlinks(realRoot)
	}
	if err != nil {
		for _, d := range dirs {
			if d != "" {
				fmt.Fprintf(stderr, "openace: folder %s dilewati: folder produksi tidak terbaca: %v\n", d, err)
			}
		}
		return removed
	}
	realKeep := make([]string, 0, len(keep))
	for _, k := range keep {
		k = filepath.Clean(k)
		if r, err := filepath.EvalSymlinks(k); err == nil {
			k = r
		} else if r, err := filepath.EvalSymlinks(filepath.Dir(k)); err == nil {
			k = filepath.Join(r, filepath.Base(k)) // a missing dir: resolve its parent
		}
		realKeep = append(realKeep, k)
	}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		p, why := productionDirToRemove(realRoot, d, realKeep)
		if why != "" {
			fmt.Fprintf(stderr, "openace: folder %s dilewati: %s\n", d, why)
			continue
		}
		if err := os.RemoveAll(p); err != nil {
			fmt.Fprintf(stderr, "openace: folder %s gagal dihapus: %v\n", p, err)
			continue
		}
		fmt.Fprintf(stderr, "openace: folder %s dihapus\n", p)
		removed = append(removed, p)
	}
	return removed
}

// productionDirToRemove returns the path to remove for d, or why not.
// realRoot is absolute and resolved. d qualifies only as a real folder (not
// a symlink, after cleaning away a trailing / or /.) whose parent resolves
// to realRoot, as every production dir <root>/<id> does. The returned path
// is realRoot joined with d's last element, so it has no symlink in it.
func productionDirToRemove(realRoot, d string, keep []string) (string, string) {
	if !filepath.IsAbs(d) {
		return "", "bukan path absolut"
	}
	c := filepath.Clean(d)
	fi, err := os.Lstat(c)
	if err != nil {
		return "", "tidak ada atau tak terbaca"
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return "", "symlink"
	}
	if !fi.IsDir() {
		return "", "bukan folder"
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(c))
	if err != nil || parent != realRoot {
		return "", "bukan folder langsung di folder produksi"
	}
	base := filepath.Base(c)
	if base == "." || base == ".." || base == string(filepath.Separator) {
		return "", "bukan folder langsung di folder produksi"
	}
	p := filepath.Join(realRoot, base)
	for _, k := range keep {
		if k == p || strings.HasPrefix(k, p+string(filepath.Separator)) {
			return "", "masih dipakai produksi lain"
		}
	}
	return p, ""
}
