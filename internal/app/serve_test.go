package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openace/internal/home"
	"openace/internal/tools/nodeinst"
)

// TestMain keeps the Antigravity bridge that Start runs off the network: its
// version check at start goes through a proxy that refuses at once.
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

// shortHome points OPENACE_HOME at a short folder: Unix socket paths are
// limited to about 104 bytes on macOS, which t.TempDir() can exceed.
func shortHome(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "oa")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("OPENACE_HOME", dir)
	return dir
}

func TestStartStop(t *testing.T) {
	shortHome(t)
	r, err := Start(context.Background(), Options{Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	defer func() {
		if !stopped {
			r.Stop()
		}
	}()
	resp, err := http.Get(r.URL() + "api/profiles")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET api/profiles: status %d", resp.StatusCode)
	}
	if n := r.Busy(); n != 0 {
		t.Fatalf("Busy() = %d, want 0", n)
	}
	sock := home.SocketPath()
	if _, err := os.Lstat(sock); err != nil {
		t.Fatalf("socket %s should exist while running: %v", sock, err)
	}
	if err := r.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	stopped = true
	if err := r.Stop(); err != nil {
		t.Fatalf("second Stop: %v", err)
	}
	if _, err := os.Lstat(sock); !os.IsNotExist(err) {
		t.Fatalf("socket %s should be gone after Stop, got %v", sock, err)
	}
}

func TestStartRefusesBusyHome(t *testing.T) {
	shortHome(t)
	first, err := Start(context.Background(), Options{Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer first.Stop()
	second, err := Start(context.Background(), Options{Addr: "127.0.0.1:0"})
	if err == nil {
		second.Stop()
		t.Fatal("second Start in the same home should fail")
	}
	if !errors.Is(err, ErrHomeBusy) {
		t.Fatalf("err = %v, want ErrHomeBusy", err)
	}
	sock := home.SocketPath()
	c, err := net.DialTimeout("unix", sock, time.Second)
	if err != nil {
		t.Fatalf("first server's socket no longer answers: %v", err)
	}
	c.Close()
}

func TestStartUsesGivenListener(t *testing.T) {
	shortHome(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Start(context.Background(), Options{Listener: ln, Addr: "ignored:1"})
	if err != nil {
		ln.Close()
		t.Fatal(err)
	}
	defer r.Stop()
	if want := "http://" + ln.Addr().String() + "/"; r.URL() != want {
		t.Fatalf("URL() = %q, want %q", r.URL(), want)
	}
}

// TestStartServesBridge: the Antigravity bridge runs in
// <home>/antigravity-bridge and answers on the given listener, behind its
// key.
func TestStartServesBridge(t *testing.T) {
	dir := shortHome(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Start(context.Background(), Options{Listener: ln})
	if err != nil {
		ln.Close()
		t.Fatal(err)
	}
	defer r.Stop()
	if r.bridge == nil {
		t.Fatal("bridge not started")
	}
	if fi, err := os.Stat(filepath.Join(dir, "antigravity-bridge")); err != nil || !fi.IsDir() {
		t.Fatalf("bridge home: %v", err)
	}
	for _, c := range []struct{ method, path string }{
		{"GET", "bridge/v1/models"},
		{"POST", "bridge/v1/responses"},
	} {
		req, _ := http.NewRequest(c.method, r.URL()+c.path, strings.NewReader(`{"model":"gemini-3-pro","input":"hi"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		// Read to the end, so the next request reuses this connection rather
		// than leaving a new, unused one that Shutdown waits 5 s for.
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s %s without key: %d, want 401", c.method, c.path, resp.StatusCode)
		}
	}
	resp, err := http.Get(r.URL() + "api/bridge/accounts")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "[]" {
		t.Fatalf("GET api/bridge/accounts: %d %s", resp.StatusCode, body)
	}
}

func TestStartLinksCommand(t *testing.T) {
	needsUnix(t)
	dir := shortHome(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Start(context.Background(), Options{Listener: ln})
	if err != nil {
		ln.Close()
		t.Fatal(err)
	}
	defer r.Stop()
	link := filepath.Join(dir, "run", "bin", "openace")
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("%s should be a symlink: %v", link, err)
	}
	got, err := filepath.EvalSymlinks(link)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(exe)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("link resolves to %q, want %q", got, want)
	}
	if err := r.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}

func TestStartPortTakenStartsNothing(t *testing.T) {
	shortHome(t)
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	if r, err := Start(context.Background(), Options{Addr: taken.Addr().String()}); err == nil {
		r.Stop()
		t.Fatal("Start on a taken port should fail")
	}
	// The failed Start released everything: its socket is gone and a second
	// Start on a free port works.
	if _, err := os.Lstat(home.SocketPath()); !os.IsNotExist(err) {
		t.Fatalf("socket should be removed after a failed Start, got %v", err)
	}
	r, err := Start(context.Background(), Options{Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("second Start: %v", err)
	}
	r.Stop()
}

func TestStartWiresManagedNode(t *testing.T) {
	needsSh(t)
	dir := shortHome(t)
	// A fake managed node: only a Node found through rm.Managed (and reported
	// through Config.Node) can make prereqs say managed with this path.
	fake := filepath.Join(dir, "bin", "node", "bin", "node")
	if err := os.MkdirAll(filepath.Dir(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho v26.13.1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := (&nodeinst.Installer{Home: dir}).NodePath(); got != fake {
		t.Fatalf("NodePath() = %q, want %q", got, fake)
	}
	r, err := Start(context.Background(), Options{Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	resp, err := http.Get(r.URL() + "api/prereqs")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body struct {
		Node struct {
			Path    string `json:"path"`
			Managed bool   `json:"managed"`
			Wanted  string `json:"wanted"`
		} `json:"node"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if !body.Node.Managed || body.Node.Path != fake || body.Node.Wanted != nodeinst.Version {
		t.Fatalf("prereqs node = %+v, want managed at %q", body.Node, fake)
	}
}

// countingDesktop is a server.Desktop that counts RefreshPath calls.
type countingDesktop struct{ refreshed atomic.Int32 }

func (d *countingDesktop) PickFolder(context.Context) (string, error) { return "", nil }
func (d *countingDesktop) UseHome(string) error                       { return nil }
func (d *countingDesktop) RefreshPath()                               { d.refreshed.Add(1) }
func (d *countingDesktop) Switching() bool                            { return false }

func TestStartPassesDesktop(t *testing.T) {
	shortHome(t)
	d := &countingDesktop{}
	r, err := Start(context.Background(), Options{Addr: "127.0.0.1:0", Desktop: d})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	resp, err := http.Post(r.URL()+"api/setup/path/refresh", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("POST api/setup/path/refresh: status %d", resp.StatusCode)
	}
	if n := d.refreshed.Load(); n != 1 {
		t.Fatalf("RefreshPath called %d times, want 1: Desktop did not reach the server", n)
	}
}

func TestStartReportsCommandLinkError(t *testing.T) {
	needsUnix(t)
	dir := shortHome(t)
	bin := filepath.Join(dir, "run", "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	// A regular file where the link goes: EnsureCommandLink refuses it.
	if err := os.WriteFile(filepath.Join(bin, "openace"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Start(context.Background(), Options{Listener: ln, Stderr: io.Discard})
	if err != nil {
		ln.Close()
		t.Fatal(err)
	}
	defer r.Stop()
	resp, err := http.Get(r.URL() + "api/setup")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got struct {
		CommandLinkError string `json:"commandLinkError"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.CommandLinkError, "is not a symlink") {
		t.Fatalf("commandLinkError = %q", got.CommandLinkError)
	}
}
