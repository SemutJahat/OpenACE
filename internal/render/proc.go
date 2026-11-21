package render

import (
	"bytes"
	"context"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// termGrace is how long a cancelled command's process group has after
// SIGTERM to end on its own (Remotion closes Chrome on SIGTERM) before the
// whole process tree is SIGKILLed. A var so tests can shorten it.
var termGrace = 3 * time.Second

// proc is a command run in its own process group. When its context ends,
// the group gets SIGTERM, then after termGrace SIGKILL, and so does every
// process group of its descendants: Remotion starts Chrome detached, in a
// group of its own that a signal to the command's group never reaches.
// Descendants are looked up while the command is alive, because once it
// dies they are reparented and no longer linked to it.
type proc struct {
	*exec.Cmd

	mu     sync.Mutex
	pids   map[int]bool  // descendants seen
	groups map[int]bool  // their process groups other than the command's own
	esc    chan struct{} // closed when the SIGKILL escalation is over; nil until cancelled
	exited chan struct{} // closed once the command has exited
}

// command builds a command in its own process group; cancelling ctx ends
// its whole process tree (see proc). Run returns only once that is done.
func (m *Manager) command(ctx context.Context, dir, name string, args ...string) *proc {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = m.env()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	p := &proc{Cmd: cmd, pids: map[int]bool{}, groups: map[int]bool{}, exited: make(chan struct{})}
	cmd.Cancel = p.terminate
	// Pipes held open by a process nothing could kill are closed this long
	// after cancel, past the SIGKILL escalation.
	cmd.WaitDelay = termGrace + 2*time.Second
	return p
}

// Run runs the command, then SIGKILLs what is left of its process group and
// of every descendant group seen while cancelling it.
func (p *proc) Run() error {
	err := p.Cmd.Run()
	close(p.exited)
	p.mu.Lock()
	esc := p.esc
	p.mu.Unlock()
	if esc != nil {
		<-esc
	}
	p.kill()
	return err
}

// terminate is the command's Cancel: it notes the descendants, sends SIGTERM
// to the command's group, and SIGKILLs the whole tree if the command has not
// exited within termGrace.
func (p *proc) terminate() error {
	p.snapshot()
	_ = syscall.Kill(-p.Process.Pid, syscall.SIGTERM)
	esc := make(chan struct{})
	p.mu.Lock()
	p.esc = esc
	p.mu.Unlock()
	go func() {
		defer close(esc)
		t := time.NewTimer(termGrace)
		defer t.Stop()
		select {
		case <-p.exited:
		case <-t.C:
			// Still alive: note descendants started since, while they are
			// still linked to the command, then kill everything.
			p.snapshot()
			p.kill()
		}
	}()
	return nil
}

// snapshot adds the command's current descendants and their process groups.
func (p *proc) snapshot() {
	if p.Process == nil {
		return
	}
	root := p.Process.Pid
	pids, groups := descendants(root)
	self := syscall.Getpgrp()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, pid := range pids {
		p.pids[pid] = true
	}
	for _, g := range groups {
		if g > 1 && g != root && g != self {
			p.groups[g] = true
		}
	}
}

// kill SIGKILLs the command's group, every descendant group and every
// descendant seen (ESRCH ignored).
func (p *proc) kill() {
	if p.Process == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_ = syscall.Kill(-p.Process.Pid, syscall.SIGKILL)
	for g := range p.groups {
		_ = syscall.Kill(-g, syscall.SIGKILL)
	}
	for pid := range p.pids {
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
