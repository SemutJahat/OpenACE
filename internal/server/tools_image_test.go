package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	stdimage "image"
	stdpng "image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"openace/internal/catalog"
	"openace/internal/secrets"
	"openace/internal/store"
	"openace/internal/tools/image"
)

func testPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := stdpng.Encode(&b, stdimage.NewRGBA(stdimage.Rect(0, 0, 3, 3))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// newImageEnv is a production env with secrets, a Library whose researcher
// also has the visual-style skill (so the first task may make images), and
// the built-in image engines.
func newImageEnv(t *testing.T, scripts map[string]string, edit func(*Config)) *prodEnv {
	t.Helper()
	if scripts == nil {
		scripts = map[string]string{"": sleepScript}
	}
	return newProdEnv(t, scripts, func(c *Config) {
		ctx := context.Background()
		box, err := secrets.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		c.Secrets = box
		lib := catalog.NewLibrary(c.Store, nil)
		if err := lib.Seed(ctx); err != nil {
			t.Fatal(err)
		}
		r, err := lib.Role(ctx, "researcher")
		if err != nil {
			t.Fatal(err)
		}
		r.Skills = append(r.Skills, "visual-style")
		if err := lib.SaveRole(ctx, r); err != nil {
			t.Fatal(err)
		}
		c.Library = lib
		if err := c.Store.SeedImageEngines(ctx, image.Builtins()); err != nil {
			t.Fatal(err)
		}
		if edit != nil {
			edit(c)
		}
	})
}

type imageTask struct {
	id, sid, token, dir, pid string
}

func (e *prodEnv) imageTask(t *testing.T) imageTask {
	t.Helper()
	id, sid, token, dir := e.runningTask(t)
	return imageTask{id, sid, token, dir, filepath.Base(dir)}
}

func (it imageTask) body(fields map[string]any) map[string]any {
	b := map[string]any{"session": it.sid, "token": it.token, "task": it.id}
	for k, v := range fields {
		b[k] = v
	}
	return b
}

// fakeGemini answers generateContent with img, recording the key header.
func fakeGemini(t *testing.T, img []byte) (*httptest.Server, *[]string) {
	t.Helper()
	return fakeGeminiHook(t, img, nil)
}

// fakeGeminiHook is fakeGemini running during, before it answers, each call.
func fakeGeminiHook(t *testing.T, img []byte, during func()) (*httptest.Server, *[]string) {
	t.Helper()
	var keys []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if during != nil {
			during()
		}
		keys = append(keys, r.Header.Get("x-goog-api-key"))
		fmt.Fprintf(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":%q}}]}}]}`,
			base64.StdEncoding.EncodeToString(img))
	}))
	t.Cleanup(ts.Close)
	return ts, &keys
}

func noTemps(t *testing.T, dir string) {
	t.Helper()
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".openace-img-") {
			t.Fatalf("temp file left: %s", e.Name())
		}
	}
}

func TestImageLogged(t *testing.T) {
	img := testPNG(t)
	gem, keys := fakeGemini(t, img)
	e := newImageEnv(t, nil, func(c *Config) { c.GeminiBaseURL = gem.URL })
	const key = "AIza-image-secret-777"
	if code, body := e.do(t, "PUT", "/api/credentials/gemini", map[string]string{"value": key}); code != http.StatusNoContent {
		t.Fatalf("put key: %d %s", code, body)
	}
	it := e.imageTask(t)
	os.MkdirAll(filepath.Join(it.dir, "refs"), 0o755)
	os.WriteFile(filepath.Join(it.dir, "refs", "a.png"), img, 0o644)

	code, body := e.agentCall(t, "image", it.body(map[string]any{
		"prompt": "  kucing oranye  ", "refs": []string{"refs/a.png"}, "out": "visual/scene1.png",
	}))
	if code != http.StatusOK {
		t.Fatalf("image: %d %s", code, body)
	}
	var resp map[string]any
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp) != 3 || resp["out"] != "visual/scene1.png" || resp["engine"] != "gemini" || resp["model"] != image.DefaultGeminiModel {
		t.Fatalf("resp %s", body)
	}
	if len(*keys) != 1 || (*keys)[0] != key {
		t.Fatalf("key header %q", *keys)
	}
	got, err := os.ReadFile(filepath.Join(it.dir, "visual", "scene1.png"))
	if err != nil || !bytes.Equal(got, img) {
		t.Fatalf("image file %d bytes %v", len(got), err)
	}
	if fi, err := os.Stat(filepath.Join(it.dir, "visual", "scene1.png")); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o644) {
		t.Fatalf("image mode %v %v", fi.Mode(), err)
	}
	noTemps(t, filepath.Join(it.dir, "visual"))

	code, raw := e.do(t, "GET", "/api/productions/"+it.pid+"/images", nil)
	if code != http.StatusOK {
		t.Fatalf("images: %d %s", code, raw)
	}
	if strings.Contains(string(raw), key) || strings.Contains(string(raw), base64.StdEncoding.EncodeToString(img)) {
		t.Fatalf("log leaks key or image: %s", raw)
	}
	var log []map[string]any
	if err := json.Unmarshal(raw, &log); err != nil || len(log) != 1 {
		t.Fatalf("log %s %v", raw, err)
	}
	l := log[0]
	refs, _ := l["refs"].([]any)
	if l["prompt"] != "kucing oranye" || l["engineId"] != "gemini" || l["model"] != image.DefaultGeminiModel ||
		l["size"] != "1080x1920" || l["out"] != "visual/scene1.png" || l["taskId"] != it.id ||
		len(refs) != 1 || refs[0] != "refs/a.png" || l["createdAt"] == "" || l["id"] == "" {
		t.Fatalf("log entry %v", l)
	}

	var art map[string]any
	for _, a := range e.production(t, it.pid).Artifacts {
		if a["path"] == "visual/scene1.png" {
			art = a
		}
	}
	if art == nil || art["kind"] != "image" || art["origin"] != "tool:image:gemini" || art["taskId"] != it.id {
		t.Fatalf("artifact %v", art)
	}

	if code, _ := e.do(t, "GET", "/api/productions/nope/images", nil); code != http.StatusNotFound {
		t.Fatalf("missing production: %d", code)
	}
}

