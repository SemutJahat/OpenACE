//go:build windows

package render

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLinkDirReplacesJunction(t *testing.T) {
	root := t.TempDir()
	mk := func(name string) string {
		d := filepath.Join(root, name)
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, name+".txt"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return d
	}
	a, b := mk("a"), mk("b")
	link := filepath.Join(root, "node_modules")
	has := func(want string) {
		t.Helper()
		ents, err := os.ReadDir(link)
		if err != nil || len(ents) != 1 || ents[0].Name() != want {
			t.Fatalf("ReadDir(link) = %v, %v; want %s", ents, err, want)
		}
	}
	for _, step := range []struct{ target, want string }{{a, "a.txt"}, {a, "a.txt"}, {b, "b.txt"}} {
		if err := linkDir(link, step.target); err != nil {
			t.Fatal(err)
		}
		has(step.want)
	}
	if _, err := os.Stat(filepath.Join(a, "a.txt")); err != nil {
		t.Fatalf("old target damaged: %v", err)
	}
}

func TestLinkDirLeavesRealFolder(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(root, "node_modules")
	if err := os.Mkdir(link, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(link, "mine"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := linkDir(link, root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(link, "mine")); err != nil {
		t.Fatal(err)
	}
}

func TestLinkDirRefusesShellSyntax(t *testing.T) {
	root := t.TempDir()
	if err := linkDir(filepath.Join(root, `a&b`), root); err == nil {
		t.Fatal("want an error for a path with &")
	}
}
