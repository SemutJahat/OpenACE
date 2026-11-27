package agentcli

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fake struct {
	sock   string
	path   string
	body   map[string]any
	status int
	resp   string
}

func newFake(t *testing.T, status int, resp string) *fake {
	t.Helper()
	dir, err := os.MkdirTemp("", "oa")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	f := &fake{sock: filepath.Join(dir, "s"), status: status, resp: resp}
	ln, err := net.Listen("unix", f.sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.path = r.Method + " " + r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &f.body)
		w.WriteHeader(f.status)
		_, _ = io.WriteString(w, f.resp)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return f
}

func envFor(sock string) func(string) string {
	m := map[string]string{"OPENACE_SESSION": "s1", "OPENACE_TOKEN": "tok", "OPENACE_SOCKET": sock, "OPENACE_TASK": "t1"}
	return func(k string) string { return m[k] }
}

func run(cmd string, args []string, env func(string) string) (int, string, string) {
	var o, e bytes.Buffer
	c := Run(cmd, args, env, &o, &e)
	return c, o.String(), e.String()
}

func TestReportSendsBody(t *testing.T) {
	f := newFake(t, 204, "")
	c, _, e := run("report", []string{"--outcome", "done", "--note", "selesai"}, envFor(f.sock))
	if c != 0 {
		t.Fatalf("exit %d: %s", c, e)
	}
	if f.path != "POST /agent/report" {
		t.Fatalf("path %q", f.path)
	}
	for k, v := range map[string]string{"session": "s1", "token": "tok", "task": "t1", "outcome": "done", "note": "selesai"} {
		if f.body[k] != v {
			t.Errorf("%s = %v, want %s", k, f.body[k], v)
		}
	}
}

func TestAskSendsQuestion(t *testing.T) {
	f := newFake(t, 204, "")
	c, o, _ := run("ask", []string{"mau", "pakai", "gaya", "apa?"}, envFor(f.sock))
	if c != 0 || f.path != "POST /agent/ask" || f.body["question"] != "mau pakai gaya apa?" {
		t.Fatalf("exit %d path %q body %v", c, f.path, f.body)
	}
	if !strings.Contains(o, "question sent; the answer will be typed into this session") {
		t.Fatalf("stdout %q", o)
	}
}

func TestArtifactPutPrintsVersion(t *testing.T) {
	f := newFake(t, 200, `{"version":3}`)
	c, o, e := run("artifact", []string{"put", "script/a.md", "--kind", "naskah"}, envFor(f.sock))
	if c != 0 {
		t.Fatalf("exit %d: %s", c, e)
	}
	if strings.TrimSpace(o) != "script/a.md v3" {
		t.Fatalf("stdout %q", o)
	}
	if f.path != "POST /agent/artifact-put" || f.body["path"] != "script/a.md" || f.body["kind"] != "naskah" {
		t.Fatalf("%q %v", f.path, f.body)
	}
}

func TestArtifactListAndGet(t *testing.T) {
	f := newFake(t, 200, `[{"path":"a.md","kind":"k","version":2}]`)
	c, o, _ := run("artifact", []string{"list"}, envFor(f.sock))
	if c != 0 || f.path != "POST /agent/artifact-list" || !strings.Contains(o, "a.md") || !strings.Contains(o, "v2") {
		t.Fatalf("exit %d %q %q", c, f.path, o)
	}
	f2 := newFake(t, 200, `{"abs":"/p/a.md"}`)
	c, o, _ = run("artifact", []string{"get", "a.md"}, envFor(f2.sock))
	if c != 0 || strings.TrimSpace(o) != "/p/a.md" || f2.body["path"] != "a.md" {
		t.Fatalf("exit %d %q %v", c, o, f2.body)
	}
}

func TestServerErrorExit1(t *testing.T) {
	f := newFake(t, 409, `{"error":"task already done"}`)
	c, _, e := run("report", []string{"--outcome", "done"}, envFor(f.sock))
	if c != 1 || !strings.Contains(e, "task already done") {
		t.Fatalf("exit %d stderr %q", c, e)
	}
}

func TestMissingEnvExit1(t *testing.T) {
	c, _, e := run("report", []string{"--outcome", "done"}, func(string) string { return "" })
	if c != 1 || !strings.Contains(e, "openace: not an OpenACE task session (OPENACE_TASK is empty)") {
		t.Fatalf("exit %d stderr %q", c, e)
	}
}

func TestBadFlagsExit2(t *testing.T) {
	f := newFake(t, 204, "")
	env := envFor(f.sock)
	for _, tc := range []struct {
		cmd  string
		args []string
	}{
		{"report", nil},
		{"report", []string{"--outcome", "ngawur"}},
		{"report", []string{"--bogus"}},
		{"ask", nil},
		{"artifact", nil},
		{"artifact", []string{"put"}},
		{"artifact", []string{"put", "a", "--bogus"}},
		{"artifact", []string{"nope"}},
		{"task", []string{"nope"}},
		{"nope", nil},
	} {
		if c, _, _ := run(tc.cmd, tc.args, env); c != 2 {
			t.Errorf("%s %v: exit %d, want 2", tc.cmd, tc.args, c)
		}
	}
	if f.path != "" {
		t.Errorf("request sent: %s", f.path)
	}
}

