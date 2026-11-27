package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"openace/internal/store"
)

// exportProduction stores a production titled title whose folder holds
// files (relative path -> content) and returns its ID and folder.
func exportProduction(t *testing.T, e *testEnv, title string, files map[string]string) (string, string) {
	t.Helper()
	ctx := context.Background()
	p, err := e.st.CreateProduction(ctx, store.Production{Title: title, Language: "id", Status: "done"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := e.st.SetProductionDir(ctx, p.ID, dir); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		abs := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return p.ID, dir
}

const testManifest = `{"platform":"youtube-shorts","files":[{"name":"video.mp4","bytes":9}],"seconds":22,"srt":false,"packedAt":"2026-11-22T10:00:00Z"}`

// unsafeNames are legal macOS file names that are not safe flat names in a
// zip: a Windows path traversal, a dot file and a control character.
var unsafeNames = []string{`..\..\x.bat`, ".hidden", "a\x01b.txt"}

// exportLayout is a youtube-shorts package with a symlink leading out of the
// production, a subfolder and files with unsafe names, an instagram package
// without a manifest, and a tiktok folder that is a symlink.
func exportLayout(t *testing.T, e *testEnv) (string, string) {
	t.Helper()
	id, dir := exportProduction(t, e, "Judul Uji: Halo Dunia!", map[string]string{
		"export/youtube-shorts/files.json": testManifest,
		"export/youtube-shorts/video.mp4":  "mp4-bytes",
		"export/youtube-shorts/post.json":  `{"title":"Halo","description":"d","tags":["a"]}`,
		"export/youtube-shorts/sub/x.txt":  "nested",
		"export/instagram/caption.txt":     "halo #a",
		"elsewhere/real/secret.txt":        "not in package",
	})
	outside := filepath.Join(t.TempDir(), "id_rsa")
	if err := os.WriteFile(outside, []byte("PRIVATE KEY"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "export/youtube-shorts/leak")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "elsewhere/real"), filepath.Join(dir, "export/tiktok")); err != nil {
		t.Fatal(err)
	}
	for _, name := range unsafeNames {
		if runtime.GOOS == "windows" && strings.ContainsAny(name, "\\\x01") {
			continue // not a legal file name on Windows
		}
		if err := os.WriteFile(filepath.Join(dir, "export/youtube-shorts", name), []byte("UNSAFE"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return id, dir
}

func TestExportList(t *testing.T) {
	e := newEnv(t)
	id, _ := exportLayout(t, e)
	code, body := e.do(t, "GET", "/api/productions/"+id+"/export", nil)
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	var out struct {
		Packages []struct {
			Platform string          `json:"platform"`
			Manifest json.RawMessage `json:"manifest"`
			Files    []struct {
				Name  string `json:"name"`
				Bytes int64  `json:"bytes"`
			} `json:"files"`
		} `json:"packages"`
		Uploads []json.RawMessage `json:"uploads"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	if out.Uploads == nil || len(out.Uploads) != 0 {
		t.Fatalf("uploads %s", body)
	}
	if len(out.Packages) != 2 || out.Packages[0].Platform != "youtube-shorts" || out.Packages[1].Platform != "instagram" {
		t.Fatalf("packages %s", body)
	}
	yt := out.Packages[0]
	var names []string
	for _, f := range yt.Files {
		names = append(names, f.Name)
		if f.Name == "video.mp4" && f.Bytes != 9 {
			t.Fatalf("video bytes %d", f.Bytes)
		}
	}
	if !slices.Equal(names, []string{"files.json", "post.json", "video.mp4"}) {
		t.Fatalf("files %v", names)
	}
	var man struct {
		Platform string  `json:"platform"`
		Seconds  float64 `json:"seconds"`
	}
	if err := json.Unmarshal(yt.Manifest, &man); err != nil || man.Platform != "youtube-shorts" || man.Seconds != 22 {
		t.Fatalf("manifest %s", yt.Manifest)
	}
	if string(out.Packages[1].Manifest) != "null" || len(out.Packages[1].Files) != 1 {
		t.Fatalf("instagram %s", body)
	}
	if strings.Contains(string(body), "leak") || strings.Contains(string(body), "PRIVATE") {
		t.Fatalf("symlink listed: %s", body)
	}
	if strings.Contains(string(body), "x.bat") || strings.Contains(string(body), "hidden") || strings.Contains(string(body), "b.txt") {
		t.Fatalf("unsafe name listed: %s", body)
	}

	if code, _ := e.do(t, "GET", "/api/productions/nope/export", nil); code != 404 {
		t.Fatalf("unknown production %d", code)
	}
}

func TestExportZip(t *testing.T) {
	e := newEnv(t)
	id, dir := exportLayout(t, e)
	if err := os.MkdirAll(filepath.Join(dir, "export/facebook"), 0o755); err != nil {
		t.Fatal(err)
	}

	res, err := e.ts.Client().Get(e.ts.URL + "/api/productions/" + id + "/export/youtube-shorts/zip")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("%d %s", res.StatusCode, buf.String())
	}
	if ct := res.Header.Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("content type %q", ct)
	}
	if cd := res.Header.Get("Content-Disposition"); cd != `attachment; filename="judul-uji-halo-dunia-youtube-shorts.zip"` {
		t.Fatalf("disposition %q", cd)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		_, _ = b.ReadFrom(rc)
		rc.Close()
		got[f.Name] = b.String()
	}
	if len(got) != 3 || got["video.mp4"] != "mp4-bytes" || got["files.json"] != testManifest || got["post.json"] == "" {
		t.Fatalf("zip entries %v", got)
	}
	if strings.Contains(buf.String(), "PRIVATE KEY") {
		t.Fatal("symlink target zipped")
	}
	for _, name := range unsafeNames {
		if _, ok := got[name]; ok {
			t.Fatalf("unsafe name %q zipped", name)
		}
	}

	for _, c := range []struct {
		path string
		code int
		msg  string
	}{
		{"/export/myspace/zip", 400, ""},
		{"/export/facebook/zip", 404, "package does not exist yet"}, // empty folder
		{"/export/tiktok/zip", 404, "package does not exist yet"},   // symlinked folder
	} {
		code, body := e.do(t, "GET", "/api/productions/"+id+c.path, nil)
		if code != c.code || !strings.Contains(string(body), c.msg) {
			t.Fatalf("%s: %d %s", c.path, code, body)
		}
	}
	id2, _ := exportProduction(t, e, "", nil)
	if code, body := e.do(t, "GET", "/api/productions/"+id2+"/export/instagram/zip", nil); code != 404 || !strings.Contains(string(body), "package does not exist yet") {
		t.Fatalf("missing folder: %d %s", code, body)
	}
}

func TestSafePackageName(t *testing.T) {
	for _, name := range []string{"video.mp4", "slide-01.png", "title.txt", "files.json", "subtitles.srt", "a_b.TXT"} {
		if !safePackageName(name) {
			t.Errorf("%q refused", name)
		}
	}
	for _, name := range append([]string{"", ".", "..", "-x", "a b", "a/b", "é.txt", "x.txt\n"}, unsafeNames...) {
		if safePackageName(name) {
			t.Errorf("%q accepted", name)
		}
	}
}

func TestTitleSlug(t *testing.T) {
	for in, want := range map[string]string{
		"":                             "production",
		"!!!":                          "production",
		"Judul Uji: Halo Dunia!":       "judul-uji-halo-dunia",
		"Ünïcode  Test--2":             "n-code-test-2",
		strings.Repeat("ab", 40):       strings.Repeat("ab", 30),
		strings.Repeat("a", 59) + " b": strings.Repeat("a", 59),
	} {
		if got := titleSlug(in); got != want {
			t.Errorf("titleSlug(%q) = %q, want %q", in, got, want)
		}
	}
}
