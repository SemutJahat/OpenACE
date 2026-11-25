//go:build darwin

package main

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// On macOS a quit the app cancels during a logout, restart or shutdown
// cancels the owner's whole logout (MyGo answers loginwindow's quit event
// with userCanceledErr), so such a quit is never held up by the busy
// dialog. Two signals say the session ends: the quit Apple event's reason,
// read while MyGo handles that event, and NSWorkspaceWillPowerOffNotification,
// which macOS posts when a logout or power off is requested.

// Four-character codes of the Apple Event Manager (AERegistry.h).
const (
	kAEQuitReason         = 0x7768793F // 'why?'
	kAELogOut             = 0x6C6F676F // 'logo'
	kAEReallyLogOut       = 0x726C676F // 'rlgo'
	kAEShowRestartDialog  = 0x72727374 // 'rrst'
	kAEShowShutdownDialog = 0x7273646E // 'rsdn'
	kAERestart            = 0x72657374 // 'rest'
	kAEShutDown           = 0x73687574 // 'shut'
)

// powerOffWindow is how long after NSWorkspaceWillPowerOffNotification a
// quit counts as the session's end. The quit reason is the main signal and
// the notification a backup; a logout another app cancels sends no notice,
// so the mark has to expire.
const powerOffWindow = 2 * time.Minute

// powerOffAt is when NSWorkspaceWillPowerOffNotification last arrived, in
// Unix nanoseconds; 0 when it never did.
var powerOffAt atomic.Int64

// watchOnce makes watchSessionEnd observe once: the observer's ObjC class
// can be registered only once per process.
var (
	watchOnce sync.Once
	watchErr  error
)

// watchSessionEnd starts observing NSWorkspaceWillPowerOffNotification, on
// the first call. It is called on the main thread once the app is ready.
func watchSessionEnd() error {
	watchOnce.Do(func() { watchErr = observePowerOff() })
	return watchErr
}

func observePowerOff() error {
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
		return err
	}
	willPowerOff := objc.RegisterName("openaceWillPowerOff:")
	cls, err := objc.RegisterClass("OpenACESessionObserver", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{{
		Cmd: willPowerOff,
		Fn: func(self objc.ID, _ objc.SEL, note objc.ID) {
			powerOffAt.Store(time.Now().UnixNano())
		},
	}})
	if err != nil {
		return err
	}
	observer := objc.ID(cls).Send(objc.RegisterName("new")) // kept for the app's lifetime
	center := workspaceCenter()
	center.Send(objc.RegisterName("addObserver:selector:name:object:"),
		observer, willPowerOff, nsString("NSWorkspaceWillPowerOffNotification"), objc.ID(0))
	return nil
}

// workspaceCenter is [[NSWorkspace sharedWorkspace] notificationCenter].
func workspaceCenter() objc.ID {
	ws := objc.ID(objc.GetClass("NSWorkspace")).Send(objc.RegisterName("sharedWorkspace"))
	return ws.Send(objc.RegisterName("notificationCenter"))
}

// nsString is an autoreleased NSString holding s.
func nsString(s string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), s)
}

// sessionEnding reports whether the quit being handled comes from a
// logout, restart or shutdown. It runs on the main thread, inside
// OnBeforeQuit.
func sessionEnding() bool {
	if at := powerOffAt.Load(); at != 0 && time.Since(time.Unix(0, at)) < powerOffWindow {
		return true
	}
	return quitReasonEndsSession()
}

// quitReasonEndsSession reads the reason of the Apple event being handled,
// which is loginwindow's quit event during a logout, restart or shutdown.
func quitReasonEndsSession() bool {
	cls := objc.GetClass("NSAppleEventManager")
	if cls == 0 {
		return false
	}
	ev := objc.ID(cls).Send(objc.RegisterName("sharedAppleEventManager")).Send(objc.RegisterName("currentAppleEvent"))
	return eventEndsSession(ev)
}

// eventEndsSession reports whether the Apple event descriptor ev carries a
// quit reason of a logout, restart or shutdown; false for nil or no reason.
func eventEndsSession(ev objc.ID) bool {
	if ev == 0 {
		return false
	}
	why := ev.Send(objc.RegisterName("attributeDescriptorForKeyword:"), uint32(kAEQuitReason))
	if why == 0 {
		return false
	}
	switch objc.Send[uint32](why, objc.RegisterName("enumCodeValue")) {
	case kAELogOut, kAEReallyLogOut, kAEShowRestartDialog, kAEShowShutdownDialog, kAERestart, kAEShutDown:
		return true
	}
	return false
}
