// Package session runs agents in PTYs, keeps their scrollback, streams
// their output to subscribers and tracks what each agent is doing.
package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"

	"openace/internal/agent"
)

const (
	scrollback  = 2 << 20 // bytes of output each session keeps
	subBuffer   = 64      // frames a subscriber may lag before frames are dropped
	defaultCols = 120
	defaultRows = 32
	// drainGrace is how long after the process exits its output may still
	// be read, before whatever holds the terminal open is killed.
	drainGrace = time.Second
	// termGrace is how long Kill gives a session to exit on SIGTERM
	// before it sends SIGKILL.
	termGrace = 3 * time.Second
	// closeWait bounds how long CloseAll waits for each session to end.
	closeWait = termGrace + 2*drainGrace + 2*time.Second
)

// Spec describes a session to start.
type Spec struct {
	ID, Dir    string // ID: empty picks a random one; Dir: created if missing
	Launch     agent.Launch
	Env        []string // added after Launch.Env
	Cols, Rows uint16   // zero: 120×32
}

// Manager owns the running sessions.
type Manager struct {
	// Now is the clock the state rules use; tests replace it.
	Now func() time.Time
	// Bin and Socket are handed to agents as OPENACE_BIN and OPENACE_SOCKET.
	Bin, Socket string
	// PathDir, when set, is put first in every session's PATH, so agents
	// can run the plain `openace` command. Set it before the first Start.
	PathDir string
	// LogDir, when set, is where an ended session's scrollback is saved,
	// as <LogDir>/<id>.log. Set it before the first Start.
	LogDir string

	onChange func(*Session)
	mu       sync.Mutex
	sessions map[string]*Session
}

// NewManager returns a Manager calling onChange (may be nil) whenever a
// session's state changes. onChange runs on the session's goroutines, never
// with a lock held.
func NewManager(onChange func(*Session)) *Manager {
	return &Manager{Now: time.Now, onChange: onChange, sessions: map[string]*Session{}}
}

func (m *Manager) now() time.Time {
	if m.Now == nil {
		return time.Now()
	}
	return m.Now()
}

// Start writes the launch's files into spec.Dir and runs its command there
// in a new PTY.
func (m *Manager) Start(spec Spec) (*Session, error) {
	argv := spec.Launch.Argv
	if len(argv) == 0 {
		return nil, errors.New("session: launch has no command")
	}
	path, err := exec.LookPath(argv[0])
	if err != nil {
		return nil, fmt.Errorf("session: %s tidak ditemukan di PATH", argv[0])
	}
	id := spec.ID
	if id == "" {
		if id, err = randomHex(8); err != nil {
			return nil, err
		}
	}
	if _, ok := m.Get(id); ok {
		return nil, fmt.Errorf("session: %s already exists", id)
	}
	if err := writeFiles(spec.Dir, spec.Launch.Files); err != nil {
		return nil, err
	}
	token, err := randomHex(32)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(path)
	cmd.Args = append([]string(nil), argv...)
	cmd.Dir = spec.Dir
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	cmd.Env = append(cmd.Env, spec.Launch.Env...)
	cmd.Env = append(cmd.Env, spec.Env...)
	cmd.Env = append(cmd.Env,
		"OPENACE_SESSION="+id,
		"OPENACE_TOKEN="+token,
		"OPENACE_BIN="+m.Bin,
		"OPENACE_SOCKET="+m.Socket,
	)
	if m.PathDir != "" {
		cmd.Env = pathFirst(cmd.Env, m.PathDir)
	}
	cols, rows := spec.Cols, spec.Rows
	if cols == 0 || rows == 0 {
		cols, rows = defaultCols, defaultRows
	}
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		return nil, fmt.Errorf("session: start %s: %w", argv[0], err)
	}

	s := &Session{
		m:        m,
		id:       id,
		token:    token,
		created:  time.Now(),
		cmd:      cmd,
		ptmx:     ptmx,
		ring:     newRing(scrollback),
		subs:     map[chan []byte]struct{}{},
		state:    StateStarting,
		done:     make(chan struct{}),
		readDone: make(chan struct{}),
		reaped:   make(chan struct{}),
	}
	m.mu.Lock()
	if _, dup := m.sessions[id]; dup {
		m.mu.Unlock()
		s.noLog = true // the id's log belongs to the session that has it
		s.signal(syscall.SIGKILL)
		go s.wait()
		go s.read()
		return nil, fmt.Errorf("session: %s already exists", id)
	}
	m.sessions[id] = s
	m.mu.Unlock()

	go s.read()
	go s.wait()
	go s.tick()
	return s, nil
}