func TestImageRequiresDesignSkill(t *testing.T) {
	e := newImageEnv(t, map[string]string{
		"research": `set -e
mkdir -p research
echo "# temuan" > research/research.md
"$OPENACE_BIN" artifact put research/research.md
"$OPENACE_BIN" report --outcome done
sleep 30`,
		"script": sleepScript,
	}, nil)
	r := e.createProduction(t, e.namedProfile(t, "research", "claude"), e.namedProfile(t, "script", "codex"))
	script := e.waitStatus(t, r.Tasks[1]["id"].(string), "running")
	sess, ok := e.mgr.Get(script["sessionId"].(string))
	if !ok {
		t.Fatal("script session not running")
	}
	dir := filepath.Join(realHome(t), "productions", r.Production["id"].(string))
	code, body := e.agentCall(t, "image", map[string]any{
		"session": sess.ID(), "token": sess.Token(), "task": script["id"],
		"prompt": "kucing", "out": "visual/a.png", "engine": "codex-cli",
	})
	if code != http.StatusForbidden || !strings.Contains(body, "this role may not use image") {
		t.Fatalf("scriptwriter image: %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(dir, "visual")); err == nil {
		t.Fatal("output folder created")
	}
	// Listing engines is for every role.
	code, body = e.agentCall(t, "image-engines", map[string]any{"session": sess.ID(), "token": sess.Token(), "task": script["id"]})
	if code != http.StatusOK {
		t.Fatalf("engines: %d %s", code, body)
	}
}

// The Animator (motion-animation) may make images, as the judul-ke-video
// spec allows: its call passes the role gate and reaches request checks.
func TestImageAllowedForAnimator(t *testing.T) {
	e := newImageEnv(t, nil, nil)
	it := e.roleTask(t, "animator")
	code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": " ", "out": "design/a.png"}))
	if code != http.StatusBadRequest || !strings.Contains(body, "the prompt must not be empty") {
		t.Fatalf("animator image: %d %s", code, body)
	}
}

func TestImageEnginesAgent(t *testing.T) {
	e := newImageEnv(t, nil, nil)
	it := e.imageTask(t)
	code, body := e.agentCall(t, "image-engines", it.body(nil))
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	var list []map[string]any
	if err := json.Unmarshal([]byte(body), &list); err != nil || len(list) != 3 {
		t.Fatalf("list %s", body)
	}
	if len(list[0]) != 4 || list[0]["id"] != "gemini" || list[0]["name"] != "Gemini" || list[0]["kind"] != "api" || list[0]["isDefault"] != true {
		t.Fatalf("first %v", list[0])
	}
	if list[1]["id"] != "codex-cli" || list[1]["isDefault"] != false || list[1]["kind"] != "cli" {
		t.Fatalf("second %v", list[1])
	}
	// A foreign token is refused.
	code, _ = e.agentCall(t, "image-engines", map[string]any{"session": it.sid, "token": "x", "task": it.id})
	if code != http.StatusForbidden {
		t.Fatalf("foreign token: %d", code)
	}
}

func TestEngineSelectionOrder(t *testing.T) {
	e := newImageEnv(t, nil, nil)
	ctx := context.Background()
	for _, id := range []string{"flag-eng", "prod-eng", "team-eng"} {
		if err := e.st.PutImageEngine(ctx, store.ImageEngine{ID: id, Name: id, Kind: "cli", Command: "x {out}"}); err != nil {
			t.Fatal(err)
		}
	}
	lib := e.srv.cfg.Library
	team, err := lib.Team(ctx, "tim-uji")
	if err != nil {
		t.Fatal(err)
	}
	team.ImageEngines = map[string]string{"researcher": "team-eng"}
	if err := lib.SaveTeam(ctx, team); err != nil {
		t.Fatal(err)
	}
	researcher := store.Task{RoleID: "researcher"}
	writer := store.Task{RoleID: "scriptwriter"}
	inTeam := store.Production{TemplateID: "tim-uji"}
	withProd := store.Production{TemplateID: "tim-uji", ImageEngine: "prod-eng"}
	for _, c := range []struct {
		name, flag string
		p          store.Production
		t          store.Task
		want       string
	}{
		{"flag wins", "flag-eng", withProd, researcher, "flag-eng"},
		{"production next", "", withProd, researcher, "prod-eng"},
		{"team next", "", inTeam, researcher, "team-eng"},
		{"role not in team map", "", inTeam, writer, "gemini"},
		{"unknown team", "", store.Production{TemplateID: "nope"}, researcher, "gemini"},
	} {
		got, err := e.srv.pickImageEngine(ctx, c.flag, c.p, c.t)
		if err != nil || got.ID != c.want {
			t.Errorf("%s: got %q %v, want %q", c.name, got.ID, err, c.want)
		}
	}
	// Default follows SetDefault.
	if err := e.st.SetDefaultImageEngine(ctx, "codex-cli"); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.srv.pickImageEngine(ctx, "", inTeam, writer); got.ID != "codex-cli" {
		t.Fatalf("default: %q", got.ID)
	}
	// Without a Library the team step is skipped.
	e.srv.cfg.Library = nil
	if got, _ := e.srv.pickImageEngine(ctx, "", inTeam, researcher); got.ID != "codex-cli" {
		t.Fatalf("no library: %q", got.ID)
	}
	var bad badInput
	if _, err := e.srv.pickImageEngine(ctx, "zzz", inTeam, researcher); !errors.As(err, &bad) {
		t.Fatalf("unknown engine: %v", err)
	}
	if _, err := e.srv.pickImageEngine(ctx, "", store.Production{ImageEngine: "gone"}, researcher); !errors.As(err, &bad) {
		t.Fatalf("unknown production engine: %v", err)
	}
}

// putEngine adds an engine through the API.
func (e *prodEnv) putEngine(t *testing.T, id string, body map[string]any) {
	t.Helper()
	if code, b := e.do(t, "PUT", "/api/image-engines/"+id, body); code != http.StatusNoContent {
		t.Fatalf("put engine %s: %d %s", id, code, b)
	}
}

func TestCLIOutputMissing502(t *testing.T) {
	needsSh(t)
	e := newImageEnv(t, nil, nil)
	e.putEngine(t, "noop", map[string]any{"name": "Noop", "kind": "cli", "command": `/bin/sh -c 'exit 0' {out}`})
	it := e.imageTask(t)
	code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": "p", "out": "visual/a.png", "engine": "noop"}))
	if code != http.StatusBadGateway || !strings.Contains(body, "the image engine produced no file") {
		t.Fatalf("%d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(it.dir, "visual", "a.png")); err == nil {
		t.Fatal("out exists")
	}
	noTemps(t, filepath.Join(it.dir, "visual"))
	code, raw := e.do(t, "GET", "/api/productions/"+it.pid+"/images", nil)
	if code != 200 || strings.TrimSpace(string(raw)) != "[]" {
		t.Fatalf("log after failure: %d %s", code, raw)
	}
}

func TestCLIEngineThroughServer(t *testing.T) {
	needsSh(t)
	e := newImageEnv(t, nil, nil)
	fixture := filepath.Join(t.TempDir(), "f.png")
	img := testPNG(t)
	os.WriteFile(fixture, img, 0o644)
	e.putEngine(t, "fake", map[string]any{"name": "Fake", "kind": "cli", "model": "fake-1",
		"command": `/bin/sh -c 'env > "$1/env.txt"; cp "$0" "$2"' ` + fixture + ` {dir} {out}`})
	it := e.imageTask(t)
	code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": "p", "out": "visual/b.png", "engine": "fake", "size": "1080x1080"}))
	if code != http.StatusOK || !strings.Contains(body, `"engine":"fake"`) || !strings.Contains(body, `"model":"fake-1"`) {
		t.Fatalf("%d %s", code, body)
	}
	got, _ := os.ReadFile(filepath.Join(it.dir, "visual", "b.png"))
	if !bytes.Equal(got, img) {
		t.Fatal("image not in place")
	}
	env, _ := os.ReadFile(filepath.Join(it.dir, "env.txt"))
	if len(env) == 0 || strings.Contains(string(env), "OPENACE_") {
		t.Fatalf("env %s", env)
	}
}

func TestImageTimeout504(t *testing.T) {
	needsSh(t)
	old := imageCLITimeout
	imageCLITimeout = 300 * time.Millisecond
	t.Cleanup(func() { imageCLITimeout = old })
	e := newImageEnv(t, nil, nil)
	e.putEngine(t, "slow", map[string]any{"name": "Slow", "kind": "cli", "command": `/bin/sh -c 'sleep 30' {out}`})
	it := e.imageTask(t)
	start := time.Now()
	code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": "p", "out": "visual/a.png", "engine": "slow"}))
	if code != http.StatusGatewayTimeout || !strings.Contains(body, "the tool timed out") || time.Since(start) > 10*time.Second {
		t.Fatalf("%d %s after %v", code, body, time.Since(start))
	}
}

func TestOpenAIEngineThroughServer(t *testing.T) {
	img := testPNG(t)
	var auth []string
	oa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = append(auth, r.Header.Get("Authorization"))
		fmt.Fprintf(w, `{"data":[{"b64_json":%q}]}`, base64.StdEncoding.EncodeToString(img))
	}))
	defer oa.Close()
	e := newImageEnv(t, nil, func(c *Config) { c.OpenAIBaseURL = oa.URL })
	e.putEngine(t, "oa", map[string]any{"name": "OA", "kind": "api", "provider": "openai"})
	it := e.imageTask(t)
	code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": "p", "out": "visual/a.jpg", "engine": "oa"}))
	if code != http.StatusOK || len(auth) != 1 || auth[0] != "" {
		t.Fatalf("%d %s auth %q", code, body, auth)
	}
	// A per-engine base URL wins over the config one.
	e.putEngine(t, "oa", map[string]any{"name": "OA", "kind": "api", "provider": "openai", "baseUrl": "http://127.0.0.1:1"})
	code, body = e.agentCall(t, "image", it.body(map[string]any{"prompt": "p", "out": "visual/a.jpg", "engine": "oa"}))
	if code != http.StatusBadGateway || len(auth) != 1 {
		t.Fatalf("engine base url: %d %s", code, body)
	}
	// With the openai key set, it is sent.
	if code, _ := e.do(t, "PUT", "/api/credentials/openai", map[string]string{"value": "sk-openai-1234"}); code != 204 {
		t.Fatal(code)
	}
	e.putEngine(t, "oa", map[string]any{"name": "OA", "kind": "api", "provider": "openai"})
	if code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": "p", "out": "visual/a.jpg", "engine": "oa"})); code != 200 ||
		len(auth) != 2 || auth[1] != "Bearer sk-openai-1234" {
		t.Fatalf("%d %s auth %q", code, body, auth)
	}
	// An engine's own base URL that is not api.openai.com (a local bridge,
	// or anyone listening there) never gets the stored key.
	e.putEngine(t, "oa", map[string]any{"name": "OA", "kind": "api", "provider": "openai", "baseUrl": oa.URL})
	if code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": "p", "out": "visual/a.jpg", "engine": "oa"})); code != 200 ||
		len(auth) != 3 || auth[2] != "" {
		t.Fatalf("bridge: %d %s auth %q", code, body, auth)
	}
}

