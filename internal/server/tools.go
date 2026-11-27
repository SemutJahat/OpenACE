package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"openace/internal/catalog"
	"openace/internal/pipeline"
	"openace/internal/store"
)

// agentTool serves one agent action beyond the Plan 2 ones (skill, tts,
// image, asset). b is already authenticated as a running session; b.Raw is
// the request body, for the action's own fields.
type agentTool func(s *Server, w http.ResponseWriter, r *http.Request, b agentBody)

// agentTools maps an action name to its handler. Files register their
// actions from init, so the tools never edit one shared switch.
var agentTools = map[string]agentTool{}

// apiRoutes add HTTP routes to the API mux. Files register from init, so
// the features never edit one shared route list.
var apiRoutes []func(s *Server, mux *http.ServeMux)

// toolForbidden is the caller's role lacking the skill a tool needs: 403.
type toolForbidden struct{ tool string }

func (e toolForbidden) Error() string { return "this role may not use " + e.tool }

// toolFailed is a tool or provider failing on its side: 502.
type toolFailed struct{ msg string }

func (e toolFailed) Error() string { return e.msg }

// errToolTimeout is a tool running past its time limit: 504.
var errToolTimeout = errors.New("the tool timed out")

// detachedToolContext is r's context without the client's cancel. A long
// tool call (tts, image) then finishes, writes its output and registers the
// artifact even when the agent's own command timeout killed `openace` and
// the request was dropped; the tool's own time limit still bounds the
// provider call, and closing the server still stops it.
func (s *Server) detachedToolContext(r *http.Request) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	stop := context.AfterFunc(s.ctx, cancel)
	return ctx, func() { stop(); cancel() }
}

// toolStillCurrent reports pipeline.ErrConflict unless t's task still has
// the same session and is running or waiting. A detached tool call (tts,
// image) checks it after the provider returns, so a result that outlived a
// Stop or Retry is dropped instead of written under another attempt.
func (s *Server) toolStillCurrent(ctx context.Context, t store.Task) error {
	cur, err := s.cfg.Store.GetTask(ctx, t.ID)
	if err != nil {
		return err
	}
	if cur.SessionID != t.SessionID || (cur.Status != pipeline.StatusRunning && cur.Status != pipeline.StatusNeedsYou) {
		return pipeline.ErrConflict
	}
	return nil
}

// agentToolTask checks that b's session is the active session of a running
// (or waiting) task, and, when anyOf is not empty, that the task's role has
// at least one of those skills. It returns the task and its production.
func (s *Server) agentToolTask(ctx context.Context, b agentBody, tool string, anyOf ...string) (store.Task, store.Production, error) {
	t, err := s.agentTask(ctx, b, true)
	if err != nil {
		return store.Task{}, store.Production{}, err
	}
	if len(anyOf) > 0 {
		skills, err := s.roleSkills(ctx, t.RoleID)
		if err != nil {
			return store.Task{}, store.Production{}, err
		}
		if !slices.ContainsFunc(anyOf, func(k string) bool { return slices.Contains(skills, k) }) {
			return store.Task{}, store.Production{}, toolForbidden{tool}
		}
	}
	p, err := s.cfg.Store.GetProduction(ctx, t.ProductionID)
	if err != nil {
		return store.Task{}, store.Production{}, err
	}
	if p.Dir == "" {
		return store.Task{}, store.Production{}, badInput{"the production folder does not exist yet"}
	}
	return t, p, nil
}

// roleSkills is the skills of role id, from the Library when there is one,
// else from the built-in catalog.
func (s *Server) roleSkills(ctx context.Context, id string) ([]string, error) {
	if s.cfg.Library != nil {
		r, err := s.cfg.Library.Role(ctx, id)
		if errors.Is(err, catalog.ErrNotFound) {
			return nil, nil
		}
		return r.Skills, err
	}
	r, _ := catalog.FindRole(id)
	return r.Skills, nil
}

// inputFile resolves rel inside production p: an existing regular file.
func inputFile(p store.Production, rel string) (string, error) {
	abs, err := store.SafeJoin(p.Dir, rel)
	if err != nil {
		return "", badInput{err.Error()}
	}
	fi, err := os.Stat(abs)
	if err != nil || !fi.Mode().IsRegular() {
		return "", badInput{errFileAbsent + ": " + rel}
	}
	return abs, nil
}

// outputFile resolves rel inside production p for a tool to write, creating
// its folder. An existing path there must be a regular file (it is
// replaced). It returns the absolute path and rel cleaned.
func outputFile(p store.Production, rel string) (abs, clean string, err error) {
	abs, err = store.SafeJoin(p.Dir, rel)
	if err != nil {
		return "", "", badInput{err.Error()}
	}
	if fi, err := os.Lstat(abs); err == nil && !fi.Mode().IsRegular() {
		return "", "", badInput{"output path is not a regular file: " + rel}
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", "", err
	}
	// The folder may have been created through a symlink race; check again.
	if again, err := store.SafeJoin(p.Dir, rel); err != nil || again != abs {
		return "", "", badInput{"path leaves the production folder"}
	}
	return abs, filepath.ToSlash(filepath.Clean(rel)), nil
}

// recordArtifact registers a new version of rel (already in t's production
// folder) as made by t, with origin (e.g. "task:<id>", "tool:tts"), logs it
// on the task and announces the change.
func (s *Server) recordArtifact(ctx context.Context, t store.Task, rel, kind, origin string) (store.Artifact, error) {
	return s.recordArtifactSource(ctx, t, rel, kind, origin, store.ArtifactSource{})
}

// recordArtifactSource is recordArtifact with where the content came from
// (a fetched link); an empty src keeps the previous version's source.
func (s *Server) recordArtifactSource(ctx context.Context, t store.Task, rel, kind, origin string, src store.ArtifactSource) (store.Artifact, error) {
	a, err := s.cfg.Store.PutArtifact(ctx, store.Artifact{
		ProductionID: t.ProductionID, TaskID: t.ID, Path: rel, Kind: strings.TrimSpace(kind), Origin: origin, Source: src,
	})
	if err != nil {
		return store.Artifact{}, err
	}
	text := a.Path + " v" + strconv.Itoa(a.Version)
	if err := s.cfg.Store.AddTaskEvent(ctx, store.TaskEvent{TaskID: t.ID, Kind: "artifact", Text: text}); err != nil {
		return store.Artifact{}, err
	}
	// The board reloads its artifacts on a task event. A long tool call
	// loaded t minutes ago: publish the task as it is now.
	if cur, err := s.cfg.Store.GetTask(ctx, t.ID); err == nil {
		t = cur
	}
	s.taskChanged(t)
	s.flushProductions()
	return a, nil
}

// lockAssets copies the latest version of each asset in ids into new
// production p's folder and locks that version for p. The asset library
// sets it from init; while it is nil, asset IDs are refused. It runs before
// the production's tasks are scheduled, with the pipeline's lock held, so
// it must not call the pipeline.
var lockAssets func(s *Server, ctx context.Context, p store.Production, ids []string) error
