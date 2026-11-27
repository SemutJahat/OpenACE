package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openace/internal/store"
	"openace/internal/tools/fetch"
)

// transcribeEnv is a production env with key storage, ff as ffmpeg (nil:
// none) and sc as Gemini Transcribe (nil: one that fails the test when called).
func transcribeEnv(t *testing.T, ff *fakeFF, sc *fakeSTT) *prodEnv {
	t.Helper()
	return fetchEnv(t, nil, sc, func(c *Config) {
		if ff != nil {
			c.Fetch = ff.tools(t)
		}
	})
}

type transcribeResp struct {
	Dir      string   `json:"dir"`
	Language string   `json:"language"`
	Files    []string `json:"files"`
}

func (e *prodEnv) transcribe(t *testing.T, it imageTask, file, lang string) (int, string) {
	t.Helper()
	return e.agentCall(t, "transcribe", it.body(map[string]any{"file": file, "lang": lang}))
}

// noTranscripts fails when a transcript file or temp folder exists under dir.
func noTranscripts(t *testing.T, dir string) {
	t.Helper()
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && (strings.HasPrefix(d.Name(), "transcript.") || strings.HasPrefix(d.Name(), ".transcribe-")) {
			t.Fatalf("left: %s", p)
		}
		return nil
	})
}

func TestTranscribeWritesTranscript(t *testing.T) {
	ff := newFakeFF(t)
	sc := newFakeSTT(t, fetchWords)
	e := transcribeEnv(t, ff, sc)
	e.putGeminiKey(t)
	it := e.sourceTask(t)
	writeProdFileBytes(t, it.dir, "source/lokal-x/video.mp4", mp4Bytes())

	code, body := e.transcribe(t, it, "source/lokal-x/video.mp4", "")
	if code != http.StatusOK {
		t.Fatalf("transcribe: %d %s", code, body)
	}
	r := decode[transcribeResp](t, []byte(body))
	if r.Dir != "source/lokal-x" || r.Language != "" ||
		strings.Join(r.Files, ",") != "source/lokal-x/transcript.json,source/lokal-x/transcript.txt" {
		t.Fatalf("response %s", body)
	}
	dir := filepath.Join(it.dir, "source", "lokal-x")
	var tr struct {
		Source, Language string
		Segments         []fetch.Segment
	}
	b, _ := os.ReadFile(filepath.Join(dir, "transcript.json"))
	if json.Unmarshal(b, &tr) != nil || tr.Source != "stt" || tr.Language != "" || len(tr.Segments) != 2 ||
		tr.Segments[0] != (fetch.Segment{Start: 0, End: 1, Text: "Halo semua"}) {
		t.Fatalf("transcript.json %s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "transcript.txt")); string(b) != "[0:00] Halo semua\n[0:02] lagi\n" {
		t.Fatalf("transcript.txt %q", b)
	}
	// Only the transcript is added beside the video: the audio was temporary.
	ents, _ := os.ReadDir(dir)
	if len(ents) != 3 {
		t.Fatalf("folder holds %v", ents)
	}
	noTempIn(t, it.dir)
	// No --lang: the model detects the language; the production's is not sent.
	if sc.file != "fake-mp3" || sc.model != "gemini-3.5-transcribe" || sc.lang != "" {
		t.Fatalf("transcription got file %q model %q lang %q", sc.file, sc.model, sc.lang)
	}
	if keys := sc.sentKeys(); len(keys) != 1 || keys[0] != geminiKey {
		t.Fatalf("keys %v", keys)
	}
	args := strings.Fields(strings.TrimSpace(ff.read("args")))
	abs, _ := filepath.EvalSymlinks(filepath.Join(dir, "video.mp4"))
	if len(args) != 13 || strings.Join(args[:12], " ") != "-nostdin -hide_banner -y -i "+abs+" -vn -ac 1 -ar 44100 -b:a 128k" ||
		filepath.Base(args[12]) != "audio.mp3" {
		t.Fatalf("ffmpeg args %q", args)
	}
	if strings.Contains(ff.read("env"), geminiKey) || strings.Contains(ff.read("env"), "OPENACE_") || strings.Contains(body, geminiKey) {
		t.Fatal("key or OPENACE_ env leaked")
	}
	for _, rel := range r.Files {
		a, ok := e.artifact(t, it.pid, rel)
		if !ok || a.Origin != "tool:transcribe" || a.Kind != "transcript" || a.Source.URL != "" {
			t.Fatalf("artifact %s: %+v %v", rel, a, ok)
		}
	}

	// An MP3 goes to Gemini Transcribe as it is, without ffmpeg; --lang is
	// sent and recorded.
	writeProdFileBytes(t, it.dir, "narasi.mp3", mp3Bytes())
	code, body = e.transcribe(t, it, "narasi.mp3", "en")
	if code != http.StatusOK {
		t.Fatalf("mp3: %d %s", code, body)
	}
	r = decode[transcribeResp](t, []byte(body))
	if r.Dir != "." || r.Language != "en" || strings.Join(r.Files, ",") != "transcript.json,transcript.txt" {
		t.Fatalf("mp3 response %s", body)
	}
	if sc.file != string(mp3Bytes()) || sc.lang != "en-US" {
		t.Fatalf("mp3 transcription got %q %q", sc.file, sc.lang)
	}
	if n := strings.Count(ff.read("args"), "\n"); n != 1 {
		t.Fatalf("ffmpeg ran %d times", n)
	}

	// Again: the transcript is replaced and its artifact bumped.
	code, body = e.transcribe(t, it, "source/lokal-x/video.mp4", "")
	if code != http.StatusOK {
		t.Fatalf("again: %d %s", code, body)
	}
	if a, _ := e.artifact(t, it.pid, "source/lokal-x/transcript.json"); a.Version != 2 {
		t.Fatalf("again %+v", a)
	}
}

// noTempIn fails when a .transcribe-* folder is left anywhere under dir.
func noTempIn(t *testing.T, dir string) {
	t.Helper()
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(d.Name(), ".transcribe-") {
			t.Fatalf("temp left: %s", p)
		}
		return nil
	})
}

