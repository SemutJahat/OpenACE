package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const goodBinary = "#!/bin/sh\necho 2026.11.01\n"

type release struct {
	asset   string // asset name served
	body    string // asset content
	sum     string // hex digest in SHA2-256SUMS; "" = the body's
	block   chan struct{}
	entered chan struct{}
	length  string // Content-Length to send instead of the real one
	hits    atomic.Int32
}

func (rl *release) server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/SHA2-256SUMS":
			sum := rl.sum
			if sum == "" {
				h := sha256.Sum256([]byte(rl.body))
				sum = hex.EncodeToString(h[:])
			}
			fmt.Fprintf(w, "%s  yt-dlp\n%s  %s\n%s  yt-dlp.exe\n", strings.Repeat("0", 64), sum, rl.asset, strings.Repeat("1", 64))
		case "/" + rl.asset:
			rl.hits.Add(1)
			if rl.entered != nil {
				close(rl.entered)
				rl.entered = nil
			}
			if rl.block != nil {
				<-rl.block
			}
			if rl.length != "" {
				w.Header().Set("Content-Length", rl.length)
			}
			_, _ = w.Write([]byte(rl.body))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newInstaller(t *testing.T, srv *httptest.Server) *Installer {
	return &Installer{Home: t.TempDir(), BaseURL: srv.URL, Client: srv.Client(), GOOS: "linux", GOARCH: "arm64"}
}

// binLeftovers lists files in <home>/bin other than yt-dlp.
func binLeftovers(t *testing.T, home string) []string {
	t.Helper()
	ents, err := os.ReadDir(filepath.Join(home, "bin"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		if e.Name() != "yt-dlp" {
			out = append(out, e.Name())
		}
	}
	return out
}

const oldBinary = "#!/bin/sh\necho 2025.01.01\n"

func writeOld(t *testing.T, home string) {
	t.Helper()
	writeExe(t, filepath.Join(home, "bin", "yt-dlp"), "echo 2025.01.01\n")
}

// checkOld asserts the old managed binary is untouched and nothing else
// was left in <home>/bin.
func checkOld(t *testing.T, home string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(home, "bin", "yt-dlp"))
	if err != nil || string(b) != oldBinary {
		t.Fatalf("old binary = %q, %v", b, err)
	}
	if left := binLeftovers(t, home); len(left) != 0 {
		t.Fatalf("leftovers: %v", left)
	}
}

func TestInstallVerifiesChecksum(t *testing.T) {
	needsSh(t)
	rl := &release{asset: "yt-dlp_linux_aarch64", body: goodBinary}
	in := newInstaller(t, rl.server(t))
	if s := in.Status(); s.State != "absent" {
		t.Fatalf("state before = %q", s.State)
	}
	if err := in.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(in.Home, "bin", "yt-dlp")
	b, err := os.ReadFile(p)
	if err != nil || string(b) != goodBinary {
		t.Fatalf("binary = %q, %v", b, err)
	}
	fi, _ := os.Stat(p)
	if fi.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %v", fi.Mode())
	}
	if left := binLeftovers(t, in.Home); len(left) != 0 {
		t.Fatalf("leftovers: %v", left)
	}
	s := in.Status()
	if s.State != "ready" || len(s.Log) == 0 || !strings.Contains(strings.Join(s.Log, "\n"), "2026.11.01") {
		t.Fatalf("status = %+v", s)
	}
	// A fresh Installer on the same home sees the managed binary.
	if s := (&Installer{Home: in.Home}).Status(); s.State != "ready" {
		t.Fatalf("fresh state = %q", s.State)
	}
}