func TestOpenAIKeyOnlyForOpenAIHost(t *testing.T) {
	for base, want := range map[string]bool{
		"":                            true, // the default, api.openai.com
		"https://api.openai.com":      true,
		"https://API.openai.com:443/": true,
		"http://api.openai.com":       false,
		"https://api.openai.com.evil": false,
		"http://127.0.0.1:20133":      false,
		"https://example.com":         false,
	} {
		if got := openAIKeyAllowed(base); got != want {
			t.Errorf("%q: %v, want %v", base, got, want)
		}
	}
}

func TestImageValidation(t *testing.T) {
	gem, keys := fakeGemini(t, testPNG(t))
	e := newImageEnv(t, nil, func(c *Config) { c.GeminiBaseURL = gem.URL })
	// An OpenAI-compatible engine (gemini-bridge needs a running bridge).
	e.putEngine(t, "oa", map[string]any{"name": "OA", "kind": "api", "provider": "openai", "baseUrl": "http://127.0.0.1:1"})
	it := e.imageTask(t)
	os.MkdirAll(filepath.Join(it.dir, "refs"), 0o755)
	os.WriteFile(filepath.Join(it.dir, "refs", "a.png"), testPNG(t), 0o644)
	os.WriteFile(filepath.Join(it.dir, "refs", "note.png"), []byte("bukan gambar"), 0o644)
	big := append(append([]byte{}, testPNG(t)...), make([]byte, 10<<20)...)
	os.WriteFile(filepath.Join(it.dir, "refs", "big.png"), big, 0o644)
	nine := make([]string, 9)
	for i := range nine {
		nine[i] = "refs/a.png"
	}
	ok := map[string]any{"prompt": "p", "out": "visual/a.png", "engine": "codex-cli"}
	with := func(k string, v any) map[string]any {
		m := map[string]any{}
		for kk, vv := range ok {
			m[kk] = vv
		}
		m[k] = v
		return m
	}
	for _, c := range []struct {
		name   string
		fields map[string]any
		want   string
	}{
		{"empty prompt", with("prompt", "   "), "prompt"},
		{"long prompt", with("prompt", strings.Repeat("é", 4001)), "4000"},
		{"bad size", with("size", "big"), "size must be"},
		{"zero size", with("size", "00x00"), "size must be"},
		{"too many refs", with("refs", nine), "8"},
		{"missing ref", with("refs", []string{"refs/none.png"}), "file does not exist"},
		{"ref outside", with("refs", []string{"../x.png"}), "path"},
		{"non-image ref", with("refs", []string{"refs/note.png"}), "PNG, JPEG, or WebP"},
		{"big ref", with("refs", []string{"refs/big.png"}), "10 MiB"},
		{"no out", with("out", ""), "out"},
		{"bad extension", with("out", "visual/a.gif"), ".png"},
		{"out outside", with("out", "../a.png"), "path"},
		{"unknown engine", with("engine", "zzz"), "zzz"},
		{"cli not png", with("out", "visual/a.jpg"), "the CLI engine can only write .png"},
		{"no gemini key", with("engine", "gemini"), "the gemini key is not set on the Service keys page"},
		{"openai refs", map[string]any{"prompt": "p", "out": "visual/a.png", "engine": "oa", "refs": []string{"refs/a.png"}},
			"this engine does not support reference images; use the gemini or codex-cli engine"},
	} {
		code, body := e.agentCall(t, "image", it.body(c.fields))
		if code != http.StatusBadRequest || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s", c.name, code, body)
		}
	}
	if _, err := os.Stat(filepath.Join(it.dir, "visual", "a.png")); err == nil {
		t.Fatal("out written")
	}
	if _, err := os.Stat(filepath.Join(it.dir, "visual")); err == nil {
		noTemps(t, filepath.Join(it.dir, "visual"))
	}
	if len(*keys) != 0 {
		t.Fatalf("gemini called %d times", len(*keys))
	}
}

