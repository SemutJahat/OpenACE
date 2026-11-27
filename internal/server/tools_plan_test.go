package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"openace/internal/store"
)

// planEnv makes a content-planner task and its plan (2026-11-25, 2 days, 2 per day, persona P1).
func planEnv(t *testing.T) (*prodEnv, imageTask, store.ContentPlan) {
	t.Helper()
	e, _ := masterEnv(t)
	it := e.roleTask(t, "content-planner")
	plan, err := e.srv.cfg.Store.CreatePlan(context.Background(), store.ContentPlan{ProductionID: it.pid, StartDate: "2026-11-25",
		Days: 2, PerDay: 2, PersonaID: "P1", CopywritingID: "C1", VisualStyleID: "V1", GenerateMode: "now"})
	if err != nil {
		t.Fatal(err)
	}
	return e, it, plan
}

type pi struct {
	Date  string `json:"date"`
	Title string `json:"title"`
	Goal  string `json:"goal"`
}

func writePlan(t *testing.T, it imageTask, items ...pi) {
	t.Helper()
	b, _ := json.Marshal(items)
	writeProdFile(t, it.dir, "plan/plan.json", string(b))
}

func goodPlan() []pi {
	return []pi{
		{"2026-11-25", "  Kopi Pagi ", " goal a "},
		{"2026-11-25", "Teh Sore", "goal b"},
		{"2026-11-26", "Roti Bakar", "goal c"},
		{"2026-11-26", "Susu Hangat", "goal d"},
	}
}

func planSave(e *prodEnv, t *testing.T, it imageTask) (int, string) {
	return e.agentCall(t, "plan-save", it.body(map[string]any{"file": "plan/plan.json"}))
}

func itemsOf(t *testing.T, e *prodEnv, planID string) []store.PlanItem {
	t.Helper()
	items, err := e.srv.cfg.Store.ListPlanItems(context.Background(), planID)
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestPlanSaveAccepts(t *testing.T) {
	e, it, plan := planEnv(t)
	writePlan(t, it, goodPlan()...)
	code, body := planSave(e, t, it)
	if code != 200 || strings.TrimSpace(body) != `{"saved":4}` {
		t.Fatalf("%d %s", code, body)
	}
	items := itemsOf(t, e, plan.ID)
	if len(items) != 4 {
		t.Fatalf("items %+v", items)
	}
	want := []struct {
		date, title, goal string
		slot              int
	}{{"2026-11-25", "Kopi Pagi", "goal a", 1}, {"2026-11-25", "Teh Sore", "goal b", 2},
		{"2026-11-26", "Roti Bakar", "goal c", 1}, {"2026-11-26", "Susu Hangat", "goal d", 2}}
	for i, w := range want {
		g := items[i]
		if g.Date != w.date || g.Title != w.title || g.Goal != w.goal || g.Slot != w.slot {
			t.Errorf("item %d: %+v", i, g)
		}
	}
}

func TestPlanSaveRejects(t *testing.T) {
	long := strings.Repeat("é", 151)
	with := func(i int, f func(*pi)) []pi {
		p := goodPlan()
		f(&p[i])
		return p
	}
	cases := []struct {
		name  string
		items []pi
		raw   string
		msg   string
	}{
		{"count", []pi{{"2026-11-25", "A", "g"}, {"2026-11-25", "B", "g"}, {"2026-11-25", "C", "g"}, {"2026-11-26", "D", "g"}}, "", "date 2026-11-25 must have 2 content items, found 3"},
		{"zero day", []pi{{"2026-11-25", "A", "g"}, {"2026-11-25", "B", "g"}}, "", "date 2026-11-26 must have 2 content items, found 0"},
		{"outside", with(3, func(p *pi) { p.Date = "2026-11-27" }), "", "item 4: date 2026-11-27 is outside the plan's range"},
		{"short date", with(0, func(p *pi) { p.Date = "2026-11-5" }), "", `item 1: date \"2026-11-5\" must be in YYYY-MM-DD format`},
		{"datetime", with(0, func(p *pi) { p.Date = "2026-11-25T00:00:00Z" }), "", "must be in YYYY-MM-DD format"},
		{"dup", with(1, func(p *pi) { p.Title = "  kopi   PAGI " }), "", "duplicate title in the plan"},
		{"long", with(2, func(p *pi) { p.Title = long }), "", "item 3: title must be 1 to 150 characters"},
		{"empty goal", with(1, func(p *pi) { p.Goal = "  " }), "", "item 2: goal must be 1 to 500 characters"},
		{"not json", nil, "not json", "invalid plan.json file"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, it, plan := planEnv(t)
			if c.raw != "" {
				writeProdFile(t, it.dir, "plan/plan.json", c.raw)
			} else {
				writePlan(t, it, c.items...)
			}
			code, body := planSave(e, t, it)
			if code != 400 || !strings.Contains(body, c.msg) {
				t.Fatalf("%d %s", code, body)
			}
			if n := len(itemsOf(t, e, plan.ID)); n != 0 {
				t.Errorf("%d items saved", n)
			}
		})
	}
}

