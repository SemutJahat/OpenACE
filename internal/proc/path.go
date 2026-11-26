package proc

import (
	"os"
	"runtime"
	"strings"
)

// PathFirst returns env with dir first in PATH. Every earlier PATH entry is
// replaced by one, built from the value that would take effect (the last).
// On Windows the name matches whatever its case, and the entry is written as
// Path.
func PathFirst(env []string, dir string) []string {
	return PathFirstFor(env, dir, runtime.GOOS == "windows", string(os.PathListSeparator))
}

// PathFirstFor is PathFirst with the OS rules given: fold matches the PATH
// name whatever its case, and sep joins the list.
func PathFirstFor(env []string, dir string, fold bool, sep string) []string {
	name := "PATH"
	if fold {
		name = "Path"
	}
	old := ""
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if ok && (k == "PATH" || fold && strings.EqualFold(k, "PATH")) {
			old = v
			continue
		}
		out = append(out, kv)
	}
	if old != "" {
		dir += sep + old
	}
	return append(out, name+"="+dir)
}

// IsExecutable reports whether p is a file this system can run (see
// IsExecutableFor).
func IsExecutable(p string) bool { return IsExecutableFor(p, runtime.GOOS) }

// IsExecutableFor reports whether p is a regular file that goos can run: on
// Windows, which has no execute bits (Go reports 0666 or 0444), any regular
// file; elsewhere one with an execute bit.
func IsExecutableFor(p, goos string) bool {
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	return goos == "windows" || fi.Mode().Perm()&0o111 != 0
}
