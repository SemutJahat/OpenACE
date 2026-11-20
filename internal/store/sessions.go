package store

import (
	"context"
	"database/sql"
	"time"
)

type SessionRecord struct {
	ID, ProfileID, AgentID, Dir, State string
	ExitCode                           *int
	CreatedAt                          time.Time
	EndedAt                            *time.Time
}

// PutSession inserts or updates a session record. A zero CreatedAt becomes now.
func (s *Store) PutSession(ctx context.Context, r SessionRecord) error {
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now().UTC()
	}
	var code any
	if r.ExitCode != nil {
		code = *r.ExitCode
	}
	var ended any
	if r.EndedAt != nil {
		ended = formatTime(*r.EndedAt)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (id, profile_id, agent_id, dir, state, exit_code, created_at, ended_at)
		VALUES (?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET profile_id=excluded.profile_id, agent_id=excluded.agent_id, dir=excluded.dir,
			state=excluded.state, exit_code=excluded.exit_code, ended_at=excluded.ended_at`,
		r.ID, r.ProfileID, r.AgentID, r.Dir, r.State, code, formatTime(r.CreatedAt), ended)
	return err
}

// ListSessions returns all sessions, newest first.
func (s *Store) ListSessions(ctx context.Context) ([]SessionRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, profile_id, agent_id, dir, state, exit_code, created_at, ended_at
		FROM sessions ORDER BY created_at DESC, rowid DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SessionRecord
	for rows.Next() {
		var r SessionRecord
		var code sql.NullInt64
		var created string
		var ended sql.NullString
		if err := rows.Scan(&r.ID, &r.ProfileID, &r.AgentID, &r.Dir, &r.State, &code, &created, &ended); err != nil {
			return nil, err
		}
		if code.Valid {
			c := int(code.Int64)
			r.ExitCode = &c
		}
		if r.CreatedAt, err = parseTime(created); err != nil {
			return nil, err
		}
		if ended.Valid {
			t, err := parseTime(ended.String)
			if err != nil {
				return nil, err
			}
			r.EndedAt = &t
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MarkOrphansExited marks every non-exited session as exited (used at startup,
// when no process can still own them) and returns how many changed.
func (s *Store) MarkOrphansExited(ctx context.Context) (int, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE sessions SET state='exited', ended_at=? WHERE state<>'exited'`, formatTime(time.Now()))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}
