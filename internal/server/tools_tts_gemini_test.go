package server

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"openace/internal/store"
	"openace/internal/tools/stt"
	"openace/internal/tools/tts"
)

const geminiKey = "AIza_gemini_TOPSECRET_77"

// fakeGemTTS is a Gemini stand-in answering with one second and a half of
// silence, recording what it was asked.
type fakeGemTTS struct {
	*httptest.Server
	mu     sync.Mutex
	keys   []string
	bodies []string
	status int
	body   string
	delay  time.Duration
	// during, when set, runs while a request is being answered.
	during func()
}

func newFakeGemTTS(t *testing.T) *fakeGemTTS {
	t.Helper()
	f := &fakeGemTTS{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.keys = append(f.keys, r.Header.Get("x-goog-api-key"))
		f.bodies = append(f.bodies, r.URL.Path+" "+string(b))
		status, body, delay, during := f.status, f.body, f.delay, f.during
		f.mu.Unlock()
		if during != nil {
			during()
		}
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		if status != 0 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
			return
		}
		pcm := make([]byte, 24000*2*3/2) // 1.5 s, 24 kHz, 16-bit mono
		_, _ = w.Write([]byte(`{"steps":[{"content":[{"type":"audio","mime_type":"audio/l16;rate=24000","data":"` +
			base64.StdEncoding.EncodeToString(pcm) + `"}]}]}`))
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeGemTTS) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.bodies)
}

func (f *fakeGemTTS) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.bodies) == 0 {
		return ""
	}
	return f.bodies[len(f.bodies)-1]
}

// narrScribe answers speech-to-text with the given JSON (or a status), and
// records what it got.
type narrScribe struct {
	*httptest.Server
	mu     sync.Mutex
	calls  int
	lang   string
	file   int
	status int
	body   string
	delay  time.Duration
}

