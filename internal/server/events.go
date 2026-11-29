package server

import (
	"encoding/json"
	"net/http"
	"sync"

	"github.com/coder/websocket"
)

// eventBuffer is how many events a slow /api/events client may lag before
// events are dropped for it.
const eventBuffer = 64

// hub fans session, task and production events out to /api/events clients.
type hub struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

func newHub() *hub { return &hub{subs: map[chan []byte]struct{}{}} }

func (h *hub) subscribe() (<-chan []byte, func()) {
	c := make(chan []byte, eventBuffer)
	h.mu.Lock()
	h.subs[c] = struct{}{}
	h.mu.Unlock()
	return c, func() {
		h.mu.Lock()
		delete(h.subs, c)
		h.mu.Unlock()
	}
}

// event is one /api/events message: Type is "session", "task",
// "production", "taskProgress", "chat", "director", "youtubeUpload",
// "youtube" or "social", Data a SessionInfo, taskJSON, productionJSON,
// taskProgressJSON, chatJSON, directorEventJSON, ytUploadJSON (a YouTube
// upload: on each status change and at most every 500 ms of progress),
// youtubeStatusJSON (the GET /api/youtube object, after the OAuth client
// changes) or a []socialAccountJSON (the GET /api/social-accounts list,
// after an account, a channel's connection or the OAuth client changes).
type event struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

func (h *hub) publish(typ string, data any) {
	b, err := json.Marshal(event{Type: typ, Data: data})
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- b:
		default: // slow client: drop rather than stall the session
		}
	}
}

// eventStream sends a typed event text frame each time a session, task or
// production changes.
func (s *Server) eventStream(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	events, cancel := s.events.subscribe()
	defer cancel()
	ctx := c.CloseRead(r.Context())
	for {
		select {
		case <-ctx.Done():
			return
		case b := <-events:
			if err := c.Write(ctx, websocket.MessageText, b); err != nil {
				return
			}
		}
	}
}
