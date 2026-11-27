package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openace/internal/store"
)

type skipJSON struct {
	Video  string `json:"video"`
	Reason string `json:"reason"`
}

type jobResp struct {
	Job     map[string]any   `json:"job"`
	Tasks   []map[string]any `json:"tasks"`
	Skipped []skipJSON       `json:"skipped"`
	Error   string           `json:"error"`
}

// jobEnv is a production env with uploads, for analysis jobs.
func jobEnv(t *testing.T) *prodEnv {
	t.Helper()
	return uploadEnv(t, nil, nil, nil)
}

func (e *prodEnv) startJob(t *testing.T, kind string, body map[string]any) (int, jobResp, string) {
	t.Helper()
	code, b := e.do(t, "POST", "/api/masterdata/"+kind+"/jobs", body)
	var r jobResp
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatalf("job body %d %s: %v", code, b, err)
	}
	return code, r, string(b)
}

// seenCopy saves a copywriting entry named name learned from key.
func (e *prodEnv) seenCopy(t *testing.T, name, key string) {
	t.Helper()
	if _, err := e.srv.cfg.Store.CreateCopywriting(context.Background(), store.Copywriting{Name: name, Format: "f",
		Source: store.SourceInfo{Key: key}, SigKey: "sig-" + name}); err != nil {
		t.Fatal(err)
	}
}

func (e *prodEnv) productionCount(t *testing.T) int {
	t.Helper()
	ps, err := e.srv.cfg.Store.ListProductions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(ps)
}

func jobDir(t *testing.T, r jobResp) string {
	t.Helper()
	return filepath.Join(realHome(t), "productions", r.Job["id"].(string))
}

func TestJobAllSkippedCreatesNothing(t *testing.T) {
	e := jobEnv(t)
	e.seenCopy(t, "Hook tanya", "youtube:dQw4w9WgXcQ")
	code, r, body := e.startJob(t, "copywriting", map[string]any{"sourceUrls": []string{"https://youtu.be/dQw4w9WgXcQ"}})
	if code != 200 || !strings.Contains(body, `"job":null`) || len(r.Skipped) != 1 ||
		r.Skipped[0].Reason != "already analyzed: saved as Hook tanya" || r.Skipped[0].Video != "https://youtu.be/dQw4w9WgXcQ" {
		t.Fatalf("%d %s", code, body)
	}
	if n := e.productionCount(t); n != 0 {
		t.Fatalf("%d productions", n)
	}
}

func TestJobUnknownKind(t *testing.T) {
	e := jobEnv(t)
	code, body := e.do(t, "POST", "/api/masterdata/content/jobs", map[string]any{"sourceUrls": []string{"https://youtu.be/dQw4w9WgXcQ"}})
	if code != http.StatusNotFound {
		t.Fatalf("%d %s", code, body)
	}
}

func TestJobDuplicateLinkForms(t *testing.T) {
	e := jobEnv(t)
	prof := e.profile(t, "claude")
	code, r, body := e.startJob(t, "copywriting", map[string]any{"profileId": prof,
		"sourceUrls": []string{"https://youtu.be/dQw4w9WgXcQ", "https://www.youtube.com/watch?v=dQw4w9WgXcQ"}})
	if code != 201 || r.Job["title"] != "copywriting analysis: 1 video" || len(r.Skipped) != 1 || r.Skipped[0].Reason != "duplicate" ||
		r.Skipped[0].Video != "https://www.youtube.com/watch?v=dQw4w9WgXcQ" {
		t.Fatalf("%d %s", code, body)
	}
	if urls, _ := r.Job["sourceUrls"].([]any); len(urls) != 1 || urls[0] != "https://youtu.be/dQw4w9WgXcQ" {
		t.Fatalf("sourceUrls %v", r.Job["sourceUrls"])
	}
	if r.Job["language"] != "en" {
		t.Fatalf("job language %v, want en", r.Job["language"])
	}
}

