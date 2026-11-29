package store_test

import (
	"errors"
	"testing"

	"openace/internal/store"
)

func TestCreateAndVersion(t *testing.T) {
	s := openTemp(t)
	a, err := s.CreateAsset(ctx, store.Asset{Kind: "character", Name: "Lebah", Description: "d", Status: "active", Origin: "upload", Tags: []string{"hewan"}},
		[]string{"a.png"}, map[string]string{"name": "Lebah"})
	if err != nil || a.Version != 1 || a.ID == "" {
		t.Fatalf("create: %+v %v", a, err)
	}
	a2, err := s.UpdateAssetMeta(ctx, a.ID, 1, store.Asset{Kind: "character", Name: "Lebah Madu", Description: "d2", Tags: []string{"hewan", "madu"}}, []string{"a.png"}, map[string]string{"name": "Lebah Madu"})
	if err != nil || a2.Version != 2 || a2.Name != "Lebah Madu" {
		t.Fatalf("update: %+v %v", a2, err)
	}
	v1, err := s.GetAssetVersion(ctx, a.ID, 1)
	if err != nil || v1.Meta["name"] != "Lebah" || len(v1.Files) != 1 {
		t.Fatalf("v1 changed: %+v %v", v1, err)
	}
	if _, err := s.UpdateAssetMeta(ctx, a.ID, 1, a2, nil, nil); !errors.Is(err, store.ErrAssetStale) {
		t.Fatalf("stale update: %v", err)
	}
	if _, err := s.UpdateAssetMeta(ctx, "nope", 1, a2, nil, nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	vs, _ := s.ListAssetVersions(ctx, a.ID)
	if len(vs) != 2 {
		t.Fatalf("versions: %+v", vs)
	}
	a3, err := s.AddAssetVersion(ctx, a.ID, 2, []string{"b.png"}, nil)
	if err != nil || a3.Version != 3 || a3.Name != "Lebah Madu" {
		t.Fatalf("add version: %+v %v", a3, err)
	}
}

func TestSearch(t *testing.T) {
	s := openTemp(t)
	mk := func(kind, name, desc, status string, tags ...string) store.Asset {
		a, err := s.CreateAsset(ctx, store.Asset{Kind: kind, Name: name, Description: desc, Status: status, Origin: "upload", Tags: tags}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	mk("character", "Lebah Pemberani", "tokoh utama", "active", "Hewan")
	mk("location", "Sarang", "tempat lebah tinggal", "active")
	mk("style", "Pastel", "gaya lembut", "active", "lebah-kartun")
	old := mk("logo", "Logo Lama", "", "archived")
	mk("object", "Madu", "stoples", "draft")

	n := func(f store.AssetFilter) int {
		as, err := s.ListAssets(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return len(as)
	}
	if got := n(store.AssetFilter{}); got != 4 {
		t.Fatalf("default (no archived): %d", got)
	}
	if got := n(store.AssetFilter{Query: "LEBAH"}); got != 3 {
		t.Fatalf("query name/desc/tag, case-insensitive: %d", got)
	}
	if got := n(store.AssetFilter{Kind: "character"}); got != 1 {
		t.Fatalf("kind: %d", got)
	}
	if got := n(store.AssetFilter{Tag: "hewan"}); got != 1 {
		t.Fatalf("tag: %d", got)
	}
	if got := n(store.AssetFilter{Status: "archived"}); got != 1 {
		t.Fatalf("archived: %d", got)
	}
	if got := n(store.AssetFilter{Status: "draft"}); got != 1 {
		t.Fatalf("draft: %d", got)
	}
	_ = old
	if err := s.SetAssetStatus(ctx, "nope", "active"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.SetAssetStatus(ctx, old.ID, "weird"); err == nil {
		t.Fatal("bad status accepted")
	}
}

func TestDeleteDraftsOfProduction(t *testing.T) {
	s := openTemp(t)
	mk := func(status, src string) store.Asset {
		a, err := s.CreateAsset(ctx, store.Asset{Kind: "style", Name: "x", Status: status, Origin: "role", SourceProductionID: src}, []string{"a.png"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	d1, d2 := mk("draft", "p1"), mk("draft", "p1")
	keepActive, keepOther := mk("active", "p1"), mk("draft", "p2")
	if err := s.LockProductionAsset(ctx, "p1", d1.ID, 1); err != nil {
		t.Fatal(err)
	}
	ids, err := s.DeleteDraftsOf(ctx, "p1")
	if err != nil || len(ids) != 2 || !(ids[0] == d1.ID && ids[1] == d2.ID || ids[0] == d2.ID && ids[1] == d1.ID) {
		t.Fatalf("deleted %v %v", ids, err)
	}
	for _, id := range []string{d1.ID, d2.ID} {
		if _, err := s.GetAsset(ctx, id); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("draft %s remains: %v", id, err)
		}
		if _, err := s.GetAssetVersion(ctx, id, 1); !errors.Is(err, store.ErrNotFound) {
			t.Fatal("draft version remains")
		}
	}
	for _, a := range []store.Asset{keepActive, keepOther} {
		if _, err := s.GetAsset(ctx, a.ID); err != nil {
			t.Fatalf("wrongly deleted %s: %v", a.ID, err)
		}
	}
	if l, _ := s.ListProductionAssets(ctx, "p1"); len(l) != 0 {
		t.Fatalf("locks remain: %+v", l)
	}
}

func TestLockProductionAsset(t *testing.T) {
	s := openTemp(t)
	if err := s.LockProductionAsset(ctx, "p", "a", 1); err != nil {
		t.Fatal(err)
	}
	if err := s.LockProductionAsset(ctx, "p", "a", 2); err != nil {
		t.Fatal(err)
	}
	l, err := s.ListProductionAssets(ctx, "p")
	if err != nil || len(l) != 1 || l[0].Version != 2 {
		t.Fatalf("%+v %v", l, err)
	}
}

func TestDeleteAsset(t *testing.T) {
	s := openTemp(t)
	a, err := s.CreateAsset(ctx, store.Asset{Kind: "style", Name: "x", Status: "active", Origin: "upload"}, []string{"a.png"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddAssetVersion(ctx, a.ID, 1, []string{"b.png"}, nil); err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateAsset(ctx, store.Asset{Kind: "style", Name: "y", Status: "active", Origin: "upload"}, []string{"a.png"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.LockProductionAsset(ctx, "p1", a.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAsset(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetAsset(ctx, a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("asset remains: %v", err)
	}
	for _, v := range []int{1, 2} {
		if _, err := s.GetAssetVersion(ctx, a.ID, v); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("version %d remains: %v", v, err)
		}
	}
	if l, _ := s.ListProductionAssets(ctx, "p1"); len(l) != 0 {
		t.Fatalf("locks remain: %+v", l)
	}
	if _, err := s.GetAsset(ctx, other.ID); err != nil {
		t.Fatalf("other asset deleted: %v", err)
	}
	if err := s.DeleteAsset(ctx, a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}
