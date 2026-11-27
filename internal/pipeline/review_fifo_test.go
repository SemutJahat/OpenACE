//go:build unix

package pipeline

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A FIFO swapped in for review.json after the output check is refused at
// once: opening it must not wait for a writer while the engine's lock is
// held.
func TestReadReviewRefusesFIFO(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, reviewFile), 0o644); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, _, err := readReview(dir)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, errReviewIrregular) || err.Error() != "not a regular file" {
			t.Fatalf("readReview of a FIFO: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("readReview blocked on a FIFO review.json")
	}
}