// Get returns the session with id.
func (m *Manager) Get(id string) (*Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	return s, ok
}

// List returns the sessions, oldest first.
func (m *Manager) List() []*Session {
	m.mu.Lock()
	out := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, s)
	}
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if !out[i].created.Equal(out[j].created) {
			return out[i].created.Before(out[j].created)
		}
		return out[i].id < out[j].id
	})
	return out
}

// Kill asks the session's processes to stop and returns without waiting:
// SIGTERM now, SIGKILL after termGrace if the process is still running.
// The session leaves the Manager once it ended (see Session.Done).
func (m *Manager) Kill(id string) error {
	s, ok := m.Get(id)
	if !ok {
		return fmt.Errorf("session: %s tidak ditemukan", id)
	}
	s.stop()
	return nil
}

// CloseAll kills every session and waits, a bounded time, for them to end.
func (m *Manager) CloseAll() {
	var wg sync.WaitGroup
	for _, s := range m.List() {
		s.stop()
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case <-s.done:
			case <-time.After(closeWait):
			}
		}()
	}
	wg.Wait()
}

// LogPath returns where the log of session id is saved, and false when no
// log is kept: LogDir is unset, or id is not a plain file name.
func (m *Manager) LogPath(id string) (string, bool) {
	if m.LogDir == "" || id == "" || filepath.Base(id) != id || !filepath.IsLocal(id) {
		return "", false
	}
	return filepath.Join(m.LogDir, id+".log"), true
}

// remove takes s out of the registry.
func (m *Manager) remove(s *Session) {
	m.mu.Lock()
	if m.sessions[s.id] == s {
		delete(m.sessions, s.id)
	}
	m.mu.Unlock()
}

// Session is one program running in a PTY.
//
// Goroutines: read owns reading ptmx; wait owns reaping the process and
// closing ptmx, subscriber channels and done; tick evaluates the state.
// mu guards every field below it.
type Session struct {
	m        *Manager
	id       string
	token    string
	created  time.Time
	cmd      *exec.Cmd
	ptmx     *os.File
	done     chan struct{}
	readDone chan struct{}
	reaped   chan struct{} // closed once the process was waited for
	stopOnce sync.Once
	noLog    bool // set before wait starts

	mu         sync.Mutex
	ring       *ring
	subs       map[chan []byte]struct{}
	state      State
	exited     bool
	exitCode   int
	hooked     bool
	hook       State
	hookAt     time.Time
	lastOutput time.Time
	lastInput  time.Time
}

func (s *Session) ID() string    { return s.id }
func (s *Session) Token() string { return s.token }

// State returns the session's current state.
func (s *Session) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// ExitCode returns the process's exit code once it exited (128+signal when
// a signal ended it).
func (s *Session) ExitCode() (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exitCode, s.exited
}

// Done is closed once the process exited, its output was read, the exited
// state was reported to onChange, the log was saved (when the Manager has a
// LogDir) and the session left the Manager.
func (s *Session) Done() <-chan struct{} { return s.done }

// Write types p into the session.
func (s *Session) Write(p []byte) error {
	s.mu.Lock()
	if s.exited {
		s.mu.Unlock()
		return fmt.Errorf("session: %s exited", s.id)
	}
	s.lastInput = s.m.now()
	s.mu.Unlock()
	if _, err := s.ptmx.Write(p); err != nil {
		return fmt.Errorf("session: write %s: %w", s.id, err)
	}
	return nil
}

