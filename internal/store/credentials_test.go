package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestCredentialStore(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if _, _, err := s.GetCredential(ctx, "gemini"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	if err := s.PutCredential(ctx, "gemini", []byte("a")); err != nil {
		t.Fatal(err)
	}
	if err := s.PutCredential(ctx, "gemini", []byte("b")); err != nil {
		t.Fatal(err)
	}
	v, at, err := s.GetCredential(ctx, "gemini")
	if err != nil || string(v) != "b" || at.IsZero() {
		t.Fatalf("%q %v %v", v, at, err)
	}
	l, err := s.ListCredentials(ctx)
	if err != nil || len(l) != 1 || l[0].Provider != "gemini" {
		t.Fatalf("%v %v", l, err)
	}
	if err := s.DeleteCredential(ctx, "gemini"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCredential(ctx, "gemini"); err != nil {
		t.Fatal("delete of missing must be ok", err)
	}
	if _, _, err := s.GetCredential(ctx, "gemini"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestSettingStore(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "a.db"))
	defer s.Close()
	ctx := context.Background()
	if v, err := s.GetSetting(ctx, "tts.voice"); err != nil || v != "" {
		t.Fatalf("%q %v", v, err)
	}
	s.PutSetting(ctx, "tts.voice", "v1")
	s.PutSetting(ctx, "tts.voice", "v2")
	if v, _ := s.GetSetting(ctx, "tts.voice"); v != "v2" {
		t.Fatal(v)
	}
	m, err := s.AllSettings(ctx)
	if err != nil || m["tts.voice"] != "v2" {
		t.Fatal(m, err)
	}
}
