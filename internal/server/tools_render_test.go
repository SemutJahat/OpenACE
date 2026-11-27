package server

import (
	"bytes"
	"context"
	"encoding/json"
	stdpng "image/png"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"openace/internal/render"
)

// fakeRender is a Remotion setup whose node, npm, npx and remotion are shell
// scripts. The fake node logs "start"/"end" to dir/log for each render,
// touches dir/started and writes its PID to dir/pid, ignores SIGTERM while
// dir/stubborn exists, waits while dir/hold exists, sleeps 0.3 s while
// dir/slow exists, writes the requested outputs (PNGs are dir/fixture.png)
// and keeps its last JSON argument in dir/arg.
type fakeRender struct {
	m   *render.Manager
	dir string
}

const fakeNPM = "mkdir -p node_modules\n"

func newFakeRender(t *testing.T, npmBody string, ready bool) *fakeRender {
	t.Helper()
	home, bin, dir := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fixture.png"), testPNG(t), 0o644); err != nil {
		t.Fatal(err)
	}
	q := func(name string) string { return `"` + filepath.Join(dir, name) + `"` }
	writeScript(t, filepath.Join(bin, "node"), `[ "$1" = "--version" ] && { echo v20.1.0; exit 0; }
arg="$2"
printf '%s' "$arg" > `+q("arg")+`
echo $$ > `+q("pid")+`
[ -f `+q("stubborn")+` ] && trap '' TERM
echo start >> `+q("log")+`
touch `+q("started")+`
i=0; while [ -f `+q("hold")+` ] && [ $i -lt 200 ]; do sleep 0.05; i=$((i+1)); done
[ -f `+q("slow")+` ] && sleep 0.3
echo '{"type":"progress","stage":"bundling","progress":0.5}'
echo '{"type":"progress","stage":"rendering","progress":1}'
mode=$(printf '%s' "$arg" | sed -n 's/.*"mode":"\([a-z]*\)".*/\1/p')
out=$(printf '%s' "$arg" | sed -n 's/.*"out":"\([^"]*\)".*/\1/p')
outdir=$(printf '%s' "$arg" | sed -n 's/.*"outDir":"\([^"]*\)".*/\1/p')
files=""
case "$mode" in
video) printf fake-mp4 > "$out"; files="\"$out\"" ;;
still) cp `+q("fixture.png")+` "$out"; files="\"$out\"" ;;
stills)
  for f in $(printf '%s' "$arg" | sed -n 's/.*"frames":\[\([0-9,]*\)\].*/\1/p' | tr , ' '); do
    cp `+q("fixture.png")+` "$outdir/frame-$f.png"
    [ -n "$files" ] && files="$files,"
    files="$files\"$outdir/frame-$f.png\""
  done ;;
esac
echo end >> `+q("log")+`
echo '{"type":"done","durationInFrames":90,"fps":30,"width":1080,"height":1920,"files":['"$files"']}'
`)
	writeScript(t, filepath.Join(bin, "npm"), npmBody)
	writeScript(t, filepath.Join(bin, "npx"), "exit 0\n")
	f := &fakeRender{m: &render.Manager{Home: home, NodeBin: filepath.Join(bin, "node")}, dir: dir}
	if err := f.m.Install(); err != nil {
		t.Fatal(err)
	}
	if ready {
		if err := f.m.Setup(context.Background()); err != nil {
			t.Fatal(err)
		}
		f.writeRemotionBin(t)
	}
	return f
}

// writeRemotionBin fakes the template's remotion binary: ffprobe reports a
// 12.5 s 1080x1920 30 fps video, ffmpeg writes the fixture PNG and logs the
// timestamp to dir/ffmpeg.
func (f *fakeRender) writeRemotionBin(t *testing.T) {
	t.Helper()
	writeScript(t, filepath.Join(f.m.Home, "remotion-template", "node_modules", ".bin", "remotion"), `case "$1" in
ffprobe) echo '{"streams":[{"codec_type":"video","codec_name":"h264","width":1080,"height":1920,"r_frame_rate":"30/1"}],"format":{"duration":"12.5"}}' ;;
ffmpeg) for last; do :; done; cp "`+filepath.Join(f.dir, "fixture.png")+`" "$last"; echo "$3" >> "`+filepath.Join(f.dir, "ffmpeg")+`" ;;
esac
`)
}

