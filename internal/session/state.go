package session

import "time"

// State is what a session's agent is doing, as clients see it.
type State string

const (
	StateStarting State = "starting"
	StateWorking  State = "working"
	StateWaiting  State = "waiting"
	StateDone     State = "done"
	StateIdle     State = "idle"
	StateExited   State = "exited"
)

const (
	// A session without hooks is working while it printed within activeFor.
	activeFor = 1500 * time.Millisecond
	// Output within echoFor of the user typing is the echo of their keys,
	// not the program working.
	echoFor = 400 * time.Millisecond
	// A hooked agent reported working but quiet for staleWorking stopped
	// without its hooks saying so (interrupted, say).
	staleWorking = 15 * time.Second
	// tickEvery is how often the activity rules are evaluated.
	tickEvery = 150 * time.Millisecond
)

// facts are what the state rules look at; zero times mean "never".
type facts struct {
	Now        time.Time
	Prev       State
	Exited     bool
	Hooked     bool      // a hook arrived at least once
	Hook       State     // the last state a hook gave; "" if none yet
	HookAt     time.Time // when that hook arrived
	LastOutput time.Time
	LastInput  time.Time
}

// next is the session's state given f.
func next(f facts) State {
	if f.Exited || f.Prev == StateExited {
		return StateExited
	}
	if f.Hooked {
		switch f.Hook {
		case StateWaiting, StateDone:
		case StateWorking:
			quietSince := f.LastOutput
			if f.HookAt.After(quietSince) {
				quietSince = f.HookAt
			}
			if f.Now.Sub(quietSince) > staleWorking {
				return StateDone
			}
		default: // no state from a hook yet
			return StateIdle
		}
		return f.Hook
	}
	if f.LastOutput.IsZero() {
		return f.Prev
	}
	recent := f.Now.Sub(f.LastOutput) < activeFor
	echo := !f.LastInput.IsZero() && !f.LastOutput.Before(f.LastInput) &&
		f.LastOutput.Sub(f.LastInput) <= echoFor
	if recent && !echo {
		return StateWorking
	}
	return StateIdle
}

// hookState is the state a hook event sets: state when the hook gave
// working, waiting or done, otherwise the event's own; "" for events that set
// none. Hooks come from the agent, so any other state it names (exited,
// above all, which is final) is ignored.
func hookState(event string, state State) State {
	switch state {
	case StateWorking, StateWaiting, StateDone:
		return state
	}
	switch event {
	case "prompt.start", "tool.after":
		return StateWorking
	case "waiting":
		return StateWaiting
	case "turn.done":
		return StateDone
	}
	return ""
}
