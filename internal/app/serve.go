package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"openace/internal/agbridge"
	"openace/internal/catalog"
	"openace/internal/gdrive"
	"openace/internal/home"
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
	"openace/internal/tools/nodeinst"
	"openace/internal/tools/stt"
	"openace/internal/tools/youtube"
	"openace/web"
)

// ErrHomeBusy is returned by Start when another server still answers on the
// socket in the OpenACE home.
var ErrHomeBusy = errors.New("another server is already running")

// Options says how Start serves. A non-nil Listener is used and Addr is
// ignored; Stderr receives the server's log lines (nil discards them).
// Desktop is the desktop app's side of the server; nil for `openace serve`.
type Options struct {
	Addr     string
	Listener net.Listener
	Stderr   io.Writer
	Desktop  server.Desktop
}

// Running is a started server.
type Running struct {
	url     string
	st      *store.Store
	mgr     *session.Manager
	srv     *server.Server
	httpSrv *http.Server
	hookLn  net.Listener
	bridge  *agbridge.Bridge // nil when the Antigravity bridge did not start
	cancel  context.CancelFunc

	removeSock   func()
	stopPipeline func()
	served       chan error // HTTP result, read once by watch
	done         chan error // see Done

	stopOnce sync.Once
	stopErr  error
}

// URL is the address of the web UI, for example http://127.0.0.1:7878/.
func (r *Running) URL() string { return r.url }

// Done is closed, or receives an error first, when HTTP stops by itself.
func (r *Running) Done() <-chan error { return r.done }

// Busy counts the running tasks plus the live sessions that belong to no
// task, so a task's own session is not counted twice.
func (r *Running) Busy() int { return r.srv.Busy(context.Background()) }

// Stop shuts the server down and ends every session. It is safe to call
// more than once; later calls return the first call's result.
func (r *Running) Stop() error {
	r.stopOnce.Do(func() {
		r.cancel()
		// First nothing new comes in: agents' reports and the owner's requests
		// could otherwise start a task session that CloseAll never sees. (A
		// request already in flight on the socket may still call the pipeline;
		// once srv.Close ran, the server starts no more task sessions.)
		_ = r.hookLn.Close()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = r.httpSrv.Shutdown(shutdownCtx)
		// Only after HTTP: a request may still use the bridge (a sign-in, a
		// refresh, a response), and Close waits only for the bridge's own
		// goroutines.
		if r.bridge != nil {
			r.bridge.Close()
		}
		// Tasks whose sessions end now are left to Recover at the next start,
		// rather than failed for exiting without a report.
		r.stopPipeline()
		r.srv.Close()
		r.mgr.CloseAll()
		r.removeSock()
		r.stopErr = r.st.Close()
	})
	return r.stopErr
}

