package store_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"openace/internal/store"
)

var ctx = context.Background()

func openTemp(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestProfileRoundTrip(t *testing.T) {
	s := openTemp(t)
	p, err := s.CreateProfile(ctx, store.AgentProfile{Name: "Gemini Neon", AgentID: "antigravity", Model: "gemini-4-neon", ExtraArgs: []string{"--debug"}})
	if err != nil {
		t.Fatal(err)
	}
	if p.ID == "" || p.CreatedAt.IsZero() {
		t.Fatal("ID/CreatedAt not filled", p)
	}
	got, err := s.GetProfile(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, p) {
		t.Fatalf("got %+v want %+v", got, p)
	}
	list, err := s.ListProfiles(ctx)
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	if err := s.DeleteProfile(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetProfile(ctx, p.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.DeleteProfile(ctx, p.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestUpdateProfile(t *testing.T) {
	s := openTemp(t)
	p, err := s.CreateProfile(ctx, store.AgentProfile{Name: "Old", AgentID: "antigravity", Model: "m0"})
	if err != nil {
		t.Fatal(err)
	}
	up, err := s.UpdateProfile(ctx, store.AgentProfile{ID: p.ID, Name: "New", AgentID: "claude", Model: "gemini-4-neon-high", Effort: "high", ExtraArgs: []string{"--x"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetProfile(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, up) || got.Name != "New" || got.Model != "gemini-4-neon-high" || got.Effort != "high" ||
		!reflect.DeepEqual(got.ExtraArgs, []string{"--x"}) || got.AgentID != "antigravity" || !got.CreatedAt.Equal(p.CreatedAt) {
		t.Fatalf("got %+v", got)
	}
	if _, err := s.UpdateProfile(ctx, store.AgentProfile{ID: "nope", Name: "x"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestMarkOrphansExited(t *testing.T) {
	s := openTemp(t)
	if err := s.PutSession(ctx, store.SessionRecord{ID: "a", AgentID: "claude", State: "working"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutSession(ctx, store.SessionRecord{ID: "b", AgentID: "claude", State: "exited"}); err != nil {
		t.Fatal(err)
	}
	n, err := s.MarkOrphansExited(ctx)
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	list, err := s.ListSessions(ctx)
	if err != nil || len(list) != 2 {
		t.Fatal(list, err)
	}
	for _, r := range list {
		if r.ID == "a" && (r.State != "exited" || r.EndedAt == nil || r.ExitCode != nil) {
			t.Fatalf("%+v", r)
		}
	}
}

func TestPutSessionUpsert(t *testing.T) {
	s := openTemp(t)
	code := 3
	s.PutSession(ctx, store.SessionRecord{ID: "a", AgentID: "claude", State: "working"})
	s.PutSession(ctx, store.SessionRecord{ID: "a", AgentID: "claude", State: "exited", ExitCode: &code})
	list, _ := s.ListSessions(ctx)
	if len(list) != 1 || list[0].State != "exited" || list[0].ExitCode == nil || *list[0].ExitCode != 3 {
		t.Fatalf("%+v", list)
	}
}

func TestListSessionsNewestFirstSubSecond(t *testing.T) {
	s := openTemp(t)
	base := time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC)
	for id, ts := range map[string]time.Time{"whole": base, "p05": base.Add(50 * time.Millisecond), "p1": base.Add(100 * time.Millisecond)} {
		if err := s.PutSession(ctx, store.SessionRecord{ID: id, AgentID: "x", State: "working", CreatedAt: ts}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.ListSessions(ctx)
	if err != nil || len(list) != 3 {
		t.Fatal(list, err)
	}
	if list[0].ID != "p1" || list[1].ID != "p05" || list[2].ID != "whole" {
		t.Fatalf("%v %v %v", list[0].ID, list[1].ID, list[2].ID)
	}
}
