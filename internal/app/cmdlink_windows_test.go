//go:build windows

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandPathWindows(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "OpenACE.exe")
	if err := os.WriteFile(exe, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}

	// No bin\openace.exe and the app is not openace.exe: reported, bin is exe.
	bin, dir, err := CommandPath(filepath.Join(root, "run", "bin"), exe)
	if err == nil || !strings.Contains(err.Error(), `bin\openace.exe tidak ada di samping`) {
		t.Fatalf("err = %v", err)
	}
	if bin != exe || dir != "" {
		t.Errorf("bin, dir = %q, %q", bin, dir)
	}

	cli := filepath.Join(root, "bin", "openace.exe")
	if err := os.MkdirAll(filepath.Dir(cli), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cli, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin, dir, err = CommandPath(filepath.Join(root, "run", "bin"), exe)
	if err != nil || bin != cli || dir != filepath.Dir(cli) {
		t.Errorf("got %q, %q, %v", bin, dir, err)
	}
	if _, err := os.Stat(filepath.Join(root, "run")); err == nil {
		t.Error("run folder was created")
	}
}

func TestCommandPathRunningAsOpenace(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "OPENACE.EXE")
	bin, dir, err := CommandPath("", exe)
	if err != nil || bin != exe || dir != root {
		t.Errorf("got %q, %q, %v", bin, dir, err)
	}
}
