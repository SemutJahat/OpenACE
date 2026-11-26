//go:build !windows

package proc

import (
	"bytes"
	"context"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// osState is what a Unix command remembers to end its process tree.
type osState struct {
	pids   map[int]bool // descendants seen
	groups map[int]bool // their process groups other than the command's own
}

func (c *Cmd) init() {
	c.pids = map[int]bool{}
	c.groups = map[int]bool{}
}

// HideWindow makes cmd start without a console window on Windows; Unix has
// none, so it does nothing.
func HideWindow(cmd *exec.Cmd) {}

// sysAttr puts the command in a process group of its own.
func sysAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

func (c *Cmd) start() error { return c.Cmd.Start() }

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
