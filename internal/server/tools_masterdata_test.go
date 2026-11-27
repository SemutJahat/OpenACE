package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func masterEnv(t *testing.T) (*prodEnv, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "masterdata")
	e := newProdEnv(t, map[string]string{"": sleepScript}, func(c *Config) { c.MasterDataRoot = root })
	return e, root
}

// ytMeta writes source/<name>/meta.json as yt-dlp's fetch does.
func ytMeta(t *testing.T, it imageTask, name, id string) string {
	t.Helper()
	rel := "source/" + name
	writeProdFile(t, it.dir, rel+"/meta.json",
		`{"platform":"youtube","id":"`+id+`","webpageUrl":"https://www.youtube.com/watch?v=`+id+`","creator":"Budi","title":"Judul `+id+`"}`)
	return rel
}

const copySig = `{"hookType":"Pertanyaan","structure":["Hook","Masalah","Solusi"],"ctaPattern":"Klik link","persuasion":"social proof","length":"short"}`

func writeCopyFiles(t *testing.T, it imageTask, sig string) {
	t.Helper()
	writeProdFile(t, it.dir, "analysis/sig.json", sig)
	writeProdFile(t, it.dir, "analysis/format.md", "# Format\nHook dulu.")
	writeProdFile(t, it.dir, "analysis/transcript.txt", "[0:00] Halo")
}

func copySave(e *prodEnv, t *testing.T, it imageTask, source, name string) (int, string) {
	return e.agentCall(t, "copywriting-save", it.body(map[string]any{"source": source, "name": name, "language": "id",
		"signature": "analysis/sig.json", "format": "analysis/format.md", "transcript": "analysis/transcript.txt"}))
}

func TestCopywritingCheckSaveList(t *testing.T) {
	e, _ := masterEnv(t)
	it := e.roleTask(t, "copy-analyst")
	src := ytMeta(t, it, "youtube-a", "aaaaaaaaaaa")
	writeCopyFiles(t, it, copySig)

	type check struct{ Key, Status, Result, EntryID, EntryName string }
	code, body := e.agentCall(t, "copywriting-check", it.body(map[string]any{"source": src}))
	if c := decode[check](t, []byte(body)); code != 200 || c.Status != "baru" || c.Key != "youtube:aaaaaaaaaaa" {
		t.Fatalf("check: %d %s", code, body)
	}
	code, body = copySave(e, t, it, src, "Hook tanya")
	if code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	saved := decode[struct{ ID, Name string }](t, []byte(body))
	if saved.ID == "" || saved.Name != "Hook tanya" {
		t.Fatalf("save body %s", body)
	}
	code, body = e.agentCall(t, "copywriting-check", it.body(map[string]any{"source": src}))
	c := decode[check](t, []byte(body))
	if code != 200 || c.Status != "sudah" || c.Result != "saved" || c.EntryID != saved.ID || c.EntryName != "Hook tanya" {
		t.Fatalf("check again: %d %s", code, body)
	}
	// Saving the same video again is a conflict.
	if code, body = copySave(e, t, it, src, "Lagi"); code != http.StatusConflict {
		t.Fatalf("resave: %d %s", code, body)
	}
	code, body = e.agentCall(t, "copywriting-list", it.body(map[string]any{}))
	var list []struct {
		ID, Name  string
		Signature map[string]any
	}
	if code != 200 || json.Unmarshal([]byte(body), &list) != nil || len(list) != 1 || list[0].ID != saved.ID || list[0].Signature["hookType"] != "Pertanyaan" {
		t.Fatalf("list: %d %s", code, body)
	}
}

func TestCopywritingSaveDuplicateStyle(t *testing.T) {
	e, _ := masterEnv(t)
	it := e.roleTask(t, "copy-analyst")
	a := ytMeta(t, it, "youtube-a", "aaaaaaaaaaa")
	b := ytMeta(t, it, "youtube-b", "bbbbbbbbbbb")
	writeCopyFiles(t, it, copySig)
	if code, body := copySave(e, t, it, a, "Hook tanya"); code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	writeProdFile(t, it.dir, "analysis/sig.json",
		`{"hookType":"  pertanyaan ","structure":["hook","MASALAH","solusi "],"ctaPattern":"klik   LINK","length":"short"}`)
	code, body := copySave(e, t, it, b, "Kembar")
	if code != http.StatusConflict || !strings.Contains(body, "same as Hook tanya") {
		t.Fatalf("duplicate: %d %s", code, body)
	}
}

