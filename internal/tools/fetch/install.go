package fetch

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// DefaultReleaseURL is where the latest yt-dlp release's files are.
const DefaultReleaseURL = "https://github.com/yt-dlp/yt-dlp/releases/latest/download"

// maxDownload bounds the yt-dlp download (100 MiB). A var so tests can
// shorten it.
var maxDownload int64 = 100 << 20

// installTimeout bounds a whole install, so a stalled download cannot
// leave the state at installing. A var so tests can shorten it.
var installTimeout = 10 * time.Minute

// responseHeaderTimeout bounds the wait for a response's headers with the
// default client.
const responseHeaderTimeout = 30 * time.Second

// maxSums bounds the SHA2-256SUMS download.
const maxSums = 1 << 20

// maxInstallLog is how many log lines Status keeps.
const maxInstallLog = 200

var (
	// ErrInstallRunning is an Install while another one runs.
	ErrInstallRunning = errors.New("yt-dlp installation is already running")
	// ErrUnsupportedOS is an Install on a system without a yt-dlp build.
	ErrUnsupportedOS = errors.New("automatic yt-dlp installation is not supported on this system; install it yourself")
)

// Install states.
const (
	StateAbsent     = "absent"
	StateInstalling = "installing"
	StateReady      = "ready"
	StateFailed     = "failed"
)

// InstallStatus is the managed yt-dlp's state (absent, installing, ready,
// failed) and the last lines of the latest install's log.
type InstallStatus struct {
	State string   `json:"state"`
	Log   []string `json:"log"`
}

// Installer installs or updates the managed yt-dlp in <home>/bin from the
// latest GitHub release, checked against the release's SHA2-256SUMS.
type Installer struct {
	// Home is OpenACE's home folder.
	Home string
	// BaseURL holds the release files; "" is DefaultReleaseURL.
	BaseURL string
	// Client is the HTTP client; nil is one whose transport waits at most
	// 30 s for response headers. The whole install is bounded by 10 minutes
	// either way.
	Client *http.Client
	// GOOS and GOARCH choose the build; "" is this system's.
	GOOS, GOARCH string

	mu      sync.Mutex
	running bool
	failed  bool
	log     []string
}

// asset is the release file for goos/goarch.
func asset(goos, goarch string) (string, error) {
	switch {
	case goos == "darwin":
		return "yt-dlp_macos", nil
	case goos == "linux" && goarch == "amd64":
		return "yt-dlp_linux", nil
	case goos == "linux" && goarch == "arm64":
		return "yt-dlp_linux_aarch64", nil
	case goos == "windows" && (goarch == "amd64" || goarch == "arm64"):
		// The x64 build; on arm64 it runs under Windows 11's x64 emulation.
		return "yt-dlp.exe", nil
	}
	return "", ErrUnsupportedOS
}

// system is the GOOS and GOARCH the installer picks a build for.
func (in *Installer) system() (goos, goarch string) {
	goos, goarch = in.GOOS, in.GOARCH
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	return goos, goarch
}

// Supported is ErrUnsupportedOS when there is no yt-dlp build for the
// installer's system, so a caller can refuse before starting Install.
func (in *Installer) Supported() error {
	_, err := asset(in.system())
	return err
}

// Status reports the state: installing while Install runs, failed if the
// latest Install failed, ready if <home>/bin/yt-dlp (yt-dlp.exe on Windows)
// exists, else absent.
func (in *Installer) Status() InstallStatus {
	goos, _ := in.system()
	in.mu.Lock()
	defer in.mu.Unlock()
	st := StateAbsent
	switch {
	case in.running:
		st = StateInstalling
	case in.failed:
		st = StateFailed
	case isExecutableFor(managedYtDlp(in.Home, goos), goos):
		st = StateReady
	}
	return InstallStatus{State: st, Log: append([]string{}, in.log...)}
}

func (in *Installer) logf(format string, args ...any) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.log = append(in.log, fmt.Sprintf(format, args...))
	if n := len(in.log) - maxInstallLog; n > 0 {
		in.log = append(in.log[:0:0], in.log[n:]...)
	}
}

