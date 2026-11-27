package visual

import (
	"context"
	"encoding/json"
	"image/jpeg"
	"math"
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

// colorVideo makes a video of solid colour blocks, one per (colour, seconds) pair.
func colorVideo(t *testing.T, dir string, blocks ...any) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "v.mp4")
	var args []string
	filter := ""
	n := 0
	for i := 0; i < len(blocks); i += 2 {
		args = append(args, "-f", "lavfi", "-i", "color=c="+blocks[i].(string)+":s=360x640:r=30:d="+blocks[i+1].(string))
		filter += "[" + itoa(n) + ":v]"
		n++
	}
	filter += "concat=n=" + itoa(n) + ":v=1:a=0[v]"
	args = append([]string{"-nostdin", "-y", "-hide_banner", "-loglevel", "error"}, args...)
	args = append(args, "-filter_complex", filter, "-map", "[v]", "-pix_fmt", "yuv420p", out)
	if b, err := exec.Command(filepath.Join(dir, "ffmpeg"), args...).CombinedOutput(); err != nil {
		t.Fatalf("make video: %v %s", err, b)
	}
	return out
}

func itoa(n int) string { return string(rune('0' + n)) }

func shotTimes(s []Shot) [][3]float64 {
	out := make([][3]float64, len(s))
	for i, x := range s {
		out[i] = [3]float64{x.Start, x.End, x.Duration}
	}
	return out
}

func TestSegmentMergesAndCaps(t *testing.T) {
	got := Segment([]float64{0.1, 2.0, 2.2, 5.0}, 6.0)
	want := [][3]float64{{0, 2, 2}, {2, 5, 3}, {5, 6, 1}}
	if g := shotTimes(got); len(g) != len(want) {
		t.Fatalf("shots %+v", got)
	} else {
		for i := range want {
			if g[i] != want[i] || got[i].N != i+1 {
				t.Fatalf("shot %d: %+v", i, got[i])
			}
		}
	}
	many := make([]float64, 300)
	for i := range many {
		many[i] = float64(i+1) * 0.5
	}
	capped := Segment(many, 151)
	if len(capped) != MaxShots {
		t.Fatalf("cap %d", len(capped))
	}
	if capped[0].Start != 0 || capped[len(capped)-1].End != 151 {
		t.Fatalf("capped ends %+v %+v", capped[0], capped[len(capped)-1])
	}
	for i := 1; i < len(capped); i++ {
		if capped[i].Start != capped[i-1].End || capped[i].N != i+1 {
			t.Fatalf("not contiguous at %d", i)
		}
	}
	if s := Segment(nil, 4.2); len(s) != 1 || s[0].End != 4.2 || s[0].N != 1 {
		t.Fatalf("one shot %+v", s)
	}
	// A cut within 0.4 s of the end is dropped.
	if s := Segment([]float64{3.9}, 4.2); len(s) != 1 {
		t.Fatalf("end cut %+v", s)
	}
}

func TestRunOnGeneratedVideo(t *testing.T) {
	dir := realFFmpeg(t)
	in := colorVideo(t, dir, "red", "2", "blue", "1.5", "green", "2.5")
	out := filepath.Join(t.TempDir(), "shots")
	res, err := Run(context.Background(), dir, in, out, DefaultThreshold)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Shots) != 3 {
		t.Fatalf("shots %+v", res.Shots)
	}
	if math.Abs(res.Shots[1].Start-2.0) > 1.0/30+0.01 || math.Abs(res.Shots[2].Start-3.5) > 1.0/30+0.01 {
		t.Fatalf("cut times %+v", res.Shots)
	}
	if math.Abs(res.Duration-6.0) > 0.1 {
		t.Fatalf("duration %v", res.Duration)
	}
	for _, s := range res.Shots {
		if len(s.Frames) != 3 {
			t.Fatalf("frames %+v", s)
		}
		for _, f := range s.Frames {
			if _, err := os.Stat(filepath.Join(out, f)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(res.Overview) != 1 || res.Overview[0] != "overview.jpg" {
		t.Fatalf("overview %v", res.Overview)
	}
	f, err := os.Open(filepath.Join(out, "overview.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jpeg.Decode(f); err != nil {
		t.Fatalf("overview decode: %v", err)
	}
	f.Close()
	b, err := os.ReadFile(filepath.Join(out, "shots.json"))
	if err != nil {
		t.Fatal(err)
	}
	var back Result
	if err := json.Unmarshal(b, &back); err != nil || len(back.Shots) != 3 || back.Shots[2].Frames[0] != "003_a.jpg" {
		t.Fatalf("shots.json %s %v", b, err)
	}
}

func TestRunTinyVideo(t *testing.T) {
	dir := realFFmpeg(t)
	in := colorVideo(t, dir, "red", "0.15")
	out := filepath.Join(t.TempDir(), "shots")
	res, err := Run(context.Background(), dir, in, out, DefaultThreshold)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Shots) != 1 || len(res.Shots[0].Frames) != 3 {
		t.Fatalf("shots %+v", res.Shots)
	}
	for _, f := range res.Shots[0].Frames {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Fatal(err)
		}
	}
}

// TestRunAudioOutlastsPicture: shots end at the last picture, not at the
// end of a longer audio track, so every key frame exists.
func TestRunAudioOutlastsPicture(t *testing.T) {
	dir := realFFmpeg(t)
	pic := colorVideo(t, dir, "red", "1", "blue", "1")
	out := filepath.Join(t.TempDir(), "av.mp4")
	if b, err := exec.Command(filepath.Join(dir, "ffmpeg"), "-nostdin", "-y", "-hide_banner", "-loglevel", "error",
		"-i", pic, "-f", "lavfi", "-i", "sine=frequency=440:duration=4",
		"-map", "0:v", "-map", "1:a", "-c:v", "copy", "-c:a", "aac", out).CombinedOutput(); err != nil {
		t.Fatalf("make video: %v %s", err, b)
	}
	res, err := Run(context.Background(), dir, out, t.TempDir(), DefaultThreshold)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.Shots) != 2 || res.Duration > 2.1 || res.Shots[1].End > 2.1 {
		t.Fatalf("result %+v", res)
	}
}