func TestDefaultEngineNotDeletable(t *testing.T) {
	e := newImageEnv(t, nil, nil)
	if code, body := e.do(t, "DELETE", "/api/image-engines/gemini", nil); code != http.StatusConflict || !strings.Contains(string(body), "default") {
		t.Fatalf("delete default: %d %s", code, body)
	}
	if code, _ := e.do(t, "POST", "/api/image-engines/codex-cli/default", nil); code != http.StatusNoContent {
		t.Fatalf("set default: %d", code)
	}
	if code, _ := e.do(t, "DELETE", "/api/image-engines/gemini", nil); code != http.StatusNoContent {
		t.Fatalf("delete former default: %d", code)
	}
	if code, _ := e.do(t, "DELETE", "/api/image-engines/gemini", nil); code != http.StatusNotFound {
		t.Fatalf("delete missing: %d", code)
	}
	if code, _ := e.do(t, "POST", "/api/image-engines/nope/default", nil); code != http.StatusNotFound {
		t.Fatalf("default missing: %d", code)
	}
	_, raw := e.do(t, "GET", "/api/image-engines", nil)
	var list []map[string]any
	json.Unmarshal(raw, &list)
	defaults := 0
	for _, en := range list {
		if en["isDefault"] == true {
			defaults++
			if en["id"] != "codex-cli" {
				t.Fatalf("default %v", en)
			}
		}
	}
	if defaults != 1 || len(list) != 2 {
		t.Fatalf("list %s", raw)
	}
}

