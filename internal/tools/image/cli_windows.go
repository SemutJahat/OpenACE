//go:build windows

package image

import (
	"os/exec"
	"sync"
	"syscall"

	"openace/internal/proc"
)

// isolate runs cmd without a console window and inside a Job Object, so that
// a timeout, and cleanup after a normal exit, end the CLI's whole process
// tree.
func isolate(cmd *exec.Cmd) (start func() error, cleanup func()) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: proc.CreateNewProcessGroup | proc.CreateNoWindow}
	var (
		mu  sync.Mutex
		job *proc.Job
	)
	cmd.Cancel = func() error {
		mu.Lock()
		defer mu.Unlock()
		if job == nil {
			return cmd.Process.Kill()
		}
		job.Terminate()
		return nil
	}
	start = func() error {
		j, err := proc.StartInJob(cmd)
		if err != nil {
			return err
		}
		mu.Lock()
		job = j
		mu.Unlock()
		return nil
	}
	cleanup = func() {
		mu.Lock()
		defer mu.Unlock()
		if job != nil {
			_ = job.Close()
		}
	}
	return start, cleanup
}

// openFlags: Windows has no O_NOFOLLOW; ReadImageFile still insists on a
// regular file.
const openFlags = 0
