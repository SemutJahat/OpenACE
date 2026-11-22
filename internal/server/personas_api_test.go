package server

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func personaEnv(t *testing.T) (*prodEnv, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "personas")
	e := newProdEnv(t, map[string]string{"": sleepScript}, func(c *Config) { c.PersonasRoot = root })
	return e, root
}

type personaResp struct {
	ID, Name, Description string
	Identity              map[string]any
	Logo                  bool
}

func putLogo(t *testing.T, e *testEnv, id, name string, content []byte) (int, []byte, http.Header) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="`+name+`"`)
	h.Set("Content-Type", "application/octet-stream")
	pw, _ := mw.CreatePart(h)
	pw.Write(content)
	mw.Close()
	req, _ := http.NewRequest("PUT", e.ts.URL+"/api/personas/"+id+"/logo", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, out, res.Header
}

func newPersona(t *testing.T, e *testEnv) personaResp {
	t.Helper()
	code, body := e.do(t, "POST", "/api/personas", map[string]any{"name": "Toko", "identity": map[string]any{}})
	var p personaResp
	if code != 201 || json.Unmarshal(body, &p) != nil {
		t.Fatalf("create: %d %s", code, body)
	}
	return p
}

var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 20)...)

func TestPersonaRoutes(t *testing.T) {
	e, root := personaEnv(t)
	code, body := e.do(t, "POST", "/api/personas", map[string]any{"name": " Toko ", "description": "d",
		"identity": map[string]any{"slogan": " Hai ", "bogus": "x", "colors": []map[string]string{{"name": "Utama", "hex": "f38020"}}}})
	var p personaResp
	if code != 201 || json.Unmarshal(body, &p) != nil || p.Name != "Toko" || p.Logo {
		t.Fatalf("create: %d %s", code, body)
	}
	if _, ok := p.Identity["bogus"]; ok || p.Identity["slogan"] != "Hai" {
		t.Fatalf("identity: %v", p.Identity)
	}
	if cols, _ := p.Identity["colors"].([]any); len(cols) != 1 || cols[0].(map[string]any)["hex"] != "#F38020" {
		t.Fatalf("colors: %v", p.Identity["colors"])
	}
	if code, _ = e.do(t, "POST", "/api/personas", map[string]any{"name": "X", "identity": map[string]any{"colors": []map[string]string{{"name": "a", "hex": "zzz"}}}}); code != 400 {
		t.Fatalf("bad hex: %d", code)
	}
	if code, _ = e.do(t, "POST", "/api/personas", map[string]any{"name": " "}); code != 400 {
		t.Fatalf("empty name: %d", code)
	}
	if code, _ = e.do(t, "POST", "/api/personas", map[string]any{"name": "X", "description": strings.Repeat("a", 4001)}); code != 400 {
		t.Fatalf("long description: %d", code)
	}
	var list []personaResp
	code, body = e.do(t, "GET", "/api/personas", nil)
	if json.Unmarshal(body, &list); code != 200 || len(list) != 1 {
		t.Fatalf("list: %d %s", code, body)
	}
	code, body = e.do(t, "PUT", "/api/personas/"+p.ID, map[string]any{"name": "Baru", "identity": map[string]any{"tone": "ramah"}})
	var up personaResp
	if code != 200 || json.Unmarshal(body, &up) != nil || up.Name != "Baru" || up.Identity["tone"] != "ramah" {
		t.Fatalf("put: %d %s", code, body)
	}
	if code, _ = e.do(t, "PUT", "/api/personas/nope", map[string]any{"name": "x"}); code != 404 {
		t.Fatalf("put missing: %d", code)
	}
	if code, _ = e.do(t, "GET", "/api/personas/nope", nil); code != 404 {
		t.Fatalf("get missing: %d", code)
	}
	dir := filepath.Join(root, p.ID)
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "logo.png"), pngBytes, 0o644)
	if code, _ = e.do(t, "DELETE", "/api/personas/"+p.ID, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("folder remains: %v", err)
	}
	if code, _ = e.do(t, "GET", "/api/personas/"+p.ID, nil); code != 404 {
		t.Fatalf("get after delete: %d", code)
	}
}

func TestPersonaLogo(t *testing.T) {
	e, root := personaEnv(t)
	p := newPersona(t, e.testEnv)
	code, body, _ := putLogo(t, e.testEnv, p.ID, "a.png", pngBytes)
	var got personaResp
	if code != 200 || json.Unmarshal(body, &got) != nil || !got.Logo {
		t.Fatalf("upload: %d %s", code, body)
	}
	code, body = e.do(t, "GET", "/api/personas/"+p.ID+"/logo", nil)
	if code != 200 || !bytes.Equal(body, pngBytes) {
		t.Fatalf("download: %d", code)
	}
	res, _ := http.Get(e.ts.URL + "/api/personas/" + p.ID + "/logo")
	res.Body.Close()
	if res.Header.Get("Content-Type") != "image/png" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers: %v", res.Header)
	}
	if code, _, _ = putLogo(t, e.testEnv, p.ID, "a.png", []byte("\xff\xd8\xff\xe0jpeg")); code != 400 {
		t.Fatalf("mismatch: %d", code)
	}
	if code, _, _ = putLogo(t, e.testEnv, p.ID, "a.gif", pngBytes); code != 400 {
		t.Fatalf("ext: %d", code)
	}
	big := append(append([]byte{}, pngBytes...), make([]byte, 5<<20)...)
	if code, _, _ = putLogo(t, e.testEnv, p.ID, "a.png", big); code != 413 {
		t.Fatalf("too big: %d", code)
	}
	if code, _, _ = putLogo(t, e.testEnv, "nope", "a.png", pngBytes); code != 404 {
		t.Fatalf("missing persona: %d", code)
	}
	if code, _, _ = putLogo(t, e.testEnv, p.ID, "a.svg", []byte(`<svg xmlns="x"></svg>`)); code != 200 {
		t.Fatalf("svg: %d", code)
	}
	if code, _, _ = putLogo(t, e.testEnv, p.ID, "b.png", pngBytes); code != 200 {
		t.Fatalf("png again: %d", code)
	}
	ents, _ := os.ReadDir(filepath.Join(root, p.ID))
	if len(ents) != 1 || ents[0].Name() != "logo.png" {
		t.Fatalf("files: %v", ents)
	}
}

func TestPersonaSVGLogoHeaders(t *testing.T) {
	e, _ := personaEnv(t)
	p := newPersona(t, e.testEnv)
	svg := []byte("\xef\xbb\xbf <?xml version=\"1.0\"?><svg xmlns=\"http://www.w3.org/2000/svg\"><script>alert(1)</script></svg>")
	if code, body, _ := putLogo(t, e.testEnv, p.ID, "x.svg", svg); code != 200 {
		t.Fatalf("upload: %d %s", code, body)
	}
	res, err := http.Get(e.ts.URL + "/api/personas/" + p.ID + "/logo")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.Header.Get("Content-Type") != "image/svg+xml" ||
		res.Header.Get("Content-Security-Policy") != "default-src 'none'; style-src 'unsafe-inline'" ||
		res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers: %v", res.Header)
	}
}
