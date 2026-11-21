package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Production is one video production. Roles maps role ID to profile ID.
type Production struct {
	ID, Title, Brief, TemplateID, Language, Dir, Status string
	ImageEngine                                         string `json:"imageEngine"`
	Platforms                                           []string
	Roles                                               map[string]string
	CreatedAt                                           time.Time
}

const productionCols = `id, title, brief, template_id, language, dir, status, platforms, roles, created_at, image_engine`

func scanProduction(r scanner) (Production, error) {
	var p Production
	var platforms, roles, created string
	if err := r.Scan(&p.ID, &p.Title, &p.Brief, &p.TemplateID, &p.Language, &p.Dir, &p.Status, &platforms, &roles, &created, &p.ImageEngine); err != nil {
		return Production{}, err
	}
	if err := json.Unmarshal([]byte(platforms), &p.Platforms); err != nil {
		return Production{}, err
	}
	if err := json.Unmarshal([]byte(roles), &p.Roles); err != nil {
		return Production{}, err
	}
	t, err := parseTime(created)
	if err != nil {
		return Production{}, err
	}
	p.CreatedAt = t
	return p, nil
}

// CreateProduction stores p, filling ID and CreatedAt.
func (s *Store) CreateProduction(ctx context.Context, p Production) (Production, error) {
	p.ID = newID()
	p.CreatedAt = time.Now().UTC()
	platforms, err := json.Marshal(p.Platforms)
	if err != nil {
		return Production{}, err
	}
	roles, err := json.Marshal(p.Roles)
	if err != nil {
		return Production{}, err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO productions (`+productionCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		p.ID, p.Title, p.Brief, p.TemplateID, p.Language, p.Dir, p.Status, string(platforms), string(roles), formatTime(p.CreatedAt), p.ImageEngine)
	if err != nil {
		return Production{}, err
	}
	return p, nil
}

func (s *Store) GetProduction(ctx context.Context, id string) (Production, error) {
	p, err := scanProduction(s.db.QueryRowContext(ctx, `SELECT `+productionCols+` FROM productions WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Production{}, ErrNotFound
	}
	return p, err
}

// ListProductions returns all productions, newest first.
func (s *Store) ListProductions(ctx context.Context) ([]Production, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+productionCols+` FROM productions ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Production
	for rows.Next() {
		p, err := scanProduction(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) SetProductionStatus(ctx context.Context, id, status string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE productions SET status=? WHERE id=?`, status, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetProductionDir records the production folder. The folder is named after the
// ID, which CreateProduction assigns, so it is set right after creation.
func (s *Store) SetProductionDir(ctx context.Context, id, dir string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE productions SET dir=? WHERE id=?`, dir, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
