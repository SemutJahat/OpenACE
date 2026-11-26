package render

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The managed Node on Windows has npm.cmd beside node.exe, with no execute
// bits (Go never reports them on Windows).
func TestToolBesideWindowsNeedsNoExecBit(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"npm", "npm.cmd", "npx.cmd"} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if p, ok := toolBeside(dir, "npm", "windows"); !ok || p != filepath.Join(dir, "npm.cmd") {
		t.Fatalf("windows npm = %q, %v", p, ok)
	}
	if p, ok := toolBeside(dir, "npx", "windows"); !ok || p != filepath.Join(dir, "npx.cmd") {
		t.Fatalf("windows npx = %q, %v", p, ok)
	}
	// Unix still wants an execute bit (which a Windows file system cannot
	// show).
	if runtime.GOOS == "windows" {
		return
	}
	if p, ok := toolBeside(dir, "npm", "darwin"); ok {
		t.Fatalf("darwin npm without exec bit = %q", p)
	}
	if err := os.Chmod(filepath.Join(dir, "npm"), 0o755); err != nil {
		t.Fatal(err)
	}
	if p, ok := toolBeside(dir, "npm", "darwin"); !ok || p != filepath.Join(dir, "npm") {
		t.Fatalf("darwin npm = %q, %v", p, ok)
	}
}

// env puts the node folder first in the one PATH entry and drops OPENACE_*.
func TestEnvNodeDirFirst(t *testing.T) {
	t.Setenv("PATH", "/usr/bin")
	t.Setenv("OPENACE_TEST_SECRET", "x")
	nodeDir := filepath.Join(t.TempDir(), "node")
	m := &Manager{Managed: func() string { return filepath.Join(nodeDir, "node") }}
	var paths []string
	for _, e := range m.env() {
		k, v, _ := strings.Cut(e, "=")
		if strings.HasPrefix(k, "OPENACE_") {
			t.Fatalf("env keeps %s", k)
		}
		if strings.EqualFold(k, "PATH") {
			paths = append(paths, v)
		}
	}
	if len(paths) != 1 || !strings.HasPrefix(paths[0], nodeDir+string(os.PathListSeparator)) {
		t.Fatalf("PATH entries = %q", paths)
	}
}
