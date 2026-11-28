package pipeline

import "openace/internal/store"

// Column is the kanban column of a task. It is computed, never stored:
// sessionState is the live state of the task's session ("" when unknown).
func Column(t store.Task, sessionState string) string {
	switch t.Status {
	case StatusQueued, StatusWaitingQuota:
		return "antre"
	case StatusRunning:
		switch {
		case t.RoleID == reviewerRole:
			return "review"
		case sessionState == "waiting":
			return "butuh_kamu"
		}
		return "dikerjakan"
	case StatusNeedsYou:
		return "butuh_kamu"
	case StatusDone:
		return "selesai"
	case StatusFailed:
		return "gagal"
	}
	return "backlog"
}
