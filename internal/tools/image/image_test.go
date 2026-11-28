package image

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	stdimage "image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"openace/internal/store"
	"openace/internal/tools/apifault"
)

// pngBytes is a small valid PNG.
func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := stdimage.NewRGBA(stdimage.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestAspectRatioFromSize(t *testing.T) {
	for size, want := range map[string]string{
		"1080x1920": "9:16", "1920x1080": "16:9", "1080x1080": "1:1", "1080x1350": "4:5", "1350x1080": "5:4",
		"720x1280": "9:16", "512x512": "1:1", "1000x1300": "4:5", "1200x1000": "5:4", "1100x1000": "1:1", "3000x1000": "16:9", "100x900": "9:16",
	} {
		if got := AspectRatio(size); got != want {
			t.Errorf("AspectRatio(%q) = %q, want %q", size, got, want)
		}
	}
}

func TestSniff(t *testing.T) {
	for _, c := range []struct {
		b    []byte
		want string
	}{
		{pngBytes(t), "image/png"},
		{[]byte("\xFF\xD8\xFF\xE0rest"), "image/jpeg"},
		{[]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), "image/webp"},
		{[]byte("RIFF\x00\x00\x00\x00WAVEfmt "), ""},
		{[]byte("hello"), ""},
		{nil, ""},
	} {
		if got := Sniff(c.b); got != c.want {
			t.Errorf("Sniff(%q) = %q, want %q", c.b, got, c.want)
		}
	}
}

// geminiServer answers generateContent with resp, recording the request.
type captured struct {
	path, key string
	body      map[string]any
}

func geminiServer(t *testing.T, status int, resp string) (*httptest.Server, *captured) {
	t.Helper()
	c := &captured{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.path = r.Method + " " + r.URL.Path
		c.key = r.Header.Get("x-goog-api-key")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &c.body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, resp)
	}))
	t.Cleanup(ts.Close)
	return ts, c
}

func imageResp(t *testing.T, field string, img []byte) string {
	t.Helper()
	mime := "mimeType"
	if field == "inline_data" {
		mime = "mime_type"
	}
	return fmt.Sprintf(`{"candidates":[{"content":{"parts":[{"text":"ini gambarnya"},{%q:{%q:"image/png","data":%q}}]}}]}`,
		field, mime, base64.StdEncoding.EncodeToString(img))
}

