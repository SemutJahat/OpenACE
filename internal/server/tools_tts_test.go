package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"openace/internal/agent"
	"openace/internal/catalog"
	"openace/internal/secrets"
	"openace/internal/store"
)

const elevenKey = "sk_eleven_TOPSECRET_42"

// fakeEleven is an ElevenLabs stand-in that records what it was asked.
type fakeEleven struct {
	*httptest.Server
	mu    sync.Mutex
	calls []string // method + escaped path
	keys  []string
	model string
	delay time.Duration
	// status, when set, is answered with body instead of audio.
	status int
	body   string
}

func newFakeEleven(t *testing.T) *fakeEleven {
	f := &fakeEleven{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.calls = append(f.calls, r.Method+" "+r.URL.EscapedPath())
		f.keys = append(f.keys, r.Header.Get("xi-api-key"))
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		if m, ok := in["model_id"].(string); ok {
			f.model = m
		}
		delay, status, body := f.delay, f.status, f.body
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
			_, _ = w.Write([]byte(body))
			return
		}
		if r.URL.Path == "/v1/voices" {
			_, _ = w.Write([]byte(`{"voices":[{"voice_id":"v1","name":"Rani","labels":{"accent":"id"}},{"voice_id":"v2","name":"Budi"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"audio_base64":"` + base64.StdEncoding.EncodeToString([]byte("ID3-fake-mp3")) + `",
			"alignment":{"characters":["H","a","i"," ","d","u","n","i","a"],
			"character_start_times_seconds":[0,0.1,0.2,0.3,0.4,0.5,0.6,0.7,0.8],
			"character_end_times_seconds":[0.1,0.2,0.3,0.4,0.5,0.6,0.7,0.8,1.25]}}`))
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeEleven) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// seen returns copies of the calls and keys so far, and the last model.
func (f *fakeEleven) seen() (calls, keys []string, model string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...), append([]string(nil), f.keys...), f.model
}

func (f *fakeEleven) answer(status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status, f.body = status, body
}

// ttsEnv is a production env with secrets, the fake ElevenLabs, and, with
// narrating, a researcher role that has the narration-tts skill.
func ttsEnv(t *testing.T, scripts map[string]string, f *fakeEleven, narrating bool, edit func(*Config)) *prodEnv {
	t.Helper()
	return newProdEnv(t, scripts, func(c *Config) {
		b, err := secrets.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		c.Secrets = b
		c.TTSBaseURL = f.URL
		lib := catalog.NewLibrary(c.Store, nil)
		ctx := context.Background()
		if err := lib.Seed(ctx); err != nil {
			t.Fatal(err)
		}
		if narrating {
			r, err := lib.Role(ctx, "researcher")
			if err != nil {
				t.Fatal(err)
			}
			r.Skills = append(r.Skills, "narration-tts")
			if err := lib.SaveRole(ctx, r); err != nil {
				t.Fatal(err)
			}
		}
		c.Library = lib
		if edit != nil {
			edit(c)
		}
	})
}

func (e *prodEnv) putElevenKey(t *testing.T) {
	t.Helper()
	if code, b := e.do(t, "PUT", "/api/credentials/elevenlabs", map[string]string{"value": elevenKey}); code != 204 {
		t.Fatalf("put key: %d %s", code, b)
	}
}

func writeProdFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func ttsBody(tid, sid, token string, kv ...string) map[string]any {
	b := map[string]any{"session": sid, "token": token, "task": tid}
	for i := 0; i+1 < len(kv); i += 2 {
		b[kv[i]] = kv[i+1]
	}
	return b
}

