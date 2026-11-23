package server

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openace/internal/catalog"
	"openace/internal/store"
	"openace/internal/tools/image"
)

var titleVideoRoleIDs = []string{"researcher", "narration-writer", "narrator", "storyboarder", "animator", "reviewer", "publisher"}

func tvRoles(profile string) map[string]string {
	m := map[string]string{}
	for _, r := range titleVideoRoleIDs {
		m[r] = profile
	}
	return m
}

func tvEnv(t *testing.T) (*prodEnv, *fakeEleven) {
	t.Helper()
	f := newFakeEleven(t)
	e := ttsEnv(t, map[string]string{"": sleepScript}, f, false, func(c *Config) { c.MasterDataRoot = t.TempDir(); c.PersonasRoot = t.TempDir() })
	return e, f
}

func tvSeed(t *testing.T, e *prodEnv, persona store.Persona) (pid, cid, vid string) {
	t.Helper()
	ctx := context.Background()
	st := e.srv.cfg.Store
	p, err := st.CreatePersona(ctx, persona)
	if err != nil {
		t.Fatal(err)
	}
	cw, err := st.CreateCopywriting(ctx, store.Copywriting{Name: "Hook", Format: "# F", SigKey: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	vs, err := st.CreateVisualStyle(ctx, store.VisualStyle{Name: "Flat", Family: "f", ArtStyle: "a", Summary: "s", Style: "g", SigKey: "v1", Frames: []string{"01.jpg", "02.jpg", "03.jpg"}})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(e.srv.cfg.MasterDataRoot, "visual", vs.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"01.jpg", "02.jpg"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("img"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return p.ID, cw.ID, vs.ID
}

func TestTitleVideoChecks(t *testing.T) {
	e, _ := tvEnv(t)
	ctx := context.Background()
	prof := e.profile(t, "claude")
	pid, cid, vid := tvSeed(t, e, store.Persona{Name: "P", Identity: []byte(`{}`)})
	in := func() titleVideoInput {
		return titleVideoInput{Title: "T", PersonaID: pid, CopywritingID: cid, VisualStyleID: vid, Roles: tvRoles(prof)}
	}
	check := func(name string, in titleVideoInput, code int, msg string) {
		t.Helper()
		_, _, c, m := e.srv.startTitleVideo(ctx, in)
		if c != code || m != msg {
			t.Fatalf("%s: got %d %q, want %d %q", name, c, m, code, msg)
		}
		if n := e.productionCount(t); n != 0 {
			t.Fatalf("%s: %d productions", name, n)
		}
	}
	x := in()
	x.PersonaID = "nope"
	check("persona", x, 400, errNoPersona)
	x = in()
	x.CopywritingID = "nope"
	check("copy", x, 400, errNoCopywriting)
	x = in()
	x.VisualStyleID = "nope"
	check("style", x, 400, errNoVisualStyle)
	check("key", in(), 400, "kunci ElevenLabs belum diisi; isi di halaman Agent")
	e.putElevenKey(t)
	check("voice", in(), 400, "pilih suara untuk persona ini, atau suara default di halaman Agent")
	if err := e.srv.cfg.Store.PutSetting(ctx, "tts.voice", "d1"); err != nil {
		t.Fatal(err)
	}
	x = in()
	x.Roles = nil
	check("role", x, 400, "peran researcher belum punya profil")
	x = in()
	x.Roles = tvRoles("nope")
	check("profile", x, 400, "profil untuk peran researcher tidak ditemukan")
	if err := e.srv.cfg.Library.DeleteTeam(ctx, catalog.TitleVideoTeam); err != nil {
		t.Fatal(err)
	}
	check("team", in(), 409, "team judul-ke-video tidak ada; jalankan ulang OpenACE untuk memulihkannya")
}

func tvPost(t *testing.T, e *prodEnv, pid, cid, vid, prof string) prodResp {
	t.Helper()
	code, body := e.do(t, "POST", "/api/productions", map[string]any{"title": "Judul X", "teamId": catalog.TitleVideoTeam,
		"personaId": pid, "copywritingId": cid, "visualStyleId": vid, "roles": tvRoles(prof), "brief": "diabaikan"})
	if code != 201 {
		t.Fatalf("create: %d %s", code, body)
	}
	return decode[prodResp](t, body)
}

func TestTitleVideoBriefFiles(t *testing.T) {
	e, _ := tvEnv(t)
	e.putElevenKey(t)
	prof := e.profile(t, "claude")
	pid, cid, vid := tvSeed(t, e, store.Persona{Name: "Brand", Identity: []byte(`{"voice":"v1","colors":[{"name":"Merah","hex":"#f00","role":"utama"}],"fonts":{"heading":"Inter","body":"Lato"}}`), Logo: "logo.png"})
	pdir := filepath.Join(e.srv.cfg.PersonasRoot, pid)
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pdir, "logo.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := tvPost(t, e, pid, cid, vid, prof)
	got, err := e.srv.cfg.Store.GetProduction(context.Background(), r.Production["id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if got.PersonaID != pid || got.CopywritingID != cid || got.VisualStyleID != vid {
		t.Fatalf("ids: %+v", got)
	}
	dir := filepath.Join(realHome(t), "productions", r.Production["id"].(string), "brief")
	read := func(n string) string {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if s := read("item.md"); !strings.Contains(s, "# Judul X") || !strings.Contains(s, "Goal: (tidak diisi)") {
		t.Fatalf("item.md: %q", s)
	}
	if read("voice.txt") != "v1" {
		t.Fatalf("voice.txt: %q", read("voice.txt"))
	}
	for _, n := range []string{"persona.md", "copywriting.md", "visual.md", "logo.png"} {
		read(n)
	}
	ents, err := os.ReadDir(filepath.Join(dir, "visual"))
	if err != nil || len(ents) != 2 {
		t.Fatalf("visual/: %v %v", ents, err)
	}
}

// A title-video production copies and locks the chosen assets and checks the
// image engine, like every other team; a bad asset or engine creates nothing.
func TestTitleVideoAssetsAndEngine(t *testing.T) {
	f := newFakeEleven(t)
	e := ttsEnv(t, map[string]string{"": sleepScript}, f, false, func(c *Config) {
		c.MasterDataRoot = t.TempDir()
		c.PersonasRoot = t.TempDir()
		c.AssetsRoot = filepath.Join(t.TempDir(), "assets")
	})
	e.putElevenKey(t)
	ctx := context.Background()
	if err := e.srv.cfg.Store.PutSetting(ctx, "tts.voice", "d1"); err != nil {
		t.Fatal(err)
	}
	if err := e.srv.cfg.Store.SeedImageEngines(ctx, image.Builtins()); err != nil {
		t.Fatal(err)
	}
	prof := e.profile(t, "claude")
	pid, cid, vid := tvSeed(t, e, store.Persona{Name: "P", Identity: []byte(`{}`)})
	a := e.mkAsset(t, "Lebah", upFile{"a.png", png("1")})
	post := func(extra map[string]any) (int, []byte) {
		body := map[string]any{"title": "Judul X", "teamId": catalog.TitleVideoTeam,
			"personaId": pid, "copywritingId": cid, "visualStyleId": vid, "roles": tvRoles(prof)}
		for k, v := range extra {
			body[k] = v
		}
		return e.do(t, "POST", "/api/productions", body)
	}
	code, body := post(map[string]any{"assetIds": []string{"nope"}})
	if code != http.StatusBadRequest || !strings.Contains(string(body), "aset tidak ditemukan atau belum aktif: nope") {
		t.Fatalf("bad asset: %d %s", code, body)
	}
	code, body = post(map[string]any{"imageEngine": "nope"})
	if code != http.StatusBadRequest || !strings.Contains(string(body), "mesin gambar tidak dikenal: nope") {
		t.Fatalf("bad engine: %d %s", code, body)
	}
	if n := e.productionCount(t); n != 0 {
		t.Fatalf("%d productions after refused requests", n)
	}
	code, body = post(map[string]any{"assetIds": []string{a.ID}, "imageEngine": "codex-cli"})
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	id, _ := decode[prodResp](t, body).Production["id"].(string)
	p, err := e.st.GetProduction(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if p.ImageEngine != "codex-cli" {
		t.Fatalf("image engine %q", p.ImageEngine)
	}
	if got, err := os.ReadFile(filepath.Join(p.Dir, "assets", a.ID, "v1", "a.png")); err != nil || !bytes.Equal(got, png("1")) {
		t.Fatalf("asset not copied: %v", err)
	}
	if l, _ := e.st.ListProductionAssets(ctx, id); len(l) != 1 || l[0].AssetID != a.ID {
		t.Fatalf("locks: %+v", l)
	}
	if _, err := os.Stat(filepath.Join(p.Dir, "brief", "item.md")); err != nil {
		t.Fatal("brief not written:", err)
	}
}

func TestTitleVideoBarePersona(t *testing.T) {
	e, _ := tvEnv(t)
	e.putElevenKey(t)
	if err := e.srv.cfg.Store.PutSetting(context.Background(), "tts.voice", "d1"); err != nil {
		t.Fatal(err)
	}
	prof := e.profile(t, "claude")
	pid, cid, vid := tvSeed(t, e, store.Persona{Name: "Polos", Identity: []byte(`{}`)})
	r := tvPost(t, e, pid, cid, vid, prof)
	dir := filepath.Join(realHome(t), "productions", r.Production["id"].(string), "brief")
	b, err := os.ReadFile(filepath.Join(dir, "persona.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "## Warna") || strings.Contains(string(b), "## Font") {
		t.Fatalf("persona.md: %s", b)
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "logo.*")); len(m) != 0 {
		t.Fatalf("logo: %v", m)
	}
	if v, err := os.ReadFile(filepath.Join(dir, "voice.txt")); err != nil || len(v) != 0 {
		t.Fatalf("voice.txt: %q %v", v, err)
	}
}

func TestTTSVoicesRoute(t *testing.T) {
	e, _ := tvEnv(t)
	code, body := e.do(t, "GET", "/api/tts/voices", nil)
	if code != 400 || decode[map[string]string](t, body)["error"] != "kunci elevenlabs belum diisi di halaman Agent" {
		t.Fatalf("no key: %d %s", code, body)
	}
	e.putElevenKey(t)
	code, body = e.do(t, "GET", "/api/tts/voices", nil)
	if code != 200 {
		t.Fatalf("voices: %d %s", code, body)
	}
	vs := decode[[]map[string]any](t, body)
	if len(vs) != 2 || vs[0]["id"] != "v1" || vs[0]["name"] != "Rani" {
		t.Fatalf("voices: %s", body)
	}
}

func tvPlanItem(t *testing.T, e *prodEnv, pid, cid, vid string) store.PlanItem {
	t.Helper()
	ctx := context.Background()
	st := e.srv.cfg.Store
	pl, err := st.CreatePlan(ctx, store.ContentPlan{PersonaID: pid, CopywritingID: cid, VisualStyleID: vid,
		StartDate: "2026-11-24", Days: 1, PerDay: 1, GenerateMode: "now", Direction: "fokus promo"})
	if err != nil {
		t.Fatal(err)
	}
	items, err := st.ReplacePlanItems(ctx, pl.ID, []store.PlanItem{{Date: "2026-11-25", Slot: 1, Title: "Tiga Kebiasaan Kopi", Goal: "ajak coba kopi susu", CopywritingID: cid, VisualStyleID: vid}})
	if err != nil {
		t.Fatal(err)
	}
	return items[0]
}

func TestProducePlanItem(t *testing.T) {
	e, _ := tvEnv(t)
	e.putElevenKey(t)
	prof := e.profile(t, "claude")
	pid, cid, vid := tvSeed(t, e, store.Persona{Name: "Brand", Identity: []byte(`{"voice":"v1"}`)})
	it := tvPlanItem(t, e, pid, cid, vid)
	url := "/api/plan-items/" + it.ID + "/produce"

	code, body := e.do(t, "POST", url, map[string]any{"roles": tvRoles(prof)})
	if code != 201 {
		t.Fatalf("produce: %d %s", code, body)
	}
	got := decode[struct {
		Production map[string]any   `json:"production"`
		Tasks      []map[string]any `json:"tasks"`
		Item       struct {
			Status       string `json:"status"`
			ProductionID string `json:"productionId"`
		} `json:"item"`
	}](t, body)
	prodID, _ := got.Production["id"].(string)
	if prodID == "" || got.Production["title"] != "Tiga Kebiasaan Kopi" || len(got.Tasks) == 0 {
		t.Fatalf("production: %s", body)
	}
	if got.Item.Status != store.PlanItemProducing || got.Item.ProductionID != prodID {
		t.Fatalf("item: %+v", got.Item)
	}
	stored, err := e.srv.cfg.Store.GetPlanItem(context.Background(), it.ID)
	if err != nil || stored.Status != store.PlanItemProducing || stored.ProductionID != prodID {
		t.Fatalf("stored item: %+v %v", stored, err)
	}
	b, err := os.ReadFile(filepath.Join(realHome(t), "productions", prodID, "brief", "item.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ajak coba kopi susu", "2026-11-25", "fokus promo"} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("item.md lacks %q: %s", want, b)
		}
	}

	code, body = e.do(t, "POST", url, map[string]any{"roles": tvRoles(prof)})
	if code != 409 || !strings.Contains(string(body), "item ini sudah diproduksi") {
		t.Fatalf("second: %d %s", code, body)
	}
	if n := e.productionCount(t); n != 1 {
		t.Fatalf("%d productions", n)
	}
	if code, _ := e.do(t, "POST", "/api/plan-items/nope/produce", map[string]any{}); code != 404 {
		t.Fatalf("unknown: %d", code)
	}
}

func TestProductionMasterDataNames(t *testing.T) {
	e, _ := tvEnv(t)
	e.putElevenKey(t)
	prof := e.profile(t, "claude")
	pid, cid, vid := tvSeed(t, e, store.Persona{Name: "Brand", Identity: []byte(`{"voice":"v1"}`)})
	r := tvPost(t, e, pid, cid, vid, prof)
	prodID := r.Production["id"].(string)
	ref := func(m map[string]any, key string) map[string]any {
		t.Helper()
		v, ok := m[key].(map[string]any)
		if !ok {
			t.Fatalf("%s: %v", key, m[key])
		}
		return v
	}
	if ref(r.Production, "persona")["name"] != "Brand" || ref(r.Production, "persona")["id"] != pid ||
		ref(r.Production, "copywriting")["name"] != "Hook" || ref(r.Production, "visualStyle")["name"] != "Flat" {
		t.Fatalf("names: %v", r.Production)
	}
	if err := e.srv.cfg.Store.DeleteCopywriting(context.Background(), cid); err != nil {
		t.Fatal(err)
	}
	code, body := e.do(t, "GET", "/api/productions/"+prodID, nil)
	if code != 200 {
		t.Fatalf("get: %d %s", code, body)
	}
	if got := ref(decode[prodResp](t, body).Production, "copywriting"); got["name"] != "(dihapus)" || got["id"] != cid {
		t.Fatalf("deleted: %v", got)
	}
	// A production without master data has null refs, in the list too.
	plain := e.createProduction(t, prof, prof)
	for _, key := range []string{"persona", "copywriting", "visualStyle"} {
		if v, ok := plain.Production[key]; !ok || v != nil {
			t.Fatalf("%s: %v %v", key, v, ok)
		}
	}
	code, body = e.do(t, "GET", "/api/productions", nil)
	if code != 200 {
		t.Fatalf("list: %d %s", code, body)
	}
	named := 0
	for _, p := range decode[[]map[string]any](t, body) {
		if p["id"] == prodID {
			named++
			if ref(p, "visualStyle")["name"] != "Flat" {
				t.Fatalf("list: %v", p)
			}
		}
	}
	if named != 1 {
		t.Fatalf("list missing production: %s", body)
	}
}
