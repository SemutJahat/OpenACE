package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"openace/internal/agent"
	"openace/internal/catalog"
	"openace/internal/pipeline"
	"openace/internal/session"
	"openace/internal/skills"
	"openace/internal/store"
)

type testEnv struct {
	srv *Server
	ts  *httptest.Server
	mgr *session.Manager
	st  *store.Store
}

// newEnv runs a server on a temporary home and store. argv, when set,
// replaces every agent's command.
func newEnv(t *testing.T, argv ...string) *testEnv {
	t.Helper()
	return newEnvWith(t, nil, argv...)
}

// newEnvWith is newEnv with edit, when set, applied to the Config.
func newEnvWith(t *testing.T, edit func(*Config), argv ...string) *testEnv {
	t.Helper()
	t.Setenv("OPENACE_HOME", t.TempDir())
	// No test may reach the user's own agent config.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // Windows reads this for the home folder
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	st, err := store.Open(filepath.Join(t.TempDir(), "openace.db"))
	if err != nil {
		t.Fatal(err)
	}
	e := &testEnv{st: st}
	e.mgr = session.NewManager(func(s *session.Session) { e.srv.SessionChanged(s) })
	e.mgr.LogDir = filepath.Join(t.TempDir(), "logs")
	sk, err := skills.Open(filepath.Join(os.Getenv("OPENACE_HOME"), "skills"))
	if err != nil {
		t.Fatal(err)
	}
	lib := catalog.NewLibrary(st, SkillExists(sk))
	if err := lib.Seed(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := lib.SaveTeam(context.Background(), catalog.Team{ID: "tim-uji", Name: "Tim Uji", ContentType: "video", Stages: []catalog.Stage{
		{ID: "research", Role: "researcher"},
		{ID: "script", Role: "scriptwriter", After: []string{"research"}},
	}}); err != nil {
		t.Fatal(err)
	}
	engine := &pipeline.Engine{Store: st, Library: lib, SkillInfo: SkillInfo(sk)}
	cfg := Config{Store: st, Sessions: e.mgr, Pipeline: engine, Library: lib, Skills: sk, Web: fstest.MapFS{
		"index.html": {Data: []byte("<h1>openace</h1>")},
		"app.js":     {Data: []byte("console.log(1)")},
	}}
	if len(argv) > 0 {
		cfg.LaunchOverride = func(store.AgentProfile, string) agent.Launch {
			return agent.Launch{Argv: argv}
		}
	}
	if edit != nil {
		edit(&cfg)
	}
	e.srv = New(cfg)
	e.ts = httptest.NewServer(e.srv.Handler())
	t.Cleanup(func() {
		e.srv.Close()
		e.mgr.CloseAll()
		e.ts.Close()
		st.Close()
	})
	return e
}

func (e *testEnv) do(t *testing.T, method, path string, body any) (int, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.ts.URL+path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, out
}

func (e *testEnv) profile(t *testing.T, agentID string) string {
	t.Helper()
	code, body := e.do(t, "POST", "/api/profiles", map[string]any{"name": "p", "agentId": agentID})
	if code != http.StatusCreated {
		t.Fatalf("create profile: %d %s", code, body)
	}
	var p struct{ ID string }
	if err := json.Unmarshal(body, &p); err != nil || p.ID == "" {
		t.Fatalf("profile body %s: %v", body, err)
	}
	return p.ID
}

func (e *testEnv) startSession(t *testing.T) SessionInfo {
	t.Helper()
	code, body := e.do(t, "POST", "/api/sessions", map[string]any{"profileId": e.profile(t, "claude")})
	if code != http.StatusCreated {
		t.Fatalf("create session: %d %s", code, body)
	}
	var s SessionInfo
	if err := json.Unmarshal(body, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (e *testEnv) sessions(t *testing.T) []map[string]any {
	t.Helper()
	code, body := e.do(t, "GET", "/api/sessions", nil)
	if code != http.StatusOK {
		t.Fatalf("list sessions: %d %s", code, body)
	}
	var out []map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("sessions body %s: %v", body, err)
	}
	return out
}

func (e *testEnv) dial(t *testing.T, path string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.ts.URL, "http")+path, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", path, err)
	}
	c.SetReadLimit(4 << 20)
	return c
}

