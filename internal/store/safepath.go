package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// CleanRel cleans rel and checks it lexically: it must be relative, not empty,
// not "." and must not climb out with "..". It does not touch the disk, so rel
// may be a glob pattern. SafeJoin calls it first.
func CleanRel(rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return "", errors.New("path tidak valid: harus relatif terhadap folder produksi")
	}
	clean := filepath.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("path keluar dari folder produksi")
	}
	return clean, nil
}

// SafeJoin joins rel under root and returns an absolute path that is guaranteed
// to stay inside root, also after resolving symlinks. It rejects empty and
// absolute paths, ".." escapes, and a rel that resolves to root itself.
func SafeJoin(root, rel string) (string, error) {
	clean, err := CleanRel(rel)
	if err != nil {
		return "", err
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", err
	}
	target := filepath.Join(realRoot, clean)

	// Resolve the deepest existing ancestor (target itself when it exists), then
	// re-attach the not-yet-existing tail.
	existing, tail := target, ""
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		} else if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return "", errors.New("path tidak valid")
		}
		tail = filepath.Join(filepath.Base(existing), tail)
		existing = parent
	}
	resolved, err := filepath.EvalSymlinks(existing) // fails on dangling links: reject
	if err != nil {
		return "", errors.New("path tidak valid")
	}
	final := filepath.Join(resolved, tail)
	if final == realRoot || !strings.HasPrefix(final, realRoot+string(filepath.Separator)) {
		return "", errors.New("path keluar dari folder produksi")
	}
	return final, nil
}