func TestGeminiRequestShape(t *testing.T) {
	img := pngBytes(t)
	ts, c := geminiServer(t, 200, imageResp(t, "inlineData", img))
	dir := t.TempDir()
	g := Gemini{BaseURL: ts.URL, Key: "kunci-rahasia"}
	// The bytes are used, never the path.
	res, err := g.Generate(context.Background(), Request{Prompt: "orange cat", Refs: []string{"/nonexistent/ref.png"},
		RefData: [][]byte{img}, Size: "1080x1920", Out: filepath.Join(dir, "out.png"), Dir: dir, Model: "gemini-x"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Model != "gemini-x" || res.Mime != "image/png" || !bytes.Equal(res.Data, img) {
		t.Fatalf("res model %q mime %q %d bytes", res.Model, res.Mime, len(res.Data))
	}
	if _, err := os.Lstat(filepath.Join(dir, "out.png")); err == nil {
		t.Fatal("API engine wrote by path")
	}
	if c.path != "POST /v1beta/models/gemini-x:generateContent" || c.key != "kunci-rahasia" {
		t.Fatalf("path %q key %q", c.path, c.key)
	}
	parts := c.body["contents"].([]any)[0].(map[string]any)["parts"].([]any)
	if len(parts) != 2 || parts[0].(map[string]any)["text"] != "orange cat" {
		t.Fatalf("parts %v", parts)
	}
	inline := parts[1].(map[string]any)["inline_data"].(map[string]any)
	if inline["mime_type"] != "image/png" || inline["data"] != base64.StdEncoding.EncodeToString(img) {
		t.Fatalf("inline %v", inline)
	}
	gc := c.body["generationConfig"].(map[string]any)
	if !reflect.DeepEqual(gc["responseModalities"], []any{"IMAGE"}) ||
		gc["imageConfig"].(map[string]any)["aspectRatio"] != "9:16" {
		t.Fatalf("generationConfig %v", gc)
	}
}

func TestGeminiDefaultModel(t *testing.T) {
	ts, c := geminiServer(t, 200, imageResp(t, "inlineData", pngBytes(t)))
	dir := t.TempDir()
	res, err := Gemini{BaseURL: ts.URL, Key: "k"}.Generate(context.Background(), Request{Prompt: "p", Size: "1080x1080", Out: filepath.Join(dir, "o.png")})
	if err != nil || res.Model != DefaultGeminiModel || c.path != "POST /v1beta/models/"+DefaultGeminiModel+":generateContent" {
		t.Fatalf("res %+v err %v path %q", res, err, c.path)
	}
}

func TestGeminiWritesImage(t *testing.T) {
	img := pngBytes(t)
	for _, field := range []string{"inlineData", "inline_data"} {
		ts, _ := geminiServer(t, 200, imageResp(t, field, img))
		out := filepath.Join(t.TempDir(), "o.png")
		res, err := (Gemini{BaseURL: ts.URL, Key: "k"}).Generate(context.Background(), Request{Prompt: "p", Size: "1080x1920", Out: out})
		if err != nil {
			t.Fatalf("%s: %v", field, err)
		}
		if !bytes.Equal(res.Data, img) || res.Mime != "image/png" {
			t.Fatalf("%s: returned %d bytes, %q", field, len(res.Data), res.Mime)
		}
		if _, err := os.Lstat(out); err == nil {
			t.Fatalf("%s: wrote by path", field)
		}
	}
}

func TestGeminiRejectsNonImageRef(t *testing.T) {
	ts, c := geminiServer(t, 200, imageResp(t, "inlineData", pngBytes(t)))
	_, err := Gemini{BaseURL: ts.URL, Key: "k"}.Generate(context.Background(), Request{Prompt: "p", Size: "1080x1920", RefData: [][]byte{[]byte("teks")}})
	var ie InputError
	if !errors.As(err, &ie) || c.path != "" {
		t.Fatalf("err %v called %q", err, c.path)
	}
}

func TestGeminiNoImage(t *testing.T) {
	long := strings.Repeat("x", 500)
	ts, _ := geminiServer(t, 200, `{"candidates":[{"content":{"parts":[{"text":"sorry, cannot `+long+`"}]}}]}`)
	out := filepath.Join(t.TempDir(), "o.png")
	_, err := Gemini{BaseURL: ts.URL, Key: "k"}.Generate(context.Background(), Request{Prompt: "p", Size: "1080x1920", Out: out})
	var pe ProviderError
	if !errors.As(err, &pe) || !strings.Contains(err.Error(), "Gemini did not return an image") ||
		!strings.Contains(err.Error(), "sorry, cannot") || len(err.Error()) > 300 {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("out written")
	}
}

func TestGeminiErrorsHideKey(t *testing.T) {
	const key = "AIza-very-secret"
	ts, _ := geminiServer(t, 403, `{"error":{"code":403,"message":"forbidden `+key+`"}}`)
	_, err := Gemini{BaseURL: ts.URL, Key: key}.Generate(context.Background(), Request{Prompt: "p", Size: "1080x1920", Out: filepath.Join(t.TempDir(), "o.png")})
	var pe ProviderError
	if !errors.As(err, &pe) || err.Error() != "the Gemini key was rejected" {
		t.Fatalf("err %v", err)
	}
	ts, _ = geminiServer(t, 400, `{"error":{"code":400,"message":"API key `+key+` not valid `+strings.Repeat("y", 400)+`"}}`)
	_, err = Gemini{BaseURL: ts.URL, Key: key}.Generate(context.Background(), Request{Prompt: "p", Size: "1080x1920", Out: filepath.Join(t.TempDir(), "o.png")})
	if !errors.As(err, &pe) || strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), "400") ||
		!strings.Contains(err.Error(), "not valid") || len(err.Error()) > 300 {
		t.Fatalf("err %v", err)
	}
}

