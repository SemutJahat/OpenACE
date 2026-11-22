package store_test

import (
	"encoding/json"
	"errors"
	"testing"

	"openace/internal/store"
)

func TestPersonaCRUD(t *testing.T) {
	s := openTemp(t)
	b, err := s.CreatePersona(ctx, store.Persona{Name: "Bravo", Identity: json.RawMessage(`{"a":1}`)})
	if err != nil || b.ID == "" {
		t.Fatal(b, err)
	}
	a, err := s.CreatePersona(ctx, store.Persona{Name: "Alfa"})
	if err != nil || string(a.Identity) != "{}" {
		t.Fatalf("%+v %v", a, err)
	}
	l, err := s.ListPersonas(ctx)
	if err != nil || len(l) != 2 || l[0].Name != "Alfa" {
		t.Fatalf("list %+v %v", l, err)
	}
	b.Name, b.Description, b.Identity = "Bravo2", "d", json.RawMessage(`{"a":2}`)
	u, err := s.UpdatePersona(ctx, b)
	if err != nil || u.Name != "Bravo2" || u.Description != "d" || string(u.Identity) != `{"a":2}` {
		t.Fatalf("update %+v %v", u, err)
	}
	if err := s.SetPersonaLogo(ctx, b.ID, "logo.png"); err != nil {
		t.Fatal(err)
	}
	g, err := s.GetPersona(ctx, b.ID)
	if err != nil || g.Logo != "logo.png" {
		t.Fatalf("get %+v %v", g, err)
	}
	if err := s.DeletePersona(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetPersona(ctx, b.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.DeletePersona(ctx, b.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.SetPersonaLogo(ctx, "nope", "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}