func TestTaskShowPrintsPrompt(t *testing.T) {
	f := newFake(t, 200, `{"prompt":"tulis naskah\nbaris dua"}`)
	c, o, _ := run("task", []string{"show"}, envFor(f.sock))
	if c != 0 || o != "tulis naskah\nbaris dua" || f.path != "POST /agent/task" {
		t.Fatalf("exit %d %q %q", c, o, f.path)
	}
}

func TestSkillShowAndPath(t *testing.T) {
	f := newFake(t, 200, `{"content":"# isi\nbaris"}`)
	c, o, e := run("skill", []string{"show", "narration-tts"}, envFor(f.sock))
	if c != 0 || o != "# isi\nbaris" || f.path != "POST /agent/skill-show" || f.body["name"] != "narration-tts" || f.body["task"] != "t1" {
		t.Fatalf("exit %d %q %q %v %s", c, o, f.path, f.body, e)
	}
	f2 := newFake(t, 200, `{"path":"/h/skills/x"}`)
	c, o, _ = run("skill", []string{"path", "x"}, envFor(f2.sock))
	if c != 0 || strings.TrimSpace(o) != "/h/skills/x" || f2.path != "POST /agent/skill-path" || f2.body["name"] != "x" {
		t.Fatalf("exit %d %q %q %v", c, o, f2.path, f2.body)
	}
}

func TestTTSBodyAndOutput(t *testing.T) {
	f := newFake(t, 200, `{"out":"audio/n.mp3","alignment":"audio/n.json","seconds":12.34}`)
	c, o, e := run("tts", []string{"--in", "script/n.txt", "--out", "audio/n.mp3", "--voice", "v1", "--alignment", "audio/n.json"}, envFor(f.sock))
	if c != 0 || strings.TrimSpace(o) != "audio/n.mp3 (12.3 s)" || f.path != "POST /agent/tts" {
		t.Fatalf("exit %d %q %q %s", c, o, f.path, e)
	}
	for k, v := range map[string]string{"in": "script/n.txt", "out": "audio/n.mp3", "voice": "v1", "alignment": "audio/n.json"} {
		if f.body[k] != v {
			t.Errorf("%s = %v, want %s", k, f.body[k], v)
		}
	}
}

func TestTTSVoices(t *testing.T) {
	f := newFake(t, 200, `[{"id":"v1","name":"Rina","labels":{"gender":"female","accent":"id"}},{"id":"v2","name":"Budi","labels":{}}]`)
	c, o, e := run("tts", []string{"voices"}, envFor(f.sock))
	want := "v1\tRina\taccent=id,gender=female\nv2\tBudi\t\n"
	if c != 0 || o != want || f.path != "POST /agent/tts-voices" {
		t.Fatalf("exit %d %q %q %s", c, o, f.path, e)
	}
}

func TestImageBodyAndOutput(t *testing.T) {
	f := newFake(t, 200, `{"out":"visual/a.png","engine":"gemini","model":"gm"}`)
	c, o, e := run("image", []string{"--prompt", "kucing", "--out", "visual/a.png", "--size", "1080x1920", "--engine", "gemini"}, envFor(f.sock))
	if c != 0 || strings.TrimSpace(o) != "visual/a.png (gemini/gm)" || f.path != "POST /agent/image" {
		t.Fatalf("exit %d %q %q %s", c, o, f.path, e)
	}
	for k, v := range map[string]string{"prompt": "kucing", "out": "visual/a.png", "size": "1080x1920", "engine": "gemini"} {
		if f.body[k] != v {
			t.Errorf("%s = %v, want %s", k, f.body[k], v)
		}
	}
}

func TestImageRepeatsRef(t *testing.T) {
	f := newFake(t, 200, `{"out":"a.png","engine":"e","model":"m"}`)
	c, _, e := run("image", []string{"--prompt", "p", "--out", "a.png", "--ref", "r1.png", "--ref", "r2.png"}, envFor(f.sock))
	if c != 0 {
		t.Fatalf("exit %d %s", c, e)
	}
	refs, _ := f.body["refs"].([]any)
	if len(refs) != 2 || refs[0] != "r1.png" || refs[1] != "r2.png" {
		t.Fatalf("refs %v", f.body["refs"])
	}
}

func TestImageEngines(t *testing.T) {
	f := newFake(t, 200, `[{"id":"gemini","name":"Gemini","kind":"api","isDefault":true},{"id":"codex-cli","name":"Codex","kind":"cli","isDefault":false}]`)
	c, o, _ := run("image", []string{"engines"}, envFor(f.sock))
	want := "gemini\tGemini\tapi *default\ncodex-cli\tCodex\tcli\n"
	if c != 0 || o != want || f.path != "POST /agent/image-engines" {
		t.Fatalf("exit %d %q %q", c, o, f.path)
	}
}

