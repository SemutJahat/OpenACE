package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Director is the optional per-production Director session.
type Director struct {
	ProductionID, SessionID, ProfileID string
	StartedAt                          time.Time
	Ended                              bool
}

// PutDirector inserts d or replaces the director of its production.
func (s *Store) PutDirector(ctx context.Context, d Director) error {
	if d.StartedAt.IsZero() {
		d.StartedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO directors (production_id, session_id, profile_id, started_at, ended) VALUES (?,?,?,?,?)
		 ON CONFLICT(production_id) DO UPDATE SET session_id=excluded.session_id, profile_id=excluded.profile_id,
			started_at=excluded.started_at, ended=excluded.ended`,
		d.ProductionID, d.SessionID, d.ProfileID, formatTime(d.StartedAt), boolInt(d.Ended))
	return err
}

func scanDirector(r scanner) (Director, error) {
	var d Director
	var started string
	var ended int
	if err := r.Scan(&d.ProductionID, &d.SessionID, &d.ProfileID, &started, &ended); err != nil {
		return Director{}, err
	}
	d.Ended = ended != 0
	var err error
	d.StartedAt, err = parseTime(started)
	return d, err
}

const directorCols = `production_id, session_id, profile_id, started_at, ended`

// GetDirector returns the director of a production, or ErrNotFound.
func (s *Store) GetDirector(ctx context.Context, productionID string) (Director, error) {
	d, err := scanDirector(s.db.QueryRowContext(ctx, `SELECT `+directorCols+` FROM directors WHERE production_id=?`, productionID))
	if errors.Is(err, sql.ErrNoRows) {
		return Director{}, ErrNotFound
	}
	return d, err
}

// ListDirectors returns every director, oldest first.
func (s *Store) ListDirectors(ctx context.Context) ([]Director, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+directorCols+` FROM directors ORDER BY started_at, production_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Director{}
	for rows.Next() {
		d, err := scanDirector(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// SetDirectorEnded marks a production's director as ended.
func (s *Store) SetDirectorEnded(ctx context.Context, productionID string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE directors SET ended=1 WHERE production_id=?`, productionID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
