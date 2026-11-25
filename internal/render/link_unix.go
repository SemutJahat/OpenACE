//go:build !windows

package render

import "os"

// linkDir makes link point at target (already absolute) with a symlink,
// leaving a real folder at link alone and replacing a link to another
// place.
func linkDir(link, target string) error {
	st, err := os.Lstat(link)
	switch {
	case err == nil && st.Mode()&os.ModeSymlink != 0:
		if cur, err := os.Readlink(link); err == nil && cur == target {
			return nil
		}
		if err := os.Remove(link); err != nil {
			return err
		}
	case err == nil:
		return nil // a real folder: leave the owner's setup alone
	case !os.IsNotExist(err):
		return err
	}
	return os.Symlink(target, link)
}
