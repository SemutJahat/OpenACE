package server

import (
	"context"
	"testing"

	"openace/internal/store"
)

type schedPlanResp struct {
	Plan struct {
		ID            string
		AutoEnabled   bool
		Roles         map[string]string
		ScheduleBlock string
	}
	Error string
}

type schedItemResp struct {
	ID                  string
	Status              string
	ScheduleState       string
	ScheduleError       string
	DueDate             string
	ScheduleErrorStored bool
	Error               string
}

func TestCreatePlanScheduleFields(t *testing.T) {
	e, s := plansEnv(t)
	prof := e.profile(t, "claude")
	create := func(over map[string]any) (int, []byte) {
		over["profileId"] = prof
		return e.do(t, "POST", "/api/plans", planBody(s, over))
	}

	code, body := create(map[string]any{})
	wantCode(t, "default", code, body, 201)
	r := decode[schedPlanResp](t, body)
	if !r.Plan.AutoEnabled || r.Plan.Roles == nil || len(r.Plan.Roles) != 0 {
		t.Fatalf("default: %s", body)
	}

	other := e.profile(t, "claude")
	code, body = create(map[string]any{"autoEnabled": false, "roles": map[string]string{"animator": other, "narrator": ""}})
	wantCode(t, "explicit", code, body, 201)
	r = decode[schedPlanResp](t, body)
	if r.Plan.AutoEnabled || len(r.Plan.Roles) != 1 || r.Plan.Roles["animator"] != other {
		t.Fatalf("explicit: %s", body)
	}
	stored, err := e.srv.cfg.Store.GetPlan(context.Background(), r.Plan.ID)
	if err != nil || stored.AutoEnabled || stored.Roles["animator"] != other || len(stored.Roles) != 1 {
		t.Fatalf("stored: %+v %v", stored, err)
	}

	code, body = create(map[string]any{"roles": map[string]string{"tukang": other}})
	if r := decode[schedPlanResp](t, body); code != 400 || r.Error != "peran tukang tidak ada di team judul-ke-video" {
		t.Fatalf("bad role: %d %s", code, body)
	}
	code, body = create(map[string]any{"roles": map[string]string{"animator": "nope"}})
	if r := decode[schedPlanResp](t, body); code != 400 || r.Error != "profil untuk peran animator tidak ditemukan" {
		t.Fatalf("bad profile: %d %s", code, body)
	}
}

func TestPatchPlanSchedule(t *testing.T) {
	e := newSchedEnv(t)
	pl, _ := e.plan(t, true, nil, 1)
	other := e.profile(t, "claude")
	url := "/api/plans/" + pl.ID

	code, body := e.do(t, "PATCH", url, map[string]any{"autoEnabled": false})
	wantCode(t, "off", code, body, 200)
	if r := decode[schedPlanResp](t, body); r.Plan.AutoEnabled {
		t.Fatalf("off: %s", body)
	}
	_ = body
	code, body = e.do(t, "PATCH", url, map[string]any{"roles": map[string]string{"animator": other}})
	wantCode(t, "roles", code, body, 200)
	got, err := e.srv.cfg.Store.GetPlan(context.Background(), pl.ID)
	if err != nil || got.AutoEnabled || got.Roles["animator"] != other {
		t.Fatalf("stored: %+v %v", got, err)
	}
	code, body = e.do(t, "PATCH", url, map[string]any{"autoEnabled": true, "roles": map[string]string{}})
	wantCode(t, "replace", code, body, 200)
	got, _ = e.srv.cfg.Store.GetPlan(context.Background(), pl.ID)
	if !got.AutoEnabled || len(got.Roles) != 0 {
		t.Fatalf("replace: %+v", got)
	}

	code, body = e.do(t, "PATCH", url, map[string]any{"roles": map[string]string{"tukang": other}})
	if r := decode[schedPlanResp](t, body); code != 400 || r.Error != "peran tukang tidak ada di team judul-ke-video" {
		t.Fatalf("bad role: %d %s", code, body)
	}
	code, body = e.do(t, "PATCH", url, map[string]any{"roles": map[string]string{"animator": "nope"}})
	if r := decode[schedPlanResp](t, body); code != 400 || r.Error != "profil untuk peran animator tidak ditemukan" {
		t.Fatalf("bad profile: %d %s", code, body)
	}
	if code, body := e.do(t, "PATCH", "/api/plans/nope", map[string]any{"autoEnabled": true}); code != 404 {
		t.Fatalf("unknown: %d %s", code, body)
	}
}

