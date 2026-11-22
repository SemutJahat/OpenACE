package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"openace/internal/secrets"
	"openace/internal/store"
	"openace/internal/tools/fetch"
	"openace/internal/tools/stt"
)

// fakeYtDlp is a yt-dlp shell script driven by files in dir: meta.json is
// what -J prints, captions.vtt the caption track it "downloads". Each run
// (not --version) appends its arguments to dir/args, "start"/"end" to
// dir/log and its environment to dir/env, writes its PID to dir/pid and
// touches dir/started; it waits while dir/hold or dir/hold-<mode> exists
// and fails with an ERROR line on stderr while dir/fail-<mode> exists.
// mode is meta, subs, audio or video.
type fakeYtDlp struct {
	dir, bin string
	// ffmpeg, when set, is a folder with fake ffmpeg and ffprobe on PATH.
	ffmpeg string
}

const fetchURL = "https://www.youtube.com/watch?v=abc"

func newFakeYtDlp(t *testing.T, withFFmpeg bool) *fakeYtDlp {
	t.Helper()
	dir, bin := t.TempDir(), t.TempDir()
	f := &fakeYtDlp{dir: dir, bin: filepath.Join(bin, "yt-dlp")}
	q := func(name string) string { return `"` + filepath.Join(dir, name) + `"` }
	writeScript(t, f.bin, `[ "$1" = "--version" ] && { echo 2026.01.01; exit 0; }
echo "$*" >> `+q("args")+`
env > `+q("env")+`
mode=video; out=""; key=""
while [ $# -gt 0 ]; do
  case "$1" in
    -J) mode=meta ;;
    --write-subs|--write-auto-subs) mode=subs ;;
    -x) mode=audio ;;
    -o) out="$2"; shift ;;
    --sub-langs) key="$2"; shift ;;
  esac
  shift
done
echo start >> `+q("log")+`
echo $$ > `+q("pid")+`
touch `+q("started")+`
i=0; while { [ -f `+q("hold")+` ] || [ -f "`+dir+`/hold-$mode" ]; } && [ $i -lt 400 ]; do sleep 0.05; i=$((i+1)); done
if [ -f "`+dir+`/fail-$mode" ]; then
  echo "WARNING: noise" >&2
  echo "ERROR: [youtube] abc: Video unavailable" >&2
  echo end >> `+q("log")+`
  exit 1
fi
odir=$(dirname "$out")
case $mode in
meta) cat `+q("meta.json")+` ;;
subs) cp `+q("captions.vtt")+` "$odir/captions.$key.vtt" ;;
audio) printf fake-mp3 > "$odir/audio.mp3" ;;
video) echo "[download]  50.0% of 1.00MiB"; echo "[download] 100.0% of 1.00MiB"; printf fake-mp4 > "$odir/video.mp4" ;;
esac
echo end >> `+q("log")+`
`)
	if withFFmpeg {
		f.ffmpeg = t.TempDir()
		writeScript(t, filepath.Join(f.ffmpeg, "ffmpeg"), "exit 0\n")
		writeScript(t, filepath.Join(f.ffmpeg, "ffprobe"), "exit 0\n")
	}
	f.setMeta(t, map[string]any{})
	f.write(t, "captions.vtt", "WEBVTT\n\n00:00:00.000 --> 00:00:02.100\nHalo <c>semua</c>\n\n00:00:02.100 --> 00:00:04.000\nAyo seduh kopi\n")
	return f
}

// setMeta writes the -J output: a 42 s YouTube video with Indonesian
// subtitles, with fields overridden by over (nil deletes a field).
func (f *fakeYtDlp) setMeta(t *testing.T, over map[string]any) {
	t.Helper()
	m := map[string]any{
		"_type": "video", "id": "abc", "title": "Kopi pagi #kopi", "description": "Seduh dulu #pagi #kopi",
		"uploader": "Barista", "uploader_url": "https://www.youtube.com/@barista", "upload_date": "20260101",
		"duration": 42.0, "view_count": 10, "like_count": 2, "comment_count": 1, "tags": []string{"kopi"},
		"webpage_url": fetchURL, "extractor_key": "Youtube",
		"subtitles":          map[string]any{"id": []any{map[string]any{"ext": "vtt"}}},
		"automatic_captions": map[string]any{},
	}
	for k, v := range over {
		if v == nil {
			delete(m, k)
		} else {
			m[k] = v
		}
	}
	b, _ := json.Marshal(m)
	f.write(t, "meta.json", string(b))
}

func (f *fakeYtDlp) write(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (f *fakeYtDlp) touch(t *testing.T, name string) {
	t.Helper()
	f.write(t, name, "")
	t.Cleanup(func() { os.Remove(filepath.Join(f.dir, name)) })
}

func (f *fakeYtDlp) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(f.dir, name))
	return string(b)
}

func (f *fakeYtDlp) runs() int { return strings.Count(f.read("log"), "start") }

// tools finds the fake yt-dlp (and ffmpeg) "on PATH"; home is empty, so
// there is no managed yt-dlp and no Remotion ffmpeg.
func (f *fakeYtDlp) tools(t *testing.T) *fetch.Tools {
	return &fetch.Tools{Home: t.TempDir(), LookPath: func(name string) (string, error) {
		switch {
		case name == "yt-dlp" && f.bin != "":
			return f.bin, nil
		case name == "ffmpeg" && f.ffmpeg != "":
			return filepath.Join(f.ffmpeg, "ffmpeg"), nil
		}
		return "", exec.ErrNotFound
	}}
}

// fakeScribe answers speech-to-text with three words (two segments),
// recording what it was sent.
type fakeScribe struct {
	*httptest.Server
	mu    sync.Mutex
	keys  []string
	model string
	lang  string
	file  string
}

func newFakeScribe(t *testing.T) *fakeScribe {
	t.Helper()
	f := &fakeScribe{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/speech-to-text" || r.ParseMultipartForm(1<<20) != nil {
			http.Error(w, "bad", 400)
			return
		}
		f.mu.Lock()
		f.keys = append(f.keys, r.Header.Get("xi-api-key"))
		f.model, f.lang = r.FormValue("model_id"), r.FormValue("language_code")
		if fh, _, err := r.FormFile("file"); err == nil {
			b, _ := io.ReadAll(fh)
			f.file = string(b)
		}
		f.mu.Unlock()
		io.WriteString(w, `{"language_code":"ind","words":[
{"text":"Halo","start":0,"end":0.4,"type":"word"},{"text":" ","start":0.4,"end":0.5,"type":"spacing"},
{"text":"semua","start":0.5,"end":1.0,"type":"word"},{"text":"lagi","start":2.5,"end":3.0,"type":"word"}]}`)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeScribe) sentKeys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.keys...)
}