func TestTranscribeRejectsOutsidePath(t *testing.T) {
	ff := newFakeFF(t)
	e := transcribeEnv(t, ff, nil)
	e.putGeminiKey(t)
	it := e.sourceTask(t)
	outside := t.TempDir()
	writeProdFileBytes(t, outside, "x.mp4", mp4Bytes())
	writeProdFileBytes(t, it.dir, "source/ok.mp4", mp4Bytes())
	writeProdFile(t, it.dir, "notes.txt", "x")
	os.MkdirAll(filepath.Join(it.dir, "source", "d.mp4"), 0o755)
	if err := os.Symlink(filepath.Join(outside, "x.mp4"), filepath.Join(it.dir, "source", "link.mp4")); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{
		"../../x.mp4", filepath.Join(outside, "x.mp4"), filepath.Join(it.dir, "source", "ok.mp4"), "/etc/x.mp4",
		"source/../../x.mp4", "", "notes.txt", "missing.mp4", "source/d.mp4", "source/link.mp4", "source/ok.mp4.txt",
	} {
		code, body := e.transcribe(t, it, f, "")
		if code != http.StatusBadRequest {
			t.Fatalf("%q: %d %s", f, code, body)
		}
	}
	if ff.read("args") != "" {
		t.Fatal("ffmpeg ran")
	}
	noTranscripts(t, it.dir)
	noTranscripts(t, outside)
	noTranscripts(t, filepath.Dir(it.dir))
	if a, ok := e.artifact(t, it.pid, "source/transcript.json"); ok {
		t.Fatalf("artifact %+v", a)
	}
}

func TestTranscribeInheritsSource(t *testing.T) {
	ff := newFakeFF(t)
	e := transcribeEnv(t, ff, newFakeSTT(t, fetchWords))
	e.putGeminiKey(t)
	it := e.sourceTask(t)
	writeProdFileBytes(t, it.dir, "source/youtube-abc/video.mp4", mp4Bytes())
	src := store.ArtifactSource{URL: fetchURL, Creator: "Barista", FetchedAt: "2026-11-21T00:00:00Z"}
	if _, err := e.st.PutArtifact(context.Background(), store.Artifact{ProductionID: it.pid, TaskID: it.id,
		Path: "source/youtube-abc/video.mp4", Kind: "video", Origin: "fetch:youtube", Source: src}); err != nil {
		t.Fatal(err)
	}
	code, body := e.transcribe(t, it, "source/youtube-abc/video.mp4", "")
	if code != http.StatusOK {
		t.Fatalf("transcribe: %d %s", code, body)
	}
	for _, rel := range []string{"source/youtube-abc/transcript.json", "source/youtube-abc/transcript.txt"} {
		a, ok := e.artifact(t, it.pid, rel)
		if !ok || a.Origin != "tool:transcribe" || a.Source != src {
			t.Fatalf("artifact %s: %+v", rel, a)
		}
	}
}

