package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"openace/internal/tools/fetch"
)

// mp4Bytes starts like an MP4 (ftyp box at byte 4).
func mp4Bytes() []byte {
	return append([]byte("\x00\x00\x00\x18ftypmp42"), bytes.Repeat([]byte{7}, 64)...)
}

// webmBytes starts like a WebM (EBML header).
func webmBytes() []byte {
	return append([]byte{0x1A, 0x45, 0xDF, 0xA3}, bytes.Repeat([]byte{7}, 64)...)
}

// fakeFF is a folder with ffmpeg and ffprobe stand-ins. ffprobe prints the
// content of dir/duration (default 12.5). ffmpeg appends its arguments (one
// line per run) to dir/args and its environment to dir/env, and writes
// "fake-mp3" to its last argument; while dir/fail exists it prints an error
// line on stderr and exits 1.
type fakeFF struct{ dir string }

func newFakeFF(t *testing.T) *fakeFF {
	t.Helper()
	dir := t.TempDir()
	q := func(name string) string { return `"` + filepath.Join(dir, name) + `"` }
	writeScript(t, filepath.Join(dir, "ffprobe"), `for a; do last="$a"; done
if [ -f `+q("probefail")+` ]; then echo "noise" >&2; echo "x.mp4: Invalid data found when processing input" >&2; exit 1; fi
case "$last" in */audio.mp3) if [ -f `+q("duration-mp3")+` ]; then cat `+q("duration-mp3")+`; exit 0; fi ;; esac
if [ -f `+q("duration")+` ]; then cat `+q("duration")+`; else echo 12.5; fi
`)
	writeScript(t, filepath.Join(dir, "ffmpeg"), `echo "$*" >> `+q("args")+`
env >> `+q("env")+`
if [ -f `+q("fail")+` ]; then echo "noise" >&2; echo "boom: Invalid data found when processing input" >&2; exit 1; fi
for a; do last="$a"; done
printf fake-mp3 > "$last"
`)
	return &fakeFF{dir: dir}
}

func (f *fakeFF) set(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (f *fakeFF) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(f.dir, name))
	return string(b)
}

// tools finds the fake ffmpeg "on PATH" and no yt-dlp.
func (f *fakeFF) tools(t *testing.T) *fetch.Tools {
	return &fetch.Tools{Home: t.TempDir(), LookPath: func(name string) (string, error) {
		if name == "ffmpeg" && f != nil {
			return filepath.Join(f.dir, "ffmpeg"), nil
		}
		return "", exec.ErrNotFound
	}}
}

// uploadEnv is a production env with an uploads folder (in its own temp
// folder) and ff as ffmpeg (nil: none).
func uploadEnv(t *testing.T, scripts map[string]string, ff *fakeFF, edit func(*Config)) *prodEnv {
	t.Helper()
	if scripts == nil {
		scripts = map[string]string{"": sleepScript}
	}
	root := filepath.Join(t.TempDir(), "uploads")
	return newProdEnv(t, scripts, func(c *Config) {
		c.UploadsRoot = root
		if ff != nil {
			c.Fetch = ff.tools(t)
		}
		if edit != nil {
			edit(c)
		}
	})
}

func (e *prodEnv) uploadsRoot() string { return e.srv.cfg.UploadsRoot }