func TestTTSWritesFilesAndArtifacts(t *testing.T) {
	f := newFakeEleven(t)
	e := ttsEnv(t, map[string]string{"": sleepScript}, f, true, nil)
	e.putElevenKey(t)
	tid, sid, token, dir := e.runningTask(t)
	writeProdFile(t, dir, "script/narasi.txt", "  Hai dunia\n")
	ctx := context.Background()
	if err := e.st.PutSetting(ctx, "tts.voice", "voice-default"); err != nil {
		t.Fatal(err)
	}

	code, out := e.agentCall(t, "tts", ttsBody(tid, sid, token, "in", "script/narasi.txt", "out", "audio/n.mp3", "alignment", "audio/sub/n.json"))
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
	if r.Out != "audio/n.mp3" || r.Alignment != "audio/sub/n.json" || r.Seconds != 1.25 {
		t.Fatalf("response %s", out)
	}
	if calls, keys, model := f.seen(); calls[0] != "POST /v1/text-to-speech/voice-default/with-timestamps" || keys[0] != elevenKey || model != "eleven_multilingual_v2" {
		t.Fatalf("provider got %v model %q", calls, model)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "audio/n.mp3")); err != nil || string(b) != "ID3-fake-mp3" {
		t.Fatalf("mp3 %q %v", b, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "audio/sub/n.json"))
	if err != nil {
		t.Fatal(err)
	}
	var al struct {
		Words []struct {
			Text       string
			Start, End float64
		} `json:"words"`
		Characters map[string][]any `json:"characters"`
	}
	if err := json.Unmarshal(raw, &al); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	if len(al.Words) != 2 || al.Words[0].Text != "Hai" || al.Words[1].Text != "dunia" || al.Words[1].Start != 0.4 || al.Words[1].End != 1.25 ||
		len(al.Characters["characters"]) != 9 || len(al.Characters["character_end_times_seconds"]) != 9 {
		t.Fatalf("alignment %s", raw)
	}
	// No temp files left behind.
	ents, _ := os.ReadDir(filepath.Join(dir, "audio"))
	if len(ents) != 2 {
		t.Fatalf("audio folder: %v", ents)
	}

	arts, err := e.st.ListArtifacts(ctx, e.taskProduction(t, tid))
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]store.Artifact{}
	for _, a := range arts {
		kinds[a.Path] = a
	}
	if a := kinds["audio/n.mp3"]; a.Kind != "audio" || a.Origin != "tool:tts" || a.TaskID != tid || a.Version != 1 {
		t.Fatalf("audio artifact %+v", a)
	}
	if a := kinds["audio/sub/n.json"]; a.Kind != "alignment" || a.Origin != "tool:tts" || a.Version != 1 {
		t.Fatalf("alignment artifact %+v", a)
	}

	// An explicit voice wins over the default, tts.model is used, and
	// without --alignment only the audio is written and registered.
	if err := e.st.PutSetting(ctx, "tts.model", "eleven_turbo_v2_5"); err != nil {
		t.Fatal(err)
	}
	code, out = e.agentCall(t, "tts", ttsBody(tid, sid, token, "in", "script/narasi.txt", "out", "audio/n.mp3", "voice", "v-x"))
	if code != 200 || !strings.Contains(out, `"alignment":""`) {
		t.Fatalf("tts again: %d %s", code, out)
	}
	if calls, _, model := f.seen(); calls[1] != "POST /v1/text-to-speech/v-x/with-timestamps" || model != "eleven_turbo_v2_5" {
		t.Fatalf("provider got %v model %q", calls, model)
	}
	arts, _ = e.st.ListArtifacts(ctx, e.taskProduction(t, tid))
	n := 0
	for _, a := range arts {
		if a.Path == "audio/n.mp3" {
			n = max(n, a.Version)
		}
	}
	if n != 2 || len(arts) < 2 {
		t.Fatalf("artifacts after second call: %+v", arts)
	}

	// Voices list for the agent.
	code, out = e.agentCall(t, "tts-voices", ttsBody(tid, sid, token))
	if code != 200 {
		t.Fatalf("voices: %d %s", code, out)
	}
	var vs []struct {
		ID, Name string
		Labels   map[string]string
	}
	if err := json.Unmarshal([]byte(out), &vs); err != nil || len(vs) != 2 || vs[0].ID != "v1" || vs[0].Labels["accent"] != "id" ||
		!strings.Contains(out, `"labels":{}`) {
		t.Fatalf("voices %s %v", out, err)
	}
}

func (e *prodEnv) taskProduction(t *testing.T, tid string) string {
	t.Helper()
	tk, err := e.st.GetTask(context.Background(), tid)
	if err != nil {
		t.Fatal(err)
	}
	return tk.ProductionID
}

