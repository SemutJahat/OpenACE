package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"

	"github.com/coder/websocket"
)

// termMsg is a message from the terminal client.
type termMsg struct {
	Type string `json:"type"` // "input" or "resize"
	Data string `json:"data"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

// maxLog bounds how much of a saved log the terminal replays; logs are
// written from a 2 MiB scrollback.
const maxLog = 2 << 20

// term streams a session's terminal: its scrollback as the first binary
// frame, then live output; it takes input and resize messages, and closes
// with 1000 once the session ended. For a session no longer running it
// replays the saved log, if there is one, and closes with 1000.
func (s *Server) term(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, ok := s.cfg.Sessions.Get(id)
	if !ok {
		s.termLog(w, r, id)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(maxBody)

	backlog, out, cancel := sess.Subscribe()
	defer cancel()
	ctx, stop := context.WithCancel(r.Context())
	defer stop()

	go func() {
		defer stop()
		for {
			typ, b, err := c.Read(ctx)
			if err != nil {
				return
			}
			if typ != websocket.MessageText {
				continue
			}
			var m termMsg
			if json.Unmarshal(b, &m) != nil {
				continue
			}
			switch m.Type {
			case "input":
				_ = sess.Write([]byte(m.Data))
			case "resize":
				if m.Cols > 0 && m.Rows > 0 {
					_ = sess.Resize(m.Cols, m.Rows)
				}
			}
		}
	}()

	if len(backlog) > 0 {
		if err := c.Write(ctx, websocket.MessageBinary, backlog); err != nil {
			return
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case frame, ok := <-out:
			if !ok {
				c.Close(websocket.StatusNormalClosure, "session ended")
				return
			}
			if err := c.Write(ctx, websocket.MessageBinary, frame); err != nil {
				return
			}
		}
	}
}

// termLog sends the saved log of ended session id as one binary frame and
// closes with 1000; 404 when there is none.
func (s *Server) termLog(w http.ResponseWriter, r *http.Request, id string) {
	p, ok := s.cfg.Sessions.LogPath(id)
	if !ok {
		writeError(w, http.StatusNotFound, "session is not running")
		return
	}
	f, err := os.Open(p)
	if err != nil {
		writeError(w, http.StatusNotFound, "session is not running")
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, maxLog))
	f.Close()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "session log is unreadable")
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	if len(data) > 0 {
		if err := c.Write(r.Context(), websocket.MessageBinary, data); err != nil {
			return
		}
	}
	c.Close(websocket.StatusNormalClosure, "session ended")
}