func TestTranscribeNeedsFFmpeg(t *testing.T) {
	const msg = "ffmpeg is needed to transcribe audio; install ffmpeg or set up Remotion"
	for _, withTools := range []bool{false, true} {
		e := fetchEnv(t, nil, nil, func(c *Config) {
			if withTools {
				c.Fetch = (*fakeFF)(nil).tools(t) // tools, but no ffmpeg anywhere
			}
		})
		e.putGeminiKey(t)
		it := e.sourceTask(t)
		writeProdFileBytes(t, it.dir, "source/v.mp4", mp4Bytes())
		code, body := e.transcribe(t, it, "source/v.mp4", "")
		if code != http.StatusBadRequest || !strings.Contains(body, msg) {
			t.Fatalf("tools %v: %d %s", withTools, code, body)
		}
		noTranscripts(t, it.dir)
	}
}

func TestTranscribeRequiresSkill(t *testing.T) {
	ff := newFakeFF(t)
	e := transcribeEnv(t, ff, nil)
	e.putGeminiKey(t)
	it := e.roleTask(t, "scriptwriter")
	writeProdFileBytes(t, it.dir, "source/v.mp4", mp4Bytes())
	code, body := e.transcribe(t, it, "source/v.mp4", "")
	if code != http.StatusForbidden || !strings.Contains(body, "this role may not use transcribe") {
		t.Fatalf("transcribe: %d %s", code, body)
	}
	if ff.read("args") != "" {
		t.Fatal("ffmpeg ran")
	}
	noTranscripts(t, it.dir)
}

// TestTranscribeLargeAudioIsCompacted: an MP3 too large to send inline is
// shrunk by ffmpeg first; the file itself is untouched.
func TestTranscribeLargeAudioIsCompacted(t *testing.T) {
	ff := newFakeFF(t)
	sc := newFakeSTT(t, fetchWords)
	e := transcribeEnv(t, ff, sc)
	e.putGeminiKey(t)
	it := e.sourceTask(t)
	big := make([]byte, 15000000)
	writeProdFileBytes(t, it.dir, "panjang.mp3", big)
	if code, body := e.transcribe(t, it, "panjang.mp3", ""); code != http.StatusOK {
		t.Fatalf("transcribe: %d %s", code, body)
	}
	if sc.file != "fake-mp3" {
		t.Fatalf("sent %d bytes, want the compacted copy", len(sc.file))
	}
	if args := ff.read("args"); !strings.Contains(args, "-ac 1 -ar 16000 -b:a 32k") {
		t.Fatalf("ffmpeg args %q", args)
	}
	if fi, err := os.Stat(filepath.Join(it.dir, "panjang.mp3")); err != nil || fi.Size() != 15000000 {
		t.Fatalf("mp3 %v %v", fi, err)
	}
	// The temp folder holding the compacted copy is gone.
	filepath.WalkDir(it.dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(d.Name(), ".transcribe-") {
			t.Fatalf("left: %s", p)
		}
		return nil
	})
}

func TestTranscribeNoKey(t *testing.T) {
	ff := newFakeFF(t)
	e := transcribeEnv(t, ff, nil)
	it := e.sourceTask(t)
	writeProdFileBytes(t, it.dir, "source/v.mp4", mp4Bytes())
	code, body := e.transcribe(t, it, "source/v.mp4", "")
	if code != http.StatusBadRequest || !strings.Contains(body, "the Gemini key is not set for transcription") {
		t.Fatalf("transcribe: %d %s", code, body)
	}
	if ff.read("args") != "" {
		t.Fatal("ffmpeg ran")
	}
	noTranscripts(t, it.dir)
}

