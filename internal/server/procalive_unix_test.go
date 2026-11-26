//go:build !windows

package server

import "syscall"

// processAlive reports whether process pid still exists.
func processAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func killProcess(pid int) { _ = syscall.Kill(pid, syscall.SIGKILL) }
