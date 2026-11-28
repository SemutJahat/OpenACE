package fetch

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"openace/internal/proc"
)

// ToolError is an ffmpeg or ffprobe run that failed; Stderr is its last
// non-empty stderr line.
type ToolError struct {
	Name   string
	Stderr string
	Err    error
}

func (e *ToolError) Error() string {
	if e.Stderr != "" {
		return e.Name + " failed: " + e.Stderr
	}
	return e.Name + " failed: " + e.Err.Error()
}

func (e *ToolError) Unwrap() error { return e.Err }

// runFF runs ffmpegDir/name with args (own process group, no OPENACE_*
// variables, whole tree ended when ctx ends). A failure is a *ToolError,
// or ctx's error once ctx has ended.
func runFF(ctx context.Context, ffmpegDir, name string, stdout io.Writer, args ...string) error {
	cmd := proc.Command(ctx, filepath.Join(ffmpegDir, ExeName(name)), args...)
	errs := &lastLine{}
	cmd.Stdout, cmd.Stderr = stdout, errs
	err := cmd.Run()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		return &ToolError{Name: name, Stderr: errs.last(), Err: err}
	}
	return nil
}

// ErrNoDuration is a media file whose duration ffprobe reports as N/A or
// not at all, as a MediaRecorder WebM (no duration in its header) does.
var ErrNoDuration = errors.New("the file has no recorded duration")

// Probe returns the duration in seconds of the media file at path, read
// with the ffprobe in ffmpegDir.
func Probe(ctx context.Context, ffmpegDir, path string) (float64, error) {
	var out bytes.Buffer
	if err := runFF(ctx, ffmpegDir, "ffprobe", &out,
		"-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", "-i", path); err != nil {
		return 0, err
	}
	line, _, _ := strings.Cut(strings.TrimSpace(out.String()), "\n")
	line = strings.TrimSpace(line)
	if line == "" || line == "N/A" {
		return 0, &ToolError{Name: "ffprobe", Err: ErrNoDuration}
	}
	sec, err := strconv.ParseFloat(line, 64)
	if err != nil || sec < 0 || math.IsNaN(sec) || math.IsInf(sec, 0) {
		return 0, &ToolError{Name: "ffprobe", Err: errors.New("could not read the duration")}
	}
	return sec, nil
}

// ExtractAudio writes the audio of in to out as a mono 44.1 kHz 128 kb/s
// MP3, with the ffmpeg in ffmpegDir, stopping after maxSec seconds when
// maxSec > 0. in and out must be absolute paths.
func ExtractAudio(ctx context.Context, ffmpegDir, in, out string, maxSec int) error {
	args := []string{"-nostdin", "-hide_banner", "-y", "-i", in, "-vn", "-ac", "1", "-ar", "44100", "-b:a", "128k"}
	if maxSec > 0 {
		args = append(args, "-t", strconv.Itoa(maxSec))
	}
	return runFF(ctx, ffmpegDir, "ffmpeg", io.Discard, append(args, out)...)
}

// CompactAudio writes the audio of in to out as a small mono 16 kHz 32 kb/s
// MP3 (about 14 MB per hour), enough for speech to text, with the ffmpeg in
// ffmpegDir. in and out must be absolute paths.
func CompactAudio(ctx context.Context, ffmpegDir, in, out string) error {
	return runFF(ctx, ffmpegDir, "ffmpeg", io.Discard,
		"-nostdin", "-hide_banner", "-y", "-i", in, "-vn", "-ac", "1", "-ar", "16000", "-b:a", "32k", out)
}
