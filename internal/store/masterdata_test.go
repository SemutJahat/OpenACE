package store_test

import (
	"errors"
	"testing"
	"time"

	"openace/internal/store"
)

func cw(name, key, sig string) store.Copywriting {
	return store.Copywriting{Name: name, Format: "hook", Source: store.SourceInfo{Key: key, Creator: "kreator-" + name}, SigKey: sig}
}

func TestCopywritingCreateDedup(t *testing.T) {
	s := openTemp(t)
	a, err := s.CreateCopywriting(ctx, cw("A", "youtube:a", "k1"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.CreateCopywriting(ctx, cw("B", "youtube:b", "k1"))
	var dup *store.DuplicateStyleError
	if !errors.As(err, &dup) || dup.ID != a.ID || dup.Name != a.Name || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("dup err %v", err)
	}
	_, err = s.CreateCopywriting(ctx, cw("C", "youtube:a", "k2"))
	var seen *store.SourceSeenError
	if !errors.As(err, &seen) || seen.Key != "youtube:a" || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("seen err %v", err)
	}
	got, ok, err := s.LookupSeen(ctx, "copywriting", "youtube:a")
	if err != nil || !ok || got.Result != "saved" || got.EntryName != a.Name || got.EntryID != a.ID {
		t.Fatalf("lookup %+v %v %v", got, ok, err)
	}
}

