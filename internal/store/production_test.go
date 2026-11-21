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
