package safeopen

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestNoFollowRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "l")
	if err := os.Symlink(file, link); err != nil {
		t.Skipf("symlink not permitted: %v", err)
	}
	if f, err := NoFollow(link); err == nil {
		f.Close()
		t.Fatal("NoFollow followed a symlink")
	}
	f, err := NoFollow(file)
	if err != nil {
		t.Fatalf("NoFollow(file): %v", err)
	}
	f.Close()
}

func TestNonBlockRegular(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(file, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := NonBlock(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil || string(b) != "hello" {
		t.Fatalf("got %q, %v", b, err)
	}
}
