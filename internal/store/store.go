// Package store persists agent profiles and session records in SQLite.
package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("store: not found")

// ErrConflict is the root of errors for rows that clash with existing ones.
var ErrConflict = errors.New("conflict")

// migrations are applied in order; the applied count is kept in PRAGMA user_version.
var migrations = []string{
	`CREATE TABLE profiles (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		agent_id TEXT NOT NULL,
		model TEXT NOT NULL DEFAULT '',
		effort TEXT NOT NULL DEFAULT '',
		extra_args TEXT NOT NULL DEFAULT '[]',
		created_at TEXT NOT NULL
	);
	CREATE TABLE sessions (
		id TEXT PRIMARY KEY,
		profile_id TEXT NOT NULL DEFAULT '',
		agent_id TEXT NOT NULL,
		dir TEXT NOT NULL DEFAULT '',
		state TEXT NOT NULL,
		exit_code INTEGER,
		created_at TEXT NOT NULL,
		ended_at TEXT
	);`,
	`CREATE TABLE productions (
		id TEXT PRIMARY KEY,
		title TEXT NOT NULL,
		brief TEXT NOT NULL DEFAULT '',
		template_id TEXT NOT NULL DEFAULT '',
		language TEXT NOT NULL DEFAULT '',
		dir TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL,
		platforms TEXT NOT NULL DEFAULT '[]',
		roles TEXT NOT NULL DEFAULT '{}',
		created_at TEXT NOT NULL
	);
	CREATE TABLE tasks (
		id TEXT PRIMARY KEY,
		production_id TEXT NOT NULL,
		stage_id TEXT NOT NULL DEFAULT '',
		role_id TEXT NOT NULL DEFAULT '',
		profile_id TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL,
		session_id TEXT NOT NULL DEFAULT '',
		outcome TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '',
		question TEXT NOT NULL DEFAULT '',
		depends_on TEXT NOT NULL DEFAULT '[]',
		attempt INTEGER NOT NULL DEFAULT 0,
		started_at TEXT,
		ended_at TEXT,
		created_at TEXT NOT NULL
	);
	CREATE INDEX tasks_production ON tasks (production_id, created_at, id);
	CREATE INDEX tasks_status ON tasks (status);
	CREATE TABLE task_events (
		id TEXT PRIMARY KEY,
		task_id TEXT NOT NULL,
		kind TEXT NOT NULL,
		text TEXT NOT NULL DEFAULT '',
		at TEXT NOT NULL
	);
	CREATE INDEX task_events_task ON task_events (task_id, at, id);
	CREATE TABLE artifacts (
		id TEXT PRIMARY KEY,
		production_id TEXT NOT NULL,
		task_id TEXT NOT NULL DEFAULT '',
		path TEXT NOT NULL,
		kind TEXT NOT NULL DEFAULT '',
		origin TEXT NOT NULL DEFAULT '',
		version INTEGER NOT NULL,
		created_at TEXT NOT NULL,
		UNIQUE (production_id, path, version)
	);`,
	`CREATE TABLE credentials (
		provider TEXT PRIMARY KEY,
		value BLOB NOT NULL,
		updated_at TEXT NOT NULL
	);
	CREATE TABLE settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);`,
	`CREATE TABLE roles (
		id TEXT PRIMARY KEY,
		data TEXT NOT NULL
	);
	CREATE TABLE teams (
		id TEXT PRIMARY KEY,
		data TEXT NOT NULL
	);
	ALTER TABLE productions ADD COLUMN image_engine TEXT NOT NULL DEFAULT '';`,
	`CREATE TABLE assets (
		id TEXT PRIMARY KEY,
		kind TEXT NOT NULL,
		name TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL,
		origin TEXT NOT NULL,
		source_production_id TEXT NOT NULL DEFAULT '',
		source_url TEXT NOT NULL DEFAULT '',
		tags TEXT NOT NULL DEFAULT '[]',
		version INTEGER NOT NULL,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);
	CREATE INDEX assets_source ON assets (source_production_id);
	CREATE TABLE asset_versions (
		asset_id TEXT NOT NULL,
		version INTEGER NOT NULL,
		files TEXT NOT NULL DEFAULT '[]',
		meta TEXT NOT NULL DEFAULT '{}',
		created_at TEXT NOT NULL,
		PRIMARY KEY (asset_id, version)
	);
	CREATE TABLE production_assets (
		production_id TEXT NOT NULL,
		asset_id TEXT NOT NULL,
		version INTEGER NOT NULL,
		PRIMARY KEY (production_id, asset_id)
	);`,
	`CREATE TABLE image_engines (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		kind TEXT NOT NULL,
		provider TEXT NOT NULL DEFAULT '',
		model TEXT NOT NULL DEFAULT '',
		base_url TEXT NOT NULL DEFAULT '',
		command TEXT NOT NULL DEFAULT '',
		is_default INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL
	);
	CREATE UNIQUE INDEX image_engines_one_default ON image_engines (is_default) WHERE is_default = 1;
	CREATE TABLE image_log (
		id TEXT PRIMARY KEY,
		production_id TEXT NOT NULL,
		task_id TEXT NOT NULL DEFAULT '',
		engine_id TEXT NOT NULL,
		model TEXT NOT NULL DEFAULT '',
		prompt TEXT NOT NULL,
		refs TEXT NOT NULL DEFAULT '[]',
		size TEXT NOT NULL DEFAULT '',
		seed TEXT NOT NULL DEFAULT '',
		out TEXT NOT NULL,
		created_at TEXT NOT NULL
	);
	CREATE INDEX image_log_production ON image_log (production_id, created_at, id);`,
	`ALTER TABLE artifacts ADD COLUMN source_url TEXT NOT NULL DEFAULT '';
	ALTER TABLE artifacts ADD COLUMN source_creator TEXT NOT NULL DEFAULT '';
	ALTER TABLE artifacts ADD COLUMN source_fetched_at TEXT NOT NULL DEFAULT '';
	ALTER TABLE productions ADD COLUMN source_urls TEXT NOT NULL DEFAULT '[]';
	ALTER TABLE productions ADD COLUMN source_videos TEXT NOT NULL DEFAULT '[]';`,
	`ALTER TABLE tasks ADD COLUMN retry_note TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN review_rounds INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE tasks ADD COLUMN awaiting_approval INTEGER NOT NULL DEFAULT 0;
	CREATE TABLE directors (
		production_id TEXT PRIMARY KEY,
		session_id TEXT NOT NULL DEFAULT '',
		profile_id TEXT NOT NULL,
		started_at TEXT NOT NULL,
		ended INTEGER NOT NULL DEFAULT 0
	);
	CREATE TABLE chat_messages (
		id TEXT PRIMARY KEY,
		production_id TEXT NOT NULL,
		author TEXT NOT NULL,
		text TEXT NOT NULL,
		at TEXT NOT NULL
	);
	CREATE INDEX chat_messages_production ON chat_messages(production_id, at);`,
	`CREATE TABLE youtube_uploads (
		id TEXT PRIMARY KEY,
		production_id TEXT NOT NULL,
		privacy TEXT NOT NULL,
		status TEXT NOT NULL,
		video_id TEXT NOT NULL DEFAULT '',
		error TEXT NOT NULL DEFAULT '',
		bytes_sent INTEGER NOT NULL DEFAULT 0,
		bytes_total INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);
	CREATE INDEX youtube_uploads_production ON youtube_uploads(production_id, created_at);`,
	`ALTER TABLE productions ADD COLUMN kind TEXT NOT NULL DEFAULT 'content';
CREATE TABLE copywritings (id TEXT PRIMARY KEY, name TEXT NOT NULL, language TEXT NOT NULL DEFAULT '',
	source_key TEXT NOT NULL UNIQUE, source_url TEXT NOT NULL DEFAULT '', source_platform TEXT NOT NULL DEFAULT '',
	source_creator TEXT NOT NULL DEFAULT '', source_title TEXT NOT NULL DEFAULT '',
	signature TEXT NOT NULL DEFAULT '{}', sig_key TEXT NOT NULL, format TEXT NOT NULL DEFAULT '',
	transcript TEXT NOT NULL DEFAULT '', production_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE UNIQUE INDEX copywritings_sig ON copywritings(sig_key);
CREATE TABLE visual_styles (id TEXT PRIMARY KEY, name TEXT NOT NULL, summary TEXT NOT NULL DEFAULT '',
	family TEXT NOT NULL, art_style TEXT NOT NULL, signature TEXT NOT NULL DEFAULT '{}', sig_key TEXT NOT NULL,
	style TEXT NOT NULL DEFAULT '', frames TEXT NOT NULL DEFAULT '[]', production_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE UNIQUE INDEX visual_styles_sig ON visual_styles(sig_key);
CREATE TABLE visual_style_sources (style_id TEXT NOT NULL, source_key TEXT NOT NULL UNIQUE,
	source_url TEXT NOT NULL DEFAULT '', source_platform TEXT NOT NULL DEFAULT '',
	source_creator TEXT NOT NULL DEFAULT '', source_title TEXT NOT NULL DEFAULT '');
CREATE TABLE masterdata_seen (kind TEXT NOT NULL, source_key TEXT NOT NULL, result TEXT NOT NULL,
	entry_id TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, PRIMARY KEY (kind, source_key));
CREATE TABLE masterdata_job_sources (production_id TEXT NOT NULL, kind TEXT NOT NULL, source_key TEXT NOT NULL,
	PRIMARY KEY (production_id, source_key));
CREATE TABLE personas (id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
	identity TEXT NOT NULL DEFAULT '{}', logo TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);`,
	`CREATE TABLE content_plans (id TEXT PRIMARY KEY, persona_id TEXT NOT NULL, copywriting_id TEXT NOT NULL DEFAULT '',
	visual_style_id TEXT NOT NULL DEFAULT '', start_date TEXT NOT NULL, days INTEGER NOT NULL, per_day INTEGER NOT NULL,
	generate_mode TEXT NOT NULL DEFAULT 'now', generate_days_before INTEGER NOT NULL DEFAULT 0,
	direction TEXT NOT NULL DEFAULT '', production_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE INDEX content_plans_production ON content_plans(production_id);
CREATE TABLE plan_items (id TEXT PRIMARY KEY, plan_id TEXT NOT NULL, date TEXT NOT NULL, slot INTEGER NOT NULL,
	title TEXT NOT NULL, goal TEXT NOT NULL, copywriting_id TEXT NOT NULL DEFAULT '',
	visual_style_id TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'direncanakan',
	production_id TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE INDEX plan_items_plan ON plan_items(plan_id);
CREATE INDEX plan_items_date ON plan_items(date);`,
	`ALTER TABLE productions ADD COLUMN persona_id TEXT NOT NULL DEFAULT '';
ALTER TABLE productions ADD COLUMN copywriting_id TEXT NOT NULL DEFAULT '';
ALTER TABLE productions ADD COLUMN visual_style_id TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE tasks ADD COLUMN pending_review TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE content_plans ADD COLUMN auto_enabled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE content_plans ADD COLUMN roles TEXT NOT NULL DEFAULT '{}';
ALTER TABLE plan_items ADD COLUMN schedule_error TEXT NOT NULL DEFAULT '';`,
	// A visual style made by a reference breakdown holds a Shot pattern.
	`ALTER TABLE visual_styles ADD COLUMN shot_pattern INTEGER NOT NULL DEFAULT 0;`,
	// ElevenLabs is gone: Gemini speaks and transcribes.
	`DELETE FROM credentials WHERE provider = 'elevenlabs';
DELETE FROM settings WHERE key = 'tts.model';
UPDATE settings SET value = '' WHERE key = 'stt.model' AND value LIKE 'scribe%';`,
	// Several labelled keys per provider; the single keys become "Default".
	`CREATE TABLE credential_accounts (id TEXT PRIMARY KEY, provider TEXT NOT NULL, label TEXT NOT NULL,
	value BLOB NOT NULL, position INTEGER NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE INDEX credential_accounts_provider ON credential_accounts(provider, position);
INSERT INTO credential_accounts (id, provider, label, value, position, created_at, updated_at)
	SELECT lower(hex(randomblob(8))), provider, 'Default', value, 0, updated_at, updated_at
	FROM credentials WHERE provider IN ('gemini', 'openai');
DELETE FROM credentials WHERE provider IN ('gemini', 'openai');`,
	// Labels and order for the Google accounts of the Gemini bridge.
	`CREATE TABLE bridge_accounts (id TEXT PRIMARY KEY, label TEXT NOT NULL, position INTEGER NOT NULL);`,
	// A task can wait until a time (for Google quota) before it runs.
	`ALTER TABLE tasks ADD COLUMN wait_until TEXT;`,
	// A bridge account can be turned off without removing its sign-in.
	`ALTER TABLE bridge_accounts ADD COLUMN enabled INTEGER NOT NULL DEFAULT 1;`,
	`CREATE TABLE social_accounts (id TEXT PRIMARY KEY, platform TEXT NOT NULL, name TEXT NOT NULL, handle TEXT NOT NULL DEFAULT '', url TEXT NOT NULL DEFAULT '', persona_id TEXT NOT NULL DEFAULT '', external_id TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE INDEX social_accounts_persona ON social_accounts(persona_id);
ALTER TABLE youtube_uploads ADD COLUMN account_id TEXT NOT NULL DEFAULT '';`,
}

type Store struct {
	db *sql.DB
}

// Open opens (creating if needed) the database at path and runs migrations.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, q := range []string{`PRAGMA journal_mode=WAL`, `PRAGMA busy_timeout=5000`} {
		if _, err := db.Exec(q); err != nil {
			db.Close()
			return nil, fmt.Errorf("store: %s: %w", q, err)
		}
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	var v int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("store: migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version=%d`, i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func newID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// timeLayout is fixed-width so stored timestamps sort chronologically as text
// (RFC3339Nano drops trailing zeros). It still parses with RFC3339Nano.
const timeLayout = "2006-01-02T15:04:05.000000000Z"

func formatTime(t time.Time) string { return t.UTC().Format(timeLayout) }

func parseTime(s string) (time.Time, error) { return time.Parse(time.RFC3339Nano, s) }
