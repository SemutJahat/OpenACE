package server

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"openace/internal/tools/fetch"
)

func TestAgentFramesLimits(t *testing.T) {
	e, _ := masterEnv(t)
	it := e.roleTask(t, "visual-analyst")
	writeProdFileBytes(t, it.dir, "source/x/video.mp4", mp4Bytes())
	writeProdFile(t, it.dir, "source/x/notes.txt", "x")
	for _, n := range []int{25, 0, -1} {
		code, body := e.agentCall(t, "frames", it.body(map[string]any{"in": "source/x/video.mp4", "count": n}))
		if n == 0 {
			// 0 means the default (8): it passes the count check.
			if code == 400 && strings.Contains(body, "count must") {
				t.Fatalf("count 0: %d %s", code, body)
			}
			continue
		}
		if code != 400 || !strings.Contains(body, "count must be 1 to 24") {
			t.Fatalf("count %d: %d %s", n, code, body)
		}
	}
	code, body := e.agentCall(t, "frames", it.body(map[string]any{"in": "source/x/notes.txt", "count": 3}))
	if code != 400 {
		t.Fatalf("txt: %d %s", code, body)
	}
	cl := e.roleTask(t, "copy-analyst")
	writeProdFileBytes(t, cl.dir, "source/x/video.mp4", mp4Bytes())
	code, body = e.agentCall(t, "frames", cl.body(map[string]any{"in": "source/x/video.mp4", "count": 3}))
	if code != http.StatusForbidden {
		t.Fatalf("no skill: %d %s", code, body)
	}
}

func TestAgentFramesWrites(t *testing.T) {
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
	if out, err := exec.Command(p, "-nostdin", "-y", "-f", "lavfi", "-i", "testsrc=duration=4:size=640x360:rate=10", "-pix_fmt", "yuv420p", vid).CombinedOutput(); err != nil {
		t.Fatalf("make video: %v %s", err, out)
	}
	// A production made before this feature has no analysis/ at all.
	if err := os.RemoveAll(filepath.Join(it.dir, "analysis")); err != nil {
		t.Fatal(err)
	}

	code, body := e.agentCall(t, "frames", it.body(map[string]any{"in": "source/x/video.mp4", "count": 3}))
	if code != http.StatusOK {
		t.Fatalf("frames: %d %s", code, body)
	}
	// An earlier frame stays no longer than the next run.
	writeProdFile(t, it.dir, "analysis/frames/x/99.jpg", "old")
	if code, body = e.agentCall(t, "frames", it.body(map[string]any{"in": "source/x/video.mp4", "count": 3})); code != http.StatusOK {
		t.Fatalf("frames again: %d %s", code, body)
	}
	r := decode[struct {
		Dir   string
		Files []string
	}](t, []byte(body))
	if r.Dir != "analysis/frames/x" || len(r.Files) < 3 || len(r.Files) > 6 {
		t.Fatalf("response %s", body)
	}
	for _, f := range r.Files {
		if !strings.HasPrefix(f, "analysis/frames/x/") {
			t.Fatalf("file %s", f)
		}
		if _, err := os.Stat(filepath.Join(it.dir, f)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(it.dir, "analysis/frames/x/99.jpg")); !os.IsNotExist(err) {
		t.Fatalf("old frame stays: %v", err)
	}
	ents, _ := os.ReadDir(filepath.Join(it.dir, "analysis/frames"))
	if len(ents) != 1 {
		t.Fatalf("leftovers in analysis/frames: %v", ents)
	}
}

func TestAgentFramesNeedsFFmpeg(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": sleepScript}, func(c *Config) { c.Fetch = (*fakeFF)(nil).tools(t) })
	it := e.roleTask(t, "visual-analyst")
	writeProdFileBytes(t, it.dir, "source/x/video.mp4", mp4Bytes())
	code, body := e.agentCall(t, "frames", it.body(map[string]any{"in": "source/x/video.mp4", "count": 3}))
	if code != 400 || !strings.Contains(body, "ffmpeg is not installed; install it on the Video tools page") {
		t.Fatalf("no ffmpeg: %d %s", code, body)
	}
}

// sysFF is the system ffmpeg "on PATH".
func sysFF(t *testing.T) *fetch.Tools {
	return &fetch.Tools{Home: t.TempDir(), LookPath: exec.LookPath}
}
