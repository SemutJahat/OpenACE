package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"openace/internal/tools/stt"
)

const (
	keyA = "AIza_account_A_SECRET_1"
	keyB = "AIza_account_B_SECRET_2"
)

// Gemini answers that fault an account, and one that does not.
const (
	gemRate    = `{"error":{"code":429,"message":"Resource has been exhausted (e.g. check quota).","status":"RESOURCE_EXHAUSTED"}}`
	gemRefused = `{"error":{"code":403,"message":"Permission denied.","status":"PERMISSION_DENIED"}}`
	gemBad     = `{"error":{"code":400,"message":"The prompt is not valid.","status":"INVALID_ARGUMENT"}}`
)

type keyedAnswer struct {
	status int
	body   string
}

// keyedProxy answers a request whose x-goog-api-key is in bad with that
// answer and passes the rest to inner, recording every key in order.
type keyedProxy struct {
	*httptest.Server
	mu   sync.Mutex
	bad  map[string]keyedAnswer
	keys []string
}

func newKeyedProxy(t *testing.T, inner http.Handler, bad map[string]keyedAnswer) *keyedProxy {
	t.Helper()
	k := &keyedProxy{bad: bad}
	k.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("x-goog-api-key")
		k.mu.Lock()
		k.keys = append(k.keys, key)
		a, ok := k.bad[key]
		k.mu.Unlock()
		if ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(a.status)
			_, _ = w.Write([]byte(a.body))
			return
		}
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(k.Close)
	return k
}

func (k *keyedProxy) sent() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return strings.Join(k.keys, ",")
}

// addKeys stores accounts A then B for gemini through the API.
func (e *prodEnv) addKeys(t *testing.T) {
	t.Helper()
	for _, a := range [][2]string{{"A", keyA}, {"B", keyB}} {
		if code, b := e.do(t, "POST", "/api/credentials/gemini/accounts", map[string]string{"label": a[0], "value": a[1]}); code != http.StatusCreated {
			t.Fatalf("add %s: %d %s", a[0], code, b)
		}
	}
}

// restsOf is the rests of provider's account label as "use:kind" items.
func (e *prodEnv) restsOf(t *testing.T, provider, label string) string {
	t.Helper()
	code, body := e.do(t, "GET", "/api/credentials", nil)
	if code != 200 {
		t.Fatalf("list: %d %s", code, body)
	}
	if strings.Contains(string(body), keyA) || strings.Contains(string(body), keyB) {
		t.Fatalf("key listed: %s", body)
	}
	var list []struct {
		Provider string
		Accounts []struct {
			Label string
			Rests []struct{ Use, Kind string }
		}
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		for _, a := range p.Accounts {
			if p.Provider == provider && a.Label == label {
				var out []string
				for _, r := range a.Rests {
					out = append(out, r.Use+":"+r.Kind)
				}
				return strings.Join(out, ",")
			}
		}
	}
	t.Fatalf("no %s account %s in %s", provider, label, body)
	return ""
}

func TestImageFailoverOnRateLimit(t *testing.T) {
	img := testPNG(t)
	gem, _ := fakeGemini(t, img)
	px := newKeyedProxy(t, gem.Config.Handler, map[string]keyedAnswer{keyA: {429, gemRate}})
	e := newImageEnv(t, nil, func(c *Config) { c.GeminiBaseURL = px.URL })
	e.addKeys(t)
	it := e.imageTask(t)
	call := func(out string) (int, string) {
		return e.agentCall(t, "image", it.body(map[string]any{"prompt": "a cat", "out": out, "engine": "gemini"}))
	}
	if code, body := call("img/a.png"); code != 200 {
		t.Fatalf("image: %d %s", code, body)
	}
	if got := px.sent(); got != keyA+","+keyB {
		t.Fatalf("keys sent %s", got)
	}
	if _, err := os.Stat(filepath.Join(it.dir, "img/a.png")); err != nil {
		t.Fatal(err)
	}
	if r := e.restsOf(t, "gemini", "A"); r != "image:rate" {
		t.Fatalf("A rests %q", r)
	}
	// The next image skips the resting account.
	if code, body := call("img/b.png"); code != 200 {
		t.Fatalf("image: %d %s", code, body)
	}
	if got := px.sent(); got != keyA+","+keyB+","+keyB {
		t.Fatalf("keys sent %s", got)
	}
}

func TestImageNoFailoverOnBadRequest(t *testing.T) {
	img := testPNG(t)
	gem, _ := fakeGemini(t, img)
	px := newKeyedProxy(t, gem.Config.Handler, map[string]keyedAnswer{keyA: {400, gemBad}})
	e := newImageEnv(t, nil, func(c *Config) { c.GeminiBaseURL = px.URL })
	e.addKeys(t)
	it := e.imageTask(t)
	code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": "a cat", "out": "img/a.png", "engine": "gemini"}))
	if code == 200 || !strings.Contains(body, "not valid") {
		t.Fatalf("image: %d %s", code, body)
	}
	if got := px.sent(); got != keyA {
		t.Fatalf("keys sent %s", got)
	}
	if r := e.restsOf(t, "gemini", "A"); r != "" {
		t.Fatalf("A rests %q", r)
	}
	if _, err := os.Stat(filepath.Join(it.dir, "img/a.png")); err == nil {
		t.Fatal("image written")
	}
}

