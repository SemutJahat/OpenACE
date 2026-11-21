package catalog

import "fmt"

// Stage is one step of a team flow.
type Stage struct {
	ID    string   `json:"id"`
	Role  string   `json:"role"`
	After []string `json:"after"`
}

// Team is a flow of stages forming a DAG. Roles maps role ID to a default
// profile ID (may be empty); ImageEngines maps role ID to an image engine ID.
type Team struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	ContentType  string            `json:"contentType"`
	Stages       []Stage           `json:"stages"`
	Roles        map[string]string `json:"roles"`
	ImageEngines map[string]string `json:"imageEngines"`
	Builtin      bool              `json:"builtin"`
}

// Teams lists the built-in teams. Team IDs match the Plan 2 template IDs.
var Teams = []Team{
	{ID: "riset-naskah", Name: "Riset & Naskah", ContentType: "video", Builtin: true, Stages: []Stage{
		{ID: "research", Role: "researcher"},
		{ID: "script", Role: "scriptwriter", After: []string{"research"}},
	}},
	{ID: "riset-visual-narasi", Name: "Riset, Naskah, Visual & Narasi", ContentType: "video", Builtin: true, Stages: []Stage{
		{ID: "research", Role: "researcher"},
		{ID: "script", Role: "scriptwriter", After: []string{"research"}},
		{ID: "design", Role: "designer", After: []string{"script"}},
		{ID: "narration", Role: "narrator", After: []string{"script"}},
	}},
}

// FindTeam returns the built-in team with the given ID.
func FindTeam(id string) (Team, bool) {
	for _, t := range Teams {
		if t.ID == id {
			return t, true
		}
	}
	return Team{}, false
}

// Validate rejects unknown roles (checked through roleExists; nil accepts any), missing After targets, duplicate IDs and cycles.
func (t Team) Validate(roleExists func(string) bool) error {
	seen := map[string]bool{}
	for _, s := range t.Stages {
		if s.ID == "" {
			return fmt.Errorf("tahap tanpa ID")
		}
		if seen[s.ID] {
			return fmt.Errorf("ID tahap ganda: %s", s.ID)
		}
		seen[s.ID] = true
		if roleExists != nil && !roleExists(s.Role) {
			return fmt.Errorf("tahap %s memakai peran tidak dikenal: %s", s.ID, s.Role)
		}
	}
	after := map[string][]string{}
	for _, s := range t.Stages {
		for _, a := range s.After {
			if !seen[a] {
				return fmt.Errorf("tahap %s menunjuk tahap yang tidak ada: %s", s.ID, a)
			}
		}
		after[s.ID] = s.After
	}
	const (
		visiting = 1
		done     = 2
	)
	state := map[string]int{}
	var visit func(id string) error
	visit = func(id string) error {
		switch state[id] {
		case visiting:
			return fmt.Errorf("siklus pada tahap %s", id)
		case done:
			return nil
		}
		state[id] = visiting
		for _, a := range after[id] {
			if err := visit(a); err != nil {
				return err
			}
		}
		state[id] = done
		return nil
	}
	for _, s := range t.Stages {
		if err := visit(s.ID); err != nil {
			return err
		}
	}
	return nil
}
