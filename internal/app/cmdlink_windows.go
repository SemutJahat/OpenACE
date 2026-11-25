//go:build windows

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CommandPath returns the program agents' OPENACE_BIN points at and the
// folder to put first on their PATH. The installer ships bin\openace.exe
// next to the app's exe; running as openace.exe itself also works. runBin is
// unused: nothing is linked on Windows. When neither exists the error is
// reported and bin stays exe.
func CommandPath(runBin, exe string) (bin, dir string, err error) {
	bundled := filepath.Join(filepath.Dir(exe), "bin", "openace.exe")
	if fi, serr := os.Stat(bundled); serr == nil && !fi.IsDir() {
		return bundled, filepath.Dir(bundled), nil
	}
	if strings.EqualFold(filepath.Base(exe), "openace.exe") {
		return exe, filepath.Dir(exe), nil
	}
	return exe, "", fmt.Errorf("perintah openace: bin\\openace.exe tidak ada di samping %s", exe)
}
