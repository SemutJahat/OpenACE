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
