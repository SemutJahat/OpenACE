//go:build windows

// Package loginpath makes the PATH of a GUI app match the user's terminals.
// On Windows that is the machine and user Path in the registry, which an app
// started before an installer changed them does not see.
package loginpath

import (
	"os"

	"golang.org/x/sys/windows/registry"
)

// readRegistryPath reads the Path value of key under root, expanded.
func readRegistryPath(root registry.Key, path string) (string, error) {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer k.Close()
	// Path is REG_SZ or REG_EXPAND_SZ; expanding is harmless for the former.
	s, _, err := k.GetStringValue("Path")
	if err != nil {
		return "", err
	}
	return registry.ExpandString(s)
}

// Apply sets this process's PATH to the machine Path, then the user Path,
// then what PATH already held, and reports whether it did. A missing user
// Path is normal; only when both reads fail does PATH stay and the error
// go to logf.
func Apply(logf func(string, ...any)) bool {
	machine, merr := readRegistryPath(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`)
	user, uerr := readRegistryPath(registry.CURRENT_USER, `Environment`)
	if merr != nil && uerr != nil {
		logf("openace: could not read PATH from the registry: %v; %v", merr, uerr)
		return false
	}
	expand := func(s string) string {
		if e, err := registry.ExpandString(s); err == nil {
			return e
		}
		return s
	}
	path := MergePath(machine, user, os.Getenv("PATH"), ";", expand, true)
	if err := os.Setenv("PATH", path); err != nil {
		logf("openace: could not set PATH: %v", err)
		return false
	}
	return true
}
