package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"openace/internal/agent"
	"openace/internal/pipeline"
	"openace/internal/store"
)

// openaceBin is the openace binary built for these tests: task scripts run
// it as "$OPENACE_BIN" to report, ask and put artifacts.
var openaceBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "oabin")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	openaceBin = filepath.Join(dir, "openace")
	out, err := exec.Command("go", "build", "-o", openaceBin, "openace/cmd/openace").CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "build openace: %v\n%s", err, out)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// prodEnv is a server with a pipeline, the hook/agent socket served, and
// task sessions running scripts[profile name] with /bin/sh -c (scripts[""]
// for any other profile).
type prodEnv struct {
	*testEnv
	sock string
}

func newProdEnv(t *testing.T, scripts map[string]string, edit func(*Config)) *prodEnv {
	t.Helper()
	needsSh(t)
	dir, err := os.MkdirTemp("", "oa")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s.sock")
	e := newEnvWith(t, func(c *Config) {
		c.Bin = openaceBin
		c.LaunchOverride = func(p store.AgentProfile, _ string) agent.Launch {
			s, ok := scripts[p.Name]
			if !ok {
				s = scripts[""]
			}
			return agent.Launch{Argv: []string{"/bin/sh", "-c", s}}
		}
		if edit != nil {
			edit(c)
		}
	})
	e.mgr.Socket = sock
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- e.srv.ServeHooks(ln) }()
	t.Cleanup(func() {
		ln.Close()
		<-served
	})
	return &prodEnv{testEnv: e, sock: sock}
}