func TestJobPartialSkipBrief(t *testing.T) {
	e := jobEnv(t)
	prof := e.profile(t, "claude")
	e.seenCopy(t, "Lama", "youtube:aaaaaaaaaaa")
	code, r, body := e.startJob(t, "copywriting", map[string]any{"profileId": prof,
		"sourceUrls": []string{"https://youtu.be/aaaaaaaaaaa", "https://youtu.be/bbbbbbbbbbb"}})
	if code != 201 || r.Job["kind"] != "copywriting" || len(r.Tasks) != 1 || r.Tasks[0]["roleId"] != "copy-analyst" ||
		r.Tasks[0]["profileId"] != prof || len(r.Skipped) != 1 {
		t.Fatalf("%d %s", code, body)
	}
	b, err := os.ReadFile(filepath.Join(jobDir(t, r), "brief.md"))
	if err != nil {
		t.Fatal(err)
	}
	brief := string(b)
	v, d := strings.Index(brief, "## Video"), strings.Index(brief, "## Skipped")
	if v < 0 || d < v {
		t.Fatalf("brief:\n%s", brief)
	}
	if !strings.Contains(brief[v:d], "https://youtu.be/bbbbbbbbbbb") || strings.Contains(brief[v:d], "aaaaaaaaaaa") ||
		!strings.Contains(brief[d:], "https://youtu.be/aaaaaaaaaaa: already analyzed: saved as Lama") {
		t.Fatalf("brief:\n%s", brief)
	}
	// The job is not a content production.
	_, lb := e.do(t, "GET", "/api/productions", nil)
	if strings.TrimSpace(string(lb)) != "[]" {
		t.Fatalf("content list %s", lb)
	}
	// Its new video is now being analysed.
	keys, err := e.srv.cfg.Store.RunningJobKeys(context.Background(), "copywriting")
	if err != nil || !keys["youtube:bbbbbbbbbbb"] || keys["youtube:aaaaaaaaaaa"] {
		t.Fatalf("running %v %v", keys, err)
	}
}

