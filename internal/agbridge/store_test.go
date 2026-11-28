package agbridge

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

func TestAccountFileSealedRoundTrip(t *testing.T) {
	b := startTest(t)
	f := accountFile{Email: "a@x.com", RefreshToken: "rt-secret-123", Project: "proj", Tier: "free", Created: time.Unix(1700000000, 0).UTC()}
	id, err := b.saveAccount(f)
	if err != nil {
		t.Fatal(err)
	}
	if id != accountID("a@x.com") {
		t.Fatalf("id %q", id)
	}
	p := filepath.Join(b.opts.Home, "accounts", id+".json")
	st, err := os.Stat(p)
	if err != nil || !permOK(st.Mode(), 0o600) {
		t.Fatalf("stat: %v %v", st, err)
	}
	raw, _ := os.ReadFile(p)
	if bytes.Contains(raw, []byte("rt-secret-123")) || !bytes.HasPrefix(raw, []byte("SEALED:")) {
		t.Fatalf("not sealed: %q", raw)
	}
	m, err := b.loadAccounts()
	if err != nil {
		t.Fatal(err)
	}
	got, ok := m[id]
	if !ok || len(m) != 1 || got != f {
		t.Fatalf("got %+v", m)
	}
	if err := b.removeAccountFile(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("file still there")
	}
	if err := b.removeAccountFile(id); err != ErrUnknownAccount {
		t.Fatalf("second remove: %v", err)
	}
	if err := b.removeAccountFile("../x"); err != ErrUnknownAccount {
		t.Fatalf("bad id: %v", err)
	}
}

func TestUnsealedFileRefused(t *testing.T) {
	b := startTest(t)
	p := filepath.Join(b.opts.Home, "accounts", accountID("a@x.com")+".json")
	if err := os.WriteFile(p, []byte(`{"email":"a@x.com","refresh_token":"plain"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := b.loadAccounts()
	if err != nil || len(m) != 0 {
		t.Fatalf("m=%v err=%v", m, err)
	}
}

func TestAccountIDStable(t *testing.T) {
	if accountID(" A@x.com ") != accountID("a@x.com") {
		t.Fatal("not normalised")
	}
	if !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(accountID("a@x.com")) {
		t.Fatal("format")
	}
}
