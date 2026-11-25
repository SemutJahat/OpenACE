package desktop

import (
	"path/filepath"
	"strings"
)

// WantsCLI reports whether the app binary, run with argv (os.Args), should
// act as the openace CLI rather than open the app. It is the CLI when
// invoked as `openace` (the command link agents run) or given any argument
// besides macOS's -psn_ launch argument, so `openace --help` or a mistyped
// command prints usage and fails instead of raising the window.
func WantsCLI(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	if filepath.Base(argv[0]) == "openace" {
		return true
	}
	return len(CLIArgs(argv)) > 0
}

// CLIArgs is argv without the program name and macOS's -psn_ arguments.
func CLIArgs(argv []string) []string {
	var args []string
	for i, a := range argv {
		if i == 0 || strings.HasPrefix(a, "-psn_") {
			continue
		}
		args = append(args, a)
	}
	return args
}
