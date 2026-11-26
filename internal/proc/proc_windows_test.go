//go:build windows

package proc

import (
	"context"
	"testing"
	"time"
)

// TestJobKillsTree: a command with a background child; when the context ends
// Run returns promptly and the command's Job holds no process any more.
func TestJobKillsTree(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	c := Command(ctx, "cmd.exe", "/c", "start /b ping -n 60 127.0.0.1 >nul & ping -n 60 127.0.0.1 >nul")
	start := time.Now()
	sawChildren := make(chan uint32, 1)
	go func() {
		// Wait until the command and its child are both in the Job.
		var n uint32
		for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			c.mu.Lock()
			j := c.job
			c.mu.Unlock()
			if j == nil {
				continue
			}
			if n, _ = j.active(); n >= 2 {
				break
			}
		}
		sawChildren <- n
	}()
	_ = c.Run()
	if n := <-sawChildren; n < 2 {
		t.Fatalf("only %d processes were in the Job before cancel", n)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("Run took %v", d)
	}
	if c.job == nil {
		t.Fatal("command never ran in a Job")
	}
	if c.activeAfterKill != 0 {
		t.Fatalf("Job still held %d processes after Run", c.activeAfterKill)
	}
}