func TestAssetListAndSearch(t *testing.T) {
	list := `[{"id":"a1","kind":"character","name":"Rina","description":"d","tags":["x"],"version":2,"status":"active"}]`
	f := newFake(t, 200, list)
	c, o, _ := run("asset", []string{"list", "--kind", "character"}, envFor(f.sock))
	if c != 0 || o != "a1\tcharacter\tRina\tv2\n" || f.path != "POST /agent/asset-list" || f.body["kind"] != "character" {
		t.Fatalf("exit %d %q %q %v", c, o, f.path, f.body)
	}
	f2 := newFake(t, 200, list)
	c, o, _ = run("asset", []string{"search", "rina", "--kind", "character"}, envFor(f2.sock))
	if c != 0 || o != "a1\tcharacter\tRina\tv2\n" || f2.path != "POST /agent/asset-search" || f2.body["query"] != "rina" || f2.body["kind"] != "character" {
		t.Fatalf("exit %d %q %q %v", c, o, f2.path, f2.body)
	}
}

func TestAssetShowUseSave(t *testing.T) {
	f := newFake(t, 200, `{"id":"a1","name":"Rina"}`)
	c, o, _ := run("asset", []string{"show", "a1"}, envFor(f.sock))
	if c != 0 || f.path != "POST /agent/asset-show" || f.body["id"] != "a1" || !strings.Contains(o, "\n  \"name\": \"Rina\"") {
		t.Fatalf("exit %d %q %q %v", c, o, f.path, f.body)
	}
	f2 := newFake(t, 200, `{"dir":"assets/a1/v2"}`)
	c, o, _ = run("asset", []string{"use", "a1", "--version", "2"}, envFor(f2.sock))
	if c != 0 || strings.TrimSpace(o) != "assets/a1/v2" || f2.path != "POST /agent/asset-use" || f2.body["id"] != "a1" || f2.body["version"] != float64(2) {
		t.Fatalf("exit %d %q %q %v", c, o, f2.path, f2.body)
	}
	f3 := newFake(t, 200, `{"id":"a9","version":1}`)
	c, o, e := run("asset", []string{"save", "--kind", "character", "--name", "Rina", "--description", "tokoh", "--tags", "a, b,,c", "visual/a.png", "visual/b.png"}, envFor(f3.sock))
	if c != 0 || strings.TrimSpace(o) != "a9 v1 (draft)" || f3.path != "POST /agent/asset-save" {
		t.Fatalf("exit %d %q %q %s", c, o, f3.path, e)
	}
	if f3.body["kind"] != "character" || f3.body["name"] != "Rina" || f3.body["description"] != "tokoh" {
		t.Fatalf("%v", f3.body)
	}
	if tags, _ := f3.body["tags"].([]any); len(tags) != 3 || tags[0] != "a" || tags[1] != "b" || tags[2] != "c" {
		t.Fatalf("tags %v", f3.body["tags"])
	}
	if files, _ := f3.body["files"].([]any); len(files) != 2 || files[0] != "visual/a.png" {
		t.Fatalf("files %v", f3.body["files"])
	}
	// version omitted -> 0
	f4 := newFake(t, 200, `{"dir":"d"}`)
	run("asset", []string{"use", "a1"}, envFor(f4.sock))
	if f4.body["version"] != float64(0) {
		t.Fatalf("version %v", f4.body["version"])
	}
}

func TestBadFlagsExit2New(t *testing.T) {
	f := newFake(t, 200, `{}`)
	env := envFor(f.sock)
	for _, tc := range []struct {
		cmd  string
		args []string
	}{
		{"skill", nil}, {"skill", []string{"show"}}, {"skill", []string{"nope", "x"}},
		{"tts", nil}, {"tts", []string{"--in", "a"}}, {"tts", []string{"--out", "a"}}, {"tts", []string{"--bogus"}}, {"tts", []string{"voices", "x"}},
		{"image", nil}, {"image", []string{"--prompt", "p"}}, {"image", []string{"--out", "o"}}, {"image", []string{"engines", "x"}}, {"image", []string{"--bogus"}},
		{"asset", nil}, {"asset", []string{"nope"}}, {"asset", []string{"show"}}, {"asset", []string{"use"}}, {"asset", []string{"search"}},
		{"asset", []string{"list", "x"}}, {"asset", []string{"use", "a", "--version", "abc"}},
		{"asset", []string{"save", "--name", "n", "f"}}, {"asset", []string{"save", "--kind", "k", "f"}}, {"asset", []string{"save", "--kind", "k", "--name", "n"}},
	} {
		if c, _, _ := run(tc.cmd, tc.args, env); c != 2 {
			t.Errorf("%s %v: exit %d, want 2", tc.cmd, tc.args, c)
		}
	}
	if f.path != "" {
		t.Errorf("request sent: %s", f.path)
	}
}

