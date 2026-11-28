package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func accountsStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func labels(t *testing.T, s *Store, provider string) []string {
	t.Helper()
	l, err := s.ListAccounts(context.Background(), provider)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for i, a := range l {
		if a.Position != i || a.Provider != provider {
			t.Fatalf("account %+v at %d", a, i)
		}
		out = append(out, a.Label)
	}
	return out
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestAccountsCreateListOrder(t *testing.T) {
	s, ctx := accountsStore(t), context.Background()
	a, err := s.CreateAccount(ctx, "gemini", "Default", []byte("k1"))
	if err != nil || a.ID == "" || a.Label != "Default" || a.Position != 0 || a.CreatedAt.IsZero() {
		t.Fatalf("%+v %v", a, err)
	}
	b, _ := s.CreateAccount(ctx, "gemini", "Project B", []byte("k2"))
	if _, err := s.CreateAccount(ctx, "openai", "Default", []byte("o1")); err != nil {
		t.Fatal(err)
	}
	if got := labels(t, s, "gemini"); !eq(got, []string{"Default", "Project B"}) {
		t.Fatalf("labels %v", got)
	}
	keys, err := s.AccountKeys(ctx, "gemini")
	if err != nil || len(keys) != 2 || keys[0].ID != a.ID || string(keys[0].Sealed) != "k1" || keys[1].ID != b.ID || string(keys[1].Sealed) != "k2" {
		t.Fatalf("keys %+v %v", keys, err)
	}
	if l, _ := s.ListAccounts(ctx, "nope"); len(l) != 0 {
		t.Fatalf("other provider %+v", l)
	}
}

func TestAccountLabelUniqueIgnoringCase(t *testing.T) {
	s, ctx := accountsStore(t), context.Background()
	s.CreateAccount(ctx, "gemini", "Default", []byte("k1"))
	if _, err := s.CreateAccount(ctx, "gemini", "default", []byte("k2")); !errors.Is(err, ErrLabelTaken) {
		t.Fatalf("got %v", err)
	}
	// Another provider may use the same label.
	if _, err := s.CreateAccount(ctx, "openai", "Default", []byte("o")); err != nil {
		t.Fatal(err)
	}
	b, _ := s.CreateAccount(ctx, "gemini", "B", []byte("k2"))
	l := "DEFAULT"
	if err := s.UpdateAccount(ctx, "gemini", b.ID, &l, nil); !errors.Is(err, ErrLabelTaken) {
		t.Fatalf("rename got %v", err)
	}
	// Renaming to itself in another case is fine.
	l = "b"
	if err := s.UpdateAccount(ctx, "gemini", b.ID, &l, nil); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateAccountPartial(t *testing.T) {
	s, ctx := accountsStore(t), context.Background()
	a, _ := s.CreateAccount(ctx, "gemini", "Default", []byte("k1"))
	l := "Main"
	if err := s.UpdateAccount(ctx, "gemini", a.ID, &l, nil); err != nil {
		t.Fatal(err)
	}
	keys, _ := s.AccountKeys(ctx, "gemini")
	if string(keys[0].Sealed) != "k1" || !eq(labels(t, s, "gemini"), []string{"Main"}) {
		t.Fatalf("label only: %+v", keys)
	}
	if err := s.UpdateAccount(ctx, "gemini", a.ID, nil, []byte("k9")); err != nil {
		t.Fatal(err)
	}
	keys, _ = s.AccountKeys(ctx, "gemini")
	if string(keys[0].Sealed) != "k9" || !eq(labels(t, s, "gemini"), []string{"Main"}) {
		t.Fatalf("value only: %+v", keys)
	}
	if err := s.UpdateAccount(ctx, "openai", a.ID, &l, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong provider: %v", err)
	}
	if err := s.UpdateAccount(ctx, "gemini", "nope", nil, []byte("x")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}

func TestDeleteAccountRenumbers(t *testing.T) {
	s, ctx := accountsStore(t), context.Background()
	a, _ := s.CreateAccount(ctx, "gemini", "A", []byte("1"))
	s.CreateAccount(ctx, "gemini", "B", []byte("2"))
	s.CreateAccount(ctx, "gemini", "C", []byte("3"))
	if err := s.DeleteAccount(ctx, "gemini", a.ID); err != nil {
		t.Fatal(err)
	}
	if got := labels(t, s, "gemini"); !eq(got, []string{"B", "C"}) {
		t.Fatalf("labels %v", got)
	}
	if err := s.DeleteAccount(ctx, "gemini", a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("again: %v", err)
	}
	// A new account goes after the others.
	s.CreateAccount(ctx, "gemini", "D", []byte("4"))
	if got := labels(t, s, "gemini"); !eq(got, []string{"B", "C", "D"}) {
		t.Fatalf("labels %v", got)
	}
	if err := s.DeleteAccounts(ctx, "gemini"); err != nil {
		t.Fatal(err)
	}
	if got := labels(t, s, "gemini"); len(got) != 0 {
		t.Fatalf("left %v", got)
	}
}

func TestReorderAccountsExactSet(t *testing.T) {
	s, ctx := accountsStore(t), context.Background()
	a, _ := s.CreateAccount(ctx, "gemini", "A", []byte("1"))
	b, _ := s.CreateAccount(ctx, "gemini", "B", []byte("2"))
	c, _ := s.CreateAccount(ctx, "gemini", "C", []byte("3"))
	o, _ := s.CreateAccount(ctx, "openai", "O", []byte("o"))
	for name, ids := range map[string][]string{
		"missing":   {a.ID, b.ID},
		"extra":     {a.ID, b.ID, c.ID, "nope"},
		"duplicate": {a.ID, b.ID, b.ID},
		"other":     {a.ID, b.ID, o.ID},
		"empty":     {},
	} {
		if err := s.ReorderAccounts(ctx, "gemini", ids); !errors.Is(err, ErrBadOrder) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := s.ReorderAccounts(ctx, "gemini", []string{c.ID, a.ID, b.ID}); err != nil {
		t.Fatal(err)
	}
	if got := labels(t, s, "gemini"); !eq(got, []string{"C", "A", "B"}) {
		t.Fatalf("labels %v", got)
	}
}

func TestReplaceFirstAccount(t *testing.T) {
	s, ctx := accountsStore(t), context.Background()
	id, err := s.ReplaceFirstAccount(ctx, "gemini", []byte("k1"))
	if err != nil || id == "" || !eq(labels(t, s, "gemini"), []string{"Default"}) {
		t.Fatalf("create: %q %v", id, err)
	}
	s.CreateAccount(ctx, "gemini", "B", []byte("k2"))
	id2, err := s.ReplaceFirstAccount(ctx, "gemini", []byte("k9"))
	if err != nil || id2 != id {
		t.Fatalf("replace: %q %v", id2, err)
	}
	keys, _ := s.AccountKeys(ctx, "gemini")
	if len(keys) != 2 || string(keys[0].Sealed) != "k9" || string(keys[1].Sealed) != "k2" {
		t.Fatalf("keys %+v", keys)
	}
}
