package desktop

import "testing"

func TestQuitGuardIdleQuitsAtOnce(t *testing.T) {
	var g QuitGuard
	if d := g.Decide(0, false); d != QuitNow {
		t.Fatalf("Decide(0, false) = %v, want QuitNow", d)
	}
}

func TestQuitGuardAsksWhileBusy(t *testing.T) {
	var g QuitGuard
	if d := g.Decide(2, false); d != QuitAsk {
		t.Fatalf("Decide(2, false) = %v, want QuitAsk", d)
	}
	// A second Cmd+Q while the dialog is open asks nothing more.
	if d := g.Decide(2, false); d != QuitWait {
		t.Fatalf("second Decide = %v, want QuitWait", d)
	}
	// Batal: the next quit asks again.
	g.Answered(false)
	if d := g.Decide(2, false); d != QuitAsk {
		t.Fatalf("Decide after Batal = %v, want QuitAsk", d)
	}
	// Keluar: the quit that follows goes ahead, once.
	g.Answered(true)
	if d := g.Decide(2, false); d != QuitNow {
		t.Fatalf("Decide after Keluar = %v, want QuitNow", d)
	}
	if d := g.Decide(2, false); d != QuitAsk {
		t.Fatalf("the confirmation must be used once, got %v", d)
	}
}

func TestQuitGuardSessionEndNeverAsks(t *testing.T) {
	var g QuitGuard
	if d := g.Decide(3, true); d != QuitNow {
		t.Fatalf("Decide(3, true) = %v, want QuitNow", d)
	}
	// Not even while a dialog from an earlier Cmd+Q is open.
	if d := g.Decide(3, false); d != QuitAsk {
		t.Fatalf("Decide(3, false) = %v, want QuitAsk", d)
	}
	if d := g.Decide(3, true); d != QuitNow {
		t.Fatalf("logout during the dialog = %v, want QuitNow", d)
	}
}
