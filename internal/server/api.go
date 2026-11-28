package server

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"openace/internal/agent"
	"openace/internal/home"
	"openace/internal/session"
	"openace/internal/store"
)

type agentInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Path      string `json:"path"`
	Version   string `json:"version"`
	SignIn    string `json:"signIn"`
	Install   string `json:"install"`
	Homepage  string `json:"homepage"`
	// Note says why the agent cannot be used yet, when that is not a
	// missing CLI.
	Note string `json:"note,omitempty"`
}

// listAgents reports each preset and whether its CLI is installed.
func (s *Server) listAgents(w http.ResponseWriter, r *http.Request) {
	out := make([]agentInfo, len(agent.Presets))
	noAccounts := s.cfg.Bridge == nil || len(s.cfg.Bridge.Accounts()) == 0
	var wg sync.WaitGroup
	for i, p := range agent.Presets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			path, version, _ := agent.Detect(p)
			out[i] = agentInfo{
				ID: p.ID, Name: p.Name, Installed: path != "", Path: path, Version: version,
				SignIn: strings.Join(p.SignIn, " "), Install: p.InstallFor(runtime.GOOS), Homepage: p.Homepage,
			}
			if p.ID == "gemini-bridge" && noAccounts {
				out[i].Note = "Add a Google account to use this agent."
			}
		}()
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, out)
}

type profileJSON struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	AgentID   string    `json:"agentId"`
	Model     string    `json:"model"`
	Effort    string    `json:"effort"`
	ExtraArgs []string  `json:"extraArgs"`
	CreatedAt time.Time `json:"createdAt"`
}

func toProfileJSON(p store.AgentProfile) profileJSON {
	args := p.ExtraArgs
	if args == nil {
		args = []string{}
	}
	return profileJSON{ID: p.ID, Name: p.Name, AgentID: p.AgentID, Model: p.Model, Effort: p.Effort, ExtraArgs: args, CreatedAt: p.CreatedAt}
}

func (s *Server) listProfiles(w http.ResponseWriter, r *http.Request) {
	ps, err := s.cfg.Store.ListProfiles(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]profileJSON, 0, len(ps))
	for _, p := range ps {
		out = append(out, toProfileJSON(p))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createProfile(w http.ResponseWriter, r *http.Request) {
	var req profileJSON
	if !readJSON(w, r, &req) {
		return
	}
	preset, ok := agent.Find(req.AgentID)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown agent: "+req.AgentID)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = preset.Name
	}
	p, err := s.cfg.Store.CreateProfile(r.Context(), store.AgentProfile{
		Name: name, AgentID: preset.ID, Model: strings.TrimSpace(req.Model),
		Effort: strings.TrimSpace(req.Effort), ExtraArgs: req.ExtraArgs,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, toProfileJSON(p))
}

func (s *Server) updateProfile(w http.ResponseWriter, r *http.Request) {
	var req profileJSON
	if !readJSON(w, r, &req) {
		return
	}
	cur, err := s.cfg.Store.GetProfile(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "profile not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		if preset, ok := agent.Find(cur.AgentID); ok {
			name = preset.Name
		} else {
			name = cur.Name
		}
	}
	p, err := s.cfg.Store.UpdateProfile(r.Context(), store.AgentProfile{
		ID: cur.ID, Name: name, Model: strings.TrimSpace(req.Model),
		Effort: strings.TrimSpace(req.Effort), ExtraArgs: req.ExtraArgs,
	})
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "profile not found")
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
	default:
		writeJSON(w, http.StatusOK, toProfileJSON(p))
	}
}

