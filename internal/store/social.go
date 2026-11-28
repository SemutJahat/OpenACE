package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// SocialPlatforms lists the platforms a social account can belong to, in display order.
var SocialPlatforms = []string{"youtube", "instagram", "facebook", "tiktok"}

// SocialAccount is one social media account, optionally owned by a persona (brand).
// ExternalID is the YouTube channel id; other platforms leave it empty.
type SocialAccount struct {
	ID, Platform, Name, Handle, URL, PersonaID, ExternalID string
	CreatedAt, UpdatedAt                                   time.Time
}

const socialCols = `id, platform, name, handle, url, persona_id, external_id, created_at, updated_at`

func scanSocialAccount(r scanner) (SocialAccount, error) {
	var a SocialAccount
	var created, updated string
	if err := r.Scan(&a.ID, &a.Platform, &a.Name, &a.Handle, &a.URL, &a.PersonaID, &a.ExternalID, &created, &updated); err != nil {
		return SocialAccount{}, err
	}
	var err error
	if a.CreatedAt, err = parseTime(created); err != nil {
		return SocialAccount{}, err
	}
	a.UpdatedAt, err = parseTime(updated)
	return a, err
}

func validSocialPlatform(p string) bool {
	for _, v := range SocialPlatforms {
		if v == p {
			return true
		}
	}
	return false
}

// CreateSocialAccount stores a under a new id. It rejects an unknown platform.
func (s *Store) CreateSocialAccount(ctx context.Context, a SocialAccount) (SocialAccount, error) {
	if !validSocialPlatform(a.Platform) {
		return SocialAccount{}, fmt.Errorf("store: unknown social platform %q", a.Platform)
	}
	a.ID = newID()
	a.CreatedAt = time.Now().UTC()
	a.UpdatedAt = a.CreatedAt
	_, err := s.db.ExecContext(ctx, `INSERT INTO social_accounts (`+socialCols+`) VALUES (?,?,?,?,?,?,?,?,?)`,
		a.ID, a.Platform, a.Name, a.Handle, a.URL, a.PersonaID, a.ExternalID, formatTime(a.CreatedAt), formatTime(a.UpdatedAt))
	if err != nil {
		return SocialAccount{}, err
	}
	return a, nil
}

// ListSocialAccounts returns every account ordered by platform (SocialPlatforms order), then name.
func (s *Store) ListSocialAccounts(ctx context.Context) ([]SocialAccount, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+socialCols+` FROM social_accounts
		ORDER BY CASE platform WHEN 'youtube' THEN 0 WHEN 'instagram' THEN 1 WHEN 'facebook' THEN 2 WHEN 'tiktok' THEN 3 ELSE 4 END,
		name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SocialAccount{}
	for rows.Next() {
		a, err := scanSocialAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetSocialAccount returns one account, or ErrNotFound.
func (s *Store) GetSocialAccount(ctx context.Context, id string) (SocialAccount, error) {
	a, err := scanSocialAccount(s.db.QueryRowContext(ctx, `SELECT `+socialCols+` FROM social_accounts WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return SocialAccount{}, ErrNotFound
	}
	return a, err
}

// FindSocialAccountByExternal returns the account of platform with externalID, or ErrNotFound.
func (s *Store) FindSocialAccountByExternal(ctx context.Context, platform, externalID string) (SocialAccount, error) {
	a, err := scanSocialAccount(s.db.QueryRowContext(ctx,
		`SELECT `+socialCols+` FROM social_accounts WHERE platform=? AND external_id=? ORDER BY created_at, id LIMIT 1`,
		platform, externalID))
	if errors.Is(err, sql.ErrNoRows) {
		return SocialAccount{}, ErrNotFound
	}
	return a, err
}

// UpdateSocialAccount sets name, handle, url and persona_id of a.ID.
func (s *Store) UpdateSocialAccount(ctx context.Context, a SocialAccount) (SocialAccount, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE social_accounts SET name=?, handle=?, url=?, persona_id=?, updated_at=? WHERE id=?`,
		a.Name, a.Handle, a.URL, a.PersonaID, formatTime(time.Now()), a.ID)
	if err != nil {
		return SocialAccount{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return SocialAccount{}, ErrNotFound
	}
	return s.GetSocialAccount(ctx, a.ID)
}

// DeleteSocialAccount removes an account, or returns ErrNotFound.
func (s *Store) DeleteSocialAccount(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM social_accounts WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
