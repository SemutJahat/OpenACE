package session

import "io"

// term is an agent process running in a pseudo-terminal.
type term interface {
	io.ReadWriter
	Resize(cols, rows uint16) error
	// Wait waits for the process and returns its exit code (128+signal when a
	// signal ended it on Unix).
	Wait() int
	// Terminate asks the process tree to end: SIGTERM to its group on Unix,
	// closing the pseudo console on Windows.
	Terminate()
	// Kill ends the whole process tree now.
	Kill()
	// Close closes the terminal; Read then returns an error once drained.
	Close() error
}
