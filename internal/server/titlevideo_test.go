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
	check("key", in(), 400, "the ElevenLabs key is not set on the Agents page")
	e.putElevenKey(t)
	check("voice", in(), 400, "choose a voice for this persona, or a default voice on the Agents page")
	if err := e.srv.cfg.Store.PutSetting(ctx, "tts.voice", "d1"); err != nil {
		t.Fatal(err)
	}
	x = in()
	x.Roles = nil
	check("role", x, 400, "role researcher has no profile yet")
	x = in()
	x.Roles = tvRoles("nope")
	check("profile", x, 400, "profile for role researcher not found")
	if err := e.srv.cfg.Library.DeleteTeam(ctx, catalog.TitleVideoTeam); err != nil {
		t.Fatal(err)
	}
	check("team", in(), 409, "team judul-ke-video does not exist; restart OpenACE to restore it")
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

// The persona decides the language of a title-to-video production: any
// language sent with the request is ignored and "" is stored.
func TestTitleVideoStoresNoLanguage(t *testing.T) {
	e, _ := tvEnv(t)
	e.putElevenKey(t)
	prof := e.profile(t, "claude")
	pid, cid, vid := tvSeed(t, e, store.Persona{Name: "Brand", Identity: []byte(`{"voice":"v1"}`)})
	code, body := e.do(t, "POST", "/api/productions", map[string]any{"title": "Judul X", "teamId": catalog.TitleVideoTeam,
		"personaId": pid, "copywritingId": cid, "visualStyleId": vid, "roles": tvRoles(prof), "language": "en"})
	if code != 201 {
		t.Fatalf("create: %d %s", code, body)
	}
	if lang, _ := decode[prodResp](t, body).Production["language"].(string); lang != "" {
		t.Fatalf("language %q, want empty", lang)
	}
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
	if s := read("item.md"); !strings.Contains(s, "# Judul X") || !strings.Contains(s, "Goal: (not set)") {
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
	if code != http.StatusBadRequest || !strings.Contains(string(body), "asset not found or not active: nope") {
		t.Fatalf("bad asset: %d %s", code, body)
	}
	code, body = post(map[string]any{"imageEngine": "nope"})
	if code != http.StatusBadRequest || !strings.Contains(string(body), "unknown image engine: nope") {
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
	if v, err := os.ReadFile(filepath.Join(dir, "voice.txt")); err != nil || string(v) != "d1" {
		t.Fatalf("voice.txt: %q %v", v, err)
	}
}

// brief/voice.txt holds the resolved voice reference: the persona's voice, else
// tts.voice, normalised; an unknown Gemini name is refused before anything is made.
func TestTitleVideoResolvedVoice(t *testing.T) {
	e, _ := tvEnv(t)
	e.putElevenKey(t)
	e.putGeminiKey(t)
	ctx := context.Background()
	prof := e.profile(t, "claude")
	_, cid, vid := tvSeed(t, e, store.Persona{Name: "Basis", Identity: []byte(`{}`)})
	persona := func(name, identity string) string {
		t.Helper()
		p, err := e.srv.cfg.Store.CreatePersona(ctx, store.Persona{Name: name, Identity: []byte(identity)})
		if err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	voiceOf := func(identity, setting string) string {
		t.Helper()
		if err := e.srv.cfg.Store.PutSetting(ctx, "tts.voice", setting); err != nil {
			t.Fatal(err)
		}
		pid := persona("P"+identity, identity)
		r := tvPost(t, e, pid, cid, vid, prof)
		b, err := os.ReadFile(filepath.Join(realHome(t), "productions", r.Production["id"].(string), "brief", "voice.txt"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := voiceOf(`{}`, "gemini:kore"); got != "gemini:Kore" {
		t.Fatalf("tts.voice gemini: %q", got)
	}
	if got := voiceOf(`{"voice":"el123"}`, "gemini:kore"); got != "el123" {
		t.Fatalf("elevenlabs: %q", got)
	}
	pid := persona("N", `{"voice":"gemini:Nope"}`)
	_, _, c, m := e.srv.startTitleVideo(ctx, titleVideoInput{Title: "T", PersonaID: pid, CopywritingID: cid, VisualStyleID: vid, Roles: tvRoles(prof)})
	if c != 400 || m != "unknown Gemini voice: Nope" {
		t.Fatalf("unknown: %d %q", c, m)
	}
}

func TestTTSVoicesRoute(t *testing.T) {
	e, _ := tvEnv(t)
	type reply struct {
		Voices     []map[string]any `json:"voices"`
		Elevenlabs string           `json:"elevenlabs"`
	}
	code, body := e.do(t, "GET", "/api/tts/voices", nil)
	if r := decode[reply](t, body); code != 200 || r.Elevenlabs != "nokey" || len(r.Voices) != 30 {
		t.Fatalf("no key: %d %s", code, body)
	}
	e.putElevenKey(t)
	code, body = e.do(t, "GET", "/api/tts/voices", nil)
	if code != 200 {
		t.Fatalf("voices: %d %s", code, body)
	}
	r := decode[reply](t, body)
	if r.Elevenlabs != "ok" || len(r.Voices) != 32 || r.Voices[30]["id"] != "v1" || r.Voices[30]["name"] != "Rani" {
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
	if code != 409 || !strings.Contains(string(body), "this item has already been produced") {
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
	if got := ref(decode[prodResp](t, body).Production, "copywriting"); got["name"] != "(deleted)" || got["id"] != cid {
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

type reproduceItem struct {
	Status           string `json:"status"`
	ProductionID     string `json:"productionId"`
	ProductionStatus string `json:"productionStatus"`
	CanReproduce     bool   `json:"canReproduce"`
}

// setTaskStatuses sets the statuses of a production's tasks in order; tasks
// beyond the list become queued.
func setTaskStatuses(t *testing.T, e *prodEnv, prodID string, statuses ...string) {
	t.Helper()
	ts, err := e.srv.cfg.Store.ListTasks(context.Background(), prodID)
	if err != nil || len(ts) == 0 {
		t.Fatalf("tasks: %v %d", err, len(ts))
	}
	for i, tk := range ts {
		tk.Status = "queued"
		if i < len(statuses) {
			tk.Status = statuses[i]
		}
		if err := e.srv.cfg.Store.UpdateTask(context.Background(), tk); err != nil {
			t.Fatal(err)
		}
	}
}

// produceOnce produces the item and returns the new production ID.
func produceOnce(t *testing.T, e *prodEnv, itemID, prof string) string {
	t.Helper()
	code, body := e.do(t, "POST", "/api/plan-items/"+itemID+"/produce", map[string]any{"roles": tvRoles(prof)})
	if code != 201 {
		t.Fatalf("produce: %d %s", code, body)
	}
	got := decode[struct {
		Production struct {
			ID string `json:"id"`
		} `json:"production"`
	}](t, body)
	return got.Production.ID
}

func TestReproduceFailedItem(t *testing.T) {
	e, _ := tvEnv(t)
	e.putElevenKey(t)
	prof := e.profile(t, "claude")
	pid, cid, vid := tvSeed(t, e, store.Persona{Name: "Brand", Identity: []byte(`{"voice":"v1"}`)})
	ctx := context.Background()
	st := e.srv.cfg.Store
	url := func(id string) string { return "/api/plan-items/" + id + "/produce" }
	listItem := func(id string) reproduceItem {
		code, body := e.do(t, "GET", "/api/plan-items?from=2026-11-25&to=2026-11-25", nil)
		if code != 200 {
			t.Fatalf("list: %d %s", code, body)
		}
		for _, it := range decode[[]struct {
			ID string `json:"id"`
			reproduceItem
		}](t, body) {
			if it.ID == id {
				return it.reproduceItem
			}
		}
		t.Fatalf("item %s not listed: %s", id, body)
		return reproduceItem{}
	}

	t.Run("failed production", func(t *testing.T) {
		it := tvPlanItem(t, e, pid, cid, vid)
		first := produceOnce(t, e, it.ID, prof)
		if got := listItem(it.ID); got.ProductionStatus != "active" || got.ProductionID != first {
			t.Fatalf("active: %+v", got)
		}
		if err := st.SetProductionStatus(ctx, first, "failed"); err != nil {
			t.Fatal(err)
		}
		if got := listItem(it.ID); got.Status != "diproduksi" || got.ProductionStatus != "failed" {
			t.Fatalf("failed: %+v", got)
		}
		second := produceOnce(t, e, it.ID, prof)
		if second == first {
			t.Fatal("same production")
		}
		stored, err := st.GetPlanItem(ctx, it.ID)
		if err != nil || stored.Status != store.PlanItemProducing || stored.ProductionID != second {
			t.Fatalf("item: %+v %v", stored, err)
		}
		// the new production is active, so the item is locked again
		if code, body := e.do(t, "POST", url(it.ID), map[string]any{"roles": tvRoles(prof)}); code != 409 || !strings.Contains(string(body), "this item has already been produced") {
			t.Fatalf("again: %d %s", code, body)
		}
	})
	t.Run("active production", func(t *testing.T) {
		it := tvPlanItem(t, e, pid, cid, vid)
		first := produceOnce(t, e, it.ID, prof)
		code, body := e.do(t, "POST", url(it.ID), map[string]any{"roles": tvRoles(prof)})
		if code != 409 || !strings.Contains(string(body), "this item has already been produced") {
			t.Fatalf("active: %d %s", code, body)
		}
		if stored, _ := st.GetPlanItem(ctx, it.ID); stored.ProductionID != first || stored.Status != store.PlanItemProducing {
			t.Fatalf("item changed: %+v", stored)
		}
	})
	t.Run("done production", func(t *testing.T) {
		it := tvPlanItem(t, e, pid, cid, vid)
		first := produceOnce(t, e, it.ID, prof)
		if err := st.SetProductionStatus(ctx, first, "done"); err != nil {
			t.Fatal(err)
		}
		code, body := e.do(t, "POST", url(it.ID), map[string]any{"roles": tvRoles(prof)})
		if code != 409 || !strings.Contains(string(body), "this item has already been produced") {
			t.Fatalf("done: %d %s", code, body)
		}
		if stored, _ := st.GetPlanItem(ctx, it.ID); stored.ProductionID != first || stored.Status != store.PlanItemDone {
			t.Fatalf("item changed: %+v", stored)
		}
	})
	t.Run("missing production", func(t *testing.T) {
		it := tvPlanItem(t, e, pid, cid, vid)
		if err := st.SetPlanItemStatus(ctx, it.ID, store.PlanItemProducing, "gone"); err != nil {
			t.Fatal(err)
		}
		if got := listItem(it.ID); got.ProductionStatus != "missing" {
			t.Fatalf("missing: %+v", got)
		}
		second := produceOnce(t, e, it.ID, prof)
		if stored, _ := st.GetPlanItem(ctx, it.ID); stored.ProductionID != second || stored.Status != store.PlanItemProducing {
			t.Fatalf("item: %+v", stored)
		}
	})
	t.Run("planned item has no status", func(t *testing.T) {
		it := tvPlanItem(t, e, pid, cid, vid)
		if got := listItem(it.ID); got.ProductionStatus != "" {
			t.Fatalf("planned: %+v", got)
		}
	})
	t.Run("delete plan", func(t *testing.T) {
		it := tvPlanItem(t, e, pid, cid, vid)
		first := produceOnce(t, e, it.ID, prof)
		if code, _ := e.do(t, "DELETE", "/api/plans/"+it.PlanID, nil); code != 409 {
			t.Fatalf("active delete: %d", code)
		}
		if err := st.SetProductionStatus(ctx, first, "failed"); err != nil {
			t.Fatal(err)
		}
		if code, body := e.do(t, "DELETE", "/api/plans/"+it.PlanID, nil); code != 204 {
			t.Fatalf("failed delete: %d %s", code, body)
		}
	})
	t.Run("active with failed task", func(t *testing.T) {
		it := tvPlanItem(t, e, pid, cid, vid)
		first := produceOnce(t, e, it.ID, prof)
		setTaskStatuses(t, e, first, "failed")
		if got := listItem(it.ID); got.ProductionStatus != "active" || !got.CanReproduce {
			t.Fatalf("list: %+v", got)
		}
		second := produceOnce(t, e, it.ID, prof)
		if stored, _ := st.GetPlanItem(ctx, it.ID); stored.ProductionID != second || second == first {
			t.Fatalf("item: %+v", stored)
		}
	})
	t.Run("active with failed and running task", func(t *testing.T) {
		it := tvPlanItem(t, e, pid, cid, vid)
		first := produceOnce(t, e, it.ID, prof)
		setTaskStatuses(t, e, first, "failed", "running")
		if got := listItem(it.ID); got.CanReproduce {
			t.Fatalf("list: %+v", got)
		}
		code, body := e.do(t, "POST", url(it.ID), map[string]any{"roles": tvRoles(prof)})
		if code != 409 || !strings.Contains(string(body), "this item has already been produced") {
			t.Fatalf("running: %d %s", code, body)
		}
		if stored, _ := st.GetPlanItem(ctx, it.ID); stored.ProductionID != first {
			t.Fatalf("item changed: %+v", stored)
		}
	})
	t.Run("active with needs_you task", func(t *testing.T) {
		it := tvPlanItem(t, e, pid, cid, vid)
		first := produceOnce(t, e, it.ID, prof)
		setTaskStatuses(t, e, first, "failed", "needs_you")
		if code, _ := e.do(t, "POST", url(it.ID), map[string]any{"roles": tvRoles(prof)}); code != 409 {
			t.Fatalf("needs_you: %d", code)
		}
		if code, _ := e.do(t, "DELETE", "/api/plans/"+it.PlanID, nil); code != 409 {
			t.Fatalf("delete: %d", code)
		}
	})
	t.Run("delete plan with failed task", func(t *testing.T) {
		it := tvPlanItem(t, e, pid, cid, vid)
		first := produceOnce(t, e, it.ID, prof)
		setTaskStatuses(t, e, first, "failed")
		if code, body := e.do(t, "DELETE", "/api/plans/"+it.PlanID, nil); code != 204 {
			t.Fatalf("delete: %d %s", code, body)
		}
	})
	t.Run("old production active again before Prepare", func(t *testing.T) {
		it := tvPlanItem(t, e, pid, cid, vid)
		first := produceOnce(t, e, it.ID, prof)
		if err := st.SetProductionStatus(ctx, first, "failed"); err != nil {
			t.Fatal(err)
		}
		// The owner presses retry between the pre-check and the engine lock.
		e.srv.testBeforeReproduceCheck = func() {
			if err := st.SetProductionStatus(ctx, first, "active"); err != nil {
				t.Error(err)
			}
			setTaskStatuses(t, e, first, "running")
		}
		defer func() { e.srv.testBeforeReproduceCheck = nil }()
		code, body := e.do(t, "POST", url(it.ID), map[string]any{"roles": tvRoles(prof)})
		if code != 409 || !strings.Contains(string(body), "this item has already been produced") {
			t.Fatalf("race: %d %s", code, body)
		}
		if stored, _ := st.GetPlanItem(ctx, it.ID); stored.Status != store.PlanItemProducing || stored.ProductionID != first {
			t.Fatalf("item changed: %+v", stored)
		}
	})
	t.Run("validation error keeps the item", func(t *testing.T) {
		it := tvPlanItem(t, e, pid, cid, vid)
		first := produceOnce(t, e, it.ID, prof)
		if err := st.SetProductionStatus(ctx, first, "failed"); err != nil {
			t.Fatal(err)
		}
		code, _ := e.do(t, "POST", url(it.ID), map[string]any{"roles": map[string]string{}})
		if code != 400 {
			t.Fatalf("want 400 validation error, got %d", code)
		}
		if stored, _ := st.GetPlanItem(ctx, it.ID); stored.Status != store.PlanItemProducing || stored.ProductionID != first {
			t.Fatalf("item changed: %+v", stored)
		}
	})
}

// A Gemini voice needs the Gemini key when the production is made; an
// ElevenLabs voice does not.
func TestTitleVideoGeminiKeyChecked(t *testing.T) {
	e, _ := tvEnv(t)
	e.putElevenKey(t)
	ctx := context.Background()
	prof := e.profile(t, "claude")
	pid, cid, vid := tvSeed(t, e, store.Persona{Name: "G", Identity: []byte(`{"voice":"gemini:Kore"}`)})
	in := titleVideoInput{Title: "T", PersonaID: pid, CopywritingID: cid, VisualStyleID: vid, Roles: tvRoles(prof)}
	_, _, c, m := e.srv.startTitleVideo(ctx, in)
	if c != 400 || m != "the Gemini key is not set on the Agents page" {
		t.Fatalf("no gemini key: %d %q", c, m)
	}
	if n := e.productionCount(t); n != 0 {
		t.Fatalf("%d productions", n)
	}
	ep, err := e.srv.cfg.Store.CreatePersona(ctx, store.Persona{Name: "E", Identity: []byte(`{"voice":"el123"}`)})
	if err != nil {
		t.Fatal(err)
	}
	tvPost(t, e, ep.ID, cid, vid, prof)
	e.putGeminiKey(t)
	tvPost(t, e, pid, cid, vid, prof)
}