// Resize sets the terminal's size.
func (s *Session) Resize(cols, rows uint16) error {
	// Under mu: Setsize reads the descriptor, which wait closes under mu.
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exited {
		return fmt.Errorf("session: %s exited", s.id)
	}
	if err := pty.Setsize(s.ptmx, &pty.Winsize{Cols: cols, Rows: rows}); err != nil {
		return fmt.Errorf("session: resize %s: %w", s.id, err)
	}
	return nil
}

// Subscribe returns the scrollback so far and a channel of output after it.
// The channel is closed when the session ends or cancel is called; frames
// are dropped while it is full. cancel may be called any number of times.
func (s *Session) Subscribe() (backlog []byte, ch <-chan []byte, cancel func()) {
	c := make(chan []byte, subBuffer)
	s.mu.Lock()
	defer s.mu.Unlock()
	backlog = s.ring.Bytes()
	if s.exited {
		close(c)
		return backlog, c, func() {}
	}
	s.subs[c] = struct{}{}
	return backlog, c, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.subs[c]; ok {
			delete(s.subs, c)
			close(c)
		}
	}
}

// OnHook records a hook the agent sent: event, and the state it gave ("" for
// none). The agent can only set working, waiting or done (see hookState).
func (s *Session) OnHook(event string, state State) {
	s.mu.Lock()
	if s.exited {
		s.mu.Unlock()
		return
	}
	s.hooked = true
	if st := hookState(event, state); st != "" {
		s.hook, s.hookAt = st, s.m.now()
	}
	s.mu.Unlock()
	s.evaluate()
}

// evaluate applies the state rules and reports a change.
func (s *Session) evaluate() {
	s.mu.Lock()
	st := next(facts{
		Now:        s.m.now(),
		Prev:       s.state,
		Exited:     s.exited,
		Hooked:     s.hooked,
		Hook:       s.hook,
		HookAt:     s.hookAt,
		LastOutput: s.lastOutput,
		LastInput:  s.lastInput,
	})
	changed := st != s.state
	s.state = st
	s.mu.Unlock()
	if changed && s.m.onChange != nil {
		s.m.onChange(s)
	}
}

func (s *Session) read() {
	defer close(s.readDone)
	buf := make([]byte, 32<<10)
	for {
		n, err := s.ptmx.Read(buf)
		if n > 0 {
			frame := append([]byte(nil), buf[:n]...)
			s.mu.Lock()
			if !s.exited {
				s.ring.Write(frame)
				s.lastOutput = s.m.now()
				for c := range s.subs {
					select {
					case c <- frame:
					default: // slow subscriber: drop rather than stall the session
					}
				}
			}
			s.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (s *Session) wait() {
	_ = s.cmd.Wait()
	close(s.reaped)
	code := exitCode(s.cmd.ProcessState)
	// Let read drain what the program printed last; a child that outlives
	// it and holds the terminal open is killed, and is not waited for.
	select {
	case <-s.readDone:
	case <-time.After(drainGrace):
		s.signal(syscall.SIGKILL)
		select {
		case <-s.readDone:
		case <-time.After(drainGrace):
		}
	}
	s.mu.Lock()
	_ = s.ptmx.Close()
	s.exited, s.exitCode = true, code
	changed := s.state != StateExited
	s.state = StateExited
	backlog := s.ring.Bytes() // read stops writing it once exited is set
	s.mu.Unlock()
	// Report exited before subscribers are closed and Done: whoever sees
	// the terminal end or waits on Done finds the final state, and
	// onChange has persisted it.
	if changed && s.m.onChange != nil {
		s.m.onChange(s)
	}
	// Save the log before leaving the registry, so a terminal opened for
	// this id finds either the session or its log.
	if p, ok := s.m.LogPath(s.id); ok && !s.noLog {
		if err := writeLog(p, backlog); err != nil {
			log.Printf("openace: simpan log sesi %s: %v", s.id, err)
		}
	}
	s.m.remove(s)
	s.mu.Lock()
	for c := range s.subs {
		close(c)
	}
	s.subs = nil
	s.mu.Unlock()
	close(s.done)
}

// stop sends SIGTERM to the session's process group, and SIGKILL after
// termGrace unless the process was reaped by then. Only the first call
// does anything.
func (s *Session) stop() {
	s.stopOnce.Do(func() {
		select {
		case <-s.reaped:
			return // wait already kills whatever still holds the terminal
		default:
		}
		s.signal(syscall.SIGTERM)
		go func() {
			t := time.NewTimer(termGrace)
			defer t.Stop()
			select {
			case <-s.reaped:
			case <-t.C:
				s.signal(syscall.SIGKILL)
			}
		}()
	})
}

// writeLog saves data as the file p, readable only by its owner. It goes
// through a temporary file so p is never seen half written.
func writeLog(p string, data []byte) error {
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".log-*") // mode 0600
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), p)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

func (s *Session) tick() {
	t := time.NewTicker(tickEvery)
	defer t.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-t.C:
			s.evaluate()
		}
	}
}

