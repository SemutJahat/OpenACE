package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"openace/internal/agent"
	"openace/internal/home"
	"openace/internal/store"
)

const (
	onboardingKey  = "onboarding"
	errDesktopOnly = "desktop app only"
)

// setupSteps are the onboarding steps, in display order.
var setupSteps = []string{"data", "agent", "profile", "keys", "render"}

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/setup", s.getSetup)
		mux.HandleFunc("POST /api/setup/step", s.setupStep)
		mux.HandleFunc("POST /api/setup/finish", s.setupFinish)
		mux.HandleFunc("POST /api/setup/restart", s.setupRestart)
		mux.HandleFunc("POST /api/setup/dismiss", s.setupDismiss)
		mux.HandleFunc("POST /api/setup/home/pick", s.setupHomePick)
		mux.HandleFunc("POST /api/setup/home", s.setupHome)
		mux.HandleFunc("POST /api/setup/path/refresh", s.setupPathRefresh)
		mux.HandleFunc("POST /api/setup/signin", s.setupSignin)
		mux.HandleFunc("POST /api/setup/default-profile", s.setupDefaultProfile)
	})
}

// onboarding is the stored onboarding state (setting "onboarding").
type onboarding struct {
	Finished   bool     `json:"finished"`
	FinishedAt string   `json:"finishedAt,omitempty"`
	Confirmed  []string `json:"confirmed"`
	Skipped    []string `json:"skipped"`
	Dismissed  []string `json:"dismissed"`
}

func (o *onboarding) normalize() {
	if o.Confirmed == nil {
		o.Confirmed = []string{}
	}
	if o.Skipped == nil {
		o.Skipped = []string{}
	}
	if o.Dismissed == nil {
		o.Dismissed = []string{}
	}
}

func addOnce(list []string, v string) []string {
	if slices.Contains(list, v) {
		return list
	}
	return append(list, v)
}

func (s *Server) loadOnboarding(ctx context.Context) (onboarding, error) {
	var o onboarding
	raw, err := s.cfg.Store.GetSetting(ctx, onboardingKey)
	if err != nil {
		return o, err
	}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &o); err != nil {
			log.Printf("openace: setup progress is corrupt, starting over: %v", err)
			o = onboarding{}
		}
	}
	o.normalize()
	return o, nil
}

// updateOnboarding applies fn to the stored state under onboardMu and saves it.
func (s *Server) updateOnboarding(ctx context.Context, fn func(*onboarding)) error {
	s.onboardMu.Lock()
	defer s.onboardMu.Unlock()
	o, err := s.loadOnboarding(ctx)
	if err != nil {
		return err
	}
	fn(&o)
	o.normalize()
	b, err := json.Marshal(o)
	if err != nil {
		return err
	}
	return s.cfg.Store.PutSetting(ctx, onboardingKey, string(b))
}

func (s *Server) onboardingFail(w http.ResponseWriter, err error) {
	log.Printf("openace: setup progress: %v", err)
	writeError(w, http.StatusInternalServerError, "could not save the setup progress")
}

