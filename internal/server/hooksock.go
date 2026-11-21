package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"time"

	"openace/internal/session"
)

// hookBody is what `openace hook` posts.
type hookBody struct {
	Session string          `json:"session"`
	Token   string          `json:"token"`
	Event   string          `json:"event"`
	State   string          `json:"state"`
	Payload json.RawMessage `json:"payload"`
}

// ServeHooks serves POST /hook and the agent commands' POST /agent/{action}
// on ln (the Unix socket agents report to) until ln is closed, then
// returns nil.
func (s *Server) ServeHooks(ln net.Listener) error {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /hook", s.hook)
	mux.HandleFunc("POST /agent/{action}", s.agentAction)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	err := srv.Serve(ln)
	if errors.Is(err, net.ErrClosed) || errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// hook hands a running session the event its agent reported, when the
// token is that session's. A session's token stops working once it exits.
func (s *Server) hook(w http.ResponseWriter, r *http.Request) {
	var b hookBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2*maxBody)).Decode(&b); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	sess, ok := s.cfg.Sessions.Get(b.Session)
	if !ok || b.Token == "" ||
		subtle.ConstantTimeCompare([]byte(b.Token), []byte(sess.Token())) != 1 ||
		sess.State() == session.StateExited {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	sess.OnHook(b.Event, session.State(b.State))
	w.WriteHeader(http.StatusNoContent)
}