func TestLongTimeoutForTools(t *testing.T) {
	if waitFor("tts") != 11*time.Minute || waitFor("image") != 11*time.Minute {
		t.Fatalf("tts %v image %v", waitFor("tts"), waitFor("image"))
	}
	for _, a := range []string{"report", "ask", "tts-voices", "image-engines", "asset-save", "skill-show"} {
		if waitFor(a) != 30*time.Second {
			t.Errorf("%s: %v", a, waitFor(a))
		}
	}
}

func TestRenderVideoRequest(t *testing.T) {
	f := newFake(t, 200, `{"out":"renders/video.mp4","seconds":12.5,"width":1080,"height":1920,"fps":30}`)
	c, o, e := run("render", []string{"video", "--composition", "Main", "--out", "renders/video.mp4", "--props", `{"a":1}`}, envFor(f.sock))
	if c != 0 || o != "renders/video.mp4\t12.5\n" || f.path != "POST /agent/render-video" {
		t.Fatalf("exit %d %q %q %s", c, o, f.path, e)
	}
	if f.body["composition"] != "Main" || f.body["out"] != "renders/video.mp4" {
		t.Errorf("body %v", f.body)
	}
	if p, ok := f.body["props"].(map[string]any); !ok || p["a"] != float64(1) {
		t.Errorf("props %#v", f.body["props"])
	}
	f = newFake(t, 200, `{"out":"renders/video.mp4","seconds":3}`)
	if c, _, e := run("render", []string{"video"}, envFor(f.sock)); c != 0 {
		t.Fatalf("exit %d %s", c, e)
	}
	for _, k := range []string{"composition", "out", "props"} {
		if _, ok := f.body[k]; ok {
			t.Errorf("%s should be omitted: %v", k, f.body)
		}
	}
}

func TestRenderStillNeedsCompositionAndOut(t *testing.T) {
	f := newFake(t, 200, `{"out":"slides/01.png","width":1080,"height":1350}`)
	for _, a := range [][]string{{"still"}, {"still", "--composition", "Slide"}, {"still", "--out", "slides/01.png"}} {
		if c, _, _ := run("render", a, envFor(f.sock)); c != 2 {
			t.Errorf("%v: exit %d", a, c)
		}
	}
	if f.path != "" {
		t.Fatalf("request sent: %s", f.path)
	}
	c, o, e := run("render", []string{"still", "--composition", "Slide", "--out", "slides/01.png", "--frame", "3"}, envFor(f.sock))
	if c != 0 || o != "slides/01.png\n" || f.path != "POST /agent/render-still" || f.body["frame"] != float64(3) {
		t.Fatalf("exit %d %q %q %v %s", c, o, f.path, f.body, e)
	}
}

func TestRenderFramesExclusiveFlags(t *testing.T) {
	f := newFake(t, 200, `{"out":"renders/contact.png","at":[1,5.5,10]}`)
	for _, a := range [][]string{
		{"frames", "--in", "a.mp4", "--composition", "Main"},
		{"frames", "--at", "1,2", "--count", "3"},
		{"frames", "--at", "1,x"},
		{"frames", "--at", "NaN"},
		{"frames", "--at", "1,Inf"},
		{"frames", "--count", "0"},
	} {
		if c, _, _ := run("render", a, envFor(f.sock)); c != 2 {
			t.Errorf("%v: exit %d", a, c)
		}
	}
	if f.path != "" {
		t.Fatalf("request sent: %s", f.path)
	}
	c, o, e := run("render", []string{"frames", "--in", "renders/video.mp4", "--at", "1,5.5,10"}, envFor(f.sock))
	if c != 0 || o != "renders/contact.png\n" || f.path != "POST /agent/render-frames" {
		t.Fatalf("exit %d %q %q %s", c, o, f.path, e)
	}
	at, _ := f.body["at"].([]any)
	if f.body["in"] != "renders/video.mp4" || len(at) != 3 || at[1] != 5.5 {
		t.Errorf("body %v", f.body)
	}
	if c, _, e := run("render", []string{"frames", "--composition", "Main", "--count", "6"}, envFor(f.sock)); c != 0 {
		t.Fatalf("exit %d %s", c, e)
	}
	if f.body["count"] != float64(6) || f.body["composition"] != "Main" {
		t.Errorf("body %v", f.body)
	}
}

func TestRenderPropsMustBeObject(t *testing.T) {
	f := newFake(t, 200, `{}`)
	for _, p := range []string{`[1]`, `"x"`, `5`, `null`, `{bad`} {
		for _, sub := range []string{"video", "still"} {
			a := []string{sub, "--props", p}
			if sub == "still" {
				a = append(a, "--composition", "Slide", "--out", "a.png")
			}
			if c, _, _ := run("render", a, envFor(f.sock)); c != 2 {
				t.Errorf("%v: exit %d", a, c)
			}
		}
	}
	if f.path != "" {
		t.Fatalf("request sent: %s", f.path)
	}
}