func (f *fakeRender) touch(t *testing.T, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func (f *fakeRender) exists(name string) bool {
	_, err := os.Stat(filepath.Join(f.dir, name))
	return err == nil
}

func (f *fakeRender) read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeScript(t *testing.T, p, body string) {
	t.Helper()
	needsSh(t)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// renderEnv is a production env rendering through f (nil: no Render).
func renderEnv(t *testing.T, f *fakeRender) *prodEnv {
	t.Helper()
	return newProdEnv(t, map[string]string{"": sleepScript}, func(c *Config) {
		if f != nil {
			c.Render = f.m
		}
	})
}

// sourceTask is roleTask for a custom role with the content-blueprint skill,
// which fetch and transcribe require.
func (e *prodEnv) sourceTask(t *testing.T) imageTask {
	t.Helper()
	code, body := e.do(t, "PUT", "/api/roles/pengambil", map[string]any{"name": "Pengambil", "goal": "Mengambil sumber", "instructions": "Ambil sumber.",
		"outputs": []string{"source/transcript.md", "source/blueprint.md"}, "skills": []string{"content-blueprint"}})
	wantCode(t, "put role", code, body, 200)
	return e.roleTask(t, "pengambil")
}

// roleTask runs a one-stage production whose only task is role's.
func (e *prodEnv) roleTask(t *testing.T, role string) imageTask {
	t.Helper()
	p := e.profile(t, "claude")
	team := "r-" + role
	code, body := e.do(t, "PUT", "/api/teams/"+team, map[string]any{"name": "Render " + role, "contentType": "video",
		"stages": []map[string]any{{"id": "s", "role": role}}, "roles": map[string]string{role: p}})
	wantCode(t, "put team", code, body, 200)
	code, body = e.do(t, "POST", "/api/productions", map[string]any{"title": "Lebah", "brief": "b", "teamId": team, "platforms": []string{"tiktok"}})
	wantCode(t, "create production", code, body, 201)
	r := decode[prodResp](t, body)
	tk := r.Tasks[0]
	if tk["status"] != "running" {
		t.Fatalf("task %v", tk)
	}
	sess, ok := e.mgr.Get(tk["sessionId"].(string))
	if !ok {
		t.Fatal("task session not running")
	}
	pid := r.Production["id"].(string)
	return imageTask{tk["id"].(string), sess.ID(), sess.Token(), filepath.Join(realHome(t), "productions", pid), pid}
}

func noRenderTemps(t *testing.T, dir string) {
	t.Helper()
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".openace-render-") {
			t.Fatalf("temp left: %s", e.Name())
		}
	}
}

