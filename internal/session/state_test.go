package session

import (
	"testing"
	"time"
)

func TestStateRules(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	cases := []struct {
		name string
		f    facts
		want State
	}{
		{"nothing yet stays starting", facts{Now: now, Prev: StateStarting}, StateStarting},
		{"hooked turn.done", facts{Now: now, Prev: StateWorking, Hooked: true, Hook: StateDone, HookAt: ago(time.Second), LastOutput: ago(100 * time.Millisecond)}, StateDone},
		{"hooked waiting despite output", facts{Now: now, Prev: StateWorking, Hooked: true, Hook: StateWaiting, HookAt: ago(time.Second), LastOutput: ago(10 * time.Millisecond)}, StateWaiting},
		{"hooked working with recent output", facts{Now: now, Prev: StateWorking, Hooked: true, Hook: StateWorking, HookAt: ago(20 * time.Second), LastOutput: ago(5 * time.Second)}, StateWorking},
		{"hooked working + 16s quiet", facts{Now: now, Prev: StateWorking, Hooked: true, Hook: StateWorking, HookAt: ago(16 * time.Second), LastOutput: ago(16 * time.Second)}, StateDone},
		{"hooked working, hook fresh after long quiet", facts{Now: now, Prev: StateDone, Hooked: true, Hook: StateWorking, HookAt: ago(time.Second), LastOutput: ago(time.Minute)}, StateWorking},
		{"hooked without a state yet", facts{Now: now, Prev: StateStarting, Hooked: true, HookAt: ago(time.Second), LastOutput: ago(10 * time.Millisecond)}, StateIdle},
		{"unhooked output 1s ago", facts{Now: now, Prev: StateIdle, LastOutput: ago(time.Second)}, StateWorking},
		{"unhooked output 2s ago", facts{Now: now, Prev: StateWorking, LastOutput: ago(2 * time.Second)}, StateIdle},
		{"unhooked output 300ms after input", facts{Now: now, Prev: StateIdle, LastInput: ago(time.Second), LastOutput: ago(700 * time.Millisecond)}, StateIdle},
		{"unhooked output 500ms after input", facts{Now: now, Prev: StateIdle, LastInput: ago(time.Second), LastOutput: ago(500 * time.Millisecond)}, StateWorking},
		{"hooked with an invalid hook state", facts{Now: now, Prev: StateIdle, Hooked: true, Hook: StateExited, HookAt: ago(time.Second)}, StateIdle},
		{"exited", facts{Now: now, Prev: StateWorking, Exited: true, LastOutput: ago(10 * time.Millisecond)}, StateExited},
		{"exited stays exited", facts{Now: now, Prev: StateExited, Hooked: true, Hook: StateWorking, HookAt: ago(time.Millisecond)}, StateExited},
	}
	for _, c := range cases {
		if got := next(c.f); got != c.want {
			t.Errorf("%s: next() = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestHookState(t *testing.T) {
	cases := []struct {
		event string
		state State
		want  State
	}{
		{"prompt.start", "", StateWorking},
		{"tool.after", "", StateWorking},
		{"waiting", "", StateWaiting},
		{"turn.done", "", StateDone},
		{"session.start", "", ""},
		{"session.end", "", ""},
		{"tool.after", StateWaiting, StateWaiting},
		{"session.start", StateExited, ""},
		{"session.start", StateStarting, ""},
		{"session.start", StateIdle, ""},
		{"session.start", "bogus", ""},
		{"waiting", StateExited, StateWaiting},
		{"turn.done", "bogus", StateDone},
	}
	for _, c := range cases {
		if got := hookState(c.event, c.state); got != c.want {
			t.Errorf("hookState(%q, %q) = %q, want %q", c.event, c.state, got, c.want)
		}
	}
}
