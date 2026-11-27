// Package nodeinst installs a managed Node.js under <home>/bin/node, used
// only by the Remotion render and never put on the PATH of agent sessions.
package nodeinst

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
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"openace/internal/proc"
)

// Version is the Node.js release OpenACE installs (the LTS line when this
// was written; Remotion's template needs 18 or newer).
const Version = "v26.13.1"

// DefaultBaseURL is where Node.js release folders are.
const DefaultBaseURL = "https://nodejs.org/dist"

// maxDownload bounds the archive download (200 MiB). A var so tests can
// shorten it.
var maxDownload int64 = 200 << 20

// installTimeout bounds a whole install. A var so tests can shorten it.
var installTimeout = 15 * time.Minute

// responseHeaderTimeout bounds the wait for a response's headers with the
// default client.
const responseHeaderTimeout = 30 * time.Second

// maxSums bounds the SHASUMS256.txt download.
const maxSums = 1 << 20

// maxInstallLog is how many log lines Status keeps.
const maxInstallLog = 200

var (
	// ErrRunning is an Install while another one runs.
	ErrRunning = errors.New("Node installation is already running")
	// ErrUnsupported is an Install on a system without a Node build.
	ErrUnsupported = errors.New("automatic Node installation is not supported on this system; install it yourself")
)

// Install states.
const (
	StateAbsent     = "absent"
	StateInstalling = "installing"
	StateReady      = "ready"
	StateFailed     = "failed"
)

// Status is the managed Node's state (absent, installing, ready, failed)
// and the last lines of the latest install's log.
type Status struct {
	State string   `json:"state"`
	Log   []string `json:"log"`
}

// Installer installs or updates the managed Node in <home>/bin/node from
// nodejs.org, checked against the release's SHASUMS256.txt.
type Installer struct {
	// Home is OpenACE's home folder.
	Home string
	// BaseURL holds the release folders; "" is DefaultBaseURL.
	BaseURL string
	// Client is the HTTP client; nil is one whose transport waits at most
	// 30 s for response headers. The whole install is bounded by 15 minutes
	// either way.
	Client *http.Client
	// GOOS and GOARCH choose the build; "" is this system's.
	GOOS, GOARCH string

	mu      sync.Mutex
	running bool
	failed  bool
	log     []string
}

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

// Archive is the release file for the installer's system, or ErrUnsupported.
func (in *Installer) Archive() (string, error) {
	goos, goarch := in.system()
	switch {
	case goos == "darwin" && goarch == "arm64":
		return "node-" + Version + "-darwin-arm64.tar.gz", nil
	case goos == "darwin" && goarch == "amd64":
		return "node-" + Version + "-darwin-x64.tar.gz", nil
	case goos == "windows" && (goarch == "amd64" || goarch == "arm64"):
		// x64 on arm64 too (Windows 11 emulates it): Remotion ships only a
		// win32-x64-msvc compositor, which npm skips under an arm64 Node.
		return "node-" + Version + "-win-x64.zip", nil
	}
	return "", ErrUnsupported
}

func (in *Installer) nodeDir() string { return filepath.Join(in.Home, "bin", "node") }

// NodePath is the managed node binary when it exists, else "".
func (in *Installer) NodePath() string {
	goos, _ := in.system()
	p := filepath.Join(in.nodeDir(), "bin", "node")
	if goos == "windows" {
		p = filepath.Join(in.nodeDir(), "node.exe")
	}
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p
	}
	return ""
}

// Status reports the state: installing while Install runs, failed if the
// latest Install failed, ready if the managed node exists, else absent.
func (in *Installer) Status() Status {
	in.mu.Lock()
	defer in.mu.Unlock()
	st := StateAbsent
	switch {
	case in.running:
		st = StateInstalling
	case in.failed:
		st = StateFailed
	case in.NodePath() != "":
		st = StateReady
	}
	return Status{State: st, Log: append([]string{}, in.log...)}
}

func (in *Installer) logf(format string, args ...any) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.appendLogLocked(fmt.Sprintf(format, args...))
}

// appendLogLocked adds line to the install log, keeping the last
// maxInstallLog lines. in.mu must be held.
func (in *Installer) appendLogLocked(line string) {
	in.log = append(in.log, line)
	if n := len(in.log) - maxInstallLog; n > 0 {
		in.log = append(in.log[:0:0], in.log[n:]...)
	}
}

