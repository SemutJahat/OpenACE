package fetch

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
)

// frameScale keeps a frame at most 720 px wide, never enlarged.
const frameScale = "scale='min(720,iw)':-2"

// frameName is the file name of frame n.
func frameName(n int) string { return fmt.Sprintf("%02d.jpg", n) }

// FramesAt writes one JPEG per timestamp (seconds) of in into outDir, as
// NN.jpg numbered from start, at most 720 px wide, with the ffmpeg in
// ffmpegDir. It returns the absolute paths. in and outDir must be absolute.
func FramesAt(ctx context.Context, ffmpegDir, in, outDir string, at []float64, start int) ([]string, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	var outs []string
	for i, t := range at {
		out := filepath.Join(outDir, frameName(start+i))
		err := runFF(ctx, ffmpegDir, "ffmpeg", io.Discard,
			"-nostdin", "-hide_banner", "-y", "-ss", strconv.FormatFloat(t, 'f', -1, 64), "-i", in,
			"-frames:v", "1", "-vf", frameScale, "-q:v", "3", out)
		if err != nil {
			return nil, err
		}
		if st, err := os.Stat(out); err != nil || st.Size() == 0 {
			return nil, &ToolError{Name: "ffmpeg", Err: fmt.Errorf("tidak ada frame pada detik %s", strconv.FormatFloat(t, 'f', -1, 64))}
		}
		outs = append(outs, out)
	}
	return outs, nil
}

// SceneFrames writes the frames of in where the scene changes (more than
// 0.4), at most max of them, into outDir as NN.jpg numbered from start. It
// returns the absolute paths, possibly none.
func SceneFrames(ctx context.Context, ffmpegDir, in, outDir string, max, start int) ([]string, error) {
	if max <= 0 {
		return nil, nil
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	err := runFF(ctx, ffmpegDir, "ffmpeg", io.Discard,
		"-nostdin", "-hide_banner", "-y", "-i", in,
		"-vf", "select='gt(scene,0.4)',"+frameScale+",format=yuvj420p", "-fps_mode", "vfr", "-frames:v", strconv.Itoa(max),
		"-q:v", "3", "-start_number", strconv.Itoa(start), filepath.Join(outDir, "%02d.jpg"))
	if err != nil {
		return nil, err
	}
	var outs []string
	for i := 0; i < max; i++ {
		out := filepath.Join(outDir, frameName(start+i))
		if st, err := os.Stat(out); err != nil || st.Size() == 0 {
			break
		}
		outs = append(outs, out)
	}
	return outs, nil
}
