package store_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"openace/internal/catalog"
	"openace/internal/store"
	"openace/internal/tools/image"
)

// A Plan 2 database (user_version 2) opens with every later migration
// applied: its production keeps its template, gets no image engine, and
// the Plan 3 seeds succeed on it.
func TestUpgradeFromPlan2Database(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "openace.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range store.Migrations[:2] {
		if _, err := db.Exec(m); err != nil {
			t.Fatalf("migration %d: %v", i+1, err)
		}
	}
	const at = "2026-10-01T10:00:00Z"
	for _, q := range []string{
		`PRAGMA user_version=2`,
		`INSERT INTO profiles (id, name, agent_id, model, effort, extra_args, created_at) VALUES ('p1','Claude','claude','opus','','[]','` + at + `')`,
		`INSERT INTO productions (id, title, brief, template_id, language, dir, status, platforms, roles, created_at)
		 VALUES ('prod1','Lebah','b','riset-naskah','id','/tmp/x','done','["tiktok"]','{"researcher":"p1"}','` + at + `')`,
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
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	p, err := st.GetProduction(ctx, "prod1")
	if err != nil {
		t.Fatal(err)
	}
	if p.TemplateID != "riset-naskah" || p.ImageEngine != "" || p.Roles["researcher"] != "p1" || p.Title != "Lebah" {
		t.Fatalf("production %+v", p)
	}
	if prof, err := st.GetProfile(ctx, "p1"); err != nil || prof.AgentID != "claude" {
		t.Fatalf("profile %+v %v", prof, err)
	}
	lib := catalog.NewLibrary(st, nil)
	if err := lib.Seed(ctx); err != nil {
		t.Fatalf("library seed: %v", err)
	}
	if _, err := lib.Team(ctx, p.TemplateID); err != nil {
		t.Fatalf("team of the old production: %v", err)
	}
	if err := st.SeedImageEngines(ctx, image.Builtins()); err != nil {
		t.Fatalf("seed image engines: %v", err)
	}
	if e, err := st.DefaultImageEngine(ctx); err != nil || e.ID == "" {
		t.Fatalf("default engine %+v %v", e, err)
	}
	// Reopening runs nothing more.
	st2, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st2.Close()
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var v int
	if err := raw.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != len(store.Migrations) {
		t.Fatalf("user_version %d, want %d (%v)", v, len(store.Migrations), err)
	}
}