func TestTTSGeminiFailoverPerUse(t *testing.T) {
	g := &gemEnv{gem: newFakeGemTTS(t), sc: newFakeSTT(t, narrWords)}
	// A is refused for speech but still good for transcription.
	gemPx := newKeyedProxy(t, g.gem.Config.Handler, map[string]keyedAnswer{keyA: {403, gemRefused}})
	sttPx := newKeyedProxy(t, g.sc.Config.Handler, nil)
	g.prodEnv = ttsEnv(t, map[string]string{"": sleepScript}, true, func(c *Config) {
		c.GeminiBaseURL = gemPx.URL
		c.STT = &stt.Client{BaseURL: sttPx.URL}
	})
	g.addKeys(t)
	g.tid, g.sid, g.token, g.dir = g.runningTask(t)
	writeProdFile(t, g.dir, "script/narration.json", narrJSON)
	code, out := g.tts(t, "in", "script/narration.json", "out", "audio/narration.wav", "alignment", "audio/alignment.json", "voice", "gemini:Kore")
	if code != 200 {
		t.Fatalf("tts: %d %s", code, out)
	}
	if got := gemPx.sent(); got != keyA+","+keyB {
		t.Fatalf("speech keys %s", got)
	}
	if got := sttPx.sent(); got != keyA {
		t.Fatalf("transcription keys %s", got)
	}
	if r := g.restsOf(t, "gemini", "A"); r != "tts:refused" {
		t.Fatalf("A rests %q", r)
	}
}

func TestTTSGeminiTranscriptionFailsOver(t *testing.T) {
	g := &gemEnv{gem: newFakeGemTTS(t), sc: newFakeSTT(t, narrWords)}
	sttPx := newKeyedProxy(t, g.sc.Config.Handler, map[string]keyedAnswer{keyA: {429, gemRate}})
	g.prodEnv = ttsEnv(t, map[string]string{"": sleepScript}, true, func(c *Config) {
		c.GeminiBaseURL = g.gem.URL
		c.STT = &stt.Client{BaseURL: sttPx.URL}
	})
	g.addKeys(t)
	g.tid, g.sid, g.token, g.dir = g.runningTask(t)
	writeProdFile(t, g.dir, "script/narration.json", narrJSON)
	code, out := g.tts(t, "in", "script/narration.json", "out", "audio/narration.wav", "alignment", "audio/alignment.json", "voice", "gemini:Kore")
	if code != 200 {
		t.Fatalf("tts: %d %s", code, out)
	}
	if got := sttPx.sent(); got != keyA+","+keyB {
		t.Fatalf("transcription keys %s", got)
	}
	if r := g.restsOf(t, "gemini", "A"); r != "stt:rate" {
		t.Fatalf("A rests %q", r)
	}
}

func TestTranscribeFailsOver(t *testing.T) {
	ff := newFakeFF(t)
	sc := newFakeSTT(t, fetchWords)
	px := newKeyedProxy(t, sc.Config.Handler, map[string]keyedAnswer{keyA: {429, gemRate}})
	e := fetchEnv(t, nil, sc, func(c *Config) {
		c.Fetch = ff.tools(t)
		c.STT = &stt.Client{BaseURL: px.URL}
	})
	e.addKeys(t)
	it := e.sourceTask(t)
	writeProdFileBytes(t, it.dir, "source/lokal-x/video.mp4", mp4Bytes())
	if code, body := e.transcribe(t, it, "source/lokal-x/video.mp4", ""); code != http.StatusOK {
		t.Fatalf("transcribe: %d %s", code, body)
	}
	if got := px.sent(); got != keyA+","+keyB {
		t.Fatalf("keys sent %s", got)
	}
	if r := e.restsOf(t, "gemini", "A"); r != "stt:rate" {
		t.Fatalf("A rests %q", r)
	}
}

func TestFetchTranscriptionFailsOver(t *testing.T) {
	f := newFakeYtDlp(t, true)
	f.setMeta(t, map[string]any{"subtitles": map[string]any{}})
	sc := newFakeSTT(t, fetchWords)
	px := newKeyedProxy(t, sc.Config.Handler, map[string]keyedAnswer{keyA: {429, gemRate}})
	e := fetchEnv(t, f, sc, func(c *Config) { c.STT = &stt.Client{BaseURL: px.URL} })
	e.addKeys(t)
	it := e.sourceTask(t)
	if code, body := e.fetchCall(t, it, map[string]any{"video": false}); code != http.StatusOK {
		t.Fatalf("fetch: %d %s", code, body)
	}
	if got := px.sent(); got != keyA+","+keyB {
		t.Fatalf("keys sent %s", got)
	}
	if r := e.restsOf(t, "gemini", "A"); r != "stt:rate" {
		t.Fatalf("A rests %q", r)
	}
}
