package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openace/internal/store"
)

type planResp struct {
	Plan struct {
		ID, PersonaID, PersonaName, CopywritingName, VisualStyleName string
		StartDate, EndDate, GenerateMode, Direction, JobID, Status   string
		Days, PerDay, GenerateDaysBefore, ItemCount                  int
		PersonaMissing, Rebuilding                                   bool
	}
	Job   map[string]any
	Error string
}

func stubToday(t *testing.T, day string) {
	t.Helper()
	old := planToday
	planToday = func() string { return day }
	t.Cleanup(func() { planToday = old })
}

type planSeed struct{ p1, p2, cw, vs string }

func seedPlanRefs(t *testing.T, e *prodEnv) planSeed {
	t.Helper()
	ctx := context.Background()
	st := e.srv.cfg.Store
	p1, err := st.CreatePersona(ctx, store.Persona{Name: "Brand Satu", Description: "toko kopi", Identity: []byte(`{"audience":"pekerja kantoran"}`)})
	if err != nil {
		t.Fatal(err)
	}
	p2, err := st.CreatePersona(ctx, store.Persona{Name: "Brand Dua", Identity: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	cw, err := st.CreateCopywriting(ctx, store.Copywriting{Name: "Hook tanya", Format: "# Format", SigKey: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	vs, err := st.CreateVisualStyle(ctx, store.VisualStyle{Name: "Flat", Family: "flat", ArtStyle: "vektor", Summary: "ringkas", Style: "gaya", SigKey: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ persona, title string }{{p1.ID, "Judul Lama"}, {p2.ID, "Judul Lain"}} {
		pl, err := st.CreatePlan(ctx, store.ContentPlan{PersonaID: x.persona, CopywritingID: cw.ID, VisualStyleID: vs.ID,
			StartDate: "2026-11-01", Days: 1, PerDay: 1, GenerateMode: "now"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.ReplacePlanItems(ctx, pl.ID, []store.PlanItem{{Date: "2026-11-01", Slot: 1, Title: x.title, Goal: "g", CopywritingID: cw.ID, VisualStyleID: vs.ID}}); err != nil {
			t.Fatal(err)
		}
	}
	return planSeed{p1.ID, p2.ID, cw.ID, vs.ID}
}

func planBody(s planSeed, over map[string]any) map[string]any {
	b := map[string]any{"personaId": s.p1, "copywritingId": s.cw, "visualStyleId": s.vs, "startDate": "2026-11-24",
		"days": 3, "perDay": 2, "generateMode": "now", "direction": "fokus promo"}
	for k, v := range over {
		b[k] = v
	}
	return b
}

func plansEnv(t *testing.T) (*prodEnv, planSeed) {
	t.Helper()
	stubToday(t, "2026-11-24")
	e := newProdEnv(t, map[string]string{"": sleepScript}, nil)
	s := seedPlanRefs(t, e)
	e.profile(t, "claude")
	return e, s
}

func TestCreatePlanValidation(t *testing.T) {
	e, s := plansEnv(t)
	prof := e.profile(t, "claude")
	before := e.productionCount(t)
	cases := []struct {
		name string
		over map[string]any
		want string
	}{
		{"persona", map[string]any{"personaId": "nope"}, "persona not found"},
		{"copy", map[string]any{"copywritingId": "nope"}, errNoCopywriting},
		{"visual", map[string]any{"visualStyleId": "nope"}, errNoVisualStyle},
		{"date format", map[string]any{"startDate": "2026-11-5"}, "start date must be formatted YYYY-MM-DD"},
		{"past", map[string]any{"startDate": "2026-11-23"}, "start date must not be before today"},
		{"days0", map[string]any{"days": 0}, "number of days must be 1 to 31"},
		{"days32", map[string]any{"days": 32}, "number of days must be 1 to 31"},
		{"perday0", map[string]any{"perDay": 0}, "per day must be 1 to 5"},
		{"perday6", map[string]any{"perDay": 6}, "per day must be 1 to 5"},
		{"mode", map[string]any{"generateMode": "later"}, "when to make the content must be now or before"},
		{"before0", map[string]any{"generateMode": "before", "generateDaysBefore": 0}, "days before the date must be 1 to 30"},
		{"before31", map[string]any{"generateMode": "before", "generateDaysBefore": 31}, "days before the date must be 1 to 30"},
		{"direction", map[string]any{"direction": strings.Repeat("é", 2001)}, "direction must be at most 2000 characters"},
	}
	for _, c := range cases {
		c.over["profileId"] = prof
		code, body := e.do(t, "POST", "/api/plans", planBody(s, c.over))
		r := decode[planResp](t, body)
		if code != 400 || r.Error != c.want {
			t.Errorf("%s: %d %s, want 400 %q", c.name, code, body, c.want)
		}
	}
	if n := e.productionCount(t); n != before {
		t.Fatalf("%d productions created", n-before)
	}
}

func TestCreatePlanStartToday(t *testing.T) {
	e, s := plansEnv(t)
	code, body := e.do(t, "POST", "/api/plans", planBody(s, map[string]any{"startDate": "2026-11-24", "profileId": e.profile(t, "claude")}))
	wantCode(t, "today", code, body, 201)
}

func TestCreatePlanStartsJob(t *testing.T) {
	e, s := plansEnv(t)
	code, body := e.do(t, "POST", "/api/plans", planBody(s, map[string]any{"profileId": e.profile(t, "claude"), "generateDaysBefore": 7}))
	wantCode(t, "create", code, body, 201)
	r := decode[planResp](t, body)
	if r.Plan.Status != "menyusun" || r.Plan.EndDate != "2026-11-26" || r.Plan.GenerateDaysBefore != 0 || r.Job["kind"] != "plan" {
		t.Fatalf("response: %s", body)
	}
	if r.Plan.PersonaName != "Brand Satu" || r.Plan.CopywritingName != "Hook tanya" || r.Plan.VisualStyleName != "Flat" {
		t.Fatalf("names: %s", body)
	}
	if lang, _ := r.Job["language"].(string); lang != "" {
		t.Fatalf("plan production language %q, want empty (the persona decides)", lang)
	}
	jobID := r.Job["id"].(string)
	if r.Plan.JobID != jobID {
		t.Fatalf("jobId %s != %s", r.Plan.JobID, jobID)
	}
	dir := filepath.Join(realHome(t), "productions", jobID, "plan")
	read := func(f string) string {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	slots := decode[[]struct {
		Date  string
		Count int
	}](t, []byte(read("slots.json")))
	if len(slots) != 3 || slots[0].Date != "2026-11-24" || slots[2].Date != "2026-11-26" || slots[1].Count != 2 {
		t.Fatalf("slots: %+v", slots)
	}
	if !strings.Contains(read("persona.md"), "pekerja kantoran") {
		t.Fatalf("persona.md: %s", read("persona.md"))
	}
	prev := read("previous.md")
	if !strings.Contains(prev, "Judul Lama") || strings.Contains(prev, "Judul Lain") {
		t.Fatalf("previous.md: %s", prev)
	}
	for _, f := range []string{"copywriting.md", "visual.md"} {
		read(f)
	}

	code, body = e.do(t, "GET", "/api/productions?kind=plan", nil)
	wantCode(t, "kind plan", code, body, 200)
	if !strings.Contains(string(body), jobID) {
		t.Fatalf("kind=plan: %s", body)
	}
	code, body = e.do(t, "GET", "/api/productions", nil)
	wantCode(t, "productions", code, body, 200)
	if strings.Contains(string(body), jobID) {
		t.Fatalf("plan job in default list: %s", body)
	}
	code, body = e.do(t, "GET", "/api/plans", nil)
	wantCode(t, "list", code, body, 200)
	list := decode[[]struct{ ID, JobID string }](t, body)
	// The two seeded plans have no job; the new one is the newest.
	if len(list) != 3 || list[0].JobID != jobID || list[0].ID != r.Plan.ID {
		t.Fatalf("plans: %s", body)
	}
}

func TestListPlansEmptyIsArray(t *testing.T) {
	e, _ := plansEnv(t)
	// seeded plans exist without a job: they list as gagal.
	code, body := e.do(t, "GET", "/api/plans", nil)
	wantCode(t, "list", code, body, 200)
	if !strings.HasPrefix(string(body), "[") {
		t.Fatalf("%s", body)
	}
}

func TestPlanFailedWithoutItems(t *testing.T) {
	e, s := plansEnv(t)
	code, body := e.do(t, "POST", "/api/plans", planBody(s, map[string]any{"profileId": e.profile(t, "claude")}))
	wantCode(t, "create", code, body, 201)
	r := decode[planResp](t, body)
	_, tasks := e.do(t, "GET", "/api/productions/"+r.Job["id"].(string), nil)
	pr := decode[prodResp](t, tasks)
	if len(pr.Tasks) == 0 {
		t.Fatalf("no tasks: %s", tasks)
	}
	tid := pr.Tasks[0]["id"].(string)
	code, body = e.do(t, "POST", "/api/tasks/"+tid+"/stop", nil)
	wantCode(t, "stop", code, body, 204)
	code, body = e.do(t, "GET", "/api/plans", nil)
	wantCode(t, "list", code, body, 200)
	list := decode[[]struct{ ID, Status string }](t, body)
	for _, p := range list {
		if p.ID == r.Plan.ID && p.Status != "gagal" {
			t.Fatalf("status %s: %s", p.Status, body)
		}
	}
}

type itemResp struct {
	ID, PlanID, JobID, Date, Title, Goal, PersonaID, PersonaName   string
	CopywritingID, CopywritingName, VisualStyleID, VisualStyleName string
	Status, ProductionID, Error                                    string
	Slot                                                           int
	PersonaMissing, CopywritingMissing, VisualStyleMissing         bool
}

func getItems(t *testing.T, e *prodEnv, query string) []itemResp {
	t.Helper()
	code, body := e.do(t, "GET", "/api/plan-items"+query, nil)
	wantCode(t, "items "+query, code, body, 200)
	return decode[[]itemResp](t, body)
}

func TestPlanItemsRange(t *testing.T) {
	e, s := plansEnv(t)
	for name, q := range map[string]string{
		"no to":    "?from=2026-11-01",
		"bad from": "?from=2026-11-5&to=2026-11-30",
		"reversed": "?from=2026-11-30&to=2026-11-01",
		"63 days":  "?from=2026-11-01&to=2027-01-02",
	} {
		code, body := e.do(t, "GET", "/api/plan-items"+q, nil)
		want := "from and to must be formatted YYYY-MM-DD"
		if name == "reversed" || name == "63 days" {
			want = "date range must be at most 62 days"
		}
		if code != 400 || decode[itemResp](t, body).Error != want {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	// 62 days inclusive is fine
	getItems(t, e, "?from=2026-11-01&to=2027-01-01")

	items := getItems(t, e, "?from=2026-11-01&to=2026-11-30")
	if len(items) != 2 {
		t.Fatalf("items: %+v", items)
	}
	titles := map[string]itemResp{}
	for _, it := range items {
		titles[it.Title] = it
	}
	a := titles["Judul Lama"]
	if a.PersonaID != s.p1 || a.PersonaName != "Brand Satu" || a.CopywritingName != "Hook tanya" || a.VisualStyleName != "Flat" ||
		a.PersonaMissing || a.Status != "direncanakan" || a.Date != "2026-11-01" || a.Slot != 1 || a.PlanID == "" {
		t.Fatalf("item: %+v", a)
	}
	if got := getItems(t, e, "?from=2026-11-01&to=2026-11-30&personaId="+s.p2); len(got) != 1 || got[0].Title != "Judul Lain" {
		t.Fatalf("filter: %+v", got)
	}
	code, body := e.do(t, "GET", "/api/plan-items?from=2026-12-01&to=2026-12-02", nil)
	if code != 200 || string(body) != "[]\n" && string(body) != "[]" {
		t.Fatalf("empty: %d %q", code, body)
	}
}

func TestPlanItemsDeletedRefs(t *testing.T) {
	e, s := plansEnv(t)
	code, body := e.do(t, "DELETE", "/api/personas/"+s.p1, nil)
	wantCode(t, "del persona", code, body, 204)
	code, body = e.do(t, "DELETE", "/api/copywritings/"+s.cw, nil)
	wantCode(t, "del copywriting", code, body, 204)
	items := getItems(t, e, "?from=2026-11-01&to=2026-11-30")
	if len(items) != 2 {
		t.Fatalf("items: %+v", items)
	}
	for _, it := range items {
		if !it.CopywritingMissing || it.CopywritingName != "" || it.VisualStyleMissing {
			t.Fatalf("copywriting refs: %+v", it)
		}
		if it.Title == "Judul Lama" && (!it.PersonaMissing || it.PersonaName != "") {
			t.Fatalf("persona refs: %+v", it)
		}
		if it.Title == "Judul Lain" && it.PersonaMissing {
			t.Fatalf("other persona: %+v", it)
		}
	}
}

func firstItem(t *testing.T, e *prodEnv, title string) itemResp {
	t.Helper()
	for _, it := range getItems(t, e, "?from=2026-11-01&to=2026-11-30") {
		if it.Title == title {
			return it
		}
	}
	t.Fatalf("no item %q", title)
	return itemResp{}
}

func TestPatchPlanItem(t *testing.T) {
	e, s := plansEnv(t)
	it := firstItem(t, e, "Judul Lama")
	path := "/api/plan-items/" + it.ID

	code, body := e.do(t, "PATCH", path, map[string]any{"title": "  Baru  ", "goal": "  tujuan baru "})
	wantCode(t, "patch", code, body, 200)
	if r := decode[itemResp](t, body); r.Title != "Baru" || r.Goal != "tujuan baru" || r.ID != it.ID {
		t.Fatalf("patched: %s", body)
	}
	if got := firstItem(t, e, "Baru"); got.Goal != "tujuan baru" {
		t.Fatalf("saved: %+v", got)
	}

	code, body = e.do(t, "PATCH", path, map[string]any{"title": "   "})
	if want := "title must be 1 to 150 characters"; code != 400 || decode[itemResp](t, body).Error != want {
		t.Fatalf("blank title: %d %s", code, body)
	}
	code, body = e.do(t, "PATCH", path, map[string]any{"goal": strings.Repeat("x", 501)})
	if want := "goal must be 1 to 500 characters"; code != 400 || decode[itemResp](t, body).Error != want {
		t.Fatalf("long goal: %d %s", code, body)
	}
	code, body = e.do(t, "PATCH", path, map[string]any{"copywritingId": "nope"})
	if code != 400 || decode[itemResp](t, body).Error != errNoCopywriting {
		t.Fatalf("copywriting: %d %s", code, body)
	}
	code, body = e.do(t, "PATCH", path, map[string]any{"visualStyleId": "nope"})
	if code != 400 || decode[itemResp](t, body).Error != errNoVisualStyle {
		t.Fatalf("visual: %d %s", code, body)
	}
	vs2, err := e.srv.cfg.Store.CreateVisualStyle(context.Background(), store.VisualStyle{Name: "Retro", Family: "retro", ArtStyle: "cat", Summary: "r", Style: "s", SigKey: "v2"})
	if err != nil {
		t.Fatal(err)
	}
	code, body = e.do(t, "PATCH", path, map[string]any{"visualStyleId": vs2.ID})
	wantCode(t, "visual patch", code, body, 200)
	if r := decode[itemResp](t, body); r.VisualStyleID != vs2.ID || r.VisualStyleName != "Retro" || r.Title != "Baru" || r.CopywritingID != s.cw {
		t.Fatalf("visual patched: %s", body)
	}
	code, body = e.do(t, "PATCH", path, map[string]any{})
	wantCode(t, "empty patch", code, body, 200)

	code, body = e.do(t, "PATCH", "/api/plan-items/nope", map[string]any{"title": "x"})
	if code != 404 || decode[itemResp](t, body).Error != "content not found" {
		t.Fatalf("unknown: %d %s", code, body)
	}
	if err := e.srv.cfg.Store.SetPlanItemStatus(context.Background(), it.ID, "diproduksi", "x"); err != nil {
		t.Fatal(err)
	}
	code, body = e.do(t, "PATCH", path, map[string]any{"title": "Lagi"})
	if code != 409 || decode[itemResp](t, body).Error != "this content has already been generated" {
		t.Fatalf("locked: %d %s", code, body)
	}
}

func TestDeletePlanItem(t *testing.T) {
	e, _ := plansEnv(t)
	it := firstItem(t, e, "Judul Lama")
	locked := firstItem(t, e, "Judul Lain")
	code, body := e.do(t, "DELETE", "/api/plan-items/"+it.ID, nil)
	wantCode(t, "delete", code, body, 204)
	code, body = e.do(t, "DELETE", "/api/plan-items/"+it.ID, nil)
	if code != 404 || decode[itemResp](t, body).Error != "content not found" {
		t.Fatalf("again: %d %s", code, body)
	}
	if err := e.srv.cfg.Store.SetPlanItemStatus(context.Background(), locked.ID, "diproduksi", "x"); err != nil {
		t.Fatal(err)
	}
	code, body = e.do(t, "DELETE", "/api/plan-items/"+locked.ID, nil)
	if code != 409 || decode[itemResp](t, body).Error != "this content has already been generated" {
		t.Fatalf("locked: %d %s", code, body)
	}
}

func createdPlan(t *testing.T, e *prodEnv, s planSeed) planResp {
	t.Helper()
	code, body := e.do(t, "POST", "/api/plans", planBody(s, map[string]any{"profileId": e.profile(t, "claude")}))
	wantCode(t, "create", code, body, 201)
	return decode[planResp](t, body)
}

func jobTasks(t *testing.T, e *prodEnv, jobID string) []map[string]any {
	t.Helper()
	code, body := e.do(t, "GET", "/api/productions/"+jobID, nil)
	wantCode(t, "job", code, body, 200)
	return decode[prodResp](t, body).Tasks
}

func TestDeletePlanStopsJob(t *testing.T) {
	e, s := plansEnv(t)
	r := createdPlan(t, e, s)
	job := r.Job["id"].(string)
	if ts := jobTasks(t, e, job); len(ts) == 0 || ts[0]["status"] != "running" {
		t.Fatalf("tasks: %v", ts)
	}
	code, body := e.do(t, "DELETE", "/api/plans/"+r.Plan.ID, nil)
	wantCode(t, "delete", code, body, 204)
	for _, tk := range jobTasks(t, e, job) {
		if tk["status"] != "failed" {
			t.Fatalf("task not failed: %v", tk)
		}
	}
	code, body = e.do(t, "GET", "/api/plans", nil)
	wantCode(t, "list", code, body, 200)
	for _, p := range decode[[]struct{ ID string }](t, body) {
		if p.ID == r.Plan.ID {
			t.Fatalf("plan still listed: %s", body)
		}
	}
	code, body = e.do(t, "DELETE", "/api/plans/"+r.Plan.ID, nil)
	if code != 404 || decode[itemResp](t, body).Error != "plan not found" {
		t.Fatalf("again: %d %s", code, body)
	}
}

func TestDeletePlanLocked(t *testing.T) {
	e, s := plansEnv(t)
	r := createdPlan(t, e, s)
	ctx := context.Background()
	st := e.srv.cfg.Store
	items, err := st.ReplacePlanItems(ctx, r.Plan.ID, []store.PlanItem{
		{Date: "2026-11-24", Slot: 1, Title: "A", Goal: "g"}, {Date: "2026-11-24", Slot: 2, Title: "B", Goal: "g"}})
	if err != nil {
		t.Fatal(err)
	}
	pr, err := st.CreateProduction(ctx, store.Production{Title: "T", Status: "active", Roles: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetPlanItemStatus(ctx, items[0].ID, "diproduksi", pr.ID); err != nil {
		t.Fatal(err)
	}
	code, body := e.do(t, "DELETE", "/api/plans/"+r.Plan.ID, nil)
	if code != 409 || decode[itemResp](t, body).Error != "some content of this plan has already been generated" {
		t.Fatalf("locked: %d %s", code, body)
	}
	if left, _ := st.ListPlanItems(ctx, r.Plan.ID); len(left) != 2 {
		t.Fatalf("items changed: %+v", left)
	}
	if _, err := st.GetPlan(ctx, r.Plan.ID); err != nil {
		t.Fatal(err)
	}
	if ts := jobTasks(t, e, r.Job["id"].(string)); ts[0]["status"] != "running" {
		t.Fatalf("task touched: %v", ts)
	}
}
