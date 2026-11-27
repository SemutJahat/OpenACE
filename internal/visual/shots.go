// Package visual breaks a reference video into shots for `openace shots`:
// cut times found with ffmpeg's scene score, three key frames per shot and
// a numbered overview sheet. The method follows rea-video
// (https://github.com/JuneYaooo/rea-video, Apache-2.0); no rea-video code
// is used.
package visual

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"openace/internal/proc"
	"openace/internal/tools/fetch"
)

const (
	// DefaultThreshold is the ffmpeg scene score above which a frame starts a new shot.
	DefaultThreshold = 0.3
	// MaxShots caps the shots of one video; shorter ones merge into neighbours.
	MaxShots = 120
	// minGap merges cuts closer than this (seconds) to the previous cut or an end.
	minGap = 0.4
	// frameInset keeps the first and last key frame off the cut (seconds).
	frameInset = 0.1
	// frameScale keeps a key frame at most 720 px wide, never enlarged.
	frameScale = "scale='min(720,iw)':-2"
)

// Shot is one shot of the video, in seconds rounded to 2 decimals. Frames
// are file names relative to the output folder.
type Shot struct {
	N        int      `json:"n"`
	Start    float64  `json:"start"`
	End      float64  `json:"end"`
	Duration float64  `json:"duration"`
	Frames   []string `json:"frames"`
}

// Result is what Run writes to shots.json. Video is set by the caller.
type Result struct {
	Video    string   `json:"video"`
	Duration float64  `json:"duration"`
	Shots    []Shot   `json:"shots"`
	Overview []string `json:"overview"`
}

var ptsRe = regexp.MustCompile(`pts_time:\s*([0-9]+(?:\.[0-9]+)?)`)

// Cuts returns the times (seconds) where ffmpeg's scene score passes threshold.
func Cuts(ctx context.Context, ffmpegDir, video string, threshold float64) ([]float64, error) {
	var stderr bytes.Buffer
	cmd := proc.Command(ctx, filepath.Join(ffmpegDir, fetch.ExeName("ffmpeg")),
		"-nostdin", "-hide_banner", "-i", video, "-an",
		"-vf", "select='gt(scene,"+strconv.FormatFloat(threshold, 'f', -1, 64)+")',showinfo",
		"-f", "null", "-")
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, &fetch.ToolError{Name: "ffmpeg", Stderr: lastLine(stderr.String()), Err: err}
	}
	var cuts []float64
	for _, line := range strings.Split(stderr.String(), "\n") {
		if !strings.Contains(line, "Parsed_showinfo") {
			continue
		}
		if m := ptsRe.FindStringSubmatch(line); m != nil {
			if t, err := strconv.ParseFloat(m[1], 64); err == nil {
				cuts = append(cuts, t)
			}
		}
	}
	return cuts, nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// Segment turns cut times into contiguous shots covering [0, duration]:
// cuts closer than 0.4 s to the previous cut or to either end are dropped,
// then the shortest shot merges into its shorter neighbour until at most
// MaxShots remain. Shots are numbered from 1.
func Segment(cuts []float64, duration float64) []Shot {
	sorted := append([]float64(nil), cuts...)
	sort.Float64s(sorted)
	bounds := []float64{0}
	for _, c := range sorted {
		if c-bounds[len(bounds)-1] < minGap || duration-c < minGap {
			continue
		}
		bounds = append(bounds, c)
	}
	bounds = append(bounds, duration)
	for len(bounds)-1 > MaxShots {
		// Shot i spans bounds[i]..bounds[i+1]; drop the boundary that joins
		// the shortest shot to its shorter neighbour.
		short := 0
		for i := 1; i < len(bounds)-1; i++ {
			if bounds[i+1]-bounds[i] < bounds[short+1]-bounds[short] {
				short = i
			}
		}
		drop := short + 1 // boundary with the next shot
		last := len(bounds) - 2
		if short == last || (short > 0 && bounds[short]-bounds[short-1] < bounds[short+2]-bounds[short+1]) {
			drop = short // boundary with the previous shot
		}
		bounds = append(bounds[:drop], bounds[drop+1:]...)
	}
	shots := make([]Shot, 0, len(bounds)-1)
	for i := 0; i+1 < len(bounds); i++ {
		s, e := round2(bounds[i]), round2(bounds[i+1])
		shots = append(shots, Shot{N: i + 1, Start: s, End: e, Duration: round2(e - s)})
	}
	return shots
}

