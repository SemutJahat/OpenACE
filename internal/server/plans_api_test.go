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
		if _, err := st.ReplacePlanItems(ctx, pl.ID, []store.PlanItem{{Date: "2026-11-01", Slot: 1, Title: x.title, Goal: "g"}}); err != nil {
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
		{"persona", map[string]any{"personaId": "nope"}, "persona tidak ditemukan"},
		{"copy", map[string]any{"copywritingId": "nope"}, errNoCopywriting},
		{"visual", map[string]any{"visualStyleId": "nope"}, errNoVisualStyle},
		{"date format", map[string]any{"startDate": "2026-11-5"}, "tanggal mulai harus berformat YYYY-MM-DD"},
		{"past", map[string]any{"startDate": "2026-11-23"}, "tanggal mulai tidak boleh sebelum hari ini"},
		{"days0", map[string]any{"days": 0}, "jumlah hari harus 1 sampai 31"},
		{"days32", map[string]any{"days": 32}, "jumlah hari harus 1 sampai 31"},
		{"perday0", map[string]any{"perDay": 0}, "konten per hari harus 1 sampai 5"},
		{"perday6", map[string]any{"perDay": 6}, "konten per hari harus 1 sampai 5"},
		{"mode", map[string]any{"generateMode": "later"}, "waktu generate harus now atau before"},
		{"before0", map[string]any{"generateMode": "before", "generateDaysBefore": 0}, "jumlah hari sebelum harus 1 sampai 30"},
		{"before31", map[string]any{"generateMode": "before", "generateDaysBefore": 31}, "jumlah hari sebelum harus 1 sampai 30"},
		{"direction", map[string]any{"direction": strings.Repeat("é", 2001)}, "arahan tambahan maksimal 2000 karakter"},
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
