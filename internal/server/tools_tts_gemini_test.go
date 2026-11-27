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

const narrJSON = `{"style":"hangat","lines":[{"text":"Halo semua <short pause> selamat datang","style":"ramah"},{"text":"Ini baris dua","style":""}]}`

type gemEnv struct {
	*prodEnv
	gem             *fakeGemTTS
	sc              *fakeSTT
	tid, sid, token string
	dir             string
}

func newGemEnv(t *testing.T, keys bool) *gemEnv {
	t.Helper()
	g := &gemEnv{gem: newFakeGemTTS(t), sc: newFakeSTT(t, narrWords)}
	g.prodEnv = ttsEnv(t, map[string]string{"": sleepScript}, true, func(c *Config) {
		c.GeminiBaseURL = g.gem.URL
		c.STT = &stt.Client{BaseURL: g.sc.URL}
	})
	if keys {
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
	if len(al.Words) != len(want) || al.Characters.Source != "gemini" || len(al.Characters.Words) != 7 {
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
	if g.sc.calls != 1 || g.sc.lang != "id-ID" || len(g.sc.file) == 0 || g.sc.mime != "audio/wav" || g.sc.keys[0] != geminiKey {
		t.Fatalf("transcription calls %d lang %q file %d mime %q", g.sc.calls, g.sc.lang, len(g.sc.file), g.sc.mime)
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
	// The temporary WAV for the transcription lives outside the production.
	assertNoTemps(t, filepath.Join(g.dir, "audio"))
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
	for _, v := range []string{"gemini:Kore"} {
		code, out := g.tts(t, "in", "n.txt", "out", "x.ogg", "voice", v)
		if code != 400 || !strings.Contains(out, "--out must end in .mp3 or .wav") {
			t.Fatalf("%s: %d %s", v, code, out)
		}
	}
	g.assertNothingWritten(t, g.tid, g.dir, "x.ogg")
	if g.gem.count() != 0 || g.sc.callCount() != 0 {
		t.Fatal("provider called")
	}
}

func TestTTSGeminiNeedsGeminiKey(t *testing.T) {
	g := newGemEnv(t, false)
	writeProdFile(t, g.dir, "script/narration.json", narrJSON)
	code, out := g.tts(t, "in", "script/narration.json", "out", "suara/n.wav", "alignment", "suara/a.json", "voice", "gemini:Kore")
	if code != 400 || !strings.Contains(out, "the gemini key is not set") {
		t.Fatalf("no gemini key: %d %s", code, out)
	}
	if g.gem.count() != 0 || g.sc.callCount() != 0 {
		t.Fatalf("provider called: gemini %d transcription %d", g.gem.count(), g.sc.callCount())
	}
	g.assertNothingWritten(t, g.tid, g.dir, "suara")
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

	// The transcription answers 500.
	g.sc.mu.Lock()
	g.sc.status, g.sc.body = 500, `{"error":{"message":"boom `+geminiKey+`"}}`
	g.sc.mu.Unlock()
	code, out := call()
	if code == 200 || !strings.Contains(out, "transcription failed: 500 boom ***") || strings.Contains(out, geminiKey) {
		t.Fatalf("transcription 500: %d %s", code, out)
	}
	check("transcription")

	// Gemini rejects the key.
	g.sc.mu.Lock()
	g.sc.status = 0
	g.sc.mu.Unlock()
	g.gem.mu.Lock()
	g.gem.status, g.gem.body = 403, `{"error":{"message":"bad `+geminiKey+`"}}`
	g.gem.mu.Unlock()
	code, out = call()
	if code == 200 || !strings.Contains(out, "the Gemini key was rejected") || strings.Contains(out, geminiKey) {
		t.Fatalf("gemini 403: %d %s", code, out)
	}
	check("403")
	// The refused key rests until it is replaced; replacing it clears that.
	code, out = call()
	if code == 200 || !strings.Contains(out, "the gemini key was refused; replace it") {
		t.Fatalf("refused key resting: %d %s", code, out)
	}
	g.putGeminiKey(t)

	g.gem.mu.Lock()
	g.gem.status, g.gem.body = 500, `{"error":{"message":"meledak"}}`
	g.gem.mu.Unlock()
	code, out = call()
	if code == 200 || !strings.Contains(out, "Gemini: 500 meledak") {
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

func TestTTSGeminiTranscriptionNonFiniteWord(t *testing.T) {
	g := newGemEnv(t, true)
	g.sc.mu.Lock()
	g.sc.body = `{"status":"completed","steps":[{"type":"model_output","content":[{"type":"text","text":"Halo","annotations":[{"type":"word_info","text":"Halo","start_offset":"0s","end_offset":"1e999s"}]}]}]}`
	g.sc.mu.Unlock()
	writeProdFile(t, g.dir, "n.txt", "Halo")
	code, out := g.tts(t, "in", "n.txt", "out", "suara/n.wav", "alignment", "suara/a.json", "voice", "gemini:Kore")
	if code == 200 {
		t.Fatalf("tts: %d %s", code, out)
	}
	g.assertNothingWritten(t, g.tid, g.dir, "suara")
}

func TestTTSRefusesElevenLabsVoice(t *testing.T) {
	const msg = "ElevenLabs voices are no longer supported; pick a Gemini voice"
	g := newGemEnv(t, true)
	writeProdFile(t, g.dir, "n.txt", "Hai dunia")
	for _, v := range []string{"v1", "elevenlabs:v2"} {
		code, out := g.tts(t, "in", "n.txt", "out", "suara/n.mp3", "alignment", "suara/a.json", "voice", v)
		if code != 400 || !strings.Contains(out, msg) {
			t.Fatalf("%s: %d %s", v, code, out)
		}
	}
	// An old default voice is refused the same way.
	if err := g.st.PutSetting(t.Context(), "tts.voice", "abc123"); err != nil {
		t.Fatal(err)
	}
	if code, out := g.tts(t, "in", "n.txt", "out", "suara/n.wav"); code != 400 || !strings.Contains(out, msg) {
		t.Fatalf("default: %d %s", code, out)
	}
	if g.gem.count() != 0 || g.sc.callCount() != 0 {
		t.Fatal("provider called")
	}
	g.assertNothingWritten(t, g.tid, g.dir, "suara")
}

func TestTTSVoicesGeminiOnly(t *testing.T) {
	g := newGemEnv(t, true)
	code, body := g.do(t, "GET", "/api/tts/voices", nil)
	var r struct {
		Voices []struct {
			ID, Name, Provider string
			Labels             map[string]string
		}
	}
	if code != 200 || json.Unmarshal(body, &r) != nil || len(r.Voices) != len(tts.GeminiVoices) || strings.Contains(string(body), "elevenlabs") {
		t.Fatalf("voices: %d %s", code, body)
	}
	for i, gv := range tts.GeminiVoices {
		v := r.Voices[i]
		if v.ID != "gemini:"+gv.Name || v.Name != gv.Name || v.Provider != "gemini" || v.Labels["description"] != gv.Description {
			t.Fatalf("voice %d %+v", i, v)
		}
	}
	// The agent gets the same list.
	code, out := g.agentCall(t, "tts-voices", ttsBody(g.tid, g.sid, g.token))
	var vs []struct {
		ID, Name string
		Labels   map[string]string
	}
	if code != 200 || json.Unmarshal([]byte(out), &vs) != nil || len(vs) != 30 || vs[0].ID != "gemini:Zephyr" || vs[0].Labels["description"] != "Bright" {
		t.Fatalf("agent voices: %d %s", code, out)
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

func TestTTSGeminiAndTranscriptionHaveOwnTimeouts(t *testing.T) {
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
	if code == 200 || !strings.Contains(out, errToolTimeout.Error()) || g.sc.callCount() != 0 {
		t.Fatalf("gemini timeout: %d %s (transcription %d)", code, out, g.sc.callCount())
	}
	g.assertNothingWritten(t, g.tid, g.dir, "suara")

	// The transcription past its limit.
	g = newGemEnv(t, true)
	writeProdFile(t, g.dir, "script/narration.json", narrJSON)
	g.sc.delay = 2 * time.Second
	code, out = g.tts(t, args...)
	if code == 200 || !strings.Contains(out, errToolTimeout.Error()) {
		t.Fatalf("transcription timeout: %d %s", code, out)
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
	if g.sc.callCount() != 0 {
		t.Fatal("transcription called for empty audio")
	}
	g.assertNothingWritten(t, g.tid, g.dir, "suara")
}

// A task stopped while Gemini was speaking does not spend a transcription.
func TestTTSGeminiStoppedBeforeTranscription(t *testing.T) {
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
	if calls := g.sc.callCount(); calls != 0 {
		t.Fatalf("transcription called %d times", calls)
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

// pcmWAV is a 16-bit mono PCM WAV of n bytes of samples at rate.
func pcmWAV(rate uint32, n int) []byte {
	b := make([]byte, 44+n)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+n))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], rate)
	binary.LittleEndian.PutUint32(b[28:], rate*2)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(n))
	return b
}

// A narration WAV too large to send for timings is sent at half its sample
// rate; the narration written is the original.
func TestTTSGeminiLargeWAVIsHalved(t *testing.T) {
	g := newGemEnv(t, true)
	big := pcmWAV(24000, stt.MaxInlineAudio+400)
	g.gem.mu.Lock()
	g.gem.status = 200
	g.gem.body = `{"steps":[{"content":[{"type":"audio","data":"` + base64.StdEncoding.EncodeToString(big) + `"}]}]}`
	g.gem.mu.Unlock()
	writeProdFile(t, g.dir, "script/narration.json", narrJSON)
	code, out := g.tts(t, "in", "script/narration.json", "out", "audio/n.wav", "alignment", "audio/a.json", "voice", "gemini:Kore")
	if code != 200 {
		t.Fatalf("tts: %d %s", code, out)
	}
	sent := []byte(g.sc.file)
	if len(sent) > stt.MaxInlineAudio || len(sent) < 44 || binary.LittleEndian.Uint32(sent[24:]) != 12000 {
		t.Fatalf("sent %d bytes", len(sent))
	}
	if fi, err := os.Stat(filepath.Join(g.dir, "audio/n.wav")); err != nil || fi.Size() != int64(len(big)) {
		t.Fatalf("narration on disk: %v %v", fi, err)
	}
}
