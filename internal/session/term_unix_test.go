//go:build !windows

package session

import (
	"io"
	"os"
	"os/exec"
	"sync"
	"testing"
)

// TestTermKeepsOutputOfQuickExit: a program that prints and exits at once
// must not lose its output. On macOS the master side of a PTY reads EOF,
// dropping unread output, once the last slave descriptor is closed; with
// many programs running at once the program often exits before its output
// was read.
func TestTermKeepsOutputOfQuickExit(t *testing.T) {
	path, err := exec.LookPath("printf")
	if err != nil {
		t.Skip("printf not found")
	}
	const workers, runs = 8, 25
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		lost int
	)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < runs; i++ {
				tm, err := startQuick(t, path)
				if err != nil {
					t.Error(err)
					return
				}
				got := make(chan []byte, 1)
				go func() {
					b, _ := io.ReadAll(tm)
					got <- b
				}()
				tm.Wait()
				out := <-got
				_ = tm.Close()
				if string(out) != "hi" {
					mu.Lock()
					lost++
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	if lost > 0 {
		t.Fatalf("%d of %d quick programs lost their output", lost, workers*runs)
	}
}

// startQuick starts printf hi, retrying a few times: on macOS, opening many
// PTYs at once now and then fails (TIOCPTYGRANT, errno -6), which is not
// what this test is about.
func startQuick(t *testing.T, path string) (term, error) {
	var err error
	for try := 0; try < 5; try++ {
		var tm term
		if tm, err = startTerm(path, []string{"printf", "hi"}, os.Environ(), t.TempDir(), 80, 24); err == nil {
			return tm, nil
		}
	}
	return nil, err
}