func TestInstallAssetNames(t *testing.T) {
	needsSh(t) // the fake release binary is a sh script
	for _, c := range []struct{ goos, goarch, asset, file string }{
		{"darwin", "arm64", "yt-dlp_macos", "yt-dlp"},
		{"darwin", "amd64", "yt-dlp_macos", "yt-dlp"},
		{"linux", "amd64", "yt-dlp_linux", "yt-dlp"},
		{"linux", "arm64", "yt-dlp_linux_aarch64", "yt-dlp"},
		{"windows", "amd64", "yt-dlp.exe", "yt-dlp.exe"},
		{"windows", "arm64", "yt-dlp.exe", "yt-dlp.exe"}, // x64 build under emulation
	} {
		rl := &release{asset: c.asset, body: goodBinary}
		in := newInstaller(t, rl.server(t))
		in.GOOS, in.GOARCH = c.goos, c.goarch
		if err := in.Install(context.Background()); err != nil || rl.hits.Load() != 1 {
			t.Errorf("%s/%s: err = %v, hits = %d", c.goos, c.goarch, err, rl.hits.Load())
		}
		ents, _ := os.ReadDir(filepath.Join(in.Home, "bin"))
		if len(ents) != 1 || ents[0].Name() != c.file {
			t.Errorf("%s/%s: bin = %v", c.goos, c.goarch, ents)
		}
		if s := in.Status(); s.State != StateReady {
			t.Errorf("%s/%s: state = %q", c.goos, c.goarch, s.State)
		}
	}
}

func TestInstallRejectsBadChecksum(t *testing.T) {
	rl := &release{asset: "yt-dlp_linux_aarch64", body: goodBinary, sum: strings.Repeat("ab", 32)}
	in := newInstaller(t, rl.server(t))
	writeOld(t, in.Home)
	err := in.Install(context.Background())
	if err == nil {
		t.Fatal("bad checksum accepted")
	}
	checkOld(t, in.Home)
	if left := binLeftovers(t, in.Home); len(left) != 0 {
		t.Fatalf("leftovers: %v", left)
	}
	if s := in.Status(); s.State != "failed" || len(s.Log) == 0 {
		t.Fatalf("status = %+v", s)
	}
}

func TestInstallRejectsMissingChecksumLine(t *testing.T) {
	rl := &release{asset: "yt-dlp_linux", body: goodBinary} // sums list yt-dlp_linux, installer wants aarch64
	srv := rl.server(t)
	in := newInstaller(t, srv)
	if err := in.Install(context.Background()); err == nil {
		t.Fatal("installed without a checksum line")
	}
}

func TestInstallRejectsTooLarge(t *testing.T) {
	old := maxDownload
	maxDownload = 1024
	t.Cleanup(func() { maxDownload = old })
	big := "#!/bin/sh\necho 1\n" + strings.Repeat("#", 2048) + "\n"

	t.Run("streamed", func(t *testing.T) {
		rl := &release{asset: "yt-dlp_linux_aarch64", body: big}
		in := newInstaller(t, rl.server(t))
		writeOld(t, in.Home)
		if err := in.Install(context.Background()); err == nil {
			t.Fatal("too large accepted")
		}
		checkOld(t, in.Home)
		if left := binLeftovers(t, in.Home); len(left) != 0 {
			t.Fatalf("leftovers: %v", left)
		}
	})
	t.Run("declared", func(t *testing.T) {
		rl := &release{asset: "yt-dlp_linux_aarch64", body: goodBinary, length: "104857601"}
		in := newInstaller(t, rl.server(t))
		maxDownload = old
		defer func() { maxDownload = 1024 }()
		writeOld(t, in.Home)
		if err := in.Install(context.Background()); err == nil {
			t.Fatal("declared too large accepted")
		}
		checkOld(t, in.Home)
	})
}

func TestInstallKeepsOldOnFailure(t *testing.T) {
	bad := "#!/bin/sh\necho broken >&2\nexit 1\n"
	rl := &release{asset: "yt-dlp_linux_aarch64", body: bad}
	in := newInstaller(t, rl.server(t))
	old := filepath.Join(in.Home, "bin", "yt-dlp")
	writeExe(t, old, "echo 2025.01.01\n")
	if err := in.Install(context.Background()); err == nil {
		t.Fatal("binary failing --version accepted")
	}
	b, err := os.ReadFile(old)
	if err != nil || string(b) != "#!/bin/sh\necho 2025.01.01\n" {
		t.Fatalf("old binary = %q, %v", b, err)
	}
	if left := binLeftovers(t, in.Home); len(left) != 0 {
		t.Fatalf("leftovers: %v", left)
	}
	if s := in.Status(); s.State != "failed" {
		t.Fatalf("state = %q", s.State)
	}
}

