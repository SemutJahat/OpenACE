//go:build !darwin

package main

// watchSessionEnd does nothing outside macOS.
func watchSessionEnd() error { return nil }

// sessionEnding is false outside macOS: MyGo v0.6 reports no session end
// there.
func sessionEnding() bool { return false }