// readUntil reads binary frames until their concatenation contains want.
func readUntil(t *testing.T, c *websocket.Conn, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var got []byte
	for !bytes.Contains(got, []byte(want)) {
		typ, b, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("read (have %q): %v", got, err)
		}
		if typ != websocket.MessageBinary {
			t.Fatalf("frame type %v, want binary", typ)
		}
		got = append(got, b...)
	}
}

func TestCreateSessionMissingCLI(t *testing.T) {
	e := newEnv(t)
	if code, body := e.do(t, "POST", "/api/profiles", map[string]any{"name": "x", "agentId": "nope"}); code != http.StatusBadRequest {
		t.Fatalf("unknown agent: %d %s", code, body)
	}
	id := e.profile(t, "antigravity")
	t.Setenv("PATH", "")

	code, body := e.do(t, "POST", "/api/sessions", map[string]any{"profileId": id})
	if code != http.StatusBadRequest {
		t.Fatalf("status %d %s, want 400", code, body)
	}
	var er struct{ Error string }
	if err := json.Unmarshal(body, &er); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(er.Error, "agy not found in PATH") {
		t.Fatalf("error %q", er.Error)
	}
	if code, body := e.do(t, "GET", "/api/sessions", nil); code != 200 || strings.TrimSpace(string(body)) != "[]" {
		t.Fatalf("sessions: %d %s, want []", code, body)
	}
	if len(e.mgr.List()) != 0 {
		t.Fatal("manager has a session")
	}
}

func TestTermBacklogOnReconnect(t *testing.T) {
	needsSh(t)
	e := newEnv(t, "/bin/sh", "-c", "echo halo; sleep 5")
	s := e.startSession(t)

	c := e.dial(t, "/api/sessions/"+s.ID+"/term")
	readUntil(t, c, "halo")
	c.Close(websocket.StatusNormalClosure, "")

	c = e.dial(t, "/api/sessions/"+s.ID+"/term")
	defer c.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	typ, b, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if typ != websocket.MessageBinary || !bytes.Contains(b, []byte("halo")) {
		t.Fatalf("first frame %v %q, want binary with halo", typ, b)
	}
}

