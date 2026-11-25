//go:build windows

package image

import (
	"os/exec"
	"sync"
	"syscall"

	"openace/internal/proc"
)

const (
	createNewProcessGroup = 0x00000200
	createNoWindow        = 0x08000000
)

// isolate runs cmd without a console window and inside a Job Object, so that
// a timeout, and cleanup after a normal exit, end the CLI's whole process
// tree.
func isolate(cmd *exec.Cmd) (start func() error, cleanup func()) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewProcessGroup | createNoWindow}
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
		mu.Lock()
		defer mu.Unlock()
		j, err := proc.NewJob()
		if err != nil {
			return err
		}
		if err := cmd.Start(); err != nil {
			_ = j.Close()
			return err
		}
		if err := j.Assign(cmd.Process); err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			_ = j.Close()
			return err
		}
		job = j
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
