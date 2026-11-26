package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"
)

// isolate points every home the trust functions could fall back on at
// temporary folders, so no test can reach the user's own files.
func isolate(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // Windows reads this for the home folder
	t.Setenv("CLAUDE_CONFIG_DIR", "")
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readJSONFile(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("%v:\n%s", err, data)
	}
	return m
}

// backdate sets path's mtime well in the past, so a rewrite shows.
func backdate(t *testing.T, path string) time.Time {
	t.Helper()
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	return old
}

func mtime(t *testing.T, path string) time.Time {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.ModTime()
}

func TestTrustClaudeDirPreserves(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	path := filepath.Join(home, ".claude.json")
	writeFile(t, path, `{
  "numStartups": 12345678901234567,
  "userID": "abc<&>",
  "oauthAccount": {"email": "x@y", "nested": [1, 2.5, null, true]},
  "projects": {
    "/other": {"hasTrustDialogAccepted": false, "allowedTools": ["a"]},
    "/s": {"allowedTools": ["Bash"], "lastCost": 1.25, "hasTrustDialogAccepted": false}
  }
}`)
	if err := TrustClaudeDir(home, "/s"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	m := readJSONFile(t, path)
	if m["userID"] != "abc<&>" || m["oauthAccount"].(map[string]any)["email"] != "x@y" {
		t.Fatalf("other keys changed:\n%s", data)
	}
	// Large integers survive exactly (no float64 round trip).
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(data, &raw)
	if string(raw["numStartups"]) != "12345678901234567" {
		t.Fatalf("numStartups %s", raw["numStartups"])
	}
	projects := m["projects"].(map[string]any)
	other := projects["/other"].(map[string]any)
	if other["hasTrustDialogAccepted"] != false || len(other["allowedTools"].([]any)) != 1 {
		t.Fatalf("other project changed:\n%s", data)
	}
	s := projects["/s"].(map[string]any)
	if s["hasTrustDialogAccepted"] != true || s["lastCost"] != 1.25 || s["allowedTools"].([]any)[0] != "Bash" {
		t.Fatalf("project entry:\n%s", data)
	}
	fi, _ := os.Stat(path)
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	if ents, _ := os.ReadDir(home); len(ents) != 1 {
		t.Fatalf("leftover files: %v", ents)
	}
}

func TestTrustClaudeDirAddsProject(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	path := filepath.Join(home, ".claude.json")
	writeFile(t, path, `{"theme":"dark"}`)
	if err := TrustClaudeDir(home, "/s"); err != nil {
		t.Fatal(err)
	}
	m := readJSONFile(t, path)
	if m["theme"] != "dark" || m["projects"].(map[string]any)["/s"].(map[string]any)["hasTrustDialogAccepted"] != true {
		t.Fatalf("got %v", m)
	}
}

func TestTrustClaudeDirIdempotent(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	path := filepath.Join(home, ".claude.json")
	writeFile(t, path, `{"projects":{"/s":{"hasTrustDialogAccepted":true}}}`)
	old := backdate(t, path)
	before, _ := os.ReadFile(path)
	if err := TrustClaudeDir(home, "/s"); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if !mtime(t, path).Equal(old) || string(before) != string(after) {
		t.Fatal("file rewritten although already trusted")
	}
}

func TestTrustClaudeDirInvalid(t *testing.T) {
	isolate(t)
	for _, bad := range []string{`{"projects":`, `[1,2]`, `null`, `{"projects":[1]}`, `{"projects":{"/s":"x"}}`} {
		home := t.TempDir()
		path := filepath.Join(home, ".claude.json")
		writeFile(t, path, bad)
		old := backdate(t, path)
		if err := TrustClaudeDir(home, "/s"); err == nil {
			t.Fatalf("%s: no error", bad)
		}
		if data, _ := os.ReadFile(path); string(data) != bad || !mtime(t, path).Equal(old) {
			t.Fatalf("%s: file changed to %s", bad, data)
		}
	}
}

func TestTrustClaudeDirMissingFile(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	if err := TrustClaudeDir(home, "/s"); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(home); len(ents) != 0 {
		t.Fatalf("created %v", ents)
	}
}

func TestTrustClaudeDirConfigDir(t *testing.T) {
	isolate(t)
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	homeFile := filepath.Join(os.Getenv("HOME"), ".claude.json")
	writeFile(t, homeFile, `{}`)
	writeFile(t, filepath.Join(cfg, ".claude.json"), `{}`)
	if err := TrustClaudeDir("", "/s"); err != nil {
		t.Fatal(err)
	}
	m := readJSONFile(t, filepath.Join(cfg, ".claude.json"))
	if m["projects"].(map[string]any)["/s"].(map[string]any)["hasTrustDialogAccepted"] != true {
		t.Fatalf("config dir file: %v", m)
	}
	if data, _ := os.ReadFile(homeFile); string(data) != "{}" {
		t.Fatalf("home file written: %s", data)
	}
}

func TestTrustClaudeDirDefaultHome(t *testing.T) {
	isolate(t)
	path := filepath.Join(os.Getenv("HOME"), ".claude.json")
	writeFile(t, path, `{}`)
	if err := TrustClaudeDir("", "/s"); err != nil {
		t.Fatal(err)
	}
	if m := readJSONFile(t, path); m["projects"] == nil {
		t.Fatalf("got %v", m)
	}
}

func agySettings(home string) string {
	return filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
}

func trusted(t *testing.T, path string) []string {
	t.Helper()
	var s struct{ TrustedWorkspaces []string }
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	return s.TrustedWorkspaces
}

func TestTrustAntigravityDirMissingCLIDir(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	if err := TrustAntigravityDir(home, "/s/1"); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(home); len(ents) != 0 {
		t.Fatalf("created %v", ents)
	}
}

func TestTrustAntigravityDirCreates(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(agySettings(home)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := TrustAntigravityDir(home, "/s/1"); err != nil {
		t.Fatal(err)
	}
	if got := trusted(t, agySettings(home)); !slices.Equal(got, []string{"/s/1"}) {
		t.Fatalf("trusted %v", got)
	}
	fi, _ := os.Stat(agySettings(home))
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
}

func TestTrustAntigravityDirPreservesAndIdempotent(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	path := agySettings(home)
	writeFile(t, path, `{"theme":"x","trustedWorkspaces":["/proj"],"n":12345678901234567}`)
	for range 2 {
		if err := TrustAntigravityDir(home, "/s/1"); err != nil {
			t.Fatal(err)
		}
	}
	if got := trusted(t, path); !slices.Equal(got, []string{"/proj", "/s/1"}) {
		t.Fatalf("trusted %v", got)
	}
	data, _ := os.ReadFile(path)
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(data, &raw)
	if string(raw["theme"]) != `"x"` || string(raw["n"]) != "12345678901234567" {
		t.Fatalf("other keys:\n%s", data)
	}
	old := backdate(t, path)
	if err := TrustAntigravityDir(home, "/s/1"); err != nil {
		t.Fatal(err)
	}
	if !mtime(t, path).Equal(old) {
		t.Fatal("rewritten although nothing changed")
	}
}

func TestTrustAntigravityDirInvalid(t *testing.T) {
	isolate(t)
	for _, bad := range []string{`{"trustedWorkspaces":`, `[]`, `null`, `{"trustedWorkspaces":"x"}`, `{"trustedWorkspaces":[1]}`} {
		home := t.TempDir()
		path := agySettings(home)
		writeFile(t, path, bad)
		old := backdate(t, path)
		if err := TrustAntigravityDir(home, "/s/1"); err == nil {
			t.Fatalf("%s: no error", bad)
		}
		if data, _ := os.ReadFile(path); string(data) != bad || !mtime(t, path).Equal(old) {
			t.Fatalf("%s: changed to %s", bad, data)
		}
	}
}

func TestTrustAntigravityDirPrunes(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	root := filepath.Join(t.TempDir(), "sessions")
	live := filepath.Join(root, "live")
	if err := os.MkdirAll(live, 0o755); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(root, "gone")
	goneDeep := filepath.Join(root, "x", "deep") // not a direct sibling
	outside := filepath.Join(t.TempDir(), "missing-elsewhere")
	list, _ := json.Marshal([]string{"/proj", live, gone, goneDeep, outside})
	path := agySettings(home)
	writeFile(t, path, `{"trustedWorkspaces":`+string(list)+`}`)
	dir := filepath.Join(root, "new") // not created yet: never pruned
	if err := TrustAntigravityDir(home, dir); err != nil {
		t.Fatal(err)
	}
	want := []string{"/proj", live, goneDeep, outside, dir}
	if got := trusted(t, path); !slices.Equal(got, want) {
		t.Fatalf("trusted %v, want %v", got, want)
	}
}

func TestTrustAntigravityDirPruneOnly(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	root := t.TempDir()
	dir := filepath.Join(root, "a")
	gone := filepath.Join(root, "gone")
	list, _ := json.Marshal([]string{dir, gone})
	path := agySettings(home)
	writeFile(t, path, `{"trustedWorkspaces":`+string(list)+`}`)
	if err := TrustAntigravityDir(home, dir); err != nil {
		t.Fatal(err)
	}
	if got := trusted(t, path); !slices.Equal(got, []string{dir}) {
		t.Fatalf("trusted %v", got)
	}
}

// TestTrustAntigravityDirConcurrent: sessions started at once each keep
// their entry.
func TestTrustAntigravityDirConcurrent(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(agySettings(home)), 0o700); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	var want []string
	for i := range 16 {
		d := filepath.Join(root, string(rune('a'+i)))
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
		want = append(want, d)
	}
	var wg sync.WaitGroup
	for _, d := range want {
		wg.Go(func() {
			if err := TrustAntigravityDir(home, d); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got := trusted(t, agySettings(home))
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("trusted %v, want %v", got, want)
	}
}