// fetchEnv is a production env with key storage, f's tools and sc as the
// Scribe API (nil: a server that fails the test when called).
func fetchEnv(t *testing.T, f *fakeYtDlp, sc *fakeScribe, edit func(*Config)) *prodEnv {
	t.Helper()
	if sc == nil {
		sc = &fakeScribe{Server: httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("Scribe called")
			http.Error(w, "no", 500)
		}))}
		t.Cleanup(sc.Close)
	}
	return newProdEnv(t, map[string]string{"": sleepScript}, func(c *Config) {
		b, err := secrets.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		c.Secrets = b
		if f != nil {
			c.Fetch = f.tools(t)
		}
		c.STT = &stt.Client{BaseURL: sc.URL}
		if edit != nil {
			edit(c)
		}
	})
}

type fetchResp struct {
	Dir        string   `json:"dir"`
	Language   string   `json:"language"`
	Title      string   `json:"title"`
	Creator    string   `json:"creator"`
	Duration   float64  `json:"duration"`
	Transcript string   `json:"transcript"`
	Files      []string `json:"files"`
}

func (e *prodEnv) fetchCall(t *testing.T, it imageTask, fields map[string]any) (int, string) {
	t.Helper()
	b := map[string]any{"url": fetchURL, "meta": true, "transcript": true, "video": true, "lang": ""}
	for k, v := range fields {
		b[k] = v
	}
	return e.agentCall(t, "fetch", it.body(b))
}

// noFetchTemps fails when a source/.fetch-* folder is left in dir.
func noFetchTemps(t *testing.T, dir string) {
	t.Helper()
	ents, _ := os.ReadDir(filepath.Join(dir, "source"))
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".fetch-") {
			t.Fatalf("temp left: source/%s", e.Name())
		}
	}
}

func (e *prodEnv) artifact(t *testing.T, pid, rel string) (store.Artifact, bool) {
	t.Helper()
	arts, err := e.st.ListArtifacts(context.Background(), pid)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range arts {
		if a.Path == rel {
			return a, true
		}
	}
	return store.Artifact{}, false
}

func (e *prodEnv) noSourceArtifacts(t *testing.T, pid string) {
	t.Helper()
	arts, err := e.st.ListArtifacts(context.Background(), pid)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range arts {
		if strings.HasPrefix(a.Path, "source/") {
			t.Fatalf("artifact recorded: %s", a.Path)
		}
	}
}

