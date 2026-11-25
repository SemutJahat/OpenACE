//go:build !windows

package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureCommandLink(t *testing.T) {
	root, err := os.MkdirTemp("", "oa")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	exe := filepath.Join(root, "real", "openace")
	other := filepath.Join(root, "real", "other")
	for _, f := range []string{exe, other} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// exe reached through a symlink is resolved first.
	via := filepath.Join(root, "via")
	if err := os.Symlink(filepath.Dir(exe), via); err != nil {
		t.Fatal(err)
	}
	wantTarget, _ := filepath.EvalSymlinks(exe)
	dir := filepath.Join(root, "run", "bin")
	link := filepath.Join(dir, "openace")

	got, err := EnsureCommandLink(dir, filepath.Join(via, "openace"))
	if err != nil || got != dir {
		t.Fatalf("new: %q %v", got, err)
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Errorf("mode %v, want 0700", fi.Mode().Perm())
	}
	if tgt, _ := os.Readlink(link); tgt != wantTarget {
		t.Fatalf("link -> %q, want %q", tgt, wantTarget)
	}

	// An old link to another place is replaced.
	os.Remove(link)
	if err := os.Symlink(other, link); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureCommandLink(dir, exe); err != nil {
		t.Fatal(err)
	}
	if tgt, _ := os.Readlink(link); tgt != wantTarget {
		t.Fatalf("old link kept: %q", tgt)
	}

	// Called again: unchanged.
	before, _ := os.Lstat(link)
	if _, err := EnsureCommandLink(dir, exe); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Lstat(link)
	if !os.SameFile(before, after) || before.ModTime() != after.ModTime() {
		t.Error("link was rewritten")
	}

	// A regular file is left alone and reported.
	os.Remove(link)
	if err := os.WriteFile(link, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureCommandLink(dir, exe); err == nil {
		t.Fatal("regular file: want error")
	}
	if b, _ := os.ReadFile(link); string(b) != "mine" {
		t.Errorf("file touched: %q", b)
	}
}