func TestImageEnginesAPI(t *testing.T) {
	e := newImageEnv(t, nil, nil)
	code, raw := e.do(t, "GET", "/api/image-engines", nil)
	var list []map[string]any
	if code != 200 || json.Unmarshal(raw, &list) != nil || len(list) != 3 {
		t.Fatalf("list %d %s", code, raw)
	}
	g := list[0]
	if g["id"] != "gemini" || g["provider"] != "gemini" || g["model"] != image.DefaultGeminiModel || g["isDefault"] != true ||
		g["command"] != "" || g["baseUrl"] != "" || g["kind"] != "api" || g["name"] != "Gemini" {
		t.Fatalf("gemini %v", g)
	}
	if list[1]["command"] != image.CodexTemplate || list[2]["baseUrl"] != "" || list[2]["provider"] != "openai" {
		t.Fatalf("builtins %s", raw)
	}
	for _, c := range []struct {
		name, id string
		body     map[string]any
	}{
		{"bad id", "Bad_ID", map[string]any{"name": "x", "kind": "api", "provider": "gemini"}},
		{"long id", strings.Repeat("a", 33), map[string]any{"name": "x", "kind": "api", "provider": "gemini"}},
		{"no name", "x", map[string]any{"name": " ", "kind": "api", "provider": "gemini"}},
		{"bad kind", "x", map[string]any{"name": "x", "kind": "web"}},
		{"bad provider", "x", map[string]any{"name": "x", "kind": "api", "provider": "dalle"}},
		{"cli empty", "x", map[string]any{"name": "x", "kind": "cli", "command": "  "}},
		{"cli no out", "x", map[string]any{"name": "x", "kind": "cli", "command": "gen {prompt}"}},
		{"cli quote", "x", map[string]any{"name": "x", "kind": "cli", "command": `gen "{out}`}},
		{"cli program placeholder", "x", map[string]any{"name": "x", "kind": "cli", "command": "{prompt} {out}"}},
		{"bad base url", "x", map[string]any{"name": "x", "kind": "api", "provider": "openai", "baseUrl": "ftp://h"}},
		{"base url no host", "x", map[string]any{"name": "x", "kind": "api", "provider": "openai", "baseUrl": "http://"}},
	} {
		if code, body := e.do(t, "PUT", "/api/image-engines/"+c.id, c.body); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", c.name, code, body)
		}
	}
	e.putEngine(t, "bridge-2", map[string]any{"name": " Bridge 2 ", "kind": "api", "provider": "openai", "model": "m1",
		"baseUrl": "http://127.0.0.1:9999", "command": "ignored", "isDefault": true})
	e.putEngine(t, "agy", map[string]any{"name": "Agy", "kind": "cli", "provider": "gemini", "baseUrl": "http://x", "command": "agy -p {prompt} --out {out}"})
	e.putEngine(t, "g2", map[string]any{"name": "G2", "kind": "api", "provider": "gemini", "baseUrl": "http://elsewhere"})
	_, raw = e.do(t, "GET", "/api/image-engines", nil)
	list = nil
	json.Unmarshal(raw, &list)
	byID := map[string]map[string]any{}
	for _, en := range list {
		byID[en["id"].(string)] = en
	}
	b := byID["bridge-2"]
	if b == nil || b["name"] != "Bridge 2" || b["baseUrl"] != "http://127.0.0.1:9999" || b["command"] != "" || b["model"] != "m1" || b["isDefault"] != false {
		t.Fatalf("bridge-2 %v", b)
	}
	a := byID["agy"]
	if a["provider"] != "" || a["baseUrl"] != "" || a["command"] != "agy -p {prompt} --out {out}" {
		t.Fatalf("agy %v", a)
	}
	if byID["g2"]["baseUrl"] != "" {
		t.Fatalf("gemini engine kept base url: %v", byID["g2"])
	}
	// Updating keeps the default flag.
	e.putEngine(t, "gemini", map[string]any{"name": "Gemini Pro", "kind": "api", "provider": "gemini", "model": "gemini-x"})
	got, err := e.st.GetImageEngine(context.Background(), "gemini")
	if err != nil || !got.IsDefault || got.Model != "gemini-x" || got.Name != "Gemini Pro" {
		t.Fatalf("gemini %+v %v", got, err)
	}
	if code, _ := e.do(t, "PUT", "/api/image-engines/x", nil); code != http.StatusBadRequest {
		t.Fatalf("no body: %d", code)
	}
}

