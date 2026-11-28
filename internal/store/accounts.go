package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ErrLabelTaken is an account label already used by another account of the
// same provider (compared without case).
var ErrLabelTaken = errors.New("store: label taken")

// ErrBadOrder is a reorder that does not list every account of the provider
// exactly once.
var ErrBadOrder = errors.New("store: bad order")

// CredentialAccount is one labelled key of a provider, without its value.
type CredentialAccount struct {
	ID, Provider, Label  string
	Position             int
	CreatedAt, UpdatedAt time.Time
}

// AccountKey is an account's sealed value, for the server's key lookup.
type AccountKey struct {
	ID     string
	Sealed []byte
}

// ListAccounts lists provider's accounts in failover order.
func (s *Store) ListAccounts(ctx context.Context, provider string) ([]CredentialAccount, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, provider, label, position, created_at, updated_at
		FROM credential_accounts WHERE provider=? ORDER BY position, created_at`, provider)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CredentialAccount
	for rows.Next() {
		var a CredentialAccount
		var created, updated string
		if err := rows.Scan(&a.ID, &a.Provider, &a.Label, &a.Position, &created, &updated); err != nil {
			return nil, err
		}
		if a.CreatedAt, err = parseTime(created); err != nil {
			return nil, err
		}
		if a.UpdatedAt, err = parseTime(updated); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AccountKeys returns provider's sealed keys in failover order.
func (s *Store) AccountKeys(ctx context.Context, provider string) ([]AccountKey, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, value FROM credential_accounts WHERE provider=? ORDER BY position, created_at`, provider)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccountKey
	for rows.Next() {
		var k AccountKey
		if err := rows.Scan(&k.ID, &k.Sealed); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// labelTaken reports whether another account of provider (not id) uses label.
func labelTaken(ctx context.Context, tx *sql.Tx, provider, label, id string) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM credential_accounts WHERE provider=? AND lower(label)=lower(?) AND id<>?`,
		provider, label, id).Scan(&n)
	return n > 0, err
}

// CreateAccount appends an account with the already sealed value.
func (s *Store) CreateAccount(ctx context.Context, provider, label string, sealed []byte) (CredentialAccount, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CredentialAccount{}, err
	}
	defer tx.Rollback()
	a, err := createAccount(ctx, tx, provider, label, sealed)
	if err != nil {
		return CredentialAccount{}, err
	}
	return a, tx.Commit()
}

func createAccount(ctx context.Context, tx *sql.Tx, provider, label string, sealed []byte) (CredentialAccount, error) {
	if taken, err := labelTaken(ctx, tx, provider, label, ""); err != nil {
		return CredentialAccount{}, err
	} else if taken {
		return CredentialAccount{}, ErrLabelTaken
	}
	var pos int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position)+1, 0) FROM credential_accounts WHERE provider=?`, provider).Scan(&pos); err != nil {
		return CredentialAccount{}, err
	}
	now := time.Now().UTC()
	a := CredentialAccount{ID: newID(), Provider: provider, Label: label, Position: pos, CreatedAt: now, UpdatedAt: now}
	_, err := tx.ExecContext(ctx, `INSERT INTO credential_accounts (id, provider, label, value, position, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, a.ID, provider, label, sealed, pos, formatTime(now), formatTime(now))
	if err != nil {
		return CredentialAccount{}, err
	}
	// The stored precision, as a listing returns it.
	a.CreatedAt, _ = parseTime(formatTime(now))
	a.UpdatedAt = a.CreatedAt
	return a, nil
}

// UpdateAccount changes the label and/or the sealed value of provider's
// account id; a nil label or nil sealed leaves that part as it is.
func (s *Store) UpdateAccount(ctx context.Context, provider, id string, label *string, sealed []byte) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM credential_accounts WHERE provider=? AND id=?`, provider, id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	now := formatTime(time.Now())
	if label != nil {
		if taken, err := labelTaken(ctx, tx, provider, *label, id); err != nil {
			return err
		} else if taken {
			return ErrLabelTaken
		}
		if _, err := tx.ExecContext(ctx, `UPDATE credential_accounts SET label=?, updated_at=? WHERE id=?`, *label, now, id); err != nil {
			return err
		}
	}
	if sealed != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE credential_accounts SET value=?, updated_at=? WHERE id=?`, sealed, now, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteAccount removes provider's account id and closes the gap in the order.
func (s *Store) DeleteAccount(ctx context.Context, provider, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM credential_accounts WHERE provider=? AND id=?`, provider, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := renumber(ctx, tx, provider, nil); err != nil {
		return err
	}
	return tx.Commit()
}

// renumber sets positions 0..n-1: in ids order when given, else in the
// current order.
func renumber(ctx context.Context, tx *sql.Tx, provider string, ids []string) error {
	if ids == nil {
		rows, err := tx.QueryContext(ctx, `SELECT id FROM credential_accounts WHERE provider=? ORDER BY position, created_at`, provider)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE credential_accounts SET position=? WHERE provider=? AND id=?`, i, provider, id); err != nil {
			return err
		}
	}
	return nil
}

// ReorderAccounts puts provider's accounts in the order of ids, which must
// list each of them exactly once.
func (s *Store) ReorderAccounts(ctx context.Context, provider string, ids []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id FROM credential_accounts WHERE provider=?`, provider)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		have[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(ids) != len(have) {
		return ErrBadOrder
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !have[id] || seen[id] {
			return ErrBadOrder
		}
		seen[id] = true
	}
	if err := renumber(ctx, tx, provider, ids); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteAccounts removes every account of provider.
func (s *Store) DeleteAccounts(ctx context.Context, provider string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM credential_accounts WHERE provider=?`, provider)
	return err
}

// ReplaceFirstAccount sets the value of provider's first account, or
// creates it labelled Default when there is none, and returns its id.
func (s *Store) ReplaceFirstAccount(ctx context.Context, provider string, sealed []byte) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var id string
	err = tx.QueryRowContext(ctx, `SELECT id FROM credential_accounts WHERE provider=? ORDER BY position, created_at LIMIT 1`, provider).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		a, err := createAccount(ctx, tx, provider, "Default", sealed)
		if err != nil {
			return "", err
		}
		id = a.ID
	case err != nil:
		return "", err
	default:
		if _, err := tx.ExecContext(ctx, `UPDATE credential_accounts SET value=?, updated_at=? WHERE id=?`, sealed, formatTime(time.Now()), id); err != nil {
			return "", err
		}
	}
	return id, tx.Commit()
}
