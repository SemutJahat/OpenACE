package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// Claude Code and Antigravity CLI ask "Do you trust this folder?" the
// first time they start in one, and Antigravity loads a folder's hooks
// only once it is trusted. OpenACE trusts the session folders it creates
// itself, never a folder the user picked; the server decides which.

// trustMu serializes the read-modify-write of the agents' config files,
// so sessions started at once do not drop each other's entries.
var trustMu sync.Mutex

// TrustClaudeDir marks dir as trusted in Claude Code's config: it sets
// projects[dir].hasTrustDialogAccepted in <home>/.claude.json, home being
// the user's home folder when "" (then $CLAUDE_CONFIG_DIR/.claude.json
// when CLAUDE_CONFIG_DIR is set). Trust on a folder that is not a git
// repository covers its subfolders too.
//
// It changes nothing else in the file, and writes it only when dir is not
// trusted yet. With no config file, Claude Code is not set up, so it does
// nothing; a file that is not a JSON object is left as it is.
func TrustClaudeDir(home, dir string) error {
	trustMu.Lock()
	defer trustMu.Unlock()
	path := claudeConfigPath(home)
	if path == "" {
		return nil
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	data, mode, err := readExisting(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("claude trust: %w", err)
	}
	cfg, err := jsonObject(data)
	if err != nil {
		return fmt.Errorf("claude trust: %s: %w", path, err)
	}
	projects, err := jsonObject(cfg["projects"])
	if err != nil {
		return fmt.Errorf("claude trust: %s: projects: %w", path, err)
	}
	project, err := jsonObject(projects[dir])
	if err != nil {
		return fmt.Errorf("claude trust: %s: projects[%q]: %w", path, dir, err)
	}
	var accepted bool
	if json.Unmarshal(project["hasTrustDialogAccepted"], &accepted) == nil && accepted {
		return nil
	}
	project["hasTrustDialogAccepted"] = json.RawMessage("true")
	if projects[dir], err = encodeJSON(project, ""); err != nil {
		return fmt.Errorf("claude trust: %w", err)
	}
	if cfg["projects"], err = encodeJSON(projects, ""); err != nil {
		return fmt.Errorf("claude trust: %w", err)
	}
	out, err := encodeJSON(cfg, "  ")
	if err != nil {
		return fmt.Errorf("claude trust: %w", err)
	}
	if err := writeAtomic(path, out, mode); err != nil {
		return fmt.Errorf("claude trust: %w", err)
	}
	return nil
}

// claudeConfigPath is the .claude.json of home ("" for the user's).
func claudeConfigPath(home string) string {
	if home == "" {
		if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
			return filepath.Join(d, ".claude.json")
		}
		h, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		home = h
	}
	return filepath.Join(home, ".claude.json")
}

// TrustAntigravityDir adds dir to trustedWorkspaces in Antigravity CLI's
// <home>/.gemini/antigravity-cli/settings.json, home being the user's home
// folder when "". Antigravity trusts only the exact folders listed, so
// each session folder needs its own entry. To keep the list from growing
// forever, entries for folders next to dir (in the same parent) that no
// longer exist are removed; nothing outside dir's parent is.
//
// It changes nothing else in the file, and writes it only when the list
// changes; a missing file is created. Without the antigravity-cli folder,
// Antigravity is not set up, so it does nothing; a file that is not a
// JSON object is left as it is.
func TrustAntigravityDir(home, dir string) error {
	trustMu.Lock()
	defer trustMu.Unlock()
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		home = h
	}
	cliDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if fi, err := os.Stat(cliDir); err != nil || !fi.IsDir() {
		return nil
	}
	path := filepath.Join(cliDir, "settings.json")
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	data, mode, err := readExisting(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		data, mode = []byte("{}"), 0o600
	case err != nil:
		return fmt.Errorf("antigravity trust: %w", err)
	}
	settings, err := jsonObject(data)
	if err != nil {
		return fmt.Errorf("antigravity trust: %s: %w", path, err)
	}
	var list []string
	if raw, ok := settings["trustedWorkspaces"]; ok {
		if err := json.Unmarshal(raw, &list); err != nil {
			return fmt.Errorf("antigravity trust: %s: trustedWorkspaces: %w", path, err)
		}
	}
	parent := filepath.Dir(dir)
	kept := slices.DeleteFunc(slices.Clone(list), func(e string) bool {
		if e == dir || filepath.Dir(e) != parent {
			return false
		}
		_, err := os.Stat(e)
		return errors.Is(err, fs.ErrNotExist)
	})
	if !slices.Contains(kept, dir) {
		kept = append(kept, dir)
	}
	if slices.Equal(kept, list) {
		return nil
	}
	if settings["trustedWorkspaces"], err = encodeJSON(kept, ""); err != nil {
		return fmt.Errorf("antigravity trust: %w", err)
	}
	out, err := encodeJSON(settings, "  ")
	if err != nil {
		return fmt.Errorf("antigravity trust: %w", err)
	}
	if err := writeAtomic(path, out, mode); err != nil {
		return fmt.Errorf("antigravity trust: %w", err)
	}
	return nil
}

// readExisting reads path and its permissions.
func readExisting(path string) ([]byte, fs.FileMode, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, 0, err
	}
	data, err := os.ReadFile(path)
	return data, fi.Mode().Perm(), err
}

// jsonObject decodes a JSON object, keeping its values as they are; no
// value at all (a missing key) is an empty object.
func jsonObject(data []byte) (map[string]json.RawMessage, error) {
	if data == nil {
		return map[string]json.RawMessage{}, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("not a JSON object: %w", err)
	}
	if m == nil { // null
		return nil, errors.New("not a JSON object")
	}
	return m, nil
}

// encodeJSON is v as JSON without HTML escapes, indented by indent ("" for
// compact).
func encodeJSON(v any, indent string) (json.RawMessage, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if indent != "" {
		enc.SetIndent("", indent)
	}
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	if indent == "" {
		return bytes.TrimSpace(b.Bytes()), nil
	}
	return b.Bytes(), nil
}

// writeAtomic replaces path with data, with permissions mode: written to a
// temporary file in the same folder, then renamed over it, so a reader
// sees either the old file or the new one.
func writeAtomic(path string, data []byte, mode fs.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".openace-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	fail := func(err error) error {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Chmod(mode); err != nil {
		return fail(err)
	}
	if _, err := f.Write(data); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
