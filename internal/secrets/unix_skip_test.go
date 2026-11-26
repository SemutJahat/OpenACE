package secrets

import (
	"runtime"
	"testing"
)

// needsUnix skips a test that relies on Unix permission bits or symlinks.
func needsUnix(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs Unix permissions or symlinks")
	}
}
