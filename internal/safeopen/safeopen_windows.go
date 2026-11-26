package safeopen

import (
	"errors"
	"os"
)

var errSymlink = errors.New("safeopen: path is a symlink or reparse point")

// NoFollow opens path read-only and refuses a symlink or other reparse
// point as its last component. Windows has no O_NOFOLLOW, so the path is
// checked with Lstat and the opened file must be the same file.
func NoFollow(path string) (*os.File, error) {
	li, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if li.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return nil, &os.PathError{Op: "open", Path: path, Err: errSymlink}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err == nil && !os.SameFile(li, fi) {
		err = &os.PathError{Op: "open", Path: path, Err: errSymlink}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// NonBlock opens path read-only. Windows has no FIFOs, so nothing can
// block.
func NonBlock(path string) (*os.File, error) {
	return os.Open(path)
}