// computeSteps works out each step's status: ready when its condition holds,
// else skipped when the owner skipped it, else todo.
func (s *Server) computeSteps(ctx context.Context, o onboarding) (map[string]string, error) {
	ready := map[string]bool{"data": slices.Contains(o.Confirmed, "data")}
	// Only a PATH lookup: this runs on every page switch, and running each
	// agent's --version would take seconds.
	for _, p := range agent.Presets {
		if _, err := exec.LookPath(p.Command); err == nil {
			ready["agent"] = true
			break
		}
	}
	profiles, err := s.cfg.Store.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	ready["profile"] = len(profiles) > 0
	creds, err := s.cfg.Store.ListCredentials(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range creds {
		if c.Provider == "gemini" {
			ready["keys"] = true
		}
	}
	if m := s.cfg.Render; m != nil {
		ready["render"] = m.Status(ctx).State == "ready"
	}
	out := make(map[string]string, len(setupSteps))
	for _, k := range setupSteps {
		switch {
		case ready[k]:
			out[k] = "ready"
		case slices.Contains(o.Skipped, k):
			out[k] = "skipped"
		default:
			out[k] = "todo"
		}
	}
	return out, nil
}

func (s *Server) getSetup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	o, err := s.loadOnboarding(ctx)
	if err != nil {
		s.onboardingFail(w, err)
		return
	}
	steps, err := s.computeSteps(ctx, o)
	if err != nil {
		s.onboardingFail(w, err)
		return
	}
	profiles, err := s.cfg.Store.ListProfiles(ctx)
	if err != nil {
		s.onboardingFail(w, err)
		return
	}
	prods, err := s.cfg.Store.ListProductions(ctx)
	if err != nil {
		s.onboardingFail(w, err)
		return
	}
	reminders := []string{}
	if o.Finished {
		for _, k := range setupSteps {
			if steps[k] != "ready" && !slices.Contains(o.Dismissed, k) {
				reminders = append(reminders, k)
			}
		}
	}
	desktop := s.cfg.Desktop != nil
	switching := desktop && s.cfg.Desktop.Switching()
	writeJSON(w, http.StatusOK, map[string]any{
		"desktop":     desktop,
		"home":        home.Dir(),
		"homeHasData": len(profiles) > 0 || len(prods) > 0,
		"productions": len(prods),
		"steps":       steps,
		"finished":    o.Finished,
		"show":        desktop && !o.Finished,
		"reminders":   reminders,
		// commandLinkError is why agents' `openace` command may fail.
		"commandLinkError": s.cfg.CommandLinkError,
		"switching":        switching,
		// gitBashMissing: Claude Code on Windows needs Git Bash.
		"gitBashMissing": gitBashMissing(runtime.GOOS, exec.LookPath, os.Getenv),
	})
}

