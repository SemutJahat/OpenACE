package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// SourceInfo describes the video an entry was learned from.
type SourceInfo struct{ Key, URL, Platform, Creator, Title string }

// Copywriting is a library entry describing a copywriting structure.
type Copywriting struct {
	ID, Name, Language                       string
	Source                                   SourceInfo
	Signature                                json.RawMessage
	SigKey, Format, Transcript, ProductionID string
	CreatedAt, UpdatedAt                     time.Time
}

// VisualStyle is a library entry describing a visual style.
type VisualStyle struct {
	ID, Name, Summary, Family, ArtStyle string
	Signature                           json.RawMessage
	SigKey, Style                       string
	Frames                              []string
	ProductionID                        string
	Sources                             []SourceInfo
	// ShotPattern marks a style saved from a reference breakdown: it may
	// share its family and art style with other styles.
	ShotPattern          bool
	CreatedAt, UpdatedAt time.Time
}

// Seen records that a source video was analysed. Result is "saved" or "same".
type Seen struct{ Kind, SourceKey, Result, EntryID, EntryName string }

// DuplicateStyleError means an entry with the same signature exists.
type DuplicateStyleError struct{ ID, Name string }

func (e *DuplicateStyleError) Error() string { return "same as " + e.Name }
func (e *DuplicateStyleError) Unwrap() error { return ErrConflict }

// SourceSeenError means the source video was analysed before.
type SourceSeenError struct {
	Key  string
	Seen Seen
}

func (e *SourceSeenError) Error() string { return "video already analyzed: " + e.Key }
func (e *SourceSeenError) Unwrap() error { return ErrConflict }

const (
	kindCopywriting = "copywriting"
	kindVisual      = "visual"
)

func sigOrEmpty(b json.RawMessage) string {
	if len(b) == 0 {
		return "{}"
	}
	return string(b)
}

func likeArg(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(q) + "%"
}

// checkSeen returns *SourceSeenError when key is already recorded for kind.
func checkSeen(ctx context.Context, q querier, kind, key string) error {
	seen, ok, err := lookupSeen(ctx, q, kind, key)
	if err != nil {
		return err
	}
	if ok {
		return &SourceSeenError{Key: key, Seen: seen}
	}
	return nil
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func lookupSeen(ctx context.Context, q querier, kind, key string) (Seen, bool, error) {
	var sn Seen
	err := q.QueryRowContext(ctx, `SELECT kind, source_key, result, entry_id FROM masterdata_seen WHERE kind=? AND source_key=?`, kind, key).
		Scan(&sn.Kind, &sn.SourceKey, &sn.Result, &sn.EntryID)
	if errors.Is(err, sql.ErrNoRows) {
		return Seen{}, false, nil
	}
	if err != nil {
		return Seen{}, false, err
	}
	var table string
	switch kind {
	case kindCopywriting:
		table = "copywritings"
	case kindVisual:
		table = "visual_styles"
	}
	if kind == kindVisual {
		// A visual source counts as seen only while it belongs to a style
		// with a shot pattern; an older analysis can be broken down again.
		var pattern int
		err := q.QueryRowContext(ctx, `SELECT name, shot_pattern FROM visual_styles WHERE id=?`, sn.EntryID).Scan(&sn.EntryName, &pattern)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && pattern == 0) {
			return Seen{}, false, nil
		}
		if err != nil {
			return Seen{}, false, err
		}
		return sn, true, nil
	}
	if table != "" && sn.EntryID != "" {
		err := q.QueryRowContext(ctx, `SELECT name FROM `+table+` WHERE id=?`, sn.EntryID).Scan(&sn.EntryName)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Seen{}, false, err
		}
	}
	return sn, true, nil
}

