package server

import (
	"testing"

	"openace/internal/store"
)

func TestPlanStatus(t *testing.T) {
	task := func(s string) []store.Task { return []store.Task{{Status: s}} }
	prod := func(s string) *store.Production { return &store.Production{Status: s} }
	cases := []struct {
		name    string
		items   int
		prod    *store.Production
		tasks   []store.Task
		status  string
		rebuild bool
	}{
		{"items running", 2, prod("active"), task("running"), "siap", true},
		{"items done", 2, prod("active"), task("done"), "siap", false},
		{"items nil production", 2, nil, nil, "siap", false},
		{"queued", 0, prod("active"), task("queued"), "menyusun", false},
		{"running", 0, prod("active"), task("running"), "menyusun", false},
		{"needs_you", 0, prod("active"), task("needs_you"), "menyusun", false},
		{"backlog", 0, prod("active"), task("backlog"), "menyusun", false},
		{"failed task", 0, prod("active"), task("failed"), "gagal", false},
		{"done task", 0, prod("active"), task("done"), "gagal", false},
		{"nil production", 0, nil, nil, "gagal", false},
		{"active no tasks", 0, prod("active"), nil, "menyusun", false},
		{"failed no tasks", 0, prod("failed"), nil, "gagal", false},
	}
	for _, c := range cases {
		st, rb := planStatus(c.items, c.prod, c.tasks)
		if st != c.status || rb != c.rebuild {
			t.Errorf("%s: got %s,%v want %s,%v", c.name, st, rb, c.status, c.rebuild)
		}
	}
}
