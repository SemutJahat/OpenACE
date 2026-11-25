package server

import (
	"context"
	"testing"

	"openace/internal/catalog"
	"openace/internal/store"
)

func fixToday(t *testing.T, d string) {
	t.Helper()
	old := planToday
	planToday = func() string { return d }
	t.Cleanup(func() { planToday = old })
}

func TestScheduleDue(t *testing.T) {
	now := store.ContentPlan{GenerateMode: planModeNow}
	before := store.ContentPlan{GenerateMode: planModeBefore, GenerateDaysBefore: 3}
	it := store.PlanItem{Date: "2026-12-10"}
	for _, c := range []struct {
		name  string
		p     store.ContentPlan
		today string
		due   bool
		date  string
	}{
		{"now", now, "2026-11-01", true, ""},
		{"before, early", before, "2026-12-06", false, "2026-12-07"},
		{"before, on the day", before, "2026-12-07", true, "2026-12-07"},
		{"before, overdue", before, "2026-12-20", true, "2026-12-07"},
	} {
		due, date := scheduleDue(c.p, it, c.today)
		if due != c.due || date != c.date {
			t.Fatalf("%s: got %v %q, want %v %q", c.name, due, date, c.due, c.date)
		}
	}
}

func TestItemScheduleState(t *testing.T) {
	on := store.ContentPlan{GenerateMode: planModeNow, AutoEnabled: true}
	off := store.ContentPlan{GenerateMode: planModeNow}
	before := store.ContentPlan{GenerateMode: planModeBefore, GenerateDaysBefore: 3, AutoEnabled: true}
	planned := store.PlanItem{Date: "2026-12-10", Status: store.PlanItemPlanned}
	failed := planned
	failed.ScheduleError = "stored"
	done := planned
	done.Status = store.PlanItemProducing
	for _, c := range []struct {
		name                        string
		p                           store.ContentPlan
		it                          store.PlanItem
		today, planBlock, itemBlock string
		state, msg, date            string
	}{
		{"now waits", on, planned, "2026-11-25", "", "", "waiting", "", ""},
		{"before scheduled", before, planned, "2026-12-06", "", "", "scheduled", "", "2026-12-07"},
		{"before waiting", before, planned, "2026-12-07", "", "", "waiting", "", "2026-12-07"},
		{"before overdue", before, planned, "2026-12-20", "", "", "waiting", "", "2026-12-07"},
		{"off beats blockers", off, failed, "2026-11-25", "plan", "item", "off", "", ""},
		{"item beats plan", on, failed, "2026-11-25", "plan", "item", "error", "item", ""},
		{"plan beats stored", on, failed, "2026-11-25", "plan", "", "error", "plan", ""},
		{"stored", on, failed, "2026-11-25", "", "", "error", "stored", ""},
		{"produced, before", before, done, "2026-12-06", "plan", "item", "", "", "2026-12-07"},
		{"produced", on, done, "2026-11-25", "plan", "item", "", "", ""},
	} {
		state, msg, date := itemScheduleState(c.p, c.it, c.today, c.planBlock, c.itemBlock)
		if state != c.state || msg != c.msg || date != c.date {
			t.Fatalf("%s: got %q %q %q, want %q %q %q", c.name, state, msg, date, c.state, c.msg, c.date)
		}
	}
}

func TestScheduleParallel(t *testing.T) {
	for in, want := range map[string]int{"": 1, "x": 1, "0": 1, "6": 1, "-2": 1, "1": 1, "3": 3, "5": 5} {
		if got := scheduleParallel(in); got != want {
			t.Fatalf("%q: %d, want %d", in, got, want)
		}
	}
}

// schedEnv is a title-video rig with a key, a persona with a voice and a
// profile, whose "today" is 2026-11-25.
type schedEnv struct {
	*prodEnv
	prof, pid, cid, vid string
}

func newSchedEnv(t *testing.T) *schedEnv {
	t.Helper()
	fixToday(t, "2026-11-25")
	e, _ := tvEnv(t)
	e.putElevenKey(t)
	prof := e.profile(t, "claude")
	pid, cid, vid := tvSeed(t, e, store.Persona{Name: "Brand", Identity: []byte(`{"voice":"v1"}`)})
	return &schedEnv{prodEnv: e, prof: prof, pid: pid, cid: cid, vid: vid}
}

