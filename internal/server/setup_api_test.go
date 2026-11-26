package server

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"openace/internal/secrets"
)

type fakeDesktop struct {
	picked    string
	useHome   []string
	refreshN  int
	switching bool
}

func (f *fakeDesktop) PickFolder(context.Context) (string, error) { return f.picked, nil }
func (f *fakeDesktop) UseHome(dir string) error                   { f.useHome = append(f.useHome, dir); return nil }
func (f *fakeDesktop) RefreshPath()                               { f.refreshN++ }
func (f *fakeDesktop) Switching() bool                            { return f.switching }

func desktopEnv(t *testing.T, argv ...string) (*testEnv, *fakeDesktop) {
	t.Helper()
	fd := &fakeDesktop{}
	return newEnvWith(t, func(c *Config) { c.Desktop = fd }, argv...), fd
}

// pathWith makes PATH hold only the named fake commands.
func pathWith(t *testing.T, cmds ...string) {
	t.Helper()
	needsSh(t)
	dir := t.TempDir()
	for _, c := range cmds {
		if err := os.WriteFile(filepath.Join(dir, c), []byte("#!/bin/sh\necho 1.0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
}

type setupResp struct {
	Desktop     bool              `json:"desktop"`
	Home        string            `json:"home"`
	HomeHasData bool              `json:"homeHasData"`
	Productions int               `json:"productions"`
	Steps       map[string]string `json:"steps"`
	Finished    bool              `json:"finished"`
	Show        bool              `json:"show"`
	Reminders   []string          `json:"reminders"`
}

func getSetup(t *testing.T, e *testEnv) (setupResp, string) {
	t.Helper()
	code, body := e.do(t, "GET", "/api/setup", nil)
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	var r setupResp
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatal(err)
	}
	return r, string(body)
}

func TestSetupStatusFresh(t *testing.T) {
	pathWith(t)
	e, _ := desktopEnv(t)
	r, raw := getSetup(t, e)
	if !r.Desktop || !r.Show || r.Finished || r.HomeHasData || r.Steps["data"] != "todo" || r.Steps["profile"] != "todo" ||
		r.Steps["agent"] != "todo" || r.Steps["render"] != "todo" {
		t.Fatalf("%+v", r)
	}
	if !strings.Contains(raw, `"reminders":[]`) {
		t.Fatal(raw)
	}
}

func TestSetupStatusServeMode(t *testing.T) {
	e := newEnv(t)
	r, _ := getSetup(t, e)
	if r.Desktop || r.Show {
		t.Fatalf("%+v", r)
	}
}

func TestSetupConfirmSkipFinish(t *testing.T) {
	pathWith(t)
	e, _ := desktopEnv(t)
	if code, b := e.do(t, "POST", "/api/setup/step", map[string]string{"step": "data", "action": "confirm"}); code != 204 {
		t.Fatalf("%d %s", code, b)
	}
	r, _ := getSetup(t, e)
	if r.Steps["data"] != "ready" {
		t.Fatalf("%+v", r)
	}
	if code, b := e.do(t, "POST", "/api/setup/finish", map[string]bool{"later": true}); code != 204 {
		t.Fatalf("%d %s", code, b)
	}
	r, _ = getSetup(t, e)
	if r.Steps["keys"] != "skipped" || !r.Finished || r.Show || !contains(r.Reminders, "keys") || contains(r.Reminders, "data") {
		t.Fatalf("%+v", r)
	}
}

func contains(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

func TestSetupDismissAndRestart(t *testing.T) {
	pathWith(t)
	e, _ := desktopEnv(t)
	e.do(t, "POST", "/api/setup/finish", map[string]bool{"later": true})
	if code, b := e.do(t, "POST", "/api/setup/dismiss", map[string]string{"step": "keys"}); code != 204 {
		t.Fatalf("%d %s", code, b)
	}
	r, _ := getSetup(t, e)
	if contains(r.Reminders, "keys") || !contains(r.Reminders, "render") {
		t.Fatalf("%+v", r)
	}
	if code, b := e.do(t, "POST", "/api/setup/restart", nil); code != 204 {
		t.Fatalf("%d %s", code, b)
	}
	r, _ = getSetup(t, e)
	if !r.Show || r.Finished || r.Steps["keys"] != "todo" || len(r.Reminders) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestSetupUnknownStep(t *testing.T) {
	e, _ := desktopEnv(t)
	code, b := e.do(t, "POST", "/api/setup/step", map[string]string{"step": "x", "action": "confirm"})
	if code != 400 || !strings.Contains(string(b), "langkah tidak dikenal") {
		t.Fatalf("%d %s", code, b)
	}
}

func TestSetupHomeNeedsDesktop(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{"/api/setup/home", "/api/setup/home/pick"} {
		code, b := e.do(t, "POST", p, map[string]string{"path": "/tmp/x"})
		if code != 404 || !strings.Contains(string(b), "hanya di aplikasi desktop") {
			t.Fatalf("%s: %d %s", p, code, b)
		}
	}
}

func TestSetupHomePick(t *testing.T) {
	e, fd := desktopEnv(t)
	fd.picked = "/Volumes/x"
	code, b := e.do(t, "POST", "/api/setup/home/pick", nil)
	if code != 200 || !strings.Contains(string(b), `"path":"/Volumes/x"`) {
		t.Fatalf("%d %s", code, b)
	}
}

func TestSetupHomeCallsUseHome(t *testing.T) {
	e, fd := desktopEnv(t)
	if code, _ := e.do(t, "POST", "/api/setup/home", map[string]string{"path": "relatif/x"}); code != 400 {
		t.Fatalf("relative: %d", code)
	}
	dir := filepath.Join(t.TempDir(), "baru", "data")
	if code, b := e.do(t, "POST", "/api/setup/home", map[string]string{"path": dir}); code != 202 {
		t.Fatalf("%d %s", code, b)
	}
	st, err := os.Stat(dir)
	if err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o700) {
		t.Fatalf("%v %v", err, st)
	}
	if len(fd.useHome) != 1 || fd.useHome[0] != dir {
		t.Fatalf("%v", fd.useHome)
	}
}

func TestSetupHomeRefusedWhileBusy(t *testing.T) {
	needsSh(t) // runs /bin/sleep
	e, fd := desktopEnv(t, "/bin/sleep", "30")
	pid := e.profile(t, "claude")
	if code, b := e.do(t, "POST", "/api/sessions", map[string]string{"profileId": pid}); code != 201 {
		t.Fatalf("%d %s", code, b)
	}
	dir := filepath.Join(t.TempDir(), "x")
	code, b := e.do(t, "POST", "/api/setup/home", map[string]string{"path": dir})
	if code != 409 || !strings.Contains(string(b), "masih ada tugas berjalan") || len(fd.useHome) != 0 {
		t.Fatalf("%d %s %v", code, b, fd.useHome)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("folder created while busy")
	}
}

func TestSetupPathRefresh(t *testing.T) {
	e, fd := desktopEnv(t)
	if code, _ := e.do(t, "POST", "/api/setup/path/refresh", nil); code != 204 || fd.refreshN != 1 {
		t.Fatalf("%d %d", code, fd.refreshN)
	}
	e2 := newEnv(t)
	if code, _ := e2.do(t, "POST", "/api/setup/path/refresh", nil); code != 204 {
		t.Fatalf("%d", code)
	}
}

func TestSetupSigninNotInstalled(t *testing.T) {
	pathWith(t)
	e, _ := desktopEnv(t)
	code, b := e.do(t, "POST", "/api/setup/signin", map[string]string{"agentId": "claude"})
	if code != 400 || !strings.Contains(string(b), "Claude Code belum terpasang") {
		t.Fatalf("%d %s", code, b)
	}
	if code, _ := e.do(t, "POST", "/api/setup/signin", map[string]string{"agentId": "nope"}); code != 400 {
		t.Fatalf("unknown: %d", code)
	}
}

func TestSetupSigninStartsSession(t *testing.T) {
	pathWith(t, "claude")
	e, _ := desktopEnv(t, "/bin/sleep", "30")
	code, b := e.do(t, "POST", "/api/setup/signin", map[string]string{"agentId": "claude"})
	if code != 201 {
		t.Fatalf("%d %s", code, b)
	}
	var si SessionInfo
	if err := json.Unmarshal(b, &si); err != nil {
		t.Fatal(err)
	}
	if si.ProfileID != "" || si.AgentID != "claude" || si.State == "" ||
		filepath.Base(filepath.Dir(si.Dir)) != "sessions" || filepath.Base(si.Dir) != si.ID {
		t.Fatalf("%+v", si)
	}
}

func TestSetupDefaultProfile(t *testing.T) {
	e, _ := desktopEnv(t)
	ctx := context.Background()
	roles, err := e.srv.cfg.Library.Roles(ctx)
	if err != nil || len(roles) < 3 {
		t.Fatalf("%v %d", err, len(roles))
	}
	old := e.profile(t, "claude")
	keep := roles[2]
	keep.DefaultProfileID = old
	if err := e.srv.cfg.Library.SaveRole(ctx, keep); err != nil {
		t.Fatal(err)
	}
	for _, r := range roles[:2] {
		r.DefaultProfileID = ""
		if err := e.srv.cfg.Library.SaveRole(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	// Every other seeded role has no default either: count them.
	missing := 0
	all, _ := e.srv.cfg.Library.Roles(ctx)
	for _, r := range all {
		if r.DefaultProfileID == "" {
			missing++
		}
	}
	np := e.profile(t, "codex")
	code, b := e.do(t, "POST", "/api/setup/default-profile", map[string]string{"profileId": np})
	if code != 200 || !strings.Contains(string(b), `"updated":`+itoa(missing)) {
		t.Fatalf("%d %s want %d", code, b, missing)
	}
	got, _ := e.srv.cfg.Library.Role(ctx, keep.ID)
	first, _ := e.srv.cfg.Library.Role(ctx, roles[0].ID)
	if got.DefaultProfileID != old || first.DefaultProfileID != np {
		t.Fatalf("%q %q", got.DefaultProfileID, first.DefaultProfileID)
	}
	if code, _ := e.do(t, "POST", "/api/setup/default-profile", map[string]string{"profileId": "nope"}); code != 404 {
		t.Fatalf("missing profile: %d", code)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestSetupStatusHidesKeys(t *testing.T) {
	pathWith(t)
	e := newEnvWith(t, func(c *Config) {
		c.Desktop = &fakeDesktop{}
		b, err := secrets.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		c.Secrets = b
	})
	const key = "AIza-secret-xyz"
	if code, b := e.do(t, "PUT", "/api/credentials/gemini", map[string]string{"value": key}); code != 204 {
		t.Fatalf("%d %s", code, b)
	}
	r, raw := getSetup(t, e)
	if r.Steps["keys"] != "ready" || strings.Contains(raw, key) {
		t.Fatalf("%s", raw)
	}
}

func TestSetupAgentStepDoesNotRunAgents(t *testing.T) {
	needsSh(t)
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	script := "#!/bin/sh\n/usr/bin/touch " + marker + "\necho 1.0\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	e, _ := desktopEnv(t)
	r, _ := getSetup(t, e)
	if r.Steps["agent"] != "ready" {
		t.Fatalf("agent step %q, want ready", r.Steps["agent"])
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("GET /api/setup ran the agent's command")
	}
}

func TestSetupHomeRefusedWhileNodeInstalls(t *testing.T) {
	e, fd := desktopEnv(t)
	e.srv.setupMu.Lock()
	e.srv.nodeInstalling = true
	e.srv.setupMu.Unlock()
	dir := filepath.Join(t.TempDir(), "x")
	code, b := e.do(t, "POST", "/api/setup/home", map[string]string{"path": dir})
	if code != 409 || !strings.Contains(string(b), "masih ada tugas berjalan") || len(fd.useHome) != 0 {
		t.Fatalf("%d %s %v", code, b, fd.useHome)
	}
	e.srv.setupMu.Lock()
	e.srv.nodeInstalling = false
	e.srv.setupMu.Unlock()
}

func TestSetupReportsSwitching(t *testing.T) {
	e, fd := desktopEnv(t)
	if _, raw := getSetup(t, e); !strings.Contains(raw, `"switching":false`) {
		t.Fatal(raw)
	}
	fd.switching = true
	if _, raw := getSetup(t, e); !strings.Contains(raw, `"switching":true`) {
		t.Fatal(raw)
	}
	if _, raw := getSetup(t, newEnv(t)); !strings.Contains(raw, `"switching":false`) {
		t.Fatal(raw)
	}
}

func TestSetupCommandLinkError(t *testing.T) {
	e, _ := desktopEnv(t)
	if _, raw := getSetup(t, e); !strings.Contains(raw, `"commandLinkError":""`) {
		t.Fatal(raw)
	}
	const msg = "perintah openace: /x/openace sudah ada dan bukan symlink"
	e2 := newEnvWith(t, func(c *Config) { c.CommandLinkError = msg })
	_, raw := getSetup(t, e2)
	var got struct {
		CommandLinkError string `json:"commandLinkError"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil || got.CommandLinkError != msg {
		t.Fatalf("%v %s", err, raw)
	}
}

func TestSetupDefaultProfileHidesStoreError(t *testing.T) {
	e, _ := desktopEnv(t)
	if err := e.srv.cfg.Store.Close(); err != nil {
		t.Fatal(err)
	}
	code, b := e.do(t, "POST", "/api/setup/default-profile", map[string]string{"profileId": "p1"})
	if code != 500 || string(b) != `{"error":"gagal mengisi profil bawaan"}`+"\n" {
		t.Fatalf("%d %q", code, b)
	}
}

func TestGitBashMissing(t *testing.T) {
	has := func(names ...string) func(string) (string, error) {
		return func(n string) (string, error) {
			for _, x := range names {
				if x == n {
					return n, nil
				}
			}
			return "", errors.New("not found")
		}
	}
	bash := filepath.Join(t.TempDir(), "bash.exe")
	if err := os.WriteFile(bash, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "CLAUDE_CODE_GIT_BASH_PATH" {
				return v
			}
			return ""
		}
	}
	for _, c := range []struct {
		name, goos string
		look       func(string) (string, error)
		bashPath   string
		want       bool
	}{
		{"windows claude only", "windows", has("claude"), "", true},
		{"windows with git", "windows", has("claude", "git"), "", false},
		// bash alone may be WSL's System32\bash.exe, which Claude Code never uses.
		{"windows with bash only", "windows", has("claude", "bash"), "", true},
		{"windows with CLAUDE_CODE_GIT_BASH_PATH", "windows", has("claude"), bash, false},
		{"windows with CLAUDE_CODE_GIT_BASH_PATH missing", "windows", has("claude"), bash + ".gone", true},
		{"windows no claude", "windows", has(), "", false},
		{"darwin claude only", "darwin", has("claude"), "", false},
	} {
		if got := gitBashMissing(c.goos, c.look, env(c.bashPath)); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}
