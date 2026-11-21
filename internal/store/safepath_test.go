package store_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openace/internal/store"
)

func TestSafeJoin(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "out")); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(root)
	cases := []struct {
		rel string
		ok  bool
	}{
		{"a/b.md", true},
		{"../x", false},
		{"/etc/passwd", false},
		{"a/../../x", false},
		{"out/x", false},
		{"out", false},
		{"new/dir/file.md", true},
		{"a/../a/ok.md", true},
		{"", false},
		{".", false},
	}
	for _, c := range cases {
		got, err := store.SafeJoin(root, c.rel)
		if c.ok {
			if err != nil {
				t.Errorf("%q: unexpected error %v", c.rel, err)
			} else if !filepath.IsAbs(got) || !strings.HasPrefix(got, root) && !strings.HasPrefix(got, real) {
				t.Errorf("%q: bad result %q", c.rel, got)
			}
		} else if err == nil {
			t.Errorf("%q: expected rejection, got %q", c.rel, got)
		}
	}
}