func TestTranscribeLimitsAndFailures(t *testing.T) {
	ff := newFakeFF(t)
	e := transcribeEnv(t, ff, nil)
	e.putGeminiKey(t)
	it := e.sourceTask(t)
	writeProdFileBytes(t, it.dir, "source/v.mp4", mp4Bytes())

	ff.set(t, "duration", "1200.5\n")
	code, body := e.transcribe(t, it, "source/v.mp4", "")
	if code != http.StatusBadRequest || !strings.Contains(body, "the video is longer than 20 minutes") {
		t.Fatalf("long: %d %s", code, body)
	}
	if ff.read("args") != "" {
		t.Fatal("ffmpeg ran for a long video")
	}

	ff.set(t, "duration", "30\n")
	ff.set(t, "fail", "")
	code, body = e.transcribe(t, it, "source/v.mp4", "")
	if code != http.StatusBadGateway || !strings.Contains(body, "ffmpeg failed: boom: Invalid data found when processing input") {
		t.Fatalf("ffmpeg failure: %d %s", code, body)
	}
	if code, body := e.transcribe(t, it, "source/v.mp4", "-x"); code != http.StatusBadRequest {
		t.Fatalf("bad lang: %d %s", code, body)
	}
	noTranscripts(t, it.dir)
}

// TestTranscribeUnknownDuration: a file whose duration ffprobe cannot read
// (a MediaRecorder WebM) has its audio extracted first, and the limit is
// held to the MP3's duration.
func TestTranscribeUnknownDuration(t *testing.T) {
	ff := newFakeFF(t)
	sc := newFakeSTT(t, fetchWords)
	e := transcribeEnv(t, ff, sc)
	e.putGeminiKey(t)
	it := e.sourceTask(t)
	writeProdFileBytes(t, it.dir, "source/lokal-rekam/video.webm", []byte("\x1aE\xdf\xa3webm"))
	ff.set(t, "duration", "N/A\n")
	ff.set(t, "duration-mp3", "30.0\n")

	code, body := e.transcribe(t, it, "source/lokal-rekam/video.webm", "")
	if code != http.StatusOK {
		t.Fatalf("webm: %d %s", code, body)
	}
	if sc.file != "fake-mp3" {
		t.Fatalf("transcription got %q", sc.file)
	}
	// The extraction is capped just past the limit.
	if args := ff.read("args"); !strings.Contains(args, " -t 1201 ") {
		t.Fatalf("ffmpeg args %q", args)
	}
	noTempIn(t, it.dir)

	// Too long once extracted: refused, and the MP3 is gone.
	ff.set(t, "duration-mp3", "1201.0\n")
	code, body = e.transcribe(t, it, "source/lokal-rekam/video.webm", "")
	if code != http.StatusBadRequest || !strings.Contains(body, "the video is longer than 20 minutes") {
		t.Fatalf("long webm: %d %s", code, body)
	}
	if n := len(sc.sentKeys()); n != 1 {
		t.Fatalf("transcription called %d times", n)
	}
	noTempIn(t, it.dir)

	// No duration in the MP3 either: a clear failure.
	ff.set(t, "duration-mp3", "N/A\n")
	code, body = e.transcribe(t, it, "source/lokal-rekam/video.webm", "")
	if code != http.StatusBadGateway || !strings.Contains(body, "ffprobe failed: the file has no recorded duration") {
		t.Fatalf("mp3 without duration: %d %s", code, body)
	}
	noTempIn(t, it.dir)

	// A probe that fails for another reason is still an error, before ffmpeg.
	os.Remove(filepath.Join(ff.dir, "args"))
	ff.set(t, "probefail", "")
	code, body = e.transcribe(t, it, "source/lokal-rekam/video.webm", "")
	if code != http.StatusBadGateway || !strings.Contains(body, "ffprobe failed: x.mp4: Invalid data found when processing input") {
		t.Fatalf("probe failure: %d %s", code, body)
	}
	if ff.read("args") != "" {
		t.Fatal("ffmpeg ran after a failed probe")
	}
	if n := len(sc.sentKeys()); n != 1 {
		t.Fatalf("transcription called %d times", n)
	}
	noTempIn(t, it.dir)
}
