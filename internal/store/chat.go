package store

import (
	"context"
	"errors"
	"time"
)

// ChatMessage is one line of a production's chat. Author: owner, director or system.
type ChatMessage struct {
	ID, ProductionID, Author, Text string
	At                             time.Time
}

// AddChatMessage stores m, filling ID and (when zero) At.
func (s *Store) AddChatMessage(ctx context.Context, m ChatMessage) (ChatMessage, error) {
	switch m.Author {
	case "owner", "director", "system":
	default:
		return ChatMessage{}, errors.New("store: penulis chat tidak dikenal: " + m.Author)
	}
	if m.ID == "" {
		m.ID = newID()
	}
	if m.At.IsZero() {
		m.At = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO chat_messages (id, production_id, author, text, at) VALUES (?,?,?,?,?)`,
		m.ID, m.ProductionID, m.Author, m.Text, formatTime(m.At))
	return m, err
}

// ListChatMessages returns the last limit messages of a production, oldest first.
func (s *Store) ListChatMessages(ctx context.Context, productionID string, limit int) ([]ChatMessage, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, production_id, author, text, at FROM (
			SELECT id, production_id, author, text, at FROM chat_messages WHERE production_id=? ORDER BY at DESC, id DESC LIMIT ?
		 ) ORDER BY at, id`, productionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChatMessage{}
	for rows.Next() {
		var m ChatMessage
		var at string
		if err := rows.Scan(&m.ID, &m.ProductionID, &m.Author, &m.Text, &at); err != nil {
			return nil, err
		}
		if m.At, err = parseTime(at); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
