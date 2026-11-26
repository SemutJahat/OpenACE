//go:build !windows

package image

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A child left running after the CLI exits neither delays the answer nor
// survives it.
func TestCLIKillsLeftoversAfterExit(t *testing.T) {
	work := t.TempDir()
	start := time.Now()
	res, err := CLI{Command: `/bin/sh -c 'sleep 30 & echo $! > child; cp "$0" "$1"' ` + writeFixture(t) + ` {out}`}.Generate(context.Background(),
		Request{Prompt: "p", Out: filepath.Join(work, "o.png"), Dir: work})
	if err != nil || len(res.Data) == 0 {
		t.Fatalf("err %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("took %v", time.Since(start))
	}
	b, _ := os.ReadFile(filepath.Join(work, "child"))
	var pid int
	fmt.Sscan(string(b), &pid)
	if pid == 0 {
		t.Fatal("no child pid")
	}
	deadline := time.Now().Add(3 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("child %d still alive", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestCLITimeoutKillsGroup(t *testing.T) {
	work := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := CLI{Command: `/bin/sh -c 'sleep 30 & echo $! > child; wait' {out}`}.Generate(ctx, Request{Prompt: "p", Out: filepath.Join(work, "o.png"), Dir: work})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("took %v", time.Since(start))
	}
	b, err := os.ReadFile(filepath.Join(work, "child"))
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	fmt.Sscan(string(b), &pid)
	deadline := time.Now().Add(3 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("child %d still alive", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
