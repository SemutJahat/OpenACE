package store_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"openace/internal/store"
)

func mkPlan(t *testing.T, s *store.Store, persona, prod string) store.ContentPlan {
	t.Helper()
	p, err := s.CreatePlan(ctx, store.ContentPlan{PersonaID: persona, CopywritingID: "c", VisualStyleID: "v",
		StartDate: "2026-11-25", Days: 3, PerDay: 2, GenerateMode: "now", ProductionID: prod})
	if err != nil || p.ID == "" || p.CreatedAt.IsZero() {
		t.Fatal(p, err)
	}
	return p
}

func it(date string, slot int, title string) store.PlanItem {
	return store.PlanItem{Date: date, Slot: slot, Title: title, Goal: "g", CopywritingID: "c", VisualStyleID: "v"}
}

func TestPlanCreateAndItems(t *testing.T) {
	s := openTemp(t)
	p := mkPlan(t, s, "P1", "job1")
	ins, err := s.ReplacePlanItems(ctx, p.ID, []store.PlanItem{it("2026-11-26", 1, "a"), it("2026-11-25", 2, "b"), it("2026-11-25", 1, "c")})
	if err != nil || len(ins) != 3 {
		t.Fatal(ins, err)
	}
	l, err := s.ListPlanItems(ctx, p.ID)
	if err != nil || len(l) != 3 {
		t.Fatal(l, err)
	}
	want := [][2]any{{"2026-11-25", 1}, {"2026-11-25", 2}, {"2026-11-26", 1}}
	for i, x := range l {
		if x.Date != want[i][0] || x.Slot != want[i][1] || x.Status != store.PlanItemPlanned || x.PlanID != p.ID {
			t.Fatalf("item %d %+v", i, x)
		}
	}
	g, err := s.GetPlanByProduction(ctx, "job1")
	if err != nil || g.ID != p.ID {
		t.Fatal(g, err)
	}
	if _, err := s.GetPlan(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	c, err := s.PlanItemCounts(ctx)
	if err != nil || c[p.ID] != 3 {
		t.Fatal(c, err)
	}
	if ps, err := s.ListPlans(ctx); err != nil || len(ps) != 1 {
		t.Fatal(ps, err)
	}
}

func TestPlanLocked(t *testing.T) {
	s := openTemp(t)
	p := mkPlan(t, s, "P1", "job1")
	ins, _ := s.ReplacePlanItems(ctx, p.ID, []store.PlanItem{it("2026-11-25", 1, "a"), it("2026-11-25", 2, "b")})
	pr, err := s.CreateProduction(ctx, store.Production{Title: "T", Status: "active", Roles: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPlanItemStatus(ctx, ins[0].ID, store.PlanItemProducing, pr.ID); err != nil {
		t.Fatal(err)
	}
	g, _ := s.GetPlanItem(ctx, ins[0].ID)
	if g.Status != "diproduksi" || g.ProductionID != pr.ID {
		t.Fatal(g)
	}
	errs := map[string]error{}
	_, errs["replace"] = s.ReplacePlanItems(ctx, p.ID, []store.PlanItem{it("2026-11-27", 1, "z")})
	_, errs["update"] = s.UpdatePlanItem(ctx, ins[0])
	errs["delitem"] = s.DeletePlanItem(ctx, ins[0].ID)
	errs["delplan"] = s.DeletePlan(ctx, p.ID)
	for k, e := range errs {
		if !errors.Is(e, store.ErrPlanLocked) || !errors.Is(e, store.ErrConflict) {
			t.Fatalf("%s: %v", k, e)
		}
	}
	l, _ := s.ListPlanItems(ctx, p.ID)
	if len(l) != 2 || l[0].Title != "a" || l[1].Title != "b" {
		t.Fatal(l)
	}
}

func TestPlanItemUpdateDelete(t *testing.T) {
	s := openTemp(t)
	p := mkPlan(t, s, "P1", "j")
	ins, _ := s.ReplacePlanItems(ctx, p.ID, []store.PlanItem{it("2026-11-25", 1, "a"), it("2026-11-25", 2, "b")})
	x := ins[0]
	x.Title, x.Goal, x.CopywritingID, x.VisualStyleID = "t2", "g2", "c2", "v2"
	u, err := s.UpdatePlanItem(ctx, x)
	if err != nil || u.Title != "t2" || u.Goal != "g2" || u.CopywritingID != "c2" || u.VisualStyleID != "v2" {
		t.Fatal(u, err)
	}
	if _, err := s.UpdatePlanItem(ctx, store.PlanItem{ID: "nope"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.DeletePlanItem(ctx, ins[1].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetPlanItem(ctx, ins[1].ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestPlanItemsInRangeOrder(t *testing.T) {
	s := openTemp(t)
	a := mkPlan(t, s, "P1", "ja")
	b := mkPlan(t, s, "P2", "jb")
	s.ReplacePlanItems(ctx, b.ID, []store.PlanItem{it("2026-11-25", 2, "b2"), it("2026-11-25", 1, "b1")})
	s.ReplacePlanItems(ctx, a.ID, []store.PlanItem{it("2026-11-25", 2, "a2"), it("2026-11-25", 1, "a1")})
	titles := func(l []store.PlanItem) []string {
		var o []string
		for _, x := range l {
			o = append(o, x.Title)
		}
		return o
	}
	l, err := s.PlanItemsInRange(ctx, "2026-11-25", "2026-11-25", "")
	if err != nil || !reflect.DeepEqual(titles(l), []string{"a1", "a2", "b1", "b2"}) {
		t.Fatal(titles(l), err)
	}
	l, _ = s.PlanItemsInRange(ctx, "2026-11-25", "2026-11-25", "P2")
	if !reflect.DeepEqual(titles(l), []string{"b1", "b2"}) {
		t.Fatal(titles(l))
	}
	l, _ = s.PlanItemsInRange(ctx, "2026-11-26", "2026-11-30", "")
	if len(l) != 0 {
		t.Fatal(l)
	}
}

func TestPersonaPlanTitles(t *testing.T) {
	s := openTemp(t)
	x := mkPlan(t, s, "P1", "jx")
	y := mkPlan(t, s, "P1", "jy")
	z := mkPlan(t, s, "P2", "jz")
	s.ReplacePlanItems(ctx, x.ID, []store.PlanItem{it("2026-11-25", 1, "x1")})
	s.ReplacePlanItems(ctx, z.ID, []store.PlanItem{it("2026-11-25", 1, "z1")})
	s.ReplacePlanItems(ctx, y.ID, []store.PlanItem{it("2026-11-25", 1, "y1"), it("2026-11-25", 2, "y2")})
	l, err := s.PersonaPlanTitles(ctx, "P1", x.ID, 0)
	if err != nil || !reflect.DeepEqual(l, []string{"y2", "y1"}) {
		t.Fatal(l, err)
	}
	l, _ = s.PersonaPlanTitles(ctx, "P1", "", 1)
	if len(l) != 1 || l[0] != "y2" {
		t.Fatal(l)
	}
	l, _ = s.PersonaPlanTitles(ctx, "P1", "", 0)
	if len(l) != 3 {
		t.Fatal(l)
	}
}

func TestDeletePlan(t *testing.T) {
	s := openTemp(t)
	p := mkPlan(t, s, "P1", "j")
	s.ReplacePlanItems(ctx, p.ID, []store.PlanItem{it("2026-11-25", 1, "a")})
	if err := s.DeletePlan(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetPlan(ctx, p.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if l, _ := s.ListPlanItems(ctx, p.ID); len(l) != 0 {
		t.Fatal(l)
	}
	if err := s.DeletePlan(ctx, p.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestReplacePlanItemsUnknownPlan(t *testing.T) {
	s := openTemp(t)
	if _, err := s.ReplacePlanItems(ctx, "nope", []store.PlanItem{it("2026-11-25", 1, "a")}); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	p := mkPlan(t, s, "P1", "j")
	if err := s.DeletePlan(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReplacePlanItems(ctx, p.ID, []store.PlanItem{it("2026-11-25", 1, "a")}); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if l, _ := s.ListPlanItems(ctx, p.ID); len(l) != 0 {
		t.Fatal(l)
	}
}

func TestPlanScheduleColumns(t *testing.T) {
	s := openTemp(t)
	p, err := s.CreatePlan(ctx, store.ContentPlan{PersonaID: "P1", StartDate: "2026-11-25", Days: 1, PerDay: 1,
		GenerateMode: "now", AutoEnabled: true, Roles: map[string]string{"researcher": "p1"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetPlan(ctx, p.ID)
	if err != nil || !got.AutoEnabled || !reflect.DeepEqual(got.Roles, map[string]string{"researcher": "p1"}) {
		t.Fatalf("%+v %v", got, err)
	}
	z := mkPlan(t, s, "P2", "j")
	got, err = s.GetPlan(ctx, z.ID)
	if err != nil || got.AutoEnabled || got.Roles == nil || len(got.Roles) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	up, err := s.UpdatePlanSchedule(ctx, z.ID, true, map[string]string{"writer": "p2"})
	if err != nil || !up.AutoEnabled || up.Roles["writer"] != "p2" {
		t.Fatalf("%+v %v", up, err)
	}
	got, _ = s.GetPlan(ctx, z.ID)
	if !got.AutoEnabled || got.Roles["writer"] != "p2" {
		t.Fatalf("%+v", got)
	}
	if _, err := s.UpdatePlanSchedule(ctx, "nope", true, nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestMigrationDisablesOldPlans(t *testing.T) {
	path := filepath.Join(t.TempDir(), "openace.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range store.Migrations[:13] {
		if _, err := db.Exec(m); err != nil {
			t.Fatalf("migration %d: %v", i+1, err)
		}
	}
	const at = "2026-10-01T10:00:00Z"
	for _, q := range []string{
		`PRAGMA user_version=13`,
		`INSERT INTO content_plans (id, persona_id, start_date, days, per_day, generate_mode, created_at, updated_at)
		 VALUES ('pl1','P1','2026-11-25',3,1,'now','` + at + `','` + at + `')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p, err := st.GetPlan(ctx, "pl1")
	if err != nil || p.AutoEnabled || p.Roles == nil || len(p.Roles) != 0 {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestSetItemScheduleError(t *testing.T) {
	s := openTemp(t)
	p := mkPlan(t, s, "P1", "j")
	items, _ := s.ReplacePlanItems(ctx, p.ID, []store.PlanItem{it("2026-12-01", 1, "a"), it("2026-12-01", 2, "b")})
	if err := s.SetItemScheduleError(ctx, items[0].ID, "peran x belum punya profil"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetPlanItem(ctx, items[0].ID)
	if got.ScheduleError != "peran x belum punya profil" {
		t.Fatal(got.ScheduleError)
	}
	if err := s.SetItemScheduleError(ctx, items[0].ID, ""); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetPlanItem(ctx, items[0].ID)
	if got.ScheduleError != "" {
		t.Fatal(got.ScheduleError)
	}
	if err := s.LinkPlanItemProduction(ctx, items[1].ID, "prod"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetItemScheduleError(ctx, items[1].ID, "x"); !errors.Is(err, store.ErrConflict) {
		t.Fatal(err)
	}
	if err := s.SetItemScheduleError(ctx, "nope", "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestScheduledItemsOrder(t *testing.T) {
	s := openTemp(t)
	mk := func(persona string, auto bool) store.ContentPlan {
		p, err := s.CreatePlan(ctx, store.ContentPlan{PersonaID: persona, StartDate: "2026-12-01", Days: 2, PerDay: 2,
			GenerateMode: "now", AutoEnabled: auto})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := mk("A", true)
	b := mk("B", true)
	off := mk("C", false)
	ai, _ := s.ReplacePlanItems(ctx, a.ID, []store.PlanItem{it("2026-12-02", 2, "A2"), it("2026-12-02", 1, "A1")})
	bi, _ := s.ReplacePlanItems(ctx, b.ID, []store.PlanItem{it("2026-12-02", 1, "B2"), it("2026-12-01", 1, "B1"), it("2026-12-03", 1, "Bdone"), it("2026-12-03", 2, "Berr")})
	if _, err := s.ReplacePlanItems(ctx, off.ID, []store.PlanItem{it("2026-12-01", 1, "off")}); err != nil {
		t.Fatal(err)
	}
	_ = ai
	for _, x := range bi {
		switch x.Title {
		case "Bdone":
			if err := s.LinkPlanItemProduction(ctx, x.ID, "pr"); err != nil {
				t.Fatal(err)
			}
		case "Berr":
			if err := s.SetItemScheduleError(ctx, x.ID, "boom"); err != nil {
				t.Fatal(err)
			}
		}
	}
	l, err := s.ScheduledItems(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range l {
		got = append(got, x.Title)
	}
	if want := []string{"B1", "A1", "A2", "B2"}; !reflect.DeepEqual(got, want) {
		t.Fatal(got, want)
	}
}

func TestActiveLinkedProductions(t *testing.T) {
	s := openTemp(t)
	mkProd := func(title string, statuses ...string) store.Production {
		pr, err := s.CreateProduction(ctx, store.Production{Title: title, TemplateID: "x", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		var tasks []store.Task
		for _, st := range statuses {
			tasks = append(tasks, store.Task{ProductionID: pr.ID, StageID: st, RoleID: "r", Status: st})
		}
		if _, err := s.CreateTasks(ctx, tasks); err != nil {
			t.Fatal(err)
		}
		return pr
	}
	p1 := mkProd("P1", "running", "running")
	p2 := mkProd("P2", "needs_you", "backlog")
	mkProd("P3", "queued")
	plan := mkPlan(t, s, "P1", "j")
	items, _ := s.ReplacePlanItems(ctx, plan.ID, []store.PlanItem{it("2026-12-01", 1, "a"), it("2026-12-01", 2, "b")})
	if err := s.LinkPlanItemProduction(ctx, items[0].ID, p1.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkPlanItemProduction(ctx, items[1].ID, p2.ID); err != nil {
		t.Fatal(err)
	}
	n, err := s.ActiveLinkedProductions(ctx)
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
