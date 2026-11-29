package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ErrUploadActive is returned when a production already has a queued or uploading YouTube upload.
var ErrUploadActive = errors.New("a YouTube upload is already running")

// YouTubeUpload is one attempt to upload a production's video to YouTube.
// Status: queued, uploading, done or failed.
type YouTubeUpload struct {
	ID, ProductionID, Privacy, Status, VideoID, Error string
	AccountID                                         string
	BytesSent, BytesTotal                             int64
	CreatedAt, UpdatedAt                              time.Time
}

const youtubeCols = `id, production_id, privacy, status, video_id, error, bytes_sent, bytes_total, account_id, created_at, updated_at`

func scanYouTubeUpload(r scanner) (YouTubeUpload, error) {
	var u YouTubeUpload
	var created, updated string
	if err := r.Scan(&u.ID, &u.ProductionID, &u.Privacy, &u.Status, &u.VideoID, &u.Error,
		&u.BytesSent, &u.BytesTotal, &u.AccountID, &created, &updated); err != nil {
		return YouTubeUpload{}, err
	}
	var err error
	if u.CreatedAt, err = parseTime(created); err != nil {
		return YouTubeUpload{}, err
	}
	u.UpdatedAt, err = parseTime(updated)
	return u, err
}

// CreateYouTubeUpload stores u as a queued upload, filling ID and timestamps.
// It returns ErrUploadActive when the production already has an active upload.
func (s *Store) CreateYouTubeUpload(ctx context.Context, u YouTubeUpload) (YouTubeUpload, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return YouTubeUpload{}, err
	}
	defer tx.Rollback()
	var active int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM youtube_uploads WHERE production_id=? AND status IN ('queued','uploading')`,
		u.ProductionID).Scan(&active); err != nil {
		return YouTubeUpload{}, err
	}
	if active > 0 {
		return YouTubeUpload{}, ErrUploadActive
	}
	now := time.Now().UTC()
	u.ID, u.Status, u.CreatedAt, u.UpdatedAt = newID(), "queued", now, now
	if _, err := tx.ExecContext(ctx, `INSERT INTO youtube_uploads (`+youtubeCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		u.ID, u.ProductionID, u.Privacy, u.Status, u.VideoID, u.Error, u.BytesSent, u.BytesTotal, u.AccountID,
		formatTime(now), formatTime(now)); err != nil {
		return YouTubeUpload{}, err
	}
	if err := tx.Commit(); err != nil {
		return YouTubeUpload{}, err
	}
	return u, nil
}

// UpdateYouTubeUpload applies fn to the stored upload in one transaction and sets UpdatedAt.
func (s *Store) UpdateYouTubeUpload(ctx context.Context, id string, fn func(*YouTubeUpload)) (YouTubeUpload, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return YouTubeUpload{}, err
	}
	defer tx.Rollback()
	u, err := scanYouTubeUpload(tx.QueryRowContext(ctx, `SELECT `+youtubeCols+` FROM youtube_uploads WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return YouTubeUpload{}, ErrNotFound
	}
	if err != nil {
		return YouTubeUpload{}, err
	}
	fn(&u)
	u.ID = id
	u.UpdatedAt = time.Now().UTC()
	if _, err := tx.ExecContext(ctx,
		`UPDATE youtube_uploads SET production_id=?, privacy=?, status=?, video_id=?, error=?, bytes_sent=?, bytes_total=?, account_id=?, updated_at=? WHERE id=?`,
		u.ProductionID, u.Privacy, u.Status, u.VideoID, u.Error, u.BytesSent, u.BytesTotal, u.AccountID, formatTime(u.UpdatedAt), id); err != nil {
		return YouTubeUpload{}, err
	}
	if err := tx.Commit(); err != nil {
		return YouTubeUpload{}, err
	}
	return u, nil
}

// GetYouTubeUpload returns one upload, or ErrNotFound.
func (s *Store) GetYouTubeUpload(ctx context.Context, id string) (YouTubeUpload, error) {
	u, err := scanYouTubeUpload(s.db.QueryRowContext(ctx, `SELECT `+youtubeCols+` FROM youtube_uploads WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return YouTubeUpload{}, ErrNotFound
	}
	return u, err
}

// ListYouTubeUploads returns a production's uploads, newest first.
func (s *Store) ListYouTubeUploads(ctx context.Context, productionID string) ([]YouTubeUpload, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+youtubeCols+` FROM youtube_uploads WHERE production_id=? ORDER BY created_at DESC, rowid DESC`, productionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []YouTubeUpload{}
	for rows.Next() {
		u, err := scanYouTubeUpload(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// FailInterruptedUploads marks every queued or uploading upload as failed with msg
// and returns how many changed. Called at server start.
func (s *Store) FailInterruptedUploads(ctx context.Context, msg string) (int, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE youtube_uploads SET status='failed', error=?, updated_at=? WHERE status IN ('queued','uploading')`,
		msg, formatTime(time.Now()))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}
