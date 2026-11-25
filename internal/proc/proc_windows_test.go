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
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	c := Command(ctx, "cmd.exe", "/c", "start /b ping -n 60 127.0.0.1 >nul & ping -n 60 127.0.0.1 >nul")
	start := time.Now()
	_ = c.Run()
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
