package render

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

const (
	templateDirName = "remotion-template"
	versionFile     = ".openace-version"
	lockFile        = ".openace-lock"
)

// embeddedFiles lists embedded template files (relative, slash-separated), sorted.
func embeddedFiles() ([]string, error) {
	var files []string
	err := fs.WalkDir(templateFS, templateRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			files = append(files, strings.TrimPrefix(p, templateRoot+"/"))
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

// templateHash is the sha256 over embedded files (path + content, sorted).
func templateHash() string {
	files, err := embeddedFiles()
	if err != nil {
		return ""
	}
	h := sha256.New()
	for _, f := range files {
		b, err := templateFS.ReadFile(path.Join(templateRoot, f))
		if err != nil {
			return ""
		}
		h.Write([]byte(f))
		h.Write([]byte{0})
		h.Write(b)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// lockHash is the sha256 of the embedded package-lock.json.
func lockHash() string {
	b, err := templateFS.ReadFile(path.Join(templateRoot, "package-lock.json"))
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (m *Manager) templateDir() string { return filepath.Join(m.Home, templateDirName) }

// Install writes or refreshes <home>/remotion-template/ according to the
// embedded hash. node_modules is never touched.
func (m *Manager) Install() error {
	m.installMu.Lock()
	defer m.installMu.Unlock()
	if m.Home == "" {
		return errors.New("home kosong")
	}
	dir := m.templateDir()
	want := templateHash()
	if b, err := os.ReadFile(filepath.Join(dir, versionFile)); err == nil && strings.TrimSpace(string(b)) == want {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// Drop stale sources of older template versions (renamed files); never node_modules.
	for _, sub := range []string{"src", "scripts"} {
		if err := os.RemoveAll(filepath.Join(dir, sub)); err != nil {
			return err
		}
	}
	files, err := embeddedFiles()
	if err != nil {
		return err
	}
	for _, f := range files {
		b, err := templateFS.ReadFile(path.Join(templateRoot, f))
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(dir, versionFile), []byte(want), 0o644)
}
