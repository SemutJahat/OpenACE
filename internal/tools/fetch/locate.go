package fetch

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"openace/internal/proc"
)

// versionTimeout bounds a "--version" run (a first run of a PyInstaller
// yt-dlp unpacks itself and can take a while).
const versionTimeout = 60 * time.Second

// Tools finds yt-dlp and ffmpeg.
type Tools struct {
	// Home is OpenACE's home folder.
	Home string
	// LookPath searches PATH; nil is exec.LookPath.
	LookPath func(string) (string, error)
}

func (t *Tools) lookPath(name string) (string, error) {
	if t.LookPath != nil {
		return t.LookPath(name)
	}
	return exec.LookPath(name)
}

// managedYtDlp is where Installer puts yt-dlp.
func managedYtDlp(home string) string { return filepath.Join(home, "bin", "yt-dlp") }

// YtDlp finds yt-dlp: the managed <home>/bin/yt-dlp first, then yt-dlp on
// PATH. version is the first line of its --version ("" if that fails).
// path is "" when there is none.
func (t *Tools) YtDlp(ctx context.Context) (path, version string, managed bool) {
	if p := managedYtDlp(t.Home); isExecutable(p) {
		return p, binVersion(ctx, p), true
	}
	p, err := t.lookPath("yt-dlp")
	if err != nil {
		return "", "", false
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return p, binVersion(ctx, p), false
}

// FFmpegDir finds a folder holding both ffmpeg and ffprobe: the one of
// ffmpeg on PATH (source "system"), else the Remotion compositor package
// for this system under <home>/remotion-template/node_modules (source
// "remotion"). Both are "" when there is none.
func (t *Tools) FFmpegDir() (dir, source string) {
	if p, err := t.lookPath("ffmpeg"); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			d := filepath.Dir(abs)
			if isExecutable(filepath.Join(d, "ffprobe")) {
				return d, "system"
			}
		}
	}
	name, err := compositorName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", ""
	}
	d := filepath.Join(t.Home, "remotion-template", "node_modules", "@remotion", name)
	if isExecutable(filepath.Join(d, "ffmpeg")) && isExecutable(filepath.Join(d, "ffprobe")) {
		return d, "remotion"
	}
	return "", ""
}

var errNoCompositor = errors.New("tidak ada compositor Remotion untuk sistem ini")

// compositorName is Remotion's compositor package for goos/goarch.
func compositorName(goos, goarch string) (string, error) {
	switch goos + "/" + goarch {
	case "darwin/arm64":
		return "compositor-darwin-arm64", nil
	case "darwin/amd64":
		return "compositor-darwin-x64", nil
	case "linux/amd64":
		return "compositor-linux-x64-gnu", nil
	case "linux/arm64":
		return "compositor-linux-arm64-gnu", nil
	}
	return "", errNoCompositor
}

// isExecutable reports whether p is a regular file with an execute bit.
func isExecutable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
}

// binVersion runs "bin --version" and returns its first line, or "".
func binVersion(ctx context.Context, bin string) string {
	v, err := runVersion(ctx, bin)
	if err != nil {
		return ""
	}
	return v
}

// runVersion runs "bin --version" (own process group, no OPENACE_*
// variables) and returns its first output line.
func runVersion(ctx context.Context, bin string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	var out, errOut bytes.Buffer
	cmd := proc.Command(ctx, bin, "--version")
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		if msg := strings.TrimSpace(errOut.String()); msg != "" {
			return "", errors.New(lastNonEmpty(msg))
		}
		return "", err
	}
	v, _, _ := strings.Cut(strings.TrimSpace(out.String()), "\n")
	v = strings.TrimSpace(v)
	if v == "" {
		return "", errors.New("--version tidak mencetak apa pun")
	}
	return v, nil
}

func lastNonEmpty(s string) string {
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}
