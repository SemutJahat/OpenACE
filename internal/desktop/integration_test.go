package desktop_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openace/internal/app"
	"openace/internal/desktop"
)

// TestMain keeps the Antigravity bridge that app.Start runs off the network:
// its version check at start goes through a proxy that refuses at once.
// Requests to loopback addresses, the tests' own, are never proxied.
func TestMain(m *testing.M) {
	for _, k := range []string{"HTTPS_PROXY", "HTTP_PROXY"} {
		os.Setenv(k, "http://127.0.0.1:1")
	}
	for _, k := range []string{"NO_PROXY", "no_proxy"} {
		os.Unsetenv(k)
	}
	os.Exit(m.Run())
}

// shortDir is a folder with a short path: Unix socket paths are limited to
// about 104 bytes on macOS, which t.TempDir() can exceed.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "oa")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func setupHome(t *testing.T, base string) (string, bool) {
	t.Helper()
	resp, err := http.Get(base + "api/setup")
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	var s struct {
		Home    string `json:"home"`
		Desktop bool   `json:"desktop"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&s) != nil {
		return "", false
	}
	if !s.Desktop {
		t.Fatal("GET api/setup: desktop = false, the Controller did not reach the server")
	}
	return s.Home, true
}

// TestSwitchHomeThroughAPI runs the real server under the Controller and
// switches its home through POST /api/setup/home, the request served by
// the very server that restarts.
func TestSwitchHomeThroughAPI(t *testing.T) {
	t.Setenv("OPENACE_HOME", "")
	oldHome, newHome := shortDir(t), shortDir(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	cfgPath := filepath.Join(t.TempDir(), "app.json")
	if err := desktop.SaveConfig(cfgPath, desktop.AppConfig{Home: oldHome, Port: port}); err != nil {
		t.Fatal(err)
	}
	c := &desktop.Controller{ConfigPath: cfgPath, RestartDelay: 50 * time.Millisecond}
	reloaded := make(chan string, 1)
	c.Reload = func(url string) { reloaded <- url }
	c.OnRestartError = func(err error) { t.Errorf("restart failed: %v", err) }
	c.Start = func(ctx context.Context, ln net.Listener) (desktop.Runner, error) {
		return app.Start(ctx, app.Options{Listener: ln, Desktop: c})
	}
	if _, err := c.Launch(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer c.Stop()
	base := c.URL()
	if h, ok := setupHome(t, base); !ok || h != oldHome {
		t.Fatalf("home before = %q (%v), want %q", h, ok, oldHome)
	}

	body := strings.NewReader(`{"path":` + strconvQuote(newHome) + `}`)
	resp, err := http.Post(base+"api/setup/home", "application/json", body)
	if err != nil {
		t.Fatalf("POST api/setup/home: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST api/setup/home: status %d, want 202", resp.StatusCode)
	}
	select {
	case url := <-reloaded:
		if url != base {
			t.Fatalf("reloaded %s, want the same address %s", url, base)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the server was not restarted")
	}
	if h, ok := setupHome(t, base); !ok || h != newHome {
		t.Fatalf("home after = %q (%v), want %q", h, ok, newHome)
	}
	if _, err := os.Stat(filepath.Join(newHome, "openace.db")); err != nil {
		t.Fatalf("new home has no database: %v", err)
	}
	cfg, err := desktop.LoadConfig(cfgPath)
	if err != nil || cfg.Home != newHome || cfg.Port != port {
		t.Fatalf("app.json = %+v, %v; want home %q port %d", cfg, err, newHome, port)
	}
}

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