// duplicateSig returns *DuplicateStyleError when sigKey exists in table.
func duplicateSig(ctx context.Context, q querier, table, sigKey string) error {
	var id, name string
	err := q.QueryRowContext(ctx, `SELECT id, name FROM `+table+` WHERE sig_key=?`, sigKey).Scan(&id, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return &DuplicateStyleError{ID: id, Name: name}
}

func isUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// --- copywritings ---

const copywritingCols = `id, name, language, source_key, source_url, source_platform, source_creator, source_title, signature, sig_key, format, transcript, production_id, created_at, updated_at`

func scanCopywriting(r scanner) (Copywriting, error) {
	var c Copywriting
	var sig, created, updated string
	if err := r.Scan(&c.ID, &c.Name, &c.Language, &c.Source.Key, &c.Source.URL, &c.Source.Platform, &c.Source.Creator, &c.Source.Title,
		&sig, &c.SigKey, &c.Format, &c.Transcript, &c.ProductionID, &created, &updated); err != nil {
		return Copywriting{}, err
	}
	c.Signature = json.RawMessage(sig)
	var err error
	if c.CreatedAt, err = parseTime(created); err != nil {
		return Copywriting{}, err
	}
	if c.UpdatedAt, err = parseTime(updated); err != nil {
		return Copywriting{}, err
	}
	return c, nil
}

// CreateCopywriting stores c unless its signature or source video is known.
func (s *Store) CreateCopywriting(ctx context.Context, c Copywriting) (Copywriting, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Copywriting{}, err
	}
	defer tx.Rollback()
	if err := duplicateSig(ctx, tx, "copywritings", c.SigKey); err != nil {
		return Copywriting{}, err
	}
	if err := checkSeen(ctx, tx, kindCopywriting, c.Source.Key); err != nil {
		return Copywriting{}, err
	}
	c.ID = newID()
	c.CreatedAt = time.Now().UTC()
	c.UpdatedAt = c.CreatedAt
	c.Signature = json.RawMessage(sigOrEmpty(c.Signature))
	_, err = tx.ExecContext(ctx, `INSERT INTO copywritings (`+copywritingCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.Name, c.Language, c.Source.Key, c.Source.URL, c.Source.Platform, c.Source.Creator, c.Source.Title,
		string(c.Signature), c.SigKey, c.Format, c.Transcript, c.ProductionID, formatTime(c.CreatedAt), formatTime(c.UpdatedAt))
	if err != nil {
		return Copywriting{}, mapUnique(ctx, tx, err, "copywritings", kindCopywriting, c.SigKey, c.Source.Key)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO masterdata_seen (kind, source_key, result, entry_id, created_at) VALUES (?,?,?,?,?)`,
		kindCopywriting, c.Source.Key, "saved", c.ID, formatTime(c.CreatedAt)); err != nil {
		return Copywriting{}, mapUnique(ctx, tx, err, "copywritings", kindCopywriting, c.SigKey, c.Source.Key)
	}
	if err := tx.Commit(); err != nil {
		return Copywriting{}, err
	}
	return c, nil
}

// mapUnique turns a unique-constraint failure into the typed conflict error.
func mapUnique(ctx context.Context, q querier, err error, table, kind, sigKey, key string) error {
	if !isUnique(err) {
		return err
	}
	if derr := duplicateSig(ctx, q, table, sigKey); derr != nil {
		return derr
	}
	if serr := checkSeen(ctx, q, kind, key); serr != nil {
		return serr
	}
	return err
}

// ListCopywritings returns entries newest first, filtered by q when set.
func (s *Store) ListCopywritings(ctx context.Context, q string) ([]Copywriting, error) {
	query := `SELECT ` + copywritingCols + ` FROM copywritings`
	var args []any
	if q != "" {
		query += ` WHERE name LIKE ? ESCAPE '\' OR format LIKE ? ESCAPE '\' OR source_creator LIKE ? ESCAPE '\' OR source_title LIKE ? ESCAPE '\'`
		l := likeArg(q)
		args = []any{l, l, l, l}
	}
	query += ` ORDER BY created_at DESC, id DESC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Copywriting
	for rows.Next() {
		c, err := scanCopywriting(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) GetCopywriting(ctx context.Context, id string) (Copywriting, error) {
	c, err := scanCopywriting(s.db.QueryRowContext(ctx, `SELECT `+copywritingCols+` FROM copywritings WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Copywriting{}, ErrNotFound
	}
	return c, err
}

