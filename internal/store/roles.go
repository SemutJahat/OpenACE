package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Doc is a role or team kept as a JSON document. The catalog package owns the
// shape (it imports store, so store cannot import its types).
type Doc struct {
	ID   string
	Data json.RawMessage
}

func (s *Store) listDocs(ctx context.Context, table string) ([]Doc, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, data FROM `+table+` ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Doc
	for rows.Next() {
		var d Doc
		var data string
		if err := rows.Scan(&d.ID, &data); err != nil {
			return nil, err
		}
		d.Data = json.RawMessage(data)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) getDoc(ctx context.Context, table, id string) (Doc, error) {
	d := Doc{ID: id}
	var data string
	err := s.db.QueryRowContext(ctx, `SELECT data FROM `+table+` WHERE id=?`, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return Doc{}, ErrNotFound
	}
	if err != nil {
		return Doc{}, err
	}
	d.Data = json.RawMessage(data)
	return d, nil
}

func (s *Store) putDoc(ctx context.Context, table string, d Doc) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO `+table+` (id, data) VALUES (?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data`,
		d.ID, string(d.Data))
	return err
}

func (s *Store) deleteDoc(ctx context.Context, table, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM `+table+` WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListRoles returns roles in insertion order.
func (s *Store) ListRoles(ctx context.Context) ([]Doc, error) { return s.listDocs(ctx, "roles") }

func (s *Store) GetRole(ctx context.Context, id string) (Doc, error) {
	return s.getDoc(ctx, "roles", id)
}

// PutRole inserts or replaces a role.
func (s *Store) PutRole(ctx context.Context, d Doc) error { return s.putDoc(ctx, "roles", d) }

func (s *Store) DeleteRole(ctx context.Context, id string) error {
	return s.deleteDoc(ctx, "roles", id)
}

// RoleHasTasks reports whether any task row has the role.
func (s *Store) RoleHasTasks(ctx context.Context, roleID string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE role_id=?`, roleID).Scan(&n)
	return n > 0, err
}

// RoleInUse reports whether any team has a stage using the role.
func (s *Store) RoleInUse(ctx context.Context, id string) (bool, error) {
	teams, err := s.ListTeams(ctx)
	if err != nil {
		return false, err
	}
	for _, t := range teams {
		var v struct {
			Stages []struct {
				Role string `json:"role"`
			} `json:"stages"`
		}
		if err := json.Unmarshal(t.Data, &v); err != nil {
			return false, err
		}
		for _, st := range v.Stages {
			if st.Role == id {
				return true, nil
			}
		}
	}
	return false, nil
}
