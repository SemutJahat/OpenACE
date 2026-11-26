// Package proc runs child processes the way OpenACE needs them: each in a
// process group of its own, without OPENACE_* variables, and with the whole
// process tree ended when the context ends.
package proc

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// DefaultGrace is how long a cancelled command's process group has after
// SIGTERM to end on its own before the whole process tree is SIGKILLed.
const DefaultGrace = 3 * time.Second

// Cmd is a command run in its own process group. When its context ends,
// the group gets SIGTERM, then after Grace SIGKILL, and so does every
// process group of its descendants: a tool may start a child detached, in a
// group of its own that a signal to the command's group never reaches
// (Remotion does so with Chrome). Descendants are looked up while the
// command is alive, because once it dies they are reparented and no longer
// linked to it. On Windows the command runs in a Job Object that ends the
// whole tree at once, with no grace period.
type Cmd struct {
	*exec.Cmd

	// Grace is the time between SIGTERM and SIGKILL; 0 is DefaultGrace.
	// Set it before Run.
	Grace time.Duration

	osState // per-OS bookkeeping for ending the process tree

	mu     sync.Mutex
	esc    chan struct{} // closed when the SIGKILL escalation is over; nil until cancelled
	exited chan struct{} // closed once the command has exited
}

// Command builds a command in its own process group whose environment is
// Env(); cancelling ctx ends its whole process tree (see Cmd). Callers may
// change Dir, Env, Stdout and the like before Run.
func Command(ctx context.Context, name string, args ...string) *Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = Env()
	cmd.SysProcAttr = sysAttr()
	c := &Cmd{Cmd: cmd, exited: make(chan struct{})}
	c.init()
	cmd.Cancel = c.terminate
	return c
}

// Env is the process environment without OPENACE_* variables.
func Env() []string {
	var out []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "OPENACE_") {
			out = append(out, e)
		}
	}
	return out
}

func (c *Cmd) grace() time.Duration {
	if c.Grace > 0 {
		return c.Grace
	}
	return DefaultGrace
}

// Run runs the command, then SIGKILLs what is left of its process group and
// of every descendant group seen while cancelling it. It returns only once
// that is done.
func (c *Cmd) Run() error {
	if c.Cmd.WaitDelay == 0 {
		// Pipes held open by a process nothing could kill are closed this
		// long after cancel, past the SIGKILL escalation.
		c.Cmd.WaitDelay = c.grace() + 2*time.Second
	}
	err := c.start()
	if err == nil {
		err = c.Cmd.Wait()
	}
	close(c.exited)
	c.mu.Lock()
	esc := c.esc
	c.mu.Unlock()
	if esc != nil {
		<-esc
	}
	c.kill()
	return err
}