func (s *Server) setupStep(w http.ResponseWriter, r *http.Request) {
	var req struct{ Step, Action string }
	if !readJSON(w, r, &req) {
		return
	}
	if !slices.Contains(setupSteps, req.Step) {
		writeError(w, http.StatusBadRequest, "unknown step")
		return
	}
	if req.Action != "confirm" && req.Action != "skip" {
		writeError(w, http.StatusBadRequest, "unknown action")
		return
	}
	err := s.updateOnboarding(r.Context(), func(o *onboarding) {
		if req.Action == "confirm" {
			o.Confirmed = addOnce(o.Confirmed, req.Step)
		} else {
			o.Skipped = addOnce(o.Skipped, req.Step)
		}
	})
	if err != nil {
		s.onboardingFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setupFinish(w http.ResponseWriter, r *http.Request) {
	var req struct{ Later bool }
	if !readJSON(w, r, &req) {
		return
	}
	ctx := r.Context()
	var steps map[string]string
	if req.Later {
		cur, err := s.loadOnboarding(ctx)
		if err == nil {
			steps, err = s.computeSteps(ctx, cur)
		}
		if err != nil {
			s.onboardingFail(w, err)
			return
		}
	}
	err := s.updateOnboarding(ctx, func(o *onboarding) {
		for _, k := range setupSteps {
			if req.Later && steps[k] != "ready" {
				o.Skipped = addOnce(o.Skipped, k)
			}
		}
		o.Finished = true
		o.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	})
	if err != nil {
		s.onboardingFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setupRestart(w http.ResponseWriter, r *http.Request) {
	err := s.updateOnboarding(r.Context(), func(o *onboarding) {
		o.Finished = false
		o.FinishedAt = ""
		o.Skipped = nil
		o.Dismissed = nil
	})
	if err != nil {
		s.onboardingFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setupDismiss(w http.ResponseWriter, r *http.Request) {
	var req struct{ Step string }
	if !readJSON(w, r, &req) {
		return
	}
	if !slices.Contains(setupSteps, req.Step) {
		writeError(w, http.StatusBadRequest, "unknown step")
		return
	}
	err := s.updateOnboarding(r.Context(), func(o *onboarding) { o.Dismissed = addOnce(o.Dismissed, req.Step) })
	if err != nil {
		s.onboardingFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setupHomePick(w http.ResponseWriter, r *http.Request) {
	d := s.cfg.Desktop
	if d == nil {
		writeError(w, http.StatusNotFound, errDesktopOnly)
		return
	}
	path, err := d.PickFolder(r.Context())
	if err != nil {
		log.Printf("openace: choose folder: %v", err)
		writeError(w, http.StatusInternalServerError, "could not open the folder picker")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": path})
}

// busy reports whether a session, render, Remotion setup or Node install
// is running.
func (s *Server) busy() bool {
	s.mu.Lock()
	live := len(s.live)
	s.mu.Unlock()
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	return live > 0 || s.renderBusy > 0 || s.setupRunning || s.nodeInstalling
}

func (s *Server) setupHome(w http.ResponseWriter, r *http.Request) {
	d := s.cfg.Desktop
	if d == nil {
		writeError(w, http.StatusNotFound, errDesktopOnly)
		return
	}
	var req struct{ Path string }
	if !readJSON(w, r, &req) {
		return
	}
	if !filepath.IsAbs(req.Path) {
		writeError(w, http.StatusBadRequest, "the folder must be an absolute path")
		return
	}
	if s.busy() {
		writeError(w, http.StatusConflict, "tasks are still running")
		return
	}
	if err := os.MkdirAll(req.Path, 0o700); err != nil {
		log.Printf("openace: create data folder: %v", err)
		writeError(w, http.StatusBadRequest, "the folder could not be created")
		return
	}
	if err := d.UseHome(req.Path); err != nil {
		log.Printf("openace: switch data folder: %v", err)
		writeError(w, http.StatusInternalServerError, "could not switch the data folder")
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) setupPathRefresh(w http.ResponseWriter, r *http.Request) {
	if d := s.cfg.Desktop; d != nil {
		d.RefreshPath()
	}
	w.WriteHeader(http.StatusNoContent)
}

// setupSignin runs an agent's sign-in command in a new session without a
// profile, so the owner can log in from the terminal view.
func (s *Server) setupSignin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AgentID string `json:"agentId"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	preset, ok := agent.Find(req.AgentID)
	if !ok || len(preset.SignIn) == 0 {
		writeError(w, http.StatusBadRequest, "unknown agent, or it has no sign-in command")
		return
	}
	if path, _, _ := agent.Detect(preset); path == "" {
		writeError(w, http.StatusBadRequest, preset.Name+" is not installed")
		return
	}
	launch := agent.Launch{Argv: preset.SignIn}
	if s.cfg.LaunchOverride != nil {
		launch = s.cfg.LaunchOverride(store.AgentProfile{AgentID: preset.ID}, "")
	}
	id := newSessionID()
	dir := ownSessionDir(id)
	s.trustOwnDir(preset.ID, dir)
	rec, err := s.run(store.SessionRecord{ID: id, AgentID: preset.ID, Dir: dir}, launch, runAs{})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, info(rec))
}

func (s *Server) setupDefaultProfile(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Library == nil {
		writeError(w, http.StatusServiceUnavailable, "the role library is not available")
		return
	}
	var req struct {
		ProfileID string `json:"profileId"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if _, err := s.cfg.Store.GetProfile(r.Context(), req.ProfileID); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "profile not found")
		return
	} else if err != nil {
		log.Printf("openace: default profiles: %v", err)
		writeError(w, http.StatusInternalServerError, "could not set up the default profiles")
		return
	}
	n, err := s.cfg.Library.SetMissingDefaultProfile(r.Context(), req.ProfileID)
	if err != nil {
		log.Printf("openace: default profiles: %v", err)
		writeError(w, http.StatusInternalServerError, "could not set up the default profiles")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"updated": n})
}

// gitBashMissing reports whether Claude Code is installed on Windows without
// Git for Windows, which it needs for its Bash tool. Claude Code finds Git
// Bash through git.exe or CLAUDE_CODE_GIT_BASH_PATH, never through a bash on
// PATH (often WSL's System32\bash.exe), so only those count. look is
// exec.LookPath, getenv os.Getenv.
func gitBashMissing(goos string, look func(string) (string, error), getenv func(string) string) bool {
	if goos != "windows" {
		return false
	}
	if _, err := look("claude"); err != nil {
		return false
	}
	if p := getenv("CLAUDE_CODE_GIT_BASH_PATH"); p != "" {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return false
		}
	}
	_, gitErr := look("git")
	return gitErr != nil
}
