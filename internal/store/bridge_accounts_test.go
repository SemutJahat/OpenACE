package store_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"openace/internal/store"
)

func bridgeIDs(t *testing.T, s *store.Store) []string {
	t.Helper()
	l, err := s.ListBridgeAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for i, a := range l {
		if a.Position != i {
			t.Fatalf("position %d at index %d", a.Position, i)
		}
		ids = append(ids, a.ID)
	}
	return ids
}

func TestBridgeAccountAddListOrder(t *testing.T) {
	s := openTemp(t)
	for _, id := range []string{"a", "b", "c"} {
		if err := s.AddBridgeAccount(ctx, id, "Label "+id); err != nil {
			t.Fatal(err)
		}
	}
	if got := bridgeIDs(t, s); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatal(got)
	}
}

func TestBridgeAccountAddExistingKeepsLabel(t *testing.T) {
	s := openTemp(t)
	s.AddBridgeAccount(ctx, "a", "First")
	s.AddBridgeAccount(ctx, "b", "Second")
	if err := s.AddBridgeAccount(ctx, "a", "Other"); err != nil {
		t.Fatal(err)
	}
	l, _ := s.ListBridgeAccounts(ctx)
	if len(l) != 2 || l[0].ID != "a" || l[0].Label != "First" {
		t.Fatalf("%+v", l)
	}
}

func TestBridgeAccountRename(t *testing.T) {
	s := openTemp(t)
	s.AddBridgeAccount(ctx, "a", "First")
	if err := s.RenameBridgeAccount(ctx, "a", "Renamed"); err != nil {
		t.Fatal(err)
	}
	l, _ := s.ListBridgeAccounts(ctx)
	if l[0].Label != "Renamed" {
		t.Fatalf("%+v", l)
	}
	if err := s.RenameBridgeAccount(ctx, "nope", "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestBridgeAccountReorder(t *testing.T) {
	s := openTemp(t)
	for _, id := range []string{"a", "b", "c"} {
		s.AddBridgeAccount(ctx, id, id)
	}
	if err := s.ReorderBridgeAccounts(ctx, []string{"c", "a", "b"}); err != nil {
		t.Fatal(err)
	}
	if got := bridgeIDs(t, s); !reflect.DeepEqual(got, []string{"c", "a", "b"}) {
		t.Fatal(got)
	}
	for _, bad := range [][]string{{"a", "b"}, {"a", "b", "c", "d"}, {"a", "a", "b"}, {"a", "b", "x"}} {
		if err := s.ReorderBridgeAccounts(ctx, bad); !errors.Is(err, store.ErrBadOrder) {
			t.Fatalf("%v: %v", bad, err)
		}
	}
	if got := bridgeIDs(t, s); !reflect.DeepEqual(got, []string{"c", "a", "b"}) {
		t.Fatal("order changed by a bad reorder:", got)
	}
}

func TestBridgeAccountDelete(t *testing.T) {
	s := openTemp(t)
	for _, id := range []string{"a", "b", "c"} {
		s.AddBridgeAccount(ctx, id, id)
	}
	if err := s.DeleteBridgeAccount(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if got := bridgeIDs(t, s); !reflect.DeepEqual(got, []string{"a", "c"}) {
		t.Fatal(got)
	}
	s.AddBridgeAccount(ctx, "d", "d")
	if got := bridgeIDs(t, s); !reflect.DeepEqual(got, []string{"a", "c", "d"}) {
		t.Fatal(got)
	}
}

func TestTaskWaitUntil(t *testing.T) {
	s := openTemp(t)
	p, _ := s.CreateProduction(ctx, store.Production{Title: "T", Status: "active"})
	w := time.Date(2026, 11, 28, 10, 30, 0, 123, time.UTC)
	out, err := s.CreateTasks(ctx, []store.Task{
		{ProductionID: p.ID, StageID: "a", RoleID: "r", Status: "queued", WaitUntil: &w},
		{ProductionID: p.ID, StageID: "b", RoleID: "r", Status: "queued"},
	})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.GetTask(ctx, out[0].ID)
	if a.WaitUntil == nil || !a.WaitUntil.Equal(w) {
		t.Fatalf("%v", a.WaitUntil)
	}
	b, _ := s.GetTask(ctx, out[1].ID)
	if b.WaitUntil != nil {
		t.Fatalf("%v", b.WaitUntil)
	}
	w2 := w.Add(time.Hour)
	b.WaitUntil = &w2
	a.WaitUntil = nil
	if err := s.UpdateTask(ctx, b); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateTask(ctx, a); err != nil {
		t.Fatal(err)
	}
	a, _ = s.GetTask(ctx, a.ID)
	b, _ = s.GetTask(ctx, b.ID)
	if a.WaitUntil != nil || b.WaitUntil == nil || !b.WaitUntil.Equal(w2) {
		t.Fatalf("%v %v", a.WaitUntil, b.WaitUntil)
	}
}

func TestBridgeAccountEnabled(t *testing.T) {
	s := openTemp(t)
	if err := s.AddBridgeAccount(ctx, "a", "A"); err != nil {
		t.Fatal(err)
	}
	l, err := s.ListBridgeAccounts(ctx)
	if err != nil || len(l) != 1 || !l[0].Enabled {
		t.Fatalf("new row: %+v %v", l, err)
	}
	if err := s.SetBridgeAccountEnabled(ctx, "a", false); err != nil {
		t.Fatal(err)
	}
	if l, _ = s.ListBridgeAccounts(ctx); l[0].Enabled {
		t.Fatalf("off: %+v", l)
	}
	if err := s.SetBridgeAccountEnabled(ctx, "a", true); err != nil {
		t.Fatal(err)
	}
	if l, _ = s.ListBridgeAccounts(ctx); !l[0].Enabled {
		t.Fatalf("on: %+v", l)
	}
	if err := s.SetBridgeAccountEnabled(ctx, "nobody", false); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}
