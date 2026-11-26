package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestConfigRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "app.json")
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig of a missing file: %v", err)
	}
	if c != (AppConfig{}) {
		t.Fatalf("LoadConfig of a missing file = %+v, want zero", c)
	}
	want := AppConfig{Home: "/tmp/oa-home", Port: 7879}
	if err := SaveConfig(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("LoadConfig = %+v, want %+v", got, want)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if m := fi.Mode().Perm(); runtime.GOOS != "windows" && m != 0o600 {
		t.Fatalf("mode = %o, want 600", m)
	}
	// Saving again replaces the file and leaves no temporary file behind.
	want.Port = 7880
	if err := SaveConfig(path, want); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("folder holds %d entries, want only app.json", len(entries))
	}
	if got, _ := LoadConfig(path); got != want {
		t.Fatalf("after second save LoadConfig = %+v, want %+v", got, want)
	}
}

func TestLoadConfigRejectsBadJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("LoadConfig of broken JSON should fail")
	}
}