// upload posts content as the multipart field (with filename name).
func (e *testEnv) uploadVideo(t *testing.T, field, name string, content []byte) (int, []byte) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="`+field+`"; filename="`+name+`"`)
	h.Set("Content-Type", "application/octet-stream")
	pw, err := mw.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	pw.Write(content)
	mw.Close()
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/uploads/source-video", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, out
}

type uploadResp struct {
	Token    string `json:"token"`
	FileName string `json:"fileName"`
	Size     int64  `json:"size"`
}

func (e *prodEnv) uploadOK(t *testing.T, name string, content []byte) uploadResp {
	t.Helper()
	code, body := e.uploadVideo(t, "file", name, content)
	wantCode(t, "upload "+name, code, body, 200)
	return decode[uploadResp](t, body)
}

func uploadDirs(t *testing.T, root string) []string {
	t.Helper()
	ents, err := os.ReadDir(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

// createWithVideos makes a tim-uji production with tokens as its
// reference videos.
func (e *prodEnv) createWithVideos(t *testing.T, research, script string, tokens []string) (int, []byte) {
	t.Helper()
	return e.do(t, "POST", "/api/productions", map[string]any{
		"title": "Kopi", "brief": "b", "teamId": "tim-uji", "platforms": []string{"tiktok"},
		"roles": map[string]string{"researcher": research, "scriptwriter": script}, "sourceVideos": tokens,
	})
}

func TestUploadRejectsFakeVideo(t *testing.T) {
	e := uploadEnv(t, nil, nil, nil)
	for _, c := range []struct {
		name    string
		content []byte
	}{
		{"clip.mp4", []byte("ini cuma teks, bukan video sama sekali")},
		{"clip.mp4", webmBytes()},
		{"clip.webm", mp4Bytes()},
		{"clip.txt", mp4Bytes()},
		{"clip", mp4Bytes()},
		{"clip.mp4", nil},
	} {
		code, body := e.uploadVideo(t, "file", c.name, c.content)
		if code != http.StatusBadRequest || !strings.Contains(string(body), "the file must be an MP4, MOV, or WebM video") {
			t.Fatalf("%s: %d %s", c.name, code, body)
		}
		if d := uploadDirs(t, e.uploadsRoot()); len(d) != 0 {
			t.Fatalf("%s left %v", c.name, d)
		}
	}
	// No file field at all.
	code, body := e.uploadVideo(t, "other", "clip.mp4", mp4Bytes())
	if code != http.StatusBadRequest {
		t.Fatalf("no file field: %d %s", code, body)
	}
	code, body = e.do(t, "POST", "/api/uploads/source-video", map[string]string{"file": "x"})
	if code != http.StatusBadRequest {
		t.Fatalf("json body: %d %s", code, body)
	}
	if d := uploadDirs(t, e.uploadsRoot()); len(d) != 0 {
		t.Fatalf("left %v", d)
	}

	// Real ones: MOV (any case) and WebM.
	before := time.Now().UTC().Add(-time.Second)
	r := e.uploadOK(t, "Iklan.MOV", mp4Bytes())
	if len(r.Token) != 32 || strings.Trim(r.Token, "0123456789abcdef") != "" || r.FileName != "Iklan.MOV" || r.Size != int64(len(mp4Bytes())) {
		t.Fatalf("response %+v", r)
	}
	dir := filepath.Join(e.uploadsRoot(), r.Token)
	ents, _ := os.ReadDir(dir)
	var names []string
	for _, en := range ents {
		names = append(names, en.Name())
	}
	if strings.Join(names, ",") != "upload.json,video.mov" {
		t.Fatalf("token dir %v", names)
	}
	var meta struct {
		FileName, Ext, UploadedAt string
		Size                      int64
	}
	b, _ := os.ReadFile(filepath.Join(dir, "upload.json"))
	if err := json.Unmarshal(b, &meta); err != nil {
		t.Fatal(err)
	}
	at, err := time.Parse(time.RFC3339, meta.UploadedAt)
	if err != nil || at.Before(before.Truncate(time.Second)) || meta.FileName != "Iklan.MOV" || meta.Ext != "mov" || meta.Size != r.Size {
		t.Fatalf("upload.json %s", b)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "video.mov")); !bytes.Equal(got, mp4Bytes()) {
		t.Fatal("video content")
	}
	w := e.uploadOK(t, "a.webm", webmBytes())
	if _, err := os.Stat(filepath.Join(e.uploadsRoot(), w.Token, "video.webm")); err != nil {
		t.Fatal(err)
	}
}

func TestUploadTooLarge(t *testing.T) {
	old := uploadMaxBytes
	uploadMaxBytes = 100
	t.Cleanup(func() { uploadMaxBytes = old })
	e := uploadEnv(t, nil, nil, nil)
	for _, n := range []int{200, 2 << 20} {
		content := append(mp4Bytes(), bytes.Repeat([]byte{1}, n)...)
		code, body := e.uploadVideo(t, "file", "big.mp4", content)
		if code != http.StatusRequestEntityTooLarge || !strings.Contains(string(body), "the video is larger than 500 MiB") {
			t.Fatalf("%d: %d %s", n, code, body)
		}
		if d := uploadDirs(t, e.uploadsRoot()); len(d) != 0 {
			t.Fatalf("left %v", d)
		}
	}
	// Exactly at the limit is fine.
	e.uploadOK(t, "ok.mp4", append(mp4Bytes(), bytes.Repeat([]byte{1}, 100-len(mp4Bytes()))...))
}

func TestSourceVideoName(t *testing.T) {
	for in, want := range map[string]string{
		"../../Klip Saya!.MP4":             "klip-saya",
		`C:\Users\a\Iklan.mov`:             "iklan",
		"Iklan  Kopi--Pagi.mp4":            "iklan-kopi-pagi",
		"!!!.mp4":                          "video",
		"":                                 "video",
		".mp4":                             "video",
		"Café Susu.webm":                   "caf-susu",
		strings.Repeat("ab", 30) + ".mp4":  strings.Repeat("ab", 20),
		strings.Repeat("a", 39) + "-b.mp4": strings.Repeat("a", 39),
	} {
		if got := sourceVideoName(in); got != want {
			t.Errorf("sourceVideoName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUploadNameSanitized(t *testing.T) {
	e := uploadEnv(t, nil, nil, nil)
	research, script := e.namedProfile(t, "research", "claude"), e.namedProfile(t, "script", "codex")
	a := e.uploadOK(t, "../../Klip Saya!.MP4", mp4Bytes())
	b := e.uploadOK(t, `..\\Klip Saya!.webm`, webmBytes())
	if a.FileName != "../../Klip Saya!.MP4" {
		t.Fatalf("fileName %q", a.FileName)
	}
	// The name never became a path: the uploads folder's parent holds only it.
	if ents, _ := os.ReadDir(filepath.Dir(e.uploadsRoot())); len(ents) != 1 {
		t.Fatalf("beside uploads: %v", ents)
	}
	code, body := e.createWithVideos(t, research, script, []string{a.Token, b.Token})
	wantCode(t, "create", code, body, 201)
	r := decode[prodResp](t, body)
	pid := r.Production["id"].(string)
	dir := filepath.Join(realHome(t), "productions", pid)
	if got, _ := json.Marshal(r.Production["sourceVideos"]); string(got) != `["source/lokal-klip-saya/video.mp4","source/lokal-klip-saya-2/video.webm"]` {
		t.Fatalf("sourceVideos %s", got)
	}
	for _, rel := range []string{"source/lokal-klip-saya/video.mp4", "source/lokal-klip-saya-2/video.webm", "source/lokal-klip-saya/meta.json"} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Fatal(err)
		}
	}
	var meta map[string]any
	mb, _ := os.ReadFile(filepath.Join(dir, "source/lokal-klip-saya/meta.json"))
	if json.Unmarshal(mb, &meta) != nil || meta["fileName"] != "../../Klip Saya!.MP4" {
		t.Fatalf("meta %s", mb)
	}
	if ents, _ := os.ReadDir(filepath.Join(realHome(t), "productions")); len(ents) != 1 {
		t.Fatalf("productions folder %v", ents)
	}
	if d := uploadDirs(t, e.uploadsRoot()); len(d) != 0 {
		t.Fatalf("tokens left %v", d)
	}
}

func TestUploadTokenSingleUse(t *testing.T) {
	e := uploadEnv(t, nil, nil, nil)
	research, script := e.namedProfile(t, "research", "claude"), e.namedProfile(t, "script", "codex")
	a := e.uploadOK(t, "a.mp4", mp4Bytes())
	code, body := e.createWithVideos(t, research, script, []string{a.Token})
	wantCode(t, "first", code, body, 201)

	const gone = "the uploaded video was not found; upload it again"
	b := e.uploadOK(t, "b.mp4", mp4Bytes())
	// An expired token is gone even while its folder is still there.
	old := e.uploadOK(t, "c.mp4", mp4Bytes())
	oldMeta := filepath.Join(e.uploadsRoot(), old.Token, "upload.json")
	if err := os.WriteFile(oldMeta, []byte(`{"fileName":"c.mp4","size":76,"ext":"mp4","uploadedAt":"`+
		time.Now().UTC().Add(-25*time.Hour).Format(time.RFC3339)+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		tokens []string
		msg    string
	}{
		{[]string{a.Token}, gone},
		{[]string{b.Token, a.Token}, gone},
		{[]string{"0123456789abcdef0123456789abcdef"}, gone},
		{[]string{"../" + b.Token}, gone},
		{[]string{strings.ToUpper(b.Token)}, gone},
		{[]string{old.Token}, gone},
		{[]string{b.Token, b.Token}, "duplicate reference video"},
		{[]string{b.Token, "1", "2", "3"}, "at most 3 reference videos"},
	} {
		code, body := e.createWithVideos(t, research, script, c.tokens)
		if code != http.StatusBadRequest || !strings.Contains(string(body), c.msg) {
			t.Fatalf("%v: %d %s", c.tokens, code, body)
		}
	}
	if ps, _ := e.st.ListProductions(context.Background()); len(ps) != 1 {
		t.Fatalf("productions %d", len(ps))
	}
	// b was never moved: it still works.
	if _, err := os.Stat(filepath.Join(e.uploadsRoot(), b.Token, "video.mp4")); err != nil {
		t.Fatal(err)
	}
	code, body = e.createWithVideos(t, research, script, []string{" " + b.Token + " "})
	wantCode(t, "b", code, body, 201)

	// No uploads folder configured: tokens are refused.
	e2 := newProdEnv(t, map[string]string{"": sleepScript}, nil)
	r2, s2 := e2.namedProfile(t, "research", "claude"), e2.namedProfile(t, "script", "codex")
	code, body = e2.createWithVideos(t, r2, s2, []string{b.Token})
	if code != http.StatusBadRequest || !strings.Contains(string(body), gone) {
		t.Fatalf("no uploads root: %d %s", code, body)
	}
	if code, body := e2.uploadVideo(t, "file", "a.mp4", mp4Bytes()); code != http.StatusServiceUnavailable {
		t.Fatalf("upload without root: %d %s", code, body)
	}
}

