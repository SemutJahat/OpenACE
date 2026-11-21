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
}

// listAgents reports each preset and whether its CLI is installed.
func (s *Server) listAgents(w http.ResponseWriter, r *http.Request) {
	out := make([]agentInfo, len(agent.Presets))
	var wg sync.WaitGroup
	for i, p := range agent.Presets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			path, version, _ := agent.Detect(p)
			out[i] = agentInfo{
				ID: p.ID, Name: p.Name, Installed: path != "", Path: path, Version: version,
				SignIn: strings.Join(p.SignIn, " "), Install: p.Install, Homepage: p.Homepage,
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
		writeError(w, http.StatusBadRequest, "agent tidak dikenal: "+req.AgentID)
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

func (s *Server) deleteProfile(w http.ResponseWriter, r *http.Request) {
	err := s.cfg.Store.DeleteProfile(r.Context(), r.PathValue("id"))
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "profil tidak ditemukan")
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
		writeError(w, http.StatusBadRequest, "profil tidak ditemukan")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	preset, ok := agent.Find(p.AgentID)
	if !ok {
		writeError(w, http.StatusBadRequest, "agent tidak dikenal: "+p.AgentID)
		return
	}
	id := newSessionID()
	dir := strings.TrimSpace(req.Dir)
	ownDir := dir == "" // a folder OpenACE creates, not the user's
	switch {
	case ownDir:
		dir = ownSessionDir(id)
	case !filepath.IsAbs(dir):
		writeError(w, http.StatusBadRequest, "folder harus berupa path absolut")
		return
	}

	var launch agent.Launch
	if s.cfg.LaunchOverride != nil {
		launch = s.cfg.LaunchOverride(p, req.Prompt)
	} else {
		launch = agent.BuildLaunch(preset, p.Model, p.Effort, req.Prompt, p.ExtraArgs)
		if _, err := exec.LookPath(launch.Argv[0]); err != nil {
			writeError(w, http.StatusBadRequest, launch.Argv[0]+" tidak ditemukan di PATH")
			return
		}
		if preset.ID == "codex" {
			// Codex runs the hooks in its -c flags only once trusted.
			if err := agent.TrustCodexHooks(""); err != nil {
				log.Printf("openace: %v", err)
			}
		}
	}
	if ownDir {
		s.trustSessionDir(preset.ID, dir)
	}

	rec := store.SessionRecord{
		ID: id, ProfileID: p.ID, AgentID: p.AgentID, Dir: dir,
		State: string(session.StateStarting), CreatedAt: time.Now().UTC(),
	}
	// Known before Start, so a change reported while Start runs is kept.
	s.mu.Lock()
	s.live[id] = rec
	s.mu.Unlock()
	sess, err := s.cfg.Sessions.Start(session.Spec{ID: id, Dir: dir, Launch: launch})
	if err != nil {
		s.mu.Lock()
		delete(s.live, id)
		s.mu.Unlock()
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "session: "))
		return
	}
	s.mu.Lock()
	if _, ok := s.live[id]; ok {
		rec = s.persistLocked(rec, sess)
		if rec.State == string(session.StateExited) {
			delete(s.live, id)
		}
	} else {
		// It already exited, and SessionChanged stored and announced that.
		rec.State = string(sess.State())
		if code, exited := sess.ExitCode(); exited {
			rec.ExitCode = &code
		}
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusCreated, info(rec))
}

// ownSessionDir is the folder of session id that OpenACE creates itself,
// absolute and with symlinks resolved: agents see their working folder
// that way (getcwd), so it is the form their trust entries must name. The
// sessions root is created here so it can be resolved; if that fails the
// folder is used as configured.
func ownSessionDir(id string) string {
	dir := home.SessionDir(id)
	root, err := filepath.Abs(filepath.Dir(dir))
	if err != nil {
		return dir
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return filepath.Join(root, id)
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	return filepath.Join(root, id)
}

// trustSessionDir keeps agent agentID from asking whether to trust dir, a
// session folder OpenACE created itself; a folder the user picked is never
// passed here, so it keeps the agent's own prompt. Failing only brings the
// prompt back, so it is logged and the session starts anyway.
func (s *Server) trustSessionDir(agentID, dir string) {
	if s.cfg.LaunchOverride != nil && s.cfg.TrustHome == "" {
		return // a test without a home of its own: leave the user's files
	}
	var err error
	switch agentID {
	case "claude":
		// Trust on the sessions root covers every session folder in it.
		err = agent.TrustClaudeDir(s.cfg.TrustHome, filepath.Dir(dir))
	case "antigravity":
		// Antigravity trusts only exact folders.
		err = agent.TrustAntigravityDir(s.cfg.TrustHome, dir)
	}
	if err != nil {
		log.Printf("openace: %v", err)
	}
}

func (s *Server) killSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.cfg.Sessions.Get(id); !ok {
		writeError(w, http.StatusNotFound, "sesi tidak berjalan")
		return
	}
	if err := s.cfg.Sessions.Kill(id); err != nil {
		writeError(w, http.StatusInternalServerError, strings.TrimPrefix(err.Error(), "session: "))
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
