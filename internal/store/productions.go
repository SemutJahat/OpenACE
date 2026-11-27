package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Production is one video production. Roles maps role ID to profile ID.
type Production struct {
	ID, Title, Brief, TemplateID, Language, Dir, Status string
	ImageEngine                                         string `json:"imageEngine"`
	Kind                                                string
	PersonaID, CopywritingID, VisualStyleID             string
	Platforms                                           []string
	SourceURLs                                          []string
	SourceVideos                                        []string
	Roles                                               map[string]string
	CreatedAt                                           time.Time
}

const productionCols = `id, title, brief, template_id, language, dir, status, platforms, roles, created_at, image_engine, source_urls, source_videos, kind, persona_id, copywriting_id, visual_style_id`

func scanProduction(r scanner) (Production, error) {
	var p Production
	var platforms, roles, created, urls, videos string
	if err := r.Scan(&p.ID, &p.Title, &p.Brief, &p.TemplateID, &p.Language, &p.Dir, &p.Status, &platforms, &roles, &created, &p.ImageEngine, &urls, &videos, &p.Kind, &p.PersonaID, &p.CopywritingID, &p.VisualStyleID); err != nil {
		return Production{}, err
	}
	var err error
	if err = json.Unmarshal([]byte(platforms), &p.Platforms); err != nil {
		return Production{}, err
	}
	if err := json.Unmarshal([]byte(roles), &p.Roles); err != nil {
		return Production{}, err
	}
	if p.SourceURLs, err = unmarshalList(urls); err != nil {
		return Production{}, err
	}
	if p.SourceVideos, err = unmarshalList(videos); err != nil {
		return Production{}, err
	}
	t, err := parseTime(created)
	if err != nil {
		return Production{}, err
	}
	p.CreatedAt = t
	return p, nil
}

// unmarshalList decodes a JSON string array, returning an empty non-nil slice
// for "[]" or null so the API emits [] rather than null.
func unmarshalList(s string) ([]string, error) {
	var l []string
	if err := json.Unmarshal([]byte(s), &l); err != nil {
		return nil, err
	}
	if l == nil {
		l = []string{}
	}
	return l, nil
}

func marshalList(l []string) (string, error) {
	if l == nil {
		l = []string{}
	}
	b, err := json.Marshal(l)
	return string(b), err
}

// CreateProduction stores p, filling ID and CreatedAt.
func (s *Store) CreateProduction(ctx context.Context, p Production) (Production, error) {
	p.ID = newID()
	if p.Kind == "" {
		p.Kind = "content"
	}
	p.CreatedAt = time.Now().UTC()
	platforms, err := json.Marshal(p.Platforms)
	if err != nil {
		return Production{}, err
	}
	roles, err := json.Marshal(p.Roles)
	if err != nil {
		return Production{}, err
	}
	urls, err := marshalList(p.SourceURLs)
	if err != nil {
		return Production{}, err
	}
	videos, err := marshalList(p.SourceVideos)
	if err != nil {
		return Production{}, err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO productions (`+productionCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.ID, p.Title, p.Brief, p.TemplateID, p.Language, p.Dir, p.Status, string(platforms), string(roles), formatTime(p.CreatedAt), p.ImageEngine, urls, videos, p.Kind, p.PersonaID, p.CopywritingID, p.VisualStyleID)
	if err != nil {
		return Production{}, err
	}
	if p.SourceURLs == nil {
		p.SourceURLs = []string{}
	}
	if p.SourceVideos == nil {
		p.SourceVideos = []string{}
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

// SetProductionStatus sets the status. When it becomes "done", plan items
// linked to the production and still diproduksi become selesai, in the same
// transaction.
func (s *Store) SetProductionStatus(ctx context.Context, id, status string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE productions SET status=? WHERE id=?`, status, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if status == "done" {
		if _, err := tx.ExecContext(ctx, `UPDATE plan_items SET status=?, updated_at=? WHERE production_id=? AND status=?`,
			PlanItemDone, formatTime(time.Now()), id, PlanItemProducing); err != nil {
			return err
		}
	}
	return tx.Commit()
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

// DeleteProductionsByTemplate deletes, in one transaction, every production
// of templateID and the rows that belong only to it: its tasks with their
// events, the sessions of those tasks and of its director (unless another
// production still uses them), artifacts, image log, director, chat,
// YouTube uploads, asset locks and master data job sources. Copywritings,
// visual styles, plans and assets that name the production keep their rows;
// their code already shows a missing production. It returns the deleted
// productions' dirs; a second call returns none.
func (s *Store) DeleteProductionsByTemplate(ctx context.Context, templateID string) ([]string, error) {
	if templateID == "" {
		return nil, errors.New("store: empty production template")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT dir FROM productions WHERE template_id=? ORDER BY created_at, id`, templateID)
	if err != nil {
		return nil, err
	}
	dirs := []string{}
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			rows.Close()
			return nil, err
		}
		dirs = append(dirs, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(dirs) == 0 {
		return dirs, nil
	}
	const ids = `SELECT id FROM productions WHERE template_id=?`
	for _, q := range []string{
		`DELETE FROM sessions WHERE id IN (
			SELECT session_id FROM tasks WHERE production_id IN (` + ids + `)
			UNION SELECT session_id FROM directors WHERE production_id IN (` + ids + `))
		 AND id NOT IN (SELECT session_id FROM tasks WHERE production_id NOT IN (` + ids + `))
		 AND id NOT IN (SELECT session_id FROM directors WHERE production_id NOT IN (` + ids + `))`,
		`DELETE FROM task_events WHERE task_id IN (SELECT id FROM tasks WHERE production_id IN (` + ids + `))`,
		`DELETE FROM artifacts WHERE production_id IN (` + ids + `)`,
		`DELETE FROM image_log WHERE production_id IN (` + ids + `)`,
		`DELETE FROM directors WHERE production_id IN (` + ids + `)`,
		`DELETE FROM chat_messages WHERE production_id IN (` + ids + `)`,
		`DELETE FROM youtube_uploads WHERE production_id IN (` + ids + `)`,
		`DELETE FROM production_assets WHERE production_id IN (` + ids + `)`,
		`DELETE FROM masterdata_job_sources WHERE production_id IN (` + ids + `)`,
		`DELETE FROM tasks WHERE production_id IN (` + ids + `)`,
		`DELETE FROM productions WHERE template_id=?`,
	} {
		args := make([]any, strings.Count(q, "?"))
		for i := range args {
			args[i] = templateID
		}
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return nil, err
		}
	}
	return dirs, tx.Commit()
}