// Start opens the store, seeds it and serves HTTP and the hook socket until
// Stop is called.
func Start(ctx context.Context, opts Options) (*Running, error) {
	stderr := opts.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	ctx, cancel := context.WithCancel(ctx)
	// undo holds what a failed Start must release, newest first.
	var undo []func()
	ok := false
	defer func() {
		if ok {
			return
		}
		cancel()
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
	}()

	if err := os.MkdirAll(home.Dir(), 0o700); err != nil {
		return nil, err
	}
	sock := home.SocketPath()
	if c, err := net.DialTimeout("unix", sock, time.Second); err == nil {
		c.Close()
		return nil, fmt.Errorf("%w (%s)", ErrHomeBusy, sock)
	}
	st, err := store.Open(home.DBPath())
	if err != nil {
		return nil, err
	}
	undo = append(undo, func() { st.Close() })
	if _, err := st.MarkOrphansExited(ctx); err != nil {
		return nil, err
	}
	if err := st.SeedImageEngines(ctx, image.Builtins()); err != nil {
		return nil, err
	}
	if err := image.UpgradeBuiltins(ctx, st); err != nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}

	box, err := secrets.Open(home.Dir())
	if err != nil {
		return nil, err
	}
	// Built-in skills, roles and teams are added when missing; the owner's
	// edits are never overwritten. Built-in roles the owner never edited are
	// upgraded to their current version.
	sk, err := skills.Open(filepath.Join(home.Dir(), "skills"))
	if err != nil {
		return nil, err
	}
	lib := catalog.NewLibrary(st, server.SkillExists(sk))
	if err := lib.Seed(ctx); err != nil {
		return nil, err
	}
	// Built-in visual styles are added once; a failure is reported, not fatal.
	if _, err := mdseed.SeedVisual(ctx, st, filepath.Join(home.Dir(), "masterdata")); err != nil {
		fmt.Fprintf(stderr, "openace: built-in visual styles: %v\n", err)
	}
	if _, err := mdseed.UpgradeVisual(ctx, st); err != nil {
		fmt.Fprintf(stderr, "openace: built-in visual style update: %v\n", err)
	}
	if err := lib.UpgradeBuiltinRoles(ctx); err != nil {
		return nil, err
	}
	if err := lib.UpgradeBuiltinTeams(ctx); err != nil {
		return nil, err
	}
	// Old Clone & Reproduce productions go first (rows, then folders), so
	// RetireBuiltins can drop the cloner role. A failure is only logged.
	cleanupCloneProductions(ctx, st, filepath.Join(home.Dir(), "productions"), stderr)
	if err := lib.RetireBuiltins(ctx); err != nil {
		return nil, err
	}
	var srv *server.Server
	mgr := session.NewManager(func(s *session.Session) { srv.SessionChanged(s) })
	mgr.Socket = sock
	mgr.LogDir = filepath.Join(home.Dir(), "logs")
	// Prompts call plain `openace`: put a link to this binary on the agents'
	// PATH. A failure is reported (stderr and the UI), not fatal.
	var linkErr string
	bin, dir, err := CommandPath(filepath.Join(home.Dir(), "run", "bin"), exe)
	if err != nil {
		fmt.Fprintf(stderr, "openace: %v\n", err)
		linkErr = err.Error()
	} else {
		mgr.PathDir = dir
	}
	// Productions live in <home>/productions; the server resolves it.
	engine := &pipeline.Engine{Store: st, Library: lib, SkillInfo: server.SkillInfo(sk), MaxParallel: 3}
	// The shared Remotion template is refreshed when OpenACE's copy changed;
	// rendering then waits for the owner's setup. A failure here only makes
	// render refuse until it is fixed: productions are still created, their
	// remotion/ folder is filled before each render.
	in := &nodeinst.Installer{Home: home.Dir()}
	rm := &render.Manager{Home: home.Dir(), Managed: in.NodePath}
	if err := rm.Install(); err != nil {
		fmt.Fprintf(stderr, "openace: template Remotion: %v\n", err)
	}
	// The video download (fetch) finds yt-dlp (managed in <home>/bin first) and
	// ffmpeg; the managed yt-dlp is installed only when the owner asks.
	// Reference videos wait in <home>/uploads until a production takes them.
	cfg := server.Config{Store: st, Sessions: mgr, Bin: bin, CommandLinkError: linkErr, Web: web.Dist, Pipeline: engine, Secrets: box,
		Library: lib, Skills: sk, AssetsRoot: filepath.Join(home.Dir(), "assets"), Render: rm, Node: in,
		Fetch: &fetch.Tools{Home: home.Dir()}, Installer: &fetch.Installer{Home: home.Dir()}, STT: &stt.Client{},
		UploadsRoot: filepath.Join(home.Dir(), "uploads"), MasterDataRoot: filepath.Join(home.Dir(), "masterdata"), PersonasRoot: filepath.Join(home.Dir(), "personas"), YouTube: &youtube.Client{EP: youtube.Google},
		Drive:   &gdrive.Client{EP: gdrive.Google},
		Desktop: opts.Desktop}
	// The Antigravity bridge runs in-process; its account files are sealed
	// with the secrets box. A failure only leaves the bridge off.
	gb := startBridge(ctx, st, box, stderr)
	if gb != nil {
		cfg.Bridge = gb
		undo = append(undo, gb.Close)
	}
	srv = server.New(cfg)
	undo = append(undo, srv.Close)

	hookLn, removeSock, err := listenSocket(sock)
	if err != nil {
		return nil, err
	}
	undo = append(undo, removeSock, func() { hookLn.Close() })
	go func() {
		if err := srv.ServeHooks(hookLn); err != nil {
			fmt.Fprintf(stderr, "openace: hook socket: %v\n", err)
		}
	}()
	// The HTTP port is taken before the pipeline starts any session, so a
	// busy port fails Start while nothing is running.
	httpLn := opts.Listener
	if httpLn == nil {
		if httpLn, err = net.Listen("tcp", opts.Addr); err != nil {
			return nil, err
		}
	}
	undo = append(undo, func() { httpLn.Close() })
	// Agents reach the bridge on the address the listener really got (the
	// desktop app may fall back to a random port).
	srv.SetAddr(httpLn.Addr().String())
	// Once agents can reach the socket: recover what the last run left,
	// start queued tasks, and check turns every few seconds.
	stopPipeline := srv.StartPipeline(ctx)
	undo = append(undo, stopPipeline)

	httpSrv := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	r := &Running{
		url: "http://" + httpLn.Addr().String() + "/", st: st, mgr: mgr, srv: srv, httpSrv: httpSrv,
		hookLn: hookLn, bridge: gb, cancel: cancel, removeSock: removeSock, stopPipeline: stopPipeline,
		served: make(chan error, 1), done: make(chan error, 1),
	}
	go func() { r.served <- httpSrv.Serve(httpLn) }()
	go func() {
		err := <-r.served
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			r.done <- err
		}
		close(r.done)
	}()
	ok = true
	return r, nil
}

