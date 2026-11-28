package server

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

	"openace/internal/gembridge/config"
	"openace/internal/gembridge/cookies"
)

type cacheTestSealer struct{ aead cipher.AEAD }

func (s cacheTestSealer) Seal(p []byte) ([]byte, error) {
	n := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(n); err != nil {
		return nil, err
	}
	return s.aead.Seal(n, n, p, nil), nil
}

func (s cacheTestSealer) Open(b []byte) ([]byte, error) {
	ns := s.aead.NonceSize()
	return s.aead.Open(nil, b[:ns], b[ns:], nil)
}

func newCacheTestSealer(t *testing.T) cacheTestSealer {
	t.Helper()
	blk, err := aes.NewCipher(bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		t.Fatal(err)
	}
	return cacheTestSealer{aead: g}
}

func seedCache(s *Server) {
	s.mu.Lock()
	s.sessionCache["k1"] = []any{"conv-secret-xyz", "rid", "rcid"}
	s.sessionCacheAt["k1"] = time.Now()
	s.sessionOrder = []string{"k1"}
	s.mu.Unlock()
}

func TestSessionCacheSealed(t *testing.T) {
	cookies.SetSealer(newCacheTestSealer(t))
	t.Cleanup(func() { cookies.SetSealer(nil) })
	dir := t.TempDir()
	s := New(config.Config{AccountsDir: dir, HomeDir: dir})
	seedCache(s)
	s.FlushSessionCacheNow()

	p := filepath.Join(dir, "session-cache.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(raw, []byte("OASEAL1\n")) {
		t.Fatalf("missing seal prefix: %q", raw)
	}
	if bytes.Contains(raw, []byte("conv-secret-xyz")) {
		t.Fatal("plaintext visible on disk")
	}

	s2 := New(config.Config{AccountsDir: dir, HomeDir: dir})
	s2.loadSessionCacheFromDisk()
	if m := s2.sessionCache["k1"]; len(m) == 0 || m[0] != "conv-secret-xyz" {
		t.Fatalf("cache not restored: %v", m)
	}

	// A plain file is refused while sealed.
	if err := os.WriteFile(p, []byte(`[{"key":"k1","meta":["plain-conv"],"at":"`+time.Now().Format(time.RFC3339)+`"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	s3 := New(config.Config{AccountsDir: dir, HomeDir: dir})
	s3.loadSessionCacheFromDisk()
	if len(s3.sessionCache) != 0 {
		t.Fatalf("plain cache loaded while sealed: %v", s3.sessionCache)
	}
}