func TestGeminiNoRedirectWithKey(t *testing.T) {
	var leaked string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked = r.Header.Get("x-goog-api-key")
	}))
	defer other.Close()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/x", http.StatusTemporaryRedirect)
	}))
	defer ts.Close()
	_, err := Gemini{BaseURL: ts.URL, Key: "k"}.Generate(context.Background(), Request{Prompt: "p", Size: "1080x1920", Out: filepath.Join(t.TempDir(), "o.png")})
	if err == nil || leaked != "" {
		t.Fatalf("err %v leaked %q", err, leaked)
	}
}

func TestOpenAIEngineB64AndSameHostURL(t *testing.T) {
	img := pngBytes(t)
	var auth []string
	var body map[string]any
	mode := "b64"
	// Same 127.0.0.1, another port: a different host:port, never fetched.
	foreignHits := 0
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreignHits++
		w.Write(img)
	}))
	defer foreign.Close()
	foreignHost := strings.TrimPrefix(foreign.URL, "http://")
	var ts *httptest.Server
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/files/x.png" {
			w.Write(img)
			return
		}
		if r.Method != "POST" || r.URL.Path != "/v1/images/generations" {
			http.Error(w, "nope", 404)
			return
		}
		auth = append(auth, r.Header.Get("Authorization"))
		b, _ := io.ReadAll(r.Body)
		body = nil
		_ = json.Unmarshal(b, &body)
		switch mode {
		case "b64":
			fmt.Fprintf(w, `{"data":[{"b64_json":%q}]}`, base64.StdEncoding.EncodeToString(img))
		case "url":
			fmt.Fprintf(w, `{"data":[{"url":%q}]}`, ts.URL+"/files/x.png")
		case "relurl":
			fmt.Fprint(w, `{"data":[{"url":"/files/x.png"}]}`)
		case "foreign":
			fmt.Fprintf(w, `{"data":[{"url":%q}]}`, foreign.URL+"/x.png")
		}
	}))
	defer ts.Close()
	dir := t.TempDir()
	var last Result
	gen := func(key, model string) error {
		var err error
		last, err = OpenAI{BaseURL: ts.URL, Key: key}.Generate(context.Background(), Request{Prompt: "anjing", Size: "1024x1024", Out: filepath.Join(dir, "o.png"), Model: model})
		return err
	}
	check := func(what string) {
		t.Helper()
		if !bytes.Equal(last.Data, img) || last.Mime != "image/png" {
			t.Fatalf("%s: returned %d bytes %q", what, len(last.Data), last.Mime)
		}
		if _, err := os.Lstat(filepath.Join(dir, "o.png")); err == nil {
			t.Fatalf("%s: wrote by path", what)
		}
	}
	if err := gen("sk-test", "gpt-image-1"); err != nil {
		t.Fatal(err)
	}
	check("b64")
	if auth[0] != "Bearer sk-test" || body["model"] != "gpt-image-1" || body["prompt"] != "anjing" ||
		body["size"] != "1024x1024" || body["response_format"] != "b64_json" {
		t.Fatalf("auth %q body %v", auth, body)
	}
	if err := gen("", ""); err != nil {
		t.Fatal(err)
	}
	if auth[1] != "" {
		t.Fatalf("Authorization without key: %q", auth[1])
	}
	if _, ok := body["model"]; ok {
		t.Fatalf("empty model sent: %v", body)
	}
	mode = "url"
	if err := gen("", ""); err != nil {
		t.Fatal(err)
	}
	check("url")
	mode = "relurl"
	if err := gen("", ""); err != nil {
		t.Fatal(err)
	}
	check("relurl")
	mode = "foreign"
	err := gen("", "")
	var pe ProviderError
	if !errors.As(err, &pe) || !strings.Contains(err.Error(), foreignHost) {
		t.Fatalf("foreign url: %v", err)
	}
	if foreignHits != 0 || last.Data != nil {
		t.Fatalf("foreign host fetched %d times", foreignHits)
	}
}

