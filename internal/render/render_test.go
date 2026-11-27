//go:build !windows

package render

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func writeExe(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustT(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// newMgr makes a Manager with a fake bin dir holding node (v20), npm and npx.
func newMgr(t *testing.T, npmBody string) (*Manager, string) {
	t.Helper()
	home := t.TempDir()
	bin := t.TempDir()
	writeExe(t, filepath.Join(bin, "node"), `[ "$1" = "--version" ] && { echo v20.1.0; exit 0; }
exit 0
`)
	writeExe(t, filepath.Join(bin, "npm"), npmBody)
	writeExe(t, filepath.Join(bin, "npx"), `echo "npx $@"
`)
	return &Manager{Home: home, NodeBin: filepath.Join(bin, "node")}, bin
}

func markReady(t *testing.T, m *Manager) {
	t.Helper()
	if err := m.Install(); err != nil {
		t.Fatal(err)
	}
	dir := m.templateDir()
	if err := os.MkdirAll(filepath.Join(dir, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, lockFile), []byte(lockHash()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInstallWritesAndUpdates(t *testing.T) {
	m := &Manager{Home: t.TempDir()}
	if err := m.Install(); err != nil {
		t.Fatal(err)
	}
	dir := m.templateDir()
	for _, f := range []string{"package.json", "package-lock.json", "tsconfig.json", "remotion.config.ts", "src/index.ts", "scripts/render.mjs", versionFile} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Fatalf("missing %s: %v", f, err)
		}
	}
	if got := strings.TrimSpace(readFile(t, filepath.Join(dir, versionFile))); got != templateHash() {
		t.Fatalf("version = %q", got)
	}
	idx := filepath.Join(dir, "src", "index.ts")
	mustT(t, os.WriteFile(idx, []byte("edited"), 0o644))
	if err := m.Install(); err != nil {
		t.Fatal(err)
	}
	if readFile(t, idx) != "edited" {
		t.Fatal("second Install rewrote files")
	}
	mustT(t, os.MkdirAll(filepath.Join(dir, "node_modules", "x"), 0o755))
	mustT(t, os.WriteFile(filepath.Join(dir, versionFile), []byte("old"), 0o644))
	if err := m.Install(); err != nil {
		t.Fatal(err)
	}
	if readFile(t, idx) == "edited" {
		t.Fatal("src not overwritten on hash change")
	}
	if _, err := os.Stat(filepath.Join(dir, "node_modules", "x")); err != nil {
		t.Fatal("node_modules touched")
	}
}

func TestStatusStates(t *testing.T) {
	m, _ := newMgr(t, "exit 0\n")
	ctx := context.Background()
	if s := m.Status(ctx); s.State != "absent" || s.Node != "v20.1.0" {
		t.Fatalf("status = %+v", s)
	}
	if !errors.Is(m.Ready(), ErrNotReady) {
		t.Fatal("Ready should be ErrNotReady")
	}
	markReady(t, m)
	if s := m.Status(ctx); s.State != "ready" {
		t.Fatalf("status = %+v", s)
	}
	if m.Ready() != nil {
		t.Fatal("Ready should be nil")
	}
	mustT(t, os.WriteFile(filepath.Join(m.templateDir(), lockFile), []byte("other"), 0o644))
	if s := m.Status(ctx); s.State != "outdated" {
		t.Fatalf("status = %+v", s)
	}
}

func TestStatusOldNode(t *testing.T) {
	m, bin := newMgr(t, "exit 0\n")
	writeExe(t, filepath.Join(bin, "node"), "echo v16.0.0\n")
	if s := m.Status(context.Background()); s.Node != "" {
		t.Fatalf("node = %q", s.Node)
	}
	if err := m.Setup(context.Background()); !errors.Is(err, ErrNoNode) {
		t.Fatalf("err = %v", err)
	}
}

func TestStatusAfterFailedSetup(t *testing.T) {
	m, bin := newMgr(t, "echo boom-install; exit 1\n")
	ctx := context.Background()
	if err := m.Setup(ctx); err == nil {
		t.Fatal("expected setup error")
	}
	s := m.Status(ctx)
	if s.State != "failed" || !strings.Contains(strings.Join(s.Log, "\n"), "boom-install") {
		t.Fatalf("status = %+v", s)
	}
	writeExe(t, filepath.Join(bin, "npm"), "mkdir -p node_modules\necho ok\n")
	if err := m.Setup(ctx); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if s := m.Status(ctx); s.State != "ready" {
		t.Fatalf("status = %+v", s)
	}
	if got := strings.TrimSpace(readFile(t, filepath.Join(m.templateDir(), lockFile))); got != lockHash() {
		t.Fatalf("lock = %q", got)
	}
}

func TestSetupSingleFlight(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "gate")
	m, _ := newMgr(t, `while [ ! -e "`+gate+`" ]; do sleep 0.05; done
mkdir -p node_modules
`)
	ctx := context.Background()
	var wg sync.WaitGroup
	var first error
	wg.Add(1)
	go func() { defer wg.Done(); first = m.Setup(ctx) }()
	deadline := time.Now().Add(5 * time.Second)
	for m.Status(ctx).State != "installing" {
		if time.Now().After(deadline) {
			t.Fatal("never installing")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := m.Setup(ctx); !errors.Is(err, ErrSetupRunning) {
		t.Fatalf("second Setup = %v", err)
	}
	mustT(t, os.WriteFile(gate, nil, 0o644))
	wg.Wait()
	if first != nil {
		t.Fatalf("first Setup = %v", first)
	}
	if m.Status(ctx).State != "ready" {
		t.Fatal("not ready after setup")
	}
}

func TestPrepareProductionKeepsEdits(t *testing.T) {
	m := &Manager{Home: t.TempDir()}
	if err := m.Install(); err != nil {
		t.Fatal(err)
	}
	mustT(t, os.MkdirAll(filepath.Join(m.templateDir(), "node_modules"), 0o755))
	prod := t.TempDir()
	if err := m.PrepareProduction(prod); err != nil {
		t.Fatal(err)
	}
	r := filepath.Join(prod, "remotion")
	for _, f := range []string{"package.json", "tsconfig.json", "remotion.config.ts", "src/index.ts", "public"} {
		if _, err := os.Stat(filepath.Join(r, f)); err != nil {
			t.Fatalf("missing %s: %v", f, err)
		}
	}
	if tgt, err := os.Readlink(filepath.Join(r, "node_modules")); err != nil || tgt != filepath.Join(m.templateDir(), "node_modules") {
		t.Fatalf("symlink = %q, %v", tgt, err)
	}
	main := filepath.Join(r, "src", "index.ts")
	if err := os.WriteFile(main, []byte("my edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.templateDir(), versionFile), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.Install(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(r, "node_modules")); err != nil {
		t.Fatal(err)
	}
	if err := m.PrepareProduction(prod); err != nil {
		t.Fatal(err)
	}
	if readFile(t, main) != "my edit" {
		t.Fatal("edit overwritten")
	}
	if _, err := os.Lstat(filepath.Join(r, "node_modules")); err != nil {
		t.Fatal("symlink not recreated")
	}
}

func TestPrepareProductionRefusesSymlinkedRemotion(t *testing.T) {
	m := &Manager{Home: t.TempDir()}
	if err := m.Install(); err != nil {
		t.Fatal(err)
	}
	prod, outside := t.TempDir(), t.TempDir()
	mustT(t, os.Symlink(outside, filepath.Join(prod, "remotion")))
	if err := m.PrepareProduction(prod); err == nil {
		t.Fatal("expected refusal")
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Fatal("wrote through symlink")
	}
}

// The title-video persona logo in brief/ reaches public/ (staticFile in the
// Sources card); the brief's text files stay out.
func TestSyncPublicCopiesBriefLogo(t *testing.T) {
	prod := t.TempDir()
	mustT(t, os.MkdirAll(filepath.Join(prod, "brief", "visual"), 0o755))
	mustT(t, os.MkdirAll(filepath.Join(prod, "remotion"), 0o755))
	for name, body := range map[string]string{
		"brief/logo.png": "png", "brief/visual/01.jpg": "jpg",
		"brief/item.md": "# T", "brief/persona.md": "# P", "brief/voice.txt": "v1",
	} {
		mustT(t, os.WriteFile(filepath.Join(prod, filepath.FromSlash(name)), []byte(body), 0o644))
	}
	if err := SyncPublic(prod); err != nil {
		t.Fatal(err)
	}
	pub := filepath.Join(prod, "remotion", "public")
	if readFile(t, filepath.Join(pub, "brief", "logo.png")) != "png" {
		t.Fatal("logo not synced")
	}
	if _, err := os.Stat(filepath.Join(pub, "brief", "visual", "01.jpg")); err != nil {
		t.Fatal("style frame not synced")
	}
	for _, f := range []string{"item.md", "persona.md", "voice.txt"} {
		if _, err := os.Lstat(filepath.Join(pub, "brief", f)); err == nil {
			t.Fatalf("brief/%s should not be copied", f)
		}
	}
}

func TestSyncPublicSkipsSymlinks(t *testing.T) {
	prod, outside := t.TempDir(), t.TempDir()
	mustT(t, os.MkdirAll(filepath.Join(prod, "design", "sub"), 0o755))
	mustT(t, os.MkdirAll(filepath.Join(prod, "remotion"), 0o755))
	mustT(t, os.WriteFile(filepath.Join(prod, "design", "a.png"), []byte("png"), 0o644))
	mustT(t, os.WriteFile(filepath.Join(prod, "design", "sub", "b.JPG"), []byte("jpg"), 0o644))
	mustT(t, os.WriteFile(filepath.Join(prod, "design", "notes.txt"), []byte("x"), 0o644))
	mustT(t, os.WriteFile(filepath.Join(outside, "secret.png"), []byte("secret"), 0o644))
	mustT(t, os.Symlink(filepath.Join(outside, "secret.png"), filepath.Join(prod, "design", "link.png")))
	mustT(t, os.Symlink(outside, filepath.Join(prod, "assets")))
	mustT(t, os.MkdirAll(filepath.Join(prod, "audio"), 0o755))
	mustT(t, os.WriteFile(filepath.Join(prod, "audio", "n.mp3"), []byte("mp3"), 0o644))

	if err := SyncPublic(prod); err != nil {
		t.Fatal(err)
	}
	pub := filepath.Join(prod, "remotion", "public")
	for _, f := range []string{"design/a.png", "design/sub/b.JPG", "audio/n.mp3"} {
		if _, err := os.Stat(filepath.Join(pub, f)); err != nil {
			t.Fatalf("missing %s", f)
		}
	}
	for _, f := range []string{"design/link.png", "design/notes.txt", "assets"} {
		if _, err := os.Lstat(filepath.Join(pub, f)); err == nil {
			t.Fatalf("%s should not be copied", f)
		}
	}
	dst := filepath.Join(pub, "design", "a.png")
	st, _ := os.Stat(dst)
	src, _ := os.Stat(filepath.Join(prod, "design", "a.png"))
	if !st.ModTime().Equal(src.ModTime()) {
		t.Fatal("mtime not preserved")
	}
	mustT(t, os.WriteFile(dst, []byte("XXX"), 0o644))
	mustT(t, os.Chtimes(dst, src.ModTime(), src.ModTime()))
	if err := SyncPublic(prod); err != nil {
		t.Fatal(err)
	}
	if readFile(t, dst) != "XXX" {
		t.Fatal("unchanged file was recopied")
	}
	mustT(t, os.WriteFile(filepath.Join(prod, "design", "a.png"), []byte("new-content"), 0o644))
	if err := SyncPublic(prod); err != nil {
		t.Fatal(err)
	}
	if readFile(t, dst) != "new-content" {
		t.Fatal("changed file not copied")
	}
}

// runMgr: a ready manager whose node is the given shell body (render.mjs args in $1 $2).
func runMgr(t *testing.T, nodeBody string) *Manager {
	t.Helper()
	m, bin := newMgr(t, "exit 0\n")
	writeExe(t, filepath.Join(bin, "node"), nodeBody)
	markReady(t, m)
	return m
}

func TestRunParsesProgress(t *testing.T) {
	t.Setenv("OPENACE_SECRET", "leak")
	tmp := t.TempDir()
	envFile, argFile := filepath.Join(tmp, "env.txt"), filepath.Join(tmp, "arg.txt")
	m := runMgr(t, `echo "$2" > "`+argFile+`"
pwd > "`+argFile+`.cwd"
env > "`+envFile+`"
echo '{"type":"progress","stage":"bundling","progress":0.1}'
echo '{"type":"progress","stage":"rendering","progress":0.425}'
echo '{"type":"progress","stage":"encoding","progress":1}'
echo '{"type":"done","durationInFrames":900,"fps":30,"width":1080,"height":1920,"files":["/x/video.mp4"]}'
`)
	prod := t.TempDir()
	var got []Progress
	res, err := m.Run(context.Background(), prod, Request{Mode: "video", Composition: "Main", Out: "/x/video.mp4"}, func(p Progress) { got = append(got, p) })
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0] != (Progress{"bundling", 10}) || got[1] != (Progress{"rendering", 43}) || got[2].Percent != 100 {
		t.Fatalf("progress = %+v", got)
	}
	if res.DurationInFrames != 900 || res.FPS != 30 || res.Width != 1080 || res.Height != 1920 || len(res.Files) != 1 || res.Files[0] != "/x/video.mp4" {
		t.Fatalf("result = %+v", res)
	}
	if strings.Contains(readFile(t, envFile), "OPENACE_") {
		t.Fatal("OPENACE_ env leaked")
	}
	var a map[string]any
	if err := json.Unmarshal([]byte(readFile(t, argFile)), &a); err != nil {
		t.Fatal(err)
	}
	if a["mode"] != "video" || a["composition"] != "Main" || a["out"] != "/x/video.mp4" ||
		!strings.HasSuffix(a["entry"].(string), "/remotion/src/index.ts") ||
		!strings.HasSuffix(a["publicDir"].(string), "/remotion/public") {
		t.Fatalf("args = %v", a)
	}
	cwd := strings.TrimSpace(readFile(t, argFile+".cwd"))
	if want, _ := filepath.EvalSymlinks(m.templateDir()); cwd != want {
		t.Fatalf("cwd = %s, want %s", cwd, want)
	}
}

func TestRunError(t *testing.T) {
	m := runMgr(t, `echo '{"type":"error","message":"komposisi tidak ada"}'
echo "noise" >&2
exit 1
`)
	_, err := m.Run(context.Background(), t.TempDir(), Request{Mode: "still"}, nil)
	var re RenderError
	if !errors.As(err, &re) || re.Msg != "komposisi tidak ada" {
		t.Fatalf("err = %#v", err)
	}
}

func TestRunErrorFromStderrTail(t *testing.T) {
	m := runMgr(t, `i=1; while [ $i -le 30 ]; do echo "line $i" >&2; i=$((i+1)); done
exit 1
`)
	_, err := m.Run(context.Background(), t.TempDir(), Request{Mode: "still"}, nil)
	var re RenderError
	if !errors.As(err, &re) {
		t.Fatalf("err = %#v", err)
	}
	lines := strings.Split(strings.TrimPrefix(re.Msg, "render failed: "), "\n")
	if len(lines) != 20 || lines[0] != "line 11" || lines[19] != "line 30" {
		t.Fatalf("msg = %q", re.Msg)
	}
}

func pidAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestRunKillsProcessGroupOnTimeout(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	m := runMgr(t, `sleep 60 &
echo $! > "`+pidFile+`"
wait
`)
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := m.Run(ctx, t.TempDir(), Request{Mode: "video"}, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("Run did not return promptly")
	}
	pid, err := strconv.Atoi(strings.TrimSpace(readFile(t, pidFile)))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for pidAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatal("child process survived")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestRunKillsDetachedDescendantsOnTimeout: Remotion starts Chrome in a
// process group of its own, out of reach of a signal to node's group. The
// fake node starts such a child; it must die when the context ends, both
// when node exits on SIGTERM and when node ignores it until SIGKILL.
func TestRunKillsDetachedDescendantsOnTimeout(t *testing.T) {
	perl, err := exec.LookPath("perl")
	if err != nil {
		t.Skip("perl is not available")
	}
	old := termGrace
	termGrace = time.Second
	t.Cleanup(func() { termGrace = old })
	for name, trap := range map[string]string{"node exits on SIGTERM": "", "node ignores SIGTERM": "trap '' TERM\n"} {
		t.Run(name, func(t *testing.T) {
			pidFile := filepath.Join(t.TempDir(), "pids")
			m := runMgr(t, trap+`"`+perl+`" -e 'setpgrp(0,0); sleep 60' &
echo "$$ $!" > "`+pidFile+`.tmp"
mv "`+pidFile+`.tmp" "`+pidFile+`"
wait
`)
			// While the render runs: the child really is in another group.
			moved := make(chan error, 1)
			go func() {
				deadline := time.Now().Add(time.Second)
				for time.Now().Before(deadline) {
					if b, err := os.ReadFile(pidFile); err == nil {
						var parent, child int
						if _, err := fmt.Sscan(string(b), &parent, &child); err != nil {
							moved <- err
							return
						}
						if g, err := syscall.Getpgid(child); err == nil && g != parent {
							moved <- nil
							return
						}
					}
					time.Sleep(20 * time.Millisecond)
				}
				moved <- errors.New("the child did not move to another process group")
			}()
			ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
			defer cancel()
			start := time.Now()
			_, err := m.Run(ctx, t.TempDir(), Request{Mode: "video"}, nil)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("err = %v", err)
			}
			if time.Since(start) > 10*time.Second {
				t.Fatal("Run did not return promptly")
			}
			if err := <-moved; err != nil {
				t.Fatal(err)
			}
			var parent, child int
			if _, err := fmt.Sscan(readFile(t, pidFile), &parent, &child); err != nil {
				t.Fatal(err)
			}
			// Run returns only after the tree is killed; allow for reaping.
			deadline := time.Now().Add(2 * time.Second)
			for pidAlive(child) {
				if time.Now().After(deadline) {
					_ = syscall.Kill(child, syscall.SIGKILL)
					t.Fatal("child in its own process group survived")
				}
				time.Sleep(50 * time.Millisecond)
			}
		})
	}
}

func TestProbeAndVideoFrames(t *testing.T) {
	m := runMgr(t, "exit 0\n")
	bin := filepath.Join(m.templateDir(), "node_modules", ".bin")
	writeExe(t, filepath.Join(bin, "remotion"), `case "$1" in
ffprobe) echo '{"streams":[{"codec_type":"video","codec_name":"h264","width":1080,"height":1920,"r_frame_rate":"30/1"},{"codec_type":"audio","codec_name":"aac"}],"format":{"duration":"12.5"}}' ;;
ffmpeg) for last; do :; done; printf png > "$last" ;;
esac
`)
	p, err := m.Probe(context.Background(), "/x/v.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if p.Seconds != 12.5 || p.Width != 1080 || p.Height != 1920 || p.FPS != 30 || p.VideoCodec != "h264" || p.AudioCodec != "aac" {
		t.Fatalf("probe = %+v", p)
	}
	dir := filepath.Join(t.TempDir(), "frames")
	files, err := m.VideoFrames(context.Background(), "/x/v.mp4", []float64{0, 1.5}, dir)
	if err != nil || len(files) != 2 || files[1] != filepath.Join(dir, "frame-1.png") {
		t.Fatalf("files = %v, err = %v", files, err)
	}
}

func TestSyncPublicRefusesSymlinkedPublicSubdir(t *testing.T) {
	prod, outside := t.TempDir(), t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(prod, "design"), 0o755))
	must(os.MkdirAll(filepath.Join(prod, "remotion", "public"), 0o755))
	must(os.WriteFile(filepath.Join(prod, "design", "x.json"), []byte("{}"), 0o644))
	must(os.Symlink(outside, filepath.Join(prod, "remotion", "public", "design")))
	// SyncPublic returns an error (never writes through the link).
	if err := SyncPublic(prod); err == nil {
		t.Fatal("expected error")
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Fatalf("wrote outside production: %v", ents)
	}
	// a symlinked destination file is replaced, not followed
	must(os.Remove(filepath.Join(prod, "remotion", "public", "design")))
	must(os.MkdirAll(filepath.Join(prod, "remotion", "public", "design"), 0o755))
	target := filepath.Join(outside, "victim.json")
	must(os.WriteFile(target, []byte("keep"), 0o644))
	must(os.Symlink(target, filepath.Join(prod, "remotion", "public", "design", "x.json")))
	must(SyncPublic(prod))
	if readFile(t, target) != "keep" {
		t.Fatal("wrote through destination symlink")
	}
	if readFile(t, filepath.Join(prod, "remotion", "public", "design", "x.json")) != "{}" {
		t.Fatal("destination not replaced")
	}
}

func TestSetupFailureRemovesOldLock(t *testing.T) {
	m, bin := newMgr(t, "mkdir -p node_modules\n")
	ctx := context.Background()
	if err := m.Setup(ctx); err != nil {
		t.Fatal(err)
	}
	if m.Status(ctx).State != "ready" {
		t.Fatal("not ready")
	}
	writeExe(t, filepath.Join(bin, "npm"), "rm -rf node_modules/.x; exit 1\n")
	if err := m.Setup(ctx); err == nil {
		t.Fatal("expected failure")
	}
	fresh := &Manager{Home: m.Home, NodeBin: m.NodeBin}
	if s := fresh.Status(ctx).State; s == "ready" || fresh.Ready() == nil {
		t.Fatalf("fresh manager state = %s", s)
	}
	if _, err := os.Stat(filepath.Join(m.templateDir(), lockFile)); !os.IsNotExist(err) {
		t.Fatal("old lock left behind")
	}
}

func TestSetupCommandLinesAndFailingNpx(t *testing.T) {
	rec := filepath.Join(t.TempDir(), "rec.txt")
	m, bin := newMgr(t, `echo "npm $@" >> "`+rec+`"
mkdir -p node_modules
`)
	writeExe(t, filepath.Join(bin, "npx"), `echo "npx $@" >> "`+rec+`"
exit 1
`)
	err := m.Setup(context.Background())
	if err == nil || !strings.Contains(err.Error(), "downloading Chrome failed") {
		t.Fatalf("err = %v", err)
	}
	if got := readFile(t, rec); got != "npm ci --no-audit --no-fund\nnpx remotion browser ensure\n" {
		t.Fatalf("commands = %q", got)
	}
	if _, err := os.Stat(filepath.Join(m.templateDir(), lockFile)); !os.IsNotExist(err) {
		t.Fatal("lock written despite failing npx")
	}
	writeExe(t, filepath.Join(bin, "npm"), "exit 1\n")
	if err := m.Setup(context.Background()); err == nil || !strings.Contains(err.Error(), "npm ci failed") {
		t.Fatalf("err = %v", err)
	}
}

func TestInstallConcurrent(t *testing.T) {
	m := &Manager{Home: t.TempDir()}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := m.Install(); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}

func TestRunKillsGroupAfterNormalExit(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	m := runMgr(t, `sleep 60 >/dev/null 2>&1 &
echo $! > "`+pidFile+`"
echo '{"type":"done","durationInFrames":1,"fps":30,"width":1,"height":1,"files":[]}'
`)
	if _, err := m.Run(context.Background(), t.TempDir(), Request{Mode: "still"}, nil); err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(readFile(t, pidFile)))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for pidAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatal("leftover child survived")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestRunFailureWrapsRenderError(t *testing.T) {
	m := runMgr(t, "exit 1\n")
	_, err := m.Run(context.Background(), t.TempDir(), Request{Mode: "still"}, nil)
	var re RenderError
	if !errors.As(err, &re) || !strings.HasPrefix(re.Msg, "render failed") {
		t.Fatalf("err = %#v", err)
	}
}

func TestVideoFramesRejectsStaleFrame(t *testing.T) {
	m := runMgr(t, "exit 0\n")
	writeExe(t, filepath.Join(m.templateDir(), "node_modules", ".bin", "remotion"), "exit 0\n")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "frame-0.png"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.VideoFrames(context.Background(), "/x/v.mp4", []float64{0}, dir); err == nil {
		t.Fatal("stale frame accepted")
	}
}

func TestSyncPublicDoesNotWriteThroughHardLink(t *testing.T) {
	prod, outside := t.TempDir(), t.TempDir()
	mustT(t, os.MkdirAll(filepath.Join(prod, "design"), 0o755))
	mustT(t, os.MkdirAll(filepath.Join(prod, "remotion", "public", "design"), 0o755))
	mustT(t, os.WriteFile(filepath.Join(prod, "design", "x.json"), []byte(`{"evil":1}`), 0o644))
	victim := filepath.Join(outside, "victim.json")
	mustT(t, os.WriteFile(victim, []byte("keep"), 0o644))
	dst := filepath.Join(prod, "remotion", "public", "design", "x.json")
	mustT(t, os.Link(victim, dst))
	mustT(t, SyncPublic(prod))
	if readFile(t, victim) != "keep" {
		t.Fatal("wrote through hard link")
	}
	if readFile(t, dst) != `{"evil":1}` {
		t.Fatal("public file not updated")
	}
}

func TestPrepareProductionDoesNotWriteThroughHardLink(t *testing.T) {
	m := &Manager{Home: t.TempDir()}
	mustT(t, m.Install())
	prod, outside := t.TempDir(), t.TempDir()
	mustT(t, os.MkdirAll(filepath.Join(prod, "remotion"), 0o755))
	victim := filepath.Join(outside, "victim.json")
	mustT(t, os.WriteFile(victim, []byte("keep"), 0o644))
	mustT(t, os.Link(victim, filepath.Join(prod, "remotion", "package.json")))
	mustT(t, m.PrepareProduction(prod))
	if readFile(t, victim) != "keep" {
		t.Fatal("wrote through hard link")
	}
}

// TestRunBundlesIntoRunFolder: render.mjs gets a bundleDir of its own inside
// TmpDir (else the production), which exists during the run and is removed
// afterwards, so no bundle is left in $TMPDIR or anywhere else.
func TestRunBundlesIntoRunFolder(t *testing.T) {
	seen := filepath.Join(t.TempDir(), "seen")
	m := runMgr(t, `dir=$(printf '%s' "$2" | sed -n 's/.*"bundleDir":"\([^"]*\)".*/\1/p')
[ -d "$dir" ] && printf '%s' "$dir" > "`+seen+`"
mkdir -p "$dir/public" && echo x > "$dir/bundle.js"
echo '{"type":"done","durationInFrames":1,"fps":30,"width":1,"height":1,"files":[]}'
`)
	for name, tmp := range map[string]string{"TmpDir": t.TempDir(), "production": ""} {
		t.Run(name, func(t *testing.T) {
			os.Remove(seen)
			prod := t.TempDir()
			if _, err := m.Run(context.Background(), prod, Request{Mode: "still", TmpDir: tmp}, nil); err != nil {
				t.Fatal(err)
			}
			dir := readFile(t, seen)
			parent := tmp
			if parent == "" {
				parent = prod
			}
			if filepath.Dir(dir) != parent {
				t.Fatalf("bundleDir %s not in %s", dir, parent)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatalf("bundleDir left behind: %v", err)
			}
		})
	}
}

func TestTemplateHasMotion(t *testing.T) {
	for _, p := range []string{
		"src/Motion.tsx", "src/motionData.ts", "src/fonts.ts",
		"src/data/motion.json", "src/scenes/index.ts",
	} {
		if _, err := templateFS.ReadFile("template/" + p); err != nil {
			t.Errorf("template has no %s: %v", p, err)
		}
	}
	pkg, err := templateFS.ReadFile("template/package.json")
	mustT(t, err)
	if strings.Contains(string(pkg), "@remotion/google-fonts") {
		t.Error("package.json must not use @remotion/google-fonts")
	}
	fonts, err := templateFS.ReadFile("template/src/fonts.ts")
	mustT(t, err)
	if strings.Contains(string(fonts), "@remotion/google-fonts") {
		t.Error("src/fonts.ts must not import @remotion/google-fonts")
	}
}

func TestRenderPrefersManagedNode(t *testing.T) {
	m, _ := newMgr(t, "")
	managed := filepath.Join(t.TempDir(), "node")
	writeExe(t, managed, `[ "$1" = "--version" ] && { echo v24.0.0; exit 0; }
exit 0
`)
	m.Managed = func() string { return managed }
	// An explicit NodeBin still wins.
	if got := m.Status(context.Background()).Node; got != "v20.1.0" {
		t.Fatalf("NodeBin: %q", got)
	}
	m.NodeBin = ""
	if got := m.Status(context.Background()).Node; got != "v24.0.0" {
		t.Fatalf("managed: %q", got)
	}
	// npm and npx come from the managed node's folder.
	writeExe(t, filepath.Join(filepath.Dir(managed), "npm"), "exit 0\n")
	if p, err := m.tool("npm"); err != nil || p != filepath.Join(filepath.Dir(managed), "npm") {
		t.Fatalf("npm %q %v", p, err)
	}
	// Without a managed node (empty path) it falls back to PATH.
	pathBin := t.TempDir()
	writeExe(t, filepath.Join(pathBin, "node"), `[ "$1" = "--version" ] && { echo v22.0.0; exit 0; }
exit 0
`)
	t.Setenv("PATH", pathBin)
	m.Managed = func() string { return "" }
	if got := m.Status(context.Background()).Node; got != "v22.0.0" {
		t.Fatalf("PATH: %q", got)
	}
}