func TestInstallSingleFlight(t *testing.T) {
	needsSh(t)
	rl := &release{asset: "yt-dlp_linux_aarch64", body: goodBinary, block: make(chan struct{}), entered: make(chan struct{})}
	entered := rl.entered
	in := newInstaller(t, rl.server(t))
	done := make(chan error, 1)
	go func() { done <- in.Install(context.Background()) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("download never started")
	}
	if s := in.Status(); s.State != "installing" {
		t.Fatalf("state while running = %q", s.State)
	}
	if err := in.Install(context.Background()); !errors.Is(err, ErrInstallRunning) {
		t.Fatalf("second Install = %v", err)
	}
	close(rl.block)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if s := in.Status(); s.State != "ready" {
		t.Fatalf("state after = %q", s.State)
	}
	// Once finished, another run is allowed (that is how updates work).
	if err := in.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// TestInstallTimesOut: a release server that stalls mid-download must not
// leave the state stuck at installing.
func TestInstallTimesOut(t *testing.T) {
	old := installTimeout
	installTimeout = 500 * time.Millisecond
	t.Cleanup(func() { installTimeout = old })
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/SHA2-256SUMS" {
			fmt.Fprintf(w, "%s  yt-dlp_linux_aarch64\n", strings.Repeat("0", 64))
			return
		}
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte("#!/bin/sh\n"))
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-stop:
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(stop) })
	in := &Installer{Home: t.TempDir(), BaseURL: srv.URL, GOOS: "linux", GOARCH: "arm64"} // default client
	writeOld(t, in.Home)
	start := time.Now()
	err := in.Install(context.Background())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("Install did not stop at its deadline")
	}
	s := in.Status()
	if s.State != "failed" || len(s.Log) == 0 || !strings.Contains(s.Log[len(s.Log)-1], "timed out") {
		t.Fatalf("status = %+v", s)
	}
	checkOld(t, in.Home)
}

func TestInstallUnsupportedOS(t *testing.T) {
	for _, c := range [][2]string{{"windows", "386"}, {"linux", "386"}, {"freebsd", "amd64"}} {
		in := &Installer{Home: t.TempDir(), BaseURL: "http://127.0.0.1:1", GOOS: c[0], GOARCH: c[1]}
		err := in.Install(context.Background())
		if !errors.Is(err, ErrUnsupportedOS) || err.Error() != "automatic yt-dlp installation is not supported on this system; install it yourself" {
			t.Errorf("%v: err = %v", c, err)
		}
		if s := in.Status(); s.State != "absent" {
			t.Errorf("%v: state = %q", c, s.State)
		}
		if err := in.Supported(); !errors.Is(err, ErrUnsupportedOS) {
			t.Errorf("%v: Supported = %v", c, err)
		}
	}
	for _, c := range [][2]string{{"darwin", "arm64"}, {"darwin", "amd64"}, {"linux", "amd64"}, {"linux", "arm64"}, {"windows", "amd64"}, {"windows", "arm64"}} {
		in := &Installer{GOOS: c[0], GOARCH: c[1]}
		if err := in.Supported(); err != nil {
			t.Errorf("%v: Supported = %v", c, err)
		}
	}
}

func TestInstallLogKeepsLast200(t *testing.T) {
	in := &Installer{Home: t.TempDir()}
	for i := range 250 {
		in.logf("line %d", i)
	}
	s := in.Status()
	if len(s.Log) != 200 || s.Log[0] != "line 50" || s.Log[199] != "line 249" {
		t.Fatalf("log = %d lines, first %q", len(s.Log), s.Log[0])
	}
}