func TestRenderWaitsLong(t *testing.T) {
	for _, a := range []string{"render-video", "render-still", "render-frames"} {
		if waitFor(a) != 16*time.Minute {
			t.Errorf("%s: %v", a, waitFor(a))
		}
	}
}

func TestFetchRequestDefaultsAll(t *testing.T) {
	f := newFake(t, 200, `{"dir":"source/youtube-abc","transcript":"captions"}`)
	c, _, e := run("fetch", []string{"https://youtu.be/abc"}, envFor(f.sock))
	if c != 0 || f.path != "POST /agent/fetch" {
		t.Fatalf("%d %q %q", c, e, f.path)
	}
	if f.body["url"] != "https://youtu.be/abc" || f.body["meta"] != true || f.body["transcript"] != true || f.body["video"] != true {
		t.Fatalf("%v", f.body)
	}
}

func TestFetchOnlyMeta(t *testing.T) {
	f := newFake(t, 200, `{"dir":"source/x","transcript":"none"}`)
	c, _, e := run("fetch", []string{"--meta", "--lang", "id", "https://youtu.be/abc"}, envFor(f.sock))
	if c != 0 {
		t.Fatalf("%d %q", c, e)
	}
	if f.body["meta"] != true || f.body["transcript"] != false || f.body["video"] != false || f.body["lang"] != "id" {
		t.Fatalf("%v", f.body)
	}
}

func TestFetchRejectsNonHTTP(t *testing.T) {
	f := newFake(t, 200, `{}`)
	for _, a := range [][]string{{}, {"ftp://x/y"}, {"file:///etc/passwd"}, {"youtube.com/x"}, {"https://a", "https://b"}} {
		if c, _, _ := run("fetch", a, envFor(f.sock)); c != 2 {
			t.Errorf("%v: %d", a, c)
		}
	}
}

func TestFetchWaitsLong(t *testing.T) {
	if waitFor("fetch") != 16*time.Minute {
		t.Errorf("%v", waitFor("fetch"))
	}
}

func TestFetchPrintsDirAndTranscript(t *testing.T) {
	f := newFake(t, 200, `{"dir":"source/youtube-abc","transcript":"auto-captions"}`)
	c, o, e := run("fetch", []string{"https://youtu.be/abc", "--video"}, envFor(f.sock))
	if c != 0 || o != "source/youtube-abc\ntranscript: auto-captions\n" {
		t.Fatalf("%d %q %q", c, o, e)
	}
	if f.body["meta"] != false || f.body["video"] != true {
		t.Fatalf("%v", f.body)
	}
}

func TestTranscribeRequest(t *testing.T) {
	f := newFake(t, 200, `{"dir":"source/up","language":"id"}`)
	c, o, e := run("transcribe", []string{"source/up/v.mp4", "--lang", "en"}, envFor(f.sock))
	if c != 0 || o != "source/up\n" || f.path != "POST /agent/transcribe" {
		t.Fatalf("%d %q %q %q", c, o, e, f.path)
	}
	if f.body["file"] != "source/up/v.mp4" || f.body["lang"] != "en" {
		t.Fatalf("%v", f.body)
	}
}

func TestTranscribeRejectsAbsoluteAndDotDot(t *testing.T) {
	f := newFake(t, 200, `{}`)
	for _, a := range [][]string{{}, {"/etc/x.mp4"}, {"../../x.mp4"}, {"a/../../x.mp4"}, {"a.mp4", "b.mp4"}} {
		if c, _, _ := run("transcribe", a, envFor(f.sock)); c != 2 {
			t.Errorf("%v: %d", a, c)
		}
	}
}

func TestTranscribeWaitsLong(t *testing.T) {
	if waitFor("transcribe") != 16*time.Minute {
		t.Errorf("%v", waitFor("transcribe"))
	}
}

func directorEnv(sock string) func(string) string {
	base := envFor(sock)
	return func(k string) string {
		if k == "OPENACE_DIRECTOR" {
			return "p1"
		}
		return base(k)
	}
}

func TestSaySendsProduction(t *testing.T) {
	f := newFake(t, 204, "")
	code, _, e := run("say", []string{"halo", "tim"}, directorEnv(f.sock))
	if code != 0 {
		t.Fatalf("exit %d %s", code, e)
	}
	if f.path != "POST /agent/say" || f.body["production"] != "p1" || f.body["text"] != "halo tim" || f.body["session"] != "s1" || f.body["token"] != "tok" {
		t.Fatalf("%s %v", f.path, f.body)
	}
	if _, has := f.body["task"]; has {
		t.Fatalf("task must not be sent: %v", f.body)
	}
	if code, _, e := run("say", []string{"  "}, directorEnv(f.sock)); code != 2 || !strings.Contains(e, "empty message") {
		t.Fatalf("exit %d %q", code, e)
	}
}

