//go:build !windows

package safeopen

import (
	"os"
	"syscall"
)

// NoFollow opens path read-only and refuses a symlink as its last
// component. It never blocks on a FIFO.
func NoFollow(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}

// NonBlock opens path read-only without waiting for a writer on a FIFO.
func NonBlock(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
