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

	// No bin\openace.exe and the app is not a console openace.exe (OpenACE.exe
	// matches the name, case ignored, but is no PE console image): reported,
	// bin is exe.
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

// Running as a console openace.exe (any case) uses that exe itself. The test
// binary is a console program, so a copy of it stands in.
func TestCommandPathRunningAsOpenace(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	exe := filepath.Join(root, "OPENACE.EXE")
	if err := os.WriteFile(exe, b, 0o755); err != nil {
		t.Fatal(err)
	}
	bin, dir, err := CommandPath("", exe)
	if err != nil || bin != exe || dir != root {
		t.Errorf("got %q, %q, %v", bin, dir, err)
	}
}

func TestIsConsoleExe(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if !isConsoleExe(self) {
		t.Error("test binary not seen as a console exe")
	}
	junk := filepath.Join(t.TempDir(), "x.exe")
	if err := os.WriteFile(junk, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if isConsoleExe(junk) {
		t.Error("junk seen as a console exe")
	}
}
