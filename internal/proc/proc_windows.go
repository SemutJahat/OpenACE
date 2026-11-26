//go:build windows

package proc

import (
	"syscall"
	"time"
)

// osState is what a Windows command remembers to end its process tree: the
// Job Object it runs in.
type osState struct {
	job *Job // set by start; kept after Run so the Job's final state can be read

	// activeAfterKill is how many processes the Job still held once kill had
	// ended it (0 when all is well); recorded because the Job is closed then.
	activeAfterKill uint32
}

func (c *Cmd) init() {}

// sysAttr runs the command without a console window and as the root of its
// own process group.
func sysAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: CreateNewProcessGroup | CreateNoWindow}
}

// start runs the command in a new Job (see StartInJob). It must not hold
// c.mu while the command starts: terminate, the command's Cancel, takes it.
func (c *Cmd) start() error {
	j, err := StartInJob(c.Cmd)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.job = j
	c.mu.Unlock()
	return nil
}

// terminate is the command's Cancel. Windows has no SIGTERM a GUI process
// without a console can send, so there is no grace: the whole Job ends now.
// Grace still sets WaitDelay, in Run.
func (c *Cmd) terminate() error {
	c.mu.Lock()
	j := c.job
	c.mu.Unlock()
	if j == nil {
		return c.Process.Kill()
	}
	j.Terminate()
	return nil
}

// kill ends what is left in the Job and closes it.
func (c *Cmd) kill() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.job == nil {
		return
	}
	c.job.Terminate()
	// Termination is asynchronous: wait for the Job to empty (briefly) so Run
	// returns with the tree gone.
	deadline := time.Now().Add(2 * time.Second)
	for {
		n, err := c.job.active()
		if err == nil {
			c.activeAfterKill = n
		}
		if err != nil || n == 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = c.job.Close()
}
