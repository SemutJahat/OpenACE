//go:build windows

// The pseudo console code is adapted from MyGo's
// plugins/terminal/internal/pty/pty_windows.go (github.com/egoist/mygo
// v0.6.4, MIT License, see third_party/mygo/LICENSE).

package session

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"openace/internal/proc"
)

var (
	kernel32                      = windows.NewLazySystemDLL("kernel32.dll")
	procCreatePseudoConsole       = kernel32.NewProc("CreatePseudoConsole")
	procUpdateProcThreadAttribute = kernel32.NewProc("UpdateProcThreadAttribute")
)

// conTerm is a process in a Windows pseudo console (ConPTY), in a Job that
// holds its whole process tree.
type conTerm struct {
	mu      sync.Mutex
	console windows.Handle // the HPCON, 0 once closed
	in      *os.File       // what is typed goes here
	out     *os.File       // the console's output comes from here
	process windows.Handle
	job     *proc.Job
}

// startTerm runs path with argv (argv[0] is the name the program sees) in dir,
// with env, in a new cols×rows pseudo-terminal.
func startTerm(path string, argv, env []string, dir string, cols, rows uint16) (term, error) {
	if node, script, ok := resolveNpmShim(path); ok {
		path, argv = node, append([]string{"node", script}, argv[min(1, len(argv)):]...)
	} else if isBatch(path) {
		if err := checkBatchArgs(path, argv); err != nil {
			return nil, err
		}
	}
	if err := procCreatePseudoConsole.Find(); err != nil {
		return nil, errors.New("ConPTY butuh Windows 10 1809 atau lebih baru")
	}
	// The console reads what is typed from inR and writes its output to
	// outW; this side writes to inW and reads outR.
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, fmt.Errorf("conpty: %w", err)
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		_ = windows.CloseHandle(inR)
		_ = windows.CloseHandle(inW)
		return nil, fmt.Errorf("conpty: %w", err)
	}
	var console windows.Handle
	err := windows.CreatePseudoConsole(coord(cols, rows), inR, outW, 0, &console)
	// The console has its own copies of its ends.
	_ = windows.CloseHandle(inR)
	_ = windows.CloseHandle(outW)
	if err != nil {
		_ = windows.CloseHandle(inW)
		_ = windows.CloseHandle(outR)
		return nil, fmt.Errorf("conpty: CreatePseudoConsole: %w", err)
	}
	t := &conTerm{
		console: console,
		in:      os.NewFile(uintptr(inW), "conpty-in"),
		out:     os.NewFile(uintptr(outR), "conpty-out"),
	}
	if err := t.spawn(path, argv, env, dir); err != nil {
		_ = t.Close()
		return nil, err
	}
	return t, nil
}

// spawn starts the process attached to the console, suspended until it is in
// a new Job, so no child it starts can escape the Job.
func (t *conTerm) spawn(path string, argv, env []string, dir string) error {
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return fmt.Errorf("conpty: %w", err)
	}
	defer attrs.Delete()
	// The HPCON is the attribute's value itself, not a pointer to it.
	if r, _, err := procUpdateProcThreadAttribute.Call(uintptr(unsafe.Pointer(attrs.List())), 0,
		windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, uintptr(t.console), unsafe.Sizeof(t.console), 0, 0); r == 0 {
		return fmt.Errorf("conpty: UpdateProcThreadAttribute: %w", err)
	}
	si := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	// The console's own standard handles: without invalid ones, a child of
	// a process whose output is redirected would write there instead.
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdInput, si.StdOutput, si.StdErr = windows.InvalidHandle, windows.InvalidHandle, windows.InvalidHandle

	app, err := windows.UTF16PtrFromString(appName(path))
	if err != nil {
		return err
	}
	cmdline, err := windows.UTF16PtrFromString(commandLine(path, argv))
	if err != nil {
		return err
	}
	var wdir *uint16
	if dir != "" {
		if wdir, err = windows.UTF16PtrFromString(dir); err != nil {
			return err
		}
	}
	block, err := environmentBlock(dedupEnv(env))
	if err != nil {
		return err
	}

	job, err := proc.NewJob()
	if err != nil {
		return err
	}
	var pi windows.ProcessInformation
	flags := uint32(windows.CREATE_SUSPENDED | windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT)
	if err := windows.CreateProcess(app, cmdline, nil, nil, false, flags, &block[0], wdir, &si.StartupInfo, &pi); err != nil {
		_ = job.Close()
		return fmt.Errorf("conpty: menjalankan %s: %w", path, err)
	}
	defer windows.CloseHandle(pi.Thread)
	if err := job.AssignHandle(pi.Process); err != nil {
		_ = windows.TerminateProcess(pi.Process, 1)
		_ = windows.CloseHandle(pi.Process)
		_ = job.Close()
		return err
	}
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		_ = windows.CloseHandle(pi.Process)
		_ = job.Close() // ends the suspended process
		return fmt.Errorf("conpty: ResumeThread: %w", err)
	}
	t.process, t.job = pi.Process, job
	return nil
}

// Read reads the console's output; it returns an error once the console is
// closed and its last output was read.
func (t *conTerm) Read(p []byte) (int, error) { return t.out.Read(p) }

// Write types p into the console.
func (t *conTerm) Write(p []byte) (int, error) { return t.in.Write(p) }

// Resize sets the console's size. Once the console is closed (the session
// is ending) there is nothing to resize, and that is not an error.
func (t *conTerm) Resize(cols, rows uint16) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.console == 0 {
		return nil
	}
	return windows.ResizePseudoConsole(t.console, coord(cols, rows))
}

