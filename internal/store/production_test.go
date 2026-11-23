package store_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"openace/internal/store"
)

func TestProductionRoundTrip(t *testing.T) {
	s := openTemp(t)
	in := store.Production{Title: "T", Brief: "B", TemplateID: "riset-naskah", Language: "id", Dir: "/x",
		Status: "active", Platforms: []string{"tiktok", "youtube"}, Roles: map[string]string{"researcher": "p1", "scriptwriter": "p2"}}
	p, err := s.CreateProduction(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if p.ID == "" || p.CreatedAt.IsZero() {
		t.Fatal("ID/CreatedAt not filled")
	}
	got, err := s.GetProduction(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Platforms, in.Platforms) || !reflect.DeepEqual(got.Roles, in.Roles) || got.Title != "T" || got.Dir != "/x" {
		t.Fatalf("got %+v", got)
	}
	if _, err := s.GetProduction(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	p2, _ := s.CreateProduction(ctx, store.Production{Title: "second", Status: "active"})
	l, err := s.ListProductions(ctx)
	if err != nil || len(l) != 2 || l[0].ID != p2.ID {
		t.Fatalf("list newest first: %v %+v", err, l)
	}
	if l[1].Platforms == nil || l[0].Roles == nil {
		// nil slices/maps must still round trip without error
		t.Log("nil collections allowed")
	}
	if err := s.SetProductionStatus(ctx, p.ID, "done"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetProduction(ctx, p.ID)
	if got.Status != "done" {
		t.Fatal(got.Status)
	}
	if err := s.SetProductionStatus(ctx, "nope", "done"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestCreateTasksResolvesStageDeps(t *testing.T) {
	s := openTemp(t)
	p, _ := s.CreateProduction(ctx, store.Production{Title: "T", Status: "active"})
	out, err := s.CreateTasks(ctx, []store.Task{
		{ProductionID: p.ID, StageID: "research", RoleID: "researcher", Status: "queued"},
		{ProductionID: p.ID, StageID: "script", RoleID: "scriptwriter", Status: "backlog", DependsOn: []string{"research"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 || out[0].ID == "" || out[1].ID == "" {
		t.Fatalf("%+v", out)
	}
	if !reflect.DeepEqual(out[1].DependsOn, []string{out[0].ID}) {
		t.Fatalf("deps %v", out[1].DependsOn)
	}
	got, err := s.GetTask(ctx, out[1].ID)
	if err != nil || !reflect.DeepEqual(got.DependsOn, []string{out[0].ID}) {
		t.Fatalf("stored deps %v %v", got.DependsOn, err)
	}
	if _, err := s.GetTask(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	l, _ := s.ListTasks(ctx, p.ID)
	if len(l) != 2 {
		t.Fatal(len(l))
	}
	q, err := s.ListTasksByStatus(ctx, "queued", "running")
	if err != nil || len(q) != 1 || q[0].ID != out[0].ID {
		t.Fatalf("%v %+v", err, q)
	}
}

func TestUpdateTask(t *testing.T) {
	s := openTemp(t)
	p, _ := s.CreateProduction(ctx, store.Production{Title: "T", Status: "active"})
	out, _ := s.CreateTasks(ctx, []store.Task{{ProductionID: p.ID, StageID: "a", RoleID: "r", Status: "queued"}})
	tk := out[0]
	now := time.Now().UTC()
	tk.Status, tk.SessionID, tk.Outcome, tk.Note, tk.Question, tk.Attempt = "running", "s1", "done", "n", "q?", 2
	tk.StartedAt, tk.ProfileID = &now, "pr"
	if err := s.UpdateTask(ctx, tk); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetTask(ctx, tk.ID)
	if got.Status != "running" || got.SessionID != "s1" || got.Outcome != "done" || got.Note != "n" || got.Question != "q?" ||
		got.Attempt != 2 || got.ProfileID != "pr" || got.StartedAt == nil || !got.StartedAt.Equal(now) || got.EndedAt != nil {
		t.Fatalf("%+v", got)
	}
	tk.ID = "nope"
	if err := s.UpdateTask(ctx, tk); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestArtifactVersions(t *testing.T) {
	s := openTemp(t)
	p, _ := s.CreateProduction(ctx, store.Production{Title: "T", Status: "active"})
	a1, err := s.PutArtifact(ctx, store.Artifact{ProductionID: p.ID, Path: "script/s.md", Kind: "script", Origin: "agent"})
	if err != nil || a1.Version != 1 {
		t.Fatalf("%v %+v", err, a1)
	}
	a2, _ := s.PutArtifact(ctx, store.Artifact{ProductionID: p.ID, Path: "script/s.md", Kind: "script", Origin: "agent"})
	if a2.Version != 2 {
		t.Fatal(a2.Version)
	}
	s.PutArtifact(ctx, store.Artifact{ProductionID: p.ID, Path: "research/r.md"})
	l, err := s.ListArtifacts(ctx, p.ID)
	if err != nil || len(l) != 2 {
		t.Fatalf("%v %+v", err, l)
	}
	for _, a := range l {
		if a.Path == "script/s.md" && (a.Version != 2 || a.ID != a2.ID) {
			t.Fatalf("%+v", a)
		}
	}
}

func TestTaskEventsOrdered(t *testing.T) {
	s := openTemp(t)
	base := time.Now().UTC()
	for i, k := range []string{"c", "a", "b"} {
		_ = i
		if err := s.AddTaskEvent(ctx, store.TaskEvent{TaskID: "t1", Kind: "status", Text: k, At: base.Add(time.Duration(map[string]int{"a": 1, "b": 2, "c": 3}[k]) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	s.AddTaskEvent(ctx, store.TaskEvent{TaskID: "t2", Kind: "ask", Text: "x"})
	ev, err := s.ListTaskEvents(ctx, "t1")
	if err != nil || len(ev) != 3 {
		t.Fatalf("%v %+v", err, ev)
	}
	if ev[0].Text != "a" || ev[1].Text != "b" || ev[2].Text != "c" || ev[0].ID == "" {
		t.Fatalf("%+v", ev)
	}
}

func TestSetProductionDir(t *testing.T) {
	s := openTemp(t)
	p, _ := s.CreateProduction(ctx, store.Production{Title: "T", Status: "active"})
	if err := s.SetProductionDir(ctx, p.ID, "/prod/"+p.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetProduction(ctx, p.ID)
	if got.Dir != "/prod/"+p.ID {
		t.Fatal(got.Dir)
	}
	if err := s.SetProductionDir(ctx, "nope", "/x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestArtifactSourceStored(t *testing.T) {
	s := openTemp(t)
	p, _ := s.CreateProduction(ctx, store.Production{Title: "T", Status: "active"})
	src := store.ArtifactSource{URL: "https://youtu.be/x", Creator: "Budi", FetchedAt: "2026-11-21T10:00:00Z"}
	a, err := s.PutArtifact(ctx, store.Artifact{ProductionID: p.ID, Path: "source/y/meta.json", Origin: "fetch:youtube", Source: src})
	if err != nil || a.Source != src {
		t.Fatalf("%v %+v", err, a)
	}
	l, err := s.ListArtifacts(ctx, p.ID)
	if err != nil || len(l) != 1 || l[0].Source != src {
		t.Fatalf("%v %+v", err, l)
	}
	got, err := s.LatestArtifactSource(ctx, p.ID, "source/y/meta.json")
	if err != nil || got != src {
		t.Fatalf("%v %+v", err, got)
	}
	none, err := s.LatestArtifactSource(ctx, p.ID, "nope")
	if err != nil || none != (store.ArtifactSource{}) {
		t.Fatalf("%v %+v", err, none)
	}
}

func TestArtifactInheritsSource(t *testing.T) {
	s := openTemp(t)
	p, _ := s.CreateProduction(ctx, store.Production{Title: "T", Status: "active"})
	src := store.ArtifactSource{URL: "https://youtu.be/x", Creator: "Budi", FetchedAt: "t1"}
	s.PutArtifact(ctx, store.Artifact{ProductionID: p.ID, Path: "a.json", Source: src})
	a2, err := s.PutArtifact(ctx, store.Artifact{ProductionID: p.ID, Path: "a.json"})
	if err != nil || a2.Version != 2 || a2.Source != src {
		t.Fatalf("%v %+v", err, a2)
	}
	// a new explicit source replaces the inherited one
	src3 := store.ArtifactSource{URL: "https://youtu.be/z", Creator: "Ani", FetchedAt: "t3"}
	a3, _ := s.PutArtifact(ctx, store.Artifact{ProductionID: p.ID, Path: "a.json", Source: src3})
	if a3.Source != src3 {
		t.Fatalf("%+v", a3)
	}
	// other path / other production do not inherit
	b, _ := s.PutArtifact(ctx, store.Artifact{ProductionID: p.ID, Path: "b.json"})
	p2, _ := s.CreateProduction(ctx, store.Production{Title: "T2", Status: "active"})
	c, _ := s.PutArtifact(ctx, store.Artifact{ProductionID: p2.ID, Path: "a.json"})
	if b.Source != (store.ArtifactSource{}) || c.Source != (store.ArtifactSource{}) {
		t.Fatalf("%+v %+v", b, c)
	}
}

func TestProductionSourceURLs(t *testing.T) {
	s := openTemp(t)
	p, err := s.CreateProduction(ctx, store.Production{Title: "T", Status: "active",
		SourceURLs: []string{"https://youtu.be/a", "https://www.tiktok.com/@x/video/1"}, SourceVideos: []string{"source/upload/v.mp4"}})
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.GetProduction(ctx, p.ID)
	if err != nil || !reflect.DeepEqual(g.SourceURLs, p.SourceURLs) || !reflect.DeepEqual(g.SourceVideos, []string{"source/upload/v.mp4"}) {
		t.Fatalf("%v %+v", err, g)
	}
	e, _ := s.CreateProduction(ctx, store.Production{Title: "E", Status: "active"})
	g, _ = s.GetProduction(ctx, e.ID)
	if g.SourceURLs == nil || len(g.SourceURLs) != 0 || g.SourceVideos == nil || len(g.SourceVideos) != 0 {
		t.Fatalf("want empty non-nil: %#v %#v", g.SourceURLs, g.SourceVideos)
	}
	l, _ := s.ListProductions(ctx)
	for _, x := range l {
		if x.SourceURLs == nil || x.SourceVideos == nil {
			t.Fatalf("list nil: %+v", x)
		}
	}
}

func TestProductionMasterDataIDs(t *testing.T) {
	s := openTemp(t)
	p, err := s.CreateProduction(ctx, store.Production{Title: "T", Status: "active", Roles: map[string]string{},
		PersonaID: "per1", CopywritingID: "cw1", VisualStyleID: "vs1"})
	if err != nil {
		t.Fatal(err)
	}
	old, err := s.CreateProduction(ctx, store.Production{Title: "Old", Status: "active", Roles: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.GetProduction(ctx, p.ID)
	if err != nil || g.PersonaID != "per1" || g.CopywritingID != "cw1" || g.VisualStyleID != "vs1" {
		t.Fatal(g, err)
	}
	l, err := s.ListProductions(ctx)
	if err != nil || len(l) != 2 {
		t.Fatal(l, err)
	}
	for _, x := range l {
		switch x.ID {
		case p.ID:
			if x.PersonaID != "per1" || x.CopywritingID != "cw1" || x.VisualStyleID != "vs1" {
				t.Fatal(x)
			}
		case old.ID:
			if x.PersonaID != "" || x.CopywritingID != "" || x.VisualStyleID != "" {
				t.Fatal(x)
			}
		}
	}
}

func TestLinkPlanItemProduction(t *testing.T) {
	s := openTemp(t)
	p := mkPlan(t, s, "P1", "job1")
	ins, err := s.ReplacePlanItems(ctx, p.ID, []store.PlanItem{it("2026-11-25", 1, "a")})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.LinkPlanItemProduction(ctx, ins[0].ID, "prod1"); err != nil {
		t.Fatal(err)
	}
	g, _ := s.GetPlanItem(ctx, ins[0].ID)
	if g.Status != store.PlanItemProducing || g.ProductionID != "prod1" {
		t.Fatal(g)
	}
	if err := s.LinkPlanItemProduction(ctx, ins[0].ID, "prod2"); !errors.Is(err, store.ErrConflict) {
		t.Fatal(err)
	}
	if g, _ := s.GetPlanItem(ctx, ins[0].ID); g.ProductionID != "prod1" {
		t.Fatal(g)
	}
	if err := s.LinkPlanItemProduction(ctx, "nope", "prod1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestProductionDoneSyncsItems(t *testing.T) {
	s := openTemp(t)
	mk := func() store.Production {
		p, err := s.CreateProduction(ctx, store.Production{Title: "T", Status: "active", Roles: map[string]string{}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p1, p2 := mk(), mk()
	pl := mkPlan(t, s, "P1", "job1")
	ins, err := s.ReplacePlanItems(ctx, pl.ID, []store.PlanItem{it("2026-11-25", 1, "a"), it("2026-11-25", 2, "b"), it("2026-11-26", 1, "c")})
	if err != nil {
		t.Fatal(err)
	}
	a, b, c := ins[0], ins[1], ins[2]
	if err := s.LinkPlanItemProduction(ctx, a.ID, p1.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkPlanItemProduction(ctx, b.ID, p2.ID); err != nil {
		t.Fatal(err)
	}
	status := func(id string) string { g, _ := s.GetPlanItem(ctx, id); return g.Status }
	if err := s.SetProductionStatus(ctx, p1.ID, "done"); err != nil {
		t.Fatal(err)
	}
	if status(a.ID) != store.PlanItemDone || status(b.ID) != store.PlanItemProducing || status(c.ID) != store.PlanItemPlanned {
		t.Fatal(status(a.ID), status(b.ID), status(c.ID))
	}
	if err := s.SetProductionStatus(ctx, p2.ID, "failed"); err != nil {
		t.Fatal(err)
	}
	if status(b.ID) != store.PlanItemProducing {
		t.Fatal(status(b.ID))
	}
}

func TestRelinkPlanItemProduction(t *testing.T) {
	s := openTemp(t)
	p := mkPlan(t, s, "P1", "job1")
	ins, err := s.ReplacePlanItems(ctx, p.ID, []store.PlanItem{it("2026-11-25", 1, "a"), it("2026-11-26", 1, "b")})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RelinkPlanItemProduction(ctx, ins[0].ID, "prod1", "prod2"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("planned item: %v", err)
	}
	if err := s.LinkPlanItemProduction(ctx, ins[0].ID, "prod1"); err != nil {
		t.Fatal(err)
	}
	if err := s.RelinkPlanItemProduction(ctx, ins[0].ID, "other", "prod2"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("wrong production: %v", err)
	}
	if err := s.RelinkPlanItemProduction(ctx, ins[0].ID, "prod1", "prod2"); err != nil {
		t.Fatal(err)
	}
	if g, _ := s.GetPlanItem(ctx, ins[0].ID); g.Status != store.PlanItemProducing || g.ProductionID != "prod2" {
		t.Fatal(g)
	}
	if err := s.RelinkPlanItemProduction(ctx, ins[0].ID, "prod1", "prod3"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("stale old id: %v", err)
	}
	if err := s.SetPlanItemStatus(ctx, ins[1].ID, store.PlanItemDone, "prod9"); err != nil {
		t.Fatal(err)
	}
	if err := s.RelinkPlanItemProduction(ctx, ins[1].ID, "prod9", "prod10"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("selesai item: %v", err)
	}
	if err := s.RelinkPlanItemProduction(ctx, "nope", "a", "b"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestDeletePlanIgnoresFailedProduction(t *testing.T) {
	s := openTemp(t)
	mk := func(status string) store.Production {
		p, err := s.CreateProduction(ctx, store.Production{Title: "T", Status: status, Roles: map[string]string{}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	mkTasks := func(prodID string, statuses ...string) string {
		var in []store.Task
		for _, st := range statuses {
			in = append(in, store.Task{ProductionID: prodID, RoleID: "r", Status: st})
		}
		if _, err := s.CreateTasks(ctx, in); err != nil {
			t.Fatal(err)
		}
		return prodID
	}
	cases := []struct {
		name   string
		prodID func() string
		locked bool
	}{
		{"active+failed task", func() string { return mkTasks(mk("active").ID, "failed") }, false},
		{"active+failed+running", func() string { return mkTasks(mk("active").ID, "failed", "running") }, true},
		{"active+failed+needs_you", func() string { return mkTasks(mk("active").ID, "failed", "needs_you") }, true},
		{"failed", func() string { return mk("failed").ID }, false},
		{"missing", func() string { return "gone" }, false},
		{"active", func() string { return mk("active").ID }, true},
		{"done", func() string { return mk("done").ID }, true},
	}
	for _, c := range cases {
		p := mkPlan(t, s, "P-"+c.name, "job-"+c.name)
		ins, err := s.ReplacePlanItems(ctx, p.ID, []store.PlanItem{it("2026-11-25", 1, "a")})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.LinkPlanItemProduction(ctx, ins[0].ID, c.prodID()); err != nil {
			t.Fatal(err)
		}
		err = s.DeletePlan(ctx, p.ID)
		if c.locked != errors.Is(err, store.ErrPlanLocked) || (!c.locked && err != nil) {
			t.Fatalf("%s: locked=%v err=%v", c.name, c.locked, err)
		}
	}
}