// signal sends sig to the session's process group (the PTY's session leader
// and its children).
func (s *Session) signal(sig syscall.Signal) {
	if s.cmd.Process == nil {
		return
	}
	if err := syscall.Kill(-s.cmd.Process.Pid, sig); err != nil {
		_ = s.cmd.Process.Signal(sig)
	}
}

func exitCode(ps *os.ProcessState) int {
	if ps == nil {
		return -1
	}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return ps.ExitCode()
}

// writeFiles puts the launch files in dir. A .json file that already exists
// there belongs to the project: our top-level keys are merged into it and the
// rest is kept. An existing file that is not a JSON object is never touched;
// the whole call fails before anything is written.
func writeFiles(dir string, files map[string][]byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("session: create %s: %w", dir, err)
	}
	out := make(map[string][]byte, len(files))
	for rel, data := range files {
		if !filepath.IsLocal(rel) {
			return fmt.Errorf("session: file %q is outside the session folder", rel)
		}
		p := filepath.Join(dir, rel)
		if filepath.Ext(rel) == ".json" {
			old, err := os.ReadFile(p)
			switch {
			case err == nil:
				if data, err = mergeJSON(old, data); err != nil {
					return fmt.Errorf("session: %s sudah ada dan bukan JSON objek yang valid (tidak diubah): %w", p, err)
				}
			case !errors.Is(err, fs.ErrNotExist):
				return fmt.Errorf("session: read %s: %w", p, err)
			}
		}
		out[rel] = data
	}
	for rel, data := range out {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return fmt.Errorf("session: create %s: %w", filepath.Dir(p), err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return fmt.Errorf("session: write %s: %w", p, err)
		}
	}
	return nil
}

// mergeJSON sets every top-level key of add in old (both JSON objects),
// replacing a key of the same name and keeping the others.
func mergeJSON(old, add []byte) ([]byte, error) {
	var dst, src map[string]json.RawMessage
	if err := json.Unmarshal(old, &dst); err != nil || dst == nil {
		if err == nil {
			err = errors.New("bukan objek")
		}
		return nil, err
	}
	if err := json.Unmarshal(add, &src); err != nil {
		return nil, err
	}
	for k, v := range src {
		dst[k] = v
	}
	b, err := json.MarshalIndent(dst, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("session: random: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// pathFirst returns env with dir first in PATH. Every earlier PATH entry is
// replaced by one, built from the value that would take effect (the last).
func pathFirst(env []string, dir string) []string {
	old := ""
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			old = v
			continue
		}
		out = append(out, kv)
	}
	if old != "" {
		dir += string(os.PathListSeparator) + old
	}
	return append(out, "PATH="+dir)
}
