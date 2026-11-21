package pipeline

import (
	"testing"

	"openace/internal/store"
)

func TestColumn(t *testing.T) {
	cases := []struct {
		status, role, session, want string
	}{
		{"backlog", "researcher", "", "backlog"},
		{"queued", "researcher", "", "antre"},
		{"running", "reviewer", "working", "review"},
		{"running", "reviewer", "waiting", "review"},
		{"running", "researcher", "waiting", "butuh_kamu"},
		{"running", "researcher", "working", "dikerjakan"},
		{"running", "researcher", "done", "dikerjakan"},
		{"running", "researcher", "", "dikerjakan"},
		{"needs_you", "researcher", "working", "butuh_kamu"},
		{"needs_you", "reviewer", "", "butuh_kamu"},
		{"done", "researcher", "exited", "selesai"},
		{"failed", "researcher", "exited", "gagal"},
	}
	for _, c := range cases {
		got := Column(store.Task{Status: c.status, RoleID: c.role}, c.session)
		if got != c.want {
			t.Errorf("Column(%s, %s, %s) = %q, want %q", c.status, c.role, c.session, got, c.want)
		}
	}
}