func (e *schedEnv) setParallel(t *testing.T, n string) {
	t.Helper()
	if err := e.srv.cfg.Store.PutSetting(context.Background(), "schedule.parallel", n); err != nil {
		t.Fatal(err)
	}
}

// plan makes a plan of n due items, one per slot of 2026-11-25.
func (e *schedEnv) plan(t *testing.T, auto bool, roles map[string]string, n int) (store.ContentPlan, []store.PlanItem) {
	t.Helper()
	ctx := context.Background()
	st := e.srv.cfg.Store
	pl, err := st.CreatePlan(ctx, store.ContentPlan{PersonaID: e.pid, CopywritingID: e.cid, VisualStyleID: e.vid,
		StartDate: "2026-11-25", Days: 1, PerDay: n, GenerateMode: planModeNow, AutoEnabled: auto, Roles: roles})
	if err != nil {
		t.Fatal(err)
	}
	var in []store.PlanItem
	for i := 1; i <= n; i++ {
		in = append(in, store.PlanItem{Date: "2026-11-25", Slot: i, Title: "Judul " + string(rune('A'+i-1)),
			Goal: "tujuan", CopywritingID: e.cid, VisualStyleID: e.vid})
	}
	items, err := st.ReplacePlanItems(ctx, pl.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	return pl, items
}

func (e *schedEnv) item(t *testing.T, id string) store.PlanItem {
	t.Helper()
	it, err := e.srv.cfg.Store.GetPlanItem(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func (e *schedEnv) tick(t *testing.T) {
	t.Helper()
	if err := e.srv.scheduleTick(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// statuses lists the item statuses in order.
func (e *schedEnv) statuses(t *testing.T, items []store.PlanItem) []string {
	t.Helper()
	var out []string
	for _, it := range items {
		out = append(out, e.item(t, it.ID).Status)
	}
	return out
}

func wantStatuses(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("statuses %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("statuses %v, want %v", got, want)
		}
	}
}

const (
	stPlanned  = store.PlanItemPlanned
	stProduced = store.PlanItemProducing
)

func TestScheduleTickStartsInOrder(t *testing.T) {
	e := newSchedEnv(t)
	e.setParallel(t, "2")
	_, items := e.plan(t, true, tvRoles(e.prof), 3)
	e.tick(t)
	wantStatuses(t, e.statuses(t, items), stProduced, stProduced, stPlanned)
	for _, it := range items[:2] {
		if got := e.item(t, it.ID); got.ProductionID == "" {
			t.Fatalf("not linked: %+v", got)
		}
	}
	if n := e.productionCount(t); n != 2 {
		t.Fatalf("%d productions", n)
	}
	e.tick(t)
	wantStatuses(t, e.statuses(t, items), stProduced, stProduced, stPlanned)
	if n := e.productionCount(t); n != 2 {
		t.Fatalf("%d productions after second tick", n)
	}
}

func TestScheduleTickWaitingOwnerFreesSlot(t *testing.T) {
	e := newSchedEnv(t)
	_, items := e.plan(t, true, tvRoles(e.prof), 2)
	e.tick(t)
	wantStatuses(t, e.statuses(t, items), stProduced, stPlanned)
	e.tick(t)
	wantStatuses(t, e.statuses(t, items), stProduced, stPlanned)
	setTaskStatuses(t, e.prodEnv, e.item(t, items[0].ID).ProductionID, "needs_you", "backlog", "backlog", "backlog", "backlog", "backlog", "backlog", "backlog", "backlog", "backlog", "backlog", "backlog")
	e.tick(t)
	wantStatuses(t, e.statuses(t, items), stProduced, stProduced)
}

func TestScheduleTickGlobalBlock(t *testing.T) {
	e := newSchedEnv(t)
	_, items := e.plan(t, true, tvRoles(e.prof), 3)
	if code, b := e.do(t, "DELETE", "/api/credentials/elevenlabs", nil); code != 204 {
		t.Fatalf("delete key: %d %s", code, b)
	}
	e.tick(t)
	wantStatuses(t, e.statuses(t, items), stPlanned, stPlanned, stPlanned)
	for _, it := range items {
		if got := e.item(t, it.ID); got.ScheduleError != "" {
			t.Fatalf("schedule_error set: %q", got.ScheduleError)
		}
	}
	want := "Jadwal otomatis tertahan: kunci ElevenLabs belum diisi; isi di halaman Agent"
	if got := e.srv.scheduleBanner(); got != want {
		t.Fatalf("banner %q", got)
	}
	e.putElevenKey(t)
	e.tick(t)
	wantStatuses(t, e.statuses(t, items), stProduced, stPlanned, stPlanned)
	if got := e.srv.scheduleBanner(); got != "" {
		t.Fatalf("banner not cleared: %q", got)
	}
}

func TestScheduleTickPlanAndItemBlocks(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()
	st := e.srv.cfg.Store
	e.setParallel(t, "5")
	bad := e.profile(t, "claude")
	badPlan, badItems := e.plan(t, true, tvRoles(bad), 2)
	_, goodItems := e.plan(t, true, tvRoles(e.prof), 1)
	if err := st.DeleteProfile(ctx, bad); err != nil {
		t.Fatal(err)
	}
	e.tick(t)
	wantStatuses(t, e.statuses(t, badItems), stPlanned, stPlanned)
	wantStatuses(t, e.statuses(t, goodItems), stProduced)

	// An item with a deleted copywriting is skipped; the next one starts.
	cw, err := st.CreateCopywriting(ctx, store.Copywriting{Name: "Lain", Format: "# F", SigKey: "s2", Source: store.SourceInfo{Key: "k2"}})
	if err != nil {
		t.Fatal(err)
	}
	_, ok := e.plan(t, true, tvRoles(e.prof), 2)
	ok0 := ok[0]
	ok0.CopywritingID = cw.ID
	if _, err := st.UpdatePlanItem(ctx, ok0); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteCopywriting(ctx, cw.ID); err != nil {
		t.Fatal(err)
	}
	e.tick(t)
	wantStatuses(t, e.statuses(t, ok), stPlanned, stProduced)
	for _, it := range append(append([]store.PlanItem{}, badItems...), ok...) {
		if got := e.item(t, it.ID); got.ScheduleError != "" {
			t.Fatalf("schedule_error set: %q", got.ScheduleError)
		}
	}

	if _, err := st.UpdatePlanSchedule(ctx, badPlan.ID, true, tvRoles(e.prof)); err != nil {
		t.Fatal(err)
	}
	e.tick(t)
	wantStatuses(t, e.statuses(t, badItems), stProduced, stProduced)
}

func TestScheduleTickStoresOtherRejection(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()
	st := e.srv.cfg.Store
	e.setParallel(t, "2")
	vs, err := st.CreateVisualStyle(ctx, store.VisualStyle{Name: "Lain", Family: "f", ArtStyle: "a", Summary: "s", Style: "g", SigKey: "v2", Frames: []string{"01.jpg"}})
	if err != nil {
		t.Fatal(err)
	}
	_, items := e.plan(t, true, tvRoles(e.prof), 2)
	first := items[0]
	first.VisualStyleID = vs.ID
	if _, err := st.UpdatePlanItem(ctx, first); err != nil {
		t.Fatal(err)
	}
	e.srv.testBeforeScheduleStart = func(it store.PlanItem) {
		if it.ID == first.ID {
			if err := st.DeleteVisualStyle(ctx, vs.ID); err != nil {
				t.Error(err)
			}
		}
	}
	e.tick(t)
	wantStatuses(t, e.statuses(t, items), stPlanned, stProduced)
	if got := e.item(t, first.ID); got.ScheduleError != errNoVisualStyle {
		t.Fatalf("schedule_error %q", got.ScheduleError)
	}
}

func TestScheduleTickSkipsOffAndOldPlans(t *testing.T) {
	e := newSchedEnv(t)
	_, items := e.plan(t, false, tvRoles(e.prof), 2)
	e.tick(t)
	wantStatuses(t, e.statuses(t, items), stPlanned, stPlanned)
	if n := e.productionCount(t); n != 0 {
		t.Fatalf("%d productions", n)
	}
}

func TestScheduleTickRaceWithManual(t *testing.T) {
	e := newSchedEnv(t)
	e.setParallel(t, "3")
	_, items := e.plan(t, true, tvRoles(e.prof), 1)
	e.srv.testBeforeScheduleStart = func(it store.PlanItem) {
		produceOnce(t, e.prodEnv, it.ID, e.prof)
	}
	e.tick(t)
	if got := e.item(t, items[0].ID); got.Status != stProduced || got.ProductionID == "" || got.ScheduleError != "" {
		t.Fatalf("item: %+v", got)
	}
	// The lost start leaves a failed record behind, as the manual button's
	// lost race does; only one production is live.
	ps, err := e.srv.cfg.Store.ListProductions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	live := 0
	for _, p := range ps {
		if p.Status != "failed" {
			live++
		}
	}
	if live != 1 {
		t.Fatalf("%d live productions of %d", live, len(ps))
	}
}

func TestScheduleTickNeverRestartsDeletedProduction(t *testing.T) {
	e := newSchedEnv(t)
	_, items := e.plan(t, true, tvRoles(e.prof), 1)
	e.tick(t)
	if _, err := e.srv.cfg.Store.DeleteProductionsByTemplate(context.Background(), catalog.TitleVideoTeam); err != nil {
		t.Fatal(err)
	}
	e.tick(t)
	if got := e.item(t, items[0].ID); got.Status != stProduced {
		t.Fatalf("item: %+v", got)
	}
	if n := e.productionCount(t); n != 0 {
		t.Fatalf("%d productions", n)
	}
}

func TestScheduleTickBeforeMode(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()
	st := e.srv.cfg.Store
	pl, err := st.CreatePlan(ctx, store.ContentPlan{PersonaID: e.pid, CopywritingID: e.cid, VisualStyleID: e.vid,
		StartDate: "2026-11-28", Days: 1, PerDay: 1, GenerateMode: planModeBefore, GenerateDaysBefore: 2,
		AutoEnabled: true, Roles: tvRoles(e.prof)})
	if err != nil {
		t.Fatal(err)
	}
	items, err := st.ReplacePlanItems(ctx, pl.ID, []store.PlanItem{{Date: "2026-11-28", Slot: 1, Title: "Nanti", Goal: "g", CopywritingID: e.cid, VisualStyleID: e.vid}})
	if err != nil {
		t.Fatal(err)
	}
	e.tick(t)
	wantStatuses(t, e.statuses(t, items), stPlanned)
	planToday = func() string { return addDays("2026-11-25", 1) }
	e.tick(t)
	wantStatuses(t, e.statuses(t, items), stProduced)
}

func TestScheduleTickSkipsItemDeletedMidTick(t *testing.T) {
	e := newSchedEnv(t)
	e.setParallel(t, "3")
	_, items := e.plan(t, true, tvRoles(e.prof), 2)
	e.srv.testBeforeScheduleStart = func(it store.PlanItem) {
		if it.ID == items[0].ID {
			if err := e.srv.cfg.Store.DeletePlanItem(context.Background(), it.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	e.tick(t)
	if _, err := e.srv.cfg.Store.GetPlanItem(context.Background(), items[0].ID); err == nil {
		t.Fatal("item not deleted")
	}
	if got := e.item(t, items[1].ID); got.Status != stProduced || got.ScheduleError != "" {
		t.Fatalf("next item: %+v", got)
	}
	if b := e.srv.scheduleBanner(); b != "" {
		t.Fatalf("banner %q", b)
	}
}

func TestScheduleTickSkipsRebuildingPlan(t *testing.T) {
	e := newSchedEnv(t)
	e.setParallel(t, "3")
	ctx := context.Background()
	st := e.srv.cfg.Store
	// A production stands in for the planner job of a plan.
	_, seed := e.plan(t, false, tvRoles(e.prof), 1)
	produceOnce(t, e.prodEnv, seed[0].ID, e.prof)
	job := e.item(t, seed[0].ID).ProductionID
	setTaskStatuses(t, e.prodEnv, job, "running")
	pl, err := st.CreatePlan(ctx, store.ContentPlan{PersonaID: e.pid, CopywritingID: e.cid, VisualStyleID: e.vid,
		StartDate: "2026-11-25", Days: 1, PerDay: 1, GenerateMode: planModeNow, AutoEnabled: true,
		Roles: tvRoles(e.prof), ProductionID: job})
	if err != nil {
		t.Fatal(err)
	}
	items, err := st.ReplacePlanItems(ctx, pl.ID, []store.PlanItem{{Date: "2026-11-25", Slot: 1, Title: "Judul R",
		Goal: "tujuan", CopywritingID: e.cid, VisualStyleID: e.vid}})
	if err != nil {
		t.Fatal(err)
	}
	e.tick(t)
	wantStatuses(t, e.statuses(t, items), stPlanned)
	// Once the job settles, the item runs.
	setTaskStatuses(t, e.prodEnv, job, "done", "done", "done", "done", "done", "done", "done", "done", "done", "done", "done", "done")
	e.tick(t)
	wantStatuses(t, e.statuses(t, items), stProduced)
}