// Wait waits for the process and returns its exit code. Then it closes the
// console, as a Unix PTY ends once its process is gone: Read gets the last
// output and then an error, and whatever the process left attached to the
// console is told to close.
func (t *conTerm) Wait() int {
	code := -1
	if _, err := windows.WaitForSingleObject(t.process, windows.INFINITE); err == nil {
		var c uint32
		if windows.GetExitCodeProcess(t.process, &c) == nil {
			code = int(c)
		}
	}
	_ = windows.CloseHandle(t.process)
	t.closeConsole()
	return code
}

// Terminate closes the console, which tells the processes attached to it
// to close.
func (t *conTerm) Terminate() { t.closeConsole() }

// Kill ends every process in the Job now.
func (t *conTerm) Kill() {
	if t.job != nil {
		t.job.Terminate()
	}
}

// Close closes the console and the pipes, and ends whatever is left in the
// Job.
func (t *conTerm) Close() error {
	t.closeConsole()
	_ = t.in.Close()
	_ = t.out.Close()
	if t.job != nil {
		return t.job.Close()
	}
	return nil
}

// closeConsole closes the pseudo console once. ClosePseudoConsole waits for
// its last output to be read before Windows 11 24H2, so it runs on its own
// goroutine while Read keeps reading; once the console is gone the output
// pipe breaks and Read returns an error.
func (t *conTerm) closeConsole() {
	t.mu.Lock()
	console := t.console
	t.console = 0
	t.mu.Unlock()
	if console != 0 {
		go windows.ClosePseudoConsole(console)
	}
}

// coord packs a size as ConPTY takes it.
func coord(cols, rows uint16) windows.Coord {
	clamp := func(v uint16) int16 { return int16(max(1, min(v, 0x7FFF))) }
	return windows.Coord{X: clamp(cols), Y: clamp(rows)}
}

// appName is the program CreateProcess runs for path: cmd.exe for a batch
// file, path itself otherwise.
func appName(path string) string {
	if !isBatch(path) {
		return path
	}
	if root := os.Getenv("SystemRoot"); root != "" {
		return filepath.Join(root, "System32", "cmd.exe")
	}
	if spec := os.Getenv("ComSpec"); spec != "" {
		return spec
	}
	return `C:\Windows\System32\cmd.exe`
}

// commandLine joins path and argv[1:] as the C runtime splits them. A batch
// file is run by cmd.exe, with every part quoted so that cmd.exe reads none
// of it as its own syntax (see batchCommandLine).
func commandLine(path string, argv []string) string {
	if isBatch(path) {
		return batchCommandLine(path, argv)
	}
	var b strings.Builder
	b.WriteString(syscall.EscapeArg(path))
	for _, a := range argv[min(1, len(argv)):] {
		b.WriteString(" " + syscall.EscapeArg(a))
	}
	return b.String()
}

// maxShim bounds how much of a .cmd file is read to find an npm shim's
// script; npm's shims are well under 1 KiB.
const maxShim = 64 << 10

// resolveNpmShim returns node and the script when path is an npm cmd-shim
// (codex.cmd, opencode.cmd from `npm install -g`), so the script can run
// under node directly, without cmd.exe reading its arguments. node is the
// node.exe beside the shim, else the one found in OpenACE's own PATH (not
// the session's, which only adds PathDir in front of it).
func resolveNpmShim(path string) (node, script string, ok bool) {
	if !strings.EqualFold(filepath.Ext(path), ".cmd") {
		return "", "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", "", false
	}
	text, err := io.ReadAll(io.LimitReader(f, maxShim))
	_ = f.Close()
	if err != nil {
		return "", "", false
	}
	dir := filepath.Dir(path)
	script, ok = npmShimScript(string(text), dir)
	if !ok {
		return "", "", false
	}
	script = filepath.Clean(script)
	if fi, err := os.Stat(script); err != nil || !fi.Mode().IsRegular() {
		return "", "", false
	}
	node = filepath.Join(dir, "node.exe")
	if fi, err := os.Stat(node); err != nil || !fi.Mode().IsRegular() {
		if node, err = exec.LookPath("node"); err != nil || isBatch(node) {
			return "", "", false
		}
	}
	return node, script, true
}

// dedupEnv keeps the last entry of each name, whatever its case, as Windows
// would otherwise use the first; os/exec does the same. Entries keep the
// place of their last occurrence.
func dedupEnv(env []string) []string {
	last := make(map[string]int, len(env))
	for i, kv := range env {
		last[envKey(kv)] = i
	}
	out := make([]string, 0, len(last))
	for i, kv := range env {
		if last[envKey(kv)] == i {
			out = append(out, kv)
		}
	}
	return out
}

// envKey is the upper-cased name of kv.
func envKey(kv string) string { return strings.ToUpper(envName(kv)) }

// envName is the name of kv. A name may start with "=", as the per-drive
// "=C:" entries do.
func envName(kv string) string {
	name, _, _ := strings.Cut(kv, "=")
	if name == "" && kv != "" {
		name, _, _ = strings.Cut(kv[1:], "=")
		name = "=" + name
	}
	return name
}

// environmentBlock encodes env as CreateProcess takes it: NUL-terminated
// UTF-16 strings, then another NUL.
func environmentBlock(env []string) ([]uint16, error) {
	var b []uint16
	for _, kv := range env {
		if strings.IndexByte(kv, 0) >= 0 {
			// Only the name: the value may be a secret.
			return nil, fmt.Errorf("conpty: variabel lingkungan %s berisi karakter NUL", envName(kv))
		}
		b = append(b, utf16.Encode([]rune(kv))...)
		b = append(b, 0)
	}
	if len(b) == 0 {
		b = append(b, 0)
	}
	return append(b, 0), nil
}
