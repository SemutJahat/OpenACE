package catalog

import "fmt"

// Stage is one step of a flow template.
type Stage struct {
	ID, Role string
	After    []string
}

// Template is a flow template: stages forming a DAG.
type Template struct {
	ID, Name, ContentType string
	Stages                []Stage
}

// Templates lists the built-in flow templates.
var Templates = []Template{
	{ID: "riset-naskah", Name: "Riset & Naskah", ContentType: "video", Stages: []Stage{
		{ID: "research", Role: "researcher"},
		{ID: "script", Role: "scriptwriter", After: []string{"research"}},
	}},
}

// FindTemplate returns the template with the given ID.
func FindTemplate(id string) (Template, bool) {
	for _, t := range Templates {
		if t.ID == id {
			return t, true
		}
	}
	return Template{}, false
}

// Validate rejects unknown roles, missing After targets, duplicate IDs and cycles.
func (t Template) Validate() error {
	seen := map[string]bool{}
	for _, s := range t.Stages {
		if s.ID == "" {
			return fmt.Errorf("tahap tanpa ID")
		}
		if seen[s.ID] {
			return fmt.Errorf("ID tahap ganda: %s", s.ID)
		}
		seen[s.ID] = true
		if _, ok := FindRole(s.Role); !ok {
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
