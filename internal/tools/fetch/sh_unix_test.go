//go:build !windows

package fetch

import (
	"syscall"
	"testing"
)

func needsSh(t *testing.T) { t.Helper() }

func pidAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func killPid(pid int) { _ = syscall.Kill(pid, syscall.SIGKILL) }
