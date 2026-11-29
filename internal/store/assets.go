package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

// Asset is one entry of the asset library. Version is the latest one.
type Asset struct {
	ID, Kind, Name, Description, Status, Origin, SourceProductionID, SourceURL string
	Tags                                                                       []string
	Version                                                                    int
	CreatedAt, UpdatedAt                                                       time.Time
}

// AssetVersion is one immutable version of an asset. Files are relative to
// the version's folder.
type AssetVersion struct {
	AssetID   string
	Version   int
	Files     []string
	Meta      map[string]string
	CreatedAt time.Time
}

// AssetFilter narrows ListAssets. Query matches name, description and tags,
// case-insensitively. An empty Status leaves out archived assets.
type AssetFilter struct {
	Kind, Status, Tag, Query string
	// SourceProduction keeps only assets saved from that production.
	SourceProduction string
}

// ProductionAsset is a version of an asset locked for a production.
type ProductionAsset struct {
	ProductionID, AssetID string
	Version               int
}

// AssetUse is a production that locked an asset.
type AssetUse struct {
	ProductionID, Title string
	Version             int
}

// ErrAssetStale is returned when an asset changed between reading it and
// writing its next version.
var ErrAssetStale = errors.New("store: asset changed")

// NewID returns a fresh random ID, for callers that need an ID before the
// row exists (a folder written first).
func NewID() string { return newID() }

const assetCols = `id, kind, name, description, status, origin, source_production_id, source_url, tags, version, created_at, updated_at`

func scanAsset(r scanner) (Asset, error) {
	var a Asset
	var tags, created, updated string
	if err := r.Scan(&a.ID, &a.Kind, &a.Name, &a.Description, &a.Status, &a.Origin, &a.SourceProductionID, &a.SourceURL, &tags, &a.Version, &created, &updated); err != nil {
		return Asset{}, err
	}
	if err := json.Unmarshal([]byte(tags), &a.Tags); err != nil {
		return Asset{}, err
	}
	var err error
	if a.CreatedAt, err = parseTime(created); err != nil {
		return Asset{}, err
	}
	if a.UpdatedAt, err = parseTime(updated); err != nil {
		return Asset{}, err
	}
	return a, nil
}