// agentModels lists the models an agent offers: from its CLI, from the
// preset's hints, or none. A failing CLI is not an error for the caller:
// it gets an empty list and the reason.
func (s *Server) agentModels(w http.ResponseWriter, r *http.Request) {
	preset, ok := agent.Find(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "unknown agent")
		return
	}
	var (
		ms     []agent.Model
		source string
		err    error
	)
	if preset.ID == "gemini-bridge" {
		// The models the signed-in Google accounts can serve.
		source = "bridge"
		if s.cfg.Bridge != nil {
			for _, m := range s.cfg.Bridge.Models() {
				ms = append(ms, agent.Model{ID: m.ID, Label: m.Label})
			}
		}
	} else {
		ms, source, err = agent.ListModels(r.Context(), preset)
	}
	type modelJSON struct {
		ID    string `json:"id"`
		Label string `json:"label"`
	}
	out := struct {
		Models []modelJSON `json:"models"`
		Source string      `json:"source"`
		Error  string      `json:"error,omitempty"`
	}{Models: make([]modelJSON, 0, len(ms)), Source: source}
	for _, m := range ms {
		out.Models = append(out.Models, modelJSON{ID: m.ID, Label: m.Label})
	}
	if err != nil {
		out.Error = err.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) deleteProfile(w http.ResponseWriter, r *http.Request) {
	err := s.cfg.Store.DeleteProfile(r.Context(), r.PathValue("id"))
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "profile not found")
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// listSessions returns every session in the store, newest first, with
// the live state of those still running.
func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	recs, err := s.cfg.Store.ListSessions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]SessionInfo, 0, len(recs))
	for _, rec := range recs {
		in := info(rec)
		if sess, ok := s.cfg.Sessions.Get(rec.ID); ok {
			in.State = string(sess.State())
			if code, exited := sess.ExitCode(); exited {
				in.ExitCode = &code
			}
		}
		out = append(out, in)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProfileID string `json:"profileId"`
		Dir       string `json:"dir"`
		Prompt    string `json:"prompt"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	p, err := s.cfg.Store.GetProfile(r.Context(), req.ProfileID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusBadRequest, "profile not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	id := newSessionID()
	dir := strings.TrimSpace(req.Dir)
	ownDir := dir == "" // a folder OpenACE creates, not the user's
	switch {
	case ownDir:
		dir = ownSessionDir(id)
	case !filepath.IsAbs(dir):
		writeError(w, http.StatusBadRequest, "the folder must be an absolute path")
		return
	}
	launch, err := s.launchFor(p, req.Prompt)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if ownDir {
		s.trustOwnDir(p.AgentID, dir)
	}
	rec, err := s.run(store.SessionRecord{ID: id, ProfileID: p.ID, AgentID: p.AgentID, Dir: dir}, launch, runAs{})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, info(rec))
}

// launchFor builds the command profile p runs with prompt: LaunchOverride's
// or the preset's, whose program must be on PATH. Its errors are fit for
// the user.
func (s *Server) launchFor(p store.AgentProfile, prompt string) (agent.Launch, error) {
	preset, ok := agent.Find(p.AgentID)
	if !ok {
		return agent.Launch{}, errors.New("unknown agent: " + p.AgentID)
	}
	extra := p.ExtraArgs
	var env []string
	if preset.ID == "gemini-bridge" {
		var err error
		if extra, env, err = s.bridgeLaunch(p); err != nil {
			return agent.Launch{}, err
		}
	}
	if s.cfg.LaunchOverride != nil {
		l := s.cfg.LaunchOverride(p, prompt)
		l.Env = append(l.Env[:len(l.Env):len(l.Env)], env...)
		return l, nil
	}
	launch := agent.BuildLaunch(preset, p.Model, p.Effort, prompt, extra)
	launch.Env = append(launch.Env, env...)
	if _, err := exec.LookPath(launch.Argv[0]); err != nil {
		return agent.Launch{}, errors.New(launch.Argv[0] + " not found in PATH")
	}
	if (preset.ID == "codex" || preset.ID == "gemini-bridge") && agent.HooksFor(preset.ID, runtime.GOOS) {
		// Codex runs the hooks in its -c flags only once trusted.
		if err := agent.TrustCodexHooks(""); err != nil {
			log.Printf("openace: %v", err)
		}
	}
	return launch, nil
}

// runAs is what a session started by run is for: a task (given to the
// agent as OPENACE_TASK), a production's Director (OPENACE_DIRECTOR, no
// OPENACE_TASK), or neither.
type runAs struct {
	task, director string
}

// run starts the session rec describes (ID, profile, agent and folder set)
// with launch, stores and announces it, as what as says. It returns the
// record as stored. Its errors are fit for the user.
func (s *Server) run(rec store.SessionRecord, launch agent.Launch, as runAs) (store.SessionRecord, error) {
	rec.State = string(session.StateStarting)
	rec.CreatedAt = time.Now().UTC()
	var env []string
	// Known before Start, so a change reported while Start runs is kept.
	s.mu.Lock()
	s.live[rec.ID] = rec
	switch {
	case as.task != "":
		s.taskOf[rec.ID] = as.task
		env = []string{"OPENACE_TASK=" + as.task}
	case as.director != "":
		s.directorOf[rec.ID] = directorLive{production: as.director}
		env = []string{"OPENACE_DIRECTOR=" + as.director}
	}
	s.mu.Unlock()
	sess, err := s.cfg.Sessions.Start(session.Spec{ID: rec.ID, Dir: rec.Dir, Launch: launch, Env: env})
	if err != nil {
		s.mu.Lock()
		delete(s.live, rec.ID)
		delete(s.taskOf, rec.ID)
		delete(s.directorOf, rec.ID)
		s.mu.Unlock()
		return store.SessionRecord{}, errors.New(strings.TrimPrefix(err.Error(), "session: "))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.live[rec.ID]; ok {
		rec = s.persistLocked(rec, sess)
		s.changedLocked(rec)
	} else {
		// It already exited, and SessionChanged stored and announced that.
		rec.State = string(sess.State())
		if code, exited := sess.ExitCode(); exited {
			rec.ExitCode = &code
		}
	}
	return rec, nil
}

// ownSessionDir is the folder of session id that OpenACE creates itself,
// absolute and with symlinks resolved: agents see their working folder
// that way (getcwd), so it is the form their trust entries must name. The
// sessions root is created here so it can be resolved; if that fails the
// folder is used as configured.
func ownSessionDir(id string) string {
	dir := home.SessionDir(id)
	root, err := resolvedDir(filepath.Dir(dir))
	if err != nil {
		return dir
	}
	return filepath.Join(root, id)
}

// resolvedDir creates dir and returns it absolute, with symlinks resolved.
func resolvedDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// trustOwnDir keeps agent agentID from asking whether to trust dir, a
// folder OpenACE created itself (a session or production folder, symlinks
// resolved); a folder the user picked is never passed here, so it keeps the
// agent's own prompt. Claude Code is told to trust dir's parent, the root
// of all such folders, which covers them all; Antigravity trusts only exact
// folders, so dir itself. Failing only brings the prompt back, so it is
// logged and the session starts anyway.
func (s *Server) trustOwnDir(agentID, dir string) {
	if s.cfg.LaunchOverride != nil && s.cfg.TrustHome == "" {
		return // a test without a home of its own: leave the user's files
	}
	var err error
	switch agentID {
	case "claude":
		err = agent.TrustClaudeDir(s.cfg.TrustHome, filepath.Dir(dir))
	case "antigravity":
		err = agent.TrustAntigravityDir(s.cfg.TrustHome, dir)
	}
	if err != nil {
		log.Printf("openace: %v", err)
	}
}

// killSession asks a running session to stop. A session leaves the Manager
// once it ended, so one that is not found there is not running: 404.
func (s *Server) killSession(w http.ResponseWriter, r *http.Request) {
	if err := s.cfg.Sessions.Kill(r.PathValue("id")); err != nil {
		writeError(w, http.StatusNotFound, "session is not running")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func newSessionID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
