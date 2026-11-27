package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"openace/internal/store"
)

const (
	exportPost    = `{"title":"Lebah menari","description":"Kenapa lebah menari","tags":["lebah","sains"]}`
	exportCaption = `{"caption":"Lebah menari","hashtags":["lebah","sains"]}`
	exportAlign   = `{"words":[{"text":"Halo","start":0,"end":0.5},{"text":"lebah","start":0.5,"end":1}]}`
)

// exportTask runs a one-task production whose role has skill
// export-package, rendering through f (nil: no Render).
func exportTask(t *testing.T, f *fakeRender) (*prodEnv, imageTask) {
	t.Helper()
	e := renderEnv(t, f)
	if err := e.srv.cfg.Skills.Put("export-package", "---\nname: export-package\ndescription: Paket ekspor uji\n---\nUji.\n"); err != nil {
		t.Fatal(err)
	}
	code, body := e.do(t, "PUT", "/api/roles/pengekspor-uji", map[string]any{"name": "Pengekspor", "goal": "Mengemas",
		"instructions": "Kemas.", "outputs": []string{"export/youtube-shorts/post.json"}, "skills": []string{"export-package"}})
	wantCode(t, "put role", code, body, 200)
	return e, e.roleTask(t, "pengekspor-uji")
}

type exportResp struct {
	Platform string `json:"platform"`
	Files    []struct {
		Name  string `json:"name"`
		Bytes int64  `json:"bytes"`
	} `json:"files"`
	Seconds  float64  `json:"seconds"`
	SRT      bool     `json:"srt"`
	PackedAt string   `json:"packedAt"`
	Warnings []string `json:"warnings"`
	Error    string   `json:"error"`
}

func (e *prodEnv) exportPack(t *testing.T, it imageTask, fields map[string]any) (int, exportResp, string) {
	t.Helper()
	code, body := e.agentCall(t, "export-pack", it.body(fields))
	var r exportResp
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatalf("response %d %q: %v", code, body, err)
	}
	return code, r, body
}

