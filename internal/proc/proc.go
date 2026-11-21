// Package proc runs child processes the way OpenACE needs them: each in a
// process group of its own, without OPENACE_* variables, and with the whole
// process tree ended when the context ends.
package proc

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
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
// linked to it.
type Cmd struct {
	*exec.Cmd

	// Grace is the time between SIGTERM and SIGKILL; 0 is DefaultGrace.
	// Set it before Run.
	Grace time.Duration

	mu     sync.Mutex
	pids   map[int]bool  // descendants seen
	groups map[int]bool  // their process groups other than the command's own
	esc    chan struct{} // closed when the SIGKILL escalation is over; nil until cancelled
	exited chan struct{} // closed once the command has exited
}

// Command builds a command in its own process group whose environment is
// Env(); cancelling ctx ends its whole process tree (see Cmd). Callers may
// change Dir, Env, Stdout and the like before Run.
func Command(ctx context.Context, name string, args ...string) *Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = Env()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c := &Cmd{Cmd: cmd, pids: map[int]bool{}, groups: map[int]bool{}, exited: make(chan struct{})}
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
	err := c.Cmd.Run()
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

// terminate is the command's Cancel: it notes the descendants, sends SIGTERM
// to the command's group, and SIGKILLs the whole tree if the command has not
// exited within Grace.
func (c *Cmd) terminate() error {
	c.snapshot()
	_ = syscall.Kill(-c.Process.Pid, syscall.SIGTERM)
	esc := make(chan struct{})
	c.mu.Lock()
	c.esc = esc
	c.mu.Unlock()
	go func() {
		defer close(esc)
		t := time.NewTimer(c.grace())
		defer t.Stop()
		select {
		case <-c.exited:
		case <-t.C:
			// Still alive: note descendants started since, while they are
			// still linked to the command, then kill everything.
			c.snapshot()
			c.kill()
		}
	}()
	return nil
}

// snapshot adds the command's current descendants and their process groups.
func (c *Cmd) snapshot() {
	if c.Process == nil {
		return
	}
	root := c.Process.Pid
	pids, groups := descendants(root)
	self := syscall.Getpgrp()
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, pid := range pids {
		c.pids[pid] = true
	}
	for _, g := range groups {
		if g > 1 && g != root && g != self {
			c.groups[g] = true
		}
	}
}

// kill SIGKILLs the command's group, every descendant group and every
// descendant seen (ESRCH ignored).
func (c *Cmd) kill() {
	if c.Process == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
	for g := range c.groups {
		_ = syscall.Kill(-g, syscall.SIGKILL)
	}
	for pid := range c.pids {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

// descendants lists, from ps, the PIDs of every descendant of root and
// their process groups. On error it returns nothing.
func descendants(root int) (pids, groups []int) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ps, err := exec.LookPath("ps")
	if err != nil {
		ps = "/bin/ps"
	}
	out, err := exec.CommandContext(ctx, ps, "-A", "-o", "pid=", "-o", "ppid=", "-o", "pgid=").Output()
	if err != nil {
		return nil, nil
	}
	type entry struct{ pid, pgid int }
	children := map[int][]entry{}
	for _, line := range bytes.Split(out, []byte("\n")) {
		f := strings.Fields(string(line))
		if len(f) != 3 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		pgid, err3 := strconv.Atoi(f[2])
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		children[ppid] = append(children[ppid], entry{pid, pgid})
	}
	seen := map[int]bool{root: true}
	queue := []int{root}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, c := range children[cur] {
			if seen[c.pid] {
				continue
			}
			seen[c.pid] = true
			pids = append(pids, c.pid)
			groups = append(groups, c.pgid)
			queue = append(queue, c.pid)
		}
	}
	return pids, groups
}
