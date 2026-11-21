package fetch

import (
	"context"
	"errors"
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
		{"darwin", "arm64"}: "compositor-darwin-arm64",
		{"darwin", "amd64"}: "compositor-darwin-x64",
		{"linux", "amd64"}:  "compositor-linux-x64-gnu",
		{"linux", "arm64"}:  "compositor-linux-arm64-gnu",
	} {
		if got, err := compositorName(in[0], in[1]); err != nil || got != want {
			t.Errorf("compositorName(%v) = %q, %v", in, got, err)
		}
	}
	if _, err := compositorName("windows", "amd64"); !errors.Is(err, errNoCompositor) {
		t.Errorf("windows: %v", err)
	}
}