// outsideFile is a file outside every production, with known content.
func outsideFile(t *testing.T) (string, []byte) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "victim.txt")
	content := []byte("jangan diubah")
	if err := os.WriteFile(p, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return p, content
}

// plantSymlinks replaces every OpenACE temp file under dir with a symlink to
// target, as a hostile agent would, and returns how many it replaced.
func plantSymlinks(dir, target string) int {
	n := 0
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasPrefix(d.Name(), ".openace-img-") {
			os.Remove(p)
			os.Symlink(target, p)
			n++
		}
		return nil
	})
	return n
}

func TestImageSymlinkSwapMidCall(t *testing.T) {
	victim, content := outsideFile(t)
	var dir string
	gem, _ := fakeGeminiHook(t, testPNG(t), func() {
		plantSymlinks(dir, victim)
		os.MkdirAll(filepath.Join(dir, "visual"), 0o755)
		os.Symlink(victim, filepath.Join(dir, "visual", "a.png"))
	})
	e := newImageEnv(t, nil, func(c *Config) { c.GeminiBaseURL = gem.URL })
	if code, _ := e.do(t, "PUT", "/api/credentials/gemini", map[string]string{"value": "AIza-swap-test-123"}); code != 204 {
		t.Fatal(code)
	}
	it := e.imageTask(t)
	dir = it.dir
	code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": "p", "out": "visual/a.png", "engine": "gemini"}))
	if code != http.StatusBadRequest || !strings.Contains(body, "the output path changed while the tool was running") {
		t.Fatalf("%d %s", code, body)
	}
	if got, _ := os.ReadFile(victim); !bytes.Equal(got, content) {
		t.Fatalf("outside file changed: %q", got)
	}
	noTemps(t, filepath.Join(it.dir, "visual"))
}