// CreateAsset stores a as version 1 with files. A zero ID is filled in.
func (s *Store) CreateAsset(ctx context.Context, a Asset, files []string, meta map[string]string) (Asset, error) {
	if a.ID == "" {
		a.ID = newID()
	}
	now := time.Now().UTC()
	a.CreatedAt, a.UpdatedAt, a.Version = now, now, 1
	if a.Tags == nil {
		a.Tags = []string{}
	}
	tags, _ := json.Marshal(a.Tags)
	fj, mj, err := encodeVersion(files, meta)
	if err != nil {
		return Asset{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Asset{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO assets (`+assetCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		a.ID, a.Kind, a.Name, a.Description, a.Status, a.Origin, a.SourceProductionID, a.SourceURL, string(tags), a.Version, formatTime(now), formatTime(now)); err != nil {
		return Asset{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO asset_versions (asset_id, version, files, meta, created_at) VALUES (?,?,?,?,?)`,
		a.ID, 1, fj, mj, formatTime(now)); err != nil {
		return Asset{}, err
	}
	return a, tx.Commit()
}

func encodeVersion(files []string, meta map[string]string) (string, string, error) {
	if files == nil {
		files = []string{}
	}
	if meta == nil {
		meta = map[string]string{}
	}
	fj, err := json.Marshal(files)
	if err != nil {
		return "", "", err
	}
	mj, err := json.Marshal(meta)
	if err != nil {
		return "", "", err
	}
	return string(fj), string(mj), nil
}

// GetAsset returns asset id, or ErrNotFound.
func (s *Store) GetAsset(ctx context.Context, id string) (Asset, error) {
	a, err := scanAsset(s.db.QueryRowContext(ctx, `SELECT `+assetCols+` FROM assets WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Asset{}, ErrNotFound
	}
	return a, err
}

// ListAssets returns the assets matching f, most recently updated first.
func (s *Store) ListAssets(ctx context.Context, f AssetFilter) ([]Asset, error) {
	q := `SELECT ` + assetCols + ` FROM assets WHERE 1=1`
	var args []any
	if f.Kind != "" {
		q += ` AND kind=?`
		args = append(args, f.Kind)
	}
	if f.Status != "" {
		q += ` AND status=?`
		args = append(args, f.Status)
	} else {
		q += ` AND status<>'archived'`
	}
	if f.SourceProduction != "" {
		q += ` AND source_production_id=?`
		args = append(args, f.SourceProduction)
	}
	q += ` ORDER BY updated_at DESC, id`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	needle := strings.ToLower(strings.TrimSpace(f.Query))
	tag := strings.ToLower(strings.TrimSpace(f.Tag))
	out := []Asset{}
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, err
		}
		if tag != "" && !slices.ContainsFunc(a.Tags, func(t string) bool { return strings.ToLower(t) == tag }) {
			continue
		}
		if needle != "" && !matchesAsset(a, needle) {
			continue
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func matchesAsset(a Asset, needle string) bool {
	if strings.Contains(strings.ToLower(a.Name), needle) || strings.Contains(strings.ToLower(a.Description), needle) {
		return true
	}
	return slices.ContainsFunc(a.Tags, func(t string) bool { return strings.Contains(strings.ToLower(t), needle) })
}

// UpdateAssetMeta makes a new version of asset id: its kind, name,
// description and tags become those of m, and the version carries files and
// meta. want is the version the caller read; if the asset moved on, it
// returns ErrAssetStale.
func (s *Store) UpdateAssetMeta(ctx context.Context, id string, want int, m Asset, files []string, meta map[string]string) (Asset, error) {
	if m.Tags == nil {
		m.Tags = []string{}
	}
	tags, _ := json.Marshal(m.Tags)
	fj, mj, err := encodeVersion(files, meta)
	if err != nil {
		return Asset{}, err
	}
	now := time.Now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Asset{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE assets SET kind=?, name=?, description=?, tags=?, version=version+1, updated_at=? WHERE id=? AND version=?`,
		m.Kind, m.Name, m.Description, string(tags), formatTime(now), id, want)
	if err != nil {
		return Asset{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.getAssetTx(ctx, tx, id); err != nil {
			return Asset{}, err
		}
		return Asset{}, ErrAssetStale
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO asset_versions (asset_id, version, files, meta, created_at) VALUES (?,?,?,?,?)`,
		id, want+1, fj, mj, formatTime(now)); err != nil {
		return Asset{}, err
	}
	a, err := scanAsset(tx.QueryRowContext(ctx, `SELECT `+assetCols+` FROM assets WHERE id=?`, id))
	if err != nil {
		return Asset{}, err
	}
	return a, tx.Commit()
}

// getAssetTx reads an asset inside tx.
func (s *Store) getAssetTx(ctx context.Context, tx *sql.Tx, id string) (Asset, error) {
	a, err := scanAsset(tx.QueryRowContext(ctx, `SELECT `+assetCols+` FROM assets WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Asset{}, ErrNotFound
	}
	return a, err
}

// AddAssetVersion makes a new version of asset id with files and meta,
// keeping its name, description and tags.
func (s *Store) AddAssetVersion(ctx context.Context, id string, want int, files []string, meta map[string]string) (Asset, error) {
	a, err := s.GetAsset(ctx, id)
	if err != nil {
		return Asset{}, err
	}
	return s.UpdateAssetMeta(ctx, id, want, a, files, meta)
}

func scanVersion(r scanner) (AssetVersion, error) {
	var v AssetVersion
	var files, meta, created string
	if err := r.Scan(&v.AssetID, &v.Version, &files, &meta, &created); err != nil {
		return AssetVersion{}, err
	}
	if err := json.Unmarshal([]byte(files), &v.Files); err != nil {
		return AssetVersion{}, err
	}
	if err := json.Unmarshal([]byte(meta), &v.Meta); err != nil {
		return AssetVersion{}, err
	}
	var err error
	v.CreatedAt, err = parseTime(created)
	return v, err
}

// GetAssetVersion returns one version of an asset, or ErrNotFound.
func (s *Store) GetAssetVersion(ctx context.Context, id string, version int) (AssetVersion, error) {
	v, err := scanVersion(s.db.QueryRowContext(ctx,
		`SELECT asset_id, version, files, meta, created_at FROM asset_versions WHERE asset_id=? AND version=?`, id, version))
	if errors.Is(err, sql.ErrNoRows) {
		return AssetVersion{}, ErrNotFound
	}
	return v, err
}

// ListAssetVersions returns every version of an asset, oldest first.
func (s *Store) ListAssetVersions(ctx context.Context, id string) ([]AssetVersion, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT asset_id, version, files, meta, created_at FROM asset_versions WHERE asset_id=? ORDER BY version`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AssetVersion{}
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SetAssetStatus sets an asset's status (draft, active or archived).
func (s *Store) SetAssetStatus(ctx context.Context, id, status string) error {
	switch status {
	case "draft", "active", "archived":
	default:
		return errors.New("store: unknown asset status: " + status)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE assets SET status=?, updated_at=? WHERE id=?`, status, formatTime(time.Now()), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteDraftsOf removes the draft assets that production productionID
// saved, with their versions and locks, and returns their IDs.
func (s *Store) DeleteDraftsOf(ctx context.Context, productionID string) ([]string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id FROM assets WHERE status='draft' AND source_production_id=?`, productionID)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, err := deleteAssetRows(ctx, tx, id); err != nil {
			return nil, err
		}
	}
	return ids, tx.Commit()
}

// deleteAssetRows removes asset id's versions, locks and row, and reports
// whether the asset row existed.
func deleteAssetRows(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	for _, q := range []string{`DELETE FROM asset_versions WHERE asset_id=?`, `DELETE FROM production_assets WHERE asset_id=?`} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return false, err
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM assets WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// DeleteAsset removes an asset with its versions and production locks, or
// returns ErrNotFound when there is no such asset.
func (s *Store) DeleteAsset(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	found, err := deleteAssetRows(ctx, tx, id)
	if err != nil {
		return err
	}
	if !found {
		return ErrNotFound
	}
	return tx.Commit()
}

// LockProductionAsset records that production productionID uses version of
// assetID, replacing an earlier lock of the same asset.
func (s *Store) LockProductionAsset(ctx context.Context, productionID, assetID string, version int) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO production_assets (production_id, asset_id, version) VALUES (?,?,?)
		 ON CONFLICT(production_id, asset_id) DO UPDATE SET version=excluded.version`, productionID, assetID, version)
	return err
}

// DeleteProductionAssets removes every asset lock of production productionID.
func (s *Store) DeleteProductionAssets(ctx context.Context, productionID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM production_assets WHERE production_id=?`, productionID)
	return err
}

// ListProductionAssets returns the assets production productionID locked.
func (s *Store) ListProductionAssets(ctx context.Context, productionID string) ([]ProductionAsset, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT production_id, asset_id, version FROM production_assets WHERE production_id=? ORDER BY asset_id`, productionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProductionAsset{}
	for rows.Next() {
		var p ProductionAsset
		if err := rows.Scan(&p.ProductionID, &p.AssetID, &p.Version); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListAssetUses returns the productions that locked asset assetID.
func (s *Store) ListAssetUses(ctx context.Context, assetID string) ([]AssetUse, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT pa.production_id, COALESCE(p.title,''), pa.version FROM production_assets pa
		 LEFT JOIN productions p ON p.id=pa.production_id WHERE pa.asset_id=? ORDER BY p.created_at, pa.production_id`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AssetUse{}
	for rows.Next() {
		var u AssetUse
		if err := rows.Scan(&u.ProductionID, &u.Title, &u.Version); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// ActivateDraftsOf turns the draft assets that production productionID saved
// into active ones and returns their IDs.
func (s *Store) ActivateDraftsOf(ctx context.Context, productionID string) ([]string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id FROM assets WHERE status='draft' AND source_production_id=? ORDER BY id`, productionID)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	now := formatTime(time.Now())
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE assets SET status='active', updated_at=? WHERE id=?`, now, id); err != nil {
			return nil, err
		}
	}
	return ids, tx.Commit()
}