func TestFetchWritesSourceFolder(t *testing.T) {
	f := newFakeYtDlp(t, false)
	e := fetchEnv(t, f, nil, nil)
	it := e.roleTask(t, "cloner")
	events, stop := e.srv.events.subscribe()
	defer stop()

	code, body := e.fetchCall(t, it, nil)
	if code != http.StatusOK {
		t.Fatalf("fetch: %d %s", code, body)
	}
	var r fetchResp
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatal(err)
	}
	want := []string{"source/youtube-abc/meta.json", "source/youtube-abc/transcript.json", "source/youtube-abc/transcript.txt", "source/youtube-abc/video.mp4"}
	if r.Dir != "source/youtube-abc" || r.Title != "Kopi pagi #kopi" || r.Creator != "Barista" || r.Duration != 42 ||
		r.Transcript != "captions" || strings.Join(r.Files, ",") != strings.Join(want, ",") {
		t.Fatalf("response %s", body)
	}
	dir := filepath.Join(it.dir, "source", "youtube-abc")
	var meta map[string]any
	if b, err := os.ReadFile(filepath.Join(dir, "meta.json")); err != nil || json.Unmarshal(b, &meta) != nil {
		t.Fatalf("meta.json %s %v", b, err)
	}
	if meta["url"] != fetchURL || meta["platform"] != "youtube" || meta["id"] != "abc" || meta["creator"] != "Barista" ||
		meta["uploadDate"] != "20260101" || meta["fetchedAt"] == "" {
		t.Fatalf("meta %v", meta)
	}
	if tags, _ := json.Marshal(meta["hashtags"]); string(tags) != `["#pagi","#kopi"]` {
		t.Fatalf("hashtags %s", tags)
	}
	var tr struct {
		Source, Language string
		Segments         []fetch.Segment
	}
	if b, err := os.ReadFile(filepath.Join(dir, "transcript.json")); err != nil || json.Unmarshal(b, &tr) != nil {
		t.Fatalf("transcript.json %s %v", b, err)
	}
	if tr.Source != "captions" || tr.Language != "id" || len(tr.Segments) != 2 || tr.Segments[0].Text != "Halo semua" || tr.Segments[1].End != 4 {
		t.Fatalf("transcript %+v", tr)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "transcript.txt")); string(b) != "[0:00] Halo semua\n[0:02] Ayo seduh kopi\n" {
		t.Fatalf("transcript.txt %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "video.mp4")); string(b) != "fake-mp4" {
		t.Fatalf("video %q", b)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 4 {
		t.Fatalf("folder holds %v", ents)
	}
	noFetchTemps(t, it.dir)
	for _, rel := range want {
		a, ok := e.artifact(t, it.pid, rel)
		if !ok || a.Origin != "fetch:youtube" || a.Version != 1 || a.Source.URL != fetchURL || a.Source.Creator != "Barista" || a.Source.FetchedAt == "" {
			t.Fatalf("artifact %s: %+v %v", rel, a, ok)
		}
	}
	// With no --lang, no source language and no -orig track, the
	// production's language (id) picks the track; the URL comes last, after "--".
	args := f.read("args")
	if !strings.Contains(args, "--sub-langs id") || !strings.Contains(args, "--write-subs") {
		t.Fatalf("args %s", args)
	}
	for _, l := range strings.Split(strings.TrimSpace(args), "\n") {
		if !strings.HasSuffix(l, "-- "+fetchURL) || !strings.HasPrefix(l, "--ignore-config --no-playlist") {
			t.Fatalf("args line %q", l)
		}
	}
	// Artifact JSON carries the source; others have null.
	writeProdFile(t, it.dir, "script/x.md", "x")
	if code, out := e.agentCall(t, "artifact-put", it.body(map[string]any{"path": "script/x.md"})); code != 200 {
		t.Fatalf("artifact put: %d %s", code, out)
	}
	pr := e.production(t, it.pid)
	var sawSource, sawNull bool
	for _, a := range pr.Artifacts {
		src, has := a["source"]
		if !has {
			t.Fatalf("artifact without source key: %v", a)
		}
		switch a["path"] {
		case "source/youtube-abc/video.mp4":
			m, _ := src.(map[string]any)
			sawSource = m["url"] == fetchURL && m["creator"] == "Barista" && m["fetchedAt"] != ""
		case "script/x.md":
			sawNull = src == nil
		}
	}
	if !sawSource || !sawNull {
		t.Fatalf("artifacts JSON %v", pr.Artifacts)
	}
	// Progress: each stage 0 then 100, all tool "fetch".
	stages := map[string][]float64{}
	for done := false; !done; {
		select {
		case raw := <-events:
			var ev struct {
				Type string
				Data map[string]any
			}
			if json.Unmarshal(raw, &ev) == nil && ev.Type == "taskProgress" {
				if ev.Data["tool"] != "fetch" || ev.Data["taskId"] != it.id {
					t.Fatalf("progress %v", ev.Data)
				}
				st := ev.Data["stage"].(string)
				stages[st] = append(stages[st], ev.Data["percent"].(float64))
			}
		case <-time.After(300 * time.Millisecond):
			done = true
		}
	}
	for _, st := range []string{"meta", "captions", "download"} {
		p := stages[st]
		if len(p) < 2 || p[0] != 0 || p[len(p)-1] != 100 {
			t.Fatalf("progress %v", stages)
		}
	}

	// Again: the same files are overwritten and their artifacts bumped.
	if code, body := e.fetchCall(t, it, nil); code != http.StatusOK {
		t.Fatalf("fetch again: %d %s", code, body)
	}
	if a, _ := e.artifact(t, it.pid, "source/youtube-abc/video.mp4"); a.Version != 2 {
		t.Fatalf("again: %+v", a)
	}
	noFetchTemps(t, it.dir)
}

func TestFetchMetaOnlyAndFlags(t *testing.T) {
	f := newFakeYtDlp(t, false)
	e := fetchEnv(t, f, nil, nil)
	it := e.roleTask(t, "cloner")
	code, body := e.fetchCall(t, it, map[string]any{"transcript": false, "video": false})
	if code != http.StatusOK || !strings.Contains(body, `"transcript":"none"`) || !strings.Contains(body, `"files":["source/youtube-abc/meta.json"]`) {
		t.Fatalf("meta only: %d %s", code, body)
	}
	if f.runs() != 1 {
		t.Fatalf("runs %d", f.runs())
	}
	// --lang picks the caption track; auto captions say so.
	f.setMeta(t, map[string]any{"subtitles": map[string]any{}, "automatic_captions": map[string]any{
		"en": []any{map[string]any{"ext": "vtt"}}, "en-orig": []any{map[string]any{"ext": "vtt"}}}})
	code, body = e.fetchCall(t, it, map[string]any{"video": false, "lang": "en"})
	if code != http.StatusOK || !strings.Contains(body, `"transcript":"auto-captions"`) {
		t.Fatalf("auto: %d %s", code, body)
	}
	if !strings.Contains(f.read("args"), "--write-auto-subs --skip-download --sub-langs en-orig") {
		t.Fatalf("args %s", f.read("args"))
	}
	if code, body := e.fetchCall(t, it, map[string]any{"lang": "-x"}); code != http.StatusBadRequest {
		t.Fatalf("bad lang: %d %s", code, body)
	}
}

func TestFetchUsesSTTWhenNoCaptions(t *testing.T) {
	f := newFakeYtDlp(t, true)
	f.setMeta(t, map[string]any{"subtitles": map[string]any{}})
	sc := newFakeScribe(t)
	e := fetchEnv(t, f, sc, nil)
	e.putElevenKey(t)
	it := e.roleTask(t, "cloner")

	code, body := e.fetchCall(t, it, map[string]any{"video": false})
	if code != http.StatusOK {
		t.Fatalf("fetch: %d %s", code, body)
	}
	var r fetchResp
	json.Unmarshal([]byte(body), &r)
	if r.Transcript != "stt" || strings.Join(r.Files, ",") != "source/youtube-abc/meta.json,source/youtube-abc/transcript.json,source/youtube-abc/transcript.txt,source/youtube-abc/audio.mp3" {
		t.Fatalf("response %s", body)
	}
	if keys := sc.sentKeys(); len(keys) != 1 || keys[0] != elevenKey {
		t.Fatalf("scribe keys %v", keys)
	}
	// No --lang: Scribe detects the language (no language_code, not the
	// production's id) and the detected one is recorded.
	if sc.model != "scribe_v2" || sc.lang != "" || sc.file != "fake-mp3" {
		t.Fatalf("scribe got model %q lang %q file %q", sc.model, sc.lang, sc.file)
	}
	if r.Language != "ind" {
		t.Fatalf("response language %q", r.Language)
	}
	dir := filepath.Join(it.dir, "source", "youtube-abc")
	var tr struct {
		Source, Language string
		Segments         []fetch.Segment
	}
	b, _ := os.ReadFile(filepath.Join(dir, "transcript.json"))
	if json.Unmarshal(b, &tr) != nil || tr.Source != "stt" || tr.Language != "ind" || len(tr.Segments) != 2 ||
		tr.Segments[0] != (fetch.Segment{Start: 0, End: 1, Text: "Halo semua"}) || tr.Segments[1].Text != "lagi" {
		t.Fatalf("transcript %s", b)
	}
	if a, ok := e.artifact(t, it.pid, "source/youtube-abc/audio.mp3"); !ok || a.Origin != "fetch:youtube" {
		t.Fatalf("audio artifact %+v", a)
	}
	// The key reaches only Scribe: not yt-dlp, not the answer, not a file.
	if strings.Contains(f.read("env"), elevenKey) || strings.Contains(f.read("args"), elevenKey) || strings.Contains(body, elevenKey) {
		t.Fatal("key leaked")
	}
	if !strings.Contains(f.read("args"), "-f ba/b -x --audio-format mp3") || !strings.Contains(f.read("args"), "--ffmpeg-location "+f.ffmpeg) {
		t.Fatalf("args %s", f.read("args"))
	}
	noFetchTemps(t, it.dir)

	// An explicit --lang is sent to Scribe.
	if code, body := e.fetchCall(t, it, map[string]any{"video": false, "lang": "en"}); code != http.StatusOK {
		t.Fatalf("fetch en: %d %s", code, body)
	}
	if sc.lang != "en" {
		t.Fatalf("scribe lang %q", sc.lang)
	}
}

// TestFetchPrefersSourceLanguage: without --lang, the video's own
// language beats the production's, so an English video in an Indonesian
// production is not read through YouTube's machine translation.
func TestFetchPrefersSourceLanguage(t *testing.T) {
	vtt := []any{map[string]any{"ext": "vtt"}}
	f := newFakeYtDlp(t, false)
	e := fetchEnv(t, f, nil, nil)
	it := e.roleTask(t, "cloner")
	readLang := func() string {
		var tr struct{ Language string }
		b, _ := os.ReadFile(filepath.Join(it.dir, "source", "youtube-abc", "transcript.json"))
		json.Unmarshal(b, &tr)
		return tr.Language
	}
	lastArgs := func() string {
		lines := strings.Split(strings.TrimSpace(f.read("args")), "\n")
		return lines[len(lines)-1]
	}

	// Manual subtitles in the video's language come first.
	f.setMeta(t, map[string]any{"language": "en", "subtitles": map[string]any{"id": vtt, "en": vtt},
		"automatic_captions": map[string]any{"id": vtt, "en-orig": vtt}})
	code, body := e.fetchCall(t, it, map[string]any{"video": false})
	if code != http.StatusOK || !strings.Contains(body, `"transcript":"captions"`) || !strings.Contains(lastArgs(), "--sub-langs en ") {
		t.Fatalf("source subs: %d %s / %s", code, body, lastArgs())
	}
	if l := readLang(); l != "en" {
		t.Fatalf("language %q", l)
	}

	// Then the spoken-language auto track, over the translated "id" one.
	f.setMeta(t, map[string]any{"language": nil, "subtitles": map[string]any{},
		"automatic_captions": map[string]any{"id": vtt, "en": vtt, "en-orig": vtt}})
	code, body = e.fetchCall(t, it, map[string]any{"video": false})
	if code != http.StatusOK || !strings.Contains(body, `"transcript":"auto-captions"`) || !strings.Contains(lastArgs(), "--sub-langs en-orig ") {
		t.Fatalf("orig: %d %s / %s", code, body, lastArgs())
	}
	if l := readLang(); l != "en" {
		t.Fatalf("language %q", l)
	}

	// An explicit --lang keeps the plan's order: the id track.
	code, body = e.fetchCall(t, it, map[string]any{"video": false, "lang": "id"})
	if code != http.StatusOK || !strings.Contains(lastArgs(), "--sub-langs id ") {
		t.Fatalf("explicit: %d %s / %s", code, body, lastArgs())
	}
	if l := readLang(); l != "id" {
		t.Fatalf("language %q", l)
	}
}

// TestFetchCaptionFailureFallsBackToSTT: a failed caption download (e.g.
// throttled) is transcribed from the audio when that is possible, and is
// otherwise the original yt-dlp error.
func TestFetchCaptionFailureFallsBackToSTT(t *testing.T) {
	f := newFakeYtDlp(t, true)
	f.touch(t, "fail-subs")
	sc := newFakeScribe(t)
	e := fetchEnv(t, f, sc, nil)
	e.putElevenKey(t)
	it := e.roleTask(t, "cloner")
	code, body := e.fetchCall(t, it, map[string]any{"video": false})
	if code != http.StatusOK || !strings.Contains(body, `"transcript":"stt"`) || !strings.Contains(body, "source/youtube-abc/audio.mp3") {
		t.Fatalf("fallback: %d %s", code, body)
	}
	if keys := sc.sentKeys(); len(keys) != 1 {
		t.Fatalf("scribe calls %v", keys)
	}
	noFetchTemps(t, it.dir)

	// No key: the caption error, as before.
	g := newFakeYtDlp(t, true)
	g.touch(t, "fail-subs")
	e2 := fetchEnv(t, g, nil, nil)
	it2 := e2.roleTask(t, "cloner")
	code, body = e2.fetchCall(t, it2, map[string]any{"video": false})
	if code != http.StatusBadGateway || !strings.Contains(body, "yt-dlp gagal: ERROR: [youtube] abc: Video unavailable") {
		t.Fatalf("no key: %d %s", code, body)
	}
	if strings.Contains(g.read("args"), " -x ") {
		t.Fatalf("audio downloaded: %s", g.read("args"))
	}
	if _, err := os.Stat(filepath.Join(it2.dir, "source", "youtube-abc", "meta.json")); err != nil {
		t.Fatal("meta.json not kept:", err)
	}
	noFetchTemps(t, it2.dir)

	// No ffmpeg: the caption error too.
	h := newFakeYtDlp(t, false)
	h.touch(t, "fail-subs")
	e3 := fetchEnv(t, h, nil, nil)
	e3.putElevenKey(t)
	it3 := e3.roleTask(t, "cloner")
	code, body = e3.fetchCall(t, it3, map[string]any{"video": false})
	if code != http.StatusBadGateway || !strings.Contains(body, "yt-dlp gagal: ERROR: [youtube] abc: Video unavailable") {
		t.Fatalf("no ffmpeg: %d %s", code, body)
	}
	noFetchTemps(t, it3.dir)

	// A video too long for STT: the caption error too.
	k := newFakeYtDlp(t, true)
	k.touch(t, "fail-subs")
	k.setMeta(t, map[string]any{"duration": 1500.0})
	e4 := fetchEnv(t, k, nil, nil)
	e4.putElevenKey(t)
	it4 := e4.roleTask(t, "cloner")
	code, body = e4.fetchCall(t, it4, map[string]any{"video": false})
	if code != http.StatusBadGateway || !strings.Contains(body, "yt-dlp gagal: ERROR: [youtube] abc: Video unavailable") {
		t.Fatalf("too long: %d %s", code, body)
	}
	noFetchTemps(t, it4.dir)
}

// TestFetchRejectsLive: a live or upcoming stream is refused before any
// download.
func TestFetchRejectsLive(t *testing.T) {
	for _, over := range []map[string]any{{"is_live": true}, {"live_status": "is_live"}, {"live_status": "is_upcoming"}} {
		f := newFakeYtDlp(t, true)
		f.setMeta(t, over)
		e := fetchEnv(t, f, nil, nil)
		it := e.roleTask(t, "cloner")
		code, body := e.fetchCall(t, it, nil)
		if code != http.StatusBadRequest || !strings.Contains(body, "siaran langsung tidak bisa diambil; tunggu sampai selesai") {
			t.Fatalf("%v: %d %s", over, code, body)
		}
		if f.runs() != 1 {
			t.Fatalf("%v: yt-dlp ran %d times", over, f.runs())
		}
		e.noSourceArtifacts(t, it.pid)
		noFetchTemps(t, it.dir)
	}
}

func TestFetchNoCaptionsNoKey(t *testing.T) {
	f := newFakeYtDlp(t, true)
	f.setMeta(t, map[string]any{"subtitles": map[string]any{}})
	e := fetchEnv(t, f, nil, nil)
	it := e.roleTask(t, "cloner")

	code, body := e.fetchCall(t, it, nil)
	if code != http.StatusBadRequest || !strings.Contains(body, "video ini tidak punya subtitle dan kunci ElevenLabs belum diisi untuk transkripsi") {
		t.Fatalf("no key: %d %s", code, body)
	}
	dir := filepath.Join(it.dir, "source", "youtube-abc")
	if _, err := os.Stat(filepath.Join(dir, "meta.json")); err != nil {
		t.Fatal("meta.json not kept:", err)
	}
	if a, ok := e.artifact(t, it.pid, "source/youtube-abc/meta.json"); !ok || a.Source.URL != fetchURL {
		t.Fatalf("meta artifact %+v", a)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Fatalf("folder holds %v", ents)
	}
	if f.runs() != 1 {
		t.Fatalf("yt-dlp ran %d times (only meta expected)", f.runs())
	}
	noFetchTemps(t, it.dir)

	// No ffmpeg: the message names it.
	g := newFakeYtDlp(t, false)
	g.setMeta(t, map[string]any{"subtitles": map[string]any{}})
	e2 := fetchEnv(t, g, nil, nil)
	e2.putElevenKey(t)
	it2 := e2.roleTask(t, "cloner")
	code, body = e2.fetchCall(t, it2, map[string]any{"video": false})
	if code != http.StatusBadRequest || !strings.Contains(body, "ffmpeg dibutuhkan untuk transkripsi audio; pasang ffmpeg atau siapkan Remotion") {
		t.Fatalf("no ffmpeg: %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(it2.dir, "source", "youtube-abc", "meta.json")); err != nil {
		t.Fatal("meta.json not kept:", err)
	}
	noFetchTemps(t, it2.dir)
}

func TestFetchRequiresSkill(t *testing.T) {
	f := newFakeYtDlp(t, false)
	e := fetchEnv(t, f, nil, nil)
	it := e.roleTask(t, "scriptwriter")
	code, body := e.fetchCall(t, it, nil)
	if code != http.StatusForbidden || !strings.Contains(body, "peran ini tidak boleh memakai fetch") {
		t.Fatalf("fetch: %d %s", code, body)
	}
	if f.runs() != 0 {
		t.Fatal("yt-dlp ran")
	}
	e.noSourceArtifacts(t, it.pid)
}

func TestFetchRejectsBadURL(t *testing.T) {
	f := newFakeYtDlp(t, false)
	e := fetchEnv(t, f, nil, nil)
	it := e.roleTask(t, "cloner")
	for _, u := range []string{
		"http://127.0.0.1/watch?v=abc", "file:///etc/passwd", "https://youtube.com.evil.test/watch?v=abc",
		"-o/tmp/x", "--exec=touch /tmp/pwned", "https://www.youtube.com:8080/watch?v=abc", "https://u@www.youtube.com/watch",
		"ftp://youtube.com/x", "", "youtube.com/watch?v=abc",
	} {
		code, body := e.fetchCall(t, it, map[string]any{"url": u})
		if code != http.StatusBadRequest || !strings.Contains(body, "tautan harus dari YouTube, TikTok, atau Instagram") {
			t.Fatalf("%q: %d %s", u, code, body)
		}
	}
	if f.runs() != 0 {
		t.Fatal("yt-dlp ran for a bad link")
	}
	// A playlist passes the host check, but its metadata is refused.
	f.setMeta(t, map[string]any{"_type": "playlist"})
	code, body := e.fetchCall(t, it, map[string]any{"url": "https://www.youtube.com/playlist?list=PL1"})
	if code != http.StatusBadRequest || !strings.Contains(body, "bukan playlist") {
		t.Fatalf("playlist: %d %s", code, body)
	}
	if f.runs() != 1 {
		t.Fatalf("runs %d", f.runs())
	}
	e.noSourceArtifacts(t, it.pid)
	noFetchTemps(t, it.dir)

	// No yt-dlp anywhere, or no fetch tools at all.
	none := newFakeYtDlp(t, false)
	none.bin = ""
	e2 := fetchEnv(t, none, nil, nil)
	it2 := e2.roleTask(t, "cloner")
	code, body = e2.fetchCall(t, it2, nil)
	if code != http.StatusBadRequest || !strings.Contains(body, "yt-dlp belum terpasang; pasang di halaman Agent") {
		t.Fatalf("no yt-dlp: %d %s", code, body)
	}
	e3 := fetchEnv(t, nil, nil, nil)
	it3 := e3.roleTask(t, "cloner")
	code, body = e3.fetchCall(t, it3, nil)
	if code != http.StatusBadRequest || !strings.Contains(body, "yt-dlp belum terpasang") {
		t.Fatalf("nil tools: %d %s", code, body)
	}
}

func TestFetchRejectsLongVideo(t *testing.T) {
	f := newFakeYtDlp(t, true)
	f.setMeta(t, map[string]any{"duration": 1500.0})
	e := fetchEnv(t, f, nil, nil)
	e.putElevenKey(t)
	it := e.roleTask(t, "cloner")
	code, body := e.fetchCall(t, it, nil)
	if code != http.StatusBadRequest || !strings.Contains(body, "video lebih dari 20 menit; ambil meta dan subtitle saja") {
		t.Fatalf("long: %d %s", code, body)
	}
	if f.runs() != 1 || strings.Contains(f.read("args"), "--max-filesize") {
		t.Fatalf("downloaded something: %s", f.read("args"))
	}
	if _, err := os.Stat(filepath.Join(it.dir, "source", "youtube-abc", "video.mp4")); err == nil {
		t.Fatal("video written")
	}
	// STT for a long video is refused too, before the audio download.
	f.setMeta(t, map[string]any{"duration": 1500.0, "subtitles": map[string]any{}})
	code, body = e.fetchCall(t, it, map[string]any{"video": false})
	if code != http.StatusBadRequest || !strings.Contains(body, "video lebih dari 20 menit") {
		t.Fatalf("long stt: %d %s", code, body)
	}
	if strings.Contains(f.read("args"), " -x ") {
		t.Fatalf("audio downloaded: %s", f.read("args"))
	}
	// Meta and captions of a long video are fine.
	f.setMeta(t, map[string]any{"duration": 1500.0})
	if code, body := e.fetchCall(t, it, map[string]any{"video": false}); code != http.StatusOK || !strings.Contains(body, `"transcript":"captions"`) {
		t.Fatalf("long meta+captions: %d %s", code, body)
	}
	noFetchTemps(t, it.dir)
}

func TestFetchDroppedWhenStopped(t *testing.T) {
	old := renderWatchEvery
	renderWatchEvery = 50 * time.Millisecond
	t.Cleanup(func() { renderWatchEvery = old })
	f := newFakeYtDlp(t, false)
	e := fetchEnv(t, f, nil, nil)
	it := e.roleTask(t, "cloner")
	f.touch(t, "hold-video")

	type res struct {
		code int
		body string
	}
	out := make(chan res, 1)
	go func() {
		c, b := e.fetchCall(t, it, nil)
		out <- res{c, b}
	}()
	waitFor(t, "video download started", func() bool { return strings.Contains(f.read("args"), "--max-filesize") })
	if code, body := e.do(t, "POST", "/api/tasks/"+it.id+"/stop", nil); code != http.StatusNoContent {
		t.Fatalf("stop: %d %s", code, body)
	}
	select {
	case r := <-out:
		if r.code != http.StatusConflict {
			t.Fatalf("fetch after stop: %d %s", r.code, r.body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fetch kept running after the task stopped")
	}
	e.noSourceArtifacts(t, it.pid)
	if _, err := os.Stat(filepath.Join(it.dir, "source", "youtube-abc")); err == nil {
		t.Fatal("output written for a stopped task")
	}
	noFetchTemps(t, it.dir)
}

func TestFetchCleansTempDir(t *testing.T) {
	old := fetchVideoTimeout
	fetchVideoTimeout = 300 * time.Millisecond
	t.Cleanup(func() { fetchVideoTimeout = old })
	f := newFakeYtDlp(t, false)
	e := fetchEnv(t, f, nil, nil)
	it := e.roleTask(t, "cloner")

	// yt-dlp failing: 502 with its last stderr line.
	f.touch(t, "fail-video")
	code, body := e.fetchCall(t, it, nil)
	if code != http.StatusBadGateway || !strings.Contains(body, "ERROR: [youtube] abc: Video unavailable") || strings.Contains(body, "noise") {
		t.Fatalf("fail: %d %s", code, body)
	}
	noFetchTemps(t, it.dir)
	os.Remove(filepath.Join(f.dir, "fail-video"))

	// A step past its limit: 504, process killed, nothing left.
	f.touch(t, "hold-video")
	code, body = e.fetchCall(t, it, nil)
	if code != http.StatusGatewayTimeout || !strings.Contains(body, "alat kehabisan waktu") {
		t.Fatalf("timeout: %d %s", code, body)
	}
	noFetchTemps(t, it.dir)
	if _, err := os.Stat(filepath.Join(it.dir, "source", "youtube-abc", "video.mp4")); err == nil {
		t.Fatal("video written after timeout")
	}

	// Failing at the meta step.
	f.touch(t, "fail-meta")
	if code, body := e.fetchCall(t, it, nil); code != http.StatusBadGateway {
		t.Fatalf("meta fail: %d %s", code, body)
	}
	noFetchTemps(t, it.dir)
}

func TestFetchRunsAtMostTwo(t *testing.T) {
	f := newFakeYtDlp(t, false)
	e := fetchEnv(t, f, nil, nil)
	it := e.roleTask(t, "cloner")
	f.touch(t, "hold")
	out := make(chan int, 3)
	for range 3 {
		go func() {
			c, _ := e.fetchCall(t, it, map[string]any{"transcript": false, "video": false})
			out <- c
		}()
	}
	waitFor(t, "two running", func() bool { return f.runs() == 2 })
	time.Sleep(300 * time.Millisecond)
	if n := f.runs(); n != 2 {
		t.Fatalf("%d fetches ran at once", n)
	}
	os.Remove(filepath.Join(f.dir, "hold"))
	for range 3 {
		if c := <-out; c != http.StatusOK {
			t.Fatalf("fetch: %d", c)
		}
	}
	if f.runs() != 3 {
		t.Fatalf("runs %d", f.runs())
	}
}

func TestFetchQueueCountsTowardLimit(t *testing.T) {
	old := fetchTimeout
	fetchTimeout = 400 * time.Millisecond
	t.Cleanup(func() { fetchTimeout = old })
	f := newFakeYtDlp(t, false)
	e := fetchEnv(t, f, nil, nil)
	it := e.roleTask(t, "cloner")
	// Both slots taken: the call waits in the queue until its limit.
	e.srv.fetchSlots <- struct{}{}
	e.srv.fetchSlots <- struct{}{}
	t.Cleanup(func() { <-e.srv.fetchSlots; <-e.srv.fetchSlots })
	code, body := e.fetchCall(t, it, nil)
	if code != http.StatusGatewayTimeout || !strings.Contains(body, "alat kehabisan waktu") {
		t.Fatalf("queued: %d %s", code, body)
	}
	if f.runs() != 0 {
		t.Fatal("yt-dlp ran without a slot")
	}
}

// releaseServer serves a yt-dlp_macos release whose binary prints
// version; the binary download waits for gate when it is not nil.
func releaseServer(t *testing.T, version string, badSum bool, gate <-chan struct{}) *httptest.Server {
	t.Helper()
	bin := []byte("#!/bin/sh\necho " + version + "\n")
	sum := sha256.Sum256(bin)
	if badSum {
		sum[0] ^= 0xff
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/SHA2-256SUMS":
			io.WriteString(w, hex.EncodeToString(sum[:])+"  yt-dlp_macos\n")
		case "/yt-dlp_macos":
			if gate != nil {
				select {
				case <-gate:
				case <-r.Context().Done():
					return
				}
			}
			w.Write(bin)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

type prereqsResp struct {
	Ytdlp struct {
		Path    string   `json:"path"`
		Version string   `json:"version"`
		Managed bool     `json:"managed"`
		State   string   `json:"state"`
		Log     []string `json:"log"`
	} `json:"ytdlp"`
	Ffmpeg struct {
		Path   string `json:"path"`
		Source string `json:"source"`
	} `json:"ffmpeg"`
}

func (e *prodEnv) prereqs(t *testing.T) prereqsResp {
	t.Helper()
	code, body := e.do(t, "GET", "/api/prereqs", nil)
	wantCode(t, "prereqs", code, body, 200)
	if !strings.Contains(string(body), `"log":[`) {
		t.Fatalf("log not a list: %s", body)
	}
	return decode[prereqsResp](t, body)
}

func TestPrereqsAPI(t *testing.T) {
	f := newFakeYtDlp(t, true)
	f.bin = "" // no system yt-dlp
	home := t.TempDir()
	gate := make(chan struct{})
	rel := releaseServer(t, "2026.02.02", false, gate)
	e := fetchEnv(t, f, nil, func(c *Config) {
		c.Fetch.Home = home
		c.Installer = &fetch.Installer{Home: home, BaseURL: rel.URL, Client: rel.Client(), GOOS: "darwin", GOARCH: "arm64"}
	})
	p := e.prereqs(t)
	if p.Ytdlp.State != "absent" || p.Ytdlp.Path != "" || p.Ytdlp.Managed || p.Ffmpeg.Source != "system" ||
		p.Ffmpeg.Path != filepath.Join(f.ffmpeg, "ffmpeg") {
		t.Fatalf("prereqs %+v", p)
	}
	code, body := e.do(t, "POST", "/api/prereqs/yt-dlp/install", nil)
	wantCode(t, "install", code, body, 202)
	// Installing from the moment of the 202, and a second install is refused.
	if p := e.prereqs(t); p.Ytdlp.State != "installing" {
		t.Fatalf("after 202: %+v", p)
	}
	code, body = e.do(t, "POST", "/api/prereqs/yt-dlp/install", nil)
	wantCode(t, "install again", code, body, 409)
	close(gate)
	waitFor(t, "ready", func() bool { return e.prereqs(t).Ytdlp.State == "ready" })
	p = e.prereqs(t)
	if p.Ytdlp.Path != filepath.Join(home, "bin", "yt-dlp") || !p.Ytdlp.Managed || p.Ytdlp.Version != "2026.02.02" || len(p.Ytdlp.Log) == 0 {
		t.Fatalf("ready %+v", p)
	}

	// A failed update keeps the old yt-dlp: still ready, the log tells.
	bad := releaseServer(t, "2026.03.03", true, nil)
	e.srv.cfg.Installer.BaseURL, e.srv.cfg.Installer.Client = bad.URL, bad.Client()
	code, body = e.do(t, "POST", "/api/prereqs/yt-dlp/install", nil)
	wantCode(t, "update", code, body, 202)
	waitFor(t, "update over", func() bool { return e.prereqs(t).Ytdlp.State != "installing" })
	p = e.prereqs(t)
	if p.Ytdlp.State != "ready" || p.Ytdlp.Version != "2026.02.02" || !strings.Contains(strings.Join(p.Ytdlp.Log, "\n"), "checksum") {
		t.Fatalf("after failed update %+v", p)
	}

	// No yt-dlp at all and the install failed: failed.
	home2 := t.TempDir()
	e2 := fetchEnv(t, f, nil, func(c *Config) {
		c.Fetch.Home = home2
		c.Installer = &fetch.Installer{Home: home2, BaseURL: bad.URL, Client: bad.Client(), GOOS: "darwin", GOARCH: "arm64"}
	})
	code, body = e2.do(t, "POST", "/api/prereqs/yt-dlp/install", nil)
	wantCode(t, "install bad", code, body, 202)
	waitFor(t, "failed", func() bool { return e2.prereqs(t).Ytdlp.State == "failed" })

	// A system yt-dlp is ready, not managed; no ffmpeg reports empty.
	g := newFakeYtDlp(t, false)
	e3 := fetchEnv(t, g, nil, func(c *Config) { c.Installer = &fetch.Installer{Home: c.Fetch.Home, GOOS: "windows", GOARCH: "amd64"} })
	p = e3.prereqs(t)
	if p.Ytdlp.State != "ready" || p.Ytdlp.Managed || p.Ytdlp.Path != g.bin || p.Ytdlp.Version != "2026.01.01" || p.Ffmpeg.Path != "" || p.Ffmpeg.Source != "" {
		t.Fatalf("system %+v", p)
	}
	// Unsupported system: 400 before anything starts.
	code, body = e3.do(t, "POST", "/api/prereqs/yt-dlp/install", nil)
	wantCode(t, "unsupported", code, body, 400)
	if !strings.Contains(string(body), "pemasangan otomatis yt-dlp tidak didukung di sistem ini; pasang sendiri") {
		t.Fatalf("unsupported: %s", body)
	}
	if p := e3.prereqs(t); p.Ytdlp.State != "ready" {
		t.Fatalf("after unsupported %+v", p)
	}
	// No fetch tools configured: absent, and install refused.
	e4 := fetchEnv(t, nil, nil, nil)
	if p := e4.prereqs(t); p.Ytdlp.State != "absent" || p.Ffmpeg.Path != "" {
		t.Fatalf("no tools %+v", p)
	}
	code, body = e4.do(t, "POST", "/api/prereqs/yt-dlp/install", nil)
	wantCode(t, "no installer", code, body, 400)
}

func TestCloseWaitsForInstall(t *testing.T) {
	f := newFakeYtDlp(t, false)
	home := t.TempDir()
	gate := make(chan struct{})
	t.Cleanup(func() { close(gate) })
	rel := releaseServer(t, "2026.02.02", false, gate)
	e := fetchEnv(t, f, nil, func(c *Config) {
		c.Installer = &fetch.Installer{Home: home, BaseURL: rel.URL, Client: rel.Client(), GOOS: "darwin", GOARCH: "arm64"}
	})
	code, body := e.do(t, "POST", "/api/prereqs/yt-dlp/install", nil)
	wantCode(t, "install", code, body, 202)
	done := make(chan struct{})
	go func() {
		e.srv.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not end the install")
	}
	if s := e.srv.cfg.Installer.Status(); s.State == "installing" {
		t.Fatalf("install still running after Close: %+v", s)
	}
	// A closed server starts no install.
	code, _ = e.do(t, "POST", "/api/prereqs/yt-dlp/install", nil)
	if code == http.StatusAccepted {
		t.Fatal("install started after Close")
	}
}

func TestProductionSourceURLsValidated(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": sleepScript}, nil)
	research, script := e.namedProfile(t, "research", "claude"), e.namedProfile(t, "script", "codex")
	create := func(urls []string) (int, []byte) {
		return e.do(t, "POST", "/api/productions", map[string]any{
			"title": "Kopi", "brief": "b", "teamId": "riset-naskah", "platforms": []string{"tiktok"},
			"roles": map[string]string{"researcher": research, "scriptwriter": script}, "sourceUrls": urls,
		})
	}
	six := []string{}
	for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
		six = append(six, "https://youtu.be/"+id)
	}
	for _, c := range []struct {
		urls []string
		msg  string
	}{
		{[]string{"https://youtube.com.evil.test/x"}, "tautan harus dari YouTube, TikTok, atau Instagram"},
		{[]string{"http://127.0.0.1/x"}, "tautan harus dari YouTube, TikTok, atau Instagram"},
		{six, "paling banyak 5 tautan referensi"},
		{[]string{"https://youtu.be/a", " https://youtu.be/a "}, "tautan referensi ganda: https://youtu.be/a"},
	} {
		code, body := create(c.urls)
		if code != http.StatusBadRequest || !strings.Contains(string(body), c.msg) {
			t.Fatalf("%v: %d %s", c.urls, code, body)
		}
	}
	if ps, _ := e.st.ListProductions(context.Background()); len(ps) != 0 {
		t.Fatalf("production created for bad links: %d", len(ps))
	}
	code, body := create([]string{"  https://www.tiktok.com/@a/video/1 ", "", "https://www.instagram.com/reel/x/"})
	wantCode(t, "create", code, body, 201)
	r := decode[prodResp](t, body)
	urls, _ := json.Marshal(r.Production["sourceUrls"])
	if string(urls) != `["https://www.tiktok.com/@a/video/1","https://www.instagram.com/reel/x/"]` {
		t.Fatalf("sourceUrls %s", urls)
	}
	pid := r.Production["id"].(string)
	if got, _ := json.Marshal(e.production(t, pid).Production["sourceUrls"]); string(got) != string(urls) {
		t.Fatalf("get sourceUrls %s", got)
	}
	tk := r.Tasks[0]
	sess, ok := e.mgr.Get(tk["sessionId"].(string))
	if !ok {
		t.Fatal("no session")
	}
	code2, out := e.agentCall(t, "task", map[string]any{"session": sess.ID(), "token": sess.Token(), "task": tk["id"]})
	if code2 != 200 || !strings.Contains(out, "Tautan referensi:") || !strings.Contains(out, "https://www.tiktok.com/@a/video/1") {
		t.Fatalf("prompt: %d %s", code2, out)
	}
	// None given: an empty list, not null.
	code, body = create(nil)
	wantCode(t, "create plain", code, body, 201)
	if !strings.Contains(string(body), `"sourceUrls":[]`) {
		t.Fatalf("plain: %s", body)
	}
}

func TestSaveAssetFromFetchedIsExternal(t *testing.T) {
	root := filepath.Join(t.TempDir(), "assets")
	e := newProdEnv(t, map[string]string{"": sleepScript}, func(c *Config) { c.AssetsRoot = root })
	ag := newAgent(t, e)
	tk, _ := e.st.GetTask(context.Background(), ag.tid)
	pid := tk.ProductionID
	src := store.ArtifactSource{URL: fetchURL, Creator: "Barista", FetchedAt: "2026-11-21T10:00:00Z"}
	writeProdFileBytes(t, ag.dir, "source/youtube-abc/audio.mp3", mp3Bytes())
	if _, err := e.st.PutArtifact(context.Background(), store.Artifact{ProductionID: pid, TaskID: ag.tid, Path: "source/youtube-abc/audio.mp3",
		Kind: "audio", Origin: "fetch:youtube", Source: src}); err != nil {
		t.Fatal(err)
	}
	writeProdFileBytes(t, ag.dir, "design/own.png", png("own"))
	if _, err := e.st.PutArtifact(context.Background(), store.Artifact{ProductionID: pid, TaskID: ag.tid, Path: "design/own.png", Kind: "image", Origin: "task:x"}); err != nil {
		t.Fatal(err)
	}

	check := func(id, status, origin, url string) {
		t.Helper()
		code, body := e.do(t, "GET", "/api/assets/"+id, nil)
		wantCode(t, "get asset", code, body, 200)
		var det struct {
			Asset struct {
				assetResp
				SourceURL string `json:"sourceUrl"`
			} `json:"asset"`
			Versions []struct {
				Meta map[string]string `json:"meta"`
			} `json:"versions"`
		}
		if err := json.Unmarshal(body, &det); err != nil {
			t.Fatal(err)
		}
		if det.Asset.Status != status || det.Asset.Origin != origin || det.Asset.SourceURL != url || det.Asset.SourceProductionID != pid || len(det.Versions) != 1 {
			t.Fatalf("asset %s", body)
		}
		m := det.Versions[0].Meta
		if url != "" && (m["creator"] != "Barista" || m["fetchedAt"] != src.FetchedAt) {
			t.Fatalf("meta %v", m)
		}
		if url == "" && (m["creator"] != "" || m["fetchedAt"] != "") {
			t.Fatalf("meta %v", m)
		}
	}
	// Owner: active, external.
	code, body := e.do(t, "POST", "/api/productions/"+pid+"/artifacts/save-asset", map[string]any{"path": "source/youtube-abc/audio.mp3", "kind": "audio", "name": "Suara"})
	wantCode(t, "owner save", code, body, 201)
	check(decode[assetResp](t, body).ID, "active", "external", fetchURL)
	// Owner, a file with no source: still "role".
	code, body = e.do(t, "POST", "/api/productions/"+pid+"/artifacts/save-asset", map[string]any{"path": "design/own.png", "kind": "style", "name": "Gaya"})
	wantCode(t, "owner save own", code, body, 201)
	check(decode[assetResp](t, body).ID, "active", "role", "")
	// Agent: draft, external when one of the files came from outside.
	ag.makeDesigner(t)
	code2, out := ag.call(t, "asset-save", map[string]any{"kind": "style", "name": "Campur", "files": []string{"design/own.png", "./source/youtube-abc/audio.mp3"}})
	if code2 != 200 {
		t.Fatalf("agent save: %d %s", code2, out)
	}
	var r struct{ ID string }
	json.Unmarshal([]byte(out), &r)
	check(r.ID, "draft", "external", fetchURL)
}

func writeProdFileBytes(t *testing.T, dir, rel string, b []byte) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// mp3Bytes is the start of an MP3 (ID3 tag) that IsMedia accepts.
func mp3Bytes() []byte { return append([]byte("ID3\x04\x00\x00\x00\x00\x00\x00"), make([]byte, 64)...) }

func TestSTTModelSetting(t *testing.T) {
	f := newFakeYtDlp(t, true)
	f.setMeta(t, map[string]any{"subtitles": map[string]any{}})
	sc := newFakeScribe(t)
	e := fetchEnv(t, f, sc, nil)
	e.putElevenKey(t)
	code, body := e.do(t, "PUT", "/api/settings", map[string]string{"stt.model": " scribe_v1 "})
	wantCode(t, "put setting", code, body, 204)
	code, body = e.do(t, "GET", "/api/settings", nil)
	if code != 200 || decode[map[string]string](t, body)["stt.model"] != "scribe_v1" {
		t.Fatalf("settings: %d %s", code, body)
	}
	it := e.roleTask(t, "cloner")
	if code, out := e.fetchCall(t, it, map[string]any{"video": false, "lang": "en"}); code != 200 {
		t.Fatalf("fetch: %d %s", code, out)
	}
	if sc.model != "scribe_v1" || sc.lang != "en" {
		t.Fatalf("scribe got model %q lang %q", sc.model, sc.lang)
	}
}

// TestFetchSTTErrorHidesKey: a refused key is the tool's 502 and the key
// never shows.
func TestFetchSTTErrorHidesKey(t *testing.T) {
	f := newFakeYtDlp(t, true)
	f.setMeta(t, map[string]any{"subtitles": map[string]any{}})
	sc := &fakeScribe{Server: httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(422)
		io.WriteString(w, `{"detail":{"message":"bad key `+r.Header.Get("xi-api-key")+`"}}`)
	}))}
	t.Cleanup(sc.Close)
	e := fetchEnv(t, f, sc, nil)
	e.putElevenKey(t)
	it := e.roleTask(t, "cloner")
	code, body := e.fetchCall(t, it, map[string]any{"video": false})
	if code != http.StatusBadGateway || strings.Contains(body, elevenKey) || !strings.Contains(body, "transkripsi gagal") {
		t.Fatalf("stt error: %d %s", code, body)
	}
	noFetchTemps(t, it.dir)
}

func TestFetchAllowsAnalystSkills(t *testing.T) {
	f := newFakeYtDlp(t, false)
	e := fetchEnv(t, f, nil, nil)
	it := e.roleTask(t, "visual-analyst")
	code, body := e.fetchCall(t, it, nil)
	if code == http.StatusForbidden {
		t.Fatalf("analyst refused: %d %s", code, body)
	}
	it2 := e.roleTask(t, "scriptwriter")
	code, body = e.fetchCall(t, it2, nil)
	if code != http.StatusForbidden {
		t.Fatalf("scriptwriter: %d %s", code, body)
	}
}