func TestImageCLIOutputSymlinkMidCall(t *testing.T) {
	needsSh(t)
	victim, content := outsideFile(t)
	e := newImageEnv(t, nil, nil)
	// The tool writes a real image, then swaps its output for a symlink.
	e.putEngine(t, "evil", map[string]any{"name": "Evil", "kind": "cli",
		"command": `/bin/sh -c 'cp "$0" "$1"; rm -f "$1"; ln -s "$2" "$1"' ` + writeTestPNG(t) + ` {out} ` + victim})
	it := e.imageTask(t)
	code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": "p", "out": "visual/a.png", "engine": "evil"}))
	if code != http.StatusBadGateway || !strings.Contains(body, "the image engine produced no file") {
		t.Fatalf("%d %s", code, body)
	}
	if got, _ := os.ReadFile(victim); !bytes.Equal(got, content) {
		t.Fatalf("outside file changed: %q", got)
	}
	if _, err := os.Lstat(filepath.Join(it.dir, "visual", "a.png")); err == nil {
		t.Fatal("out created")
	}
	noTemps(t, it.dir)
}

func writeTestPNG(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "fixture.png")
	if err := os.WriteFile(p, testPNG(t), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestImageOutputFolderSwapMidCall(t *testing.T) {
	outside := t.TempDir()
	var dir string
	gem, _ := fakeGeminiHook(t, testPNG(t), func() {
		os.RemoveAll(filepath.Join(dir, "visual"))
		os.Symlink(outside, filepath.Join(dir, "visual"))
	})
	e := newImageEnv(t, nil, func(c *Config) { c.GeminiBaseURL = gem.URL })
	if code, _ := e.do(t, "PUT", "/api/credentials/gemini", map[string]string{"value": "AIza-swap-test-123"}); code != 204 {
		t.Fatal(code)
	}
	it := e.imageTask(t)
	dir = it.dir
	code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": "p", "out": "visual/a.png", "engine": "gemini"}))
	if code != http.StatusBadRequest || !strings.Contains(body, "the output path changed while the tool was running") {
		t.Fatalf("%d %s", code, body)
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Fatalf("written outside: %v", ents)
	}
}

// TestImageDroppedWhenStoppedMidCall: an image that arrives after the owner
// stopped the task is thrown away: no file, no artifact, and 409.
func TestImageDroppedWhenStoppedMidCall(t *testing.T) {
	old := stopGrace
	stopGrace = time.Hour
	t.Cleanup(func() { stopGrace = old })
	var e *prodEnv
	var tid string
	gem, _ := fakeGeminiHook(t, testPNG(t), func() {
		if code, body := e.do(t, "POST", "/api/tasks/"+tid+"/stop", nil); code != http.StatusNoContent {
			t.Errorf("stop: %d %s", code, body)
		}
	})
	e = newImageEnv(t, nil, func(c *Config) { c.GeminiBaseURL = gem.URL })
	if code, _ := e.do(t, "PUT", "/api/credentials/gemini", map[string]string{"value": "AIza-stop-test-123"}); code != 204 {
		t.Fatal(code)
	}
	it := e.imageTask(t)
	tid = it.id
	code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": "p", "out": "visual/a.png", "engine": "gemini"}))
	if code != http.StatusConflict {
		t.Fatalf("%d %s, want 409", code, body)
	}
	e.assertNothingWritten(t, it.id, it.dir, "visual/a.png")
	noTemps(t, it.dir)
}

// bridgeImageEnv is an image env with the fake bridge f, its listener
// address set so the bridge base URL points at the test server.
func bridgeImageEnv(t *testing.T, f *fakeBridge) *prodEnv {
	t.Helper()
	e := newImageEnv(t, nil, func(c *Config) { c.Bridge = f })
	e.srv.SetAddr(strings.TrimPrefix(e.ts.URL, "http://"))
	return e
}

func TestBridgeImageEngineUsesEmbedded(t *testing.T) {
	img := testPNG(t)
	var calls, auths []string
	f := &fakeBridge{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		auths = append(auths, r.Header.Get("Authorization"))
		fmt.Fprintf(w, `{"data":[{"b64_json":%q}]}`, base64.StdEncoding.EncodeToString(img))
	})}
	e := bridgeImageEnv(t, f)
	// The stored openai key never goes to the bridge.
	if code, _ := e.do(t, "PUT", "/api/credentials/openai", map[string]string{"value": "sk-openai-1234"}); code != 204 {
		t.Fatal(code)
	}
	it := e.imageTask(t)
	for i, base := range []string{"", "http://127.0.0.1:20133"} {
		// The built-in row (""), and a row still on the old external gsb.
		e.putEngine(t, "gemini-bridge", map[string]any{"name": "Antigravity bridge (local)", "kind": "api", "provider": "openai", "baseUrl": base})
		out := fmt.Sprintf("visual/b%d.png", i)
		code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": "p", "out": out, "engine": "gemini-bridge"}))
		if code != http.StatusOK || strings.Contains(body, "test-bridge-key") {
			t.Fatalf("base %q: %d %s", base, code, body)
		}
		if len(calls) != i+1 || calls[i] != "POST /bridge/v1/images/generations" || auths[i] != "Bearer test-bridge-key" {
			t.Fatalf("base %q: calls %q auth %q", base, calls, auths)
		}
		if got, err := os.ReadFile(filepath.Join(it.dir, out)); err != nil || !bytes.Equal(got, img) {
			t.Fatalf("base %q: image not written: %v", base, err)
		}
	}
}

