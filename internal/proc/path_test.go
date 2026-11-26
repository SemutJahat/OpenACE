package proc

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestPathFirstCaseInsensitive(t *testing.T) {
	got := PathFirstFor([]string{"A=1", `Path=C:\x`, `PATH=C:\y`}, `C:\bin`, true, ";")
	want := []string{"A=1", `Path=C:\bin;C:\y`} // last one wins, one key only
	if !slices.Equal(got, want) {
		t.Fatalf("PathFirstFor = %q, want %q", got, want)
	}
}

func TestPathFirstUnixUnchanged(t *testing.T) {
	got := PathFirstFor([]string{"Path=/x", "PATH=/y"}, "/bin2", false, ":")
	want := []string{"Path=/x", "PATH=/bin2:/y"}
	if !slices.Equal(got, want) {
		t.Fatalf("PathFirstFor = %q, want %q", got, want)
	}
}

func TestPathFirstNoPath(t *testing.T) {
	if got, want := PathFirstFor([]string{"A=1"}, `C:\bin`, true, ";"), []string{"A=1", `Path=C:\bin`}; !slices.Equal(got, want) {
		t.Fatalf("fold: PathFirstFor = %q, want %q", got, want)
	}
	if got, want := PathFirstFor([]string{"A=1"}, "/bin2", false, ":"), []string{"A=1", "PATH=/bin2"}; !slices.Equal(got, want) {
		t.Fatalf("unix: PathFirstFor = %q, want %q", got, want)
	}
}

func TestIsExecutableFor(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "npm.cmd")
	if err := os.WriteFile(plain, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "npm")
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path, goos string
		want       bool
	}{
		{plain, "windows", true}, // Windows has no execute bits: a regular file is enough
		{plain, "darwin", false},
		{exe, "darwin", true},
		{exe, "linux", true},
		{dir, "windows", false},
		{filepath.Join(dir, "missing"), "windows", false},
	} {
		if c.want && c.goos != "windows" && runtime.GOOS == "windows" {
			continue // no execute bits to find on a Windows file system
		}
		if got := IsExecutableFor(c.path, c.goos); got != c.want {
			t.Errorf("IsExecutableFor(%s, %s) = %v", filepath.Base(c.path), c.goos, got)
		}
	}
}
