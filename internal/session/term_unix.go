//go:build !windows

package session

import (
	"os"
	"os/exec"
	"syscall"

	"github.com/creack/pty"
)

// ptyTerm is a process in a Unix PTY, the leader of its own session and
// process group.
type ptyTerm struct {
	cmd  *exec.Cmd
	ptmx *os.File
}

// startTerm runs path with argv (argv[0] is the name the program sees) in dir,
// with env, in a new cols×rows pseudo-terminal.
func startTerm(path string, argv, env []string, dir string, cols, rows uint16) (term, error) {
	cmd := exec.Command(path)
	cmd.Args = append([]string(nil), argv...)
	cmd.Dir = dir
	cmd.Env = env
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		return nil, err
	}
	return &ptyTerm{cmd: cmd, ptmx: ptmx}, nil
}

func (t *ptyTerm) Read(p []byte) (int, error)  { return t.ptmx.Read(p) }
func (t *ptyTerm) Write(p []byte) (int, error) { return t.ptmx.Write(p) }

func (t *ptyTerm) Resize(cols, rows uint16) error {
	return pty.Setsize(t.ptmx, &pty.Winsize{Cols: cols, Rows: rows})
}

func (t *ptyTerm) Wait() int {
	_ = t.cmd.Wait()
	return exitCode(t.cmd.ProcessState)
}

func (t *ptyTerm) Terminate() { t.signal(syscall.SIGTERM) }
func (t *ptyTerm) Kill()      { t.signal(syscall.SIGKILL) }
func (t *ptyTerm) Close() error {
	return t.ptmx.Close()
}

// signal sends sig to the process group (the PTY's session leader and its
// children).
func (t *ptyTerm) signal(sig syscall.Signal) {
	if t.cmd.Process == nil {
		return
	}
	if err := syscall.Kill(-t.cmd.Process.Pid, sig); err != nil {
		_ = t.cmd.Process.Signal(sig)
	}
}

func exitCode(ps *os.ProcessState) int {
	if ps == nil {
		return -1
	}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return ps.ExitCode()
}