// frameTimes are the first, middle and last key frame times of a shot.
func frameTimes(s Shot) [3]float64 {
	mid := (s.Start + s.End) / 2
	if s.End-s.Start < 2*frameInset {
		return [3]float64{mid, mid, mid}
	}
	return [3]float64{s.Start + frameInset, mid, s.End - frameInset}
}

// grab writes the frame at second t of video to out as a JPEG.
func grab(ctx context.Context, ffmpegDir, video, out string, t float64) error {
	var stderr bytes.Buffer
	cmd := proc.Command(ctx, filepath.Join(ffmpegDir, fetch.ExeName("ffmpeg")),
		"-nostdin", "-hide_banner", "-y", "-ss", strconv.FormatFloat(math.Max(t, 0), 'f', 3, 64), "-i", video,
		"-frames:v", "1", "-vf", frameScale, "-q:v", "3", out)
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		return &fetch.ToolError{Name: "ffmpeg", Stderr: lastLine(stderr.String()), Err: err}
	}
	if st, err := os.Stat(out); err != nil || st.Size() == 0 {
		return &fetch.ToolError{Name: "ffmpeg", Err: fmt.Errorf("no frame at second %.3f", t)}
	}
	return nil
}

// videoDuration is the length of the first video stream, so shots end at
// the last picture even when the audio runs longer; containers that record
// no stream duration (WebM, MKV) fall back to the file's duration.
func videoDuration(ctx context.Context, ffmpegDir, video string) (float64, error) {
	var out bytes.Buffer
	cmd := proc.Command(ctx, filepath.Join(ffmpegDir, fetch.ExeName("ffprobe")),
		"-v", "error", "-select_streams", "v:0", "-show_entries", "stream=duration",
		"-of", "default=noprint_wrappers=1:nokey=1", "-i", video)
	cmd.Stdout = &out
	if err := cmd.Run(); err == nil {
		line, _, _ := strings.Cut(strings.TrimSpace(out.String()), "\n")
		if sec, err := strconv.ParseFloat(strings.TrimSpace(line), 64); err == nil && sec > 0 && !math.IsInf(sec, 0) {
			return sec, nil
		}
	} else if ctxErr := ctx.Err(); ctxErr != nil {
		return 0, ctxErr
	}
	return fetch.Probe(ctx, ffmpegDir, video)
}

// Run cuts video into shots and writes, into outDir, three key frames per
// shot (NNN_a.jpg, NNN_b.jpg, NNN_c.jpg), the overview sheets and
// shots.json. outDir is created if needed.
func Run(ctx context.Context, ffmpegDir, video, outDir string, threshold float64) (Result, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return Result{}, err
	}
	dur, err := videoDuration(ctx, ffmpegDir, video)
	if err != nil {
		return Result{}, err
	}
	cuts, err := Cuts(ctx, ffmpegDir, video, threshold)
	if err != nil {
		return Result{}, err
	}
	shots := Segment(cuts, dur)
	mids := make([]string, len(shots))
	for i := range shots {
		ts := frameTimes(shots[i])
		names := make([]string, 3)
		for j, suffix := range []string{"a", "b", "c"} {
			names[j] = fmt.Sprintf("%03d_%s.jpg", shots[i].N, suffix)
		}
		// The middle frame first: it is the fallback when an edge frame
		// lands past the last decodable frame.
		if err := grab(ctx, ffmpegDir, video, filepath.Join(outDir, names[1]), ts[1]); err != nil {
			return Result{}, err
		}
		for _, j := range []int{0, 2} {
			out := filepath.Join(outDir, names[j])
			if err := grab(ctx, ffmpegDir, video, out, ts[j]); err != nil {
				if ctx.Err() != nil {
					return Result{}, ctx.Err()
				}
				if err := copyFile(filepath.Join(outDir, names[1]), out); err != nil {
					return Result{}, err
				}
			}
		}
		shots[i].Frames = names
		mids[i] = filepath.Join(outDir, names[1])
	}
	overview, err := writeOverview(mids, outDir)
	if err != nil {
		return Result{}, err
	}
	res := Result{Duration: round2(dur), Shots: shots, Overview: overview}
	if err := WriteJSON(outDir, res); err != nil {
		return Result{}, err
	}
	return res, nil
}

// WriteJSON writes res to outDir/shots.json.
func WriteJSON(outDir string, res Result) error {
	b, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(outDir, "shots.json"), append(b, '\n'), 0o644)
}

func copyFile(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, b, 0o644)
}
