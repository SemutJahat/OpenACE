package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// CredentialInfo says a credential is set, never what it is.
type CredentialInfo struct {
	Provider  string
	UpdatedAt time.Time
}

// PutCredential stores the already encrypted value for provider.
func (s *Store) PutCredential(ctx context.Context, provider string, sealed []byte) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO credentials (provider, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(provider) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		provider, sealed, formatTime(time.Now()))
	return err
}

// GetCredential returns the encrypted value and when it was set.
func (s *Store) GetCredential(ctx context.Context, provider string) ([]byte, time.Time, error) {
	var v []byte
	var at string
	err := s.db.QueryRowContext(ctx, `SELECT value, updated_at FROM credentials WHERE provider=?`, provider).Scan(&v, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, ErrNotFound
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	t, err := parseTime(at)
	return v, t, err
}

// DeleteCredential removes provider's value; none stored is not an error.
func (s *Store) DeleteCredential(ctx context.Context, provider string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM credentials WHERE provider=?`, provider)
	return err
}

// ListCredentials lists the providers that have a value.
func (s *Store) ListCredentials(ctx context.Context) ([]CredentialInfo, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT provider, updated_at FROM credentials ORDER BY provider`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CredentialInfo
	for rows.Next() {
		var ci CredentialInfo
		var at string
		if err := rows.Scan(&ci.Provider, &at); err != nil {
			return nil, err
		}
		if ci.UpdatedAt, err = parseTime(at); err != nil {
			return nil, err
		}
		out = append(out, ci)
	}
	return out, rows.Err()
}
