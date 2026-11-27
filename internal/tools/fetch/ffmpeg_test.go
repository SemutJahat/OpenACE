package fetch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeFFmpegDir writes ffmpeg and ffprobe stand-ins into a folder. Each
// appends its arguments, one per line and then "--END--", to dir/<name>.log
// and its environment to dir/<name>.env. ffprobe prints probeOut; ffmpeg
// writes "mp3" to its last argument. A file dir/fail makes both print noise
// and then an error line on stderr and exit 1; dir/hold makes them sleep.
func fakeFFmpegDir(t *testing.T, probeOut string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		log, env := filepath.Join(dir, name+".log"), filepath.Join(dir, name+".env")
		body := `for a; do printf '%s\n' "$a" >> "` + log + `"; done
echo "--END--" >> "` + log + `"
env > "` + env + `"
[ -f "` + dir + `/hold" ] && sleep 30
if [ -f "` + dir + `/fail" ]; then
  echo "some noise" >&2
  echo "` + name + `: Invalid data found when processing input" >&2
  echo "" >&2
  exit 1
fi
`
		if name == "ffprobe" {
			body += `printf '%s\n' "` + probeOut + `"` + "\n"
		} else {
			body += `for a; do last="$a"; done; printf mp3 > "$last"` + "\n"
		}
		writeExe(t, filepath.Join(dir, name), body)
	}
	return dir
}

func readArgs(t *testing.T, dir, name string) [][]string {
	t.Helper()
	return invocations(t, filepath.Join(dir, name+".log"))
}

func TestProbeReadsDuration(t *testing.T) {
	dir := fakeFFmpegDir(t, "42.500000")
	in := filepath.Join(t.TempDir(), "-odd name.mp4")
	sec, err := Probe(context.Background(), dir, in)
	if err != nil || sec != 42.5 {
		t.Fatalf("Probe = %v, %v", sec, err)
	}
	runs := readArgs(t, dir, "ffprobe")
	want := []string{"-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", "-i", in}
	if len(runs) != 1 || !slices.Equal(runs[0], want) {
		t.Fatalf("args %q", runs)
	}
}

func TestProbeBadOutput(t *testing.T) {
	// N/A or nothing (a MediaRecorder WebM has no duration in its header)
	// is an unknown duration; other text is an unreadable one.
	for _, out := range []string{"N/A", ""} {
		dir := fakeFFmpegDir(t, out)
		_, err := Probe(context.Background(), dir, "/x.webm")
		if !errors.Is(err, ErrNoDuration) {
			t.Fatalf("%q: err = %v", out, err)
		}
	}
	for _, out := range []string{"abc", "-3", "NaN"} {
		dir := fakeFFmpegDir(t, out)
		_, err := Probe(context.Background(), dir, "/x.mp4")
		if err == nil || errors.Is(err, ErrNoDuration) {
			t.Fatalf("%q: err = %v", out, err)
		}
	}
}

func TestProbeFailureCarriesLastLine(t *testing.T) {
	dir := fakeFFmpegDir(t, "1")
	writeExe(t, filepath.Join(dir, "fail"), "")
	_, err := Probe(context.Background(), dir, "/x.mp4")
	var te *ToolError
	if !errors.As(err, &te) || te.Stderr != "ffprobe: Invalid data found when processing input" ||
		err.Error() != "ffprobe failed: ffprobe: Invalid data found when processing input" {
		t.Fatalf("err %v", err)
	}
}

func TestExtractAudioArgs(t *testing.T) {
	t.Setenv("OPENACE_TOKEN", "secret-token")
	dir := fakeFFmpegDir(t, "1")
	work := t.TempDir()
	in, out := filepath.Join(work, "video.mp4"), filepath.Join(work, "tmp", "audio.mp3")
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ExtractAudio(context.Background(), dir, in, out, 0); err != nil {
		t.Fatal(err)
	}
	runs := readArgs(t, dir, "ffmpeg")
	want := []string{"-nostdin", "-hide_banner", "-y", "-i", in, "-vn", "-ac", "1", "-ar", "44100", "-b:a", "128k", out}
	if len(runs) != 1 || !slices.Equal(runs[0], want) {
		t.Fatalf("args %q", runs)
	}
	// A limit stops the output after that many seconds.
	if err := ExtractAudio(context.Background(), dir, in, out, 1201); err != nil {
		t.Fatal(err)
	}
	runs = readArgs(t, dir, "ffmpeg")
	want = []string{"-nostdin", "-hide_banner", "-y", "-i", in, "-vn", "-ac", "1", "-ar", "44100", "-b:a", "128k", "-t", "1201", out}
	if len(runs) != 2 || !slices.Equal(runs[1], want) {
		t.Fatalf("args %q", runs)
	}
	if b, _ := os.ReadFile(out); string(b) != "mp3" {
		t.Fatalf("out %q", b)
	}
	env, _ := os.ReadFile(filepath.Join(dir, "ffmpeg.env"))
	if strings.Contains(string(env), "OPENACE_") {
		t.Fatalf("OPENACE_ env reached ffmpeg: %s", env)
	}
}

func TestExtractAudioFailure(t *testing.T) {
	dir := fakeFFmpegDir(t, "1")
	writeExe(t, filepath.Join(dir, "fail"), "")
	err := ExtractAudio(context.Background(), dir, "/in.mp4", filepath.Join(t.TempDir(), "a.mp3"), 0)
	var te *ToolError
	if !errors.As(err, &te) || err.Error() != "ffmpeg failed: ffmpeg: Invalid data found when processing input" {
		t.Fatalf("err %v", err)
	}
}

func TestExtractAudioKilledOnCancel(t *testing.T) {
	dir := fakeFFmpegDir(t, "1")
	writeExe(t, filepath.Join(dir, "hold"), "")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := ExtractAudio(ctx, dir, "/in.mp4", filepath.Join(t.TempDir(), "a.mp3"), 0)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("not killed")
	}
}

func TestCompactAudioArgs(t *testing.T) {
	dir := fakeFFmpegDir(t, "1")
	work := t.TempDir()
	in, out := filepath.Join(work, "audio.mp3"), filepath.Join(work, ".stt-audio.mp3")
	if err := CompactAudio(context.Background(), dir, in, out); err != nil {
		t.Fatal(err)
	}
	runs := readArgs(t, dir, "ffmpeg")
	want := []string{"-nostdin", "-hide_banner", "-y", "-i", in, "-vn", "-ac", "1", "-ar", "16000", "-b:a", "32k", out}
	if len(runs) != 1 || !slices.Equal(runs[0], want) {
		t.Fatalf("args %q", runs)
	}
}