func TestDirectorStatusPrintsLines(t *testing.T) {
	f := newFake(t, 200, `{"production":{"title":"P","status":"running"},"tasks":[{"stage":"write","role":"writer","roleName":"Penulis","status":"done","note":""},{"stage":"review","role":"reviewer","roleName":"Reviewer","status":"blocked","note":"perlu revisi"}]}`)
	code, out, e := run("director", []string{"status"}, directorEnv(f.sock))
	if code != 0 {
		t.Fatalf("exit %d %s", code, e)
	}
	if f.path != "POST /agent/director-status" || f.body["production"] != "p1" {
		t.Fatalf("%s %v", f.path, f.body)
	}
	want := "write · Penulis · done\nreview · Reviewer · blocked · perlu revisi\n"
	if out != want {
		t.Fatalf("got %q", out)
	}
}

func TestDirectorRetryNeedsNote(t *testing.T) {
	f := newFake(t, 204, "")
	code, _, e := run("director", []string{"retry", "write"}, directorEnv(f.sock))
	if code != 2 || !strings.Contains(e, "--note is required") {
		t.Fatalf("exit %d %q", code, e)
	}
	code, _, e = run("director", []string{"retry", "write", "--note", "perpendek"}, directorEnv(f.sock))
	if code != 0 {
		t.Fatalf("exit %d %s", code, e)
	}
	if f.path != "POST /agent/director-retry" || f.body["stage"] != "write" || f.body["note"] != "perpendek" || f.body["production"] != "p1" {
		t.Fatalf("%s %v", f.path, f.body)
	}
}

func TestDirectorAnswer(t *testing.T) {
	f := newFake(t, 204, "")
	code, _, e := run("director", []string{"answer", "write", "pakai", "gaya", "santai"}, directorEnv(f.sock))
	if code != 0 {
		t.Fatalf("exit %d %s", code, e)
	}
	if f.path != "POST /agent/director-answer" || f.body["stage"] != "write" || f.body["text"] != "pakai gaya santai" {
		t.Fatalf("%s %v", f.path, f.body)
	}
	if code, _, _ := run("director", []string{"answer", "write"}, directorEnv(f.sock)); code != 2 {
		t.Fatalf("exit %d", code)
	}
}

func TestDirectorCommandsNeedEnv(t *testing.T) {
	f := newFake(t, 204, "")
	for _, c := range [][]string{{"say", "halo"}, {"director", "status"}} {
		code, _, e := run(c[0], c[1:], envFor(f.sock))
		if code != 2 || !strings.Contains(e, "this command is only for the Director") {
			t.Errorf("%v: exit %d %q", c, code, e)
		}
	}
}

func TestDirectorServerErrorExit1(t *testing.T) {
	f := newFake(t, 403, `{"error":"this session has no rights to that task"}`)
	code, _, e := run("director", []string{"status"}, directorEnv(f.sock))
	if code != 1 || !strings.Contains(e, "no rights") {
		t.Fatalf("exit %d %q", code, e)
	}
}

func TestRenderProbePrintsJSON(t *testing.T) {
	f := newFake(t, 200, `{"seconds":12.5,"width":1080,"height":1920,"fps":30,"videoCodec":"h264","audioCodec":"aac","hasAudio":true}`)
	code, out, e := run("render", []string{"probe", "--in", "out/final.mp4"}, envFor(f.sock))
	if code != 0 {
		t.Fatalf("exit %d %s", code, e)
	}
	if f.path != "POST /agent/render-probe" || f.body["in"] != "out/final.mp4" || f.body["task"] != "t1" {
		t.Fatalf("%s %v", f.path, f.body)
	}
	if !strings.Contains(out, "\n  \"width\": 1080") || !strings.Contains(out, "\"hasAudio\": true") {
		t.Fatalf("not indented: %q", out)
	}
	if code, _, _ := run("render", []string{"probe"}, envFor(f.sock)); code != 2 {
		t.Fatalf("exit %d", code)
	}
}

func TestExportPackRequest(t *testing.T) {
	resp := `{"platform":"youtube-shorts","files":[{"name":"video.mp4","bytes":3}],"seconds":12.5,"srt":false,"packedAt":"2026-11-22T10:00:00Z","warnings":["alignment is missing, subtitles.srt was not created"]}`
	f := newFake(t, 200, resp)
	code, out, e := run("export", []string{"pack", "--platform", "youtube-shorts"}, envFor(f.sock))
	if code != 0 || f.path != "POST /agent/export-pack" {
		t.Fatalf("exit %d %q %s", code, e, f.path)
	}
	if f.body["platform"] != "youtube-shorts" || f.body["task"] != "t1" {
		t.Fatalf("body %v", f.body)
	}
	for _, k := range []string{"video", "slides", "alignment"} {
		if _, ok := f.body[k]; ok {
			t.Errorf("%s sent without its flag: %v", k, f.body)
		}
	}
	if !strings.Contains(out, "\n  \"platform\": \"youtube-shorts\"") || !strings.Contains(out, "alignment is missing") || !strings.HasSuffix(out, "}\n") {
		t.Fatalf("not indented: %q", out)
	}

	code, _, e = run("export", []string{"pack", "--platform", "instagram", "--video", "renders/v.mp4", "--slides", "carousel/*.png", "--alignment", "audio/a.json"}, envFor(f.sock))
	if code != 0 {
		t.Fatalf("exit %d %s", code, e)
	}
	if f.body["platform"] != "instagram" || f.body["video"] != "renders/v.mp4" || f.body["slides"] != "carousel/*.png" || f.body["alignment"] != "audio/a.json" {
		t.Fatalf("body %v", f.body)
	}
}

