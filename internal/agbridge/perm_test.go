package agbridge

import (
	"io/fs"
	"runtime"
)

// permOK reports whether mode has the wanted Unix permission bits. Windows
// has no such bits (Go reports 0666 or 0777 there), so any mode passes.
func permOK(mode fs.FileMode, want fs.FileMode) bool {
	return runtime.GOOS == "windows" || mode.Perm() == want
}
