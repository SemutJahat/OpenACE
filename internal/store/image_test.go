package store_test

import (
	"errors"
	"testing"

	"openace/internal/store"
)

var seedEngines = []store.ImageEngine{
	{ID: "gemini", Name: "Gemini", Kind: "api", Provider: "gemini", Model: "m", IsDefault: true},
	{ID: "codex-cli", Name: "Codex", Kind: "cli", Command: "codex {out}"},
}

func defaults(t *testing.T, s *store.Store) []string {
	t.Helper()
	l, err := s.ListImageEngines(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range l {
		if e.IsDefault {
			out = append(out, e.ID)
		}
	}
	return out
}

func TestImageEnginesSeedAndDefault(t *testing.T) {
	s := openTemp(t)
	if err := s.SeedImageEngines(ctx, seedEngines); err != nil {
		t.Fatal(err)
	}
	l, err := s.ListImageEngines(ctx)
	if err != nil || len(l) != 2 || l[0].ID != "gemini" || l[1].Command != "codex {out}" || l[0].CreatedAt.IsZero() {
		t.Fatalf("list %+v %v", l, err)
	}
	if d := defaults(t, s); len(d) != 1 || d[0] != "gemini" {
		t.Fatalf("defaults %v", d)
	}
	// Owner edits survive a reseed.
	e := l[0]
	e.Model = "edited"
	if err := s.PutImageEngine(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDefaultImageEngine(ctx, "codex-cli"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteImageEngine(ctx, "gemini"); err != nil {
		t.Fatal(err)
	}
	// The deleted built-in comes back, but not as a second default.
	if err := s.SeedImageEngines(ctx, seedEngines); err != nil {
		t.Fatal(err)
	}
	if d := defaults(t, s); len(d) != 1 || d[0] != "codex-cli" {
		t.Fatalf("defaults after reseed %v", d)
	}
	g, err := s.GetImageEngine(ctx, "gemini")
	if err != nil || g.Model != "m" {
		t.Fatalf("gemini %+v %v", g, err)
	}
	def, err := s.DefaultImageEngine(ctx)
	if err != nil || def.ID != "codex-cli" {
		t.Fatalf("default %+v %v", def, err)
	}
}

func TestImageEnginePutKeepsDefaultFlag(t *testing.T) {
	s := openTemp(t)
	if err := s.SeedImageEngines(ctx, seedEngines); err != nil {
		t.Fatal(err)
	}
	// Put never changes which engine is the default.
	if err := s.PutImageEngine(ctx, store.ImageEngine{ID: "gemini", Name: "G2", Kind: "api", Provider: "gemini"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutImageEngine(ctx, store.ImageEngine{ID: "new", Name: "N", Kind: "api", Provider: "openai", BaseURL: "http://x", IsDefault: true}); err != nil {
		t.Fatal(err)
	}
	if d := defaults(t, s); len(d) != 1 || d[0] != "gemini" {
		t.Fatalf("defaults %v", d)
	}
	n, err := s.GetImageEngine(ctx, "new")
	if err != nil || n.BaseURL != "http://x" || n.Provider != "openai" {
		t.Fatalf("new %+v %v", n, err)
	}
	g, _ := s.GetImageEngine(ctx, "gemini")
	if g.Name != "G2" {
		t.Fatalf("gemini %+v", g)
	}
}

// TestReplaceImageEngineCommand: only a command still equal to the old one
// is replaced, so an owner's edit is kept.
func TestReplaceImageEngineCommand(t *testing.T) {
	s := openTemp(t)
	if err := s.SeedImageEngines(ctx, []store.ImageEngine{{ID: "cli", Name: "C", Kind: "cli", Command: "old {prompt}"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceImageEngineCommand(ctx, "cli", "old {prompt}", "new -- {prompt}"); err != nil {
		t.Fatal(err)
	}
	if e, _ := s.GetImageEngine(ctx, "cli"); e.Command != "new -- {prompt}" {
		t.Fatalf("not replaced: %q", e.Command)
	}
	if err := s.ReplaceImageEngineCommand(ctx, "cli", "old {prompt}", "newer {prompt}"); err != nil {
		t.Fatal(err)
	}
	if e, _ := s.GetImageEngine(ctx, "cli"); e.Command != "new -- {prompt}" {
		t.Fatalf("edited command overwritten: %q", e.Command)
	}
	if err := s.ReplaceImageEngineCommand(ctx, "missing", "a", "b"); err != nil {
		t.Fatalf("missing engine: %v", err)
	}
}

// TestReplaceImageEngineName: only a name still equal to the old one is
// replaced, so an owner's rename is kept.
func TestReplaceImageEngineName(t *testing.T) {
	s := openTemp(t)
	if err := s.SeedImageEngines(ctx, []store.ImageEngine{{ID: "b", Name: "Old", Kind: "api", Provider: "openai"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceImageEngineName(ctx, "b", "Old", "New"); err != nil {
		t.Fatal(err)
	}
	if e, _ := s.GetImageEngine(ctx, "b"); e.Name != "New" {
		t.Fatalf("not replaced: %q", e.Name)
	}
	if err := s.ReplaceImageEngineName(ctx, "b", "Old", "Newer"); err != nil {
		t.Fatal(err)
	}
	if e, _ := s.GetImageEngine(ctx, "b"); e.Name != "New" {
		t.Fatalf("edited name overwritten: %q", e.Name)
	}
	if err := s.ReplaceImageEngineName(ctx, "missing", "a", "b"); err != nil {
		t.Fatalf("missing engine: %v", err)
	}
}

func TestDeleteDefaultImageEngineRefused(t *testing.T) {
	s := openTemp(t)
	if err := s.SeedImageEngines(ctx, seedEngines); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteImageEngine(ctx, "gemini"); !errors.Is(err, store.ErrDefaultImageEngine) {
		t.Fatalf("delete default: %v", err)
	}
	if err := s.DeleteImageEngine(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
	if err := s.SetDefaultImageEngine(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("default missing: %v", err)
	}
	if d := defaults(t, s); len(d) != 1 || d[0] != "gemini" {
		t.Fatalf("defaults %v", d)
	}
	if _, err := s.GetImageEngine(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get missing: %v", err)
	}
}

func TestNoDefaultImageEngine(t *testing.T) {
	s := openTemp(t)
	if _, err := s.DefaultImageEngine(ctx); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("err %v", err)
	}
}

func TestImageLogRoundTrip(t *testing.T) {
	s := openTemp(t)
	for _, prompt := range []string{"satu", "dua"} {
		if err := s.AddImageLog(ctx, store.ImageLog{ProductionID: "p1", TaskID: "t1", EngineID: "gemini", Model: "m",
			Prompt: prompt, Refs: []string{"refs/a.png"}, Size: "1080x1920", Out: "visual/a.png"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddImageLog(ctx, store.ImageLog{ProductionID: "p2", EngineID: "x", Prompt: "lain", Out: "o.png"}); err != nil {
		t.Fatal(err)
	}
	l, err := s.ListImageLog(ctx, "p1")
	if err != nil || len(l) != 2 || l[0].Prompt != "satu" || l[1].Prompt != "dua" || l[0].ID == "" ||
		len(l[0].Refs) != 1 || l[0].Refs[0] != "refs/a.png" || l[0].CreatedAt.IsZero() || l[0].TaskID != "t1" {
		t.Fatalf("log %+v %v", l, err)
	}
	l, _ = s.ListImageLog(ctx, "p2")
	if len(l) != 1 || l[0].Refs == nil {
		t.Fatalf("p2 %+v", l)
	}
	l, _ = s.ListImageLog(ctx, "none")
	if l == nil || len(l) != 0 {
		t.Fatalf("none %+v", l)
	}
}