func TestCopywritingSaveDropsBlankStructure(t *testing.T) {
	e, _ := masterEnv(t)
	it := e.roleTask(t, "copy-analyst")
	a := ytMeta(t, it, "youtube-a", "aaaaaaaaaaa")
	b := ytMeta(t, it, "youtube-b", "bbbbbbbbbbb")
	writeCopyFiles(t, it, `{"hookType":"Pertanyaan","structure":["Hook","","  ","CTA"],"ctaPattern":"Klik link","length":"short"}`)
	if code, body := copySave(e, t, it, a, "Hook tanya"); code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	code, body := e.agentCall(t, "copywriting-list", it.body(map[string]any{}))
	var list []struct{ Signature struct{ Structure []string } }
	if code != 200 || json.Unmarshal([]byte(body), &list) != nil || len(list) != 1 {
		t.Fatalf("list: %d %s", code, body)
	}
	if got := list[0].Signature.Structure; len(got) != 2 || got[0] != "Hook" || got[1] != "CTA" {
		t.Fatalf("stored structure %q", got)
	}
	// The same structure without blanks is the same format.
	writeProdFile(t, it.dir, "analysis/sig.json", `{"hookType":"Pertanyaan","structure":["Hook","CTA"],"ctaPattern":"Klik link","length":"short"}`)
	if code, body := copySave(e, t, it, b, "Kembar"); code != http.StatusConflict || !strings.Contains(body, "same as Hook tanya") {
		t.Fatalf("duplicate: %d %s", code, body)
	}
}

func TestCopywritingSaveRejects(t *testing.T) {
	e, _ := masterEnv(t)
	it := e.roleTask(t, "copy-analyst")
	a := ytMeta(t, it, "youtube-a", "aaaaaaaaaaa")
	writeProdFile(t, it.dir, "source/kosong/x.txt", "x")
	writeCopyFiles(t, it, copySig)

	if code, body := copySave(e, t, it, "source/kosong", "N"); code != 400 {
		t.Fatalf("no meta: %d %s", code, body)
	}
	writeProdFile(t, it.dir, "analysis/sig.json", `{"structure":["a"],"ctaPattern":"c","length":"short"}`)
	if code, body := copySave(e, t, it, a, "N"); code != 400 || !strings.Contains(body, "hookType") {
		t.Fatalf("no hookType: %d %s", code, body)
	}
	writeProdFile(t, it.dir, "analysis/sig.json", copySig)
	code, body := e.agentCall(t, "copywriting-save", it.body(map[string]any{"source": a, "name": "N", "language": "id",
		"signature": "../x", "format": "analysis/format.md", "transcript": "analysis/transcript.txt"}))
	if code != 400 {
		t.Fatalf("path: %d %s", code, body)
	}
	code, body = e.agentCall(t, "copywriting-save", it.body(map[string]any{"source": a, "name": "N", "language": "indonesia!",
		"signature": "analysis/sig.json", "format": "analysis/format.md", "transcript": "analysis/transcript.txt"}))
	if code != 400 {
		t.Fatalf("language: %d %s", code, body)
	}
	if code, body := copySave(e, t, it, a, "  "); code != 400 {
		t.Fatalf("name: %d %s", code, body)
	}
	// Nothing was saved by the rejected calls.
	_, body = e.agentCall(t, "copywriting-list", it.body(map[string]any{}))
	if strings.TrimSpace(body) != "[]" {
		t.Fatalf("list %s", body)
	}
}

