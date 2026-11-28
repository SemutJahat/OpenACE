package server

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"openace/internal/visual"
)

func TestAgentShotsLimits(t *testing.T) {
	e, _ := masterEnv(t)
	it := e.roleTask(t, "visual-analyst")
	writeProdFileBytes(t, it.dir, "source/x/video.mp4", mp4Bytes())
	writeProdFile(t, it.dir, "source/x/notes.txt", "x")
	writeProdFileBytes(t, it.dir, "video.mp4", mp4Bytes())
	for _, th := range []float64{0.01, 0.95, -0.3} {
		code, body := e.agentCall(t, "shots", it.body(map[string]any{"in": "source/x/video.mp4", "threshold": th}))
		if code != 400 || !strings.Contains(body, "threshold must be 0.05 to 0.9") {
			t.Fatalf("threshold %v: %d %s", th, code, body)
		}
	}
	if code, body := e.agentCall(t, "shots", it.body(map[string]any{"in": "source/x/notes.txt"})); code != 400 {
		t.Fatalf("txt: %d %s", code, body)
	}
	if code, body := e.agentCall(t, "shots", it.body(map[string]any{"in": "video.mp4"})); code != 400 || !strings.Contains(body, "folder") {
		t.Fatalf("no folder: %d %s", code, body)
	}
	cl := e.roleTask(t, "copy-analyst")
	writeProdFileBytes(t, cl.dir, "source/x/video.mp4", mp4Bytes())
	if code, body := e.agentCall(t, "shots", cl.body(map[string]any{"in": "source/x/video.mp4"})); code != http.StatusForbidden {
		t.Fatalf("no skill: %d %s", code, body)
	}
}

func TestAgentShotsNeedsFFmpeg(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": sleepScript}, func(c *Config) { c.Fetch = (*fakeFF)(nil).tools(t) })
	it := e.roleTask(t, "visual-analyst")
	writeProdFileBytes(t, it.dir, "source/x/video.mp4", mp4Bytes())
	code, body := e.agentCall(t, "shots", it.body(map[string]any{"in": "source/x/video.mp4"}))
	if code != 400 || !strings.Contains(body, "ffmpeg is not installed; install it on the Video tools page") {
		t.Fatalf("no ffmpeg: %d %s", code, body)
	}
}

// colorBlocks writes a video of solid colours, 1.5 s each, to path.
func colorBlocks(t *testing.T, ff, path string, colors ...string) {
	t.Helper()
	var args []string
	filter := ""
	for i, c := range colors {
		args = append(args, "-f", "lavfi", "-i", "color=c="+c+":s=360x640:r=30:d=1.5")
		filter += "[" + string(rune('0'+i)) + ":v]"
	}
	filter += "concat=n=" + string(rune('0'+len(colors))) + ":v=1:a=0[v]"
	args = append([]string{"-nostdin", "-y", "-loglevel", "error"}, args...)
	args = append(args, "-filter_complex", filter, "-map", "[v]", "-pix_fmt", "yuv420p", path)
	if out, err := exec.Command(ff, args...).CombinedOutput(); err != nil {
		t.Fatalf("make video: %v %s", err, out)
	}
}

func TestAgentShotsWrites(t *testing.T) {
	p, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(p), "ffprobe")); err != nil {
		t.Skip("ffprobe is not installed")
	}
	e := newProdEnv(t, map[string]string{"": sleepScript}, func(c *Config) { c.Fetch = sysFF(t) })
	it := e.roleTask(t, "visual-analyst")
	vid := filepath.Join(it.dir, "source", "x", "video.mp4")
	if err := os.MkdirAll(filepath.Dir(vid), 0o755); err != nil {
		t.Fatal(err)
	}
	colorBlocks(t, p, vid, "red", "blue", "green", "white")
	code, body := e.agentCall(t, "shots", it.body(map[string]any{"in": "source/x/video.mp4"}))
	if code != http.StatusOK {
		t.Fatalf("shots: %d %s", code, body)
	}
	r := decode[struct {
		Dir      string
		Count    int
		Overview []string
		File     string
	}](t, []byte(body))
	if r.Dir != "analysis/shots/x" || r.Count != 4 || r.File != "analysis/shots/x/shots.json" ||
		len(r.Overview) != 1 || r.Overview[0] != "analysis/shots/x/overview.jpg" {
		t.Fatalf("response %s", body)
	}
	b, err := os.ReadFile(filepath.Join(it.dir, r.File))
	if err != nil {
		t.Fatal(err)
	}
	res := decode[visual.Result](t, b)
	if res.Video != "source/x/video.mp4" || len(res.Shots) != 4 {
		t.Fatalf("shots.json %s", b)
	}

	// A second run on a shorter video leaves nothing of the first.
	colorBlocks(t, p, vid, "red", "blue")
	if code, body = e.agentCall(t, "shots", it.body(map[string]any{"in": "source/x/video.mp4", "threshold": 0.4})); code != http.StatusOK {
		t.Fatalf("shots again: %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(it.dir, "analysis/shots/x/004_a.jpg")); !os.IsNotExist(err) {
		t.Fatalf("old shot stays: %v", err)
	}
	ents, _ := os.ReadDir(filepath.Join(it.dir, "analysis/shots"))
	if len(ents) != 1 {
		t.Fatalf("leftovers in analysis/shots: %v", ents)
	}
}
