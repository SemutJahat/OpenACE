package render

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"openace/internal/proc"
)

var (
	ErrNotReady     = errors.New(`Remotion is not set up; press "Set up Remotion" on the Video tools page`)
	ErrSetupRunning = errors.New("Remotion setup is already running")
	ErrNoNode       = errors.New("Node.js 18 or newer is required")
)

const maxLogLines = 200

// Manager owns the shared Remotion template under Home.
type Manager struct {
	Home    string
	NodeBin string // "" = no explicit node
	// Managed returns the managed Node's path, "" when there is none. It is
	// tried after NodeBin and before "node" in PATH.
	Managed func() string

	installMu sync.Mutex
	mu        sync.Mutex
	running   bool
	failed    bool
	log       []string
}

// Status describes the Remotion setup.
type Status struct {
	Node  string   // node version (e.g. "v20.1.0"), "" when missing or < 18
	State string   // absent|installing|ready|failed|outdated
	Log   []string // last 200 lines
}

var nodeVersionRe = regexp.MustCompile(`^v(\d+)\.`)

// nodePath resolves node: NodeBin, then the managed Node, then PATH. A
// NodeBin that cannot be found does not fall through to the others.
func (m *Manager) nodePath() (string, error) {
	if m.NodeBin != "" {
		return exec.LookPath(m.NodeBin)
	}
	if m.Managed != nil {
		if p := m.Managed(); p != "" {
			return p, nil
		}
	}
	return exec.LookPath("node")
}

// nodeVersion returns the node version string, or "" if node is missing or older than 18.
func (m *Manager) nodeVersion(ctx context.Context) string {
	node, err := m.nodePath()
	if err != nil {
		return ""
	}
	cmd := exec.CommandContext(ctx, node, "--version")
	proc.HideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	v := strings.TrimSpace(string(out))
	mm := nodeVersionRe.FindStringSubmatch(v)
	if mm == nil {
		return ""
	}
	if major, _ := strconv.Atoi(mm[1]); major < 18 {
		return ""
	}
	return v
}

// tool finds npm/npx next to the resolved node binary first, else in PATH.
func (m *Manager) tool(name string) (string, error) {
	if node, err := m.nodePath(); err == nil {
		if p, ok := toolBeside(filepath.Dir(node), name, runtime.GOOS); ok {
			return p, nil
		}
	}
	return exec.LookPath(name)
}

// toolBeside finds the tool name in dir, node's folder: on Windows name.cmd
// (Node's npm/npx shims) or name.exe, which need no execute bit there;
// elsewhere name with an execute bit.
func toolBeside(dir, name, goos string) (string, bool) {
	names := []string{name}
	if goos == "windows" {
		names = []string{name + ".cmd", name + ".exe"}
	}
	for _, n := range names {
		if p := filepath.Join(dir, n); proc.IsExecutableFor(p, goos) {
			return p, true
		}
	}
	return "", false
}

// env is os.Environ() without OPENACE_* and with the node directory first in
// PATH (one PATH entry; on Windows matched whatever its case).
func (m *Manager) env() []string {
	env := proc.Env()
	if node, err := m.nodePath(); err == nil {
		env = proc.PathFirst(env, filepath.Dir(node))
	}
	return env
}

// lineWriter splits written bytes into lines for fn.
type lineWriter struct {
	fn  func(string)
	buf bytes.Buffer
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf.Write(p)
	for {
		i := bytes.IndexByte(w.buf.Bytes(), '\n')
		if i < 0 {
			break
		}
		line := strings.TrimRight(string(w.buf.Next(i+1)), "\r\n")
		w.fn(line)
	}
	return len(p), nil
}

func (w *lineWriter) Flush() {
	if w.buf.Len() > 0 {
		w.fn(strings.TrimRight(w.buf.String(), "\r\n"))
		w.buf.Reset()
	}
}

func (m *Manager) appendLog(line string) {
	m.mu.Lock()
	m.log = append(m.log, line)
	if len(m.log) > maxLogLines {
		m.log = append([]string(nil), m.log[len(m.log)-maxLogLines:]...)
	}
	m.mu.Unlock()
}

// state computes the setup state without looking at node.
func (m *Manager) state() string {
	m.mu.Lock()
	running, failed := m.running, m.failed
	m.mu.Unlock()
	if running {
		return "installing"
	}
	if failed {
		return "failed"
	}
	dir := m.templateDir()
	if st, err := os.Stat(filepath.Join(dir, "node_modules")); err != nil || !st.IsDir() {
		return "absent"
	}
	b, err := os.ReadFile(filepath.Join(dir, lockFile))
	if err != nil {
		return "absent"
	}
	if strings.TrimSpace(string(b)) != lockHash() {
		return "outdated"
	}
	return "ready"
}

// Status reports node version, setup state and the last log lines.
func (m *Manager) Status(ctx context.Context) Status {
	s := Status{Node: m.nodeVersion(ctx), State: m.state()}
	m.mu.Lock()
	s.Log = append([]string(nil), m.log...)
	m.mu.Unlock()
	return s
}

// Busy reports whether a setup is running (it reinstalls the packages that
// renders use, and a Node install must not swap the node under it).
func (m *Manager) Busy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}

// Node reports the node binary renders use and its version; the version is
// "" when node is older than 18 or does not run, the path "" when none is
// found.
func (m *Manager) Node(ctx context.Context) (path, version string) {
	node, err := m.nodePath()
	if err != nil {
		return "", ""
	}
	return node, m.nodeVersion(ctx)
}

// Ready returns nil when Remotion can render, ErrNotReady otherwise.
func (m *Manager) Ready() error {
	if s := m.state(); s != "ready" {
		return ErrNotReady
	}
	return nil
}

// Setup installs template dependencies and the Remotion browser. Only one runs at a time.
func (m *Manager) Setup(ctx context.Context) error {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return ErrSetupRunning
	}
	m.running = true
	m.failed = false
	m.log = nil
	m.mu.Unlock()

	err := m.doSetup(ctx)

	m.mu.Lock()
	m.running = false
	m.failed = err != nil && !errors.Is(err, ErrNoNode)
	m.mu.Unlock()
	return err
}

func (m *Manager) doSetup(ctx context.Context) error {
	if m.nodeVersion(ctx) == "" {
		return ErrNoNode
	}
	if err := m.Install(); err != nil {
		m.appendLog("installing the template failed: " + err.Error())
		return err
	}
	dir := m.templateDir()
	npm, err := m.tool("npm")
	if err != nil {
		m.appendLog("npm not found")
		return err
	}
	npx, err := m.tool("npx")
	if err != nil {
		m.appendLog("npx not found")
		return err
	}
	// A half-finished re-run must never look ready after a restart.
	if err := os.Remove(filepath.Join(dir, lockFile)); err != nil && !os.IsNotExist(err) {
		return err
	}
	steps := []struct {
		label string
		args  []string
	}{
		{"npm ci failed", []string{npm, "ci", "--no-audit", "--no-fund"}},
		{"downloading Chrome failed", []string{npx, "remotion", "browser", "ensure"}},
	}
	for _, st := range steps {
		m.appendLog("$ " + strings.Join(st.args[1:], " "))
		cmd := m.command(ctx, dir, st.args[0], st.args[1:]...)
		w := &lineWriter{fn: m.appendLog}
		cmd.Stdout, cmd.Stderr = w, w
		err := cmd.Run()
		w.Flush()
		if err != nil {
			m.appendLog("failed: " + err.Error())
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("%s: %w", st.label, err)
		}
	}
	return os.WriteFile(filepath.Join(dir, lockFile), []byte(lockHash()), 0o644)
}