func TestMasterActionsNeedSkill(t *testing.T) {
	e, _ := masterEnv(t)
	it := e.sourceTask(t)
	if code, body := e.agentCall(t, "copywriting-check", it.body(map[string]any{"source": "source/x"})); code != 403 {
		t.Fatalf("copywriting-check: %d %s", code, body)
	}
	if code, body := e.agentCall(t, "visual-save", it.body(map[string]any{"name": "x"})); code != 403 {
		t.Fatalf("visual-save: %d %s", code, body)
	}
	// A copy analyst has no visual skill, and the other way round.
	cp := e.roleTask(t, "copy-analyst")
	if code, body := e.agentCall(t, "visual-list", cp.body(map[string]any{})); code != 403 {
		t.Fatalf("visual-list: %d %s", code, body)
	}
}

const visSig = `{"palette":["#112233","#aabbcc"],"typography":"bold","pacing":"fast","camera":"handheld"}`

func visualBody(it imageTask, over map[string]any) map[string]any {
	b := map[string]any{"name": "Pixar", "summary": "ringkas", "family": "3D & CGI", "artStyle": "Pixar-style 3D",
		"signature": "analysis/vsig.json", "style": "analysis/style.md",
		"sources": []string{"source/youtube-a", "source/youtube-b"},
		"frames":  []string{"frames/1.jpg", "frames/2.jpg", "frames/3.jpg"}}
	for k, v := range over {
		b[k] = v
	}
	return it.body(b)
}

func visualFiles(t *testing.T, it imageTask) {
	t.Helper()
	ytMeta(t, it, "youtube-a", "aaaaaaaaaaa")
	ytMeta(t, it, "youtube-b", "bbbbbbbbbbb")
	ytMeta(t, it, "youtube-c", "ccccccccccc")
	writeProdFile(t, it.dir, "analysis/vsig.json", visSig)
	writeProdFile(t, it.dir, "analysis/style.md", "# Gaya")
	writeProdFile(t, it.dir, "frames/1.jpg", "jpg1")
	writeProdFile(t, it.dir, "frames/2.jpg", "jpg2")
	writeProdFile(t, it.dir, "frames/3.jpg", "jpg3")
	for i := 0; i < 13; i++ {
		writeProdFile(t, it.dir, "many/f"+string(rune('a'+i))+".jpg", "x")
	}
}

func TestVisualSaveCopiesFrames(t *testing.T) {
	e, root := masterEnv(t)
	it := e.roleTask(t, "visual-analyst")
	visualFiles(t, it)

	code, body := e.agentCall(t, "visual-save", visualBody(it, nil))
	if code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	id := decode[struct{ ID string }](t, []byte(body)).ID
	for i, want := range []string{"jpg1", "jpg2", "jpg3"} {
		b, err := os.ReadFile(filepath.Join(root, "visual", id, "0"+string(rune('1'+i))+".jpg"))
		if err != nil || string(b) != want {
			t.Fatalf("frame %d: %q %v", i+1, b, err)
		}
	}
	noTemp := func() {
		ents, _ := os.ReadDir(filepath.Join(root, "visual"))
		for _, en := range ents {
			if strings.HasPrefix(en.Name(), ".tmp-") {
				t.Fatalf("temp left: %s", en.Name())
			}
		}
	}
	noTemp()

	// Same family and art style (different spacing) from another job: 409, no folder.
	it2 := e.roleTask(t, "visual-analyst")
	visualFiles(t, it2)
	code, body = e.agentCall(t, "visual-save", visualBody(it2, map[string]any{"artStyle": " pixar-style  3d", "sources": []string{"source/youtube-b", "source/youtube-c"}}))
	if code != http.StatusConflict || !strings.Contains(body, "same as Pixar") {
		t.Fatalf("again: %d %s", code, body)
	}
	if ents, _ := os.ReadDir(filepath.Join(root, "visual")); len(ents) != 1 {
		t.Fatalf("folders %v", ents)
	}
	// 13 frames, an unknown family and a non-jpg frame are 400.
	many := make([]string, 13)
	for i := range many {
		many[i] = "many/f" + string(rune('a'+i)) + ".jpg"
	}
	for name, over := range map[string]map[string]any{
		"frames": {"artStyle": "Lain", "frames": many},
		"family": {"artStyle": "Lain", "family": "anime"},
		"ext":    {"artStyle": "Lain", "frames": []string{"analysis/style.md"}},
	} {
		if code, body := e.agentCall(t, "visual-save", visualBody(it, over)); code != 400 {
			t.Fatalf("%s: %d %s", name, code, body)
		}
	}
	noTemp()
	if ents, _ := os.ReadDir(filepath.Join(root, "visual")); len(ents) != 1 {
		t.Fatalf("folders %v", ents)
	}
}

