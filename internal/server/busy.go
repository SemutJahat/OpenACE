package server

import (
	"context"

	"openace/internal/pipeline"
)

// Busy counts the work that quitting would interrupt: the tasks that are
// running, plus the live sessions that belong to no task (Director and
// interactive sessions). A task's own session is counted once, as the task.
func (s *Server) Busy(ctx context.Context) int {
	n := 0
	if ts, err := s.cfg.Store.ListTasksByStatus(ctx, pipeline.StatusRunning); err == nil {
		n = len(ts)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sess := range s.cfg.Sessions.List() {
		if _, isTask := s.taskOf[sess.ID()]; !isTask {
			n++
		}
	}
	return n
}
