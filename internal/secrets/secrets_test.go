package secrets

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestSealOpenRoundTrip(t *testing.T) {
	b, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := b.Seal([]byte("rahasia"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("rahasia")) {
		t.Fatal("plaintext in sealed")
	}
	got, err := b.Open(sealed)
	if err != nil || string(got) != "rahasia" {
		t.Fatalf("got %q, %v", got, err)
	}
	// Same key file reopens to the same key.
}

func TestKeyFileCreated0600(t *testing.T) {
	needsUnix(t)
	home := filepath.Join(t.TempDir(), "h")
	if _, err := Open(home); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(home, "secret.key"))
	if err != nil || fi.Mode().Perm() != 0o600 || fi.Size() != 32 {
		t.Fatalf("%v %v", fi, err)
	}
	di, _ := os.Stat(home)
	if di.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", di.Mode().Perm())
	}
	b1, _ := Open(home)
	s, _ := b1.Seal([]byte("x"))
	b2, _ := Open(home)
	if p, err := b2.Open(s); err != nil || string(p) != "x" {
		t.Fatal("key not stable", err)
	}
}

func TestLooseKeyFileRejected(t *testing.T) {
	needsUnix(t)
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "secret.key"), make([]byte, 32), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(home); err == nil {
		t.Fatal("want error for 0644 key")
	}
}

// An existing key file opens again on every OS (on Windows the mode check
// does not apply).
func TestExistingKeyReopens(t *testing.T) {
	home := t.TempDir()
	b1, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := b1.Seal([]byte("x"))
	b2, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := b2.Open(s); err != nil || string(p) != "x" {
		t.Fatal("key not stable", err)
	}
}

func TestTamperedCiphertextFails(t *testing.T) {
	b, _ := Open(t.TempDir())
	s, _ := b.Seal([]byte("rahasia"))
	s[len(s)-1] ^= 1
	if _, err := b.Open(s); err == nil {
		t.Fatal("tampered opened")
	}
	if _, err := b.Open([]byte("short")); err == nil {
		t.Fatal("short opened")
	}
}