func TestVisualSaveOnePerJob(t *testing.T) {
	e, root := masterEnv(t)
	it := e.roleTask(t, "visual-analyst")
	visualFiles(t, it)
	if code, body := e.agentCall(t, "visual-save", visualBody(it, nil)); code != 200 {
		t.Fatalf("first: %d %s", code, body)
	}
	code, body := e.agentCall(t, "visual-save", visualBody(it, map[string]any{"name": "Lain", "artStyle": "Lain", "sources": []string{"source/youtube-b", "source/youtube-c"}}))
	if code != 400 || !strings.Contains(body, "this job has already saved a visual style") {
		t.Fatalf("second: %d %s", code, body)
	}
	if ents, _ := os.ReadDir(filepath.Join(root, "visual")); len(ents) != 1 {
		t.Fatalf("folders %v", ents)
	}
	vs, err := e.srv.cfg.Store.ListVisualStyles(context.Background(), "", "")
	if err != nil || len(vs) != 1 {
		t.Fatalf("styles %v %v", vs, err)
	}
}

func TestVisualSaveCollapsesRepeatedSource(t *testing.T) {
	e, _ := masterEnv(t)
	it := e.roleTask(t, "visual-analyst")
	visualFiles(t, it)
	writeProdFile(t, it.dir, "source/youtube-a2/meta.json", `{"platform":"youtube","id":"aaaaaaaaaaa"}`)
	code, body := e.agentCall(t, "visual-save", visualBody(it, map[string]any{"sources": []string{"source/youtube-a", "source/youtube-a2", "source/youtube-b"}}))
	if code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
}

func TestVisualSaveOneSource(t *testing.T) {
	e, _ := masterEnv(t)
	it := e.roleTask(t, "visual-analyst")
	visualFiles(t, it)
	writeProdFile(t, it.dir, "source/youtube-a2/meta.json", `{"platform":"youtube","id":"aaaaaaaaaaa"}`)
	code, body := e.agentCall(t, "visual-save", visualBody(it, map[string]any{"sources": []string{"source/youtube-a", "source/youtube-a2"}}))
	if code != 200 {
		t.Fatalf("one source: %d %s", code, body)
	}
	vs, err := e.srv.cfg.Store.ListVisualStyles(context.Background(), "", "")
	if err != nil || len(vs) != 1 || len(vs[0].Sources) != 1 || vs[0].ShotPattern {
		t.Fatalf("styles %+v %v", vs, err)
	}
}

const patternStyle = "# Style\n\n## Editing tempo\nfast\n\n## Shot pattern\n| # | seconds |\n|---|---|\n| 1 | 1.2 |\n"

func TestPatternedVisualSharesALook(t *testing.T) {
	e, _ := masterEnv(t)
	var last imageTask
	// Two jobs, the same family and art style, both with a shot pattern.
	// (Without one, the same look is "same as": TestVisualSaveCopiesFrames.)
	for _, src := range []string{"source/youtube-a", "source/youtube-b"} {
		last = e.roleTask(t, "visual-analyst")
		visualFiles(t, last)
		writeProdFile(t, last.dir, "analysis/style.md", patternStyle)
		if code, body := e.agentCall(t, "visual-save", visualBody(last, map[string]any{"sources": []string{src}})); code != 200 {
			t.Fatalf("%s: %d %s", src, code, body)
		}
	}
	code, body := e.agentCall(t, "visual-list", last.body(map[string]any{}))
	if code != 200 {
		t.Fatalf("list: %d %s", code, body)
	}
	items := decode[[]struct {
		Pattern bool `json:"pattern"`
	}](t, []byte(body))
	if len(items) != 2 || !items[0].Pattern || !items[1].Pattern {
		t.Fatalf("list %s", body)
	}
}