func TestUploadsExpire(t *testing.T) {
	root := filepath.Join(t.TempDir(), "uploads")
	now := time.Now().UTC()
	mk := func(name, uploadedAt string, mtime time.Time) {
		d := filepath.Join(root, name)
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if uploadedAt != "" {
			os.WriteFile(filepath.Join(d, "upload.json"), []byte(`{"fileName":"a.mp4","size":1,"ext":"mp4","uploadedAt":"`+uploadedAt+`"}`), 0o600)
			os.WriteFile(filepath.Join(d, "video.mp4"), mp4Bytes(), 0o600)
		} else {
			os.WriteFile(filepath.Join(d, "video.part"), []byte("x"), 0o600)
			os.Chtimes(filepath.Join(d, "video.part"), mtime, mtime)
		}
		os.Chtimes(d, mtime, mtime)
	}
	oldTok, newTok := strings.Repeat("a", 32), strings.Repeat("b", 32)
	orphan, freshPart := strings.Repeat("c", 32), strings.Repeat("d", 32)
	mk(oldTok, now.Add(-25*time.Hour).Format(time.RFC3339), now) // folder touched recently, upload old
	mk(newTok, now.Add(-23*time.Hour).Format(time.RFC3339), now.Add(-30*time.Hour))
	mk(orphan, "", now.Add(-25*time.Hour))
	mk(freshPart, "", now)

	e := newProdEnv(t, map[string]string{"": sleepScript}, func(c *Config) { c.UploadsRoot = root })
	if got := uploadDirs(t, root); !slices.Equal(got, []string{newTok, freshPart}) {
		t.Fatalf("after start: %v", got)
	}
	e.srv.cleanUploads(now.Add(2 * time.Hour))
	if got := uploadDirs(t, root); !slices.Equal(got, []string{freshPart}) {
		t.Fatalf("an hour later: %v", got)
	}
	// Close stops the hourly loop (it would otherwise leak past the test).
	e.srv.Close()
	select {
	case <-e.srv.janitorDone:
	case <-time.After(5 * time.Second):
		t.Fatal("janitor still running after Close")
	}
}

