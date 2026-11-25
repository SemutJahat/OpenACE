//go:build !windows

package proc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func pidAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func waitDead(t *testing.T, pid int, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	for pidAlive(pid) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("process %d survived", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestEnvDropsOpenACEVars(t *testing.T) {
	t.Setenv("OPENACE_SOCKET", "/x")
	t.Setenv("OPENACE_KEEP_OUT", "y")
	t.Setenv("OTHER_VAR", "z")
	env := Env()
	var other bool
	for _, e := range env {
		if strings.HasPrefix(e, "OPENACE_") {
			t.Fatalf("env still has %q", e)
		}
		if e == "OTHER_VAR=z" {
			other = true
		}
	}
	if !other {
		t.Fatal("OTHER_VAR dropped")
	}
	out := &strings.Builder{}
	c := Command(context.Background(), "/bin/sh", "-c", `echo "[$OPENACE_SOCKET][$OTHER_VAR]"`)
	c.Stdout = out
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != "[][z]" {
		t.Fatalf("child saw %q", got)
	}
}

func TestCommandOwnProcessGroup(t *testing.T) {
	out := &strings.Builder{}
	c := Command(context.Background(), "/bin/sh", "-c", `echo "$$ $(ps -o pgid= -p $$)"`)
	c.Stdout = out
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	var pid, pgid int
	if _, err := fmt.Sscan(out.String(), &pid, &pgid); err != nil {
		t.Fatalf("output %q: %v", out.String(), err)
	}
	if pid != pgid {
		t.Fatalf("pid %d in group %d, want its own", pid, pgid)
	}
}

func TestRunKillsGroupOnTimeout(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	c := Command(ctx, "/bin/sh", "-c", `sleep 60 &
echo $! > "`+pidFile+`"
wait
`)
	start := time.Now()
	err := c.Run()
	if err == nil || ctx.Err() == nil {
		t.Fatalf("err = %v, ctx = %v", err, ctx.Err())
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("Run did not return promptly")
	}
	var pid int
	b, _ := os.ReadFile(pidFile)
	if _, err := fmt.Sscan(string(b), &pid); err != nil {
		t.Fatal(err)
	}
	waitDead(t, pid, 3*time.Second)
}

// TestRunKillsDetachedDescendants: a child in a process group of its own
// is out of reach of a signal to the command's group; it must die too,
// both when the command exits on SIGTERM and when it ignores SIGTERM until
// the SIGKILL after Grace.
func TestRunKillsDetachedDescendants(t *testing.T) {
	perl, err := exec.LookPath("perl")
	if err != nil {
		t.Skip("perl tidak ada")
	}
	for name, trap := range map[string]string{"exits on SIGTERM": "", "ignores SIGTERM": "trap '' TERM\n"} {
		t.Run(name, func(t *testing.T) {
			pidFile := filepath.Join(t.TempDir(), "pids")
			script := trap + `"` + perl + `" -e 'setpgrp(0,0); sleep 60' &
echo "$$ $!" > "` + pidFile + `.tmp"
mv "` + pidFile + `.tmp" "` + pidFile + `"
wait
`
			ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
			defer cancel()
			c := Command(ctx, "/bin/sh", "-c", script)
			c.Grace = time.Second
			moved := make(chan error, 1)
			go func() {
				deadline := time.Now().Add(time.Second)
				for time.Now().Before(deadline) {
					if b, err := os.ReadFile(pidFile); err == nil {
						var parent, child int
						if _, err := fmt.Sscan(string(b), &parent, &child); err != nil {
							moved <- err
							return
						}
						if g, err := syscall.Getpgid(child); err == nil && g != parent {
							moved <- nil
							return
						}
					}
					time.Sleep(20 * time.Millisecond)
				}
				moved <- errors.New("anak tidak pindah ke grup proses lain")
			}()
			start := time.Now()
			if err := c.Run(); err == nil {
				t.Fatal("Run returned nil after the context ended")
			}
			if time.Since(start) > 10*time.Second {
				t.Fatal("Run did not return promptly")
			}
			if err := <-moved; err != nil {
				t.Fatal(err)
			}
			var parent, child int
			b, _ := os.ReadFile(pidFile)
			if _, err := fmt.Sscan(string(b), &parent, &child); err != nil {
				t.Fatal(err)
			}
			waitDead(t, child, 2*time.Second)
		})
	}
}

func TestRunWithoutCancelIsPlain(t *testing.T) {
	c := Command(context.Background(), "/bin/sh", "-c", "exit 3")
	err := c.Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 3 {
		t.Fatalf("err = %v", err)
	}
}