func TestExportPackUsage(t *testing.T) {
	f := newFake(t, 200, `{}`)
	for _, a := range [][]string{
		nil, {"nope"}, {"pack"}, {"pack", "--platform", ""}, {"pack", "--platform", "tiktok", "extra"},
		{"pack", "--platform", "tiktok", "--bogus"}, {"pack", "--platform", "tiktok", "--video", ""},
	} {
		code, _, e := run("export", a, envFor(f.sock))
		if code != 2 {
			t.Errorf("%v: exit %d", a, code)
		}
		if len(a) < 2 && !strings.Contains(e, "usage: openace export pack --platform <id> [--video <file>] [--slides <glob>] [--alignment <file>]") {
			t.Errorf("%v: usage %q", a, e)
		}
	}
	if f.path != "" {
		t.Errorf("request sent: %s", f.path)
	}
}

func TestExportPackWaitsLong(t *testing.T) {
	if waitFor("export-pack") != 16*time.Minute {
		t.Errorf("%v", waitFor("export-pack"))
	}
}

func TestParseFrames(t *testing.T) {
	var e bytes.Buffer
	r, ok := parse("frames", []string{"source/x/video.mp4", "--count", "6"}, &e)
	if !ok || r.action != "frames" || r.body["in"] != "source/x/video.mp4" || r.body["count"] != 6 {
		t.Fatalf("%v %+v %s", ok, r, e.String())
	}
	for _, a := range [][]string{{"/abs/v.mp4"}, {"../v.mp4"}, {"source/v.mp4", "--count", "0"}, {}} {
		if _, ok := parse("frames", a, &e); ok {
			t.Errorf("%v accepted", a)
		}
	}
	f := newFake(t, 200, `{"dir":"frames/x","files":["frames/x/1.jpg","frames/x/2.jpg"]}`)
	c, o, _ := run("frames", []string{"source/v.mp4"}, envFor(f.sock))
	if c != 0 || o != "frames/x\nframes/x/1.jpg\nframes/x/2.jpg\n" || f.body["count"] != float64(0) {
		t.Errorf("%d %q %v", c, o, f.body)
	}
	if waitFor("frames") != 16*time.Minute || waitFor("visual-save") != 11*time.Minute {
		t.Errorf("waits")
	}
}

func TestParseShots(t *testing.T) {
	var e bytes.Buffer
	r, ok := parse("shots", []string{"source/x/video.mp4", "--threshold", "0.4"}, &e)
	if !ok || r.action != "shots" || r.body["in"] != "source/x/video.mp4" || r.body["threshold"] != 0.4 {
		t.Fatalf("%v %+v %s", ok, r, e.String())
	}
	for _, a := range [][]string{{"/abs/v.mp4"}, {"../v.mp4"}, {}, {"a.mp4", "b.mp4"}} {
		if _, ok := parse("shots", a, &e); ok {
			t.Errorf("%v accepted", a)
		}
	}
	f := newFake(t, 200, `{"dir":"analysis/shots/x","count":3,"overview":["analysis/shots/x/overview.jpg"],"file":"analysis/shots/x/shots.json"}`)
	c, o, _ := run("shots", []string{"source/v.mp4"}, envFor(f.sock))
	if c != 0 || o != "analysis/shots/x\n3 shots\nanalysis/shots/x/overview.jpg\n" || f.body["threshold"] != float64(0) {
		t.Errorf("%d %q %v", c, o, f.body)
	}
	if waitFor("shots") != 16*time.Minute {
		t.Errorf("wait")
	}
}

