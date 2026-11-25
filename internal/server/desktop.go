package server

import "context"

// Desktop is what the desktop app gives the server: native dialogs and the
// app's own home and PATH handling. Nil when OpenACE runs as `openace serve`.
type Desktop interface {
	// PickFolder asks the owner for a folder; "" when cancelled.
	PickFolder(ctx context.Context) (string, error)
	// UseHome saves app.json, then restarts the server on the new home.
	UseHome(dir string) error
	// RefreshPath reads the login shell's PATH again.
	RefreshPath()
	// Switching reports whether a home switch UseHome accepted is still
	// pending: the page waits for it instead of guessing from the home.
	Switching() bool
}