func TestTTSRequiresNarrationSkill(t *testing.T) {
	f := newFakeEleven(t)
	e := ttsEnv(t, map[string]string{
		"research": `set -e
mkdir -p research
echo "# temuan" > research/research.md
"$OPENACE_BIN" artifact put research/research.md
"$OPENACE_BIN" report --outcome done
sleep 30`,
		"script": sleepScript,
	}, f, false, nil)
	e.putElevenKey(t)
	r := e.createProduction(t, e.namedProfile(t, "research", "claude"), e.namedProfile(t, "script", "claude"))
	st := e.waitStatus(t, r.Tasks[1]["id"].(string), "running")
	if st["roleId"] != "scriptwriter" {
		t.Fatalf("task %v", st)
	}
	sess, ok := e.mgr.Get(st["sessionId"].(string))
	if !ok {
		t.Fatal("no session")
	}
	dir := filepath.Join(realHome(t), "productions", r.Production["id"].(string))
	writeProdFile(t, dir, "script/narasi.txt", "Hai dunia")

	code, out := e.agentCall(t, "tts", ttsBody(st["id"].(string), sess.ID(), sess.Token(),
		"in", "script/narasi.txt", "out", "suara/n.mp3", "alignment", "suara/n.json", "voice", "v1"))
	if code != http.StatusForbidden || !strings.Contains(out, "peran ini tidak boleh memakai tts") {
		t.Fatalf("tts as scriptwriter: %d %s", code, out)
	}
	if f.callCount() != 0 {
		t.Fatalf("provider called %d times", f.callCount())
	}
	if _, err := os.Stat(filepath.Join(dir, "suara")); !os.IsNotExist(err) {
		t.Fatalf("output folder written: %v", err)
	}
	// Any role may list voices.
	if code, out := e.agentCall(t, "tts-voices", ttsBody(st["id"].(string), sess.ID(), sess.Token())); code != 200 {
		t.Fatalf("voices as scriptwriter: %d %s", code, out)
	}
}

func TestTTSMissingKey(t *testing.T) {
	f := newFakeEleven(t)
	e := ttsEnv(t, map[string]string{"": sleepScript}, f, true, nil)
	tid, sid, token, dir := e.runningTask(t)
	writeProdFile(t, dir, "script/narasi.txt", "Hai dunia")
	code, out := e.agentCall(t, "tts", ttsBody(tid, sid, token, "in", "script/narasi.txt", "out", "suara/n.mp3", "voice", "v1"))
	if code != http.StatusBadRequest || !strings.Contains(out, "kunci elevenlabs belum diisi di halaman Agent") {
		t.Fatalf("tts: %d %s", code, out)
	}
	code, out = e.agentCall(t, "tts-voices", ttsBody(tid, sid, token))
	if code != http.StatusBadRequest || !strings.Contains(out, "kunci elevenlabs belum diisi") {
		t.Fatalf("voices: %d %s", code, out)
	}
	if f.callCount() != 0 {
		t.Fatalf("provider called %d times", f.callCount())
	}
	if _, err := os.Stat(filepath.Join(dir, "suara")); !os.IsNotExist(err) {
		t.Fatalf("output folder written: %v", err)
	}
}