func TestCopywritingUpdateDeleteFreesKeys(t *testing.T) {
	s := openTemp(t)
	a, err := s.CreateCopywriting(ctx, cw("A", "youtube:a", "k1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordSeen(ctx, "copywriting", []string{"tiktok:9"}, "same", a.ID); err != nil {
		t.Fatal(err)
	}
	u, err := s.UpdateCopywriting(ctx, a.ID, "A2", "fmt")
	if err != nil || u.Name != "A2" || u.Format != "fmt" || u.UpdatedAt.Before(a.UpdatedAt) {
		t.Fatalf("update %+v %v", u, err)
	}
	if err := s.DeleteCopywriting(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"youtube:a", "tiktok:9"} {
		if _, ok, _ := s.LookupSeen(ctx, "copywriting", k); ok {
			t.Fatalf("%s still seen", k)
		}
	}
	if _, err := s.GetCopywriting(ctx, a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get %v", err)
	}
	if _, err := s.CreateCopywriting(ctx, cw("N", "youtube:a", "k1")); err != nil {
		t.Fatalf("recreate: %v", err)
	}
}

func TestListCopywritingsSearch(t *testing.T) {
	s := openTemp(t)
	for _, c := range []store.Copywriting{cw("Alpha", "youtube:1", "s1"), cw("Beta", "youtube:2", "s2"), cw("Gamma", "youtube:3", "s3")} {
		if _, err := s.CreateCopywriting(ctx, c); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	all, err := s.ListCopywritings(ctx, "")
	if err != nil || len(all) != 3 || all[0].Name != "Gamma" || all[2].Name != "Alpha" {
		t.Fatalf("all %+v %v", all, err)
	}
	if l, _ := s.ListCopywritings(ctx, "alph"); len(l) != 1 || l[0].Name != "Alpha" {
		t.Fatalf("name %+v", l)
	}
	if l, _ := s.ListCopywritings(ctx, "kreator-Beta"); len(l) != 1 || l[0].Name != "Beta" {
		t.Fatalf("creator %+v", l)
	}
}

func vs(name, family, sig string, keys ...string) store.VisualStyle {
	v := store.VisualStyle{Name: name, Family: family, ArtStyle: "x", SigKey: sig, Frames: []string{"f1.png"}}
	for _, k := range keys {
		v.Sources = append(v.Sources, store.SourceInfo{Key: k, Title: "t" + k})
	}
	return v
}

func TestVisualStyleCreateDedupAndDelete(t *testing.T) {
	s := openTemp(t)
	a, err := s.CreateVisualStyle(ctx, vs("S1", "3D & CGI", "v1", "youtube:x", "upload:h"))
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Sources) != 2 {
		t.Fatalf("sources %+v", a.Sources)
	}
	// A source held by a style with a shot pattern is seen.
	if _, err := s.CreateVisualStyle(ctx, patterned("P", "pv", "upload:p")); err != nil {
		t.Fatal(err)
	}
	_, err = s.CreateVisualStyle(ctx, vs("S2", "2D & Anime", "v2", "upload:p"))
	var seen *store.SourceSeenError
	if !errors.As(err, &seen) || seen.Key != "upload:p" {
		t.Fatalf("seen %v", err)
	}
	_, err = s.CreateVisualStyle(ctx, vs("S3", "2D & Anime", "v1", "youtube:z"))
	var dup *store.DuplicateStyleError
	if !errors.As(err, &dup) || dup.Name != "S1" {
		t.Fatalf("dup %v", err)
	}
	if _, err := s.CreateVisualStyle(ctx, vs("S4", "2D & Anime", "v4", "youtube:q")); err != nil {
		t.Fatal(err)
	}
	if l, err := s.ListVisualStyles(ctx, "", "3D & CGI"); err != nil || len(l) != 1 || l[0].ID != a.ID || len(l[0].Sources) != 2 || len(l[0].Frames) != 1 {
		t.Fatalf("family %+v %v", l, err)
	}
	if l, _ := s.ListVisualStyles(ctx, "", ""); len(l) != 3 {
		t.Fatalf("all %+v", l)
	}
	u, err := s.UpdateVisualStyle(ctx, a.ID, "S1b", "sum", "sty")
	if err != nil || u.Name != "S1b" || u.Summary != "sum" || u.Style != "sty" {
		t.Fatalf("update %+v %v", u, err)
	}
	if err := s.DeleteVisualStyle(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"youtube:x", "upload:h"} {
		if _, ok, _ := s.LookupSeen(ctx, "visual", k); ok {
			t.Fatalf("%s still seen", k)
		}
	}
	if _, err := s.CreateVisualStyle(ctx, vs("S5", "3D & CGI", "v1", "youtube:x", "upload:h")); err != nil {
		t.Fatalf("recreate %v", err)
	}
}

func TestRunningJobKeys(t *testing.T) {
	s := openTemp(t)
	p, err := s.CreateProduction(ctx, store.Production{Title: "j", Kind: "visual", Status: "running"})
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := s.CreateTasks(ctx, []store.Task{{ProductionID: p.ID, Status: "running"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddJobSources(ctx, p.ID, "visual", []string{"youtube:k"}); err != nil {
		t.Fatal(err)
	}
	m, err := s.RunningJobKeys(ctx, "visual")
	if err != nil || !m["youtube:k"] {
		t.Fatalf("running %v %v", m, err)
	}
	if m, _ := s.RunningJobKeys(ctx, "copywriting"); m["youtube:k"] {
		t.Fatal("copywriting sees visual key")
	}
	tk := tasks[0]
	tk.Status = "failed"
	if err := s.UpdateTask(ctx, tk); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.RunningJobKeys(ctx, "visual"); m["youtube:k"] {
		t.Fatal("failed task still counted")
	}
}

func TestProductionKindDefault(t *testing.T) {
	s := openTemp(t)
	a, _ := s.CreateProduction(ctx, store.Production{Title: "a"})
	b, _ := s.CreateProduction(ctx, store.Production{Title: "b", Kind: "visual"})
	ga, _ := s.GetProduction(ctx, a.ID)
	gb, _ := s.GetProduction(ctx, b.ID)
	if ga.Kind != "content" || gb.Kind != "visual" || a.Kind != "content" {
		t.Fatalf("kinds %q %q %q", a.Kind, ga.Kind, gb.Kind)
	}
}

func patterned(name, sig string, keys ...string) store.VisualStyle {
	v := vs(name, "Motion Graphics", sig, keys...)
	v.ShotPattern = true
	return v
}

func TestPatternedStylesShareALook(t *testing.T) {
	s := openTemp(t)
	a, err := s.CreateVisualStyle(ctx, patterned("P1", "mg|flat", "youtube:p1"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateVisualStyle(ctx, patterned("P2", "mg|flat", "youtube:p2"))
	if err != nil {
		t.Fatal(err)
	}
	if a.SigKey != "mg|flat|pattern:"+a.ID || b.SigKey != "mg|flat|pattern:"+b.ID || !a.ShotPattern {
		t.Fatalf("keys %q %q", a.SigKey, b.SigKey)
	}
	if _, err := s.CreateVisualStyle(ctx, vs("U1", "Motion Graphics", "mg|flat", "youtube:u1")); err != nil {
		t.Fatalf("first unpatterned: %v", err)
	}
	_, err = s.CreateVisualStyle(ctx, vs("U2", "Motion Graphics", "mg|flat", "youtube:u2"))
	var dup *store.DuplicateStyleError
	if !errors.As(err, &dup) || dup.Name != "U1" {
		t.Fatalf("dup %v", err)
	}
	got, err := s.GetVisualStyle(ctx, a.ID)
	if err != nil || !got.ShotPattern {
		t.Fatalf("read back %+v %v", got, err)
	}
}

func TestStaleSeenIsNotSeen(t *testing.T) {
	s := openTemp(t)
	u, err := s.CreateVisualStyle(ctx, vs("U", "Motion Graphics", "mg|flat", "youtube:a"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.LookupSeen(ctx, "visual", "youtube:a"); ok || err != nil {
		t.Fatalf("saved onto unpatterned counts as seen: %v %v", ok, err)
	}
	if err := s.RecordSeen(ctx, "visual", []string{"youtube:b"}, "same", u.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.LookupSeen(ctx, "visual", "youtube:b"); ok {
		t.Fatal("same as unpatterned counts as seen")
	}
	p, err := s.CreateVisualStyle(ctx, patterned("P", "mg|flat", "youtube:a", "youtube:b"))
	if err != nil {
		t.Fatalf("patterned save over stale rows: %v", err)
	}
	sn, ok, err := s.LookupSeen(ctx, "visual", "youtube:a")
	if !ok || err != nil || sn.EntryID != p.ID {
		t.Fatalf("seen after save %+v %v %v", sn, ok, err)
	}
	old, err := s.GetVisualStyle(ctx, u.ID)
	if err != nil {
		t.Fatalf("old style gone: %v", err)
	}
	if len(old.Sources) != 0 {
		t.Fatalf("old style still lists %+v", old.Sources)
	}
	_, err = s.CreateVisualStyle(ctx, patterned("P2", "mg|flat", "youtube:a"))
	var seen *store.SourceSeenError
	if !errors.As(err, &seen) || seen.Key != "youtube:a" {
		t.Fatalf("seen %v", err)
	}
	// Copywriting keeps its rule: a seen row always counts.
	if err := s.RecordSeen(ctx, "copywriting", []string{"youtube:c"}, "same", "nope"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.LookupSeen(ctx, "copywriting", "youtube:c"); !ok {
		t.Fatal("copywriting seen row ignored")
	}
}

func TestUpdateKeepsPattern(t *testing.T) {
	s := openTemp(t)
	p, err := s.CreateVisualStyle(ctx, patterned("P", "mg|flat", "youtube:a"))
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.UpdateVisualStyle(ctx, p.ID, "P2", "sum", "no heading now")
	if err != nil || !u.ShotPattern || u.SigKey != p.SigKey {
		t.Fatalf("update %+v %v", u, err)
	}
}

func TestOldStylesAreUnpatterned(t *testing.T) {
	s := openTemp(t)
	v, err := s.CreateVisualStyle(ctx, vs("U", "Motion Graphics", "mg|flat", "youtube:a"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetVisualStyle(ctx, v.ID)
	if err != nil || got.ShotPattern || got.SigKey != "mg|flat" {
		t.Fatalf("%+v %v", got, err)
	}
}
