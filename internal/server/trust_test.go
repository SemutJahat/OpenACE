package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"openace/internal/home"
)

// trustEnv is a server whose agents' trust files live in a fake home with
// a Claude config and an Antigravity CLI folder.
func trustEnv(t *testing.T) (*testEnv, string) {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	fake := t.TempDir()
	if err := os.WriteFile(filepath.Join(fake, ".claude.json"), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(fake, ".gemini", "antigravity-cli"), 0o700); err != nil {
		t.Fatal(err)
	}
	e := newEnvWith(t, func(c *Config) { c.TrustHome = fake }, "sleep", "5")
	return e, fake
}

func (e *testEnv) start(t *testing.T, agentID, dir string) SessionInfo {
	t.Helper()
	body := map[string]any{"profileId": e.profile(t, agentID)}
	if dir != "" {
		body["dir"] = dir
	}
	code, out := e.do(t, "POST", "/api/sessions", body)
	if code != http.StatusCreated {
		t.Fatalf("create session: %d %s", code, out)
	}
	var s SessionInfo
	if err := json.Unmarshal(out, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestClaudeSessionTrustsSessionsRoot(t *testing.T) {
	e, fake := trustEnv(t)
	s := e.start(t, "claude", "")
	root := filepath.Dir(home.SessionDir(s.ID))
	if s.Dir != home.SessionDir(s.ID) {
		t.Fatalf("dir %s", s.Dir)
	}
	var cfg struct {
		Theme    string
		Projects map[string]map[string]any
	}
	data, _ := os.ReadFile(filepath.Join(fake, ".claude.json"))
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Theme != "dark" || len(cfg.Projects) != 1 || cfg.Projects[root]["hasTrustDialogAccepted"] != true {
		t.Fatalf(".claude.json:\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(fake, ".gemini", "antigravity-cli", "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("antigravity settings written for a claude session: %v", err)
	}
}

func TestAntigravitySessionTrustsItsDir(t *testing.T) {
	e, fake := trustEnv(t)
	s := e.start(t, "antigravity", "")
	var settings struct{ TrustedWorkspaces []string }
	data, err := os.ReadFile(filepath.Join(fake, ".gemini", "antigravity-cli", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(settings.TrustedWorkspaces, []string{home.SessionDir(s.ID)}) {
		t.Fatalf("settings.json:\n%s", data)
	}
	if data, _ := os.ReadFile(filepath.Join(fake, ".claude.json")); string(data) != `{"theme":"dark"}` {
		t.Fatalf(".claude.json changed for an antigravity session:\n%s", data)
	}
}

func TestChosenDirNeverTrusted(t *testing.T) {
	e, fake := trustEnv(t)
	claudeFile := filepath.Join(fake, ".claude.json")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(claudeFile, old, old); err != nil {
		t.Fatal(err)
	}
	for _, agentID := range []string{"claude", "antigravity"} {
		e.start(t, agentID, t.TempDir())
	}
	fi, _ := os.Stat(claudeFile)
	if data, _ := os.ReadFile(claudeFile); string(data) != `{"theme":"dark"}` || !fi.ModTime().Equal(old) {
		t.Fatalf(".claude.json changed:\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(fake, ".gemini", "antigravity-cli", "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("antigravity settings written: %v", err)
	}
}
