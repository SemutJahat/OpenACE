//go:build !windows

package session

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"openace/internal/agent"
)

const waitFor = 5 * time.Second

func startSpec(t *testing.T, m *Manager, argv ...string) *Session {
	t.Helper()
	s, err := m.Start(Spec{ID: t.Name(), Dir: t.TempDir(), Launch: agent.Launch{Argv: argv}})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(m.CloseAll)
	return s
}

// collect reads ch until it closes or the deadline passes.
func collect(t *testing.T, backlog []byte, ch <-chan []byte) []byte {
	t.Helper()
	out := append([]byte(nil), backlog...)
	deadline := time.After(waitFor)
	for {
		select {
		case p, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, p...)
		case <-deadline:
			t.Fatalf("subscriber channel not closed in %v; got %q", waitFor, out)
		}
	}
}

func waitDone(t *testing.T, s *Session) {
	t.Helper()
	select {
	case <-s.Done():
	case <-time.After(waitFor):
		t.Fatalf("session %s not done in %v", s.ID(), waitFor)
	}
}

func TestStartEchoExit(t *testing.T) {
	m := NewManager(nil)
	s := startSpec(t, m, "sh", "-c", "echo halo; exit 3")
	backlog, ch, cancel := s.Subscribe()
	defer cancel()
	out := collect(t, backlog, ch)
	if !bytes.Contains(out, []byte("halo")) {
		t.Fatalf("output %q lacks halo", out)
	}
	waitDone(t, s)
	if st := s.State(); st != StateExited {
		t.Fatalf("State() = %q, want %q", st, StateExited)
	}
	if code, ok := s.ExitCode(); !ok || code != 3 {
		t.Fatalf("ExitCode() = %d, %v; want 3, true", code, ok)
	}
	cancel() // after the channel closed: must not panic
}

