package nodeinst

import (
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
