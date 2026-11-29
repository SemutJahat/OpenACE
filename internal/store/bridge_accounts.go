package store

import "context"

// BridgeAccount is a Google account of the Gemini bridge: the bridge's own
// account id, a label to show, its place in the order, and whether it is on.
type BridgeAccount struct {
	ID, Label string
	Position  int
	Enabled   bool
}

// ListBridgeAccounts returns the bridge accounts by position.
func (s *Store) ListBridgeAccounts(ctx context.Context) ([]BridgeAccount, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, label, position, enabled FROM bridge_accounts ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BridgeAccount
	for rows.Next() {
		var a BridgeAccount
		if err := rows.Scan(&a.ID, &a.Label, &a.Position, &a.Enabled); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AddBridgeAccount appends an account; an id that is already stored keeps its
// row, label and place.
func (s *Store) AddBridgeAccount(ctx context.Context, id, label string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO bridge_accounts (id, label, position)
		VALUES (?, ?, (SELECT COALESCE(MAX(position)+1, 0) FROM bridge_accounts))
		ON CONFLICT(id) DO NOTHING`, id, label)
	return err
}

// RenameBridgeAccount sets the label of id, or returns ErrNotFound.
func (s *Store) RenameBridgeAccount(ctx context.Context, id, label string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE bridge_accounts SET label=? WHERE id=?`, label, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetBridgeAccountEnabled turns id on or off, or returns ErrNotFound.
func (s *Store) SetBridgeAccountEnabled(ctx context.Context, id string, on bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE bridge_accounts SET enabled=? WHERE id=?`, on, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ReorderBridgeAccounts puts the accounts in the order of ids, which must list
// each stored account exactly once, else ErrBadOrder.
func (s *Store) ReorderBridgeAccounts(ctx context.Context, ids []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id FROM bridge_accounts`)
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
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE bridge_accounts SET position=? WHERE id=?`, i, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteBridgeAccount removes id and closes the gap in the order. An unknown
// id is not an error.
func (s *Store) DeleteBridgeAccount(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM bridge_accounts WHERE id=?`, id); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM bridge_accounts ORDER BY position, id`)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var x string
		if err := rows.Scan(&x); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for i, x := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE bridge_accounts SET position=? WHERE id=?`, i, x); err != nil {
			return err
		}
	}
	return tx.Commit()
}
