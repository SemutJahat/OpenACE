//go:build !windows

package session

import (
	"errors"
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
	// tty is our descriptor of the PTY's slave side, held until the process
	// was reaped. On macOS the master reads EOF, dropping output not read
	// yet, once the last slave descriptor is closed: a program that prints
	// and exits at once would otherwise often lose its output.
	tty *os.File
}

// errRedriveOpen is EREDRIVEOPEN (-6), a code internal to the macOS kernel
// that open("/dev/ptmx") now and then returns while other processes open
// PTYs at the same moment. Opening again works.
var errRedriveOpen = syscall.Errno(^uintptr(5))

// ptyOpenTries bounds how often openPTY opens a PTY.
const ptyOpenTries = 5

// ptyOpen opens a PTY; tests replace it.
var ptyOpen = pty.Open

// openPTY opens a PTY, opening again on errRedriveOpen.
func openPTY() (ptmx, tty *os.File, err error) {
	for try := 0; try < ptyOpenTries; try++ {
		if ptmx, tty, err = ptyOpen(); !errors.Is(err, errRedriveOpen) {
			break
		}
	}
	return ptmx, tty, err
}

// startTerm runs path with argv (argv[0] is the name the program sees) in dir,
// with env, in a new cols×rows pseudo-terminal.
func startTerm(path string, argv, env []string, dir string, cols, rows uint16) (term, error) {
	cmd := exec.Command(path)
	cmd.Args = append([]string(nil), argv...)
	cmd.Dir = dir
	cmd.Env = env
	ptmx, tty, err := openPTY()
	if err != nil {
		return nil, err
	}
	if err := pty.Setsize(ptmx, &pty.Winsize{Cols: cols, Rows: rows}); err != nil {
		_ = ptmx.Close()
		_ = tty.Close()
		return nil, err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		_ = ptmx.Close()
		_ = tty.Close()
		return nil, err
	}
	return &ptyTerm{cmd: cmd, ptmx: ptmx, tty: tty}, nil
}

func (t *ptyTerm) Read(p []byte) (int, error)  { return t.ptmx.Read(p) }
func (t *ptyTerm) Write(p []byte) (int, error) { return t.ptmx.Write(p) }

func (t *ptyTerm) Resize(cols, rows uint16) error {
	return pty.Setsize(t.ptmx, &pty.Winsize{Cols: cols, Rows: rows})
}

// Wait reaps the process, then lets go of our slave descriptor: Read
// returns what is left and then an error once no child holds the terminal.
func (t *ptyTerm) Wait() int {
	_ = t.cmd.Wait()
	_ = t.tty.Close()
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