func (r exportResp) names() []string {
	var out []string
	for _, f := range r.Files {
		out = append(out, f.Name)
	}
	return out
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

func TestExportPackRegistersArtifacts(t *testing.T) {
	e, it := exportTask(t, newFakeRender(t, fakeNPM, true))
	writeProdFile(t, it.dir, "renders/video.mp4", "fake-mp4")
	writeProdFile(t, it.dir, "audio/alignment.json", exportAlign)
	writeProdFileBytes(t, it.dir, "slides/a.png", testPNG(t))
	writeProdFile(t, it.dir, "export/youtube-shorts/post.json", exportPost)
	writeProdFile(t, it.dir, "export/youtube-shorts/old.txt", "sisa paket lama")

	code, r, body := e.exportPack(t, it, map[string]any{"platform": "youtube-shorts"})
	if code != http.StatusOK {
		t.Fatalf("pack: %d %s", code, body)
	}
	want := []string{"description.txt", "post.json", "subtitles.srt", "tags.txt", "title.txt", "video.mp4"}
	if r.Platform != "youtube-shorts" || r.Seconds != 12.5 || !r.SRT || r.PackedAt == "" || !slices.Equal(r.names(), want) {
		t.Fatalf("manifest %s", body)
	}
	if !slices.Equal(r.Warnings, []string{"slides are ignored for youtube-shorts"}) {
		t.Fatalf("warnings %q", r.Warnings)
	}
	pkg := filepath.Join(it.dir, "export", "youtube-shorts")
	if got := dirNames(t, pkg); !slices.Equal(got, []string{"description.txt", "files.json", "post.json", "subtitles.srt", "tags.txt", "title.txt", "video.mp4"}) {
		t.Fatalf("package folder %v", got)
	}
	b, err := os.ReadFile(filepath.Join(pkg, "files.json"))
	if err != nil || !strings.Contains(string(b), `"platform": "youtube-shorts"`) {
		t.Fatalf("files.json %q %v", b, err)
	}
	for _, name := range append(want, "files.json") {
		rel := "export/youtube-shorts/" + name
		a, ok := e.artifact(t, it.pid, rel)
		if !ok || a.Origin != "tool:export" || a.Kind != "export" {
			t.Errorf("artifact %s: %v %+v", rel, ok, a)
		}
	}
	if _, ok := e.artifact(t, it.pid, "export/youtube-shorts/old.txt"); ok {
		t.Error("stale file registered")
	}
}

func TestExportPackForbidden(t *testing.T) {
	f := newFakeRender(t, fakeNPM, true)
	e := renderEnv(t, f)
	it := e.roleTask(t, "reviewer")
	writeProdFile(t, it.dir, "renders/video.mp4", "x")
	writeProdFile(t, it.dir, "export/youtube-shorts/post.json", exportPost)
	code, r, body := e.exportPack(t, it, map[string]any{"platform": "youtube-shorts"})
	if code != http.StatusForbidden || r.Error != "this role may not use export" {
		t.Fatalf("forbidden: %d %s", code, body)
	}
	if got := dirNames(t, filepath.Join(it.dir, "export", "youtube-shorts")); !slices.Equal(got, []string{"post.json"}) {
		t.Fatalf("written %v", got)
	}
}

func TestExportPackBadPost(t *testing.T) {
	e, it := exportTask(t, newFakeRender(t, fakeNPM, true))
	writeProdFile(t, it.dir, "renders/video.mp4", "x")
	pkg := filepath.Join(it.dir, "export", "youtube-shorts")

	code, r, body := e.exportPack(t, it, map[string]any{"platform": "youtube-shorts"})
	if code != http.StatusBadRequest || r.Error != "post.json does not exist yet: export/youtube-shorts/post.json" {
		t.Fatalf("missing post: %d %s", code, body)
	}

	for post, msg := range map[string]string{
		`{"title":"` + strings.Repeat("a", 140) + `","description":"d","tags":[]}`: "post.json is invalid: title is longer than 100 characters",
		`{"titel":"Lebah","description":"d","tags":[]}`:                            "post.json is invalid: ",
	} {
		writeProdFile(t, it.dir, "export/youtube-shorts/post.json", post)
		code, r, body := e.exportPack(t, it, map[string]any{"platform": "youtube-shorts"})
		if code != http.StatusBadRequest || !strings.HasPrefix(r.Error, msg) {
			t.Fatalf("%s: %d %s", post, code, body)
		}
		if got := dirNames(t, pkg); !slices.Equal(got, []string{"post.json"}) {
			t.Fatalf("half package written: %v", got)
		}
	}
	arts, err := e.st.ListArtifacts(t.Context(), it.pid)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range arts {
		if a.Origin == "tool:export" {
			t.Fatalf("artifact registered: %+v", a)
		}
	}
}

func TestExportPackUnknownPlatform(t *testing.T) {
	e, it := exportTask(t, newFakeRender(t, fakeNPM, true))
	writeProdFile(t, it.dir, "renders/video.mp4", "x")
	for _, id := range []string{"youtube", "../youtube-shorts", ""} {
		code, r, body := e.exportPack(t, it, map[string]any{"platform": id})
		if code != http.StatusBadRequest || r.Error != "unknown platform: "+id {
			t.Fatalf("%q: %d %s", id, code, body)
		}
	}
	if got := dirNames(t, filepath.Join(it.dir, "export")); len(got) != 0 {
		t.Fatalf("export folder filled: %v", got)
	}
}

func TestExportPackSymlinkedFolder(t *testing.T) {
	e, it := exportTask(t, newFakeRender(t, fakeNPM, true))
	writeProdFile(t, it.dir, "renders/video.mp4", "x")

	// export/youtube-shorts leads outside the production.
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "post.json"), []byte(exportPost), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(it.dir, "export"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(it.dir, "export", "youtube-shorts")); err != nil {
		t.Fatal(err)
	}
	code, _, body := e.exportPack(t, it, map[string]any{"platform": "youtube-shorts"})
	if code != http.StatusBadRequest {
		t.Fatalf("symlinked platform folder: %d %s", code, body)
	}
	if got := dirNames(t, outside); !slices.Equal(got, []string{"post.json"}) {
		t.Fatalf("written outside: %v", got)
	}

	// export itself leads outside the production.
	if err := os.RemoveAll(filepath.Join(it.dir, "export")); err != nil {
		t.Fatal(err)
	}
	outside2 := t.TempDir()
	writeProdFile(t, outside2, "youtube-shorts/post.json", exportPost)
	if err := os.Symlink(outside2, filepath.Join(it.dir, "export")); err != nil {
		t.Fatal(err)
	}
	code, _, body = e.exportPack(t, it, map[string]any{"platform": "youtube-shorts"})
	if code != http.StatusBadRequest {
		t.Fatalf("symlinked export folder: %d %s", code, body)
	}
	if got := dirNames(t, filepath.Join(outside2, "youtube-shorts")); !slices.Equal(got, []string{"post.json"}) {
		t.Fatalf("written outside: %v", got)
	}

	// A symlink inside the package folder is refused before anything is written.
	if err := os.Remove(filepath.Join(it.dir, "export")); err != nil {
		t.Fatal(err)
	}
	writeProdFile(t, it.dir, "export/youtube-shorts/post.json", exportPost)
	secret := filepath.Join(outside, "secret")
	if err := os.WriteFile(secret, []byte("rahasia"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(it.dir, "export", "youtube-shorts", "title.txt")); err != nil {
		t.Fatal(err)
	}
	code, _, body = e.exportPack(t, it, map[string]any{"platform": "youtube-shorts"})
	if code != http.StatusBadRequest {
		t.Fatalf("symlink in package: %d %s", code, body)
	}
	if b, _ := os.ReadFile(secret); string(b) != "rahasia" {
		t.Fatalf("secret overwritten: %q", b)
	}
}

func TestExportPackProbeFails(t *testing.T) {
	f := newFakeRender(t, fakeNPM, true)
	e, it := exportTask(t, f)
	writeProdFile(t, it.dir, "renders/video.mp4", "bukan video")
	writeProdFile(t, it.dir, "export/youtube-shorts/post.json", exportPost)
	bin := filepath.Join(f.m.Home, "remotion-template", "node_modules", ".bin", "remotion")
	for _, script := range []string{
		"echo 'Invalid data found' >&2\nexit 1\n",
		`echo '{"streams":[{"codec_type":"video","codec_name":"h264","width":1080,"height":1920,"r_frame_rate":"30/1"}],"format":{"duration":"0"}}'` + "\n",
	} {
		writeScript(t, bin, script)
		code, r, body := e.exportPack(t, it, map[string]any{"platform": "youtube-shorts"})
		if code != http.StatusBadRequest || r.Error != "the media file could not be read" {
			t.Fatalf("probe: %d %s", code, body)
		}
	}
	if got := dirNames(t, filepath.Join(it.dir, "export", "youtube-shorts")); !slices.Equal(got, []string{"post.json"}) {
		t.Fatalf("written %v", got)
	}
}

func TestExportPackNoAlignment(t *testing.T) {
	e, it := exportTask(t, newFakeRender(t, fakeNPM, true))
	writeProdFile(t, it.dir, "renders/video.mp4", "x")
	writeProdFile(t, it.dir, "export/youtube-shorts/post.json", exportPost)
	code, r, body := e.exportPack(t, it, map[string]any{"platform": "youtube-shorts"})
	if code != http.StatusOK || r.SRT || slices.Contains(r.names(), "subtitles.srt") {
		t.Fatalf("pack: %d %s", code, body)
	}
	if !slices.Equal(r.Warnings, []string{"no alignment, subtitles.srt was not created"}) {
		t.Fatalf("warnings %q", r.Warnings)
	}
}

func TestExportPackNeedsRemotionOnlyForVideo(t *testing.T) {
	for _, f := range []*fakeRender{newFakeRender(t, fakeNPM, false), nil} {
		e, it := exportTask(t, f)
		writeProdFile(t, it.dir, "export/instagram/post.json", exportCaption)
		writeProdFileBytes(t, it.dir, "slides/b.png", testPNG(t))
		writeProdFileBytes(t, it.dir, "slides/a.png", testPNG(t))

		// Slides alone need no probe.
		code, r, body := e.exportPack(t, it, map[string]any{"platform": "instagram"})
		if code != http.StatusOK || !slices.Equal(r.names(), []string{"caption.txt", "post.json", "slide-01.png", "slide-02.png"}) || r.Seconds != 0 {
			t.Fatalf("slides: %d %s", code, body)
		}
		if strings.Contains(body, `"seconds"`) || len(r.Warnings) != 0 || !strings.Contains(body, `"warnings":[]`) {
			t.Fatalf("slides response %s", body)
		}

		writeProdFile(t, it.dir, "renders/video.mp4", "x")
		code, r, body = e.exportPack(t, it, map[string]any{"platform": "instagram"})
		if code != http.StatusConflict || !strings.Contains(r.Error, "Remotion is not set up") {
			t.Fatalf("video without Remotion: %d %s", code, body)
		}
	}
}

func TestExportPackExplicitMedia(t *testing.T) {
	e, it := exportTask(t, newFakeRender(t, fakeNPM, true))
	writeProdFile(t, it.dir, "export/tiktok/post.json", exportCaption)
	writeProdFile(t, it.dir, "renders/alt.mp4", "x")
	writeProdFileBytes(t, it.dir, "carousel/2.png", testPNG(t))
	writeProdFileBytes(t, it.dir, "carousel/1.png", testPNG(t))
	writeProdFileBytes(t, it.dir, "slides/z.png", testPNG(t))

	code, r, body := e.exportPack(t, it, map[string]any{"platform": "tiktok", "video": "renders/alt.mp4", "slides": "carousel/*.png"})
	if code != http.StatusOK || !slices.Equal(r.names(), []string{"caption.txt", "post.json", "slide-01.png", "slide-02.png", "video.mp4"}) || r.Seconds != 12.5 {
		t.Fatalf("explicit: %d %s", code, body)
	}

	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "x.png"), testPNG(t), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "x.png"), filepath.Join(it.dir, "carousel", "3.png")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		fields map[string]any
		msg    string
	}{
		{map[string]any{"video": "renders/none.mp4"}, "file does not exist: renders/none.mp4"},
		{map[string]any{"video": "../x.mp4"}, ""},
		{map[string]any{"slides": "nothing/*.png"}, "no slides match: nothing/*.png"},
		{map[string]any{"slides": "../*.png"}, ""},
		{map[string]any{"slides": "carousel/*.png"}, ""},
		{map[string]any{"slides": "carousel/[.png"}, ""},
	} {
		tc.fields["platform"] = "tiktok"
		code, r, body := e.exportPack(t, it, tc.fields)
		if code != http.StatusBadRequest || (tc.msg != "" && r.Error != tc.msg) {
			t.Fatalf("%v: %d %s", tc.fields, code, body)
		}
	}

	// An alignment named but missing is refused for youtube-shorts.
	writeProdFile(t, it.dir, "export/youtube-shorts/post.json", exportPost)
	code, r, body = e.exportPack(t, it, map[string]any{"platform": "youtube-shorts", "video": "renders/alt.mp4", "alignment": "audio/none.json"})
	if code != http.StatusBadRequest || r.Error != "file does not exist: audio/none.json" {
		t.Fatalf("alignment: %d %s", code, body)
	}
}