// Install downloads Node for this system and its checksums, verifies the
// archive, extracts it beside the final folder, checks that it runs, and
// only then swaps it in as <home>/bin/node; on any failure the old Node
// stays. Only one Install runs at a time: another one gets ErrRunning.
func (in *Installer) Install(ctx context.Context) error {
	name, err := in.Archive()
	if err != nil {
		return err
	}
	in.mu.Lock()
	if in.running {
		in.mu.Unlock()
		return ErrRunning
	}
	in.running, in.failed, in.log = true, false, nil
	in.mu.Unlock()

	ictx, cancel := context.WithTimeout(ctx, installTimeout)
	err = in.install(ictx, name)
	if err != nil && errors.Is(ictx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
		err = fmt.Errorf("Node installation timed out (%v): %w", installTimeout, context.DeadlineExceeded)
	}
	cancel()

	// The last log line goes in with the end state, so a poll never sees
	// failed without its reason.
	in.mu.Lock()
	in.running = false
	in.failed = err != nil
	if err != nil {
		in.appendLogLocked(fmt.Sprintf("failed: %v", err))
	} else {
		in.appendLogLocked(fmt.Sprintf("Node %s installed", Version))
	}
	in.mu.Unlock()
	return err
}

func (in *Installer) install(ctx context.Context, name string) error {
	base := strings.TrimSuffix(in.BaseURL, "/")
	if base == "" {
		base = DefaultBaseURL
	}
	client := in.Client
	if client == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.ResponseHeaderTimeout = responseHeaderTimeout
		client = &http.Client{Transport: tr}
	}
	relURL := base + "/" + Version

	in.logf("download %s/SHASUMS256.txt", relURL)
	want, err := checksumFor(ctx, client, relURL+"/SHASUMS256.txt", name)
	if err != nil {
		return err
	}

	binDir := filepath.Join(in.Home, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return err
	}
	dl, err := os.CreateTemp(binDir, ".node-dl-*")
	if err != nil {
		return err
	}
	dlPath := dl.Name()
	defer func() {
		_ = dl.Close()
		_ = os.Remove(dlPath)
	}()
	in.logf("download %s/%s", relURL, name)
	got, n, err := download(ctx, client, relURL+"/"+name, dl)
	if err != nil {
		return err
	}
	in.logf("%d bytes, sha256 %s", n, got)
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("Node checksum mismatch (expected %s, got %s)", want, got)
	}

	tmpDir, err := os.MkdirTemp(binDir, ".node-tmp-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	in.logf("extract to %s", filepath.Base(tmpDir))
	if strings.HasSuffix(name, ".zip") {
		err = extractZip(dl, n, tmpDir)
	} else {
		if _, err = dl.Seek(0, io.SeekStart); err == nil {
			err = extractTarGz(dl, tmpDir)
		}
	}
	if err != nil {
		return fmt.Errorf("extracting Node failed: %w", err)
	}

	// Run the new node before it replaces the old one, so a Node that does
	// not run never takes its place.
	goos, _ := in.system()
	newNode := filepath.Join(tmpDir, "bin", "node")
	if goos == "windows" {
		newNode = filepath.Join(tmpDir, "node.exe")
	}
	cmd := exec.CommandContext(ctx, newNode, "--version")
	proc.HideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("the new Node failed to run (--version): %w", err)
	}
	in.logf("node --version: %s", strings.TrimSpace(string(out)))

	return swap(tmpDir, in.nodeDir(), binDir)
}

// swap replaces final with fresh: the old folder is renamed aside, the new
// one renamed into place, then the old one removed. A failed second rename
// puts the old folder back.
func swap(fresh, final, binDir string) error {
	var old string
	if _, err := os.Lstat(final); err == nil {
		old = filepath.Join(binDir, fmt.Sprintf(".node-old-%d", time.Now().UnixNano()))
		if err := os.Rename(final, old); err != nil {
			return err
		}
	}
	if err := os.Rename(fresh, final); err != nil {
		if old != "" {
			_ = os.Rename(old, final)
		}
		return err
	}
	if old != "" {
		_ = os.RemoveAll(old)
	}
	return nil
}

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

// checksumFor reads a SHASUMS256.txt file and returns the digest on name's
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
	return "", fmt.Errorf("no checksum for %s in SHASUMS256.txt", name)
}

// download writes url's body to w, up to maxDownload, and returns its
// SHA-256 and size.
func download(ctx context.Context, client *http.Client, url string, w io.Writer) (string, int64, error) {
	resp, err := get(ctx, client, url)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	tooLarge := fmt.Errorf("the Node download is larger than %d MiB", maxDownload>>20)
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
