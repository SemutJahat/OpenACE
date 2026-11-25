package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"openace/internal/home"
)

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

func TestIsCommand(t *testing.T) {
	for _, n := range []string{"serve", "hook", "report", "plan", "director", "version"} {
		if !IsCommand(n) {
			t.Errorf("IsCommand(%q) = false, want true", n)
		}
	}
	for _, n := range []string{"", "-psn_0_1", "foo"} {
		if IsCommand(n) {
			t.Errorf("IsCommand(%q) = true, want false", n)
		}
	}
}

// countingDesktop is a server.Desktop that counts RefreshPath calls.
type countingDesktop struct{ refreshed atomic.Int32 }

func (d *countingDesktop) PickFolder(context.Context) (string, error) { return "", nil }
func (d *countingDesktop) UseHome(string) error                       { return nil }
func (d *countingDesktop) RefreshPath()                               { d.refreshed.Add(1) }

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