// TestOpenAISameHostDownloadKey: with KeyOnSameHostDownload the same-host
// image download carries the key (the embedded bridge needs it); without it
// the download stays keyless.
func TestOpenAISameHostDownloadKey(t *testing.T) {
	img := pngBytes(t)
	const key = "bridge-key-123456"
	var dlAuth []string
	var ts *httptest.Server
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bridge/v1/media/abc" {
			dlAuth = append(dlAuth, r.Header.Get("Authorization"))
			w.Write(img)
			return
		}
		fmt.Fprintf(w, `{"data":[{"url":%q}]}`, ts.URL+"/bridge/v1/media/abc")
	}))
	defer ts.Close()
	for _, on := range []bool{true, false} {
		res, err := OpenAI{BaseURL: ts.URL + "/bridge", Key: key, KeyOnSameHostDownload: on}.Generate(context.Background(), Request{Prompt: "p", Size: "1024x1024"})
		if err != nil || !bytes.Equal(res.Data, img) {
			t.Fatalf("on=%v: %v (%d bytes)", on, err, len(res.Data))
		}
	}
	if len(dlAuth) != 2 || dlAuth[0] != "Bearer "+key || dlAuth[1] != "" {
		t.Fatalf("download auth %q", dlAuth)
	}
}

// TestOpenAISameHostDownloadErrorHidesKey: a failed keyed download never
// shows the key.
func TestOpenAISameHostDownloadErrorHidesKey(t *testing.T) {
	const key = "bridge-key-123456"
	var ts *httptest.Server
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/bridge/v1/media/") {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, "bad key "+key)
			return
		}
		fmt.Fprintf(w, `{"data":[{"url":%q}]}`, ts.URL+"/bridge/v1/media/"+key)
	}))
	defer ts.Close()
	_, err := OpenAI{BaseURL: ts.URL + "/bridge", Key: key, KeyOnSameHostDownload: true}.Generate(context.Background(), Request{Prompt: "p", Size: "1024x1024"})
	if err == nil || strings.Contains(err.Error(), key) {
		t.Fatalf("err %v", err)
	}
}

func TestOpenAIErrorStatus(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":{"message":"Incorrect API key provided: sk-abc"}}`)
	}))
	defer ts.Close()
	_, err := OpenAI{BaseURL: ts.URL, Key: "sk-abc"}.Generate(context.Background(), Request{Prompt: "p", Size: "1024x1024", Out: filepath.Join(t.TempDir(), "o.png")})
	if err == nil || err.Error() != "the OpenAI key was rejected" {
		t.Fatalf("err %v", err)
	}
}

func TestOpenAIEngineRejectsRefs(t *testing.T) {
	called := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer ts.Close()
	for _, req := range []Request{
		{Prompt: "p", Refs: []string{"/x/ref.png"}, Size: "1024x1024"},
		{Prompt: "p", RefData: [][]byte{pngBytes(t)}, Size: "1024x1024"},
	} {
		_, err := OpenAI{BaseURL: ts.URL}.Generate(context.Background(), req)
		var ie InputError
		if !errors.As(err, &ie) || err.Error() != "this engine does not support reference images; use the gemini or codex-cli engine" || called {
			t.Fatalf("err %v called %v", err, called)
		}
	}
}

