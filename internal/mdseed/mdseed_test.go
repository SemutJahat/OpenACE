package mdseed

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"openace/internal/masterdata"
	"openace/internal/store"
)

const attribution = "Source: https://vincentwei1021.github.io/mg-styles-15/ · MIT License, Copyright (c) 2026 Vincentwei1021"

func openStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestStylesDataValid(t *testing.T) {
	styles, err := Styles()
	if err != nil {
		t.Fatal(err)
	}
	if len(styles) != 15 {
		t.Fatalf("got %d styles, want 15", len(styles))
	}
	known := map[string]bool{}
	for _, a := range masterdata.ArtStyles["Motion Graphics"] {
		known[a] = true
	}
	cjk := regexp.MustCompile(`[\x{3000}-\x{303F}\x{3400}-\x{9FFF}\x{FF00}-\x{FFEF}]`)
	slugs := map[string]bool{}
	for _, s := range styles {
		if slugs[s.Slug] {
			t.Errorf("duplicate slug %s", s.Slug)
		}
		slugs[s.Slug] = true
		if err := s.Signature.Validate(); err != nil {
			t.Errorf("%s: %v", s.Slug, err)
		}
		if s.ArtStyle != s.Name || !known[s.ArtStyle] {
			t.Errorf("%s: art style %q name %q", s.Slug, s.ArtStyle, s.Name)
		}
		b, err := content.ReadFile("mg-styles-15/" + s.Poster)
		if err != nil || len(b) < 3 || b[0] != 0xFF || b[1] != 0xD8 || b[2] != 0xFF {
			t.Errorf("%s: poster missing or not a JPEG: %v", s.Slug, err)
		}
		if !strings.HasSuffix(s.Style, attribution) || !strings.Contains(s.Style, "\n## Prompt\n") {
			t.Errorf("%s: style lacks prompt heading or attribution", s.Slug)
		}
		wantVideo := "https://vincentwei1021.github.io/mg-styles-15/videos/" + s.Slug + ".mp4"
		if s.Video != wantVideo || s.Title == "" || !strings.Contains(s.Style, "Reference video: "+s.Video) {
			t.Errorf("%s: bad video %q / title %q / style reference", s.Slug, s.Video, s.Title)
		}
		if s.Summary == "" || len([]rune(s.Summary)) > 1000 {
			t.Errorf("%s: bad summary length", s.Slug)
		}
		all := s.Slug + s.Name + s.Summary + s.ArtStyle + s.Style + s.Poster + s.Signature.Typography + s.Signature.Camera
		if cjk.MatchString(all) {
			t.Errorf("%s: contains CJK text", s.Slug)
		}
	}
}

func mgStyles(t *testing.T, st *store.Store) []store.VisualStyle {
	t.Helper()
	list, err := st.ListVisualStyles(context.Background(), "", "Motion Graphics")
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestSeedVisualOnce(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	root := t.TempDir()
	n, err := SeedVisual(ctx, st, root)
	if err != nil || n != 15 {
		t.Fatalf("first seed: n=%d err=%v", n, err)
	}
	list := mgStyles(t, st)
	if len(list) != 15 {
		t.Fatalf("got %d styles", len(list))
	}
	for _, v := range list {
		if len(v.Frames) != 1 || v.Frames[0] != "01.jpg" {
			t.Errorf("%s: frames %v", v.Name, v.Frames)
		}
		if len(v.Sources) != 1 {
			t.Fatalf("%s: sources %v", v.Name, v.Sources)
		}
		src := v.Sources[0]
		if src.Key != "web:"+src.URL || !strings.HasPrefix(src.URL, "https://vincentwei1021.github.io/mg-styles-15/videos/") ||
			src.Platform != "web" || src.Creator != "Vincentwei1021" || src.Title == "" {
			t.Errorf("%s: source %+v", v.Name, src)
		}
		if _, err := os.Stat(filepath.Join(root, "visual", v.ID, "01.jpg")); err != nil {
			t.Errorf("%s: %v", v.Name, err)
		}
	}
	if list[0].Name != "Frame-by-Frame" || list[14].Name != "Variety Captions" {
		t.Errorf("order: first %q last %q", list[0].Name, list[14].Name)
	}
	if v, _ := st.GetSetting(ctx, SettingKey); v != "done" {
		t.Errorf("setting = %q", v)
	}
	n, err = SeedVisual(ctx, st, root)
	if err != nil || n != 0 {
		t.Fatalf("second seed: n=%d err=%v", n, err)
	}
	if len(mgStyles(t, st)) != 15 {
		t.Error("count changed after second seed")
	}
}

func TestSeedVisualDeletedStaysDeleted(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	root := t.TempDir()
	if _, err := SeedVisual(ctx, st, root); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteVisualStyle(ctx, mgStyles(t, st)[0].ID); err != nil {
		t.Fatal(err)
	}
	n, err := SeedVisual(ctx, st, root)
	if err != nil || n != 0 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if got := len(mgStyles(t, st)); got != 14 {
		t.Errorf("got %d styles, want 14", got)
	}
}

func TestSeedVisualSkipsDuplicate(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	_, err := st.CreateVisualStyle(ctx, store.VisualStyle{
		Name: "Mine", Family: "Motion Graphics", ArtStyle: "Cyberpunk HUD",
		SigKey: masterdata.VisualKey("Motion Graphics", "Cyberpunk HUD"),
	})
	if err != nil {
		t.Fatal(err)
	}
	n, err := SeedVisual(ctx, st, t.TempDir())
	if err != nil || n != 14 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if v, _ := st.GetSetting(ctx, SettingKey); v != "done" {
		t.Errorf("setting = %q", v)
	}
}

func TestSeedVisualRootFailure(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := SeedVisual(ctx, st, file); err == nil {
		t.Fatal("want error")
	}
	if v, _ := st.GetSetting(ctx, SettingKey); v != "" {
		t.Errorf("setting = %q, want empty", v)
	}
}
