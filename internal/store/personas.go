package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Persona is a brand persona: a name, a description, an identity document
// and an optional logo file name.
type Persona struct {
	ID, Name, Description string
	Identity              json.RawMessage
	Logo                  string
	CreatedAt, UpdatedAt  time.Time
}

const personaCols = `id, name, description, identity, logo, created_at, updated_at`

func scanPersona(r scanner) (Persona, error) {
	var p Persona
	var identity, created, updated string
	if err := r.Scan(&p.ID, &p.Name, &p.Description, &identity, &p.Logo, &created, &updated); err != nil {
		return Persona{}, err
	}
	p.Identity = json.RawMessage(identity)
	var err error
	if p.CreatedAt, err = parseTime(created); err != nil {
		return Persona{}, err
	}
	if p.UpdatedAt, err = parseTime(updated); err != nil {
		return Persona{}, err
	}
	return p, nil
}

func identityOrEmpty(b json.RawMessage) string {
	if len(b) == 0 {
		return "{}"
	}
	return string(b)
}

func (s *Store) CreatePersona(ctx context.Context, p Persona) (Persona, error) {
	p.ID = newID()
	p.CreatedAt = time.Now().UTC()
	p.UpdatedAt = p.CreatedAt
	p.Identity = json.RawMessage(identityOrEmpty(p.Identity))
	_, err := s.db.ExecContext(ctx, `INSERT INTO personas (`+personaCols+`) VALUES (?,?,?,?,?,?,?)`,
		p.ID, p.Name, p.Description, string(p.Identity), p.Logo, formatTime(p.CreatedAt), formatTime(p.UpdatedAt))
	if err != nil {
		return Persona{}, err
	}
	return p, nil
}

// ListPersonas returns every persona ordered by name.
func (s *Store) ListPersonas(ctx context.Context) ([]Persona, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+personaCols+` FROM personas ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Persona
	for rows.Next() {
		p, err := scanPersona(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetPersona(ctx context.Context, id string) (Persona, error) {
	p, err := scanPersona(s.db.QueryRowContext(ctx, `SELECT `+personaCols+` FROM personas WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Persona{}, ErrNotFound
	}
	return p, err
}

// UpdatePersona sets name, description and identity of p.ID.
func (s *Store) UpdatePersona(ctx context.Context, p Persona) (Persona, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE personas SET name=?, description=?, identity=?, updated_at=? WHERE id=?`,
		p.Name, p.Description, identityOrEmpty(p.Identity), formatTime(time.Now()), p.ID)
	if err != nil {
		return Persona{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Persona{}, ErrNotFound
	}
	return s.GetPersona(ctx, p.ID)
}

func (s *Store) SetPersonaLogo(ctx context.Context, id, logo string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE personas SET logo=?, updated_at=? WHERE id=?`, logo, formatTime(time.Now()), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeletePersona removes a persona and clears the persona_id of its social
// accounts in one transaction; the accounts stay.
func (s *Store) DeletePersona(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM personas WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE social_accounts SET persona_id='' WHERE persona_id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}