func TestParseCopywriting(t *testing.T) {
	var e bytes.Buffer
	r, ok := parse("copywriting", []string{"check", "source/a"}, &e)
	if !ok || r.action != "copywriting-check" || r.body["source"] != "source/a" {
		t.Fatalf("check %+v", r)
	}
	r, ok = parse("copywriting", []string{"list"}, &e)
	if !ok || r.action != "copywriting-list" {
		t.Fatalf("list %+v", r)
	}
	if _, ok = parse("copywriting", []string{"list", "--signatures"}, &e); !ok {
		t.Fatal("signatures")
	}
	save := []string{"save", "--source", "source/a", "--name", "N", "--language", "id", "--signature", "s.json", "--format", "f.md", "--transcript", "t.txt"}
	r, ok = parse("copywriting", save, &e)
	if !ok || r.action != "copywriting-save" || r.body["transcript"] != "t.txt" || r.body["language"] != "id" || r.body["name"] != "N" {
		t.Fatalf("save %+v", r)
	}
	if _, ok = parse("copywriting", save[:len(save)-2], &e); ok {
		t.Error("missing transcript accepted")
	}
	r, ok = parse("copywriting", []string{"skip", "--source", "source/a, source/b", "--same-as", "id1"}, &e)
	srcs, _ := r.body["sources"].([]string)
	if !ok || r.action != "copywriting-skip" || len(srcs) != 2 || srcs[1] != "source/b" || r.body["sameAs"] != "id1" {
		t.Fatalf("skip %+v", r)
	}
	if _, ok = parse("copywriting", []string{"nope"}, &e); ok {
		t.Error("unknown sub accepted")
	}
	if _, ok = parse("copywriting", nil, &e); ok {
		t.Error("no sub accepted")
	}
	f := newFake(t, 200, `[{"id":"i1","name":"A","signature":{"hookType":"x"}}]`)
	if c, o, _ := run("copywriting", []string{"list"}, envFor(f.sock)); c != 0 || o != "i1\tA\n" {
		t.Errorf("%d %q", c, o)
	}
	if c, o, _ := run("copywriting", []string{"list", "--signatures"}, envFor(f.sock)); c != 0 || !strings.Contains(o, "\n      \"hookType\": \"x\"") {
		t.Errorf("%d %q", c, o)
	}
}

func TestParseVisual(t *testing.T) {
	var e bytes.Buffer
	save := []string{"save", "--name", "N", "--summary", "S", "--family", "3D & CGI", "--art-style", "clay", "--signature", "s.json", "--style", "st.md",
		"--sources", "source/a, source/b", "--frames", "frames/1.jpg,frames/2.jpg"}
	r, ok := parse("visual", save, &e)
	srcs, _ := r.body["sources"].([]string)
	frs, _ := r.body["frames"].([]string)
	if !ok || r.action != "visual-save" || len(srcs) != 2 || srcs[0] != "source/a" || srcs[1] != "source/b" || len(frs) != 2 ||
		r.body["artStyle"] != "clay" || r.body["family"] != "3D & CGI" || r.body["style"] != "st.md" {
		t.Fatalf("%v %+v", ok, r)
	}
	bad := append([]string{}, save...)
	bad[len(bad)-1] = "../x.jpg"
	if _, ok = parse("visual", bad, &e); ok {
		t.Error("../ frame accepted")
	}
	if _, ok = parse("visual", save[:len(save)-2], &e); ok {
		t.Error("missing frames accepted")
	}
	r, ok = parse("visual", []string{"skip", "--source", "source/a", "--same-as", "v1"}, &e)
	if !ok || r.action != "visual-skip" {
		t.Fatalf("skip %+v", r)
	}
	r, ok = parse("visual", []string{"check", "source/a"}, &e)
	if !ok || r.action != "visual-check" {
		t.Fatalf("check %+v", r)
	}
	if _, ok = parse("visual", []string{"check", "/abs"}, &e); ok {
		t.Error("abs accepted")
	}
	f := newFake(t, 200, `{"id":"v1","name":"N"}`)
	if c, o, _ := run("visual", save, envFor(f.sock)); c != 0 || o != "v1\tN\n" || f.path != "POST /agent/visual-save" {
		t.Errorf("%d %q %s", c, o, f.path)
	}
}

func TestPrintCheck(t *testing.T) {
	cases := map[string]string{
		`{"status":"sudah","result":"same","entryName":"X"}`:  "already analyzed: same as X\n",
		`{"status":"sudah","result":"saved","entryName":"Y"}`: "already analyzed: saved as Y\n",
		`{"status":"baru"}`: "new\n",
	}
	for in, want := range cases {
		var out bytes.Buffer
		if err := printCheck([]byte(in), &out); err != nil || out.String() != want {
			t.Errorf("%s: %q %v", in, out.String(), err)
		}
	}
	var out bytes.Buffer
	if err := printSkip([]byte(`{"name":"Z"}`), &out); err != nil || out.String() != "skipped: same as Z\n" {
		t.Errorf("%q %v", out.String(), err)
	}
}

func TestParsePlan(t *testing.T) {
	var e bytes.Buffer
	r, ok := parse("plan", []string{"save", "--file", "plan/plan.json"}, &e)
	if !ok || r.action != "plan-save" || r.body["file"] != "plan/plan.json" || len(r.body) != 1 {
		t.Fatalf("save %+v", r)
	}
	for _, args := range [][]string{{"save"}, {"save", "--file", "/etc/x"}, {"foo"}, nil} {
		if _, ok := parse("plan", args, &e); ok {
			t.Errorf("%v accepted", args)
		}
	}
	if !strings.Contains(e.String(), "usage: openace plan save --file plan/plan.json") {
		t.Errorf("usage %q", e.String())
	}
	f := newFake(t, 200, `{"saved":4}`)
	if c, o, _ := run("plan", []string{"save", "--file", "plan/plan.json"}, envFor(f.sock)); c != 0 || o != "saved: 4 content items\n" {
		t.Errorf("%d %q", c, o)
	}
}
