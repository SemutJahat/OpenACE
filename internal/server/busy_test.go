package server

import (
	"context"
	"testing"

	"openace/internal/agent"
	"openace/internal/store"
)

// A task's live session counts once, with the task; a session outside any
// task counts on its own.
func TestBusyCountsTaskOnceAndOtherSessions(t *testing.T) {
	needsTool(t, "sleep")
	e := newEnv(t, "sleep", "30")
	ctx := context.Background()
	if n := e.srv.Busy(ctx); n != 0 {
		t.Fatalf("Busy() = %d on an idle server, want 0", n)
	}
	prod, err := e.srv.cfg.Store.CreateProduction(ctx, store.Production{Title: "p", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := e.srv.cfg.Store.CreateTasks(ctx, []store.Task{{ProductionID: prod.ID, StageID: "s", RoleID: "r", Status: "running"}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	launch := agent.Launch{Argv: []string{"sleep", "30"}}
	pid := e.profile(t, "claude")
	rec := func(id string) store.SessionRecord {
		return store.SessionRecord{ID: id, ProfileID: pid, AgentID: "claude", Dir: dir}
	}
	if _, err := e.srv.run(rec("s-task"), launch, runAs{task: tasks[0].ID}); err != nil {
		t.Fatal(err)
	}
	if n := e.srv.Busy(ctx); n != 1 {
		t.Fatalf("Busy() = %d with one running task and its session, want 1", n)
	}
	if _, err := e.srv.run(rec("s-free"), launch, runAs{}); err != nil {
		t.Fatal(err)
	}
	if n := e.srv.Busy(ctx); n != 2 {
		t.Fatalf("Busy() = %d with a task plus a non-task session, want 2", n)
	}
}
