//go:build !windows

// Package loginpath reads the PATH of the user's login shell. An app opened
// from Finder does not inherit the terminal's PATH, so agent CLIs and node
// would not be found without it.
//
// Adapted from enowX's daemon/loginpath_unix.go (MIT license, see
// third_party/enowx/LICENSE).
package loginpath

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const marker = "__OPENACE_PATH__"

// applyTimeout bounds how long Apply waits for the login shell.
const applyTimeout = 5 * time.Second

// Parse returns the text between the first two markers in out. Shell startup
// files may print noise around it. Empty text is reported as false.
func Parse(out []byte) (string, bool) {
	s := string(out)
	start := strings.Index(s, marker)
	if start < 0 {
		return "", false
	}
	s = s[start+len(marker):]
	end := strings.Index(s, marker)
	if end < 0 {
		return "", false
	}
	path := strings.TrimSpace(s[:end])
	return path, path != ""
}

// Valid reports whether path is usable as PATH: at least one entry, and
// every entry an absolute path. Empty entries (a stray ':') are ignored.
// A shell that prints something else (an unexpanded "$PATH", a message)
// must not replace the PATH the app has.
func Valid(path string) bool {
	n := 0
	for _, p := range filepath.SplitList(path) {
		if p == "" {
			continue
		}
		if !filepath.IsAbs(p) {
			return false
		}
		n++
	}
	return n > 0
}

// WithUserBin puts <home>/.local/bin first in path when that folder exists
// and path does not list it yet.
func WithUserBin(path, home string) string {
	if home == "" {
		return path
	}
	bin := filepath.Join(home, ".local", "bin")
	if fi, err := os.Stat(bin); err != nil || !fi.IsDir() {
		return path
	}
	for _, p := range filepath.SplitList(path) {
		if p == bin {
			return path
		}
	}
	if path == "" {
		return bin
	}
	return bin + string(os.PathListSeparator) + path
}

// Read runs shell as an interactive login shell and returns its PATH, which
// must be Valid. ctx bounds the run.
func Read(ctx context.Context, shell string) (string, error) {
	cmd := exec.CommandContext(ctx, shell, "-ilc", "printf '"+marker+"%s"+marker+"' \"$PATH\"")
	cmd.Stdin = nil
	cmd.Stderr = nil
	var out bytes.Buffer
	cmd.Stdout = &out
	// A grandchild holding the pipe open must not outlive the timeout.
	cmd.WaitDelay = 500 * time.Millisecond
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("loginpath: %s: %w", shell, err)
	}
	path, ok := Parse(out.Bytes())
	if !ok {
		return "", fmt.Errorf("loginpath: %s tidak mengembalikan PATH", shell)
	}
	if !Valid(path) {
		return "", fmt.Errorf("loginpath: %s mengembalikan PATH tidak valid: %q", shell, path)
	}
	return path, nil
}

// Apply sets this process's PATH from the login shell ($SHELL, or /bin/sh)
// and reports whether it did. On failure PATH stays as it was and the error
// goes to logf.
func Apply(logf func(string, ...any)) bool {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), applyTimeout)
	defer cancel()
	path, err := Read(ctx, shell)
	if err != nil {
		logf("openace: gagal membaca PATH login shell: %v", err)
		return false
	}
	home, _ := os.UserHomeDir()
	if err := os.Setenv("PATH", WithUserBin(path, home)); err != nil {
		logf("openace: gagal mengatur PATH: %v", err)
		return false
	}
	return true
}
