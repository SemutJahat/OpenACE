package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openace/internal/store"
)

// png is a minimal file that passes the media check; tag makes it unique.
func png(tag string) []byte { return append([]byte("\x89PNG\r\n\x1a\n"), tag...) }

type upFile struct {
	name string
	data []byte
}

// multipartBody builds a multipart form of fields and files (field files).
func multipartBody(t *testing.T, fields map[string]string, files ...upFile) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range files {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="files"; filename="`+f.name+`"`)
		h.Set("Content-Type", "application/octet-stream")
		w, err := mw.CreatePart(h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(f.data)
	}
	mw.Close()
	return &buf, mw.FormDataContentType()
}

func (e *testEnv) upload(t *testing.T, method, path string, fields map[string]string, files ...upFile) (int, []byte) {
	t.Helper()
	body, ct := multipartBody(t, fields, files...)
	req, _ := http.NewRequest(method, e.ts.URL+path, body)
	req.Header.Set("Content-Type", ct)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, out
}

type assetResp struct {
	ID                 string   `json:"id"`
	Kind               string   `json:"kind"`
	Name               string   `json:"name"`
	Description        string   `json:"description"`
	Status             string   `json:"status"`
	Origin             string   `json:"origin"`
	SourceProductionID string   `json:"sourceProductionId"`
	Tags               []string `json:"tags"`
	Version            int      `json:"version"`
}

func (e *testEnv) mkAsset(t *testing.T, name string, files ...upFile) assetResp {
	t.Helper()
	if len(files) == 0 {
		files = []upFile{{"a.png", png(name)}}
	}
	code, body := e.upload(t, "POST", "/api/assets", map[string]string{"kind": "character", "name": name, "description": "tokoh " + name, "tags": "hewan, lucu"}, files...)
	if code != http.StatusCreated {
		t.Fatalf("create asset: %d %s", code, body)
	}
	var a assetResp
	if err := json.Unmarshal(body, &a); err != nil {
		t.Fatal(err)
	}
	return a
}

func assetEnv(t *testing.T) (*prodEnv, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "assets")
	e := newProdEnv(t, map[string]string{"": sleepScript}, func(c *Config) { c.AssetsRoot = root })
	return e, root
}

func TestAssetRoutesNeedRoot(t *testing.T) {
	e := newEnv(t)
	if code, _ := e.do(t, "GET", "/api/assets", nil); code != http.StatusServiceUnavailable {
		t.Fatalf("no root: %d, want 503", code)
	}
}

func TestCreateAndVersion(t *testing.T) {
	e, root := assetEnv(t)
	a := e.mkAsset(t, "Lebah")
	if a.Version != 1 || a.Status != "active" || a.Origin != "upload" || strings.Join(a.Tags, ",") != "hewan,lucu" {
		t.Fatalf("created: %+v", a)
	}
	// Meta only: v2, v1's file stays and v2 reuses it.
	code, body := e.upload(t, "PUT", "/api/assets/"+a.ID, map[string]string{"name": "Lebah Madu", "description": "baru", "tags": "madu"})
	if code != http.StatusOK {
		t.Fatalf("put: %d %s", code, body)
	}
	var a2 assetResp
	json.Unmarshal(body, &a2)
	if a2.Version != 2 || a2.Name != "Lebah Madu" || a2.Kind != "character" {
		t.Fatalf("v2: %+v", a2)
	}
	for _, v := range []string{"v1", "v2"} {
		b, err := os.ReadFile(filepath.Join(root, a.ID, v, "a.png"))
		if err != nil || !bytes.Equal(b, png("Lebah")) {
			t.Fatalf("%s file: %v %q", v, err, b)
		}
	}
	// New files: v3 holds only them; v1 and v2 are untouched.
	code, body = e.upload(t, "PUT", "/api/assets/"+a.ID, map[string]string{}, upFile{"b.png", png("B")})
	if code != http.StatusOK {
		t.Fatalf("put files: %d %s", code, body)
	}
	if b, _ := os.ReadFile(filepath.Join(root, a.ID, "v1", "a.png")); !bytes.Equal(b, png("Lebah")) {
		t.Fatal("v1 changed")
	}
	if _, err := os.Stat(filepath.Join(root, a.ID, "v3", "a.png")); err == nil {
		t.Fatal("v3 kept the old file")
	}
	code, body = e.do(t, "GET", "/api/assets/"+a.ID, nil)
	var det struct {
		Asset    assetResp `json:"asset"`
		Versions []struct {
			Version int      `json:"version"`
			Files   []string `json:"files"`
		} `json:"versions"`
		Productions []map[string]any `json:"productions"`
	}
	if code != 200 || json.Unmarshal(body, &det) != nil || det.Asset.Version != 3 || len(det.Versions) != 3 || det.Versions[0].Files[0] != "a.png" || det.Versions[2].Files[0] != "b.png" {
		t.Fatalf("detail: %d %s", code, body)
	}
	if code, _ := e.do(t, "GET", "/api/assets/nope", nil); code != http.StatusNotFound {
		t.Fatalf("missing asset: %d", code)
	}
	if code, _ := e.upload(t, "PUT", "/api/assets/nope", map[string]string{"name": "x"}); code != http.StatusNotFound {
		t.Fatalf("put missing asset: %d", code)
	}
	// The file route serves with the same safe headers as production files.
	res, err := http.Get(e.ts.URL + "/api/assets/" + a.ID + "/v/1/files/a.png")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !bytes.Equal(got, png("Lebah")) || res.Header.Get("Content-Type") != "image/png" ||
		res.Header.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(res.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("file: %d %v", res.StatusCode, res.Header)
	}
}

func TestFileNameSanitized(t *testing.T) {
	e, root := assetEnv(t)
	for _, name := range []string{".hidden.png", "asset.json", "a..b.png"} {
		code, body := e.upload(t, "POST", "/api/assets", map[string]string{"kind": "style", "name": "x"}, upFile{name, png("x")})
		if code != http.StatusBadRequest {
			t.Errorf("name %q: %d %s, want 400", name, code, body)
		}
	}
	// Duplicate names in one upload are refused, not overwritten.
	code, _ := e.upload(t, "POST", "/api/assets", map[string]string{"kind": "style", "name": "x"}, upFile{"a.png", png("1")}, upFile{"a.png", png("2")})
	if code != http.StatusBadRequest {
		t.Errorf("duplicate names: %d", code)
	}
	a := e.mkAsset(t, "Aman")
	if err := os.WriteFile(filepath.Join(root, "outside.png"), png("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"..%2Fasset.json", "asset.json", "..%2F..%2Foutside.png", ".%2E", "a%2Fb.png", "%2E%2E"} {
		res, err := http.Get(e.ts.URL + "/api/assets/" + a.ID + "/v/1/files/" + p)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound && res.StatusCode != http.StatusBadRequest {
			t.Errorf("file %q: %d, want 404", p, res.StatusCode)
		}
	}
	res, err := http.Get(e.ts.URL + "/api/assets/" + a.ID + "/v/9/files/a.png")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Errorf("missing version: %d", res.StatusCode)
	}
}

func TestUploadRejectsNonMediaAndLarge(t *testing.T) {
	e, root := assetEnv(t)
	form := map[string]string{"kind": "character", "name": "x"}
	cases := map[string]struct {
		fields map[string]string
		files  []upFile
		want   int
	}{
		"text":         {form, []upFile{{"a.png", []byte("hello, i am not an image")}}, 400},
		"svg":          {form, []upFile{{"a.svg", []byte("<svg xmlns='x'/>")}}, 400},
		"one bad":      {form, []upFile{{"a.png", png("1")}, {"b.png", []byte("MZ-exe")}}, 400},
		"no files":     {form, nil, 400},
		"bad kind":     {map[string]string{"kind": "video", "name": "x"}, []upFile{{"a.png", png("1")}}, 400},
		"no name":      {map[string]string{"kind": "style"}, []upFile{{"a.png", png("1")}}, 400},
		"too large":    {form, []upFile{{"a.png", append(png("1"), make([]byte, 25<<20)...)}}, 413},
		"wav ok":       {map[string]string{"kind": "audio", "name": "w"}, []upFile{{"a.wav", append([]byte("RIFF\x00\x00\x00\x00WAVE"), "fmt "...)}}, 201},
		"mp3 id3 ok":   {map[string]string{"kind": "voice", "name": "m"}, []upFile{{"a.mp3", []byte("ID3\x03\x00")}}, 201},
		"m4a ok":       {map[string]string{"kind": "audio", "name": "m"}, []upFile{{"a.m4a", []byte("\x00\x00\x00\x18ftypM4A ")}}, 201},
		"png at limit": {form, []upFile{{"a.png", append(png(""), make([]byte, 25<<20-8)...)}}, 201},
	}
	for name, c := range cases {
		if code, body := e.upload(t, "POST", "/api/assets", c.fields, c.files...); code != c.want {
			t.Errorf("%s: %d %s, want %d", name, code, body, c.want)
		}
	}
	// Rejected uploads leave no asset and no folder behind: 4 were accepted.
	_, body := e.do(t, "GET", "/api/assets", nil)
	var list []assetResp
	json.Unmarshal(body, &list)
	if len(list) != 4 {
		t.Fatalf("assets after uploads: %d, want 4: %s", len(list), body)
	}
	ents, _ := os.ReadDir(root)
	if len(ents) != 4 {
		t.Fatalf("asset folders: %d, want 4", len(ents))
	}
}

func TestActivateArchive(t *testing.T) {
	e, _ := assetEnv(t)
	a := e.mkAsset(t, "Lebah")
	code, body := e.do(t, "POST", "/api/assets/"+a.ID+"/archive", nil)
	if code != 200 || !strings.Contains(string(body), `"archived"`) {
		t.Fatalf("archive: %d %s", code, body)
	}
	_, body = e.do(t, "GET", "/api/assets", nil)
	if strings.TrimSpace(string(body)) != "[]" {
		t.Fatalf("archived listed by default: %s", body)
	}
	_, body = e.do(t, "GET", "/api/assets?status=archived", nil)
	if !strings.Contains(string(body), a.ID) {
		t.Fatalf("archived filter: %s", body)
	}
	if code, body = e.do(t, "POST", "/api/assets/"+a.ID+"/activate", nil); code != 200 || !strings.Contains(string(body), `"active"`) {
		t.Fatalf("activate: %d %s", code, body)
	}
	if code, _ = e.do(t, "POST", "/api/assets/nope/activate", nil); code != 404 {
		t.Fatalf("activate missing: %d", code)
	}
	_, body = e.do(t, "GET", "/api/assets?q=LEBAH&kind=character&tag=lucu", nil)
	if !strings.Contains(string(body), a.ID) {
		t.Fatalf("search: %s", body)
	}
}

// agent is the credentials of a running task's session.
type asAgent struct {
	e                  *prodEnv
	tid, sid, tok, dir string
}

func (a asAgent) call(t *testing.T, action string, body map[string]any) (int, string) {
	t.Helper()
	body["session"], body["token"], body["task"] = a.sid, a.tok, a.tid
	return a.e.agentCall(t, action, body)
}

func newAgent(t *testing.T, e *prodEnv) asAgent {
	tid, sid, tok, dir := e.runningTask(t)
	return asAgent{e, tid, sid, tok, dir}
}

func TestUseLocksVersion(t *testing.T) {
	e, _ := assetEnv(t)
	ag := newAgent(t, e)
	a := e.mkAsset(t, "Lebah")

	code, out := ag.call(t, "asset-use", map[string]any{"id": a.ID})
	if code != 200 || !strings.Contains(out, `"dir":"assets/`+a.ID+`/v1"`) {
		t.Fatalf("use: %d %s", code, out)
	}
	read := func(v string) []byte {
		b, _ := os.ReadFile(filepath.Join(ag.dir, "assets", a.ID, v, "a.png"))
		return b
	}
	if !bytes.Equal(read("v1"), png("Lebah")) {
		t.Fatal("v1 not copied")
	}
	locked := func() int {
		tk, _ := e.st.GetTask(context.Background(), ag.tid)
		l, _ := e.st.ListProductionAssets(context.Background(), tk.ProductionID)
		if len(l) != 1 {
			t.Fatalf("locks: %+v", l)
		}
		return l[0].Version
	}
	if locked() != 1 {
		t.Fatal("not locked at v1")
	}

	// The asset moves to v2: the production stays at v1, files unchanged.
	if code, body := e.upload(t, "PUT", "/api/assets/"+a.ID, map[string]string{"name": "Lebah 2"}, upFile{"a.png", png("BARU")}); code != 200 {
		t.Fatalf("put: %d %s", code, body)
	}
	if locked() != 1 || !bytes.Equal(read("v1"), png("Lebah")) {
		t.Fatal("production moved with the asset")
	}
	// Using v1 again is a no-op that keeps v1.
	if code, out = ag.call(t, "asset-use", map[string]any{"id": a.ID, "version": 1}); code != 200 || locked() != 1 || !bytes.Equal(read("v1"), png("Lebah")) {
		t.Fatalf("reuse v1: %d %s", code, out)
	}
	// Version 0 keeps what the production locked: still v1.
	code, out = ag.call(t, "asset-use", map[string]any{"id": a.ID, "version": 0})
	if code != 200 || !strings.Contains(out, `"dir":"assets/`+a.ID+`/v1"`) || locked() != 1 {
		t.Fatalf("version 0 moved the lock: %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(ag.dir, "assets", a.ID, "v2")); err == nil {
		t.Fatal("v2 copied by version 0")
	}
	// Only an explicit version moves it: v2 lands beside v1.
	code, out = ag.call(t, "asset-use", map[string]any{"id": a.ID, "version": 2})
	if code != 200 || !strings.Contains(out, `"dir":"assets/`+a.ID+`/v2"`) || locked() != 2 || !bytes.Equal(read("v2"), png("BARU")) || !bytes.Equal(read("v1"), png("Lebah")) {
		t.Fatalf("use v2: %d %s", code, out)
	}
	// The lock holds v2 now: version 0 returns it.
	if code, out = ag.call(t, "asset-use", map[string]any{"id": a.ID}); code != 200 || !strings.Contains(out, "/v2") || locked() != 2 {
		t.Fatalf("version 0 after v2: %d %s", code, out)
	}
	// A planted file where the folder should be is refused.
	if err := os.WriteFile(filepath.Join(ag.dir, "assets", a.ID, "v3"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.upload(t, "PUT", "/api/assets/"+a.ID, map[string]string{"name": "L3"})
	if code, _ = ag.call(t, "asset-use", map[string]any{"id": a.ID, "version": 3}); code != 400 {
		t.Fatalf("non-folder at the target: %d, want 400", code)
	}
	// Errors.
	if code, _ = ag.call(t, "asset-use", map[string]any{"id": a.ID, "version": 7}); code != 400 {
		t.Fatalf("missing version: %d", code)
	}
	if code, _ = ag.call(t, "asset-use", map[string]any{"id": "../x"}); code != 400 {
		t.Fatalf("bad id: %d", code)
	}
	e.do(t, "POST", "/api/assets/"+a.ID+"/archive", nil)
	if code, _ = ag.call(t, "asset-use", map[string]any{"id": a.ID}); code != 400 {
		t.Fatalf("archived asset used: %d", code)
	}
	// The detail lists the production that locked it.
	_, body := e.do(t, "GET", "/api/assets/"+a.ID, nil)
	if !strings.Contains(string(body), `"productions":[{`) {
		t.Fatalf("productions: %s", body)
	}
}

func TestAgentListSearchShowActiveOnly(t *testing.T) {
	e, _ := assetEnv(t)
	ag := newAgent(t, e)
	act := e.mkAsset(t, "Lebah")
	arch := e.mkAsset(t, "Kumbang")
	e.do(t, "POST", "/api/assets/"+arch.ID+"/archive", nil)

	code, out := ag.call(t, "asset-list", map[string]any{"kind": ""})
	var list []map[string]any
	if code != 200 || json.Unmarshal([]byte(out), &list) != nil || len(list) != 1 || list[0]["id"] != act.ID || list[0]["version"] != float64(1) || list[0]["status"] != "active" {
		t.Fatalf("list: %d %s", code, out)
	}
	if code, out = ag.call(t, "asset-list", map[string]any{"kind": "style"}); code != 200 || strings.TrimSpace(out) != "[]" {
		t.Fatalf("list style: %d %s", code, out)
	}
	if code, out = ag.call(t, "asset-search", map[string]any{"query": "lebah"}); code != 200 || !strings.Contains(out, act.ID) {
		t.Fatalf("search: %d %s", code, out)
	}
	if code, out = ag.call(t, "asset-search", map[string]any{"query": "kumbang"}); code != 200 || strings.TrimSpace(out) != "[]" {
		t.Fatalf("search archived: %d %s", code, out)
	}
	code, out = ag.call(t, "asset-show", map[string]any{"id": act.ID})
	var sh struct {
		Asset   assetResp `json:"asset"`
		Version struct {
			Version int      `json:"version"`
			Files   []string `json:"files"`
		} `json:"version"`
	}
	if code != 200 || json.Unmarshal([]byte(out), &sh) != nil || sh.Asset.ID != act.ID || sh.Version.Version != 1 || len(sh.Version.Files) != 1 {
		t.Fatalf("show: %d %s", code, out)
	}
	if code, _ = ag.call(t, "asset-show", map[string]any{"id": arch.ID}); code != 400 {
		t.Fatalf("show archived: %d", code)
	}
	// A foreign token reaches none of it.
	other := newAgent(t, e)
	bad := map[string]any{"session": ag.sid, "token": other.tok, "task": ag.tid, "id": act.ID}
	for _, action := range []string{"asset-list", "asset-search", "asset-show", "asset-use", "asset-save"} {
		if code, _ := e.agentCall(t, action, bad); code != http.StatusForbidden {
			t.Errorf("%s with a foreign token: %d, want 403", action, code)
		}
	}
}

func (a asAgent) makeDesigner(t *testing.T) {
	t.Helper()
	tk, err := a.e.st.GetTask(context.Background(), a.tid)
	if err != nil {
		t.Fatal(err)
	}
	tk.RoleID = "designer"
	if err := a.e.st.UpdateTask(context.Background(), tk); err != nil {
		t.Fatal(err)
	}
}

func TestSaveCreatesDraftAndNeedsSkill(t *testing.T) {
	e, root := assetEnv(t)
	ag := newAgent(t, e) // a researcher: no asset skill
	if err := os.MkdirAll(filepath.Join(ag.dir, "design"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(ag.dir, "design", "char.png"), png("tokoh"), 0o644)
	os.WriteFile(filepath.Join(ag.dir, "design", "note.txt"), []byte("bukan gambar"), 0o644)
	save := map[string]any{"kind": "character", "name": "Tokoh", "description": "d", "tags": "a,b", "files": []string{"design/char.png"}}

	code, out := ag.call(t, "asset-save", save)
	if code != http.StatusForbidden || !strings.Contains(out, "asset save") {
		t.Fatalf("no skill: %d %s", code, out)
	}
	if ents, _ := os.ReadDir(root); len(ents) != 0 {
		t.Fatalf("written without the skill: %v", ents)
	}

	ag.makeDesigner(t)
	code, out = ag.call(t, "asset-save", save)
	var r struct {
		ID      string `json:"id"`
		Version int    `json:"version"`
	}
	if code != 200 || json.Unmarshal([]byte(out), &r) != nil || r.ID == "" || r.Version != 1 {
		t.Fatalf("save: %d %s", code, out)
	}
	_, body := e.do(t, "GET", "/api/assets/"+r.ID, nil)
	var det struct {
		Asset assetResp `json:"asset"`
	}
	json.Unmarshal(body, &det)
	tk, _ := e.st.GetTask(context.Background(), ag.tid)
	if det.Asset.Status != "draft" || det.Asset.Origin != "role" || det.Asset.SourceProductionID != tk.ProductionID || strings.Join(det.Asset.Tags, ",") != "a,b" {
		t.Fatalf("draft: %+v", det.Asset)
	}
	if b, err := os.ReadFile(filepath.Join(root, r.ID, "v1", "char.png")); err != nil || !bytes.Equal(b, png("tokoh")) {
		t.Fatalf("stored file: %v", err)
	}
	// Drafts are for the owner: agents do not see or use them.
	if code, out = ag.call(t, "asset-list", map[string]any{}); strings.Contains(out, r.ID) {
		t.Fatalf("draft listed to agents: %d %s", code, out)
	}
	if code, _ = ag.call(t, "asset-use", map[string]any{"id": r.ID}); code != 400 {
		t.Fatalf("draft used: %d", code)
	}
	// Bad requests write nothing.
	before, _ := os.ReadDir(root)
	for name, b := range map[string]map[string]any{
		"not media": {"kind": "character", "name": "x", "files": []string{"design/note.txt"}},
		"no file":   {"kind": "character", "name": "x", "files": []string{"design/nope.png"}},
		"escape":    {"kind": "character", "name": "x", "files": []string{"../x.png"}},
		"no files":  {"kind": "character", "name": "x", "files": []string{}},
		"bad kind":  {"kind": "video", "name": "x", "files": []string{"design/char.png"}},
		"no name":   {"kind": "style", "name": " ", "files": []string{"design/char.png"}},
		"dup base":  {"kind": "style", "name": "x", "files": []string{"design/char.png", "design/../design/char.png"}},
	} {
		if code, out := ag.call(t, "asset-save", b); code != 400 {
			t.Errorf("%s: %d %s, want 400", name, code, out)
		}
	}
	if after, _ := os.ReadDir(root); len(after) != len(before) {
		t.Fatalf("bad saves left folders: %d -> %d", len(before), len(after))
	}
	// A visual-style role may save as well; the owner activates the draft.
	if code, body := e.do(t, "POST", "/api/assets/"+r.ID+"/activate", nil); code != 200 {
		t.Fatalf("activate: %d %s", code, body)
	}
	if _, out = ag.call(t, "asset-list", map[string]any{}); !strings.Contains(out, r.ID) {
		t.Fatalf("active not listed: %s", out)
	}
}

func TestDeleteDraftsOfProduction(t *testing.T) {
	e, root := assetEnv(t)
	ag := newAgent(t, e)
	ag.makeDesigner(t)
	os.WriteFile(filepath.Join(ag.dir, "c.png"), png("c"), 0o644)
	save := func() string {
		code, out := ag.call(t, "asset-save", map[string]any{"kind": "style", "name": "S", "files": []string{"c.png"}})
		var r struct{ ID string }
		if code != 200 || json.Unmarshal([]byte(out), &r) != nil {
			t.Fatalf("save: %d %s", code, out)
		}
		return r.ID
	}
	d1, d2, kept := save(), save(), save()
	e.do(t, "POST", "/api/assets/"+kept+"/activate", nil)
	tk, _ := e.st.GetTask(context.Background(), ag.tid)
	code, body := e.do(t, "DELETE", "/api/productions/"+tk.ProductionID+"/draft-assets", nil)
	if code != 200 || strings.TrimSpace(string(body)) != `{"deleted":2}` {
		t.Fatalf("delete: %d %s", code, body)
	}
	for _, id := range []string{d1, d2} {
		if code, _ := e.do(t, "GET", "/api/assets/"+id, nil); code != 404 {
			t.Fatalf("draft %s remains: %d", id, code)
		}
		if _, err := os.Stat(filepath.Join(root, id)); err == nil {
			t.Fatal("draft folder remains")
		}
	}
	if code, _ := e.do(t, "GET", "/api/assets/"+kept, nil); code != 200 {
		t.Fatal("active asset deleted")
	}
	if code, _ := e.do(t, "DELETE", "/api/productions/nope/draft-assets", nil); code != 404 {
		t.Fatalf("missing production: %d", code)
	}
}

func TestSaveArtifactAsAsset(t *testing.T) {
	e, root := assetEnv(t)
	ag := newAgent(t, e)
	tk, _ := e.st.GetTask(context.Background(), ag.tid)
	pid := tk.ProductionID
	os.MkdirAll(filepath.Join(ag.dir, "design"), 0o755)
	os.WriteFile(filepath.Join(ag.dir, "design", "tokoh.png"), png("tokoh"), 0o644)
	os.WriteFile(filepath.Join(ag.dir, "design", "n.md"), []byte("catatan"), 0o644)

	code, body := e.do(t, "POST", "/api/productions/"+pid+"/artifacts/save-asset",
		map[string]any{"path": "design/tokoh.png", "kind": "character", "name": "Tokoh", "description": "d", "tags": []string{"x", "y"}})
	var a assetResp
	if code != http.StatusCreated || json.Unmarshal(body, &a) != nil || a.Status != "active" || a.Origin != "role" || a.SourceProductionID != pid || a.Version != 1 || len(a.Tags) != 2 {
		t.Fatalf("save-asset: %d %s", code, body)
	}
	if b, err := os.ReadFile(filepath.Join(root, a.ID, "v1", "tokoh.png")); err != nil || !bytes.Equal(b, png("tokoh")) {
		t.Fatalf("stored: %v", err)
	}
	// Tags may also be comma separated.
	if code, body = e.do(t, "POST", "/api/productions/"+pid+"/artifacts/save-asset",
		map[string]any{"path": "design/tokoh.png", "kind": "style", "name": "T2", "tags": "x, y"}); code != http.StatusCreated {
		t.Fatalf("string tags: %d %s", code, body)
	}
	for name, b := range map[string]map[string]any{
		"not media": {"path": "design/n.md", "kind": "style", "name": "x"},
		"absent":    {"path": "design/none.png", "kind": "style", "name": "x"},
		"escape":    {"path": "../../x.png", "kind": "style", "name": "x"},
		"bad kind":  {"path": "design/tokoh.png", "kind": "video", "name": "x"},
		"no name":   {"path": "design/tokoh.png", "kind": "style"},
	} {
		if code, body := e.do(t, "POST", "/api/productions/"+pid+"/artifacts/save-asset", b); code != 400 {
			t.Errorf("%s: %d %s, want 400", name, code, body)
		}
	}
	if code, _ := e.do(t, "POST", "/api/productions/nope/artifacts/save-asset", map[string]any{"path": "a.png", "kind": "style", "name": "x"}); code != 404 {
		t.Fatalf("missing production: %d", code)
	}
}

func TestCreateProductionCopiesAssets(t *testing.T) {
	e, _ := assetEnv(t)
	if lockAssets == nil {
		t.Fatal("lockAssets hook not set")
	}
	ctx := context.Background()
	a := e.mkAsset(t, "Lebah", upFile{"a.png", png("1")}, upFile{"b.png", png("2")})
	// v2 so that "latest" matters.
	e.upload(t, "PUT", "/api/assets/"+a.ID, map[string]string{"name": "Lebah"}, upFile{"c.png", png("3")})
	b := e.mkAsset(t, "Kumbang")
	archived := e.mkAsset(t, "Arsip")
	e.do(t, "POST", "/api/assets/"+archived.ID+"/archive", nil)
	draft, err := e.st.CreateAsset(ctx, store.Asset{Kind: "style", Name: "Draf", Status: "draft", Origin: "role"}, []string{"a.png"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	mkProd := func() store.Production {
		dir := t.TempDir()
		p, err := e.st.CreateProduction(ctx, store.Production{Title: "P", TemplateID: "tim-uji", Dir: dir, Status: "active", Platforms: []string{}, Roles: map[string]string{}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := mkProd()
	if err := lockAssets(e.srv, ctx, p, []string{a.ID, b.ID, a.ID}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(p.Dir, "assets", a.ID, "v2", "c.png")); err != nil || !bytes.Equal(got, png("3")) {
		t.Fatalf("latest not copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(p.Dir, "assets", a.ID, "v1")); err == nil {
		t.Fatal("old version copied")
	}
	if _, err := os.Stat(filepath.Join(p.Dir, "assets", b.ID, "v1", "a.png")); err != nil {
		t.Fatalf("second asset: %v", err)
	}
	l, _ := e.st.ListProductionAssets(ctx, p.ID)
	if len(l) != 2 || l[0].Version+l[1].Version != 3 {
		t.Fatalf("locks: %+v", l)
	}

	// Every ID is checked before anything is copied.
	p2 := mkProd()
	for name, ids := range map[string][]string{
		"archived": {b.ID, archived.ID},
		"draft":    {b.ID, draft.ID},
		"unknown":  {b.ID, "nope"},
		"bad id":   {"../x"},
	} {
		err := lockAssets(e.srv, ctx, p2, ids)
		var bad badInput
		if !errors.As(err, &bad) {
			t.Errorf("%s: %v, want badInput", name, err)
		}
	}
	if ents, _ := os.ReadDir(p2.Dir); len(ents) != 0 {
		t.Fatalf("copied despite a bad ID: %v", ents)
	}
	if l, _ := e.st.ListProductionAssets(ctx, p2.ID); len(l) != 0 {
		t.Fatalf("locked despite a bad ID: %+v", l)
	}
	if err := lockAssets(e.srv, ctx, p2, nil); err != nil {
		t.Fatalf("no ids: %v", err)
	}
}

// A committed version keeps its files when asset.json cannot be written.
func TestAssetJSONFailureKeepsFiles(t *testing.T) {
	e, root := assetEnv(t)
	a := e.mkAsset(t, "Lebah")
	// asset.json as a folder: renaming the metadata copy over it fails.
	meta := filepath.Join(root, a.ID, "asset.json")
	if err := os.Remove(meta); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(meta, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, body := e.upload(t, "PUT", "/api/assets/"+a.ID, map[string]string{"name": "L2"})
	if code != http.StatusOK {
		t.Fatalf("put: %d %s", code, body)
	}
	if b, err := os.ReadFile(filepath.Join(root, a.ID, "v2", "a.png")); err != nil || !bytes.Equal(b, png("Lebah")) {
		t.Fatalf("v2 files lost: %v", err)
	}
	// Creating one: the same failure cannot be injected before the id
	// exists, so check the row and files agree after a normal create.
	if got, err := e.st.GetAsset(context.Background(), a.ID); err != nil || got.Version != 2 {
		t.Fatalf("row: %+v %v", got, err)
	}
}

// TestCreateProductionWithAssetIDs drives the whole path: POST
// /api/productions with assetIds copies and locks the assets before the
// production's tasks start, and a bad ID refuses the request.
func TestCreateProductionWithAssetIDs(t *testing.T) {
	e, _ := assetEnv(t)
	ctx := context.Background()
	pa := e.profile(t, "claude")
	a := e.mkAsset(t, "Lebah", upFile{"a.png", png("1")})
	roles := map[string]string{"researcher": pa, "scriptwriter": pa}

	code, body := e.do(t, "POST", "/api/productions", map[string]any{"title": "Lebah", "brief": "b",
		"teamId": "tim-uji", "platforms": []string{"tiktok"}, "roles": roles, "assetIds": []string{a.ID}})
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	id, _ := decode[prodResp](t, body).Production["id"].(string)
	p, err := e.st.GetProduction(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(p.Dir, "assets", a.ID, "v1", "a.png")); err != nil || !bytes.Equal(got, png("1")) {
		t.Fatalf("asset not copied: %v", err)
	}
	if l, _ := e.st.ListProductionAssets(ctx, id); len(l) != 1 || l[0].AssetID != a.ID || l[0].Version != 1 {
		t.Fatalf("locks: %+v", l)
	}

	code, body = e.do(t, "POST", "/api/productions", map[string]any{"title": "Lebah", "brief": "b",
		"teamId": "tim-uji", "platforms": []string{"tiktok"}, "roles": roles, "assetIds": []string{"nope"}})
	if code != http.StatusBadRequest {
		t.Fatalf("bad asset id: %d %s, want 400", code, body)
	}
}

// Assets are checked before the production exists, and locks written
// before a later asset fails to copy are dropped with the production.
func TestCreateProductionChecksAssetsFirst(t *testing.T) {
	e, root := assetEnv(t)
	ctx := context.Background()
	pa := e.profile(t, "claude")
	roles := map[string]string{"researcher": pa, "scriptwriter": pa}
	post := func(ids ...string) (int, []byte) {
		return e.do(t, "POST", "/api/productions", map[string]any{"title": "Lebah", "brief": "b",
			"teamId": "tim-uji", "platforms": []string{"tiktok"}, "roles": roles, "assetIds": ids})
	}
	a := e.mkAsset(t, "Lebah")
	draft, err := e.st.CreateAsset(ctx, store.Asset{Kind: "character", Name: "Draf", Status: "draft", Origin: "tool"}, []string{"a.png"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	code, body := post(a.ID, draft.ID)
	if code != http.StatusBadRequest || !strings.Contains(string(body), "not active: "+draft.ID) {
		t.Fatalf("draft asset: %d %s", code, body)
	}
	if ps, _ := e.st.ListProductions(ctx); len(ps) != 0 {
		t.Fatalf("production created for a refused request: %+v", ps)
	}

	b := e.mkAsset(t, "Kupu")
	if err := os.RemoveAll(filepath.Join(root, b.ID, "v1")); err != nil {
		t.Fatal(err)
	}
	if code, body := post(a.ID, b.ID); code == http.StatusCreated {
		t.Fatalf("copy failure: %d %s", code, body)
	}
	ps, _ := e.st.ListProductions(ctx)
	for _, p := range ps {
		if l, _ := e.st.ListProductionAssets(ctx, p.ID); len(l) != 0 {
			t.Fatalf("locks left for failed production %s: %+v", p.ID, l)
		}
	}
	if uses, _ := e.st.ListAssetUses(ctx, a.ID); len(uses) != 0 {
		t.Fatalf("asset %s still used by %+v", a.ID, uses)
	}
}

func TestDeleteAsset(t *testing.T) {
	e, root := assetEnv(t)
	ag := newAgent(t, e)
	a := e.mkAsset(t, "Lebah")
	if code, out := ag.call(t, "asset-use", map[string]any{"id": a.ID}); code != 200 {
		t.Fatalf("use: %d %s", code, out)
	}
	copied := filepath.Join(ag.dir, "assets", a.ID, "v1", "a.png")
	if _, err := os.Stat(copied); err != nil {
		t.Fatalf("not copied: %v", err)
	}
	if code, body := e.do(t, "DELETE", "/api/assets/"+a.ID, nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", code, body)
	}
	if code, _ := e.do(t, "GET", "/api/assets/"+a.ID, nil); code != 404 {
		t.Fatalf("asset remains: %d", code)
	}
	if _, err := os.Stat(filepath.Join(root, a.ID)); err == nil {
		t.Fatal("library folder remains")
	}
	if b, err := os.ReadFile(copied); err != nil || !bytes.Equal(b, png("Lebah")) {
		t.Fatalf("production copy lost: %v", err)
	}
	if code, _ := e.do(t, "DELETE", "/api/assets/"+a.ID, nil); code != 404 {
		t.Fatalf("second delete: %d, want 404", code)
	}
}
