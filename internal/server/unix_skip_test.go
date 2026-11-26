package server

import (
	"os/exec"
	"runtime"
	"testing"
)

// needsSh skips a test that runs sh scripts, which Windows does not have.
func needsSh(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
}

// needsUnix skips a test that relies on Unix permission bits or symlinks.
func needsUnix(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs Unix permissions or symlinks")
	}
}

// needsTool skips a test that runs the Unix tool name (sleep, cat) on
// Windows when it is not on PATH; it is there when Git's usr\bin is.
func needsTool(t *testing.T, name string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		return
	}
	if _, err := exec.LookPath(name); err != nil {
		t.Skipf("needs %s on PATH", name)
	}
}