func TestTermInputAndExit(t *testing.T) {
	needsTool(t, "cat")
	e := newEnv(t, "cat")
	events := e.dial(t, "/api/events")
	defer events.CloseNow()
	s := e.startSession(t)
	if s.ID == "" || s.AgentID != "claude" || s.Dir == "" {
		t.Fatalf("session info %+v", s)
	}

	c := e.dial(t, "/api/sessions/"+s.ID+"/term")
	defer c.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":80,"rows":24}`)); err != nil {
		t.Fatal(err)
	}
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"input","data":"abc\n"}`)); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "abc")

	if code, body := e.do(t, "DELETE", "/api/sessions/"+s.ID, nil); code != http.StatusNoContent {
		t.Fatalf("kill: %d %s", code, body)
	}
	for {
		_, _, err := c.Read(ctx)
		if err != nil {
			if st := websocket.CloseStatus(err); st != websocket.StatusNormalClosure {
				t.Fatalf("close status %v (%v), want 1000", st, err)
			}
			break
		}
	}

	checkExited := func(list []map[string]any) {
		t.Helper()
		if len(list) != 1 || list[0]["id"] != s.ID || list[0]["state"] != "exited" || list[0]["exitCode"] == nil {
			t.Fatalf("sessions %v, want %s exited with exit code", list, s.ID)
		}
		for _, k := range []string{"profileId", "agentId", "dir", "createdAt"} {
			if _, ok := list[0][k]; !ok {
				t.Fatalf("session lacks %q: %v", k, list[0])
			}
		}
	}
	checkExited(e.sessions(t))

	// The events stream reported it too.
	for {
		typ, data := readEvent(t, events)
		if typ != "session" {
			t.Fatalf("event type %q, want session", typ)
		}
		var info map[string]any
		if err := json.Unmarshal(data, &info); err != nil {
			t.Fatalf("event %s: %v", data, err)
		}
		if info["id"] == s.ID && info["state"] == "exited" {
			break
		}
	}

	// And it survives a restart.
	srv2 := New(Config{Store: e.st, Sessions: session.NewManager(nil)})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/sessions", nil)
	req.Host = "127.0.0.1:7878"
	srv2.Handler().ServeHTTP(rec, req)
	var list []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	checkExited(list)

	if code, _ := e.do(t, "DELETE", "/api/sessions/nope", nil); code != http.StatusNotFound {
		t.Fatalf("kill unknown: %d, want 404", code)
	}
}

func hookClient(t *testing.T, e *testEnv) func(body map[string]string) int {
	t.Helper()
	dir, err := os.MkdirTemp("", "oa")
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "h.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- e.srv.ServeHooks(ln) }()
	t.Cleanup(func() {
		ln.Close()
		<-served
		os.RemoveAll(dir)
	})
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		},
	}}
	return func(body map[string]string) int {
		b, _ := json.Marshal(body)
		res, err := client.Post("http://openace/hook", "application/json", bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
}

func TestHookTokenRejected(t *testing.T) {
	needsTool(t, "sleep")
	e := newEnv(t, "sleep", "5")
	post := hookClient(t, e)
	a, b := e.startSession(t), e.startSession(t)
	sa, _ := e.mgr.Get(a.ID)
	sb, _ := e.mgr.Get(b.ID)
	before := sa.State()

	for name, body := range map[string]map[string]string{
		"wrong token":   {"session": a.ID, "token": "bad", "event": "turn.done", "state": "done"},
		"empty token":   {"session": a.ID, "token": "", "event": "turn.done", "state": "done"},
		"other's token": {"session": a.ID, "token": sb.Token(), "event": "turn.done", "state": "done"},
		"unknown":       {"session": "nope", "token": sa.Token(), "event": "turn.done", "state": "done"},
	} {
		if code := post(body); code != http.StatusForbidden {
			t.Fatalf("%s: %d, want 403", name, code)
		}
	}
	if sa.State() != before {
		t.Fatalf("state %s after rejected hooks, want %s", sa.State(), before)
	}

	if code := post(map[string]string{"session": a.ID, "token": sa.Token(), "event": "turn.done", "state": "done"}); code != http.StatusNoContent {
		t.Fatalf("right token: %d, want 204", code)
	}
	if sa.State() != session.StateDone {
		t.Fatalf("state %s, want done", sa.State())
	}

	// Ended sessions' tokens are revoked.
	token := sa.Token()
	if err := e.mgr.Kill(a.ID); err != nil {
		t.Fatal(err)
	}
	select { // Kill does not wait for the session to end
	case <-sa.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("killed session did not end")
	}
	if code := post(map[string]string{"session": a.ID, "token": token, "state": "working"}); code != http.StatusForbidden {
		t.Fatalf("ended session: %d, want 403", code)
	}
}

func TestStaticFallback(t *testing.T) {
	e := newEnv(t)
	for path, want := range map[string]string{"/": "<h1>openace</h1>", "/sessions/x": "<h1>openace</h1>", "/app.js": "console.log(1)"} {
		code, body := e.do(t, "GET", path, nil)
		if code != 200 || string(body) != want {
			t.Fatalf("%s: %d %q, want %q", path, code, body, want)
		}
	}
	code, body := e.do(t, "GET", "/api/nope", nil)
	var er struct{ Error string }
	if code != http.StatusNotFound || json.Unmarshal(body, &er) != nil || er.Error == "" {
		t.Fatalf("/api/nope: %d %s", code, body)
	}
}

func TestAgentsAndProfiles(t *testing.T) {
	e := newEnv(t)
	t.Setenv("PATH", "")
	code, body := e.do(t, "GET", "/api/agents", nil)
	if code != 200 {
		t.Fatalf("agents: %d %s", code, body)
	}
	var agents []map[string]any
	if err := json.Unmarshal(body, &agents); err != nil {
		t.Fatal(err)
	}
	if len(agents) != len(agent.Presets) || agents[0]["id"] != "claude" || agents[0]["installed"] != false ||
		agents[0]["signIn"] != "claude auth login" || agents[0]["homepage"] == "" {
		t.Fatalf("agents %v", agents)
	}

	id := e.profile(t, "codex")
	code, body = e.do(t, "GET", "/api/profiles", nil)
	var profiles []map[string]any
	if code != 200 || json.Unmarshal(body, &profiles) != nil || len(profiles) != 1 || profiles[0]["agentId"] != "codex" {
		t.Fatalf("profiles: %d %s", code, body)
	}
	if code, _ := e.do(t, "DELETE", "/api/profiles/"+id, nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	if code, _ := e.do(t, "DELETE", "/api/profiles/"+id, nil); code != http.StatusNotFound {
		t.Fatalf("delete again: %d, want 404", code)
	}
}

func TestAgentModels(t *testing.T) {
	needsSh(t)
	e := newEnv(t)
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf 'gemini-4-neon-high\\tGemini 4 Neon (High)\\n'\n"
	if err := os.WriteFile(filepath.Join(dir, "agy"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/bin:/usr/bin")
	type resp struct {
		Models []map[string]string `json:"models"`
		Source string              `json:"source"`
		Error  string              `json:"error"`
	}
	get := func(id string) (int, resp, string) {
		code, body := e.do(t, "GET", "/api/agents/"+id+"/models", nil)
		var r resp
		_ = json.Unmarshal(body, &r)
		return code, r, string(body)
	}
	code, r, body := get("antigravity")
	if code != 200 || r.Source != "cli" || len(r.Models) != 1 || r.Models[0]["id"] != "gemini-4-neon-high" || r.Models[0]["label"] != "Gemini 4 Neon (High)" {
		t.Fatalf("cli: %d %s", code, body)
	}
	if code, r, body = get("claude"); code != 200 || r.Source != "preset" || len(r.Models) != 4 {
		t.Fatalf("claude: %d %s", code, body)
	}
	if code, r, body = get("codex"); code != 200 || r.Source != "none" || !strings.Contains(body, `"models":[]`) {
		t.Fatalf("codex: %d %s", code, body)
	}
	if code, _, _ = get("nope"); code != http.StatusNotFound {
		t.Fatalf("nope: %d", code)
	}
	t.Setenv("PATH", "")
	if code, r, body = get("antigravity"); code != 200 || len(r.Models) != 0 || !strings.Contains(r.Error, "agy not found") || !strings.Contains(body, `"models":[]`) {
		t.Fatalf("missing: %d %s", code, body)
	}
}

func TestUpdateProfileAPI(t *testing.T) {
	e := newEnv(t)
	id := e.profile(t, "codex")
	code, body := e.do(t, "PUT", "/api/profiles/"+id, map[string]any{
		"name": "  ", "agentId": "claude", "model": "m1", "effort": "high", "extraArgs": []string{"--a"}})
	var p map[string]any
	if code != 200 || json.Unmarshal(body, &p) != nil || p["name"] != "Codex" || p["agentId"] != "codex" || p["model"] != "m1" || p["effort"] != "high" {
		t.Fatalf("put: %d %s", code, body)
	}
	code, body = e.do(t, "GET", "/api/profiles", nil)
	var ps []map[string]any
	if code != 200 || json.Unmarshal(body, &ps) != nil || len(ps) != 1 || ps[0]["model"] != "m1" || ps[0]["name"] != "Codex" {
		t.Fatalf("list: %d %s", code, body)
	}
	if code, _ := e.do(t, "PUT", "/api/profiles/nope", map[string]any{"name": "x"}); code != http.StatusNotFound {
		t.Fatalf("nope: %d", code)
	}
}

func TestHookRevokedAfterExit(t *testing.T) {
	needsSh(t)
	// It waits for a line, so it is still running when looked up.
	e := newEnv(t, "/bin/sh", "-c", "read x; exit 3")
	post := hookClient(t, e)
	s := e.startSession(t)
	sess, ok := e.mgr.Get(s.ID)
	if !ok {
		t.Fatal("session not running")
	}
	if err := sess.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-sess.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("session did not exit")
	}
	if code := post(map[string]string{"session": s.ID, "token": sess.Token(), "state": "working"}); code != http.StatusForbidden {
		t.Fatalf("exited session's token: %d, want 403", code)
	}
	list := e.sessions(t)
	if len(list) != 1 || list[0]["state"] != "exited" || list[0]["exitCode"] != float64(3) {
		t.Fatalf("sessions %v, want exited with code 3", list)
	}
}

// TestTermServesLogOfEndedSession: once a session ended and left the
// Manager, its terminal replays the saved log and closes with 1000.
func TestTermServesLogOfEndedSession(t *testing.T) {
	needsSh(t)
	e := newEnv(t, "/bin/sh", "-c", "read x; echo log-$x")
	s := e.startSession(t)
	sess, ok := e.mgr.Get(s.ID)
	if !ok {
		t.Fatal("session not running")
	}
	if err := sess.Write([]byte("ok\n")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-sess.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("session did not exit")
	}
	if _, ok := e.mgr.Get(s.ID); ok {
		t.Fatal("ended session still in the Manager")
	}

	c := e.dial(t, "/api/sessions/"+s.ID+"/term")
	defer c.CloseNow()
	readUntil(t, c, "log-ok")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		_, _, err := c.Read(ctx)
		if err != nil {
			if st := websocket.CloseStatus(err); st != websocket.StatusNormalClosure {
				t.Fatalf("close status %v (%v), want 1000", st, err)
			}
			break
		}
	}

	// No session and no log: still 404.
	if code, _ := e.do(t, "GET", "/api/sessions/nope/term", nil); code != http.StatusNotFound {
		t.Fatalf("term of unknown session: %d, want 404", code)
	}
}

// TestRejectsForeignHost guards against DNS rebinding: a page on another
// name resolving to 127.0.0.1 must not reach the API or the terminals.
func TestRejectsForeignHost(t *testing.T) {
	needsTool(t, "sleep")
	e := newEnv(t, "sleep", "5")
	s := e.startSession(t)
	pid := e.profile(t, "claude")

	for _, host := range []string{"evil.example:7878", "evil.example", "localhost.evil.example:7878", "127.0.0.1.nip.io:7878"} {
		body, _ := json.Marshal(map[string]any{"profileId": pid})
		req := httptest.NewRequest("POST", "/api/sessions", bytes.NewReader(body))
		req.Host = host
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("POST with Host %q: %d %s, want 403", host, rec.Code, rec.Body)
		}
		req = httptest.NewRequest("GET", "/", nil)
		req.Host = host
		rec = httptest.NewRecorder()
		e.srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("GET / with Host %q: %d, want 403", host, rec.Code)
		}
	}
	if n := len(e.sessions(t)); n != 1 {
		t.Fatalf("%d sessions, want only the first", n)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(e.ts.URL, "http")
	for _, path := range []string{"/api/sessions/" + s.ID + "/term", "/api/events"} {
		c, res, err := websocket.Dial(ctx, wsURL+path, &websocket.DialOptions{Host: "evil.example:7878"})
		if err == nil {
			c.CloseNow()
			t.Fatalf("WS %s with evil Host was accepted", path)
		}
		if res == nil || res.StatusCode != http.StatusForbidden {
			t.Fatalf("WS %s with evil Host: %v %v, want 403", path, res, err)
		}
	}

	for _, host := range []string{"127.0.0.1:7878", "localhost:5173", "LOCALHOST:5173", "[::1]:7878", "localhost", "127.0.0.1"} {
		req := httptest.NewRequest("GET", "/api/profiles", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		e.srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET with Host %q: %d, want 200", host, rec.Code)
		}
		c, _, err := websocket.Dial(ctx, wsURL+"/api/events", &websocket.DialOptions{Host: host})
		if err != nil {
			t.Fatalf("WS with Host %q: %v", host, err)
		}
		c.CloseNow()
	}
}

// TestCodexMissingLeavesConfig: no codex on PATH, so its config is not
// touched and no session starts.
func TestCodexMissingLeavesConfig(t *testing.T) {
	e := newEnv(t)
	codexHome := t.TempDir()
	t.Setenv("CODEX_HOME", codexHome)
	id := e.profile(t, "codex")
	t.Setenv("PATH", "")
	code, body := e.do(t, "POST", "/api/sessions", map[string]any{"profileId": id})
	if code != http.StatusBadRequest || !strings.Contains(string(body), "codex not found in PATH") {
		t.Fatalf("status %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(codexHome, "config.toml")); !os.IsNotExist(err) {
		t.Fatalf("codex config written: %v", err)
	}
	if n := len(e.sessions(t)); n != 0 {
		t.Fatalf("%d sessions, want 0", n)
	}
}

func TestProfileWithRemovedAgentStillListed(t *testing.T) {
	e := newEnv(t)
	if _, err := e.st.CreateProfile(context.Background(), store.AgentProfile{Name: "Old", AgentID: "opencode"}); err != nil {
		t.Fatal(err)
	}
	code, body := e.do(t, "GET", "/api/profiles", nil)
	var profiles []map[string]any
	if code != 200 || json.Unmarshal(body, &profiles) != nil || len(profiles) != 1 || profiles[0]["agentId"] != "opencode" {
		t.Fatalf("profiles: %d %s", code, body)
	}
}