func (s *Store) UpdateCopywriting(ctx context.Context, id, name, format string) (Copywriting, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE copywritings SET name=?, format=?, updated_at=? WHERE id=?`, name, format, formatTime(time.Now()), id)
	if err != nil {
		return Copywriting{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Copywriting{}, ErrNotFound
	}
	return s.GetCopywriting(ctx, id)
}

// DeleteCopywriting removes the entry and frees every source it held.
func (s *Store) DeleteCopywriting(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM copywritings WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM masterdata_seen WHERE kind='copywriting' AND entry_id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// --- visual styles ---

const visualCols = `id, name, summary, family, art_style, signature, sig_key, style, frames, production_id, created_at, updated_at, shot_pattern`

func scanVisualStyle(r scanner) (VisualStyle, error) {
	var v VisualStyle
	var sig, frames, created, updated string
	var pattern int
	if err := r.Scan(&v.ID, &v.Name, &v.Summary, &v.Family, &v.ArtStyle, &sig, &v.SigKey, &v.Style, &frames, &v.ProductionID, &created, &updated, &pattern); err != nil {
		return VisualStyle{}, err
	}
	v.ShotPattern = pattern != 0
	v.Signature = json.RawMessage(sig)
	var err error
	if v.Frames, err = unmarshalList(frames); err != nil {
		return VisualStyle{}, err
	}
	if v.CreatedAt, err = parseTime(created); err != nil {
		return VisualStyle{}, err
	}
	if v.UpdatedAt, err = parseTime(updated); err != nil {
		return VisualStyle{}, err
	}
	return v, nil
}

type rowsQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func styleSources(ctx context.Context, q rowsQuerier, id string) ([]SourceInfo, error) {
	rows, err := q.QueryContext(ctx, `SELECT source_key, source_url, source_platform, source_creator, source_title FROM visual_style_sources WHERE style_id=? ORDER BY rowid`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SourceInfo{}
	for rows.Next() {
		var si SourceInfo
		if err := rows.Scan(&si.Key, &si.URL, &si.Platform, &si.Creator, &si.Title); err != nil {
			return nil, err
		}
		out = append(out, si)
	}
	return out, rows.Err()
}

// CreateVisualStyle stores v unless its signature or any source video is known.
func (s *Store) CreateVisualStyle(ctx context.Context, v VisualStyle) (VisualStyle, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return VisualStyle{}, err
	}
	defer tx.Rollback()
	v.ID = newID()
	if v.ShotPattern {
		// Styles with a shot pattern may share a look; the suffix keeps the
		// unique index for the unpatterned ones.
		v.SigKey += "|pattern:" + v.ID
	} else if err := duplicateSig(ctx, tx, "visual_styles", v.SigKey); err != nil {
		return VisualStyle{}, err
	}
	for _, src := range v.Sources {
		if err := checkSeen(ctx, tx, kindVisual, src.Key); err != nil {
			return VisualStyle{}, err
		}
		// Not seen, so any row left for this source is stale (an older
		// analysis without a shot pattern): this style takes the source over.
		if _, err := tx.ExecContext(ctx, `DELETE FROM masterdata_seen WHERE kind=? AND source_key=?`, kindVisual, src.Key); err != nil {
			return VisualStyle{}, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM visual_style_sources WHERE source_key=?`, src.Key); err != nil {
			return VisualStyle{}, err
		}
	}
	v.CreatedAt = time.Now().UTC()
	v.UpdatedAt = v.CreatedAt
	v.Signature = json.RawMessage(sigOrEmpty(v.Signature))
	frames, err := marshalList(v.Frames)
	if err != nil {
		return VisualStyle{}, err
	}
	if v.Frames == nil {
		v.Frames = []string{}
	}
	if v.Sources == nil {
		v.Sources = []SourceInfo{}
	}
	conflict := func(err error) error {
		if !isUnique(err) {
			return err
		}
		if derr := duplicateSig(ctx, tx, "visual_styles", v.SigKey); derr != nil {
			return derr
		}
		for _, src := range v.Sources {
			if serr := checkSeen(ctx, tx, kindVisual, src.Key); serr != nil {
				return serr
			}
		}
		return err
	}
	pattern := 0
	if v.ShotPattern {
		pattern = 1
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO visual_styles (`+visualCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		v.ID, v.Name, v.Summary, v.Family, v.ArtStyle, string(v.Signature), v.SigKey, v.Style, frames, v.ProductionID,
		formatTime(v.CreatedAt), formatTime(v.UpdatedAt), pattern); err != nil {
		return VisualStyle{}, conflict(err)
	}
	for _, src := range v.Sources {
		if _, err := tx.ExecContext(ctx, `INSERT INTO visual_style_sources (style_id, source_key, source_url, source_platform, source_creator, source_title) VALUES (?,?,?,?,?,?)`,
			v.ID, src.Key, src.URL, src.Platform, src.Creator, src.Title); err != nil {
			return VisualStyle{}, conflict(err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO masterdata_seen (kind, source_key, result, entry_id, created_at) VALUES (?,?,?,?,?)`,
			kindVisual, src.Key, "saved", v.ID, formatTime(v.CreatedAt)); err != nil {
			return VisualStyle{}, conflict(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return VisualStyle{}, err
	}
	return v, nil
}

// ListVisualStyles returns styles newest first. An empty family means all.
func (s *Store) ListVisualStyles(ctx context.Context, q, family string) ([]VisualStyle, error) {
	query := `SELECT ` + visualCols + ` FROM visual_styles`
	var conds []string
	var args []any
	if family != "" {
		conds = append(conds, `family=?`)
		args = append(args, family)
	}
	if q != "" {
		conds = append(conds, `(name LIKE ? ESCAPE '\' OR summary LIKE ? ESCAPE '\' OR art_style LIKE ? ESCAPE '\' OR style LIKE ? ESCAPE '\')`)
		l := likeArg(q)
		args = append(args, l, l, l, l)
	}
	if len(conds) > 0 {
		query += ` WHERE ` + strings.Join(conds, ` AND `)
	}
	query += ` ORDER BY created_at DESC, id DESC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	var out []VisualStyle
	for rows.Next() {
		v, err := scanVisualStyle(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for i := range out {
		if out[i].Sources, err = styleSources(ctx, s.db, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// HasVisualStyleForProduction reports whether a visual style was already
// saved by the given production.
func (s *Store) HasVisualStyleForProduction(ctx context.Context, productionID string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM visual_styles WHERE production_id=?`, productionID).Scan(&n)
	return n > 0, err
}