func TestVisualSaveNeedsRoot(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": sleepScript}, nil)
	it := e.roleTask(t, "visual-analyst")
	visualFiles(t, it)
	if code, body := e.agentCall(t, "visual-save", visualBody(it, nil)); code != http.StatusServiceUnavailable {
		t.Fatalf("no root: %d %s", code, body)
	}
}

func TestSkipRecordsSame(t *testing.T) {
	e, _ := masterEnv(t)
	it := e.roleTask(t, "visual-analyst")
	visualFiles(t, it)
	// Only a style with a shot pattern keeps its sources seen.
	writeProdFile(t, it.dir, "analysis/style.md", patternStyle)
	code, body := e.agentCall(t, "visual-save", visualBody(it, nil))
	if code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	id := decode[struct{ ID string }](t, []byte(body)).ID
	code, body = e.agentCall(t, "visual-skip", it.body(map[string]any{"sources": []string{"source/youtube-c"}, "sameAs": id}))
	if code != 200 || decode[struct{ Name string }](t, []byte(body)).Name != "Pixar" {
		t.Fatalf("skip: %d %s", code, body)
	}
	code, body = e.agentCall(t, "visual-check", it.body(map[string]any{"source": "source/youtube-c"}))
	c := decode[struct{ Status, Result, EntryID, EntryName string }](t, []byte(body))
	if code != 200 || c.Status != "sudah" || c.Result != "same" || c.EntryName != "Pixar" || c.EntryID != id {
		t.Fatalf("check: %d %s", code, body)
	}
	if code, body = e.agentCall(t, "visual-skip", it.body(map[string]any{"sources": []string{"source/youtube-c"}, "sameAs": "nope"})); code != 400 || !strings.Contains(body, "entry nope does not exist") {
		t.Fatalf("nope: %d %s", code, body)
	}
}

func TestCopywritingSkip(t *testing.T) {
	e, _ := masterEnv(t)
	it := e.roleTask(t, "copy-analyst")
	a := ytMeta(t, it, "youtube-a", "aaaaaaaaaaa")
	b := ytMeta(t, it, "youtube-b", "bbbbbbbbbbb")
	writeCopyFiles(t, it, copySig)
	_, body := copySave(e, t, it, a, "Hook tanya")
	id := decode[struct{ ID string }](t, []byte(body)).ID
	code, body := e.agentCall(t, "copywriting-skip", it.body(map[string]any{"sources": []string{b}, "sameAs": id}))
	if code != 200 || decode[struct{ Name string }](t, []byte(body)).Name != "Hook tanya" {
		t.Fatalf("skip: %d %s", code, body)
	}
	code, body = e.agentCall(t, "copywriting-check", it.body(map[string]any{"source": b}))
	if c := decode[struct{ Status, Result string }](t, []byte(body)); code != 200 || c.Status != "sudah" || c.Result != "same" {
		t.Fatalf("check: %d %s", code, body)
	}
}

func TestSignatureTrailingDataRejectedAndCanonical(t *testing.T) {
	e, _ := masterEnv(t)
	it := e.roleTask(t, "copy-analyst")
	a := ytMeta(t, it, "youtube-a", "aaaaaaaaaaa")
	writeCopyFiles(t, it, copySig+" junk")
	if code, body := copySave(e, t, it, a, "N"); code != 400 {
		t.Fatalf("trailing junk: %d %s", code, body)
	}
	writeProdFile(t, it.dir, "analysis/sig.json", "\n "+copySig+" \n")
	code, body := copySave(e, t, it, a, "N")
	if code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	c, err := e.srv.cfg.Store.GetCopywriting(context.Background(), decode[struct{ ID string }](t, []byte(body)).ID)
	var back map[string]any
	if err != nil || json.Unmarshal(c.Signature, &back) != nil || back["hookType"] != "Pertanyaan" || strings.Contains(string(c.Signature), "\n") {
		t.Fatalf("signature %q %v", c.Signature, err)
	}
	// Visual: same rules.
	vi := e.roleTask(t, "visual-analyst")
	visualFiles(t, vi)
	writeProdFile(t, vi.dir, "analysis/vsig.json", visSig+" junk")
	if code, body := e.agentCall(t, "visual-save", visualBody(vi, nil)); code != 400 {
		t.Fatalf("visual junk: %d %s", code, body)
	}
}