func TestProductionMovesSourceVideos(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "seen")
	ff := newFakeFF(t)
	// The first task's session checks the file is already in place.
	e := uploadEnv(t, map[string]string{
		"research": `if [ -f source/lokal-iklan-kopi/video.mp4 ] && [ -f source/lokal-iklan-kopi/meta.json ]; then touch "` + marker + `"; fi; sleep 30`,
		"":         sleepScript,
	}, ff, nil)
	research, script := e.namedProfile(t, "research", "claude"), e.namedProfile(t, "script", "codex")
	u := e.uploadOK(t, "Iklan Kopi.mp4", mp4Bytes())
	var up struct{ UploadedAt string }
	ub, _ := os.ReadFile(filepath.Join(e.uploadsRoot(), u.Token, "upload.json"))
	json.Unmarshal(ub, &up)

	code, body := e.createWithVideos(t, research, script, []string{u.Token})
	wantCode(t, "create", code, body, 201)
	r := decode[prodResp](t, body)
	pid := r.Production["id"].(string)
	dir := filepath.Join(realHome(t), "productions", pid)
	const rel = "source/lokal-iklan-kopi/video.mp4"
	if got, _ := json.Marshal(r.Production["sourceVideos"]); string(got) != `["`+rel+`"]` {
		t.Fatalf("sourceVideos %s", got)
	}
	if got, _ := json.Marshal(e.production(t, pid).Production["sourceVideos"]); string(got) != `["`+rel+`"]` {
		t.Fatalf("get sourceVideos %s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, rel)); !bytes.Equal(b, mp4Bytes()) {
		t.Fatal("video not moved")
	}
	var meta map[string]any
	mb, _ := os.ReadFile(filepath.Join(dir, "source/lokal-iklan-kopi/meta.json"))
	if err := json.Unmarshal(mb, &meta); err != nil {
		t.Fatalf("meta %s", mb)
	}
	if meta["origin"] != "upload" || meta["fileName"] != "Iklan Kopi.mp4" || meta["size"] != float64(len(mp4Bytes())) ||
		meta["duration"] != 12.5 || meta["uploadedAt"] != up.UploadedAt || meta["sha256"] == "" || len(meta) != 6 {
		t.Fatalf("meta %s", mb)
	}
	for _, p := range []string{rel, "source/lokal-iklan-kopi/meta.json"} {
		a, ok := e.artifact(t, pid, p)
		if !ok || a.Origin != "upload" || a.Version != 1 || a.Source.URL != "" {
			t.Fatalf("artifact %s: %+v %v", p, a, ok)
		}
	}
	if d := uploadDirs(t, e.uploadsRoot()); len(d) != 0 {
		t.Fatalf("token left %v", d)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			e.dumpLogs(t)
			t.Fatal("first task did not see the video in place")
		}
		time.Sleep(50 * time.Millisecond)
	}
	// The task's prompt and the production's rules list the path.
	tk := r.Tasks[0]
	sess, ok := e.mgr.Get(tk["sessionId"].(string))
	if !ok {
		t.Fatal("no session")
	}
	code2, out := e.agentCall(t, "task", map[string]any{"session": sess.ID(), "token": sess.Token(), "task": tk["id"]})
	if code2 != 200 || !strings.Contains(out, "Reference videos (uploaded by the owner):") || !strings.Contains(out, rel) {
		t.Fatalf("prompt: %d %s", code2, out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "CLAUDE.md")); !strings.Contains(string(b), rel) {
		t.Fatalf("CLAUDE.md %s", b)
	}

	// Without ffprobe the duration is 0.
	e2 := uploadEnv(t, nil, nil, nil)
	r2, s2 := e2.namedProfile(t, "research", "claude"), e2.namedProfile(t, "script", "codex")
	u2 := e2.uploadOK(t, "x.webm", webmBytes())
	code, body = e2.createWithVideos(t, r2, s2, []string{u2.Token})
	wantCode(t, "create without ffprobe", code, body, 201)
	pid2 := decode[prodResp](t, body).Production["id"].(string)
	mb, _ = os.ReadFile(filepath.Join(realHome(t), "productions", pid2, "source/lokal-x/meta.json"))
	if json.Unmarshal(mb, &meta) != nil || meta["duration"] != float64(0) {
		t.Fatalf("meta without ffprobe %s", mb)
	}
}

