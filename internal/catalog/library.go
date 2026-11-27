package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"openace/internal/store"
)

var (
	ErrInUse    = errors.New("role is still used by a team")
	ErrInvalid  = errors.New("invalid data")
	ErrNotFound = errors.New("not found")
)

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// Library is the store-backed set of roles and teams.
type Library struct {
	st          *store.Store
	skillExists func(string) bool
}

// NewLibrary returns a Library. A nil skillExists accepts any skill name.
func NewLibrary(st *store.Store, skillExists func(string) bool) *Library {
	return &Library{st: st, skillExists: skillExists}
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

func notFound(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return err
}

// Seed inserts built-in roles and teams whose IDs are not present. It never overwrites.
func (l *Library) Seed(ctx context.Context) error {
	for _, r := range Roles {
		if _, err := l.st.GetRole(ctx, r.ID); err == nil {
			continue
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		if err := l.putRole(ctx, r); err != nil {
			return err
		}
	}
	for _, t := range Teams {
		if _, err := l.st.GetTeam(ctx, t.ID); err == nil {
			continue
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		if err := l.putTeam(ctx, t); err != nil {
			return err
		}
	}
	return nil
}

// retiredTeams are built-in teams that no longer ship.
var retiredTeams = []string{"riset-naskah", "riset-visual-narasi", "explainer-pendek", "cerita-pendek", "clone-reproduce"}

// RetireBuiltins deletes the retired built-in teams still stored as built-ins
// and the cloner role when no team uses it. Running it again does nothing.
func (l *Library) RetireBuiltins(ctx context.Context) error {
	for _, id := range retiredTeams {
		d, err := l.st.GetTeam(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		t, err := decodeTeam(d)
		if err != nil {
			return err
		}
		if !t.Builtin {
			continue
		}
		if err := l.st.DeleteTeam(ctx, id); err != nil {
			return err
		}
	}
	if _, err := l.st.GetRole(ctx, "cloner"); errors.Is(err, store.ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	// Old Clone & Reproduce productions are deleted at startup before this
	// runs, so only a stored team keeps the role.
	used, err := l.st.RoleInUse(ctx, "cloner")
	if err != nil || used {
		return err
	}
	return l.st.DeleteRole(ctx, "cloner")
}

// UpgradeBuiltinRoles replaces each stored built-in role that still equals
// an old version in oldBuiltinRoles with its current version, keeping the
// stored default profile. Roles the owner edited or deleted stay as they are.
func (l *Library) UpgradeBuiltinRoles(ctx context.Context) error {
	for _, old := range oldBuiltinRoles {
		cur, ok := FindRole(old.ID)
		if !ok {
			continue
		}
		d, err := l.st.GetRole(ctx, old.ID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		stored, err := decodeRole(d)
		if err != nil {
			return err
		}
		if sameRole(stored, old) {
			cur.DefaultProfileID = stored.DefaultProfileID
			if err := l.putRole(ctx, cur); err != nil {
				return err
			}
		}
	}
	return nil
}

// sameRole compares every field the owner can edit except the default
// profile, which picking does not make the role edited.
func sameRole(a, b Role) bool {
	return a.ID == b.ID && a.Name == b.Name && a.Goal == b.Goal && a.Instructions == b.Instructions &&
		slices.Equal(a.Outputs, b.Outputs) && slices.Equal(a.Skills, b.Skills)
}

// UpgradeBuiltinTeams replaces each stored built-in team whose name, content
// type and stages still equal an old version in oldBuiltinTeams with its
// current version, keeping the stored roles and image engines. Teams the
// owner edited or deleted stay as they are.
func (l *Library) UpgradeBuiltinTeams(ctx context.Context) error {
	for _, old := range oldBuiltinTeams {
		var cur Team
		found := false
		for _, t := range Teams {
			if t.ID == old.ID {
				cur, found = t, true
			}
		}
		if !found {
			continue
		}
		d, err := l.st.GetTeam(ctx, old.ID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		stored, err := decodeTeam(d)
		if err != nil {
			return err
		}
		if sameTeam(stored, old) {
			cur.Roles = stored.Roles
			cur.ImageEngines = stored.ImageEngines
			if err := l.putTeam(ctx, cur); err != nil {
				return err
			}
		}
	}
	return nil
}

// sameTeam compares the fields UpgradeBuiltinTeams treats as the team's
// definition: name, content type and every stage. Roles and image engines
// are the owner's picks and do not count as an edit.
func sameTeam(a, b Team) bool {
	return a.ID == b.ID && a.Name == b.Name && a.ContentType == b.ContentType &&
		slices.EqualFunc(a.Stages, b.Stages, func(x, y Stage) bool {
			return x.ID == y.ID && x.Role == y.Role && slices.Equal(x.After, y.After) && slices.Equal(x.Outputs, y.Outputs)
		})
}

func (l *Library) putRole(ctx context.Context, r Role) error {
	if r.Outputs == nil {
		r.Outputs = []string{}
	}
	if r.Skills == nil {
		r.Skills = []string{}
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return l.st.PutRole(ctx, store.Doc{ID: r.ID, Data: b})
}

func (l *Library) putTeam(ctx context.Context, t Team) error {
	stages := make([]Stage, len(t.Stages))
	for i, s := range t.Stages {
		if s.After == nil {
			s.After = []string{}
		}
		stages[i] = s
	}
	t.Stages = stages
	if t.Roles == nil {
		t.Roles = map[string]string{}
	}
	if t.ImageEngines == nil {
		t.ImageEngines = map[string]string{}
	}
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return l.st.PutTeam(ctx, store.Doc{ID: t.ID, Data: b})
}

func decodeRole(d store.Doc) (Role, error) {
	var r Role
	if err := json.Unmarshal(d.Data, &r); err != nil {
		return Role{}, err
	}
	return r, nil
}

func decodeTeam(d store.Doc) (Team, error) {
	var t Team
	if err := json.Unmarshal(d.Data, &t); err != nil {
		return Team{}, err
	}
	return t, nil
}

func (l *Library) Role(ctx context.Context, id string) (Role, error) {
	d, err := l.st.GetRole(ctx, id)
	if err != nil {
		return Role{}, notFound(err)
	}
	return decodeRole(d)
}

func (l *Library) Roles(ctx context.Context) ([]Role, error) {
	docs, err := l.st.ListRoles(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Role, 0, len(docs))
	for _, d := range docs {
		r, err := decodeRole(d)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func (l *Library) Team(ctx context.Context, id string) (Team, error) {
	d, err := l.st.GetTeam(ctx, id)
	if err != nil {
		return Team{}, notFound(err)
	}
	return decodeTeam(d)
}

func (l *Library) Teams(ctx context.Context) ([]Team, error) {
	docs, err := l.st.ListTeams(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Team, 0, len(docs))
	for _, d := range docs {
		t, err := decodeTeam(d)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// SaveRole validates and upserts a role.
func (l *Library) SaveRole(ctx context.Context, r Role) error {
	if !idPattern.MatchString(r.ID) {
		return invalid("role ID must be lowercase letters, digits, or hyphens (max 32 characters, starting with a letter)")
	}
	if strings.TrimSpace(r.Name) == "" {
		return invalid("role name is required")
	}
	if l.skillExists != nil {
		for _, s := range r.Skills {
			if !l.skillExists(s) {
				return invalid("skill not found: %s", s)
			}
		}
	}
	return l.putRole(ctx, r)
}

// DeleteRole removes a role, or returns ErrInUse when a team stage uses it.
func (l *Library) DeleteRole(ctx context.Context, id string) error {
	if _, err := l.st.GetRole(ctx, id); err != nil {
		return notFound(err)
	}
	in, err := l.st.RoleInUse(ctx, id)
	if err != nil {
		return err
	}
	if in {
		return ErrInUse
	}
	return notFound(l.st.DeleteRole(ctx, id))
}

// SaveTeam validates and upserts a team. Stage roles must exist in the store.
func (l *Library) SaveTeam(ctx context.Context, t Team) error {
	if !idPattern.MatchString(t.ID) {
		return invalid("team ID must be lowercase letters, digits, or hyphens (max 32 characters, starting with a letter)")
	}
	if strings.TrimSpace(t.Name) == "" {
		return invalid("team name is required")
	}
	var lookupErr error
	exists := func(id string) bool {
		_, err := l.st.GetRole(ctx, id)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			lookupErr = err
		}
		return err == nil
	}
	if err := t.Validate(exists); err != nil {
		if lookupErr != nil {
			return lookupErr
		}
		return invalid("%s", err.Error())
	}
	return l.putTeam(ctx, t)
}

func (l *Library) DeleteTeam(ctx context.Context, id string) error {
	return notFound(l.st.DeleteTeam(ctx, id))
}

// SetMissingDefaultProfile gives profileID to every role without a default
// profile and returns how many roles changed.
func (l *Library) SetMissingDefaultProfile(ctx context.Context, profileID string) (int, error) {
	roles, err := l.Roles(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range roles {
		if r.DefaultProfileID != "" {
			continue
		}
		r.DefaultProfileID = profileID
		if err := l.putRole(ctx, r); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
