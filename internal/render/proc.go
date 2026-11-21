package render

import (
	"context"

	"openace/internal/proc"
)

// termGrace is how long a cancelled command's process group has after
// SIGTERM to end on its own (Remotion closes Chrome on SIGTERM) before the
// whole process tree is SIGKILLed. A var so tests can shorten it.
var termGrace = proc.DefaultGrace

// command builds a command in its own process group with the render
// environment; cancelling ctx ends its whole process tree, Chrome's
// detached group included (see proc.Cmd). Run returns only once that is
// done.
func (m *Manager) command(ctx context.Context, dir, name string, args ...string) *proc.Cmd {
	cmd := proc.Command(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = m.env()
	cmd.Grace = termGrace
	return cmd
}
