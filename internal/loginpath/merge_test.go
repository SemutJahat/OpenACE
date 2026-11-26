package loginpath

import (
	"strings"
	"testing"
)

func TestMergePath(t *testing.T) {
	exp := func(s string) string { return strings.ReplaceAll(s, "%USERPROFILE%", `C:\Users\a`) }
	got := MergePath(`C:\Windows;;C:\Git\cmd\`, `%USERPROFILE%\.local\bin;c:\windows`, `C:\Temp\x;C:\Git\cmd`, ";", exp, true)
	want := `C:\Windows;C:\Git\cmd\;C:\Users\a\.local\bin;C:\Temp\x`
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestMergePathCaseSensitive(t *testing.T) {
	got := MergePath("/a:/b", " /A : /b ", "/c:/a", ":", nil, false)
	if want := "/a:/b:/A:/c"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
