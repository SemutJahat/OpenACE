//go:build windows

package fetch

import "testing"

func needsSh(t *testing.T) {
	t.Helper()
	t.Skip("needs sh")
}

// pidAlive is only used by tests that first call needsSh, which skips here.
func pidAlive(pid int) bool { return false }

func killPid(pid int) {}
