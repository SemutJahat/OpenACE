//go:build !windows

package image

import (
	"os/exec"
	"syscall"
)

// isolate puts cmd in a process group of its own and returns how to start it
// and how to end what it leaves behind. Cancelling the command's context and
// cleanup both SIGKILL the whole group.
func isolate(cmd *exec.Cmd) (start func() error, cleanup func()) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cleanup = func() {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	}
	return cmd.Start, cleanup
}