func TestRenderVideoWritesArtifact(t *testing.T) {
	f := newFakeRender(t, fakeNPM, true)
	e := renderEnv(t, f)
	it := e.roleTask(t, "composer")
	writeProdFile(t, it.dir, "design/a.png", "png")
	writeProdFile(t, it.dir, "brief/logo.png", "logo")
	events, stop := e.srv.events.subscribe()
	defer stop()

	code, body := e.agentCall(t, "render-video", it.body(map[string]any{"props": map[string]any{"judul": "x"}}))
	if code != http.StatusOK {
		t.Fatalf("render-video: %d %s", code, body)
	}
	var r struct {
		Out           string
		Seconds       float64
		Width, Height int
		FPS           float64
	}
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatal(err)
	}
	if r.Out != "renders/video.mp4" || r.Seconds != 12.5 || r.Width != 1080 || r.Height != 1920 || r.FPS != 30 {
		t.Fatalf("response %s", body)
	}
	if b, err := os.ReadFile(filepath.Join(it.dir, "renders", "video.mp4")); err != nil || string(b) != "fake-mp4" {
		t.Fatalf("mp4 %q %v", b, err)
	}
	if !e.hasArtifact(t, it.pid, "renders/video.mp4", "tool:render") {
		t.Fatal("no tool:render artifact")
	}
	// Media is synced to public before rendering; props and composition reach render.mjs.
	if _, err := os.Stat(filepath.Join(it.dir, "remotion", "public", "design", "a.png")); err != nil {
		t.Fatal("media not synced:", err)
	}
	if b, err := os.ReadFile(filepath.Join(it.dir, "remotion", "public", "brief", "logo.png")); err != nil || string(b) != "logo" {
		t.Fatal("persona logo not synced:", err)
	}
	var arg struct {
		Mode, Composition, BundleDir string
		InputProps                   map[string]any
	}
	if err := json.Unmarshal([]byte(f.read(t, "arg")), &arg); err != nil {
		t.Fatal(err)
	}
	if arg.Mode != "video" || arg.Composition != "Main" || arg.InputProps["judul"] != "x" {
		t.Fatalf("arg %+v", arg)
	}
	// The Remotion bundle goes in the render's temp folder, removed below.
	if rel, err := filepath.Rel(it.dir, arg.BundleDir); err != nil || !strings.HasPrefix(rel, ".openace-render-") || filepath.Base(filepath.Dir(arg.BundleDir)) != filepath.Dir(rel) {
		t.Fatalf("bundleDir %q not in the render's temp folder of %s", arg.BundleDir, it.dir)
	}
	noRenderTemps(t, it.dir)

	var got []map[string]any
	for done := false; !done; {
		select {
		case raw := <-events:
			var ev struct {
				Type string
				Data map[string]any
			}
			if json.Unmarshal(raw, &ev) == nil && ev.Type == "taskProgress" {
				got = append(got, ev.Data)
			}
		case <-time.After(300 * time.Millisecond):
			done = true
		}
	}
	if len(got) < 2 {
		t.Fatalf("progress events %v", got)
	}
	for _, p := range got[:len(got)-1] {
		if p["taskId"] != it.id || p["tool"] != "render" || p["percent"].(float64) >= 100 {
			t.Fatalf("progress %v", got)
		}
	}
	if last := got[len(got)-1]; last["percent"] != float64(100) || last["taskId"] != it.id || last["stage"] == "" {
		t.Fatalf("last progress %v", got)
	}
}

func TestRenderRequiresSkill(t *testing.T) {
	f := newFakeRender(t, fakeNPM, true)
	e := renderEnv(t, f)
	it := e.roleTask(t, "scriptwriter")
	writeProdFile(t, it.dir, "renders/v.mp4", "x")
	for _, c := range []struct {
		action string
		body   map[string]any
	}{
		{"render-video", nil},
		{"render-still", map[string]any{"composition": "Main", "out": "renders/a.png"}},
		{"render-frames", map[string]any{"in": "renders/v.mp4"}},
	} {
		code, body := e.agentCall(t, c.action, it.body(c.body))
		if code != http.StatusForbidden || !strings.Contains(body, "peran ini tidak boleh memakai render") {
			t.Fatalf("%s: %d %s", c.action, code, body)
		}
	}
	if f.exists("log") || f.exists("ffmpeg") {
		t.Fatal("a process ran")
	}
	if _, err := os.Stat(filepath.Join(it.dir, "renders", "video.mp4")); err == nil {
		t.Fatal("output written")
	}
}