func TestRetrySchedule(t *testing.T) {
	e := newSchedEnv(t)
	_, items := e.plan(t, true, tvRoles(e.prof), 2)
	st := e.srv.cfg.Store
	ctx := context.Background()
	if err := st.SetItemScheduleError(ctx, items[0].ID, "gagal"); err != nil {
		t.Fatal(err)
	}
	code, body := e.do(t, "POST", "/api/plan-items/"+items[0].ID+"/retry-schedule", nil)
	wantCode(t, "retry", code, body, 200)
	if r := decode[schedItemResp](t, body); r.ScheduleState == "error" || r.ScheduleError != "" || e.item(t, items[0].ID).ScheduleError != "" {
		t.Fatalf("retry: %s", body)
	}
	e.tick(t)
	code, body = e.do(t, "POST", "/api/plan-items/"+items[0].ID+"/retry-schedule", nil)
	if r := decode[schedItemResp](t, body); code != 409 || r.Error != "konten ini sudah di-generate" {
		t.Fatalf("produced: %d %s", code, body)
	}
	if code, body := e.do(t, "POST", "/api/plan-items/nope/retry-schedule", nil); code != 404 {
		t.Fatalf("unknown: %d %s", code, body)
	}
}

func TestPlanItemScheduleJSON(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()
	st := e.srv.cfg.Store
	cw2, err := st.CreateCopywriting(ctx, store.Copywriting{Name: "Hook dua", Format: "# F", SigKey: "s2", Source: store.SourceInfo{Key: "k2"}})
	if err != nil {
		t.Fatal(err)
	}
	mk := func(auto bool, mode string, before int, roles map[string]string, its ...store.PlanItem) []store.PlanItem {
		pl, err := st.CreatePlan(ctx, store.ContentPlan{PersonaID: e.pid, CopywritingID: e.cid, VisualStyleID: e.vid,
			StartDate: "2026-12-10", Days: 1, PerDay: len(its), GenerateMode: mode, GenerateDaysBefore: before, AutoEnabled: auto, Roles: roles})
		if err != nil {
			t.Fatal(err)
		}
		out, err := st.ReplacePlanItems(ctx, pl.ID, its)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	item := func(title, cw string) store.PlanItem {
		return store.PlanItem{Date: "2026-12-10", Slot: 1, Title: title, Goal: "g", CopywritingID: cw, VisualStyleID: e.vid}
	}
	off := mk(false, planModeNow, 0, tvRoles(e.prof), item("off", e.cid))[0]
	sched := mk(true, planModeBefore, 3, tvRoles(e.prof), item("sched", e.cid))[0]
	wait := mk(true, planModeNow, 0, tvRoles(e.prof), item("wait", e.cid))[0]
	broken := mk(true, planModeNow, 0, tvRoles(e.prof), item("broken", cw2.ID))[0]
	stored := mk(true, planModeNow, 0, tvRoles(e.prof), item("stored", e.cid))[0]
	if err := st.SetItemScheduleError(ctx, stored.ID, "tersimpan"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteCopywriting(ctx, cw2.ID); err != nil {
		t.Fatal(err)
	}

	get := func(id string) schedItemResp {
		t.Helper()
		code, body := e.do(t, "GET", "/api/plan-items?from=2026-12-01&to=2026-12-31", nil)
		wantCode(t, "items", code, body, 200)
		for _, r := range decode[[]schedItemResp](t, body) {
			if r.ID == id {
				return r
			}
		}
		t.Fatalf("item %s missing", id)
		return schedItemResp{}
	}
	if r := get(off.ID); r.ScheduleState != "off" {
		t.Fatalf("off: %+v", r)
	}
	if r := get(sched.ID); r.ScheduleState != "scheduled" || r.DueDate != "2026-12-07" {
		t.Fatalf("scheduled: %+v", r)
	}
	if r := get(wait.ID); r.ScheduleState != "waiting" {
		t.Fatalf("waiting: %+v", r)
	}
	if r := get(broken.ID); r.ScheduleState != "error" || r.ScheduleError != errNoCopywriting || r.ScheduleErrorStored {
		t.Fatalf("broken: %+v", r)
	}
	if r := get(stored.ID); r.ScheduleState != "error" || r.ScheduleError != "tersimpan" || !r.ScheduleErrorStored {
		t.Fatalf("stored: %+v", r)
	}

	// A deleted profile blocks the whole plan; the block is shown on the plan
	// and on every item, and is not the stored error.
	gone := e.profile(t, "claude")
	badRoles := tvRoles(e.prof)
	badRoles["animator"] = gone
	bad := mk(true, planModeNow, 0, badRoles, item("bad", e.cid))[0]
	if err := st.DeleteProfile(ctx, gone); err != nil {
		t.Fatal(err)
	}
	want := "profil untuk peran animator tidak ditemukan"
	if r := get(bad.ID); r.ScheduleState != "error" || r.ScheduleError != want || r.ScheduleErrorStored {
		t.Fatalf("bad: %+v", r)
	}
	code, body := e.do(t, "GET", "/api/plans", nil)
	wantCode(t, "plans", code, body, 200)
	found := false
	for _, p := range decode[[]struct {
		ID, ScheduleBlock string
	}](t, body) {
		switch p.ID {
		case e.item(t, bad.ID).PlanID:
			found = true
			if p.ScheduleBlock != want {
				t.Fatalf("plan block %q", p.ScheduleBlock)
			}
		case off.PlanID:
			if p.ScheduleBlock != "" {
				t.Fatalf("off plan block %q", p.ScheduleBlock)
			}
		}
	}
	if !found {
		t.Fatalf("plan missing: %s", body)
	}
}

func TestScheduleSettings(t *testing.T) {
	e := newSchedEnv(t)
	type resp struct {
		Parallel int
		Block    string
		Error    string
	}
	code, body := e.do(t, "GET", "/api/settings/schedule", nil)
	wantCode(t, "get", code, body, 200)
	if r := decode[resp](t, body); r.Parallel != 1 || r.Block != "" {
		t.Fatalf("default: %s", body)
	}
	code, body = e.do(t, "PUT", "/api/settings/schedule", map[string]any{"parallel": 3})
	wantCode(t, "put", code, body, 200)
	_, body = e.do(t, "GET", "/api/settings/schedule", nil)
	if r := decode[resp](t, body); r.Parallel != 3 {
		t.Fatalf("after put: %s", body)
	}
	for _, n := range []int{0, 6} {
		code, body = e.do(t, "PUT", "/api/settings/schedule", map[string]any{"parallel": n})
		if r := decode[resp](t, body); code != 400 || r.Error != "produksi terjadwal bersamaan harus 1 sampai 5" {
			t.Fatalf("%d: %d %s", n, code, body)
		}
	}
	e.srv.setScheduleBanner("Jadwal otomatis tertahan: x")
	_, body = e.do(t, "GET", "/api/settings/schedule", nil)
	if r := decode[resp](t, body); r.Block != "Jadwal otomatis tertahan: x" {
		t.Fatalf("block: %s", body)
	}
}

func TestProduceUsesPlanRoles(t *testing.T) {
	e := newSchedEnv(t)
	other := e.profile(t, "claude")
	roles := tvRoles(e.prof)
	roles["animator"] = other
	_, items := e.plan(t, false, roles, 1)
	code, body := e.do(t, "POST", "/api/plan-items/"+items[0].ID+"/produce", map[string]any{})
	wantCode(t, "produce", code, body, 201)
	tasks, err := e.srv.cfg.Store.ListTasks(context.Background(), e.item(t, items[0].ID).ProductionID)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, tk := range tasks {
		seen[tk.RoleID] = tk.ProfileID
	}
	if seen["animator"] != other || seen["narrator"] != e.prof {
		t.Fatalf("profiles: %v (other %s, default %s)", seen, other, e.prof)
	}
}
