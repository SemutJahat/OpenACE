package store

import (
	"context"
	"testing"
	"time"
)

func TestListProfilesOldestFirstSubSecond(t *testing.T) {
	s, err := Open(t.TempDir() + "/o.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	base := time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC)
	// Insert out of order: whole second, .05s, .1s.
	for id, ts := range map[string]time.Time{"c": base.Add(100 * time.Millisecond), "a": base, "b": base.Add(50 * time.Millisecond)} {
		if _, err := s.db.Exec(`INSERT INTO profiles (id, name, agent_id, created_at) VALUES (?,?,?,?)`, id, id, "x", formatTime(ts)); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.ListProfiles(ctx0)
	if err != nil || len(list) != 3 {
		t.Fatal(list, err)
	}
	if list[0].ID != "a" || list[1].ID != "b" || list[2].ID != "c" {
		t.Fatalf("%v %v %v", list[0].ID, list[1].ID, list[2].ID)
	}
}

var ctx0 = context.Background()
