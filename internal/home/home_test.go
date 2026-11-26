package home_test

import (
	"path/filepath"
	"testing"

	"openace/internal/home"
)

func TestDirUsesEnv(t *testing.T) {
	x := filepath.Join(t.TempDir(), "x")
	t.Setenv("OPENACE_HOME", x)
	if home.Dir() != x || home.DBPath() != filepath.Join(x, "openace.db") || home.SocketPath() != filepath.Join(x, "openace.sock") {
		t.Fatal(home.Dir(), home.DBPath(), home.SocketPath())
	}
	if home.SessionDir("abc") != filepath.Join(x, "sessions", "abc") {
		t.Fatal(home.SessionDir("abc"))
	}
}
