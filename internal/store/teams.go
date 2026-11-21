package store

import "context"

// ListTeams returns teams in insertion order.
func (s *Store) ListTeams(ctx context.Context) ([]Doc, error) { return s.listDocs(ctx, "teams") }

func (s *Store) GetTeam(ctx context.Context, id string) (Doc, error) {
	return s.getDoc(ctx, "teams", id)
}

// PutTeam inserts or replaces a team.
func (s *Store) PutTeam(ctx context.Context, d Doc) error { return s.putDoc(ctx, "teams", d) }

func (s *Store) DeleteTeam(ctx context.Context, id string) error {
	return s.deleteDoc(ctx, "teams", id)
}
