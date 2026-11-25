//go:build windows

// Package loginpath reads the PATH of the user's login shell. Windows needs
// nothing yet; its version comes in phase 2.
package loginpath

// Apply leaves PATH unchanged and reports false.
func Apply(logf func(string, ...any)) bool { return false }
