package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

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
		 VALUES ('prod1','Lebah','b','carousel','id','/tmp/x','done','["tiktok"]','{"researcher":"p1"}','` + at + `')`,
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
	if p.TemplateID != "carousel" || p.ImageEngine != "" || p.Roles["researcher"] != "p1" || p.Title != "Lebah" {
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
	// Migration 7: new columns usable, old production gets empty lists.
	if len(p.SourceURLs) != 0 || p.SourceURLs == nil || p.SourceVideos == nil {
		t.Fatalf("source lists %#v %#v", p.SourceURLs, p.SourceVideos)
	}
	if a, err := st.PutArtifact(ctx, store.Artifact{ProductionID: "prod1", Path: "x", Source: store.ArtifactSource{URL: "u"}}); err != nil || a.Source.URL != "u" {
		t.Fatalf("artifact source %+v %v", a, err)
	}
	// Migration 8: review columns, directors and chat usable; migration 13:
	// a task waits on no revision.
	if ts, err := st.CreateTasks(ctx, []store.Task{{ProductionID: "prod1", Status: "queued"}}); err != nil || ts[0].ReviewRounds != 0 || ts[0].AwaitingApproval || ts[0].RetryNote != "" {
		t.Fatalf("review fields %+v %v", ts, err)
	} else if got, err := st.GetTask(ctx, ts[0].ID); err != nil || got.PendingReview != "" {
		t.Fatalf("pending review %+v %v", got, err)
	}
	if _, err := st.GetDirector(ctx, "prod1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("director %v", err)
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
	if err := raw.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != 21 || v != len(store.Migrations) {
		t.Fatalf("user_version %d, want %d (%v)", v, len(store.Migrations), err)
	}
}

// Migration 10 adds the production kind: a production from before it reads
// as content.
func TestUpgradeAddsProductionKind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "openace.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	n := len(store.Migrations) - 1
	for i, m := range store.Migrations[:n] {
		if _, err := db.Exec(m); err != nil {
			t.Fatalf("migration %d: %v", i+1, err)
		}
	}
	const at = "2026-10-01T10:00:00Z"
	for _, q := range []string{
		fmt.Sprintf(`PRAGMA user_version=%d`, n),
		`INSERT INTO productions (id, title, brief, template_id, language, dir, status, platforms, roles, created_at)
		 VALUES ('prod1','Lebah','b','carousel','id','/tmp/x','done','["tiktok"]','{}','` + at + `')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p, err := st.GetProduction(context.Background(), "prod1")
	if err != nil || p.Kind != "content" {
		t.Fatalf("kind %q %v", p.Kind, err)
	}
}

// Migration 15 drops ElevenLabs: its key and model setting are deleted and a
// Scribe transcription model is cleared; other keys and settings stay.
func TestUpgradeDropsElevenLabs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "openace.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	n := 14 // just before migration 15
	for i, m := range store.Migrations[:n] {
		if _, err := db.Exec(m); err != nil {
			t.Fatalf("migration %d: %v", i+1, err)
		}
	}
	const at = "2026-10-01T10:00:00Z"
	for _, q := range []string{
		fmt.Sprintf(`PRAGMA user_version=%d`, n),
		`INSERT INTO credentials (provider, value, updated_at) VALUES ('elevenlabs', x'01', '` + at + `'), ('gemini', x'02', '` + at + `'), ('youtube-token', x'03', '` + at + `')`,
		`INSERT INTO settings (key, value) VALUES ('tts.model', 'eleven_v3'), ('stt.model', 'scribe_v2'), ('tts.voice', 'gemini:Kore')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if _, _, err := st.GetCredential(ctx, "elevenlabs"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("elevenlabs key: %v", err)
	}
	// The gemini key is kept (migration 16 moves it into an account).
	if keys, err := st.AccountKeys(ctx, "gemini"); err != nil || len(keys) != 1 || string(keys[0].Sealed) != "\x02" {
		t.Fatalf("gemini key %+v %v", keys, err)
	}
	if v, _, err := st.GetCredential(ctx, "youtube-token"); err != nil || string(v) != "\x03" {
		t.Fatalf("youtube-token %q %v", v, err)
	}
	for k, want := range map[string]string{"tts.model": "", "stt.model": "", "tts.voice": "gemini:Kore"} {
		if v, err := st.GetSetting(ctx, k); err != nil || v != want {
			t.Fatalf("%s = %q %v, want %q", k, v, err, want)
		}
	}
	// A transcription model the owner chose that is not Scribe is kept.
	if err := st.PutSetting(ctx, "stt.model", "my-transcribe"); err != nil {
		t.Fatal(err)
	}
	st.Close()
	st, err = store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if v, _ := st.GetSetting(ctx, "stt.model"); v != "my-transcribe" {
		t.Fatalf("stt.model %q", v)
	}
}

// Migration 17 moves the gemini and openai keys into accounts labelled
// Default with the same sealed bytes; the YouTube rows stay.
func TestUpgradeMovesKeysToAccounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "openace.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	// The accounts migration is followed by the three bridge migrations and
	// the social accounts migration.
	n := len(store.Migrations) - 5
	for i, m := range store.Migrations[:n] {
		if _, err := db.Exec(m); err != nil {
			t.Fatalf("migration %d: %v", i+1, err)
		}
	}
	const at = "2026-10-01T10:00:00.000000000Z"
	for _, q := range []string{
		fmt.Sprintf(`PRAGMA user_version=%d`, n),
		`INSERT INTO credentials (provider, value, updated_at) VALUES ('gemini', x'0102', '` + at + `'),
		 ('openai', x'03', '` + at + `'), ('youtube-token', x'04', '` + at + `')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	for p, want := range map[string]string{"gemini": "\x01\x02", "openai": "\x03"} {
		l, err := st.ListAccounts(ctx, p)
		if err != nil || len(l) != 1 || l[0].Label != "Default" || l[0].Position != 0 || l[0].ID == "" ||
			l[0].UpdatedAt.Format(time.RFC3339) != "2026-10-01T10:00:00Z" || !l[0].CreatedAt.Equal(l[0].UpdatedAt) {
			t.Fatalf("%s accounts %+v %v", p, l, err)
		}
		keys, _ := st.AccountKeys(ctx, p)
		if len(keys) != 1 || string(keys[0].Sealed) != want {
			t.Fatalf("%s keys %+v", p, keys)
		}
		if _, _, err := st.GetCredential(ctx, p); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("%s still in credentials: %v", p, err)
		}
	}
	if v, _, err := st.GetCredential(ctx, "youtube-token"); err != nil || string(v) != "\x04" {
		t.Fatalf("youtube-token %q %v", v, err)
	}
}