func TestPlanSaveOtherPlanTitle(t *testing.T) {
	for _, tc := range []struct {
		persona string
		code    int
	}{{"P1", 400}, {"P2", 200}} {
		e, it, plan := planEnv(t)
		st := e.srv.cfg.Store
		other, err := st.CreatePlan(context.Background(), store.ContentPlan{PersonaID: tc.persona, StartDate: "2026-12-01", Days: 1, PerDay: 1})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.ReplacePlanItems(context.Background(), other.ID, []store.PlanItem{{Date: "2026-12-01", Slot: 1, Title: "  kopi   PAGI ", Goal: "g"}}); err != nil {
			t.Fatal(err)
		}
		writePlan(t, it, goodPlan()...)
		code, body := planSave(e, t, it)
		if code != tc.code {
			t.Fatalf("%s: %d %s", tc.persona, code, body)
		}
		if tc.code == 400 {
			if !strings.Contains(body, `the title was already planned for this persona: \"Kopi Pagi\"`) || len(itemsOf(t, e, plan.ID)) != 0 {
				t.Errorf("%s", body)
			}
		}
	}
}

func TestPlanResaveReplaces(t *testing.T) {
	e, it, plan := planEnv(t)
	writePlan(t, it, goodPlan()...)
	if code, body := planSave(e, t, it); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	st := e.srv.cfg.Store
	old := itemsOf(t, e, plan.ID)
	old[0].Title = "Diedit Pemilik"
	if _, err := st.UpdatePlanItem(context.Background(), old[0]); err != nil {
		t.Fatal(err)
	}
	next := []pi{{"2026-11-25", "Teh Sore", "x"}, {"2026-11-25", "Baru 1", "x"}, {"2026-11-26", "Baru 2", "x"}, {"2026-11-26", "Baru 3", "x"}}
	writePlan(t, it, next...)
	if code, body := planSave(e, t, it); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	got := itemsOf(t, e, plan.ID)
	if len(got) != 4 {
		t.Fatalf("%+v", got)
	}
	for i, n := range next {
		if got[i].Title != n.Title || got[i].Date != n.Date {
			t.Errorf("item %d: %+v", i, got[i])
		}
	}
}

func TestPlanResaveLocked(t *testing.T) {
	e, it, plan := planEnv(t)
	writePlan(t, it, goodPlan()...)
	if code, body := planSave(e, t, it); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	items := itemsOf(t, e, plan.ID)
	if err := e.srv.cfg.Store.SetPlanItemStatus(context.Background(), items[0].ID, "diproduksi", "x"); err != nil {
		t.Fatal(err)
	}
	code, body := planSave(e, t, it)
	if code != http.StatusConflict || !strings.Contains(body, "some content of this plan has already been generated") {
		t.Fatalf("%d %s", code, body)
	}
}

func TestPlanSaveForbidden(t *testing.T) {
	e, _ := masterEnv(t)
	it := e.roleTask(t, "researcher")
	writePlan(t, it, goodPlan()...)
	if code, body := planSave(e, t, it); code != http.StatusForbidden {
		t.Fatalf("%d %s", code, body)
	}
}

func TestPlanSaveAfterDelete(t *testing.T) {
	e, it, plan := planEnv(t)
	writePlan(t, it, goodPlan()...)
	if err := e.srv.cfg.Store.DeletePlan(context.Background(), plan.ID); err != nil {
		t.Fatal(err)
	}
	code, body := planSave(e, t, it)
	if code != http.StatusConflict || !strings.Contains(body, "the plan for this job has been deleted") {
		t.Fatalf("%d %s", code, body)
	}
}
