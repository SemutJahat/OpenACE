package fetch

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// lookIn returns a LookPath that finds names only in dir.
func lookIn(dir string) func(string) (string, error) {
	return func(name string) (string, error) {
		if dir == "" {
			return "", exec.ErrNotFound
		}
		p := filepath.Join(dir, name)
		if !isExecutable(p) {
			return "", exec.ErrNotFound
		}
		return p, nil
	}
}

func TestYtDlpPrefersManaged(t *testing.T) {
	home := t.TempDir()
	sys := t.TempDir()
	writeExe(t, filepath.Join(sys, "yt-dlp"), "echo 2025.01.01\n")
	tools := &Tools{Home: home, LookPath: lookIn(sys)}

	// Only on PATH.
	p, v, managed := tools.YtDlp(context.Background())
	if p != filepath.Join(sys, "yt-dlp") || v != "2025.01.01" || managed {
		t.Fatalf("PATH: %q %q %v", p, v, managed)
	}

	// Managed copy wins.
	writeExe(t, filepath.Join(home, "bin", "yt-dlp"), "echo 2026.11.01\n")
	p, v, managed = tools.YtDlp(context.Background())
	if p != filepath.Join(home, "bin", "yt-dlp") || v != "2026.11.01" || !managed {
		t.Fatalf("managed: %q %q %v", p, v, managed)
	}

	// Nothing anywhere.
	none := &Tools{Home: t.TempDir(), LookPath: lookIn("")}
	if p, v, managed := none.YtDlp(context.Background()); p != "" || v != "" || managed {
		t.Fatalf("absent: %q %q %v", p, v, managed)
	}
}

func TestRunVersionSurfacesTimeout(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "yt-dlp")
	writeExe(t, bin, "echo noise >&2\nsleep 30\n")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := runVersion(ctx, bin); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func TestFFmpegDirFallsBackToRemotion(t *testing.T) {
	name, err := compositorName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Skip("Remotion tidak punya compositor untuk sistem ini")
	}
	home := t.TempDir()
	comp := filepath.Join(home, "remotion-template", "node_modules", "@remotion", name)

	// Nothing: empty.
	tools := &Tools{Home: home, LookPath: lookIn("")}
	if d, s := tools.FFmpegDir(); d != "" || s != "" {
		t.Fatalf("absent: %q %q", d, s)
	}

	// Remotion with only ffmpeg is not enough.
	writeExe(t, filepath.Join(comp, "ffmpeg"), "exit 0\n")
	if d, s := tools.FFmpegDir(); d != "" || s != "" {
		t.Fatalf("ffmpeg only: %q %q", d, s)
	}

	// Remotion with both.
	writeExe(t, filepath.Join(comp, "ffprobe"), "exit 0\n")
	if d, s := tools.FFmpegDir(); d != comp || s != "remotion" {
		t.Fatalf("remotion: %q %q", d, s)
	}

	// System with only ffmpeg still falls back to Remotion.
	sys := t.TempDir()
	writeExe(t, filepath.Join(sys, "ffmpeg"), "exit 0\n")
	tools.LookPath = lookIn(sys)
	if d, s := tools.FFmpegDir(); d != comp || s != "remotion" {
		t.Fatalf("system ffmpeg only: %q %q", d, s)
	}

	// System with both wins.
	writeExe(t, filepath.Join(sys, "ffprobe"), "exit 0\n")
	if d, s := tools.FFmpegDir(); d != sys || s != "system" {
		t.Fatalf("system: %q %q", d, s)
	}
}

func TestCompositorName(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"darwin", "arm64"}:  "compositor-darwin-arm64",
		{"darwin", "amd64"}:  "compositor-darwin-x64",
		{"linux", "amd64"}:   "compositor-linux-x64-gnu",
		{"linux", "arm64"}:   "compositor-linux-arm64-gnu",
		{"windows", "amd64"}: "compositor-win32-x64-msvc",
		{"windows", "arm64"}: "compositor-win32-x64-msvc", // x64 Node under emulation
	} {
		if got, err := compositorName(in[0], in[1]); err != nil || got != want {
			t.Errorf("compositorName(%v) = %q, %v", in, got, err)
		}
	}
	if _, err := compositorName("freebsd", "amd64"); !errors.Is(err, errNoCompositor) {
		t.Errorf("freebsd: %v", err)
	}
}

// touchFile writes an empty file without execute bits, as every file looks
// on Windows.
func touchFile(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFFmpegDirWindows(t *testing.T) {
	home := t.TempDir()
	comp := filepath.Join(home, "remotion-template", "node_modules", "@remotion", "compositor-win32-x64-msvc")
	tools := &Tools{Home: home, LookPath: lookIn("")}
	for _, arch := range []string{"amd64", "arm64"} {
		if d, s := tools.ffmpegDir("windows", arch); d != "" || s != "" {
			t.Fatalf("%s absent: %q %q", arch, d, s)
		}
	}

	// Remotion's compositor ships ffmpeg.exe and ffprobe.exe.
	touchFile(t, filepath.Join(comp, "ffmpeg.exe"))
	touchFile(t, filepath.Join(comp, "ffprobe.exe"))
	for _, arch := range []string{"amd64", "arm64"} {
		if d, s := tools.ffmpegDir("windows", arch); d != comp || s != "remotion" {
			t.Fatalf("%s remotion: %q %q", arch, d, s)
		}
	}

	// ffmpeg.exe on PATH with ffprobe.exe beside it wins.
	sys := t.TempDir()
	touchFile(t, filepath.Join(sys, "ffmpeg.exe"))
	touchFile(t, filepath.Join(sys, "ffprobe.exe"))
	tools.LookPath = func(name string) (string, error) {
		if name == "ffmpeg" {
			return filepath.Join(sys, "ffmpeg.exe"), nil
		}
		return "", exec.ErrNotFound
	}
	if d, s := tools.ffmpegDir("windows", "amd64"); d != sys || s != "system" {
		t.Fatalf("system: %q %q", d, s)
	}
}

func TestYtDlpManagedWindows(t *testing.T) {
	home := t.TempDir()
	p := filepath.Join(home, "bin", "yt-dlp.exe")
	touchFile(t, p)
	tools := &Tools{Home: home, LookPath: lookIn("")}
	if got, _, managed := tools.ytDlp(context.Background(), "windows"); got != p || !managed {
		t.Fatalf("windows managed: %q %v", got, managed)
	}
	if got, _, _ := tools.ytDlp(context.Background(), "linux"); got != "" {
		t.Fatalf("linux sees %q", got)
	}
}

func TestExeName(t *testing.T) {
	if got := exeNameFor("ffprobe", "windows"); got != "ffprobe.exe" {
		t.Errorf("windows: %q", got)
	}
	if got := exeNameFor("ffprobe", "darwin"); got != "ffprobe" {
		t.Errorf("darwin: %q", got)
	}
}
