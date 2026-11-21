package assets

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func rd(s string) io.Reader { return strings.NewReader(s) }

func TestWriteVersionAndCopy(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	names, err := s.WriteVersion("a1", 1, map[string]io.Reader{"b.png": rd("B"), "a.png": rd("A")})
	if err != nil || strings.Join(names, ",") != "a.png,b.png" {
		t.Fatalf("write: %v %v", names, err)
	}
	if _, err := os.Stat(filepath.Join(s.Root, "a1", "asset.json")); err != nil {
		t.Fatal("asset.json missing")
	}
	// A version is never rewritten.
	if _, err := s.WriteVersion("a1", 1, map[string]io.Reader{"c.png": rd("C")}); err == nil {
		t.Fatal("rewrote an existing version")
	}
	dst := filepath.Join(t.TempDir(), "x", "v1")
	if err := s.CopyInto("a1", 1, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "a.png")); string(b) != "A" {
		t.Fatalf("copy: %q", b)
	}
	f, err := s.Open("a1", 1, "b.png")
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := s.RemoveAll("a1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open("a1", 1, "b.png"); err == nil {
		t.Fatal("opened after RemoveAll")
	}
}

func TestFileNameSanitized(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	for _, n := range []string{"", "..", ".", "../x.png", "a/b.png", `a\b.png`, ".hidden", "...", "asset.json", "a..b.png", "x\x00.png"} {
		if _, err := s.WriteVersion("a1", 1, map[string]io.Reader{n: rd("x")}); err == nil {
			t.Errorf("name %q accepted", n)
		}
		if _, err := s.Open("a1", 1, n); err == nil {
			t.Errorf("open %q accepted", n)
		}
	}
	for _, id := range []string{"", "..", "a/b", "../x"} {
		if _, err := s.WriteVersion(id, 1, map[string]io.Reader{"a.png": rd("x")}); err == nil {
			t.Errorf("id %q accepted", id)
		}
	}
	// Nothing leaked above the root.
	ents, _ := os.ReadDir(filepath.Dir(s.Root))
	for _, e := range ents {
		if e.Name() == "x.png" {
			t.Fatal("file escaped the root")
		}
	}
	// A symlink in a version is not served.
	if _, err := s.WriteVersion("a2", 1, map[string]io.Reader{"a.png": rd("x")}); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(t.TempDir(), "s")
	os.WriteFile(secret, []byte("s"), 0o644)
	os.Symlink(secret, filepath.Join(s.Dir("a2", 1), "l.png"))
	if _, err := s.Open("a2", 1, "l.png"); err == nil {
		t.Fatal("opened a symlink")
	}
}

func TestIsMedia(t *testing.T) {
	ok := []string{"\x89PNG\r\n\x1a\n....", "\xff\xd8\xff\xe0", "GIF89a..", "RIFF\x00\x00\x00\x00WEBPVP8 ",
		"ID3\x03", "\xff\xfb\x90\x00", "RIFF\x00\x00\x00\x00WAVEfmt ", "OggS\x00", "\x00\x00\x00\x18ftypM4A ", "\x00\x00\x00\x18ftypavif", "fLaC\x00"}
	for _, s := range ok {
		if !IsMedia([]byte(s)) {
			t.Errorf("%q not media", s)
		}
	}
	for _, s := range []string{"", "hello world, text", "%PDF-1.4....", "<svg xmlns=", "MZ\x90\x00", "\x00\x00\x00\x18ftypisom", "\x00\x00\x00\x18ftypmp42", "\x00\x00\x00\x18ftypqt  ", "RIFF\x00\x00\x00\x00AVI LIST"} {
		if IsMedia([]byte(s)) {
			t.Errorf("%q is media", s)
		}
	}
}
