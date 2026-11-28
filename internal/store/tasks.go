package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Task is one unit of work for a role in a production. DependsOn holds task IDs.
// PendingReview is the review copy (e.g. reviews/round-1.json) whose revision
// waits for the owner; it is empty when none does.
type Task struct {
	ID, ProductionID, StageID, RoleID, ProfileID, Status, SessionID, Outcome, Note, Question string
	DependsOn                                                                                []string
	Attempt, ReviewRounds                                                                    int
	RetryNote                                                                                string
	AwaitingApproval                                                                         bool
	PendingReview                                                                            string
	StartedAt, EndedAt, WaitUntil                                                            *time.Time
	CreatedAt                                                                                time.Time
}

// TaskEvent is one entry in a task's history. Kind: status, report, ask, answer, retry, artifact.
type TaskEvent struct {
	ID, TaskID, Kind, Text string
	At                     time.Time
}

const taskCols = `id, production_id, stage_id, role_id, profile_id, status, session_id, outcome, note, question, depends_on, attempt, started_at, ended_at, created_at, retry_note, review_rounds, awaiting_approval, pending_review, wait_until`

func scanTask(r scanner) (Task, error) {
	var t Task
	var deps, created string
	var awaiting int
	var started, ended, wait sql.NullString
	if err := r.Scan(&t.ID, &t.ProductionID, &t.StageID, &t.RoleID, &t.ProfileID, &t.Status, &t.SessionID,
		&t.Outcome, &t.Note, &t.Question, &deps, &t.Attempt, &started, &ended, &created, &t.RetryNote, &t.ReviewRounds, &awaiting, &t.PendingReview, &wait); err != nil {
		return Task{}, err
	}
	t.AwaitingApproval = awaiting != 0
	if err := json.Unmarshal([]byte(deps), &t.DependsOn); err != nil {
		return Task{}, err
	}
	var err error
	if t.CreatedAt, err = parseTime(created); err != nil {
		return Task{}, err
	}
	if started.Valid {
		v, err := parseTime(started.String)
		if err != nil {
			return Task{}, err
		}
		t.StartedAt = &v
	}
	if ended.Valid {
		v, err := parseTime(ended.String)
		if err != nil {
			return Task{}, err
		}
		t.EndedAt = &v
	}
	if wait.Valid {
		v, err := parseTime(wait.String)
		if err != nil {
			return Task{}, err
		}
		t.WaitUntil = &v
	}
	return t, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return formatTime(*t)
}

// CreateTasks inserts all tasks in one transaction, filling ID and CreatedAt.
// Entries in DependsOn that match the StageID of another task in the batch are
// replaced with that task's ID.
func (s *Store) CreateTasks(ctx context.Context, in []Task) ([]Task, error) {
	out := make([]Task, len(in))
	copy(out, in)
	byStage := map[string]string{}
	base := time.Now().UTC()
	for i := range out {
		out[i].ID = newID()
		// strictly increasing so ListTasks keeps batch order
		out[i].CreatedAt = base.Add(time.Duration(i) * time.Nanosecond)
		if out[i].StageID != "" {
			byStage[out[i].StageID] = out[i].ID
		}
	}
	for i := range out {
		if out[i].DependsOn == nil {
			continue
		}
		deps := make([]string, len(out[i].DependsOn))
		for j, d := range out[i].DependsOn {
			if id, ok := byStage[d]; ok {
				deps[j] = id
			} else {
				deps[j] = d
			}
		}
		out[i].DependsOn = deps
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, t := range out {
		deps, err := json.Marshal(t.DependsOn)
		if err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO tasks (`+taskCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			t.ID, t.ProductionID, t.StageID, t.RoleID, t.ProfileID, t.Status, t.SessionID, t.Outcome, t.Note, t.Question,
			string(deps), t.Attempt, nullTime(t.StartedAt), nullTime(t.EndedAt), formatTime(t.CreatedAt),
			t.RetryNote, t.ReviewRounds, boolInt(t.AwaitingApproval), t.PendingReview, nullTime(t.WaitUntil))
		if err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) GetTask(ctx context.Context, id string) (Task, error) {
	t, err := scanTask(s.db.QueryRowContext(ctx, `SELECT `+taskCols+` FROM tasks WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	return t, err
}

func (s *Store) queryTasks(ctx context.Context, q string, args ...any) ([]Task, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListTasks returns a production's tasks ordered by CreatedAt then ID.
func (s *Store) ListTasks(ctx context.Context, productionID string) ([]Task, error) {
	return s.queryTasks(ctx, `SELECT `+taskCols+` FROM tasks WHERE production_id=? ORDER BY created_at, id`, productionID)
}

// ListTasksByStatus returns tasks (across productions) in any of the statuses.
func (s *Store) ListTasksByStatus(ctx context.Context, statuses ...string) ([]Task, error) {
	if len(statuses) == 0 {
		return nil, nil
	}
	args := make([]any, len(statuses))
	for i, st := range statuses {
		args[i] = st
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(statuses)), ",")
	return s.queryTasks(ctx, `SELECT `+taskCols+` FROM tasks WHERE status IN (`+ph+`) ORDER BY created_at, id`, args...)
}

// UpdateTask rewrites the whole row except ID, ProductionID and CreatedAt.
func (s *Store) UpdateTask(ctx context.Context, t Task) error {
	deps, err := json.Marshal(t.DependsOn)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE tasks SET stage_id=?, role_id=?, profile_id=?, status=?, session_id=?, outcome=?, note=?, question=?,
			depends_on=?, attempt=?, started_at=?, ended_at=?, retry_note=?, review_rounds=?, awaiting_approval=?, pending_review=?, wait_until=? WHERE id=?`,
		t.StageID, t.RoleID, t.ProfileID, t.Status, t.SessionID, t.Outcome, t.Note, t.Question,
		string(deps), t.Attempt, nullTime(t.StartedAt), nullTime(t.EndedAt), t.RetryNote, t.ReviewRounds, boolInt(t.AwaitingApproval), t.PendingReview, nullTime(t.WaitUntil), t.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AddTaskEvent stores e, filling ID and (when zero) At.
func (s *Store) AddTaskEvent(ctx context.Context, e TaskEvent) error {
	e.ID = newID()
	if e.At.IsZero() {
		e.At = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO task_events (id, task_id, kind, text, at) VALUES (?,?,?,?,?)`,
		e.ID, e.TaskID, e.Kind, e.Text, formatTime(e.At))
	return err
}

// ListTaskEvents returns a task's events in time order.
func (s *Store) ListTaskEvents(ctx context.Context, taskID string) ([]TaskEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, task_id, kind, text, at FROM task_events WHERE task_id=? ORDER BY at, id`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TaskEvent
	for rows.Next() {
		var e TaskEvent
		var at string
		if err := rows.Scan(&e.ID, &e.TaskID, &e.Kind, &e.Text, &at); err != nil {
			return nil, err
		}
		if e.At, err = parseTime(at); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