func TestFramesAllowedForReviewer(t *testing.T) {
	f := newFakeRender(t, fakeNPM, true)
	e := renderEnv(t, f)
	it := e.roleTask(t, "reviewer")
	writeProdFile(t, it.dir, "renders/v.mp4", "x")

	code, body := e.agentCall(t, "render-video", it.body(nil))
	if code != http.StatusForbidden {
		t.Fatalf("reviewer render-video: %d %s", code, body)
	}

	code, body = e.agentCall(t, "render-frames", it.body(map[string]any{"in": "renders/v.mp4"}))
	if code != http.StatusOK {
		t.Fatalf("frames: %d %s", code, body)
	}
	var r struct {
		Out string
		At  []float64
	}
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatal(err)
	}
	if r.Out != "renders/contact.png" || len(r.At) != 6 || r.At[0] <= 0 || r.At[5] >= 12.5 || r.At[1] <= r.At[0] {
		t.Fatalf("response %s", body)
	}
	if n := strings.Count(f.read(t, "ffmpeg"), "\n"); n != 6 {
		t.Fatalf("ffmpeg ran %d times", n)
	}
	raw, err := os.ReadFile(filepath.Join(it.dir, "renders", "contact.png"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stdpng.Decode(bytes.NewReader(raw)); err != nil {
		t.Fatal("contact sheet is not a PNG:", err)
	}
	if !e.hasArtifact(t, it.pid, "renders/contact.png", "tool:render") {
		t.Fatal("no contact artifact")
	}

	// Frames of a composition, at given seconds: frame = round(s × fps), at 0.25 scale.
	code, body = e.agentCall(t, "render-frames", it.body(map[string]any{"composition": "Main", "at": []float64{0, 1.5}, "out": "renders/c2.png"}))
	if code != http.StatusOK {
		t.Fatalf("composition frames: %d %s", code, body)
	}
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatal(err)
	}
	if r.Out != "renders/c2.png" || len(r.At) != 2 || r.At[0] != 0 || r.At[1] != 1.5 {
		t.Fatalf("response %s", body)
	}
	var arg struct {
		Mode   string
		Frames []int
		Scale  float64
	}
	if err := json.Unmarshal([]byte(f.read(t, "arg")), &arg); err != nil {
		t.Fatal(err)
	}
	if arg.Mode != "stills" || len(arg.Frames) != 2 || arg.Frames[1] != 45 || arg.Scale != 0.25 {
		t.Fatalf("arg %+v", arg)
	}
	if _, err := os.Stat(filepath.Join(it.dir, "renders", "c2.png")); err != nil {
		t.Fatal(err)
	}

	// Bounds on count and at.
	for _, b := range []map[string]any{
		{"in": "renders/v.mp4", "count": 13},
		{"in": "renders/v.mp4", "at": []float64{20}},
		{"composition": "Main", "at": []float64{5}},
		{"in": "renders/v.mp4", "composition": "Main"},
		{"in": "renders/none.mp4"},
	} {
		if code, body := e.agentCall(t, "render-frames", it.body(b)); code != http.StatusBadRequest {
			t.Fatalf("%v: %d %s", b, code, body)
		}
	}
	noRenderTemps(t, it.dir)
}

func TestRenderRejectsBadOut(t *testing.T) {
	f := newFakeRender(t, fakeNPM, true)
	e := renderEnv(t, f)
	it := e.roleTask(t, "composer")
	big := strings.Repeat("a", 64<<10)
	for _, c := range []struct {
		action string
		body   map[string]any
	}{
		{"render-video", map[string]any{"out": "../x.mp4"}},
		{"render-video", map[string]any{"out": "renders/../../x.mp4"}},
		{"render-video", map[string]any{"out": "/tmp/x.mp4"}},
		{"render-video", map[string]any{"out": "renders/x.mov"}},
		{"render-still", map[string]any{"composition": "Main", "out": "renders/x.mp4"}},
		{"render-still", map[string]any{"out": "renders/x.png"}},
		{"render-still", map[string]any{"composition": "Main"}},
		{"render-still", map[string]any{"composition": "Main", "out": "renders/x.png", "frame": -1}},
		{"render-frames", map[string]any{"in": "renders/x.mp4", "out": "renders/x.jpg"}},
		{"render-video", map[string]any{"props": []int{1}}},
		{"render-video", map[string]any{"props": map[string]any{"s": big}}},
		{"render-video", map[string]any{"composition": "Main;rm"}},
	} {
		code, body := e.agentCall(t, c.action, it.body(c.body))
		if code != http.StatusBadRequest {
			t.Fatalf("%s %v: %d %s", c.action, c.body, code, body)
		}
	}
	if f.exists("log") {
		t.Fatal("a render ran")
	}
}

func TestRenderNotReady(t *testing.T) {
	want := `Remotion belum disiapkan; tekan "Siapkan Remotion" di halaman Agent`
	check := func(e *prodEnv) {
		t.Helper()
		it := e.roleTask(t, "composer")
		code, body := e.agentCall(t, "render-video", it.body(nil))
		var r struct{ Error string }
		_ = json.Unmarshal([]byte(body), &r)
		if code != http.StatusBadRequest || r.Error != want {
			t.Fatalf("not ready: %d %s", code, body)
		}
	}
	f := newFakeRender(t, fakeNPM, false)
	check(renderEnv(t, f))
	if f.exists("log") {
		t.Fatal("a render ran")
	}
	check(renderEnv(t, nil))
}