func TestJobRunningKeysAndFailedRelease(t *testing.T) {
	e := jobEnv(t)
	prof := e.profile(t, "claude")
	body := map[string]any{"profileId": prof, "sourceUrls": []string{"https://youtu.be/dQw4w9WgXcQ"}}
	code, first, b := e.startJob(t, "copywriting", body)
	if code != 201 {
		t.Fatalf("first: %d %s", code, b)
	}
	code, r, b := e.startJob(t, "copywriting", map[string]any{"profileId": prof,
		"sourceUrls": []string{"https://www.youtube.com/shorts/dQw4w9WgXcQ"}})
	if code != 200 || r.Job != nil || len(r.Skipped) != 1 || r.Skipped[0].Reason != "being analyzed" {
		t.Fatalf("again: %d %s", code, b)
	}
	// Another kind is not blocked by it.
	if code, _, b := e.startJob(t, "visual", map[string]any{"profileId": prof,
		"sourceUrls": []string{"https://youtu.be/dQw4w9WgXcQ", "https://youtu.be/bbbbbbbbbbb"}}); code != 201 {
		t.Fatalf("visual: %d %s", code, b)
	}
	// The first job's task fails: its video may be analysed again.
	tk, err := e.srv.cfg.Store.GetTask(context.Background(), first.Tasks[0]["id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	tk.Status = "failed"
	if err := e.srv.cfg.Store.UpdateTask(context.Background(), tk); err != nil {
		t.Fatal(err)
	}
	if code, r, b := e.startJob(t, "copywriting", body); code != 201 || len(r.Skipped) != 0 {
		t.Fatalf("after failure: %d %s", code, b)
	}
}

func TestJobVisualThresholds(t *testing.T) {
	e := jobEnv(t)
	prof := e.profile(t, "claude")
	code, r, b := e.startJob(t, "visual", map[string]any{"profileId": prof, "sourceUrls": []string{"https://youtu.be/aaaaaaaaaaa"}})
	if code != 400 || r.Error != "a visual style needs at least 2 videos" {
		t.Fatalf("one: %d %s", code, b)
	}
	if err := e.srv.cfg.Store.RecordSeen(context.Background(), "visual", []string{"youtube:aaaaaaaaaaa"}, "same", "x"); err != nil {
		t.Fatal(err)
	}
	code, r, b = e.startJob(t, "visual", map[string]any{"profileId": prof,
		"sourceUrls": []string{"https://youtu.be/aaaaaaaaaaa", "https://youtu.be/bbbbbbbbbbb"}})
	if code != 400 || r.Error != "a visual style needs at least 2 new videos" || len(r.Skipped) != 1 ||
		!strings.HasPrefix(r.Skipped[0].Reason, "already analyzed") {
		t.Fatalf("one new: %d %s", code, b)
	}
	var many []string
	for i := range 11 {
		many = append(many, fmt.Sprintf("https://youtu.be/vid%08d", i))
	}
	code, r, b = e.startJob(t, "visual", map[string]any{"profileId": prof, "sourceUrls": many})
	if code != 400 || r.Error != "at most 10 videos per job" {
		t.Fatalf("eleven: %d %s", code, b)
	}
	code, r, b = e.startJob(t, "copywriting", map[string]any{"profileId": prof, "sourceUrls": []string{" "}})
	if code != 400 || r.Error != "add at least one video" {
		t.Fatalf("none: %d %s", code, b)
	}
	code, _, b = e.startJob(t, "copywriting", map[string]any{"profileId": prof, "sourceUrls": []string{"https://example.com/v"}})
	if code != 400 {
		t.Fatalf("bad link: %d %s", code, b)
	}
	if n := e.productionCount(t); n != 0 {
		t.Fatalf("%d productions", n)
	}
	// Two new ones start a job titled for Visual, with the style name.
	code, r, b = e.startJob(t, "visual", map[string]any{"profileId": prof, "name": "Cat air",
		"sourceUrls": []string{"https://youtu.be/bbbbbbbbbbb", "https://youtu.be/ccccccccccc"}})
	if code != 201 || r.Job["title"] != "visual analysis: 2 videos" || r.Job["kind"] != "visual" || r.Tasks[0]["roleId"] != "visual-analyst" {
		t.Fatalf("two: %d %s", code, b)
	}
	brief, _ := os.ReadFile(filepath.Join(jobDir(t, r), "brief.md"))
	if !strings.Contains(string(brief), "## Style name\n\nCat air") {
		t.Fatalf("brief:\n%s", brief)
	}
}

// stripUploadHash rewrites tok's upload.json without its sha256, as uploads
// made before hashing existed.
func stripUploadHash(t *testing.T, e *prodEnv, tok string) {
	t.Helper()
	p := filepath.Join(e.uploadsRoot(), tok, uploadMetaName)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var m uploadMeta
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	m.SHA256 = ""
	b, _ = json.Marshal(m)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestJobUploadWithoutHash(t *testing.T) {
	e := jobEnv(t)
	prof := e.profile(t, "claude")
	content := mp4Bytes()
	sum := sha256.Sum256(content)
	e.seenCopy(t, "Unggahan lama", "upload:"+hex.EncodeToString(sum[:]))
	old := e.uploadOK(t, "lama.mp4", content)
	stripUploadHash(t, e, old.Token)
	code, r, b := e.startJob(t, "copywriting", map[string]any{"profileId": prof, "sourceVideos": []string{old.Token}})
	if code != 200 || r.Job != nil || len(r.Skipped) != 1 || r.Skipped[0].Video != "lama.mp4" ||
		r.Skipped[0].Reason != "already analyzed: saved as Unggahan lama" {
		t.Fatalf("%d %s", code, b)
	}
	// The skipped upload is kept, so its token still works.
	if _, err := os.Stat(filepath.Join(e.uploadsRoot(), old.Token)); err != nil {
		t.Fatal(err)
	}

	// The same content uploaded twice counts once; a new upload without a
	// hash is placed with the hash computed.
	other := append(mp4Bytes(), 1, 2, 3)
	a := e.uploadOK(t, "a.mp4", other)
	c := e.uploadOK(t, "c.mp4", other)
	stripUploadHash(t, e, a.Token)
	code, r, b = e.startJob(t, "copywriting", map[string]any{"profileId": prof, "sourceVideos": []string{a.Token, c.Token}})
	if code != 201 || len(r.Skipped) != 1 || r.Skipped[0].Video != "c.mp4" || r.Skipped[0].Reason != "duplicate" {
		t.Fatalf("pair: %d %s", code, b)
	}
	vids, _ := r.Job["sourceVideos"].([]any)
	if len(vids) != 1 {
		t.Fatalf("sourceVideos %v", r.Job["sourceVideos"])
	}
	dir := jobDir(t, r)
	if _, err := os.Stat(filepath.Join(dir, vids[0].(string))); err != nil {
		t.Fatal(err)
	}
	mb, err := os.ReadFile(filepath.Join(dir, filepath.Dir(vids[0].(string)), "meta.json"))
	osum := sha256.Sum256(other)
	if err != nil || !strings.Contains(string(mb), hex.EncodeToString(osum[:])) {
		t.Fatalf("meta %s %v", mb, err)
	}
	if _, err := os.Stat(filepath.Join(e.uploadsRoot(), a.Token)); !os.IsNotExist(err) {
		t.Fatalf("placed upload left: %v", err)
	}
	keys, _ := e.srv.cfg.Store.RunningJobKeys(context.Background(), "copywriting")
	if !keys["upload:"+hex.EncodeToString(osum[:])] {
		t.Fatalf("running %v", keys)
	}
}

func TestJobTeamMissing(t *testing.T) {
	e := jobEnv(t)
	prof := e.profile(t, "claude")
	if err := e.srv.cfg.Library.DeleteTeam(context.Background(), "analisis-visual"); err != nil {
		t.Fatal(err)
	}
	code, r, b := e.startJob(t, "visual", map[string]any{"profileId": prof,
		"sourceUrls": []string{"https://youtu.be/aaaaaaaaaaa", "https://youtu.be/bbbbbbbbbbb"}})
	if code != http.StatusConflict || r.Error != "team analisis-visual does not exist; restart OpenACE to restore it" {
		t.Fatalf("%d %s", code, b)
	}
}

func TestJobProfile(t *testing.T) {
	e := jobEnv(t)
	urls := []string{"https://youtu.be/aaaaaaaaaaa"}
	code, r, b := e.startJob(t, "copywriting", map[string]any{"sourceUrls": urls})
	if code != 400 || r.Error != "choose an agent profile" {
		t.Fatalf("none: %d %s", code, b)
	}
	code, r, b = e.startJob(t, "copywriting", map[string]any{"sourceUrls": urls, "profileId": "nope"})
	if code != 400 || r.Error != "profile not found" {
		t.Fatalf("unknown: %d %s", code, b)
	}
	if n := e.productionCount(t); n != 0 {
		t.Fatalf("%d productions", n)
	}
	// The role's default profile is used when the request names none.
	prof := e.profile(t, "claude")
	role, err := e.srv.cfg.Library.Role(context.Background(), "copy-analyst")
	if err != nil {
		t.Fatal(err)
	}
	role.DefaultProfileID = prof
	if err := e.srv.cfg.Library.SaveRole(context.Background(), role); err != nil {
		t.Fatal(err)
	}
	code, r, b = e.startJob(t, "copywriting", map[string]any{"sourceUrls": urls})
	if code != 201 || r.Tasks[0]["profileId"] != prof {
		t.Fatalf("default: %d %s", code, b)
	}
}