// Install downloads the yt-dlp build for this system and its checksum,
// verifies it, checks that it runs (--version), and only then puts it at
// <home>/bin/yt-dlp (yt-dlp.exe on Windows); on any failure the old binary
// stays. Only one Install
// runs at a time: another one gets ErrInstallRunning. A system without a
// build gets ErrUnsupportedOS.
func (in *Installer) Install(ctx context.Context) error {
	name, err := asset(in.system())
	if err != nil {
		return err
	}
	in.mu.Lock()
	if in.running {
		in.mu.Unlock()
		return ErrInstallRunning
	}
	in.running, in.failed, in.log = true, false, nil
	in.mu.Unlock()

	ictx, cancel := context.WithTimeout(ctx, installTimeout)
	version, err := in.install(ictx, name)
	if err != nil && errors.Is(ictx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
		err = fmt.Errorf("yt-dlp installation timed out (%v): %w", installTimeout, context.DeadlineExceeded)
	}
	cancel()

	in.mu.Lock()
	in.running = false
	in.failed = err != nil
	in.mu.Unlock()
	if err != nil {
		in.logf("failed: %v", err)
		return err
	}
	in.logf("yt-dlp %s installed", version)
	return nil
}

func (in *Installer) install(ctx context.Context, name string) (string, error) {
	base := strings.TrimSuffix(in.BaseURL, "/")
	if base == "" {
		base = DefaultReleaseURL
	}
	client := in.Client
	if client == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.ResponseHeaderTimeout = responseHeaderTimeout
		client = &http.Client{Transport: tr}
	}

	in.logf("download %s/SHA2-256SUMS", base)
	want, err := checksumFor(ctx, client, base+"/SHA2-256SUMS", name)
	if err != nil {
		return "", err
	}

	binDir := filepath.Join(in.Home, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", err
	}
	goos, _ := in.system()
	// On Windows the file must end in .exe to run.
	tmp, err := os.CreateTemp(binDir, exeNameFor(".yt-dlp-*", goos))
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	keep := false
	defer func() {
		_ = tmp.Close()
		if !keep {
			_ = os.Remove(tmpPath)
		}
	}()

	in.logf("download %s/%s", base, name)
	got, n, err := download(ctx, client, base+"/"+name, tmp)
	if err != nil {
		return "", err
	}
	in.logf("%d bytes, sha256 %s", n, got)
	if !strings.EqualFold(got, want) {
		return "", fmt.Errorf("yt-dlp checksum mismatch (expected %s, got %s)", want, got)
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return "", err
	}
	// Run the new binary before it replaces the old one, so a binary that
	// does not run never takes its place.
	version, err := runVersion(ctx, tmpPath)
	if err != nil {
		return "", fmt.Errorf("the new yt-dlp failed to run (--version): %w", err)
	}
	if err := os.Rename(tmpPath, managedYtDlp(in.Home, goos)); err != nil {
		return "", err
	}
	keep = true
	return version, nil
}

// get fetches url and checks for 200.
func get(ctx context.Context, client *http.Client, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("download %s: status %d", url, resp.StatusCode)
	}
	return resp, nil
}

// checksumFor reads a SHA2-256SUMS file and returns the digest on name's
// line.
func checksumFor(ctx context.Context, client *http.Client, url, name string) (string, error) {
	resp, err := get(ctx, client, url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(io.LimitReader(resp.Body, maxSums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			if b, err := hex.DecodeString(f[0]); err == nil && len(b) == sha256.Size {
				return strings.ToLower(f[0]), nil
			}
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("no checksum for %s in SHA2-256SUMS", name)
}

// download writes url's body to w, up to maxDownload, and returns its
// SHA-256 and size.
func download(ctx context.Context, client *http.Client, url string, w io.Writer) (string, int64, error) {
	resp, err := get(ctx, client, url)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	tooLarge := fmt.Errorf("the yt-dlp download is larger than %d MiB", maxDownload>>20)
	if resp.ContentLength > maxDownload {
		return "", 0, tooLarge
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, h), io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return "", n, err
	}
	if n > maxDownload {
		return "", n, tooLarge
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