func TestRenderRunsOneAtATime(t *testing.T) {
	f := newFakeRender(t, fakeNPM, true)
	e := renderEnv(t, f)
	it := e.roleTask(t, "composer")
	f.touch(t, "slow")
	type res struct {
		code int
		body string
	}
	out := make(chan res, 2)
	for _, name := range []string{"a", "b"} {
		go func() {
			c, b := e.agentCall(t, "render-still", it.body(map[string]any{"composition": "Main", "out": "renders/" + name + ".png"}))
			out <- res{c, b}
		}()
	}
	for range 2 {
		r := <-out
		if r.code != http.StatusOK {
			t.Fatalf("render-still: %d %s", r.code, r.body)
		}
	}
	if log := f.read(t, "log"); log != "start\nend\nstart\nend\n" {
		t.Fatalf("renders overlapped: %q", log)
	}
}

func TestRenderDroppedWhenStoppedMidCall(t *testing.T) {
	old := renderWatchEvery
	renderWatchEvery = 50 * time.Millisecond
	t.Cleanup(func() { renderWatchEvery = old })
	f := newFakeRender(t, fakeNPM, true)
	e := renderEnv(t, f)
	it := e.roleTask(t, "composer")
	f.touch(t, "hold")
	t.Cleanup(func() { os.Remove(filepath.Join(f.dir, "hold")) })

	type res struct {
		code int
		body string
	}
	out := make(chan res, 1)
	go func() {
		c, b := e.agentCall(t, "render-video", it.body(nil))
		out <- res{c, b}
	}()
	waitFor(t, "render started", func() bool { return f.exists("started") })
	if code, body := e.do(t, "POST", "/api/tasks/"+it.id+"/stop", nil); code != http.StatusNoContent {
		t.Fatalf("stop: %d %s", code, body)
	}
	select {
	case r := <-out:
		if r.code != http.StatusConflict {
			t.Fatalf("render after stop: %d %s", r.code, r.body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("render kept running after the task stopped")
	}
	if e.hasArtifact(t, it.pid, "renders/video.mp4", "tool:render") {
		t.Fatal("artifact recorded for a stopped task")
	}
	if _, err := os.Stat(filepath.Join(it.dir, "renders", "video.mp4")); err == nil {
		t.Fatal("output written for a stopped task")
	}
	noRenderTemps(t, it.dir)
}

func TestProductionGetsRemotionFolder(t *testing.T) {
	f := newFakeRender(t, fakeNPM, false)
	e := renderEnv(t, f)
	it := e.roleTask(t, "composer")
	if _, err := os.Stat(filepath.Join(it.dir, "remotion", "src", "index.ts")); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(filepath.Join(it.dir, "remotion", "node_modules")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("node_modules link: %v %v", fi, err)
	}
	other := e.roleTask(t, "researcher")
	ents, err := os.ReadDir(filepath.Join(other.dir, "remotion"))
	if err != nil || len(ents) != 0 {
		t.Fatalf("remotion of a team without Composer: %v %v", ents, err)
	}
}

// TestProductionCreatedWithoutTemplate: a template that failed to install
// does not keep a Composer team's production from being created; render
// refuses later.
func TestProductionCreatedWithoutTemplate(t *testing.T) {
	f := newFakeRender(t, fakeNPM, false)
	missing := &fakeRender{m: &render.Manager{Home: t.TempDir(), NodeBin: f.m.NodeBin}, dir: f.dir}
	e := renderEnv(t, missing)
	it := e.roleTask(t, "composer")
	code, body := e.agentCall(t, "render-video", it.body(nil))
	if code != http.StatusBadRequest || !strings.Contains(body, "Remotion belum disiapkan") {
		t.Fatalf("render without template: %d %s", code, body)
	}
}

func TestRemotionSetupAPI(t *testing.T) {
	f := newFakeRender(t, "", false)
	writeScript(t, filepath.Join(filepath.Dir(f.m.NodeBin), "npm"), `touch "`+filepath.Join(f.dir, "npm-started")+`"
while [ ! -f "`+filepath.Join(f.dir, "npm-release")+`" ]; do sleep 0.05; done
mkdir -p node_modules
`)
	e := renderEnv(t, f)
	status := func() map[string]any {
		t.Helper()
		code, body := e.do(t, "GET", "/api/remotion", nil)
		wantCode(t, "status", code, body, 200)
		return decode[map[string]any](t, body)
	}
	if s := status(); s["node"] != "v20.1.0" || s["state"] != "absent" || s["log"] == nil {
		t.Fatalf("status %v", s)
	}
	code, body := e.do(t, "POST", "/api/remotion/setup", nil)
	wantCode(t, "setup", code, body, 202)
	waitFor(t, "npm started", func() bool { return f.exists("npm-started") })
	if s := status(); s["state"] != "installing" {
		t.Fatalf("status %v", s)
	}
	code, body = e.do(t, "POST", "/api/remotion/setup", nil)
	wantCode(t, "setup again", code, body, 409)
	f.touch(t, "npm-release")
	waitFor(t, "ready", func() bool { return status()["state"] == "ready" })

	// No Node: refused up front.
	noNode := renderEnv(t, &fakeRender{m: &render.Manager{Home: t.TempDir(), NodeBin: filepath.Join(t.TempDir(), "node")}})
	code, body = noNode.do(t, "POST", "/api/remotion/setup", nil)
	wantCode(t, "no node", code, body, 400)
	if !strings.Contains(string(body), "Node.js 18 atau lebih baru dibutuhkan") {
		t.Fatalf("no node: %s", body)
	}
	// No Render at all.
	none := renderEnv(t, nil)
	code, body = none.do(t, "POST", "/api/remotion/setup", nil)
	wantCode(t, "no render", code, body, 400)
}

func TestRenderTimeout504(t *testing.T) {
	old := renderStillTimeout
	renderStillTimeout = 400 * time.Millisecond
	t.Cleanup(func() { renderStillTimeout = old })
	f := newFakeRender(t, fakeNPM, true)
	e := renderEnv(t, f)
	it := e.roleTask(t, "composer")
	f.touch(t, "hold")
	t.Cleanup(func() { os.Remove(filepath.Join(f.dir, "hold")) })
	code, body := e.agentCall(t, "render-still", it.body(map[string]any{"composition": "Main", "out": "renders/a.png"}))
	if code != http.StatusGatewayTimeout || !strings.Contains(body, "alat kehabisan waktu") {
		t.Fatalf("timeout: %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(it.dir, "renders", "a.png")); err == nil {
		t.Fatal("output written after timeout")
	}
	noRenderTemps(t, it.dir)
}

// TestSetupRefusedWhileRenderBusy: setup reinstalls the node_modules every
// render uses, so it is refused while a render runs or waits for its turn.
func TestSetupRefusedWhileRenderBusy(t *testing.T) {
	f := newFakeRender(t, fakeNPM, true)
	e := renderEnv(t, f)
	it := e.roleTask(t, "composer")
	f.touch(t, "hold")
	t.Cleanup(func() { os.Remove(filepath.Join(f.dir, "hold")) })
	type res struct {
		code int
		body string
	}
	out := make(chan res, 2)
	for _, name := range []string{"a", "b"} {
		go func() {
			c, b := e.agentCall(t, "render-still", it.body(map[string]any{"composition": "Main", "out": "renders/" + name + ".png"}))
			out <- res{c, b}
		}()
	}
	waitFor(t, "render started", func() bool { return f.exists("started") })
	waitFor(t, "second render queued", func() bool {
		e.srv.setupMu.Lock()
		defer e.srv.setupMu.Unlock()
		return e.srv.renderBusy == 2
	})
	code, body := e.do(t, "POST", "/api/remotion/setup", nil)
	wantCode(t, "setup during render", code, body, 409)
	if !strings.Contains(string(body), "render sedang berjalan") {
		t.Fatalf("setup during render: %s", body)
	}
	os.Remove(filepath.Join(f.dir, "hold"))
	for range 2 {
		if r := <-out; r.code != http.StatusOK {
			t.Fatalf("render-still: %d %s", r.code, r.body)
		}
	}
	// Once no render is busy, setup may run again.
	code, body = e.do(t, "POST", "/api/remotion/setup", nil)
	wantCode(t, "setup after render", code, body, 202)
	waitFor(t, "ready", func() bool { return f.m.Ready() == nil })
}

// TestRenderRefusedWhileSetupRuns: a render asked for during setup is
// refused at once and never starts node.
func TestRenderRefusedWhileSetupRuns(t *testing.T) {
	f := newFakeRender(t, fakeNPM, true)
	writeScript(t, filepath.Join(filepath.Dir(f.m.NodeBin), "npm"), `touch "`+filepath.Join(f.dir, "npm-started")+`"
while [ ! -f "`+filepath.Join(f.dir, "npm-release")+`" ]; do sleep 0.05; done
mkdir -p node_modules
`)
	e := renderEnv(t, f)
	it := e.roleTask(t, "composer")
	t.Cleanup(func() { f.touch(t, "npm-release") })
	code, body := e.do(t, "POST", "/api/remotion/setup", nil)
	wantCode(t, "setup", code, body, 202)
	waitFor(t, "npm started", func() bool { return f.exists("npm-started") })
	code2, body2 := e.agentCall(t, "render-still", it.body(map[string]any{"composition": "Main", "out": "renders/a.png"}))
	if code2 != http.StatusBadRequest || !strings.Contains(body2, "setup Remotion sedang berjalan") {
		t.Fatalf("render during setup: %d %s", code2, body2)
	}
	if f.exists("log") {
		t.Fatal("a render ran during setup")
	}
	f.touch(t, "npm-release")
	waitFor(t, "ready", func() bool { return f.m.Ready() == nil })
	waitFor(t, "setup over", func() bool {
		e.srv.setupMu.Lock()
		defer e.srv.setupMu.Unlock()
		return !e.srv.setupRunning
	})
	code2, body2 = e.agentCall(t, "render-still", it.body(map[string]any{"composition": "Main", "out": "renders/a.png"}))
	if code2 != http.StatusOK {
		t.Fatalf("render after setup: %d %s", code2, body2)
	}
}

// TestCloseWaitsForRenderKill: Close returns only once a render in flight
// is killed, even when node ignores SIGTERM until the SIGKILL escalation.
func TestCloseWaitsForRenderKill(t *testing.T) {
	f := newFakeRender(t, fakeNPM, true)
	e := renderEnv(t, f)
	it := e.roleTask(t, "composer")
	f.touch(t, "hold")
	f.touch(t, "stubborn")
	t.Cleanup(func() { os.Remove(filepath.Join(f.dir, "hold")) })
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.agentCall(t, "render-video", it.body(nil))
	}()
	waitFor(t, "render started", func() bool { return f.exists("started") && f.exists("pid") })
	pid, err := strconv.Atoi(strings.TrimSpace(f.read(t, "pid")))
	if err != nil {
		t.Fatal(err)
	}
	e.srv.Close()
	if processAlive(pid) {
		killProcess(pid)
		t.Fatal("render process still alive after Close")
	}
	<-done
	noRenderTemps(t, it.dir)
	// A closed server starts no render.
	code, body := e.agentCall(t, "render-video", it.body(nil))
	if code == http.StatusOK {
		t.Fatalf("render after Close: %d %s", code, body)
	}
}

func TestRenderProbeAllowedForReviewer(t *testing.T) {
	f := newFakeRender(t, fakeNPM, true)
	e := renderEnv(t, f)
	it := e.roleTask(t, "reviewer")
	writeProdFile(t, it.dir, "renders/v.mp4", "x")

	code, body := e.agentCall(t, "render-probe", it.body(map[string]any{"in": "renders/v.mp4"}))
	if code != http.StatusOK {
		t.Fatalf("probe: %d %s", code, body)
	}
	var r struct {
		Seconds, FPS           float64
		Width, Height          int
		VideoCodec, AudioCodec string
		HasAudio               bool
	}
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatal(err)
	}
	if r.Seconds != 12.5 || r.Width != 1080 || r.Height != 1920 || r.FPS != 30 || r.VideoCodec != "h264" || r.AudioCodec != "" || r.HasAudio {
		t.Fatalf("response %s", body)
	}

	// With an audio stream hasAudio is true.
	writeScript(t, filepath.Join(f.m.Home, "remotion-template", "node_modules", ".bin", "remotion"), `echo '{"streams":[{"codec_type":"video","codec_name":"h264","width":1080,"height":1920,"r_frame_rate":"30/1"},{"codec_type":"audio","codec_name":"aac"}],"format":{"duration":"12.5"}}'
`)
	code, body = e.agentCall(t, "render-probe", it.body(map[string]any{"in": "renders/v.mp4"}))
	if code != http.StatusOK || !strings.Contains(body, `"hasAudio":true`) || !strings.Contains(body, `"audioCodec":"aac"`) {
		t.Fatalf("probe with audio: %d %s", code, body)
	}
}

func TestRenderProbeForbiddenForNarrator(t *testing.T) {
	f := newFakeRender(t, fakeNPM, true)
	e := renderEnv(t, f)
	it := e.roleTask(t, "scriptwriter")
	writeProdFile(t, it.dir, "renders/v.mp4", "x")
	code, body := e.agentCall(t, "render-probe", it.body(map[string]any{"in": "renders/v.mp4"}))
	if code != http.StatusForbidden || !strings.Contains(body, "peran ini tidak boleh memakai render") {
		t.Fatalf("probe: %d %s", code, body)
	}
}

func TestRenderProbeRejectsOutsidePath(t *testing.T) {
	f := newFakeRender(t, fakeNPM, true)
	e := renderEnv(t, f)
	it := e.roleTask(t, "reviewer")
	for _, in := range []string{"../x.mp4", "/etc/passwd", "renders/none.mp4", "", "renders"} {
		if code, body := e.agentCall(t, "render-probe", it.body(map[string]any{"in": in})); code != http.StatusBadRequest {
			t.Fatalf("%q: %d %s", in, code, body)
		}
	}
}

func TestRenderProbeNeedsRemotion(t *testing.T) {
	check := func(e *prodEnv) {
		t.Helper()
		it := e.roleTask(t, "reviewer")
		writeProdFile(t, it.dir, "renders/v.mp4", "x")
		code, body := e.agentCall(t, "render-probe", it.body(map[string]any{"in": "renders/v.mp4"}))
		if code != http.StatusConflict || !strings.Contains(body, "Remotion belum disiapkan") {
			t.Fatalf("not ready: %d %s", code, body)
		}
	}
	check(renderEnv(t, newFakeRender(t, fakeNPM, false)))
	check(renderEnv(t, nil))
}

func TestRenderProbeUnreadableMedia(t *testing.T) {
	f := newFakeRender(t, fakeNPM, true)
	e := renderEnv(t, f)
	it := e.roleTask(t, "reviewer")
	writeProdFile(t, it.dir, "renders/bad.mp4", "bukan video")
	writeScript(t, filepath.Join(f.m.Home, "remotion-template", "node_modules", ".bin", "remotion"), "echo 'Invalid data found' >&2\nexit 1\n")
	code, body := e.agentCall(t, "render-probe", it.body(map[string]any{"in": "renders/bad.mp4"}))
	var r struct{ Error string }
	_ = json.Unmarshal([]byte(body), &r)
	if code != http.StatusBadRequest || r.Error != "file media tidak bisa dibaca" {
		t.Fatalf("unreadable: %d %s", code, body)
	}
}

func TestRenderGPUSetting(t *testing.T) {
	f := newFakeRender(t, fakeNPM, true)
	e := renderEnv(t, f)
	it := e.roleTask(t, "composer")
	renderArg := func() string {
		t.Helper()
		code, body := e.agentCall(t, "render-video", it.body(map[string]any{}))
		if code != http.StatusOK {
			t.Fatalf("render-video: %d %s", code, body)
		}
		return f.read(t, "arg")
	}
	// Off by default: render.mjs gets no gpu flag.
	if arg := renderArg(); strings.Contains(arg, `"gpu"`) {
		t.Fatalf("gpu sent while off: %s", arg)
	}
	code, body := e.do(t, "PUT", "/api/settings", map[string]string{"render.gpu": "on"})
	wantCode(t, "settings", code, body, 204)
	if arg := renderArg(); !strings.Contains(arg, `"gpu":true`) {
		t.Fatalf("gpu not sent while on: %s", arg)
	}
	code, body = e.do(t, "PUT", "/api/settings", map[string]string{"render.gpu": ""})
	wantCode(t, "settings off", code, body, 204)
	if arg := renderArg(); strings.Contains(arg, `"gpu"`) {
		t.Fatalf("gpu sent after turning off: %s", arg)
	}
	code, body = e.do(t, "GET", "/api/remotion", nil)
	wantCode(t, "status", code, body, 200)
	if s := decode[map[string]any](t, body); s["gpuSupported"] != (runtime.GOOS == "darwin") {
		t.Fatalf("gpuSupported %v", s["gpuSupported"])
	}
}