// A production folder whose path holds glob metacharacters still globs only
// the pattern, and a slide symlinked out of the production is refused.
func TestGlobSlidesMetacharDir(t *testing.T) {
	name := "prod [1] *?"
	if runtime.GOOS == "windows" {
		name = "prod [1]" // * and ? are not legal in Windows names
	}
	dir := filepath.Join(t.TempDir(), name)
	writeProdFileBytes(t, dir, "slides/b.png", testPNG(t))
	writeProdFileBytes(t, dir, "slides/a.png", testPNG(t))
	writeProdFileBytes(t, dir, "slides/notes.txt", []byte("x"))
	p := store.Production{Dir: dir}
	got, err := globSlides(p, "slides/*.png")
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(dir)
	want := []string{filepath.Join(real, "slides/a.png"), filepath.Join(real, "slides/b.png")}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	outside := filepath.Join(t.TempDir(), "x.png")
	if err := os.WriteFile(outside, testPNG(t), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "slides/c.png")); err != nil {
		t.Fatal(err)
	}
	if _, err := globSlides(p, "slides/*.png"); err == nil {
		t.Fatal("symlink out of the production accepted")
	}
	if _, err := globSlides(p, "../*.png"); err == nil {
		t.Fatal("pattern out of the production accepted")
	}
}