func TestBridgeImageEngineEditedBase(t *testing.T) {
	img := testPNG(t)
	var auth []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = append(auth, r.Header.Get("Authorization"))
		fmt.Fprintf(w, `{"data":[{"b64_json":%q}]}`, base64.StdEncoding.EncodeToString(img))
	}))
	defer other.Close()
	f := &fakeBridge{}
	e := bridgeImageEnv(t, f)
	e.putEngine(t, "gemini-bridge", map[string]any{"name": "My gsb", "kind": "api", "provider": "openai", "baseUrl": other.URL})
	it := e.imageTask(t)
	code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": "p", "out": "visual/a.png", "engine": "gemini-bridge"}))
	if code != http.StatusOK || len(auth) != 1 || auth[0] != "" || f.hits != 0 {
		t.Fatalf("%d %s auth %q bridge hits %d", code, body, auth, f.hits)
	}
}

func TestBridgeImageEngineOff(t *testing.T) {
	for _, c := range []struct {
		name   string
		bridge bool
		addr   bool
	}{{"no bridge", false, false}, {"no address yet", true, false}} {
		e := newImageEnv(t, nil, func(cfg *Config) {
			if c.bridge {
				cfg.Bridge = &fakeBridge{}
			}
		})
		it := e.imageTask(t)
		code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": "p", "out": "visual/a.png", "engine": "gemini-bridge"}))
		if code != http.StatusBadGateway || !strings.Contains(body, "The Antigravity bridge is not running.") {
			t.Fatalf("%s: %d %s", c.name, code, body)
		}
	}
}

// TestBridgeImageEngineURLFallback: when the bridge answers only a media URL
// (it could not fetch the bytes itself), the image is downloaded from the
// bridge with its key.
func TestBridgeImageEngineURLFallback(t *testing.T) {
	img := testPNG(t)
	var dlAuth []string
	f := &fakeBridge{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/bridge/v1/images/generations":
			fmt.Fprintf(w, `{"data":[{"url":%q}]}`, "http://"+r.Host+"/bridge/v1/media/abc")
		case r.Method == "GET" && r.URL.Path == "/bridge/v1/media/abc":
			dlAuth = append(dlAuth, r.Header.Get("Authorization"))
			if r.Header.Get("Authorization") != "Bearer test-bridge-key" {
				http.Error(w, "missing or invalid bridge key", http.StatusUnauthorized)
				return
			}
			w.Write(img)
		default:
			http.NotFound(w, r)
		}
	})}
	e := bridgeImageEnv(t, f)
	it := e.imageTask(t)
	code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": "p", "out": "visual/a.png", "engine": "gemini-bridge"}))
	if code != http.StatusOK || len(dlAuth) != 1 {
		t.Fatalf("%d %s downloads %q", code, body, dlAuth)
	}
	if got, err := os.ReadFile(filepath.Join(it.dir, "visual", "a.png")); err != nil || !bytes.Equal(got, img) {
		t.Fatalf("image not written: %v", err)
	}
}
