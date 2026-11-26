package fetch

import (
	"bytes"
	"context"
	"errors"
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

// managedYtDlp is where Installer puts yt-dlp on goos.
func managedYtDlp(home, goos string) string {
	return filepath.Join(home, "bin", exeNameFor("yt-dlp", goos))
}

// ExeName is name as an executable file on this system: name.exe on
// Windows, name elsewhere.
func ExeName(name string) string { return exeNameFor(name, runtime.GOOS) }

func exeNameFor(name, goos string) string {
	if goos == "windows" {
		return name + ".exe"
	}
	return name
}

// YtDlp finds yt-dlp: the managed <home>/bin/yt-dlp (yt-dlp.exe on
// Windows) first, then yt-dlp on PATH. version is the first line of its
// --version ("" if that fails). path is "" when there is none.
func (t *Tools) YtDlp(ctx context.Context) (path, version string, managed bool) {
	return t.ytDlp(ctx, runtime.GOOS)
}

func (t *Tools) ytDlp(ctx context.Context, goos string) (path, version string, managed bool) {
	if p := managedYtDlp(t.Home, goos); isExecutableFor(p, goos) {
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

// FFmpegDir finds a folder holding both ffmpeg and ffprobe (.exe on
// Windows): the one of ffmpeg on PATH (source "system"), else the Remotion
// compositor package for this system under
// <home>/remotion-template/node_modules (source "remotion"). Both are ""
// when there is none.
func (t *Tools) FFmpegDir() (dir, source string) {
	return t.ffmpegDir(runtime.GOOS, runtime.GOARCH)
}

func (t *Tools) ffmpegDir(goos, goarch string) (dir, source string) {
	ffmpeg, ffprobe := exeNameFor("ffmpeg", goos), exeNameFor("ffprobe", goos)
	if p, err := t.lookPath("ffmpeg"); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			d := filepath.Dir(abs)
			if isExecutableFor(filepath.Join(d, ffprobe), goos) {
				return d, "system"
			}
		}
	}
	name, err := compositorName(goos, goarch)
	if err != nil {
		return "", ""
	}
	d := filepath.Join(t.Home, "remotion-template", "node_modules", "@remotion", name)
	if isExecutableFor(filepath.Join(d, ffmpeg), goos) && isExecutableFor(filepath.Join(d, ffprobe), goos) {
		return d, "remotion"
	}
	return "", ""
}

var errNoCompositor = errors.New("tidak ada compositor Remotion untuk sistem ini")

// compositorName is Remotion's compositor package for goos/goarch. Remotion
// ships no Windows arm64 compositor: there OpenACE's Node is the x64 build
// (run under Windows 11's x64 emulation), which installs the x64 one.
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
	case "windows/amd64", "windows/arm64":
		return "compositor-win32-x64-msvc", nil
	}
	return "", errNoCompositor
}

// isExecutable reports whether p is a file this system can run: a regular
// file, with an execute bit except on Windows.
func isExecutable(p string) bool { return proc.IsExecutable(p) }

func isExecutableFor(p, goos string) bool { return proc.IsExecutableFor(p, goos) }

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
