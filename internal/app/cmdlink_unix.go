//go:build !windows

// Package app holds the pieces the desktop app and `openace serve` share.
package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// EnsureCommandLink makes dir (0700) hold a symlink "openace" to exe, so
// agents can run the plain `openace` command from their PATH. It replaces
// a symlink that points elsewhere and returns dir. A regular file already
// at dir/openace is left alone and reported.
func EnsureCommandLink(dir, exe string) (string, error) {
	target, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("openace command: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("openace command: %w", err)
	}
	link := filepath.Join(dir, "openace")
	fi, err := os.Lstat(link)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return "", fmt.Errorf("openace command: %w", err)
	case fi.Mode()&fs.ModeSymlink == 0:
		return "", fmt.Errorf("openace command: %s already exists and is not a symlink", link)
	default:
		if cur, err := os.Readlink(link); err == nil && cur == target {
			return dir, nil
		}
		if err := os.Remove(link); err != nil {
			return "", fmt.Errorf("openace command: %w", err)
		}
	}
	if err := os.Symlink(target, link); err != nil {
		return "", fmt.Errorf("openace command: %w", err)
	}
	return dir, nil
}

// CommandPath returns the program agents' OPENACE_BIN points at (exe itself)
// and the folder to put first on their PATH, which holds an `openace` link
// to exe in runBin.
func CommandPath(runBin, exe string) (bin, dir string, err error) {
	dir, err = EnsureCommandLink(runBin, exe)
	return exe, dir, err
}