func TestProductionSourceVideoMoveFailureKeepsTokens(t *testing.T) {
	e := uploadEnv(t, nil, nil, nil)
	research, script := e.namedProfile(t, "research", "claude"), e.namedProfile(t, "script", "codex")
	a := e.uploadOK(t, "a.mp4", mp4Bytes())
	b := e.uploadOK(t, "b.mp4", mp4Bytes())
	calls := 0
	renameFile = func(from, to string) error {
		if strings.Contains(from, b.Token) && !strings.Contains(to, b.Token) {
			return errors.New("disk penuh")
		}
		calls++
		return os.Rename(from, to)
	}
	t.Cleanup(func() { renameFile = os.Rename })
	code, body := e.createWithVideos(t, research, script, []string{a.Token, b.Token})
	if code != http.StatusInternalServerError {
		t.Fatalf("create: %d %s", code, body)
	}
	if calls < 2 {
		t.Fatalf("a was not moved and moved back (%d renames)", calls)
	}
	for _, tok := range []string{a.Token, b.Token} {
		if got, err := os.ReadFile(filepath.Join(e.uploadsRoot(), tok, "video.mp4")); err != nil || !bytes.Equal(got, mp4Bytes()) {
			t.Fatalf("token %s lost its video: %v", tok, err)
		}
	}
	ps, _ := e.st.ListProductions(context.Background())
	for _, p := range ps {
		if p.Status != "failed" {
			t.Fatalf("production %+v", p)
		}
		if _, err := os.Stat(p.Dir); err == nil {
			t.Fatalf("folder of failed production kept: %s", p.Dir)
		}
		if ts, _ := e.st.ListTasks(context.Background(), p.ID); len(ts) != 0 {
			t.Fatalf("tasks created: %v", ts)
		}
	}
	renameFile = os.Rename
	code, body = e.createWithVideos(t, research, script, []string{a.Token, b.Token})
	wantCode(t, "again", code, body, 201)
}

func TestUploadRecordsSHA256(t *testing.T) {
	e := uploadEnv(t, nil, nil, nil)
	research, script := e.namedProfile(t, "research", "claude"), e.namedProfile(t, "script", "codex")
	content := mp4Bytes()
	sum := sha256.Sum256(content)
	want := hex.EncodeToString(sum[:])
	a := e.uploadOK(t, "klip.mp4", content)
	b, err := os.ReadFile(filepath.Join(e.uploadsRoot(), a.Token, "upload.json"))
	if err != nil {
		t.Fatal(err)
	}
	var up struct{ SHA256 string }
	if json.Unmarshal(b, &up) != nil || up.SHA256 != want {
		t.Fatalf("upload.json %s, want sha256 %s", b, want)
	}
	code, body := e.createWithVideos(t, research, script, []string{a.Token})
	wantCode(t, "create", code, body, 201)
	pid := decode[prodResp](t, body).Production["id"].(string)
	mb, _ := os.ReadFile(filepath.Join(realHome(t), "productions", pid, "source/lokal-klip/meta.json"))
	var meta struct{ SHA256 string }
	if json.Unmarshal(mb, &meta) != nil || meta.SHA256 != want {
		t.Fatalf("meta.json %s", mb)
	}
}
