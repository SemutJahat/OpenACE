package home_test

import (
	"testing"

	"openace/internal/home"
)

func TestDirUsesEnv(t *testing.T) {
	t.Setenv("OPENACE_HOME", "/tmp/x")
	if home.Dir() != "/tmp/x" || home.DBPath() != "/tmp/x/openace.db" || home.SocketPath() != "/tmp/x/openace.sock" {
		t.Fatal(home.Dir(), home.DBPath(), home.SocketPath())
	}
	if home.SessionDir("abc") != "/tmp/x/sessions/abc" {
		t.Fatal(home.SessionDir("abc"))
	}
}
