package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type AgentProfile struct {
	ID, Name, AgentID, Model, Effort string
	ExtraArgs                        []string
	CreatedAt                        time.Time
}

// CreateProfile stores p, filling ID and CreatedAt.
func (s *Store) CreateProfile(ctx context.Context, p AgentProfile) (AgentProfile, error) {
	p.ID = newID()
	p.CreatedAt = time.Now().UTC()
	args, err := json.Marshal(p.ExtraArgs)
	if err != nil {
		return AgentProfile{}, err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO profiles (id, name, agent_id, model, effort, extra_args, created_at) VALUES (?,?,?,?,?,?,?)`,
		p.ID, p.Name, p.AgentID, p.Model, p.Effort, string(args), formatTime(p.CreatedAt))
	if err != nil {
		return AgentProfile{}, err
	}
	return p, nil
}

const profileCols = `id, name, agent_id, model, effort, extra_args, created_at`

type scanner interface{ Scan(...any) error }

func scanProfile(r scanner) (AgentProfile, error) {
	var p AgentProfile
	var args, created string
	if err := r.Scan(&p.ID, &p.Name, &p.AgentID, &p.Model, &p.Effort, &args, &created); err != nil {
		return AgentProfile{}, err
	}
	if err := json.Unmarshal([]byte(args), &p.ExtraArgs); err != nil {
		return AgentProfile{}, err
	}
	t, err := parseTime(created)
	if err != nil {
		return AgentProfile{}, err
	}
	p.CreatedAt = t
	return p, nil
}

func (s *Store) GetProfile(ctx context.Context, id string) (AgentProfile, error) {
	p, err := scanProfile(s.db.QueryRowContext(ctx, `SELECT `+profileCols+` FROM profiles WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return AgentProfile{}, ErrNotFound
	}
	return p, err
}

func (s *Store) ListProfiles(ctx context.Context) ([]AgentProfile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+profileCols+` FROM profiles ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentProfile
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) DeleteProfile(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM profiles WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateProfile changes the name, model, effort and extra args of
// profile p.ID, keeping its agent and creation time. It returns the
// stored row, or ErrNotFound.
func (s *Store) UpdateProfile(ctx context.Context, p AgentProfile) (AgentProfile, error) {
	args, err := json.Marshal(p.ExtraArgs)
	if err != nil {
		return AgentProfile{}, err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE profiles SET name=?, model=?, effort=?, extra_args=? WHERE id=?`,
		p.Name, p.Model, p.Effort, string(args), p.ID)
	if err != nil {
		return AgentProfile{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return AgentProfile{}, ErrNotFound
	}
	return s.GetProfile(ctx, p.ID)
}
