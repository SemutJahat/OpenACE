//go:build !windows

package session

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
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
				tm, err := startTerm(path, []string{"printf", "hi"}, os.Environ(), t.TempDir(), 80, 24)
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

// TestOpenPTYRetriesRedriveOpen: openPTY opens again on errRedriveOpen, a
// bounded number of times, and returns any other error at once.
func TestOpenPTYRetriesRedriveOpen(t *testing.T) {
	orig := ptyOpen
	t.Cleanup(func() { ptyOpen = orig })
	other := errors.New("no PTY")
	for _, tc := range []struct {
		name      string
		fails     int   // calls failing with fail before an open works
		fail      error // the error those calls return
		wantCalls int
		wantErr   error
	}{
		{"works", 0, nil, 1, nil},
		{"redrive then works", 2, errRedriveOpen, 3, nil},
		{"redrive every time", ptyOpenTries + 3, errRedriveOpen, ptyOpenTries, errRedriveOpen},
		{"other error", 3, other, 1, other},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			ptyOpen = func() (*os.File, *os.File, error) {
				calls++
				if calls <= tc.fails {
					return nil, nil, tc.fail
				}
				return orig()
			}
			ptmx, tty, err := openPTY()
			if err == nil {
				_ = ptmx.Close()
				_ = tty.Close()
			}
			if !errors.Is(err, tc.wantErr) || (tc.wantErr == nil) != (err == nil) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if calls != tc.wantCalls {
				t.Fatalf("%d opens, want %d", calls, tc.wantCalls)
			}
		})
	}
}

// TestOpenPTYManyProcesses: PTYs opened by several processes at once all
// open. On macOS open("/dev/ptmx") then now and then fails with
// errRedriveOpen; this runs the test binary several times, each opening
// PTYs from many goroutines. Without the retry it fails every run.
func TestOpenPTYManyProcesses(t *testing.T) {
	const procs, workers, opens = 6, 8, 200
	if os.Getenv("OPENACE_PTY_STRESS") == "1" {
		var wg sync.WaitGroup
		errs := make(chan error, workers)
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < opens; i++ {
					ptmx, tty, err := openPTY()
					if err != nil {
						errs <- err
						return
					}
					_ = ptmx.Close()
					_ = tty.Close()
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Errorf("openPTY: %v", err)
		}
		return
	}
	if runtime.GOOS != "darwin" {
		t.Skip("errRedriveOpen is macOS only")
	}
	// Opening thousands of PTYs at once from several processes strains the
	// macOS PTY driver (a TIOCPTYGRANT once spun for minutes under heavy
	// load), so CI does not run this; TestOpenPTYRetriesRedriveOpen covers
	// the retry.
	if os.Getenv("OPENACE_PTY_STRESS_TEST") != "1" {
		t.Skip("set OPENACE_PTY_STRESS_TEST=1 to run")
	}
	var wg sync.WaitGroup
	out := make([]string, procs)
	for p := range out {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cmd := exec.Command(os.Args[0], "-test.run=^TestOpenPTYManyProcesses$", "-test.count=1")
			cmd.Env = append(os.Environ(), "OPENACE_PTY_STRESS=1")
			if b, err := cmd.CombinedOutput(); err != nil {
				out[p] = fmt.Sprintf("process %d: %v\n%s", p, err, b)
			}
		}()
	}
	wg.Wait()
	for _, o := range out {
		if o != "" {
			t.Error(o)
		}
	}
}