func (e *testEnv) namedProfile(t *testing.T, name, agentID string) string {
	t.Helper()
	code, body := e.do(t, "POST", "/api/profiles", map[string]any{"name": name, "agentId": agentID})
	if code != http.StatusCreated {
		t.Fatalf("create profile: %d %s", code, body)
	}
	var p struct{ ID string }
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

type prodResp struct {
	Production map[string]any   `json:"production"`
	Tasks      []map[string]any `json:"tasks"`
	Artifacts  []map[string]any `json:"artifacts"`
}

// createProduction makes a tim-uji production whose researcher runs
// profile research and scriptwriter profile script.
func (e *testEnv) createProduction(t *testing.T, research, script string) prodResp {
	t.Helper()
	code, body := e.do(t, "POST", "/api/productions", map[string]any{
		"title": "Lebah", "brief": "kenapa lebah menari", "teamId": "tim-uji",
		"platforms": []string{"tiktok"}, "roles": map[string]string{"researcher": research, "scriptwriter": script},
		"language": "id", // a fixed code keeps caption and alignment tests independent of the API default
	})
	if code != http.StatusCreated {
		t.Fatalf("create production: %d %s", code, body)
	}
	var r prodResp
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func (e *testEnv) production(t *testing.T, id string) prodResp {
	t.Helper()
	code, body := e.do(t, "GET", "/api/productions/"+id, nil)
	if code != http.StatusOK {
		t.Fatalf("get production: %d %s", code, body)
	}
	var r prodResp
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func (e *testEnv) task(t *testing.T, id string) map[string]any {
	t.Helper()
	code, body := e.do(t, "GET", "/api/tasks/"+id, nil)
	if code != http.StatusOK {
		t.Fatalf("get task: %d %s", code, body)
	}
	var r struct {
		Task   map[string]any   `json:"task"`
		Events []map[string]any `json:"events"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatal(err)
	}
	if r.Events == nil {
		t.Fatalf("events null: %s", body)
	}
	return r.Task
}

// waitTask polls task id until ok accepts it.
func (e *testEnv) waitTask(t *testing.T, id string, what string, ok func(map[string]any) bool) map[string]any {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		tk := e.task(t, id)
		if ok(tk) {
			return tk
		}
		if time.Now().After(deadline) {
			e.dumpLogs(t)
			t.Fatalf("task %s never %s: %v", id, what, tk)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (e *testEnv) waitStatus(t *testing.T, id, status string) map[string]any {
	t.Helper()
	return e.waitTask(t, id, status, func(tk map[string]any) bool { return tk["status"] == status })
}

// dumpLogs prints every live session's terminal, to see why a script failed.
func (e *testEnv) dumpLogs(t *testing.T) {
	t.Helper()
	for _, s := range e.mgr.List() {
		backlog, _, cancel := s.Subscribe()
		cancel()
		t.Logf("session %s (%s):\n%s", s.ID(), s.State(), backlog)
	}
}

// agentCall posts body to /agent/<action> on the socket.
func (e *prodEnv) agentCall(t *testing.T, action string, body map[string]any) (int, string) {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", e.sock)
		},
	}}
	b, _ := json.Marshal(body)
	res, err := client.Post("http://openace/agent/"+action, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(res.Body)
	return res.StatusCode, buf.String()
}

const sleepScript = "sleep 30"

func TestProductionFlowEndToEnd(t *testing.T) {
	e := newProdEnv(t, map[string]string{
		"research": `set -e
mkdir -p research
echo "# temuan" > research/research.md
"$OPENACE_BIN" artifact put research/research.md --kind riset
"$OPENACE_BIN" task show | grep -q Researcher
"$OPENACE_BIN" report --outcome done --note beres
sleep 30`,
		"script": `set -e
echo naskah > script/script.md
echo '[]' > script/storyboard.json
"$OPENACE_BIN" artifact put script/script.md
"$OPENACE_BIN" artifact put script/storyboard.json
"$OPENACE_BIN" artifact list | grep -q "research/research.md v1"
"$OPENACE_BIN" report --outcome done`,
	}, nil)
	events := e.dial(t, "/api/events")
	defer events.CloseNow()

	r := e.createProduction(t, e.namedProfile(t, "research", "claude"), e.namedProfile(t, "script", "codex"))
	pid := r.Production["id"].(string)
	if len(r.Tasks) != 2 || r.Production["language"] != "id" || r.Production["status"] != "active" {
		t.Fatalf("created %+v", r)
	}
	research := r.Tasks[0]
	if research["stageId"] != "research" || research["roleName"] != "Researcher" || research["status"] != "running" ||
		research["column"] != "dikerjakan" || research["sessionId"] == "" {
		t.Fatalf("research task %v", research)
	}
	if deps, ok := r.Tasks[1]["dependsOn"].([]any); !ok || len(deps) != 1 || deps[0] != research["id"] {
		t.Fatalf("script task deps %v", r.Tasks[1]["dependsOn"])
	}
	if research["dependsOn"] == nil {
		t.Fatalf("dependsOn null: %v", research)
	}

	deadline := time.Now().Add(20 * time.Second)
	var got prodResp
	for {
		got = e.production(t, pid)
		if got.Production["status"] == "done" {
			break
		}
		if time.Now().After(deadline) {
			e.dumpLogs(t)
			t.Fatalf("production never done: %+v", got)
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, tk := range got.Tasks {
		if tk["status"] != "done" || tk["column"] != "selesai" {
			t.Fatalf("task %v", tk)
		}
	}
	paths := map[string]map[string]any{}
	for _, a := range got.Artifacts {
		paths[a["path"].(string)] = a
	}
	a := paths["research/research.md"]
	if len(paths) != 3 || a == nil || a["version"] != float64(1) || a["kind"] != "riset" ||
		a["origin"] != "task:"+research["id"].(string) || a["taskId"] != research["id"] {
		t.Fatalf("artifacts %v", got.Artifacts)
	}
	counts, _ := got.Production["taskCounts"].(map[string]any)
	if counts["selesai"] != float64(2) {
		t.Fatalf("taskCounts %v", got.Production["taskCounts"])
	}

	// The task's history has the report and the artifact.
	code, body := e.do(t, "GET", "/api/tasks/"+research["id"].(string), nil)
	if code != 200 || !strings.Contains(string(body), `"kind":"artifact"`) || !strings.Contains(string(body), "Done: beres") {
		t.Fatalf("task: %d %s", code, body)
	}

	// The list shows it too.
	code, body = e.do(t, "GET", "/api/productions", nil)
	var list []map[string]any
	if code != 200 || json.Unmarshal(body, &list) != nil || len(list) != 1 || list[0]["status"] != "done" {
		t.Fatalf("list: %d %s", code, body)
	}

	// The file is served.
	code, body = e.do(t, "GET", "/api/productions/"+pid+"/files/research/research.md", nil)
	if code != 200 || string(body) != "# temuan\n" {
		t.Fatalf("file: %d %q", code, body)
	}

	// Task events went out on /api/events, typed.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	seen := map[string]bool{}
	for !seen["task"] || !seen["production"] || !seen["session"] {
		_, b, err := events.Read(ctx)
		if err != nil {
			t.Fatalf("events (saw %v): %v", seen, err)
		}
		var m struct {
			Type string          `json:"type"`
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(b, &m); err != nil || len(m.Data) == 0 {
			t.Fatalf("event %s: %v", b, err)
		}
		seen[m.Type] = true
	}
}

func TestCreateProductionValidation(t *testing.T) {
	oldLock := lockAssets
	lockAssets = nil
	t.Cleanup(func() { lockAssets = oldLock })
	e := newProdEnv(t, map[string]string{"": sleepScript}, nil)
	p := e.profile(t, "claude")
	roles := map[string]string{"researcher": p, "scriptwriter": p}
	base := func() map[string]any {
		return map[string]any{"title": "x", "brief": "b", "teamId": "tim-uji", "platforms": []string{"instagram"}, "roles": roles}
	}
	for name, edit := range map[string]func(map[string]any){
		"blank title":  func(m map[string]any) { m["title"] = "  " },
		"bad team":     func(m map[string]any) { m["teamId"] = "nope" },
		"bad platform": func(m map[string]any) { m["platforms"] = []string{"tiktok", "myspace"} },
		"missing role": func(m map[string]any) { m["roles"] = map[string]string{"researcher": p} },
		"unknown profile": func(m map[string]any) {
			m["roles"] = map[string]string{"researcher": p, "scriptwriter": "nope"}
		},
		"assets without library": func(m map[string]any) { m["assetIds"] = []string{"a1"} },
	} {
		m := base()
		edit(m)
		code, body := e.do(t, "POST", "/api/productions", m)
		var er struct{ Error string }
		if code != http.StatusBadRequest || json.Unmarshal(body, &er) != nil || er.Error == "" {
			t.Fatalf("%s: %d %s, want 400", name, code, body)
		}
	}
	// The analysis teams belong to Master Data only.
	for _, team := range []string{"analisis-copywriting", "analisis-visual"} {
		m := base()
		m["teamId"] = team
		m["roles"] = map[string]string{"copy-analyst": p, "visual-analyst": p}
		code, body := e.do(t, "POST", "/api/productions", m)
		if code != http.StatusBadRequest || !strings.Contains(string(body), "analysis teams are only for Master Data") {
			t.Fatalf("%s: %d %s, want 400", team, code, body)
		}
	}
	if code, body := e.do(t, "GET", "/api/productions", nil); code != 200 || strings.TrimSpace(string(body)) != "[]" {
		t.Fatalf("list after rejects: %d %s", code, body)
	}
	for _, path := range []string{"/api/productions/nope", "/api/tasks/nope", "/api/productions/nope/files/brief.md"} {
		if code, _ := e.do(t, "GET", path, nil); code != http.StatusNotFound {
			t.Fatalf("%s: %d, want 404", path, code)
		}
	}
}

func TestRetryAndStopRoutes(t *testing.T) {
	// The owner's stop must not wait for the report grace.
	old := stopGrace
	stopGrace = time.Hour
	t.Cleanup(func() { stopGrace = old })
	e := newProdEnv(t, map[string]string{"": sleepScript}, nil)
	p := e.profile(t, "claude")
	r := e.createProduction(t, p, p)
	tid := r.Tasks[0]["id"].(string)
	sid := r.Tasks[0]["sessionId"].(string)

	if code, _ := e.do(t, "POST", "/api/tasks/"+tid+"/retry", map[string]any{}); code != http.StatusConflict {
		t.Fatalf("retry running: %d, want 409", code)
	}
	if code, body := e.do(t, "POST", "/api/tasks/"+tid+"/stop", nil); code != http.StatusNoContent {
		t.Fatalf("stop: %d %s", code, body)
	}
	tk := e.task(t, tid)
	if tk["status"] != "failed" || tk["note"] != "stopped by the owner" || tk["column"] != "gagal" {
		t.Fatalf("stopped task %v", tk)
	}
	if code, _ := e.do(t, "POST", "/api/tasks/"+tid+"/stop", nil); code != http.StatusConflict {
		t.Fatalf("stop twice: %d, want 409", code)
	}
	// The session is killed at once, not after the grace.
	sess, ok := e.mgr.Get(sid)
	if ok {
		select {
		case <-sess.Done():
		case <-time.After(10 * time.Second):
			t.Fatal("stopped task's session still running")
		}
	}

	if code, _ := e.do(t, "POST", "/api/tasks/"+tid+"/retry", map[string]any{"profileId": "nope"}); code != http.StatusBadRequest {
		t.Fatalf("retry unknown profile: %d, want 400", code)
	}
	other := e.profile(t, "codex")
	if code, body := e.do(t, "POST", "/api/tasks/"+tid+"/retry", map[string]any{"profileId": other}); code != http.StatusNoContent {
		t.Fatalf("retry: %d %s", code, body)
	}
	tk = e.task(t, tid)
	if tk["status"] != "running" || tk["attempt"] != float64(2) || tk["profileId"] != other || tk["sessionId"] == sid || tk["sessionId"] == "" {
		t.Fatalf("retried task %v", tk)
	}
	// An empty body works too.
	e.do(t, "POST", "/api/tasks/"+tid+"/stop", nil)
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/tasks/"+tid+"/retry", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("retry without body: %d", res.StatusCode)
	}

	for _, path := range []string{"/api/tasks/nope/retry", "/api/tasks/nope/stop"} {
		if code, _ := e.do(t, "POST", path, map[string]any{}); code != http.StatusNotFound {
			t.Fatalf("%s: %d, want 404", path, code)
		}
	}
}

func TestAnswerInjectsIntoPTY(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": `"$OPENACE_BIN" ask "warna apa?" || exit 9
read x; echo got:$x; sleep 30`}, nil)
	p := e.profile(t, "claude")
	r := e.createProduction(t, p, p)
	tid := r.Tasks[0]["id"].(string)

	tk := e.waitStatus(t, tid, "needs_you")
	if tk["question"] != "warna apa?" || tk["column"] != "butuh_kamu" {
		t.Fatalf("asking task %v", tk)
	}
	if code, _ := e.do(t, "POST", "/api/tasks/"+tid+"/answer", map[string]any{"text": " "}); code != http.StatusBadRequest {
		t.Fatalf("empty answer: %d, want 400", code)
	}
	long := strings.Repeat("a", pipeline.MaxAnswerBytes+1)
	if code, body := e.do(t, "POST", "/api/tasks/"+tid+"/answer", map[string]any{"text": long}); code != http.StatusBadRequest ||
		!strings.Contains(string(body), "answer too long") {
		t.Fatalf("long answer: %d %s, want 400", code, body)
	}
	c := e.dial(t, "/api/sessions/"+tk["sessionId"].(string)+"/term")
	defer c.CloseNow()
	if code, body := e.do(t, "POST", "/api/tasks/"+tid+"/answer", map[string]any{"text": "biru"}); code != http.StatusNoContent {
		t.Fatalf("answer: %d %s", code, body)
	}
	readUntil(t, c, "got:biru")
	tk = e.task(t, tid)
	if tk["status"] != "running" || tk["question"] != "" {
		t.Fatalf("answered task %v", tk)
	}
	if code, _ := e.do(t, "POST", "/api/tasks/"+tid+"/answer", map[string]any{"text": "lagi"}); code != http.StatusConflict {
		t.Fatalf("answer while running: %d, want 409", code)
	}
	if code, _ := e.do(t, "POST", "/api/tasks/nope/answer", map[string]any{"text": "x"}); code != http.StatusNotFound {
		t.Fatalf("answer unknown: %d, want 404", code)
	}
}

// A needs_you task without a question takes an answer too; once its session
// ended, the task keeps the session ID (for the saved log) but takes no
// answer.
func TestAnswerWithoutQuestionAndEndedSession(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": `"$OPENACE_BIN" report --outcome partly --note setengah || exit 9
read x; echo got:$x
"$OPENACE_BIN" report --outcome blocked --note "butuh akses" || exit 8`}, nil)
	p := e.profile(t, "claude")
	r := e.createProduction(t, p, p)
	tid := r.Tasks[0]["id"].(string)

	tk := e.waitStatus(t, tid, "needs_you")
	sid := tk["sessionId"].(string)
	if tk["question"] != "" || tk["column"] != "butuh_kamu" {
		t.Fatalf("partly task %v", tk)
	}
	c := e.dial(t, "/api/sessions/"+sid+"/term")
	defer c.CloseNow()
	if code, body := e.do(t, "POST", "/api/tasks/"+tid+"/answer", map[string]any{"text": "lanjut"}); code != http.StatusNoContent {
		t.Fatalf("answer: %d %s", code, body)
	}
	readUntil(t, c, "got:lanjut")
	tk = e.waitTask(t, tid, "ended in needs_you", func(tk map[string]any) bool {
		return tk["status"] == "needs_you" && strings.HasSuffix(tk["note"].(string), "session ended")
	})
	if tk["sessionId"] != sid || tk["sessionState"] != "" || tk["column"] != "butuh_kamu" || tk["note"] != "butuh akses; session ended" {
		t.Fatalf("ended task %v", tk)
	}
	if code, _ := e.do(t, "POST", "/api/tasks/"+tid+"/answer", map[string]any{"text": "halo"}); code != http.StatusConflict {
		t.Fatalf("answer to ended session: %d, want 409", code)
	}
}

// After Close the server starts no task session: the task stays queued for
// the next start, and the Manager has nothing CloseAll could miss.
func TestStartTaskRefusedAfterClose(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": sleepScript}, nil)
	p := e.profile(t, "claude")
	e.srv.Close()
	if _, err := (starter{e.srv}).StartTask(store.Task{ID: "t", ProfileID: p}, store.Production{Dir: t.TempDir()}, "x"); !errors.Is(err, pipeline.ErrUnavailable) {
		t.Fatalf("StartTask after Close: %v", err)
	}
	r := e.createProduction(t, p, p)
	if st := r.Tasks[0]["status"]; st != "queued" {
		t.Fatalf("task after Close: %v", r.Tasks[0])
	}
	if n := len(e.mgr.List()); n != 0 {
		t.Fatalf("%d sessions started after Close", n)
	}
}

func TestWriteWithinTimesOut(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	start := time.Now()
	err := writeWithin(func([]byte) error { <-block; return nil }, []byte("x"), 50*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "session does not accept input") {
		t.Fatalf("blocked write: %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %v", d)
	}
	want := errors.New("rusak")
	if err := writeWithin(func([]byte) error { return want }, []byte("x"), time.Second); err != want {
		t.Fatalf("write error: %v", err)
	}
	if err := writeWithin(func([]byte) error { return nil }, []byte("x"), time.Second); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// A line typed into a TUI goes in two writes, the text and then the Enter
// after submitDelay: in one burst, Claude Code takes the \r of a long text
// as part of a paste and never submits it.
func TestWriteWithinSubmitsSeparately(t *testing.T) {
	old := submitDelay
	submitDelay = 10 * time.Millisecond
	t.Cleanup(func() { submitDelay = old })
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"jawaban panjang\r", []string{"jawaban panjang", "\r"}},
		{"\r", []string{"\r"}},
		{"x", []string{"x"}},
	} {
		var got []string
		rec := func(p []byte) error { got = append(got, string(p)); return nil }
		if err := writeWithin(rec, []byte(c.in), time.Second); err != nil {
			t.Fatalf("%q: %v", c.in, err)
		}
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Fatalf("%q: writes %q, want %q", c.in, got, c.want)
		}
	}
	want := errors.New("rusak")
	n := 0
	fail := func([]byte) error { n++; return want }
	if err := writeWithin(fail, []byte("teks\r"), time.Second); err != want || n != 1 {
		t.Fatalf("failed text write: %v after %d writes", err, n)
	}
}

func TestFilesRejectsTraversal(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": sleepScript}, nil)
	p := e.profile(t, "claude")
	r := e.createProduction(t, p, p)
	pid := r.Production["id"].(string)
	got := e.production(t, pid)
	task := got.Tasks[0]
	dir := filepath.Join(realHome(t), "productions", pid)
	if err := os.WriteFile(filepath.Join(dir, "research", "ok.md"), []byte("halo"), 0o644); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(secret, []byte("rahasia"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(dir, "research", "link.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(secret), filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}

	res, err := http.Get(e.ts.URL + "/api/productions/" + pid + "/files/research/ok.md")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/markdown; charset=utf-8" ||
		res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("ok.md: %d %v", res.StatusCode, res.Header)
	}

	for _, rel := range []string{
		"..%2f..%2f..%2fsecret.md",
		"research%2f..%2f..%2fx",
		"%2Fetc%2Fpasswd",
		"%2F" + strings.TrimPrefix(secret, "/"),
		"research/link.md",
		"out/secret.md",
		"research",
		"nope.md",
	} {
		req, _ := http.NewRequest("GET", e.ts.URL+"/api/productions/"+pid+"/files/"+rel, nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(res.Body)
		res.Body.Close()
		if res.StatusCode == 200 || strings.Contains(buf.String(), "rahasia") || strings.Contains(buf.String(), "root:") {
			t.Fatalf("%s: %d %q", rel, res.StatusCode, buf.String())
		}
	}

	// artifact put refuses the same paths.
	sess, ok := e.mgr.Get(task["sessionId"].(string))
	if !ok {
		t.Fatal("task session not running")
	}
	for _, rel := range []string{"../secret.md", secret, "research/link.md", "out/secret.md", "research/missing.md", "research"} {
		code, body := e.agentCall(t, "artifact-put", map[string]any{
			"session": sess.ID(), "token": sess.Token(), "task": task["id"], "path": rel,
		})
		if code != http.StatusBadRequest || !strings.Contains(body, `"error"`) {
			t.Fatalf("artifact put %s: %d %s, want 400", rel, code, body)
		}
	}
	code, body := e.agentCall(t, "artifact-put", map[string]any{
		"session": sess.ID(), "token": sess.Token(), "task": task["id"], "path": "./research//ok.md",
	})
	if code != 200 || !strings.Contains(body, `"version":1`) {
		t.Fatalf("artifact put ok: %d %s", code, body)
	}
	if arts := e.production(t, pid).Artifacts; len(arts) != 1 || arts[0]["path"] != "research/ok.md" {
		t.Fatalf("artifacts %v", arts)
	}
	code, body = e.agentCall(t, "artifact-get", map[string]any{
		"session": sess.ID(), "token": sess.Token(), "task": task["id"], "path": "research/link.md",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("artifact get symlink: %d %s", code, body)
	}
}

// realHome is OPENACE_HOME with symlinks resolved.
func realHome(t *testing.T) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(os.Getenv("OPENACE_HOME"))
	if err != nil {
		t.Fatal(err)
	}
	return real
}

func TestProductionTrustUsesResolvedRoot(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	fake := t.TempDir()
	if err := os.WriteFile(filepath.Join(fake, ".claude.json"), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(fake, ".gemini", "antigravity-cli"), 0o700); err != nil {
		t.Fatal(err)
	}
	e := newProdEnv(t, map[string]string{"": sleepScript}, func(c *Config) { c.TrustHome = fake })
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENACE_HOME", link)
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(realTarget, "productions")

	c := e.createProduction(t, e.profile(t, "claude"), e.profile(t, "claude"))
	cdir := filepath.Join(root, c.Production["id"].(string))
	var cfg struct{ Projects map[string]map[string]any }
	data, _ := os.ReadFile(filepath.Join(fake, ".claude.json"))
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Projects) != 1 || cfg.Projects[root]["hasTrustDialogAccepted"] != true {
		t.Fatalf(".claude.json:\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(cdir, "CLAUDE.md")); err != nil {
		t.Fatalf("production folder: %v", err)
	}

	a := e.createProduction(t, e.profile(t, "antigravity"), e.profile(t, "antigravity"))
	adir := filepath.Join(root, a.Production["id"].(string))
	var settings struct{ TrustedWorkspaces []string }
	data, _ = os.ReadFile(filepath.Join(fake, ".gemini", "antigravity-cli", "settings.json"))
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(settings.TrustedWorkspaces, []string{adir}) {
		t.Fatalf("settings.json:\n%s", data)
	}

	// Task sessions run in their production folder.
	dirs := map[string]bool{}
	for _, s := range e.sessions(t) {
		dirs[s["dir"].(string)] = true
	}
	if !dirs[cdir] || !dirs[adir] {
		t.Fatalf("session dirs %v, want %s and %s", dirs, cdir, adir)
	}
}

// readEvent returns the next typed /api/events message.
func readEvent(t *testing.T, c *websocket.Conn) (string, json.RawMessage) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, b, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	var m struct {
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("event %s: %v", b, err)
	}
	return m.Type, m.Data
}

const askScript = `"$OPENACE_BIN" ask "lanjut?" || exit 9
sleep 30`

func TestApproveEndpoint(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": "mkdir -p research && echo x > research/research.md\n" + askScript}, nil)
	p := e.profile(t, "claude")
	r := e.createProduction(t, p, p)
	tid := r.Tasks[0]["id"].(string)

	if code, body := e.do(t, "POST", "/api/tasks/nope/approve", nil); code != http.StatusNotFound {
		t.Fatalf("approve unknown: %d %s", code, body)
	}
	e.waitStatus(t, tid, "needs_you")
	code, body := e.do(t, "POST", "/api/tasks/"+tid+"/approve", nil)
	wantCode(t, "approve", code, body, 200)
	got := decode[map[string]any](t, body)
	if got["id"] != tid || got["status"] != "done" || !strings.Contains(got["note"].(string), "approved by the owner") {
		t.Fatalf("approved task %v", got)
	}
	code, body = e.do(t, "POST", "/api/tasks/"+tid+"/approve", nil)
	if code != http.StatusConflict || !strings.Contains(string(body), "the task status does not allow this action") {
		t.Fatalf("approve done: %d %s", code, body)
	}
}

func TestApproveMissingOutputs409(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": askScript}, nil)
	p := e.profile(t, "claude")
	r := e.createProduction(t, p, p)
	tid := r.Tasks[0]["id"].(string)
	e.waitStatus(t, tid, "needs_you")
	code, body := e.do(t, "POST", "/api/tasks/"+tid+"/approve", nil)
	var er struct{ Error string }
	_ = json.Unmarshal(body, &er)
	if code != http.StatusConflict || !strings.HasPrefix(er.Error, "required artifact missing: ") {
		t.Fatalf("approve without outputs: %d %s", code, body)
	}
	if e.task(t, tid)["status"] != "needs_you" {
		t.Fatal("task changed")
	}
}

func TestApproveActivatesDraftsOfThatProduction(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": "mkdir -p research && echo x > research/research.md\n" + askScript}, nil)
	p := e.profile(t, "claude")
	r := e.createProduction(t, p, p)
	tid := r.Tasks[0]["id"].(string)
	pid := r.Production["id"].(string)
	ctx := context.Background()
	mine, err := e.st.CreateAsset(ctx, store.Asset{Kind: "style", Name: "Milik", Status: "draft", Origin: "role", SourceProductionID: pid}, []string{"a.png"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.st.CreateAsset(ctx, store.Asset{Kind: "style", Name: "Lain", Status: "draft", Origin: "role", SourceProductionID: "lain"}, []string{"a.png"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tk := e.waitStatus(t, tid, "needs_you")
	st, err := e.st.GetTask(ctx, tk["id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	st.AwaitingApproval = true
	if err := e.st.UpdateTask(ctx, st); err != nil {
		t.Fatal(err)
	}
	if got := e.task(t, tid); got["awaitingApproval"] != true {
		t.Fatalf("awaitingApproval %v", got)
	}
	code, body := e.do(t, "POST", "/api/tasks/"+tid+"/approve", nil)
	wantCode(t, "approve", code, body, 200)
	if a, _ := e.st.GetAsset(ctx, mine.ID); a.Status != "active" {
		t.Fatalf("own draft is %s", a.Status)
	}
	if a, _ := e.st.GetAsset(ctx, other.ID); a.Status != "draft" {
		t.Fatalf("other production's draft is %s", a.Status)
	}
}

func TestRetryWithNote(t *testing.T) {
	old := stopGrace
	stopGrace = time.Hour
	t.Cleanup(func() { stopGrace = old })
	e := newProdEnv(t, map[string]string{"": askScript}, nil)
	p := e.profile(t, "claude")
	r := e.createProduction(t, p, p)
	tid := r.Tasks[0]["id"].(string)
	e.waitStatus(t, tid, "needs_you")

	code, body := e.do(t, "POST", "/api/tasks/"+tid+"/retry", map[string]any{"note": "  perbaiki hook  "})
	wantCode(t, "retry with note", code, body, 204)
	tk := e.waitAttempt(t, tid, 2)
	if tk["retryNote"] != "Note from the owner:\nperbaiki hook" {
		t.Fatalf("task %v", tk)
	}
	e.waitStatus(t, tid, "needs_you")
	code, body = e.do(t, "POST", "/api/tasks/"+tid+"/retry", map[string]any{"note": "   "})
	wantCode(t, "retry blank note", code, body, 204)
	if tk := e.waitAttempt(t, tid, 3); tk["retryNote"] != "" {
		t.Fatalf("blank note kept %v", tk["retryNote"])
	}
}

// waitAttempt waits until task tid is on attempt n. The askScript worker asks
// at once, so the retried task may pass through running between two polls.
func (e *prodEnv) waitAttempt(t *testing.T, tid string, n int) map[string]any {
	t.Helper()
	var tk map[string]any
	waitFor(t, fmt.Sprintf("task %s attempt %d", tid, n), func() bool {
		tk = e.task(t, tid)
		return tk["attempt"] == float64(n)
	})
	return tk
}

func TestRetryNoteTooLong(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": askScript}, nil)
	p := e.profile(t, "claude")
	r := e.createProduction(t, p, p)
	tid := r.Tasks[0]["id"].(string)
	e.waitStatus(t, tid, "needs_you")
	long := strings.Repeat("a", pipeline.MaxAnswerBytes+1)
	code, body := e.do(t, "POST", "/api/tasks/"+tid+"/retry", map[string]any{"note": long})
	if code != http.StatusBadRequest || !strings.Contains(string(body), "note is too long") {
		t.Fatalf("long note: %d %s", code, body)
	}
	if e.task(t, tid)["attempt"] != float64(1) {
		t.Fatal("task retried")
	}
	code, body = e.do(t, "POST", "/api/tasks/"+tid+"/retry", map[string]any{"note": strings.Repeat("a", pipeline.MaxAnswerBytes)})
	wantCode(t, "max note", code, body, 204)
}

func TestTaskJSONReviewFields(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": sleepScript}, nil)
	p := e.profile(t, "claude")
	r := e.createProduction(t, p, p)
	tid := r.Tasks[0]["id"].(string)
	tk := e.task(t, tid)
	for k, want := range map[string]any{"retryNote": "", "reviewRounds": float64(0), "awaitingApproval": false} {
		if got, ok := tk[k]; !ok || got != want {
			t.Fatalf("%s = %v (present %v), want %v", k, got, ok, want)
		}
	}
	ctx := context.Background()
	st, _ := e.st.GetTask(ctx, tid)
	st.RetryNote, st.ReviewRounds, st.AwaitingApproval = "n", 2, true
	if err := e.st.UpdateTask(ctx, st); err != nil {
		t.Fatal(err)
	}
	tk = e.task(t, tid)
	if tk["retryNote"] != "n" || tk["reviewRounds"] != float64(2) || tk["awaitingApproval"] != true {
		t.Fatalf("task %v", tk)
	}
}

func TestListProductionsKind(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": sleepScript}, nil)
	ctx := context.Background()
	if _, err := e.st.CreateProduction(ctx, store.Production{Title: "isi", TemplateID: "tim-uji", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.CreateProduction(ctx, store.Production{Title: "analisis", TemplateID: "analisis-visual", Status: "active", Kind: "visual"}); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/api/productions": "isi", "/api/productions?kind=content": "isi", "/api/productions?kind=visual": "analisis",
	} {
		code, body := e.do(t, "GET", path, nil)
		wantCode(t, path, code, body, 200)
		list := decode[[]map[string]any](t, body)
		if len(list) != 1 || list[0]["title"] != want {
			t.Fatalf("%s: %s", path, body)
		}
		if k := list[0]["kind"]; (want == "isi" && k != "content") || (want == "analisis" && k != "visual") {
			t.Fatalf("%s kind %v", path, k)
		}
	}
	code, body := e.do(t, "GET", "/api/productions?kind=copywriting", nil)
	wantCode(t, "copywriting", code, body, 200)
	if l := decode[[]map[string]any](t, body); len(l) != 0 {
		t.Fatalf("%s", body)
	}
	code, body = e.do(t, "GET", "/api/productions?kind=x", nil)
	wantCode(t, "bad kind", code, body, 400)
	if !strings.Contains(string(body), "unknown production kind") {
		t.Fatalf("%s", body)
	}
}

func TestListProductionsPlanKind(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": sleepScript}, nil)
	code, body := e.do(t, "GET", "/api/productions?kind=plan", nil)
	wantCode(t, "plan", code, body, 200)
	if l := decode[[]map[string]any](t, body); len(l) != 0 {
		t.Fatalf("%s", body)
	}
	code, body = e.do(t, "GET", "/api/productions?kind=bogus", nil)
	wantCode(t, "bogus", code, body, 400)
}

// An empty content language defaults to "en"; a given code is kept.
func TestCreateProductionDefaultLanguage(t *testing.T) {
	e := newEnv(t)
	for lang, want := range map[string]string{"": "en", "  ": "en", "id": "id", "pt-BR": "pt-BR"} {
		code, body := e.do(t, "POST", "/api/productions", map[string]any{
			"title": "Lebah", "brief": "b", "teamId": "tim-uji", "language": lang,
			"roles": map[string]string{"researcher": e.namedProfile(t, "r"+lang, "claude"), "scriptwriter": e.namedProfile(t, "s"+lang, "codex")},
		})
		if code != http.StatusCreated {
			t.Fatalf("create %q: %d %s", lang, code, body)
		}
		if got := decode[prodResp](t, body).Production["language"]; got != want {
			t.Errorf("language %q stored as %v, want %q", lang, got, want)
		}
	}
}

func TestProductionDoneAt(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	t1 := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(3 * time.Hour)
	mk := func(title, status string) string {
		p, err := e.st.CreateProduction(ctx, store.Production{Title: title, Language: "id", Status: "running"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.st.CreateTasks(ctx, []store.Task{
			{ProductionID: p.ID, StageID: "a", Status: "done", EndedAt: &t2},
			{ProductionID: p.ID, StageID: "b", Status: "done", EndedAt: &t1},
		}); err != nil {
			t.Fatal(err)
		}
		if status != "running" {
			if err := e.st.SetProductionStatus(ctx, p.ID, status); err != nil {
				t.Fatal(err)
			}
		}
		return p.ID
	}
	doneID, runID := mk("Selesai", "done"), mk("Jalan", "running")
	get := func(id string) map[string]any {
		code, b := e.do(t, "GET", "/api/productions/"+id, nil)
		if code != 200 {
			t.Fatalf("get: %d %s", code, b)
		}
		return decode[prodResp](t, b).Production
	}
	got, ok := get(doneID)["doneAt"].(string)
	if !ok {
		t.Fatalf("done production has no doneAt: %v", get(doneID))
	}
	if at, err := time.Parse(time.RFC3339Nano, got); err != nil || !at.Equal(t2) {
		t.Errorf("doneAt = %q, want %v", got, t2)
	}
	if _, has := get(runID)["doneAt"]; has {
		t.Error("running production has doneAt")
	}
}