func TestTokenize(t *testing.T) {
	for in, want := range map[string][]string{
		`a b  c`:                {"a", "b", "c"},
		`a "b c" 'd e'`:         {"a", "b c", "d e"},
		`x"y z"w`:               {"xy zw"},
		`a\ b`:                  {"a b"},
		`"a \"q\" b"`:           {`a "q" b`},
		`'a \ b'`:               {`a \ b`},
		`'' ""`:                 {"", ""},
		"  lead\ttab\nnl  ":     {"lead", "tab", "nl"},
		`-C {dir} {refs_flags}`: {"-C", "{dir}", "{refs_flags}"},
	} {
		got, err := Tokenize(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Tokenize(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{`a "b`, `a 'b`, `a \`} {
		if _, err := Tokenize(bad); err == nil {
			t.Errorf("Tokenize(%q) accepted", bad)
		}
	}
}

func TestCLITemplateExpandsRefs(t *testing.T) {
	req := Request{Prompt: `cute "cat"; $(rm -rf /)`, Refs: []string{"/p/a b.png", "/p/c.png"}, Size: "1080x1920", Out: "/p/visual/o.png", Dir: "/p"}
	got, err := Expand(CodexTemplate, req)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"codex", "exec", "--skip-git-repo-check", "--ephemeral", "-s", "workspace-write", "-C", "/p",
		"-i", "/p/a b.png", "-i", "/p/c.png", "--",
		`Create an image with your image-generation tool: cute "cat"; $(rm -rf /). Size/aspect ratio 1080x1920. Save the result as a PNG file at /p/visual/o.png. Reply with only the file path.`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	req.Refs = nil
	got, _ = Expand(CodexTemplate, req)
	if len(got) != len(want)-4 || got[8] != "--" || got[9] != want[13] {
		t.Fatalf("no refs: %q", got)
	}
	// A value that looks like a placeholder is not expanded again.
	got, _ = Expand(`gen {prompt} {out}`, Request{Prompt: "{out}", Out: "/o.png"})
	if !reflect.DeepEqual(got, []string{"gen", "{out}", "/o.png"}) {
		t.Fatalf("double expansion: %q", got)
	}
	// The program itself never comes from a placeholder.
	if _, err := Expand(`{prompt} x`, Request{Prompt: "rm"}); err == nil {
		t.Fatal("placeholder program accepted")
	}
	// A value that would start an argument with "-" is refused.
	var ie InputError
	if _, err := Expand(`gen {prompt} {out}`, Request{Prompt: "-rf", Out: "/o.png"}); !errors.As(err, &ie) || err.Error() != `prompt cannot start with "-"` {
		t.Fatalf("dash prompt: %v", err)
	}
	if _, err := Expand(`gen --p={prompt} {out}`, Request{Prompt: "-rf", Out: "/o.png"}); err != nil {
		t.Fatalf("dash prompt inside a token: %v", err)
	}
	if _, err := Expand(`gen {prompt} {out}`, Request{Prompt: "p", Out: "-o.png"}); !errors.As(err, &ie) {
		t.Fatalf("dash out: %v", err)
	}
	if _, err := Expand(`gen -C {dir} {out}`, Request{Prompt: "p", Out: "/o.png", Dir: "-d"}); !errors.As(err, &ie) {
		t.Fatalf("dash dir: %v", err)
	}
	if _, err := Expand(CodexTemplate, Request{Prompt: "-x", Out: "/o.png", Dir: "/p"}); err != nil {
		t.Fatalf("codex template, dash prompt mid-token: %v", err)
	}
}

// fakeTool writes a script that records its argv (one per line) in
// <dir>/argv and, unless mode says otherwise, copies a PNG to the path after
// --out.
func fakeTool(t *testing.T, mode string) (string, string) {
	t.Helper()
	needsSh(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "fixture.png"), pngBytes(t), 0o644)
	script := filepath.Join(dir, "gen.sh")
	body := `#!/bin/sh
for a in "$@"; do printf '%s\n' "$a" >> "` + dir + `/argv"; done
env > "` + dir + `/env"
out=""
while [ $# -gt 0 ]; do if [ "$1" = "--out" ]; then out="$2"; fi; shift; done
`
	switch mode {
	case "png":
		body += `cp "` + dir + `/fixture.png" "$out"` + "\n"
	case "text":
		body += `echo "not an image" > "$out"` + "\n"
	case "fail":
		body += "echo 'kuota habis' >&2\nexit 3\n"
	case "symlink":
		body += `ln -sf "` + dir + `/fixture.png" "$out"` + "\n"
	}
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script, dir
}

func TestCLITemplateNoInjection(t *testing.T) {
	script, dir := fakeTool(t, "png")
	pwned := filepath.Join(dir, "pwned")
	prompt := `a"; touch ` + pwned + `; echo "` + " $(touch " + pwned + "2) `touch " + pwned + "3`\nline2 'q'"
	work := t.TempDir()
	out := filepath.Join(work, "o.png")
	_, err := CLI{Command: script + ` --prompt {prompt} --size {size} --out {out}`}.Generate(context.Background(),
		Request{Prompt: prompt, Size: "1080x1920", Out: out, Dir: work})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{pwned, pwned + "2", pwned + "3"} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("%s created", p)
		}
	}
	argv, _ := os.ReadFile(filepath.Join(dir, "argv"))
	want := "--prompt\n" + prompt + "\n--size\n1080x1920\n--out\n" + out + "\n"
	if string(argv) != want {
		t.Fatalf("argv\n%q\nwant\n%q", argv, want)
	}
}

func TestCLIEnvDropsOpenace(t *testing.T) {
	t.Setenv("OPENACE_TOKEN", "tok")
	t.Setenv("OPENACE_SESSION", "s")
	t.Setenv("KEEP_ME", "yes")
	script, dir := fakeTool(t, "png")
	work := t.TempDir()
	if _, err := (CLI{Command: script + " --out {out}"}).Generate(context.Background(), Request{Prompt: "p", Out: filepath.Join(work, "o.png"), Dir: work}); err != nil {
		t.Fatal(err)
	}
	env, _ := os.ReadFile(filepath.Join(dir, "env"))
	if strings.Contains(string(env), "OPENACE_") || !strings.Contains(string(env), "KEEP_ME=yes") {
		t.Fatalf("env %s", env)
	}
}

func TestCLIRunsInDir(t *testing.T) {
	needsSh(t)
	work := t.TempDir()
	_, err := CLI{Command: `/bin/sh -c 'pwd > where; cp "$0" o.png' ` + writeFixture(t)}.Generate(context.Background(),
		Request{Prompt: "p", Out: filepath.Join(work, "o.png"), Dir: work})
	if err != nil {
		t.Fatal(err)
	}
	where, _ := os.ReadFile(filepath.Join(work, "where"))
	real, _ := filepath.EvalSymlinks(work)
	if got := strings.TrimSpace(string(where)); got != work && got != real {
		t.Fatalf("pwd %q", got)
	}
}

func writeFixture(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f.png")
	os.WriteFile(p, pngBytes(t), 0o644)
	return p
}

func TestCLIOutputMissing(t *testing.T) {
	script, _ := fakeTool(t, "none")
	work := t.TempDir()
	_, err := CLI{Command: script + " --out {out}"}.Generate(context.Background(), Request{Prompt: "p", Out: filepath.Join(work, "o.png"), Dir: work})
	if !errors.Is(err, ErrNoOutput) || err.Error() != "the image engine produced no file" {
		t.Fatalf("err %v", err)
	}
}

func TestCLIRejectsSymlinkOutput(t *testing.T) {
	script, _ := fakeTool(t, "symlink")
	work := t.TempDir()
	_, err := CLI{Command: script + " --out {out}"}.Generate(context.Background(), Request{Prompt: "p", Out: filepath.Join(work, "o.png"), Dir: work})
	if !errors.Is(err, ErrNoOutput) {
		t.Fatalf("err %v", err)
	}
}

func TestCLIReturnsBytes(t *testing.T) {
	script, dir := fakeTool(t, "png")
	work := t.TempDir()
	res, err := CLI{Command: script + " --out {out}"}.Generate(context.Background(), Request{Prompt: "p", Out: filepath.Join(work, "o.png"), Dir: work})
	want, _ := os.ReadFile(filepath.Join(dir, "fixture.png"))
	if err != nil || !bytes.Equal(res.Data, want) || res.Mime != "image/png" {
		t.Fatalf("err %v %d bytes %q", err, len(res.Data), res.Mime)
	}
}

func TestCLIRejectsNonImage(t *testing.T) {
	script, _ := fakeTool(t, "text")
	work := t.TempDir()
	_, err := CLI{Command: script + " --out {out}"}.Generate(context.Background(), Request{Prompt: "p", Out: filepath.Join(work, "o.png"), Dir: work})
	if !errors.Is(err, ErrNoOutput) {
		t.Fatalf("err %v", err)
	}
}

func TestCLIExitFailure(t *testing.T) {
	script, _ := fakeTool(t, "fail")
	work := t.TempDir()
	_, err := CLI{Command: script + " --out {out}"}.Generate(context.Background(), Request{Prompt: "p", Out: filepath.Join(work, "o.png"), Dir: work})
	var pe ProviderError
	if !errors.As(err, &pe) || !strings.Contains(err.Error(), "kuota habis") {
		t.Fatalf("err %v", err)
	}
	_, err = CLI{Command: "/no/such/tool {out}"}.Generate(context.Background(), Request{Prompt: "p", Out: filepath.Join(work, "o.png"), Dir: work})
	if !errors.As(err, &pe) {
		t.Fatalf("missing tool: %v", err)
	}
}

func TestReadImageFile(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "g.png")
	img := pngBytes(t)
	os.WriteFile(good, img, 0o644)
	if b, mime, err := ReadImageFile(good); err != nil || !bytes.Equal(b, img) || mime != "image/png" {
		t.Fatalf("good: %d %q %v", len(b), mime, err)
	}
	bad := filepath.Join(dir, "b.png")
	os.WriteFile(bad, []byte("no"), 0o644)
	link := filepath.Join(dir, "l.png")
	os.Symlink(good, link)
	for _, p := range []string{bad, link, filepath.Join(dir, "missing.png"), dir} {
		if _, _, err := ReadImageFile(p); !errors.Is(err, ErrNoOutput) {
			t.Errorf("ReadImageFile(%s) = %v", p, err)
		}
	}
}

func TestBuiltins(t *testing.T) {
	b := Builtins()
	ids := map[string]bool{}
	defaults := 0
	for _, e := range b {
		ids[e.ID] = true
		if e.IsDefault {
			defaults++
		}
	}
	if len(b) != 3 || !ids["gemini"] || !ids["codex-cli"] || !ids["gemini-bridge"] || defaults != 1 || !b[0].IsDefault || b[0].ID != "gemini" {
		t.Fatalf("builtins %+v", b)
	}
	for _, e := range b {
		switch e.ID {
		case "gemini":
			if e.Kind != "api" || e.Provider != "gemini" || e.Model != "gemini-3.1-flash-image-preview" {
				t.Fatalf("%+v", e)
			}
		case "codex-cli":
			if e.Kind != "cli" || e.Command != CodexTemplate {
				t.Fatalf("%+v", e)
			}
		case "gemini-bridge":
			// No model: the bridge's own default (gemini-4-neon) applies
			// until the owner sets one.
			if e.Name != "Antigravity bridge (local)" || e.Kind != "api" || e.Provider != "openai" || e.BaseURL != "" || e.Model != "" {
				t.Fatalf("%+v", e)
			}
		}
	}
}

// TestUpgradeBuiltinsAddsDashDash: a codex-cli command still equal to either
// old seed (without "--", or with the Indonesian prompt) is upgraded; an
// owner's own command is kept.
func TestUpgradeBuiltinsAddsDashDash(t *testing.T) {
	ctx := context.Background()
	for _, oldCmd := range []string{oldCodexTemplate, oldCodexTemplateID} {
		st, err := store.Open(filepath.Join(t.TempDir(), "o.db"))
		if err != nil {
			t.Fatal(err)
		}
		old := Builtins()
		old[1].Command = oldCmd
		if err := st.SeedImageEngines(ctx, old); err != nil {
			t.Fatal(err)
		}
		if err := UpgradeBuiltins(ctx, st); err != nil {
			t.Fatal(err)
		}
		if e, _ := st.GetImageEngine(ctx, "codex-cli"); e.Command != CodexTemplate {
			t.Fatalf("not upgraded: %q", e.Command)
		}
		e, _ := st.GetImageEngine(ctx, "codex-cli")
		e.Command = "mytool {prompt} {out}"
		if err := st.PutImageEngine(ctx, e); err != nil {
			t.Fatal(err)
		}
		if err := UpgradeBuiltins(ctx, st); err != nil {
			t.Fatal(err)
		}
		if e, _ := st.GetImageEngine(ctx, "codex-cli"); e.Command != "mytool {prompt} {out}" {
			t.Fatalf("owner's command replaced: %q", e.Command)
		}
		st.Close()
	}
}

// TestUpgradeBuiltinsRenamesBridge: a gemini-bridge row still named
// "Gemini Bridge (lokal)" or "Gemini Bridge (local)" is renamed; an owner's
// own name is kept.
func TestUpgradeBuiltinsRenamesBridge(t *testing.T) {
	ctx := context.Background()
	for _, oldName := range []string{"Gemini Bridge (lokal)", "Gemini Bridge (local)"} {
		st, err := store.Open(filepath.Join(t.TempDir(), "o.db"))
		if err != nil {
			t.Fatal(err)
		}
		old := Builtins()
		old[2].Name = oldName
		if err := st.SeedImageEngines(ctx, old); err != nil {
			t.Fatal(err)
		}
		if err := UpgradeBuiltins(ctx, st); err != nil {
			t.Fatal(err)
		}
		if e, _ := st.GetImageEngine(ctx, "gemini-bridge"); e.Name != "Antigravity bridge (local)" {
			t.Fatalf("%q not renamed: %q", oldName, e.Name)
		}
		e, _ := st.GetImageEngine(ctx, "gemini-bridge")
		e.Name = "My bridge"
		if err := st.PutImageEngine(ctx, e); err != nil {
			t.Fatal(err)
		}
		if err := UpgradeBuiltins(ctx, st); err != nil {
			t.Fatal(err)
		}
		if e, _ := st.GetImageEngine(ctx, "gemini-bridge"); e.Name != "My bridge" {
			t.Fatalf("owner's name replaced: %q", e.Name)
		}
		st.Close()
	}
}

func TestImageAccountFault(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   apifault.Kind
		msg    string
	}{
		{429, `{"error":{"code":429,"status":"RESOURCE_EXHAUSTED","message":"Quota exceeded for metric: generate_requests_per_day"}}`, apifault.Quota, "Gemini replied 429: Quota exceeded for metric: generate_requests_per_day"},
		{429, `{"error":{"code":429,"status":"RESOURCE_EXHAUSTED","message":"slow down"}}`, apifault.Rate, "Gemini replied 429: slow down"},
		{429, geminiQuotaBody("GenerateRequestsPerMinutePerProjectPerModel-FreeTier"), apifault.Rate, ""},
		{429, geminiQuotaBody("GenerateRequestsPerDayPerProjectPerModel-FreeTier"), apifault.Quota, ""},
		{403, `{"error":{"code":403,"message":"forbidden"}}`, apifault.Refused, "the Gemini key was rejected"},
		{400, `{"error":{"code":400,"message":"bad prompt"}}`, apifault.None, "Gemini replied 400: bad prompt"},
		{500, `{"error":{"code":500,"message":"boom"}}`, apifault.None, "Gemini replied 500: boom"},
	}
	for _, tc := range cases {
		ts, _ := geminiServer(t, tc.status, tc.body)
		_, err := Gemini{BaseURL: ts.URL, Key: "AIza-very-secret"}.Generate(context.Background(), Request{Prompt: "p", Size: "1080x1920", Out: filepath.Join(t.TempDir(), "o.png")})
		var f apifault.Faulter
		var pe ProviderError
		if !errors.As(err, &f) || f.AccountFault() != tc.want || !errors.As(err, &pe) || (tc.msg != "" && (pe.Msg != tc.msg || err.Error() != tc.msg)) {
			t.Errorf("%d: %v", tc.status, err)
		}
	}
	// OpenAI: a 429 for an exhausted plan is a quota fault.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(429)
		io.WriteString(w, `{"error":{"message":"You exceeded your current quota","type":"insufficient_quota","code":"insufficient_quota"}}`)
	}))
	defer ts.Close()
	_, err := OpenAI{BaseURL: ts.URL, Key: "sk-abc"}.Generate(context.Background(), Request{Prompt: "p", Size: "1024x1024", Out: filepath.Join(t.TempDir(), "o.png")})
	var f apifault.Faulter
	if !errors.As(err, &f) || f.AccountFault() != apifault.Quota {
		t.Fatalf("openai: %v", err)
	}
}

// geminiQuotaBody is a Gemini 429 as it really comes: the same message for
// every limit, with the limit named only in the QuotaFailure violation.
func geminiQuotaBody(quotaID string) string {
	return `{"error":{"code":429,"message":"You exceeded your current quota, please check your plan and billing details. For more information on this error, head to: https://ai.google.dev/gemini-api/docs/rate-limits.","status":"RESOURCE_EXHAUSTED","details":[{"@type":"type.googleapis.com/google.rpc.QuotaFailure","violations":[{"quotaMetric":"generativelanguage.googleapis.com/generate_content_free_tier_requests","quotaId":"` + quotaID + `","quotaValue":"15"}]},{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"26s"}]}}`
}