// The secrets box seals the bridge's account files.
var _ agbridge.Sealer = (*secrets.Box)(nil)

// startBridge starts the Antigravity bridge in <home>/antigravity-bridge
// with the stored account order, or logs why not and returns nil.
func startBridge(ctx context.Context, st *store.Store, box *secrets.Box, stderr io.Writer) *agbridge.Bridge {
	rows, err := st.ListBridgeAccounts(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "openace: Antigravity bridge not started: cannot read the account order: %v\n", err)
		return nil
	}
	order := make([]string, len(rows))
	var disabled []string
	for i, r := range rows {
		order[i] = r.ID
		if !r.Enabled {
			disabled = append(disabled, r.ID)
		}
	}
	gb, err := agbridge.Start(ctx, agbridge.Options{Home: filepath.Join(home.Dir(), "antigravity-bridge"), Sealer: box, Order: order, Disabled: disabled})
	if err != nil {
		fmt.Fprintf(stderr, "openace: Antigravity bridge not started: %v\n", err)
		return nil
	}
	return gb
}

// Serve runs the server on addr until ctx ends or HTTP stops, then ends
// every session.
func Serve(ctx context.Context, addr string, stderr io.Writer) error {
	r, err := Start(ctx, Options{Addr: addr, Stderr: stderr})
	if err != nil {
		return err
	}
	fmt.Fprintf(stderr, "openace: http://%s\n", addr)
	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-r.Done():
	}
	_ = r.Stop() // closing the store at exit is not reported, as before
	return serveErr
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
		fmt.Fprintf(stderr, "openace: removing old Clone & Reproduce productions failed: %v\n", err)
		return
	}
	if done != "" {
		return
	}
	custom, err := customCloneTeam(ctx, st)
	if err != nil {
		fmt.Fprintf(stderr, "openace: removing old Clone & Reproduce productions failed: %v\n", err)
		return
	}
	if custom {
		fmt.Fprintf(stderr, "openace: old Clone & Reproduce productions not removed: you have a team you made uses the id %s\n", cloneTemplate)
		return
	}
	dirs, err := st.DeleteProductionsByTemplate(ctx, cloneTemplate)
	if err != nil {
		fmt.Fprintf(stderr, "openace: removing old Clone & Reproduce productions failed: %v\n", err)
		return
	}
	if err := st.PutSetting(ctx, cleanupKey, time.Now().UTC().Format(time.RFC3339)); err != nil {
		fmt.Fprintf(stderr, "openace: saving the Clone & Reproduce cleanup marker failed: %v\n", err)
	}
	if len(dirs) == 0 {
		return
	}
	fmt.Fprintf(stderr, "openace: removed %d old Clone & Reproduce productions\n", len(dirs))
	prods, err := st.ListProductions(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "openace: Clone & Reproduce production folders skipped: cannot read the production list: %v\n", err)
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
				fmt.Fprintf(stderr, "openace: folder %s skipped: cannot read the production folder: %v\n", d, err)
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
			fmt.Fprintf(stderr, "openace: folder %s skipped: %s\n", d, why)
			continue
		}
		if err := os.RemoveAll(p); err != nil {
			fmt.Fprintf(stderr, "openace: removing folder %s failed: %v\n", p, err)
			continue
		}
		fmt.Fprintf(stderr, "openace: folder %s removed\n", p)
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
		return "", "not an absolute path"
	}
	c := filepath.Clean(d)
	fi, err := os.Lstat(c)
	if err != nil {
		return "", "missing or unreadable"
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return "", "symlink"
	}
	if !fi.IsDir() {
		return "", "not a folder"
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(c))
	if err != nil || parent != realRoot {
		return "", "not a direct child of the production folder"
	}
	base := filepath.Base(c)
	if base == "." || base == ".." || base == string(filepath.Separator) {
		return "", "not a direct child of the production folder"
	}
	p := filepath.Join(realRoot, base)
	for _, k := range keep {
		if k == p || strings.HasPrefix(k, p+string(filepath.Separator)) {
			return "", "still used by another production"
		}
	}
	return p, ""
}
