package server

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/coder/websocket"
)

// termMsg is a message from the terminal client.
type termMsg struct {
	Type string `json:"type"` // "input" or "resize"
	Data string `json:"data"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

// term streams a session's terminal: its scrollback as the first binary
// frame, then live output; it takes input and resize messages, and closes
// with 1000 once the session ended.
func (s *Server) term(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.cfg.Sessions.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "sesi tidak berjalan")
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
				c.Close(websocket.StatusNormalClosure, "sesi selesai")
				return
			}
			if err := c.Write(ctx, websocket.MessageBinary, frame); err != nil {
				return
			}
		}
	}
}