func TestTTSPathEscapeRejected(t *testing.T) {
	f := newFakeEleven(t)
	e := ttsEnv(t, map[string]string{"": sleepScript}, f, true, nil)
	e.putElevenKey(t)
	tid, sid, token, dir := e.runningTask(t)
	writeProdFile(t, dir, "script/narasi.txt", "Hai dunia")
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("rahasia"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "luar")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, kv := range map[string][]string{
		"in up":             {"in", "../../etc/passwd", "out", "suara/n.mp3"},
		"in absolute":       {"in", "/etc/passwd", "out", "suara/n.mp3"},
		"in via symlink":    {"in", "luar/secret.txt", "out", "suara/n.mp3"},
		"in folder":         {"in", "script", "out", "suara/n.mp3"},
		"in missing":        {"in", "script/nope.txt", "out", "suara/n.mp3"},
		"out up":            {"in", "script/narasi.txt", "out", "../evil.mp3"},
		"out absolute":      {"in", "script/narasi.txt", "out", filepath.Join(outside, "evil.mp3")},
		"out via symlink":   {"in", "script/narasi.txt", "out", "luar/evil.mp3"},
		"out is folder":     {"in", "script/narasi.txt", "out", "folder"},
		"align up":          {"in", "script/narasi.txt", "out", "suara/n.mp3", "alignment", "../../evil.json"},
		"align via link":    {"in", "script/narasi.txt", "out", "suara/n.mp3", "alignment", "luar/evil.json"},
		"align same output": {"in", "script/narasi.txt", "out", "suara/n.mp3", "alignment", "suara/./n.mp3"},
		"out empty":         {"in", "script/narasi.txt", "out", ""},
		"in empty":          {"in", "", "out", "suara/n.mp3"},
	} {
		kv = append(kv, "voice", "v1")
		code, out := e.agentCall(t, "tts", ttsBody(tid, sid, token, kv...))
		if code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s, want 400", name, code, out)
		}
	}
	if f.callCount() != 0 {
		t.Fatalf("provider called %d times", f.callCount())
	}
	if _, err := os.Stat(filepath.Join(dir, "suara")); !os.IsNotExist(err) {
		t.Fatalf("output folder written: %v", err)
	}
	ents, _ := os.ReadDir(outside)
	if len(ents) != 1 {
		t.Fatalf("outside folder touched: %v", ents)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "evil.mp3")); !os.IsNotExist(err) {
		t.Fatal("wrote above the production")
	}
}

func TestTTSValidatesTextAndVoice(t *testing.T) {
	f := newFakeEleven(t)
	e := ttsEnv(t, map[string]string{"": sleepScript}, f, true, nil)
	e.putElevenKey(t)
	tid, sid, token, dir := e.runningTask(t)
	writeProdFile(t, dir, "t/ok.txt", strings.Repeat("é", 5000)) // 5000 runes, 10000 bytes
	writeProdFile(t, dir, "t/long.txt", strings.Repeat("a", 5001))
	writeProdFile(t, dir, "t/blank.txt", " \n\t ")
	call := func(in, voice string) (int, string) {
		return e.agentCall(t, "tts", ttsBody(tid, sid, token, "in", in, "out", "audio/n.mp3", "voice", voice))
	}
	if code, out := call("t/long.txt", "v1"); code != 400 || !strings.Contains(out, "5.000") {
		t.Fatalf("long: %d %s", code, out)
	}
	if code, out := call("t/blank.txt", "v1"); code != 400 {
		t.Fatalf("blank: %d %s", code, out)
	}
	code, out := call("t/ok.txt", "")
	if code != 400 || !strings.Contains(out, "voice belum dipilih (isi --voice atau pilih suara default di halaman Agent)") {
		t.Fatalf("no voice: %d %s", code, out)
	}
	if f.callCount() != 0 {
		t.Fatalf("provider called %d times", f.callCount())
	}
	if code, out := call("t/ok.txt", "v1"); code != 200 {
		t.Fatalf("5000 runes: %d %s", code, out)
	}
}

