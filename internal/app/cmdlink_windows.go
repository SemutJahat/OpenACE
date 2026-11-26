//go:build windows

package app

import (
	"debug/pe"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CommandPath returns the program agents' OPENACE_BIN points at and the
// folder to put first on their PATH. The installer ships bin\openace.exe
// next to the app's exe; running as the console openace.exe itself also
// works. Windows file names ignore case, so the GUI app OpenACE.exe also
// matches the name: only a console-subsystem exe counts. runBin is unused:
// nothing is linked on Windows. When neither exists the error is reported and
// bin stays exe.
func CommandPath(runBin, exe string) (bin, dir string, err error) {
	bundled := filepath.Join(filepath.Dir(exe), "bin", "openace.exe")
	if fi, serr := os.Stat(bundled); serr == nil && !fi.IsDir() {
		return bundled, filepath.Dir(bundled), nil
	}
	if strings.EqualFold(filepath.Base(exe), "openace.exe") && isConsoleExe(exe) {
		return exe, filepath.Dir(exe), nil
	}
	return exe, "", fmt.Errorf("perintah openace: bin\\openace.exe tidak ada di samping %s", exe)
}

// isConsoleExe reports whether path is a PE image for the Windows console
// subsystem (cmd waits for it and shows its output); a GUI exe or anything
// unreadable is not.
func isConsoleExe(path string) bool {
	f, err := pe.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	switch h := f.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		return h.Subsystem == pe.IMAGE_SUBSYSTEM_WINDOWS_CUI
	case *pe.OptionalHeader32:
		return h.Subsystem == pe.IMAGE_SUBSYSTEM_WINDOWS_CUI
	}
	return false
}