func (s *Store) GetVisualStyle(ctx context.Context, id string) (VisualStyle, error) {
	v, err := scanVisualStyle(s.db.QueryRowContext(ctx, `SELECT `+visualCols+` FROM visual_styles WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return VisualStyle{}, ErrNotFound
	}
	if err != nil {
		return VisualStyle{}, err
	}
	v.Sources, err = styleSources(ctx, s.db, id)
	return v, err
}

func (s *Store) UpdateVisualStyle(ctx context.Context, id, name, summary, style string) (VisualStyle, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE visual_styles SET name=?, summary=?, style=?, updated_at=? WHERE id=?`, name, summary, style, formatTime(time.Now()), id)
	if err != nil {
		return VisualStyle{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return VisualStyle{}, ErrNotFound
	}
	return s.GetVisualStyle(ctx, id)
}

// DeleteVisualStyle removes the style and frees every source it held.
func (s *Store) DeleteVisualStyle(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM visual_styles WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM visual_style_sources WHERE style_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM masterdata_seen WHERE kind='visual' AND entry_id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// --- seen and job sources ---

// RecordSeen notes that keys were analysed for kind; known keys are kept.
func (s *Store) RecordSeen(ctx context.Context, kind string, keys []string, result, entryID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := formatTime(time.Now())
	for _, k := range keys {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO masterdata_seen (kind, source_key, result, entry_id, created_at) VALUES (?,?,?,?,?)`,
			kind, k, result, entryID, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// LookupSeen reports whether key was analysed for kind, with the entry name.
func (s *Store) LookupSeen(ctx context.Context, kind, key string) (Seen, bool, error) {
	return lookupSeen(ctx, s.db, kind, key)
}

// AddJobSources records the videos an analysis job works on.
func (s *Store) AddJobSources(ctx context.Context, productionID, kind string, keys []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, k := range keys {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO masterdata_job_sources (production_id, kind, source_key) VALUES (?,?,?)`,
			productionID, kind, k); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RunningJobKeys returns the source keys of kind whose job still has a task
// that is neither done nor failed.
func (s *Store) RunningJobKeys(ctx context.Context, kind string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT j.source_key FROM masterdata_job_sources j
		WHERE j.kind=? AND EXISTS (SELECT 1 FROM tasks t WHERE t.production_id=j.production_id AND t.status NOT IN ('done','failed'))`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out[k] = true
	}
	return out, rows.Err()
}
