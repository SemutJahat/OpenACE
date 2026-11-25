//go:build !windows

package loginpath

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func fakeShell(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "fakesh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParseIgnoresNoise(t *testing.T) {
	got, ok := Parse([]byte("Welcome!\n" + marker + "/a:/b" + marker + "\nbye"))
	if !ok || got != "/a:/b" {
		t.Fatalf("Parse = %q, %v", got, ok)
	}
	if _, ok := Parse([]byte("no markers here")); ok {
		t.Fatal("Parse without markers should fail")
	}
	if _, ok := Parse([]byte(marker + marker)); ok {
		t.Fatal("Parse with empty content should fail")
	}
	if _, ok := Parse([]byte(marker + "/a")); ok {
		t.Fatal("Parse with one marker should fail")
	}
}

func TestWithUserBin(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, ".local", "bin")

	if got := WithUserBin("/a:/b", home); got != "/a:/b" {
		t.Fatalf("missing folder: got %q", got)
	}
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := WithUserBin("/a:/b", home), bin+":/a:/b"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	already := "/a:" + bin + ":/b"
	if got := WithUserBin(already, home); got != already {
		t.Fatalf("already present: got %q", got)
	}
}

func TestReadFromFakeShell(t *testing.T) {
	sh := fakeShell(t, `echo "motd noise"; printf '`+marker+`%s`+marker+`' "/x:/y"`)
	got, err := Read(context.Background(), sh)
	if err != nil || got != "/x:/y" {
		t.Fatalf("Read = %q, %v", got, err)
	}
}

func TestReadTimesOut(t *testing.T) {
	sh := fakeShell(t, "sleep 30")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := Read(ctx, sh); err == nil {
		t.Fatal("expected an error")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %v", d)
	}
}

func TestApplyKeepsPathOnFailure(t *testing.T) {
	t.Setenv("SHELL", "/nonexistent/shell")
	before := os.Getenv("PATH")
	var logged int
	if Apply(func(string, ...any) { logged++ }) {
		t.Fatal("Apply should fail")
	}
	if os.Getenv("PATH") != before {
		t.Fatal("PATH changed")
	}
	if logged == 0 {
		t.Fatal("failure not logged")
	}
}
