package store_test

import (
	"reflect"
	"testing"

	"openace/internal/store"
)

// fillProduction creates a production of template with a row in every table
// that points at a production or a task, and returns it.
func fillProduction(t *testing.T, s *store.Store, template, dir, tag string) store.Production {
	t.Helper()
	p, err := s.CreateProduction(ctx, store.Production{Title: tag, TemplateID: template, Dir: dir, Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"s-" + tag, "d-" + tag} {
		if err := s.PutSession(ctx, store.SessionRecord{ID: id, AgentID: "claude", State: "exited"}); err != nil {
			t.Fatal(err)
		}
	}
	tasks, err := s.CreateTasks(ctx, []store.Task{
		{ProductionID: p.ID, StageID: "clone", RoleID: "cloner", Status: "done", SessionID: "s-" + tag},
		{ProductionID: p.ID, StageID: "edit", RoleID: "editor", Status: "pending"},
	})
	if err != nil {
		t.Fatal(err)
	}
	tk := tasks[0].ID
	if err := s.AddTaskEvent(ctx, store.TaskEvent{TaskID: tk, Kind: "status", Text: "done"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutArtifact(ctx, store.Artifact{ProductionID: p.ID, TaskID: tk, Path: "source/a.md"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddImageLog(ctx, store.ImageLog{ProductionID: p.ID, TaskID: tk, EngineID: "e", Prompt: "p", Out: "o.png"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutDirector(ctx, store.Director{ProductionID: p.ID, SessionID: "d-" + tag, ProfileID: "p1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddChatMessage(ctx, store.ChatMessage{ProductionID: p.ID, Author: "owner", Text: "hai"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: p.ID, Privacy: "private", Status: "done"}); err != nil {
		t.Fatal(err)
	}
	if err := s.LockProductionAsset(ctx, p.ID, "asset-"+tag, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.AddJobSources(ctx, p.ID, "copywriting", []string{"youtube:" + tag}); err != nil {
		t.Fatal(err)
	}
	c := cw("C"+tag, "youtube:c"+tag, "sig-"+tag)
	c.ProductionID = p.ID
	if _, err := s.CreateCopywriting(ctx, c); err != nil {
		t.Fatal(err)
	}
	return p
}

// rowsOf counts the rows that belong to production id, per table.
func rowsOf(s *store.Store, id string) map[string]int {
	return map[string]int{
		"productions":            s.Count(`SELECT COUNT(*) FROM productions WHERE id=?`, id),
		"tasks":                  s.Count(`SELECT COUNT(*) FROM tasks WHERE production_id=?`, id),
		"task_events":            s.Count(`SELECT COUNT(*) FROM task_events e JOIN tasks t ON t.id=e.task_id WHERE t.production_id=?`, id),
		"artifacts":              s.Count(`SELECT COUNT(*) FROM artifacts WHERE production_id=?`, id),
		"image_log":              s.Count(`SELECT COUNT(*) FROM image_log WHERE production_id=?`, id),
		"directors":              s.Count(`SELECT COUNT(*) FROM directors WHERE production_id=?`, id),
		"chat_messages":          s.Count(`SELECT COUNT(*) FROM chat_messages WHERE production_id=?`, id),
		"youtube_uploads":        s.Count(`SELECT COUNT(*) FROM youtube_uploads WHERE production_id=?`, id),
		"production_assets":      s.Count(`SELECT COUNT(*) FROM production_assets WHERE production_id=?`, id),
		"masterdata_job_sources": s.Count(`SELECT COUNT(*) FROM masterdata_job_sources WHERE production_id=?`, id),
	}
}

func TestDeleteProductionsByTemplate(t *testing.T) {
	s := openTemp(t)
	a := fillProduction(t, s, "clone-reproduce", "/prod/a", "a")
	b := fillProduction(t, s, "clone-reproduce", "/prod/b", "b")
	keep := fillProduction(t, s, "judul-ke-video", "/prod/keep", "keep")
	keepBefore := rowsOf(s, keep.ID)
	for table, n := range keepBefore {
		if n == 0 {
			t.Fatalf("fixture has no rows in %s", table)
		}
	}

	dirs, err := s.DeleteProductionsByTemplate(ctx, "clone-reproduce")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(dirs, []string{"/prod/a", "/prod/b"}) {
		t.Fatalf("dirs %v", dirs)
	}
	for _, p := range []store.Production{a, b} {
		for table, n := range rowsOf(s, p.ID) {
			if n != 0 {
				t.Errorf("%s: %d rows left in %s", p.Title, n, table)
			}
		}
	}
	if got := rowsOf(s, keep.ID); !reflect.DeepEqual(got, keepBefore) {
		t.Errorf("other productions changed: %v, before %v", got, keepBefore)
	}
	// Sessions of the deleted tasks and directors go; the other production's stay.
	for id, want := range map[string]int{"s-a": 0, "d-a": 0, "s-b": 0, "d-b": 0, "s-keep": 1, "d-keep": 1} {
		if n := s.Count(`SELECT COUNT(*) FROM sessions WHERE id=?`, id); n != want {
			t.Errorf("sesi %s: %d, mau %d", id, n, want)
		}
	}
	// Master data keeps its rows; the UI already shows a missing production.
	if n := s.Count(`SELECT COUNT(*) FROM copywritings WHERE production_id IN (?,?,?)`, a.ID, b.ID, keep.ID); n != 3 {
		t.Errorf("copywriting terhapus: %d", n)
	}

	dirs, err = s.DeleteProductionsByTemplate(ctx, "clone-reproduce")
	if err != nil || len(dirs) != 0 {
		t.Fatalf("kedua kali: %v %v", dirs, err)
	}
	if _, err := s.DeleteProductionsByTemplate(ctx, ""); err == nil {
		t.Fatal("an empty template must be rejected")
	}
	if got := rowsOf(s, keep.ID); !reflect.DeepEqual(got, keepBefore) {
		t.Errorf("other productions changed: %v", got)
	}
}

// A session still used by another production's task stays.
func TestDeleteProductionsKeepsSharedSession(t *testing.T) {
	s := openTemp(t)
	a := fillProduction(t, s, "clone-reproduce", "/prod/a", "a")
	keep := fillProduction(t, s, "judul-ke-video", "/prod/keep", "keep")
	if _, err := s.CreateTasks(ctx, []store.Task{{ProductionID: keep.ID, StageID: "x", RoleID: "editor", Status: "done", SessionID: "s-a"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteProductionsByTemplate(ctx, "clone-reproduce"); err != nil {
		t.Fatal(err)
	}
	if n := s.Count(`SELECT COUNT(*) FROM sessions WHERE id='s-a'`); n != 1 {
		t.Fatalf("sesi bersama terhapus")
	}
	if n := s.Count(`SELECT COUNT(*) FROM tasks WHERE production_id=?`, a.ID); n != 0 {
		t.Fatalf("tasks left: %d", n)
	}
}

// Every table pointing at a production or a task is either cleaned by
// DeleteProductionsByTemplate or knowingly left alone. A new table fails
// here until it is sorted into one of the two lists.
func TestDeleteProductionsCoversSchema(t *testing.T) {
	s := openTemp(t)
	cleaned := []string{"artifacts", "chat_messages", "directors", "image_log", "masterdata_job_sources",
		"production_assets", "task_events", "tasks", "youtube_uploads"}
	// Master data and plans: the code already treats a missing production.
	kept := []string{"content_plans", "copywritings", "plan_items", "visual_styles"}
	known := map[string]bool{}
	for _, n := range append(cleaned, kept...) {
		known[n] = true
	}
	for _, col := range []string{"production_id", "task_id", "source_production_id"} {
		for _, table := range s.ColumnTables(col) {
			if !known[table] && table != "assets" {
				t.Errorf("table %s (column %s) is not classified yet", table, col)
			}
		}
	}
}
