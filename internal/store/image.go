package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// ErrDefaultImageEngine is deleting the default image engine.
var ErrDefaultImageEngine = errors.New("the default image engine cannot be deleted")

// ImageEngine is one way to make images: an API provider (Kind "api",
// Provider "gemini" or "openai", BaseURL for openai) or a CLI command
// template (Kind "cli"). Exactly one engine is the default.
type ImageEngine struct {
	ID, Name, Kind, Provider, Model, BaseURL, Command string
	IsDefault                                         bool
	CreatedAt                                         time.Time
}

// ImageLog is one image a tool made: which engine, model and prompt, from
// which references, into which file. It never holds keys or image data.
type ImageLog struct {
	ID, ProductionID, TaskID, EngineID, Model, Prompt string
	Refs                                              []string
	Size, Seed, Out                                   string
	CreatedAt                                         time.Time
}

const imageEngineCols = `id, name, kind, provider, model, base_url, command, is_default, created_at`

func scanImageEngine(r interface{ Scan(...any) error }) (ImageEngine, error) {
	var e ImageEngine
	var created string
	if err := r.Scan(&e.ID, &e.Name, &e.Kind, &e.Provider, &e.Model, &e.BaseURL, &e.Command, &e.IsDefault, &created); err != nil {
		return ImageEngine{}, err
	}
	t, err := parseTime(created)
	e.CreatedAt = t
	return e, err
}

// ListImageEngines returns the engines in the order they were added.
func (s *Store) ListImageEngines(ctx context.Context) ([]ImageEngine, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+imageEngineCols+` FROM image_engines ORDER BY created_at, rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ImageEngine{}
	for rows.Next() {
		e, err := scanImageEngine(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) GetImageEngine(ctx context.Context, id string) (ImageEngine, error) {
	e, err := scanImageEngine(s.db.QueryRowContext(ctx, `SELECT `+imageEngineCols+` FROM image_engines WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ImageEngine{}, ErrNotFound
	}
	return e, err
}

// DefaultImageEngine returns the default engine, ErrNotFound when there is
// none.
func (s *Store) DefaultImageEngine(ctx context.Context) (ImageEngine, error) {
	e, err := scanImageEngine(s.db.QueryRowContext(ctx, `SELECT `+imageEngineCols+` FROM image_engines WHERE is_default=1`))
	if errors.Is(err, sql.ErrNoRows) {
		return ImageEngine{}, ErrNotFound
	}
	return e, err
}

// PutImageEngine inserts or replaces an engine's settings. It never changes
// which engine is the default (see SetDefaultImageEngine): e.IsDefault is
// ignored.
func (s *Store) PutImageEngine(ctx context.Context, e ImageEngine) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO image_engines (`+imageEngineCols+`) VALUES (?,?,?,?,?,?,?,0,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, kind=excluded.kind, provider=excluded.provider,
		model=excluded.model, base_url=excluded.base_url, command=excluded.command`,
		e.ID, e.Name, e.Kind, e.Provider, e.Model, e.BaseURL, e.Command, formatTime(time.Now()))
	return err
}

// SeedImageEngines inserts each engine whose ID is missing; it never
// overwrites one. A seeded engine becomes the default only when it asks to
// and no engine is the default yet.
func (s *Store) SeedImageEngines(ctx context.Context, engines []ImageEngine) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, e := range engines {
		var hasDefault bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM image_engines WHERE is_default=1)`).Scan(&hasDefault); err != nil {
			return err
		}
		// Distinct timestamps keep the seed order in listings.
		at := formatTime(time.Now().Add(time.Duration(i) * time.Microsecond))
		if _, err := tx.ExecContext(ctx, `INSERT INTO image_engines (`+imageEngineCols+`) VALUES (?,?,?,?,?,?,?,?,?)
			ON CONFLICT(id) DO NOTHING`,
			e.ID, e.Name, e.Kind, e.Provider, e.Model, e.BaseURL, e.Command, e.IsDefault && !hasDefault, at); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ReplaceImageEngineCommand sets engine id's command to to, only while it is
// still exactly from; a missing engine or an edited command is left alone.
func (s *Store) ReplaceImageEngineCommand(ctx context.Context, id, from, to string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE image_engines SET command=? WHERE id=? AND command=?`, to, id, from)
	return err
}

// ReplaceImageEngineName sets engine id's name to to, only while it is still
// exactly from; a missing engine or an edited name is left alone.
func (s *Store) ReplaceImageEngineName(ctx context.Context, id, from, to string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE image_engines SET name=? WHERE id=? AND name=?`, to, id, from)
	return err
}

// SetDefaultImageEngine makes id the only default engine.
func (s *Store) SetDefaultImageEngine(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM image_engines WHERE id=?)`, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	// Two statements: the unique index on the flag is checked per row.
	if _, err := tx.ExecContext(ctx, `UPDATE image_engines SET is_default=0 WHERE is_default=1`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE image_engines SET is_default=1 WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteImageEngine removes an engine; the default one is refused with
// ErrDefaultImageEngine.
func (s *Store) DeleteImageEngine(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM image_engines WHERE id=? AND is_default=0`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	if _, err := s.GetImageEngine(ctx, id); err != nil {
		return err
	}
	return ErrDefaultImageEngine
}

// AddImageLog records an image made.
func (s *Store) AddImageLog(ctx context.Context, l ImageLog) error {
	refs := l.Refs
	if refs == nil {
		refs = []string{}
	}
	b, err := json.Marshal(refs)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO image_log
		(id, production_id, task_id, engine_id, model, prompt, refs, size, seed, out, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		newID(), l.ProductionID, l.TaskID, l.EngineID, l.Model, l.Prompt, string(b), l.Size, l.Seed, l.Out, formatTime(time.Now()))
	return err
}

// ListImageLog returns a production's images, oldest first.
func (s *Store) ListImageLog(ctx context.Context, productionID string) ([]ImageLog, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, production_id, task_id, engine_id, model, prompt, refs, size, seed, out, created_at
		FROM image_log WHERE production_id=? ORDER BY created_at, rowid`, productionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ImageLog{}
	for rows.Next() {
		var l ImageLog
		var refs, created string
		if err := rows.Scan(&l.ID, &l.ProductionID, &l.TaskID, &l.EngineID, &l.Model, &l.Prompt, &refs, &l.Size, &l.Seed, &l.Out, &created); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(refs), &l.Refs); err != nil {
			return nil, err
		}
		if l.Refs == nil {
			l.Refs = []string{}
		}
		if l.CreatedAt, err = parseTime(created); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
