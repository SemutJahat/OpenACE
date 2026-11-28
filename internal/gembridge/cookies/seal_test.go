package cookies

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testSealer struct{ aead cipher.AEAD }

func newTestSealer(t *testing.T) *testSealer {
	t.Helper()
	blk, err := aes.NewCipher(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		t.Fatal(err)
	}
	return &testSealer{aead: g}
}

func (s *testSealer) Seal(p []byte) ([]byte, error) {
	n := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(n); err != nil {
		return nil, err
	}
	return s.aead.Seal(n, n, p, nil), nil
}

func (s *testSealer) Open(b []byte) ([]byte, error) {
	ns := s.aead.NonceSize()
	return s.aead.Open(nil, b[:ns], b[ns:], nil)
}

func TestCredentialFileSealedOnDisk(t *testing.T) {
	SetSealer(newTestSealer(t))
	t.Cleanup(func() { SetSealer(nil) })
	path := filepath.Join(t.TempDir(), "accounts", "a.json")
	hdr := "SAPISID=abc123; __Secure-1PSID=zzz"
	if _, err := SaveCredentialFile(path, CredentialFile{Email: "a@example.com", Cookies: hdr}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(raw, []byte("OASEAL1\n")) {
		t.Fatalf("missing seal prefix: %q", raw[:8])
	}
	if bytes.Contains(raw, []byte("abc123")) {
		t.Fatal("plaintext cookie visible on disk")
	}
	st, _ := os.Stat(path)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode().Perm())
	}
	got, _, err := LoadAccountFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Cookies != hdr {
		t.Fatalf("cookies = %q", got.Cookies)
	}
	// Saving again over a sealed file keeps merging previous state.
	if _, err := SaveCredentialFile(path, CredentialFile{Email: "a@example.com", Cookies: hdr}); err != nil {
		t.Fatal(err)
	}
}

func TestCredentialFileRejectsPlainWhenSealed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plain-acct.json")
	if _, err := SaveCredentialFile(path, CredentialFile{Email: "a@example.com", Cookies: "SAPISID=abc123"}); err != nil {
		t.Fatal(err)
	}
	SetSealer(newTestSealer(t))
	t.Cleanup(func() { SetSealer(nil) })
	_, _, err := LoadAccountFile(path)
	if err == nil {
		t.Fatal("plain file was loaded while sealed")
	}
	if !strings.Contains(err.Error(), "plain-acct.json") {
		t.Fatalf("error does not name the file: %v", err)
	}
	if strings.Contains(err.Error(), "abc123") {
		t.Fatal("error leaks cookie")
	}
}
