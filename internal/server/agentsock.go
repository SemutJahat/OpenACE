package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"openace/internal/pipeline"
	"openace/internal/session"
	"openace/internal/store"
)

// agentBody is what the agent commands (`openace report`, `ask`,
// `artifact`, `task show`) post to /agent/<action>.
type agentBody struct {
	Session  string `json:"session"`
	Token    string `json:"token"`
	Task     string `json:"task"`
	Outcome  string `json:"outcome"`
	Note     string `json:"note"`
	Question string `json:"question"`
	Path     string `json:"path"`
	Kind     string `json:"kind"`
	// Production, Text and Stage are a Director's (say, director-*).
	Production string `json:"production"`
	Text       string `json:"text"`
	Stage      string `json:"stage"`
	// Raw is the whole request body, for the fields of actions in
	// agentTools.
	Raw json.RawMessage `json:"-"`
}

const (
	errAgentAuth  = "this session is not allowed to act on that task"
	errFileAbsent = "file does not exist"
)

// agentAction serves POST /agent/{action}. The caller must be a running
// session with its own token, and the active session of the task it names
// (or, for a Director's action, the live Director of the production it
// names); anything else is 403, without telling whether the task exists.
func (s *Server) agentAction(w http.ResponseWriter, r *http.Request) {
	var b agentBody
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil || json.Unmarshal(raw, &b) != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	b.Raw = raw
	sess, ok := s.cfg.Sessions.Get(b.Session)
	if !ok || b.Token == "" ||
		subtle.ConstantTimeCompare([]byte(b.Token), []byte(sess.Token())) != 1 ||
		sess.State() == session.StateExited {
		writeError(w, http.StatusForbidden, errAgentAuth)
		return
	}
	e := s.cfg.Pipeline
	if e == nil {
		writeError(w, http.StatusForbidden, errAgentAuth)
		return
	}
	if s.directorAction(w, r, b) {
		return
	}
	ctx := r.Context()
	switch r.PathValue("action") {
	case "report":
		err := e.Report(ctx, b.Session, b.Task, b.Outcome, b.Note)
		s.flushProductions()
		s.agentDone(w, err, nil)
	case "ask":
		err := e.Ask(ctx, b.Session, b.Task, b.Question)
		s.flushProductions()
		s.agentDone(w, err, nil)
	case "task":
		if _, err := s.agentTask(ctx, b, false); err != nil {
			s.agentDone(w, err, nil)
			return
		}
		prompt, err := e.TaskPromptFor(ctx, b.Task)
		s.agentDone(w, err, map[string]string{"prompt": prompt})
	case "artifact-list":
		t, err := s.agentTask(ctx, b, false)
		if err != nil {
			s.agentDone(w, err, nil)
			return
		}
		arts, err := s.cfg.Store.ListArtifacts(ctx, t.ProductionID)
		type item struct {
			Path    string `json:"path"`
			Kind    string `json:"kind"`
			Version int    `json:"version"`
		}
		out := make([]item, 0, len(arts))
		for _, a := range arts {
			out = append(out, item{a.Path, a.Kind, a.Version})
		}
		s.agentDone(w, err, out)
	case "artifact-get":
		t, err := s.agentTask(ctx, b, false)
		if err != nil {
			s.agentDone(w, err, nil)
			return
		}
		abs, _, err := s.productionFileFor(ctx, t, b.Path)
		s.agentDone(w, err, map[string]string{"abs": abs})
	case "artifact-put":
		s.artifactPut(w, r, b)
	default:
		if tool, ok := agentTools[r.PathValue("action")]; ok {
			// A slow tool (tts, image) must not make the agent look idle.
			e.ToolStarted(b.Session)
			defer e.ToolEnded(b.Session)
			tool(s, w, r, b)
			return
		}
		writeError(w, http.StatusNotFound, "unknown action")
	}
}

// badInput is an error the agent caused with what it sent: 400.
type badInput struct{ msg string }

func (e badInput) Error() string { return e.msg }

// agentDone answers an agent action: err mapped to 400/403/409, else v as
// JSON, or 204 when v is nil.
func (s *Server) agentDone(w http.ResponseWriter, err error, v any) {
	var bad badInput
	var forbidden toolForbidden
	var failed toolFailed
	switch {
	case err == nil && v == nil:
		w.WriteHeader(http.StatusNoContent)
	case err == nil:
		writeJSON(w, http.StatusOK, v)
	case errors.As(err, &forbidden):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, errToolTimeout), errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, errToolTimeout.Error())
	case errors.As(err, &failed):
		writeError(w, http.StatusBadGateway, err.Error())
	case errors.Is(err, pipeline.ErrForbidden), errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusForbidden, errAgentAuth)
	case errors.Is(err, pipeline.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, pipeline.ErrBadOutcome), errors.Is(err, pipeline.ErrBadInput), errors.As(err, &bad):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

// agentTask loads task b.Task and checks that b.Session is its active
// session; with changing, the task must also still be running or waiting
// for its owner.
func (s *Server) agentTask(ctx context.Context, b agentBody, changing bool) (store.Task, error) {
	t, err := s.cfg.Store.GetTask(ctx, b.Task)
	if err != nil {
		return store.Task{}, err
	}
	if t.SessionID == "" || t.SessionID != b.Session {
		return store.Task{}, pipeline.ErrForbidden
	}
	if changing && t.Status != pipeline.StatusRunning && t.Status != pipeline.StatusNeedsYou {
		return store.Task{}, pipeline.ErrConflict
	}
	return t, nil
}

// productionFileFor resolves rel inside task t's production folder: the
// absolute path of an existing regular file, and rel cleaned.
func (s *Server) productionFileFor(ctx context.Context, t store.Task, rel string) (abs, clean string, err error) {
	p, err := s.cfg.Store.GetProduction(ctx, t.ProductionID)
	if err != nil {
		return "", "", err
	}
	if p.Dir == "" {
		return "", "", badInput{"the production folder does not exist yet"}
	}
	abs, err = store.SafeJoin(p.Dir, rel)
	if err != nil {
		return "", "", badInput{err.Error()}
	}
	fi, err := os.Stat(abs)
	if err != nil || !fi.Mode().IsRegular() {
		return "", "", badInput{errFileAbsent}
	}
	return abs, filepath.ToSlash(filepath.Clean(rel)), nil
}

// artifactPut records a new version of a file in the task's production
// folder, as made by the task.
func (s *Server) artifactPut(w http.ResponseWriter, r *http.Request, b agentBody) {
	ctx := r.Context()
	t, err := s.agentTask(ctx, b, true)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	_, rel, err := s.productionFileFor(ctx, t, b.Path)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	a, err := s.recordArtifact(ctx, t, rel, b.Kind, "task:"+t.ID)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	s.agentDone(w, nil, map[string]int{"version": a.Version})
}
