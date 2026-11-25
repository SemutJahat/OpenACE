package desktop

import "sync/atomic"

// QuitDecision is what a quit request should do.
type QuitDecision int

const (
	// QuitNow lets the quit go ahead.
	QuitNow QuitDecision = iota
	// QuitAsk cancels the quit and asks the owner; Answered records the
	// answer.
	QuitAsk
	// QuitWait cancels the quit: the owner is already being asked.
	QuitWait
)

// QuitGuard decides whether quitting needs the owner's confirmation:
// running work is stopped by a quit, so the owner confirms it, once. The
// zero value is ready to use and safe from any goroutine.
type QuitGuard struct {
	confirmed atomic.Bool
	asking    atomic.Bool
}

// Decide is called for each quit request with the number of running tasks.
// sessionEnding is true when the OS logs out, restarts or shuts down: a
// quit cancelled then cancels the owner's whole logout, so it is never
// held up.
func (g *QuitGuard) Decide(busy int, sessionEnding bool) QuitDecision {
	if sessionEnding || g.confirmed.Swap(false) || busy <= 0 {
		return QuitNow
	}
	if !g.asking.CompareAndSwap(false, true) {
		return QuitWait
	}
	return QuitAsk
}

// Answered records the owner's answer to the question Decide asked for.
// After quit is true, the next quit request goes ahead.
func (g *QuitGuard) Answered(quit bool) {
	if quit {
		g.confirmed.Store(true)
	}
	g.asking.Store(false)
}
