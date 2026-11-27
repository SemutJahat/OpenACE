//go:build windows

package render

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"openace/internal/proc"
)

// linkDir makes link a directory junction to target (already absolute). A
// junction needs no privilege, unlike a symlink. A real folder at link is
// left alone; a junction to another place is replaced.
func linkDir(link, target string) error {
	st, err := os.Lstat(link)
	switch {
	case err == nil && st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0:
		if cur, err := os.Readlink(link); err == nil && sameDir(cur, target) {
			return nil
		}
		if err := os.Remove(link); err != nil { // removes the junction only
			return err
		}
	case err == nil:
		return nil // a real folder: leave the owner's setup alone
	case !os.IsNotExist(err):
		return err
	}
	return makeJunction(link, target)
}

// sameDir compares a link's recorded target with want, ignoring the NT
// namespace prefix, case and a trailing separator.
func sameDir(cur, want string) bool {
	for _, p := range []string{`\??\`, `\\?\`} {
		cur = strings.TrimPrefix(cur, p)
	}
	return strings.EqualFold(filepath.Clean(cur), filepath.Clean(want))
}

// makeJunction runs mklink /J. cmd.exe parses the whole line, so the paths
// go in double quotes and a path with a character cmd.exe could read as
// syntax is refused instead of escaped.
func makeJunction(link, target string) error {
	for _, p := range []string{link, target} {
		if strings.ContainsAny(p, "\"%!^&|<>\r\n") {
			return fmt.Errorf("the path cannot be used for a junction: %q", p)
		}
	}
	exe := cmdExe()
	cmd := exec.Command(exe)
	proc.HideWindow(cmd)
	// The outer quotes are stripped by /s; the line is passed verbatim, so
	// Go does not re-quote the arguments.
	cmd.SysProcAttr.CmdLine = `"` + exe + `" /d /s /c "mklink /J "` + link + `" "` + target + `""`
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(out.String())
		if msg == "" {
			msg = err.Error()
		}
		return errors.New("could not create the node_modules junction: " + msg)
	}
	return nil
}

func cmdExe() string {
	if root := os.Getenv("SystemRoot"); root != "" {
		return filepath.Join(root, "System32", "cmd.exe")
	}
	if spec := os.Getenv("ComSpec"); spec != "" {
		return spec
	}
	return `C:\Windows\System32\cmd.exe`
}