func TestSubscribeAfterOutputGetsBacklog(t *testing.T) {
	m := NewManager(nil)
	s := startSpec(t, m, "sh", "-c", "echo satu; sleep 10")
	deadline := time.Now().Add(waitFor)
	for {
		backlog, _, cancel := s.Subscribe()
		cancel()
		if bytes.Contains(backlog, []byte("satu")) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("backlog %q lacks satu", backlog)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := m.Kill(s.ID()); err != nil {
		t.Fatalf("Kill: %v", err)
	}
	waitDone(t, s)
	if err := m.Kill(s.ID()); err == nil {
		t.Fatalf("Kill of a removed session: want error")
	}
}

func TestRingKeepsTail(t *testing.T) {
	r := newRing(8)
	r.Write([]byte("0123"))
	r.Write([]byte("456789"))
	if got := string(r.Bytes()); got != "23456789" {
		t.Fatalf("Bytes() = %q, want 23456789", got)
	}
	r2 := newRing(8)
	r2.Write([]byte("0123456789"))
	if got := string(r2.Bytes()); got != "23456789" {
		t.Fatalf("Bytes() = %q, want 23456789", got)
	}
}

func TestMissingBinary(t *testing.T) {
	m := NewManager(nil)
	_, err := m.Start(Spec{ID: "x", Dir: t.TempDir(), Launch: agent.Launch{Argv: []string{"openace-no-such-cli"}}})
	if err == nil || !strings.Contains(err.Error(), "openace-no-such-cli not found in PATH") {
		t.Fatalf("err = %v, want 'not found in PATH'", err)
	}
	if n := len(m.List()); n != 0 {
		t.Fatalf("len(List()) = %d, want 0", n)
	}
}

func TestEnvInjected(t *testing.T) {
	m := NewManager(nil)
	m.Bin, m.Socket = "/x/openace", "/x/sock"
	s := startSpec(t, m, "sh", "-c", "echo $OPENACE_SESSION:$OPENACE_TOKEN:$OPENACE_BIN:$OPENACE_SOCKET")
	backlog, ch, cancel := s.Subscribe()
	defer cancel()
	out := collect(t, backlog, ch)
	want := s.ID() + ":" + s.Token() + ":/x/openace:/x/sock"
	if !bytes.Contains(out, []byte(want)) {
		t.Fatalf("output %q lacks %q", out, want)
	}
	if b, err := hex.DecodeString(s.Token()); err != nil || len(b) != 32 {
		t.Fatalf("token %q: want 32 random bytes as 64 hex chars", s.Token())
	}
}

func TestFilesWritten(t *testing.T) {
	m := NewManager(nil)
	dir := filepath.Join(t.TempDir(), "sess")
	s, err := m.Start(Spec{ID: "f", Dir: dir, Launch: agent.Launch{
		Argv:  []string{"sh", "-c", "exit 0"},
		Files: map[string][]byte{".agents/hooks.json": []byte("{}")},
	}})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(m.CloseAll)
	got, err := os.ReadFile(filepath.Join(dir, ".agents", "hooks.json"))
	if err != nil || string(got) != "{}" {
		t.Fatalf("hooks.json = %q, %v", got, err)
	}
	waitDone(t, s)
}

func TestWriteEchoesAndOnChange(t *testing.T) {
	changes := make(chan State, 32)
	m := NewManager(func(s *Session) { changes <- s.State() })
	s := startSpec(t, m, "cat")
	backlog, ch, cancel := s.Subscribe()
	defer cancel()
	if err := s.Write([]byte("ketik\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := s.Resize(100, 40); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	out := append([]byte(nil), backlog...)
	deadline := time.After(waitFor)
	for !bytes.Contains(out, []byte("ketik")) {
		select {
		case p := <-ch:
			out = append(out, p...)
		case <-deadline:
			t.Fatalf("output %q lacks ketik", out)
		}
	}
	s.OnHook("waiting", "")
	if st := s.State(); st != StateWaiting {
		t.Fatalf("after waiting hook State() = %q", st)
	}
	if err := m.Kill(s.ID()); err != nil {
		t.Fatalf("Kill: %v", err)
	}
	waitDone(t, s)
	var last State
	for done := false; !done; {
		select {
		case last = <-changes:
		case <-time.After(500 * time.Millisecond):
			done = true
		}
	}
	if last != StateExited {
		t.Fatalf("last onChange state = %q, want exited", last)
	}
	if err := s.Write([]byte("x")); err == nil {
		t.Fatalf("Write after exit: want error")
	}
	if len(m.List()) != 0 {
		t.Fatalf("killed session still listed")
	}
}

func TestSlowSubscriberDoesNotStall(t *testing.T) {
	m := NewManager(nil)
	s := startSpec(t, m, "sh", "-c", "i=0; while [ $i -lt 2000 ]; do echo line $i; i=$((i+1)); done; echo fin")
	_, slow, cancelSlow := s.Subscribe() // never read until the end
	defer cancelSlow()
	waitDone(t, s)
	backlog, _, cancel := s.Subscribe()
	cancel()
	if !bytes.Contains(backlog, []byte("fin")) {
		t.Fatalf("backlog lacks fin (len %d)", len(backlog))
	}
	n := 0
	for range slow {
		n++
	}
	if n > subBuffer {
		t.Fatalf("slow subscriber got %d frames, buffer is %d", n, subBuffer)
	}
}

func TestBackgroundChildDoesNotHoldSession(t *testing.T) {
	m := NewManager(nil)
	s := startSpec(t, m, "sh", "-c", "sleep 30 & echo pergi; exit 0")
	waitDone(t, s)
	if code, ok := s.ExitCode(); !ok || code != 0 {
		t.Fatalf("ExitCode() = %d, %v; want 0, true", code, ok)
	}
	if _, ok := m.Get(s.ID()); ok {
		t.Fatal("exited session still registered")
	}
}

// changeLog records every state onChange reported.
// A delay makes a Done or Kill that doesn't wait for onChange fail every time.
type changeLog struct {
	delay  time.Duration
	mu     sync.Mutex
	states []State
}

func (c *changeLog) record(s *Session) {
	st := s.State()
	if st == StateExited {
		time.Sleep(c.delay)
	}
	c.mu.Lock()
	c.states = append(c.states, st)
	c.mu.Unlock()
}

func (c *changeLog) saw(st State) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Contains(c.states, st)
}

func TestExitedBeforeDone(t *testing.T) {
	for i := range 20 {
		log := changeLog{delay: 20 * time.Millisecond}
		m := NewManager(log.record)
		s, err := m.Start(Spec{ID: "e", Dir: t.TempDir(), Launch: agent.Launch{Argv: []string{"sh", "-c", "exit 0"}}})
		if err != nil {
			t.Fatalf("Start: %v", err)
		}
		waitDone(t, s)
		if st := s.State(); st != StateExited {
			t.Fatalf("run %d: State() right after Done = %q, want exited", i, st)
		}
		if !log.saw(StateExited) {
			t.Fatalf("run %d: onChange(exited) not seen by Done", i)
		}
		m.CloseAll()
	}
}

// TestKilledExitedBeforeDone: Kill does not wait, but whoever waits on
// Done after it sees the exited state already reported.
func TestKilledExitedBeforeDone(t *testing.T) {
	for i := range 5 {
		log := changeLog{delay: 20 * time.Millisecond}
		m := NewManager(log.record)
		s := startSpec(t, m, "cat")
		if err := m.Kill(s.ID()); err != nil {
			t.Fatalf("Kill: %v", err)
		}
		waitDone(t, s)
		if st := s.State(); st != StateExited {
			t.Fatalf("run %d: State() after Done = %q, want exited", i, st)
		}
		if !log.saw(StateExited) {
			t.Fatalf("run %d: onChange(exited) not seen by Done", i)
		}
	}
}

func TestHookCannotSetExited(t *testing.T) {
	var log changeLog
	m := NewManager(log.record)
	s := startSpec(t, m, "cat")
	for _, st := range []State{StateExited, StateStarting, StateIdle, "bogus"} {
		s.OnHook("session.start", st)
		if got := s.State(); got == StateExited || got == "bogus" || got == StateStarting {
			t.Fatalf("OnHook(session.start, %q) set State() = %q", st, got)
		}
	}
	if log.saw(StateExited) {
		t.Fatalf("a hook made onChange report exited on a live process")
	}
	if err := m.Kill(s.ID()); err != nil {
		t.Fatalf("Kill: %v", err)
	}
	waitDone(t, s)
	if !log.saw(StateExited) {
		t.Fatalf("real exit not reported after hooks tried to set exited")
	}
}

func TestFilesMergeExistingHooks(t *testing.T) {
	m := NewManager(nil)
	dir := filepath.Join(t.TempDir(), "proj")
	p := filepath.Join(dir, ".agents", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	old := `{"mine":{"Stop":[{"type":"command","command":"echo mine"}]},"openace":{"stale":true}}`
	if err := os.WriteFile(p, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := m.Start(Spec{ID: "mg", Dir: dir, Launch: agent.Launch{
		Argv:  []string{"sh", "-c", "exit 0"},
		Files: map[string][]byte{".agents/hooks.json": agent.AntigravityHooks()},
	}})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(m.CloseAll)
	waitDone(t, s)
	got, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]map[string]any
	if err := json.Unmarshal(got, &doc); err != nil {
		t.Fatalf("result is not JSON: %v\n%s", err, got)
	}
	if _, ok := doc["mine"]["Stop"]; !ok {
		t.Fatalf("foreign hook lost: %s", got)
	}
	if _, ok := doc["openace"]["Stop"]; !ok {
		t.Fatalf("openace hooks missing: %s", got)
	}
	if _, ok := doc["openace"]["stale"]; ok {
		t.Fatalf("old openace entry not replaced: %s", got)
	}
}

func TestFilesInvalidExistingRefused(t *testing.T) {
	m := NewManager(nil)
	dir := filepath.Join(t.TempDir(), "proj")
	p := filepath.Join(dir, ".agents", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	const bad = `{ not json`
	if err := os.WriteFile(p, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := m.Start(Spec{ID: "bad", Dir: dir, Launch: agent.Launch{
		Argv:  []string{"sh", "-c", "exit 0"},
		Files: map[string][]byte{".agents/hooks.json": agent.AntigravityHooks()},
	}})
	if err == nil {
		t.Fatal("Start succeeded over an invalid hooks.json")
	}
	if got, _ := os.ReadFile(p); string(got) != bad {
		t.Fatalf("file modified: %q", got)
	}
	if _, ok := m.Get("bad"); ok {
		t.Fatal("session registered despite refusal")
	}
}

// waitOutput polls the session's scrollback until it contains want.
func waitOutput(t *testing.T, s *Session, want string) {
	t.Helper()
	deadline := time.Now().Add(waitFor)
	for {
		backlog, _, cancel := s.Subscribe()
		cancel()
		if bytes.Contains(backlog, []byte(want)) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("output %q lacks %q", backlog, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func readLog(t *testing.T, m *Manager, id string) []byte {
	t.Helper()
	p := filepath.Join(m.LogDir, id+".log")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Fatalf("log mode %o, want 600", perm)
	}
	return b
}

func TestLogWrittenOnExit(t *testing.T) {
	m := NewManager(nil)
	m.LogDir = filepath.Join(t.TempDir(), "logs")
	s := startSpec(t, m, "printf", "hi")
	waitDone(t, s)
	if got := readLog(t, m, s.ID()); !bytes.Contains(got, []byte("hi")) {
		t.Fatalf("log %q lacks hi", got)
	}
	if _, ok := m.Get(s.ID()); ok {
		t.Fatal("Get after Done: session still registered")
	}
	if n := len(m.List()); n != 0 {
		t.Fatalf("len(List()) after Done = %d, want 0", n)
	}
}

func TestNoLogDirStillUnregisters(t *testing.T) {
	m := NewManager(nil)
	s := startSpec(t, m, "printf", "hi")
	waitDone(t, s)
	if _, ok := m.Get(s.ID()); ok {
		t.Fatal("Get after Done: session still registered")
	}
}

func TestKillGraceful(t *testing.T) {
	m := NewManager(nil)
	m.LogDir = t.TempDir()
	s := startSpec(t, m, "sh", "-c", `trap 'echo bye; exit 0' TERM; echo ready; while :; do sleep 0.1; done`)
	waitOutput(t, s, "ready")
	start := time.Now()
	if err := m.Kill(s.ID()); err != nil {
		t.Fatalf("Kill: %v", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("Kill blocked for %v; want it to return at once", d)
	}
	waitDone(t, s)
	if got := readLog(t, m, s.ID()); !bytes.Contains(got, []byte("bye")) {
		t.Fatalf("log %q lacks bye: TERM was not delivered first", got)
	}
	if code, ok := s.ExitCode(); !ok || code != 0 {
		t.Fatalf("ExitCode() = %d, %v; want 0, true", code, ok)
	}
}

func TestKillEscalates(t *testing.T) {
	m := NewManager(nil)
	s := startSpec(t, m, "sh", "-c", `trap '' TERM; echo ready; while :; do sleep 0.1; done`)
	waitOutput(t, s, "ready")
	start := time.Now()
	if err := m.Kill(s.ID()); err != nil {
		t.Fatalf("Kill: %v", err)
	}
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatalf("process ignoring TERM still alive after 5s")
	}
	if d := time.Since(start); d < 2*time.Second {
		t.Fatalf("ended after %v: SIGKILL came before the grace period", d)
	}
	if code, _ := s.ExitCode(); code != 128+9 {
		t.Fatalf("ExitCode() = %d, want %d (SIGKILL)", code, 128+9)
	}
}

func TestSessionPathDirFirst(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "openace"), []byte("#!/bin/sh\necho shell-neutral-ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := NewManager(nil)
	m.PathDir = dir
	s, err := m.Start(Spec{ID: t.Name(), Dir: t.TempDir(),
		Launch: agent.Launch{Argv: []string{"sh", "-c", "openace; env | grep -c '^PATH='; echo $PATH"}},
		Env:    []string{"PATH=/usr/bin:/bin"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.CloseAll)
	backlog, ch, cancel := s.Subscribe()
	defer cancel()
	out := string(collect(t, backlog, ch))
	if !strings.Contains(out, "shell-neutral-ok") {
		t.Fatalf("openace not run from PathDir: %q", out)
	}
	if !strings.Contains(out, "\n1\r\n") {
		t.Fatalf("want exactly one PATH entry: %q", out)
	}
	if !strings.Contains(out, dir+":/usr/bin:/bin") {
		t.Fatalf("PathDir not first, old PATH not kept: %q", out)
	}
}

func TestSessionEnvKeepsOpenaceBin(t *testing.T) {
	m := NewManager(nil)
	m.Bin = "/x/openace"
	m.PathDir = t.TempDir()
	s := startSpec(t, m, "sh", "-c", "echo bin=$OPENACE_BIN")
	backlog, ch, cancel := s.Subscribe()
	defer cancel()
	if out := collect(t, backlog, ch); !bytes.Contains(out, []byte("bin=/x/openace")) {
		t.Fatalf("OPENACE_BIN missing: %q", out)
	}
}

func TestLastOutput(t *testing.T) {
	m := NewManager(nil)
	at := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	m.Now = func() time.Time { return at }
	s := startSpec(t, m, "sh", "-c", "echo halo; sleep 10")
	waitOutput(t, s, "halo")
	if got := s.LastOutput(); !got.Equal(at) {
		t.Fatalf("LastOutput() = %v, want %v", got, at)
	}
}
