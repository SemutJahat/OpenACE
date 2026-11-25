//go:build darwin

package main

import (
	"testing"

	"github.com/ebitengine/purego/objc"
)

// TestSessionEndingFollowsPowerOffNotification posts
// NSWorkspaceWillPowerOffNotification to the workspace's notification
// center, which delivers it to its observers at once, and checks that a
// quit then counts as the session's end.
func TestSessionEndingFollowsPowerOffNotification(t *testing.T) {
	if err := watchSessionEnd(); err != nil {
		t.Fatal(err)
	}
	if sessionEnding() {
		t.Fatal("sessionEnding before any notification")
	}
	workspaceCenter().Send(objc.RegisterName("postNotificationName:object:"),
		nsString("NSWorkspaceWillPowerOffNotification"), objc.ID(0))
	if !sessionEnding() {
		t.Fatal("sessionEnding = false after NSWorkspaceWillPowerOffNotification")
	}
	powerOffAt.Store(0)
}

// TestQuitReasonWithoutAppleEvent: outside an Apple event there is no quit
// reason.
func TestQuitReasonWithoutAppleEvent(t *testing.T) {
	if quitReasonEndsSession() {
		t.Fatal("quitReasonEndsSession = true with no Apple event being handled")
	}
}

// fourCC is the OSType of a four-character code such as "why?".
func fourCC(s string) uint32 {
	return uint32(s[0])<<24 | uint32(s[1])<<16 | uint32(s[2])<<8 | uint32(s[3])
}

func TestFourCharCodes(t *testing.T) {
	for code, got := range map[string]uint32{
		"why?": kAEQuitReason, "logo": kAELogOut, "rlgo": kAEReallyLogOut, "rrst": kAEShowRestartDialog,
		"rsdn": kAEShowShutdownDialog, "rest": kAERestart, "shut": kAEShutDown,
	} {
		if want := fourCC(code); got != want {
			t.Errorf("'%s' = %#x, want %#x", code, got, want)
		}
	}
}

// quitEvent builds a quit Apple event ('aevt'/'quit'), with the quit reason
// reason as its kAEQuitReason attribute unless reason is "".
func quitEvent(t *testing.T, reason string) objc.ID {
	t.Helper()
	if err := watchSessionEnd(); err != nil { // loads AppKit and Foundation
		t.Fatal(err)
	}
	const kAutoGenerateReturnID, kAnyTransactionID = int16(-1), int32(0)
	ev := objc.ID(objc.GetClass("NSAppleEventDescriptor")).Send(
		objc.RegisterName("appleEventWithEventClass:eventID:targetDescriptor:returnID:transactionID:"),
		fourCC("aevt"), fourCC("quit"), objc.ID(0), kAutoGenerateReturnID, kAnyTransactionID)
	if ev == 0 {
		t.Fatal("could not build the quit Apple event")
	}
	if reason != "" {
		why := objc.ID(objc.GetClass("NSAppleEventDescriptor")).Send(
			objc.RegisterName("descriptorWithEnumCode:"), fourCC(reason))
		ev.Send(objc.RegisterName("setAttributeDescriptor:forKeyword:"), why, uint32(kAEQuitReason))
		// The attribute must read back under the real constant, or the test
		// would prove nothing.
		back := ev.Send(objc.RegisterName("attributeDescriptorForKeyword:"), fourCC("why?"))
		if back == 0 || objc.Send[uint32](back, objc.RegisterName("enumCodeValue")) != fourCC(reason) {
			t.Fatalf("quit reason %q did not stick on the event", reason)
		}
	}
	return ev
}

func TestEventEndsSession(t *testing.T) {
	cases := []struct {
		reason string
		want   bool
	}{
		{"logo", true}, // log out
		{"rlgo", true}, // log out, confirmed
		{"rest", true}, // restart
		{"shut", true}, // shut down
		{"rrst", true},
		{"rsdn", true},
		{"", false},     // a plain quit (Dock, AppleScript) has no reason
		{"abcd", false}, // an unknown reason
	}
	for _, c := range cases {
		if got := eventEndsSession(quitEvent(t, c.reason)); got != c.want {
			t.Errorf("eventEndsSession(reason %q) = %v, want %v", c.reason, got, c.want)
		}
	}
	if eventEndsSession(0) {
		t.Error("eventEndsSession(nil) = true")
	}
}
