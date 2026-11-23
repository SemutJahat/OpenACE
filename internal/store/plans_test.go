package store_test

import (
	"errors"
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
