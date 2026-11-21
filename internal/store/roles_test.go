package store_test

import (
	"encoding/json"
	"errors"
	"testing"

	"openace/internal/store"
)

func TestRolesCRUDUpsert(t *testing.T) {
	s := openTemp(t)
	if err := s.PutRole(ctx, store.Doc{ID: "b", Data: json.RawMessage(`{"id":"b","name":"B"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutRole(ctx, store.Doc{ID: "a", Data: json.RawMessage(`{"id":"a","name":"A"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutRole(ctx, store.Doc{ID: "b", Data: json.RawMessage(`{"id":"b","name":"B2"}`)}); err != nil {
		t.Fatal(err)
	}
	l, err := s.ListRoles(ctx)
	if err != nil || len(l) != 2 || l[0].ID != "b" {
		t.Fatalf("list %v %v", l, err)
	}
	got, err := s.GetRole(ctx, "b")
	if err != nil || string(got.Data) != `{"id":"b","name":"B2"}` {
		t.Fatalf("get %s %v", got.Data, err)
	}
	if _, err := s.GetRole(ctx, "zz"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := s.DeleteRole(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRole(ctx, "b"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestTeamsCRUDAndRoleInUse(t *testing.T) {
	s := openTemp(t)
	team := `{"id":"t1","name":"T","stages":[{"id":"s","role":"researcher","after":[]}]}`
	if err := s.PutTeam(ctx, store.Doc{ID: "t1", Data: json.RawMessage(team)}); err != nil {
		t.Fatal(err)
	}
	if in, err := s.RoleInUse(ctx, "researcher"); err != nil || !in {
		t.Fatalf("researcher in use: %v %v", in, err)
	}
	if in, err := s.RoleInUse(ctx, "narrator"); err != nil || in {
		t.Fatalf("narrator not in use: %v %v", in, err)
	}
	if l, err := s.ListTeams(ctx); err != nil || len(l) != 1 {
		t.Fatalf("list %v %v", l, err)
	}
	if _, err := s.GetTeam(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := s.DeleteTeam(ctx, "t1"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTeam(ctx, "t1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestProductionImageEngineRoundTrip(t *testing.T) {
	s := openTemp(t)
	p, err := s.CreateProduction(ctx, store.Production{Title: "T", Status: "active", ImageEngine: "codex-cli"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetProduction(ctx, p.ID)
	if err != nil || got.ImageEngine != "codex-cli" {
		t.Fatalf("got %+v %v", got, err)
	}
}
