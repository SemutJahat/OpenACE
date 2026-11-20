// Package home resolves OpenACE's on-disk locations.
package home

import (
	"os"
	"path/filepath"
)

// Dir returns OPENACE_HOME, or ~/.openace by default.
func Dir() string {
	if d := os.Getenv("OPENACE_HOME"); d != "" {
		return d
	}
	h, err := os.UserHomeDir()
	if err != nil {
		h = "."
	}
	return filepath.Join(h, ".openace")
}

func DBPath() string     { return filepath.Join(Dir(), "openace.db") }
func SocketPath() string { return filepath.Join(Dir(), "openace.sock") }

func SessionDir(id string) string { return filepath.Join(Dir(), "sessions", id) }