func newNarrScribe(t *testing.T, words string) *narrScribe {
	t.Helper()
	f := &narrScribe{body: words}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ParseMultipartForm(8<<20) != nil {
			http.Error(w, "bad", 400)
			return
		}
		f.mu.Lock()
		f.calls++
		f.lang = r.FormValue("language_code")
		if fh, _, err := r.FormFile("file"); err == nil {
			b, _ := io.ReadAll(fh)
			f.file = len(b)
		}
		status, body, delay := f.status, f.body, f.delay
		f.mu.Unlock()
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		if status != 0 {
			w.WriteHeader(status)
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(f.Close)
	return f
}

const scribeWords = `{"language_code":"ind","words":[
{"text":"Halo","start":0.0,"end":0.3,"type":"word"},{"text":"semua","start":0.3,"end":0.7,"type":"word"},
{"text":"selamat","start":0.9,"end":1.2,"type":"word"},{"text":"datang","start":1.2,"end":1.5,"type":"word"},
{"text":"Ini","start":1.6,"end":1.8,"type":"word"},{"text":"baris","start":1.8,"end":2.0,"type":"word"},
{"text":"dua","start":2.0,"end":2.4,"type":"word"}]}`

const narrJSON = `{"style":"hangat","lines":[{"text":"Halo semua <short pause> selamat datang","style":"ramah"},{"text":"Ini baris dua","style":""}]}`

type gemEnv struct {
	*prodEnv
	gem             *fakeGemTTS
	el              *fakeEleven
	sc              *narrScribe
	tid, sid, token string
	dir             string
}

func newGemEnv(t *testing.T, keys bool) *gemEnv {
	t.Helper()
	g := &gemEnv{gem: newFakeGemTTS(t), el: newFakeEleven(t), sc: newNarrScribe(t, scribeWords)}
	g.prodEnv = ttsEnv(t, map[string]string{"": sleepScript}, g.el, true, func(c *Config) {
		c.GeminiBaseURL = g.gem.URL
		c.STT = &stt.Client{BaseURL: g.sc.URL}
	})
	if keys {
		g.putElevenKey(t)
		g.putGeminiKey(t)
	}
	g.tid, g.sid, g.token, g.dir = g.runningTask(t)
	return g
}

func (e *prodEnv) putGeminiKey(t *testing.T) {
	t.Helper()
	if code, b := e.do(t, "PUT", "/api/credentials/gemini", map[string]string{"value": geminiKey}); code != 204 {
		t.Fatalf("put gemini key: %d %s", code, b)
	}
}

func (g *gemEnv) tts(t *testing.T, kv ...string) (int, string) {
	t.Helper()
	return g.agentCall(t, "tts", ttsBody(g.tid, g.sid, g.token, kv...))
}

func TestTTSGeminiWritesWAVAndAlignment(t *testing.T) {
	g := newGemEnv(t, true)
	writeProdFile(t, g.dir, "script/narration.json", narrJSON)
	code, out := g.tts(t, "in", "script/narration.json", "out", "audio/narration.wav", "alignment", "audio/alignment.json", "voice", "gemini:Kore")
	if code != 200 {
		t.Fatalf("tts: %d %s", code, out)
	}
	var r struct {
		Out, Alignment string
		Seconds        float64
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	if r.Out != "audio/narration.wav" || r.Alignment != "audio/alignment.json" || r.Seconds != 1.5 {
		t.Fatalf("response %s", out)
	}
	wav, err := os.ReadFile(filepath.Join(g.dir, "audio/narration.wav"))
	if err != nil {
		t.Fatal(err)
	}
	if d, err := tts.WAVDuration(wav); err != nil || d != 1.5 {
		t.Fatalf("wav duration %v %v", d, err)
	}
	raw, err := os.ReadFile(filepath.Join(g.dir, "audio/alignment.json"))
	if err != nil {
		t.Fatal(err)
	}
	var al struct {
		Words []struct {
			Text       string
			Start, End float64
		} `json:"words"`
		Characters struct {
			Source string `json:"source"`
			Words  []struct {
				Text       string
				Start, End float64
			} `json:"words"`
		} `json:"characters"`
	}
	if err := json.Unmarshal(raw, &al); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	want := strings.Fields("Halo semua selamat datang Ini baris dua")
	if len(al.Words) != len(want) || al.Characters.Source != "scribe" || len(al.Characters.Words) != 7 {
		t.Fatalf("alignment %s", raw)
	}
	prev := 0.0
	for i, w := range al.Words {
		if w.Text != want[i] || w.Start < prev || w.End < w.Start || w.End > 1.5 {
			t.Fatalf("word %d %+v (prev %v) in %s", i, w, prev, raw)
		}
		prev = w.End
	}
	// The request carries the Gemini key, the voice, and the styles.
	req := g.gem.last()
	if g.gem.keys[0] != geminiKey || !strings.Contains(req, `"voice":"Kore"`) || !strings.Contains(req, "hangat; ramah") ||
		!strings.Contains(req, "gemini-3.8-flash-tts") || !strings.Contains(req, "short pause") {
		t.Fatalf("gemini got %s", req)
	}
	if g.sc.calls != 1 || g.sc.lang != "id" || g.sc.file == 0 {
		t.Fatalf("scribe calls %d lang %q file %d", g.sc.calls, g.sc.lang, g.sc.file)
	}
	arts, err := g.st.ListArtifacts(t.Context(), g.taskProduction(t, g.tid))
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]store.Artifact{}
	for _, a := range arts {
		kinds[a.Path] = a
	}
	if a := kinds["audio/narration.wav"]; a.Kind != "audio" || a.Origin != "tool:tts" {
		t.Fatalf("audio artifact %+v", a)
	}
	if a := kinds["audio/alignment.json"]; a.Kind != "alignment" || a.Origin != "tool:tts" {
		t.Fatalf("alignment artifact %+v", a)
	}
	assertNoTemps(t, filepath.Join(g.dir, "audio"))
	// The temporary WAV for Scribe lives outside the production.
	if g.el.callCount() != 0 {
		t.Fatalf("elevenlabs tts called")
	}
}

func TestTTSGeminiModelSetting(t *testing.T) {
	g := newGemEnv(t, true)
	writeProdFile(t, g.dir, "n.txt", "Halo dunia")
	if err := g.st.PutSetting(t.Context(), "tts.gemini.model", "gemini-x-tts"); err != nil {
		t.Fatal(err)
	}
	if code, out := g.tts(t, "in", "n.txt", "out", "a/n.wav", "voice", "gemini:puck"); code != 200 {
		t.Fatalf("tts: %d %s", code, out)
	}
	if req := g.gem.last(); !strings.Contains(req, `"model":"gemini-x-tts"`) || !strings.Contains(req, `"voice":"Puck"`) {
		t.Fatalf("gemini got %s", req)
	}
}

func TestTTSOutputExtensionSwap(t *testing.T) {
	g := newGemEnv(t, true)
	writeProdFile(t, g.dir, "script/narration.json", narrJSON)
	code, out := g.tts(t, "in", "script/narration.json", "out", "audio/narration.mp3", "voice", "gemini:Kore")
	if code != 200 || !strings.Contains(out, `"out":"audio/narration.wav"`) {
		t.Fatalf("gemini: %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(g.dir, "audio/narration.wav")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(g.dir, "audio/narration.mp3")); !os.IsNotExist(err) {
		t.Fatalf("mp3 exists: %v", err)
	}
	arts, _ := g.st.ListArtifacts(t.Context(), g.taskProduction(t, g.tid))
	if len(arts) != 1 || arts[0].Path != "audio/narration.wav" {
		t.Fatalf("artifacts %+v", arts)
	}

	// The other way: ElevenLabs with .wav writes .mp3.
	writeProdFile(t, g.dir, "n.txt", "Hai dunia")
	code, out = g.tts(t, "in", "n.txt", "out", "audio/x.wav", "voice", "v1")
	if code != 200 || !strings.Contains(out, `"out":"audio/x.mp3"`) {
		t.Fatalf("elevenlabs: %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(g.dir, "audio/x.mp3")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(g.dir, "audio/x.wav")); !os.IsNotExist(err) {
		t.Fatalf("wav exists: %v", err)
	}

	// The swapped path is the one checked against --in.
	writeProdFile(t, g.dir, "same.wav", "Hai dunia")
	code, out = g.tts(t, "in", "same.wav", "out", "same.mp3", "voice", "gemini:Kore")
	if code != 400 || !strings.Contains(out, "--out must not be the same as --in") {
		t.Fatalf("same: %d %s", code, out)
	}
}

func TestTTSBadOutputExtension(t *testing.T) {
	g := newGemEnv(t, true)
	writeProdFile(t, g.dir, "n.txt", "Hai dunia")
	for _, v := range []string{"gemini:Kore", "v1"} {
		code, out := g.tts(t, "in", "n.txt", "out", "x.ogg", "voice", v)
		if code != 400 || !strings.Contains(out, "--out must end in .mp3 or .wav") {
			t.Fatalf("%s: %d %s", v, code, out)
		}
	}
	g.assertNothingWritten(t, g.tid, g.dir, "x.ogg")
	if g.gem.count() != 0 || g.el.callCount() != 0 {
		t.Fatal("provider called")
	}
}

func TestTTSGeminiNeedsBothKeys(t *testing.T) {
	g := newGemEnv(t, false)
	g.putGeminiKey(t) // only Gemini
	writeProdFile(t, g.dir, "script/narration.json", narrJSON)
	code, out := g.tts(t, "in", "script/narration.json", "out", "suara/n.wav", "voice", "gemini:Kore")
	if code != 400 || !strings.Contains(out, "the elevenlabs key is not set") {
		t.Fatalf("no elevenlabs key: %d %s", code, out)
	}
	if g.gem.count() != 0 || g.sc.calls != 0 {
		t.Fatalf("provider called: gemini %d scribe %d", g.gem.count(), g.sc.calls)
	}
	g.assertNothingWritten(t, g.tid, g.dir, "suara")

	g2 := newGemEnv(t, false)
	g2.putElevenKey(t) // only ElevenLabs
	writeProdFile(t, g2.dir, "n.txt", "Hai")
	code, out = g2.tts(t, "in", "n.txt", "out", "suara/n.wav", "voice", "gemini:Kore")
	if code != 400 || !strings.Contains(out, "the gemini key is not set") {
		t.Fatalf("no gemini key: %d %s", code, out)
	}
	g2.assertNothingWritten(t, g2.tid, g2.dir, "suara")
}

func TestTTSGeminiRefusals(t *testing.T) {
	g := newGemEnv(t, true)
	writeProdFile(t, g.dir, "bad.json", `{"style":"","lines":[{"text":"Halo <shout> dunia","style":""}]}`)
	code, out := g.tts(t, "in", "bad.json", "out", "audio/n.wav", "voice", "gemini:Kore")
	if code != 400 || !strings.Contains(out, "unknown tag") {
		t.Fatalf("tag: %d %s", code, out)
	}

	writeProdFile(t, g.dir, "p/narration.json", narrJSON)
	writeProdFile(t, g.dir, "p/narration.txt", "Halo semua selamat datang\nIni baris tiga\n")
	code, out = g.tts(t, "in", "p/narration.json", "out", "audio/n.wav", "voice", "gemini:Kore")
	if code != 400 || !strings.Contains(out, "narration.json does not match narration.txt (line 2)") {
		t.Fatalf("mismatch: %d %s", code, out)
	}
	// A matching narration.txt passes; a tag-only line does not break it.
	writeProdFile(t, g.dir, "q/narration.json", `{"style":"","lines":[{"text":"Halo semua","style":""},{"text":"<breath>","style":""},{"text":"Ini baris dua","style":""}]}`)
	writeProdFile(t, g.dir, "q/narration.txt", "Halo semua\nIni baris dua\n")
	if code, out = g.tts(t, "in", "q/narration.json", "out", "audio/q.wav", "voice", "gemini:Kore"); code != 200 {
		t.Fatalf("matching txt: %d %s", code, out)
	}

	writeProdFile(t, g.dir, "long.txt", strings.Repeat("a", 5001))
	code, out = g.tts(t, "in", "long.txt", "out", "audio/long.wav", "voice", "gemini:Kore")
	if code != 400 || !strings.Contains(out, "5,000") {
		t.Fatalf("long: %d %s", code, out)
	}
	if code, out = g.tts(t, "in", "long.txt", "out", "audio/long.wav", "voice", "gemini:Nope"); code != 400 || !strings.Contains(out, "unknown Gemini voice") {
		t.Fatalf("voice: %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(g.dir, "audio/n.wav")); !os.IsNotExist(err) {
		t.Fatalf("refused call wrote: %v", err)
	}
	if g.gem.count() != 1 { // only the matching-txt call
		t.Fatalf("gemini called %d times", g.gem.count())
	}
}

func TestTTSGeminiFailuresWriteNothing(t *testing.T) {
	g := newGemEnv(t, true)
	writeProdFile(t, g.dir, "script/narration.json", narrJSON)
	call := func() (int, string) {
		return g.tts(t, "in", "script/narration.json", "out", "suara/n.wav", "alignment", "suara/a.json", "voice", "gemini:Kore")
	}
	check := func(label string) {
		t.Helper()
		g.assertNothingWritten(t, g.tid, g.dir, "suara")
	}

	// Scribe 500.
	g.sc.mu.Lock()
	g.sc.status, g.sc.body = 500, `{"detail":{"message":"boom `+elevenKey+`"}}`
	g.sc.mu.Unlock()
	code, out := call()
	if code == 200 || strings.Contains(out, elevenKey) || strings.Contains(out, geminiKey) {
		t.Fatalf("scribe 500: %d %s", code, out)
	}
	check("scribe")

	// Gemini rejects the key.
	g.sc.mu.Lock()
	g.sc.status = 0
	g.sc.mu.Unlock()
	g.gem.mu.Lock()
	g.gem.status, g.gem.body = 403, `{"error":{"message":"bad `+geminiKey+`"}}`
	g.gem.mu.Unlock()
	code, out = call()
	if code == 200 || !strings.Contains(out, "the Gemini key was rejected") || strings.Contains(out, "ElevenLabs") || strings.Contains(out, geminiKey) {
		t.Fatalf("gemini 403: %d %s", code, out)
	}
	check("403")

	g.gem.mu.Lock()
	g.gem.status, g.gem.body = 500, `{"error":{"message":"meledak"}}`
	g.gem.mu.Unlock()
	code, out = call()
	if code == 200 || !strings.Contains(out, "Gemini: 500 meledak") || strings.Contains(out, "ElevenLabs") {
		t.Fatalf("gemini 500: %d %s", code, out)
	}
	check("500")

	// A 2xx without audio.
	g.gem.mu.Lock()
	g.gem.status, g.gem.body = 200, `{"steps":[]}`
	g.gem.mu.Unlock()
	code, out = call()
	if code == 200 || !strings.Contains(out, "Gemini did not return audio") {
		t.Fatalf("no audio: %d %s", code, out)
	}
	check("noaudio")
}

func TestTTSGeminiScribeNonFiniteWord(t *testing.T) {
	g := newGemEnv(t, true)
	g.sc.mu.Lock()
	g.sc.body = `{"words":[{"text":"Halo","start":0,"end":1e999,"type":"word"}]}`
	g.sc.mu.Unlock()
	writeProdFile(t, g.dir, "n.txt", "Halo")
	code, out := g.tts(t, "in", "n.txt", "out", "suara/n.wav", "alignment", "suara/a.json", "voice", "gemini:Kore")
	if code == 200 {
		t.Fatalf("tts: %d %s", code, out)
	}
	g.assertNothingWritten(t, g.tid, g.dir, "suara")
}

func TestTTSBareVoiceStillElevenLabs(t *testing.T) {
	g := newGemEnv(t, true)
	writeProdFile(t, g.dir, "n.txt", "Hai dunia")
	code, out := g.tts(t, "in", "n.txt", "out", "audio/n.mp3", "voice", "v1")
	if code != 200 || !strings.Contains(out, `"out":"audio/n.mp3"`) {
		t.Fatalf("tts: %d %s", code, out)
	}
	if calls, _, _ := g.el.seen(); len(calls) != 1 || calls[0] != "POST /v1/text-to-speech/v1/with-timestamps" {
		t.Fatalf("elevenlabs got %v", calls)
	}
	code, _ = g.tts(t, "in", "n.txt", "out", "audio/m.mp3", "voice", "elevenlabs:v2")
	if calls, _, _ := g.el.seen(); code != 200 || calls[1] != "POST /v1/text-to-speech/v2/with-timestamps" {
		t.Fatalf("prefixed: %d %v", code, calls)
	}
	if g.gem.count() != 0 || g.sc.calls != 0 {
		t.Fatal("gemini or scribe called")
	}
}

func TestTTSVoicesListGeminiFirst(t *testing.T) {
	g := newGemEnv(t, false)
	type voice struct {
		ID, Name, Provider string
		Labels             map[string]string
	}
	list := func() (int, struct {
		Voices     []voice
		Elevenlabs string
	}) {
		code, body := g.do(t, "GET", "/api/tts/voices", nil)
		var r struct {
			Voices     []voice
			Elevenlabs string
		}
		if err := json.Unmarshal(body, &r); err != nil {
			t.Fatalf("%v: %s", err, body)
		}
		return code, r
	}
	gemCheck := func(vs []voice) {
		t.Helper()
		if len(vs) < len(tts.GeminiVoices) {
			t.Fatalf("voices %d", len(vs))
		}
		for i, gv := range tts.GeminiVoices {
			v := vs[i]
			if v.ID != "gemini:"+gv.Name || v.Name != gv.Name || v.Provider != "gemini" || v.Labels["description"] != gv.Description {
				t.Fatalf("voice %d %+v", i, v)
			}
		}
	}

	code, r := list()
	if code != 200 || r.Elevenlabs != "nokey" || len(r.Voices) != 30 {
		t.Fatalf("nokey: %d %+v", code, r)
	}
	gemCheck(r.Voices)

	g.putElevenKey(t)
	g.el.answer(500, `{"detail":"x"}`)
	code, r = list()
	if code != 200 || r.Elevenlabs != "failed" || len(r.Voices) != 30 {
		t.Fatalf("failed: %d %+v", code, r)
	}
	g.el.answer(0, "")
	code, r = list()
	if code != 200 || r.Elevenlabs != "ok" || len(r.Voices) != 32 {
		t.Fatalf("ok: %d %+v", code, r)
	}
	gemCheck(r.Voices)
	if v := r.Voices[30]; v.ID != "v1" || v.Name != "Rani" || v.Provider != "elevenlabs" || v.Labels["accent"] != "id" {
		t.Fatalf("eleven voice %+v", v)
	}
}

func TestTTSAgentVoicesIncludeGemini(t *testing.T) {
	g := newGemEnv(t, false)
	code, out := g.agentCall(t, "tts-voices", ttsBody(g.tid, g.sid, g.token))
	var vs []struct {
		ID, Name string
		Labels   map[string]string
	}
	if code != 200 || json.Unmarshal([]byte(out), &vs) != nil || len(vs) != 30 || vs[0].ID != "gemini:Zephyr" || vs[0].Labels["description"] != "Bright" {
		t.Fatalf("nokey: %d %s", code, out)
	}
	g.putElevenKey(t)
	g.el.answer(500, `{}`)
	if code, out = g.agentCall(t, "tts-voices", ttsBody(g.tid, g.sid, g.token)); code != 200 || strings.Count(out, `"provider"`) != 30 {
		t.Fatalf("failed: %d %s", code, out)
	}
	g.el.answer(0, "")
	code, out = g.agentCall(t, "tts-voices", ttsBody(g.tid, g.sid, g.token))
	if code != 200 || json.Unmarshal([]byte(out), &vs) != nil || len(vs) != 32 || vs[30].ID != "v1" || vs[0].ID != "gemini:Zephyr" {
		t.Fatalf("ok: %d %s", code, out)
	}
}

func TestSettingsAcceptsGeminiModel(t *testing.T) {
	g := newGemEnv(t, false)
	if code, b := g.do(t, "PUT", "/api/settings", map[string]string{"tts.gemini.model": " gemini-x "}); code != 204 {
		t.Fatalf("put: %d %s", code, b)
	}
	if v, _ := g.st.GetSetting(t.Context(), "tts.gemini.model"); v != "gemini-x" {
		t.Fatalf("stored %q", v)
	}
}

func TestTTSGeminiAndScribeHaveOwnTimeouts(t *testing.T) {
	old := ttsTimeout
	ttsTimeout = 500 * time.Millisecond
	t.Cleanup(func() { ttsTimeout = old })
	args := []string{"in", "script/narration.json", "out", "suara/n.wav", "alignment", "suara/a.json", "voice", "gemini:Kore"}

	// Each call takes 60% of the limit: together more than one limit, yet
	// both succeed.
	g := newGemEnv(t, true)
	writeProdFile(t, g.dir, "script/narration.json", narrJSON)
	g.gem.delay, g.sc.delay = 300*time.Millisecond, 300*time.Millisecond
	if code, out := g.tts(t, args...); code != 200 {
		t.Fatalf("slow but in time: %d %s", code, out)
	}

	// Gemini past its limit.
	g = newGemEnv(t, true)
	writeProdFile(t, g.dir, "script/narration.json", narrJSON)
	g.gem.delay = 2 * time.Second
	code, out := g.tts(t, args...)
	if code == 200 || !strings.Contains(out, errToolTimeout.Error()) || g.sc.calls != 0 {
		t.Fatalf("gemini timeout: %d %s (scribe %d)", code, out, g.sc.calls)
	}
	g.assertNothingWritten(t, g.tid, g.dir, "suara")

	// Scribe past its limit.
	g = newGemEnv(t, true)
	writeProdFile(t, g.dir, "script/narration.json", narrJSON)
	g.sc.delay = 2 * time.Second
	code, out = g.tts(t, args...)
	if code == 200 || !strings.Contains(out, errToolTimeout.Error()) {
		t.Fatalf("scribe timeout: %d %s", code, out)
	}
	g.assertNothingWritten(t, g.tid, g.dir, "suara")
}

// A WAV with an empty data chunk is not audio: nothing is timed or written.
func TestTTSGeminiEmptyWAVRefused(t *testing.T) {
	g := newGemEnv(t, true)
	hdr := make([]byte, 44)
	copy(hdr, "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:], 36)
	copy(hdr[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(hdr[16:], 16)
	binary.LittleEndian.PutUint16(hdr[20:], 1)
	binary.LittleEndian.PutUint16(hdr[22:], 1)
	binary.LittleEndian.PutUint32(hdr[24:], 24000)
	binary.LittleEndian.PutUint32(hdr[28:], 48000)
	binary.LittleEndian.PutUint16(hdr[32:], 2)
	binary.LittleEndian.PutUint16(hdr[34:], 16)
	copy(hdr[36:], "data")
	g.gem.mu.Lock()
	g.gem.status = 200
	g.gem.body = `{"steps":[{"content":[{"type":"audio","data":"` + base64.StdEncoding.EncodeToString(hdr) + `"}]}]}`
	g.gem.mu.Unlock()
	writeProdFile(t, g.dir, "n.txt", "Halo")
	code, out := g.tts(t, "in", "n.txt", "out", "suara/n.wav", "alignment", "suara/a.json", "voice", "gemini:Kore")
	if code == 200 || !strings.Contains(out, "Gemini returned invalid audio") {
		t.Fatalf("tts: %d %s", code, out)
	}
	if g.sc.calls != 0 {
		t.Fatal("scribe called for empty audio")
	}
	g.assertNothingWritten(t, g.tid, g.dir, "suara")
}

// A task stopped while Gemini was speaking does not spend a Scribe call.
func TestTTSGeminiStoppedBeforeScribe(t *testing.T) {
	old := stopGrace
	stopGrace = time.Hour
	t.Cleanup(func() { stopGrace = old })
	g := newGemEnv(t, true)
	writeProdFile(t, g.dir, "n.txt", "Halo semua")
	g.gem.mu.Lock()
	g.gem.during = func() {
		if code, body := g.do(t, "POST", "/api/tasks/"+g.tid+"/stop", nil); code != http.StatusNoContent {
			t.Errorf("stop: %d %s", code, body)
		}
	}
	g.gem.mu.Unlock()
	code, out := g.tts(t, "in", "n.txt", "out", "suara/n.wav", "alignment", "suara/a.json", "voice", "gemini:Kore")
	if code != http.StatusConflict {
		t.Fatalf("%d %s, want 409", code, out)
	}
	g.sc.mu.Lock()
	calls := g.sc.calls
	g.sc.mu.Unlock()
	if calls != 0 {
		t.Fatalf("scribe called %d times", calls)
	}
	g.assertNothingWritten(t, g.tid, g.dir, "suara")
}

func TestContentLang(t *testing.T) {
	for _, tc := range []struct {
		p    store.Production
		want string
	}{
		{store.Production{PersonaID: "p", Language: "en"}, ""},
		{store.Production{PersonaID: "p"}, ""},
		{store.Production{Language: "en"}, "en"},
		{store.Production{Language: " pt-BR "}, "pt-BR"},
		{store.Production{}, "id"},
	} {
		if got := contentLang(tc.p); got != tc.want {
			t.Errorf("contentLang(%+v) = %q, want %q", tc.p, got, tc.want)
		}
	}
}
