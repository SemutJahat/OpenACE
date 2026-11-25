package session

import (
	"slices"
	"testing"
)

func TestPathFirstCaseInsensitive(t *testing.T) {
	got := pathFirstFor([]string{"A=1", `Path=C:\x`, `PATH=C:\y`}, `C:\bin`, true, ";")
	want := []string{"A=1", `Path=C:\bin;C:\y`} // last one wins, one key only
	if !slices.Equal(got, want) {
		t.Fatalf("pathFirstFor = %q, want %q", got, want)
	}
}

func TestPathFirstUnixUnchanged(t *testing.T) {
	got := pathFirstFor([]string{"Path=/x", "PATH=/y"}, "/bin2", false, ":")
	want := []string{"Path=/x", "PATH=/bin2:/y"}
	if !slices.Equal(got, want) {
		t.Fatalf("pathFirstFor = %q, want %q", got, want)
	}
}

func TestPathFirstNoPath(t *testing.T) {
	if got, want := pathFirstFor([]string{"A=1"}, `C:\bin`, true, ";"), []string{"A=1", `Path=C:\bin`}; !slices.Equal(got, want) {
		t.Fatalf("fold: pathFirstFor = %q, want %q", got, want)
	}
	if got, want := pathFirstFor([]string{"A=1"}, "/bin2", false, ":"), []string{"A=1", "PATH=/bin2"}; !slices.Equal(got, want) {
		t.Fatalf("unix: pathFirstFor = %q, want %q", got, want)
	}
}
