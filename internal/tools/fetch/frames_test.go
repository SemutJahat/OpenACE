package fetch

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// realFFmpeg is the folder of a system ffmpeg and ffprobe, or skips.
func realFFmpeg(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	dir := filepath.Dir(p)
	if _, err := os.Stat(filepath.Join(dir, "ffprobe")); err != nil {
		t.Skip("ffprobe is not installed")
	}
	return dir
}

// testVideo makes a 4-second testsrc video.
func testVideo(t *testing.T, dir string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "v.mp4")
	if err := runFF(context.Background(), dir, "ffmpeg", nil,
		"-nostdin", "-y", "-f", "lavfi", "-i", "testsrc=duration=4:size=1280x720:rate=10", "-pix_fmt", "yuv420p", out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestFramesAt(t *testing.T) {
	dir := realFFmpeg(t)
	in := testVideo(t, dir)
	out := t.TempDir()
	files, err := FramesAt(context.Background(), dir, in, out, []float64{0.5, 1.5, 2.5}, 1)
	if err != nil || len(files) != 3 {
		t.Fatalf("files = %v, err = %v", files, err)
	}
	for i, want := range []string{"01.jpg", "02.jpg", "03.jpg"} {
		if files[i] != filepath.Join(out, want) {
			t.Fatalf("files[%d] = %s", i, files[i])
		}
		b, err := os.ReadFile(files[i])
		if err != nil || len(b) < 2 || b[0] != 0xFF || b[1] != 0xD8 {
			t.Fatalf("%s is not a JPEG", files[i])
		}
	}
}

func TestSceneFramesCap(t *testing.T) {
	dir := realFFmpeg(t)
	in := testVideo(t, dir)
	files, err := SceneFrames(context.Background(), dir, in, t.TempDir(), 2, 4)
	if err != nil || len(files) > 2 {
		t.Fatalf("files = %v, err = %v", files, err)
	}
	for _, f := range files {
		if _, err := os.Stat(f); err != nil {
			t.Fatal(err)
		}
	}
}