func TestTTSProviderErrors(t *testing.T) {
	f := newFakeEleven(t)
	e := ttsEnv(t, map[string]string{"": sleepScript}, f, true, nil)
	e.putElevenKey(t)
	tid, sid, token, dir := e.runningTask(t)
	writeProdFile(t, dir, "script/narasi.txt", "Hai dunia")
	f.answer(http.StatusUnauthorized, `{"detail":{"message":"bad key `+elevenKey+`"}}`)
	code, out := e.agentCall(t, "tts", ttsBody(tid, sid, token, "in", "script/narasi.txt", "out", "audio/n.mp3", "voice", "v1"))
	if code != http.StatusBadGateway || !strings.Contains(out, "kunci ElevenLabs ditolak") || strings.Contains(out, elevenKey) {
		t.Fatalf("401: %d %s", code, out)
	}
	if code, out := e.agentCall(t, "tts-voices", ttsBody(tid, sid, token)); code != http.StatusBadGateway || strings.Contains(out, elevenKey) {
		t.Fatalf("voices 401: %d %s", code, out)
	}
	f.answer(http.StatusUnprocessableEntity, `{"detail":{"message":"teks aneh"}}`)
	code, out = e.agentCall(t, "tts", ttsBody(tid, sid, token, "in", "script/narasi.txt", "out", "audio/n.mp3", "voice", "v1"))
	if code != http.StatusBadGateway || !strings.Contains(out, "ElevenLabs: 422 teks aneh") {
		t.Fatalf("422: %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "audio/n.mp3")); !os.IsNotExist(err) {
		t.Fatal("mp3 written on failure")
	}
}

func TestTTSTimeout(t *testing.T) {
	old := ttsTimeout
	ttsTimeout = 100 * time.Millisecond
	t.Cleanup(func() { ttsTimeout = old })
	f := newFakeEleven(t)
	f.delay = 5 * time.Second
	e := ttsEnv(t, map[string]string{"": sleepScript}, f, true, nil)
	e.putElevenKey(t)
	tid, sid, token, dir := e.runningTask(t)
	writeProdFile(t, dir, "script/narasi.txt", "Hai dunia")
	code, out := e.agentCall(t, "tts", ttsBody(tid, sid, token, "in", "script/narasi.txt", "out", "audio/n.mp3", "voice", "v1"))
	if code != http.StatusGatewayTimeout || !strings.Contains(out, "alat kehabisan waktu") {
		t.Fatalf("timeout: %d %s", code, out)
	}
}

func TestKeyNeverInAgentEnv(t *testing.T) {
	f := newFakeEleven(t)
	envFile := filepath.Join(t.TempDir(), "env.txt")
	var mu sync.Mutex
	var launches []string
	e := ttsEnv(t, map[string]string{"": `env > "` + envFile + `"; echo mulai; sleep 30`}, f, true, func(c *Config) {
		prev := c.LaunchOverride
		c.LaunchOverride = func(p store.AgentProfile, prompt string) agent.Launch {
			l := prev(p, prompt)
			mu.Lock()
			launches = append(launches, prompt, strings.Join(l.Argv, " "), strings.Join(l.Env, "\n"))
			for path, content := range l.Files {
				launches = append(launches, path, string(content))
			}
			mu.Unlock()
			return l
		}
	})
	e.putElevenKey(t)
	tid, sid, token, dir := e.runningTask(t)
	writeProdFile(t, dir, "script/narasi.txt", "Hai dunia")
	if code, out := e.agentCall(t, "tts", ttsBody(tid, sid, token, "in", "script/narasi.txt", "out", "audio/n.mp3", "alignment", "audio/n.json", "voice", "v1")); code != 200 {
		t.Fatalf("tts: %d %s", code, out)
	}
	if _, keys, _ := f.seen(); keys[0] != elevenKey {
		t.Fatal("key not sent to the provider")
	}

	deadline := time.Now().Add(10 * time.Second)
	var env []byte
	for {
		env, _ = os.ReadFile(envFile)
		if strings.Contains(string(env), "OPENACE_TOKEN=") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("agent never wrote its env: %q", env)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if strings.Contains(string(env), elevenKey) {
		t.Fatal("key in the agent's environment")
	}
	mu.Lock()
	if len(launches) == 0 {
		t.Fatal("no launch recorded")
	}
	for _, s := range launches {
		if strings.Contains(s, elevenKey) {
			t.Fatal("key in the agent's launch (prompt, argv, env or files)")
		}
	}
	mu.Unlock()
	code, prompt := e.agentCall(t, "task", ttsBody(tid, sid, token))
	if code != 200 || strings.Contains(prompt, elevenKey) {
		t.Fatalf("task prompt: %d", code)
	}
	scan := func(root string) {
		n := 0
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			n++
			b, _ := os.ReadFile(p)
			if strings.Contains(string(b), elevenKey) {
				t.Errorf("key in %s", p)
			}
			return nil
		})
		if n == 0 {
			t.Errorf("no files under %s", root)
		}
	}
	scan(dir) // the production folder
	// The session's terminal log is saved once it ends.
	sess, _ := e.mgr.Get(sid)
	if err := e.mgr.Kill(sid); err != nil {
		t.Fatal(err)
	}
	<-sess.Done()
	scan(e.mgr.LogDir)
}
