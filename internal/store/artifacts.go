package store

import (
	"context"
	"time"
)

// Artifact is one version of a file in a production folder; Path is relative to it.
type Artifact struct {
	ID, ProductionID, TaskID, Path, Kind, Origin string
	Version                                      int
	CreatedAt                                    time.Time
}

// PutArtifact records a new version (last version for the path + 1).
func (s *Store) PutArtifact(ctx context.Context, a Artifact) (Artifact, error) {
	a.ID = newID()
	a.CreatedAt = time.Now().UTC()
	// single statement: the version is computed atomically with the insert.
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO artifacts (id, production_id, task_id, path, kind, origin, version, created_at)
		 SELECT ?,?,?,?,?,?, COALESCE(MAX(version),0)+1, ? FROM artifacts WHERE production_id=? AND path=?`,
		a.ID, a.ProductionID, a.TaskID, a.Path, a.Kind, a.Origin, formatTime(a.CreatedAt), a.ProductionID, a.Path)
	if err != nil {
		return Artifact{}, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT version FROM artifacts WHERE id=?`, a.ID).Scan(&a.Version); err != nil {
		return Artifact{}, err
	}
	return a, nil
}

// ListArtifacts returns only the latest version of each path, ordered by path.
func (s *Store) ListArtifacts(ctx context.Context, productionID string) ([]Artifact, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, production_id, task_id, path, kind, origin, version, created_at FROM artifacts a
		 WHERE production_id=? AND version=(SELECT MAX(version) FROM artifacts WHERE production_id=a.production_id AND path=a.path)
		 ORDER BY path`, productionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Artifact
	for rows.Next() {
		var a Artifact
		var created string
		if err := rows.Scan(&a.ID, &a.ProductionID, &a.TaskID, &a.Path, &a.Kind, &a.Origin, &a.Version, &created); err != nil {
			return nil, err
		}
		if a.CreatedAt, err = parseTime(created); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
