// Package server is OpenACE's HTTP API, its terminal and event WebSockets,
// the hook socket agents report to, and the web UI.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"openace/internal/agent"
	"openace/internal/catalog"
	"openace/internal/gdrive"
	"openace/internal/pipeline"
	"openace/internal/render"
	"openace/internal/secrets"
	"openace/internal/session"
	"openace/internal/skills"
	"openace/internal/store"
	"openace/internal/tools/fetch"
	"openace/internal/tools/nodeinst"
	"openace/internal/tools/stt"
	"openace/internal/tools/youtube"
)

// Config is what a Server runs on.
type Config struct {
	Store *store.Store
	// Sessions runs the agents. Its onChange must call SessionChanged.
	Sessions *session.Manager
	// Bin, when set, becomes Sessions.Bin: the program agents' hooks run.
	Bin string
	// CommandLinkError is why the `openace` command link for agents could
	// not be made; "" when it was. GET /api/setup shows it to the owner.
	CommandLinkError string
	// Web is the UI's files; nil serves none.
	Web fs.FS
	// LaunchOverride, when set, replaces the agent command a profile
	// would run (tests). Nil in production.
	LaunchOverride func(p store.AgentProfile, prompt string) agent.Launch
	// TrustHome is the home folder whose Claude Code and Antigravity CLI
	// config get OpenACE's own session folders marked trusted; "" is the
	// user's. With LaunchOverride set and TrustHome "", nothing is
	// trusted, so tests never touch the user's files.
	TrustHome string
	// Pipeline runs productions; without it the routes that change
	// productions or tasks answer 503 and the agent socket refuses every
	// action. New sets its Starter and OnChange to this server's when they
	// are nil. Productions are created in <home>/productions, resolved.
	Pipeline *pipeline.Engine
	// Secrets encrypts tool credentials; without it the credential routes
	// answer 503.
	Secrets *secrets.Box
	// Library holds the editable roles and teams (the Pipeline's own);
	// without it the role, team and production-creating routes answer
	// 503, and readers that need a role fall back to the built-in catalog.
	Library *catalog.Library
	// Skills is the skill library in <home>/skills; without it the skill
	// routes answer 503.
	Skills *skills.Library
	// AssetsRoot is <home>/assets, the asset library's folder; "" makes
	// the asset routes answer 503.
	AssetsRoot string
	// MasterDataRoot is <home>/masterdata, where visual styles keep their
	// frames; "" makes visual-save and the frame routes answer 503.
	MasterDataRoot string
	// PersonasRoot is <home>/personas, where persona logos are kept; ""
	// makes the logo routes answer 503.
	PersonasRoot string
	// GeminiBaseURL replaces the Gemini API's address (tests); "" is the
	// real one.
	GeminiBaseURL string
	// OpenAIBaseURL replaces https://api.openai.com for openai image
	// engines without their own base URL (tests).
	OpenAIBaseURL string
	// Render owns the shared Remotion template; nil makes the render
	// actions and the Remotion setup answer 400, and new productions get
	// no remotion/ project.
	Render *render.Manager
	// Fetch finds yt-dlp and ffmpeg for the fetch action; nil answers 400
	// "yt-dlp is not installed" and reports nothing installed.
	Fetch *fetch.Tools
	// Installer installs the managed yt-dlp; nil refuses the install route.
	Installer *fetch.Installer
	// Node installs the managed Node.js that renders prefer; nil refuses
	// the Node install route.
	Node *nodeinst.Installer
	// STT transcribes audio with Gemini Transcribe; nil is the real API at
	// GeminiBaseURL.
	STT *stt.Client
	// UploadsRoot is <home>/uploads, where reference videos wait for the
	// production that takes them; "" makes the upload route answer 503 and
	// productions refuse upload tokens.
	UploadsRoot string
	// YouTube talks to Google for the owner's channel connection and
	// uploads; nil makes the YouTube routes answer 503 "YouTube is not enabled".
	YouTube *youtube.Client
	// Drive talks to Google for the owner's Google Drive archive; nil makes
	// the Drive routes answer 503.
	Drive *gdrive.Client
	// Desktop is set by the desktop app; nil (serve mode) turns the
	// onboarding off and answers the home routes 404.
	Desktop Desktop
	// Bridge is the in-process Antigravity bridge, served at /bridge/; nil
	// makes the bridge routes answer 503 "The Antigravity bridge is not
	// running.".
	Bridge Bridge
}

// SessionInfo is a session as the UI sees it.
type SessionInfo struct {
	ID        string    `json:"id"`
	ProfileID string    `json:"profileId"`
	AgentID   string    `json:"agentId"`
	Dir       string    `json:"dir"`
	State     string    `json:"state"`
	ExitCode  *int      `json:"exitCode"`
	CreatedAt time.Time `json:"createdAt"`
}

type Server struct {
	cfg    Config
	events *hub
	// accounts tracks the rests of the service key accounts (in memory).
	accounts *accountPool

	// testBeforeReproduceCheck, when set by a test, runs inside the engine
	// lock just before the re-produce check.
	testBeforeReproduceCheck func()

	// testBeforeScheduleStart, when set by a test, runs just before the
	// scheduler starts an item.
	testBeforeScheduleStart func(store.PlanItem)

	// scheduleMu guards scheduleText, the scheduler's notice for the owner.
	scheduleMu   sync.Mutex
	scheduleText string

	// mu serializes persisting sessions, so the store always ends up with
	// a session's latest state, and guards live.
	mu sync.Mutex
	// live holds the record of each session started here until it exits.
	live map[string]store.SessionRecord
	// taskOf maps a live task session to its task.
	taskOf map[string]string
	// directorOf maps a live Director session to the production it
	// directs.
	directorOf map[string]directorLive

	// dirMu serializes starting, stopping and ending Directors; it is
	// taken before mu and startMu, never while holding them.
	dirMu sync.Mutex
	// dirQueue holds what waits for each production's Director. kicks
	// holds the productions whose delivery goroutine runs (see
	// kickDirector), true when it must go once more.
	dirQueue directorQueue
	kickMu   sync.Mutex
	kicks    map[string]bool

	// changes carries task sessions' state changes to the pipeline.
	changes *changeQueue
	// ctx is cancelled by Close; pipeline calls run under it.
	ctx    context.Context
	cancel context.CancelFunc
	// startMu makes Close wait for a task session being started, and
	// StartTask see a closed server: no task session starts after Close.
	startMu sync.Mutex

	// dirtyMu guards dirty: productions whose tasks changed since their
	// last production event.
	dirtyMu sync.Mutex
	dirty   map[string]bool

	// renderSlot holds the one render running server-wide.
	renderSlot chan struct{}
	// setupMu guards setupRunning (a Remotion setup started from the API),
	// renderBusy (renders queued for or holding renderSlot) and procsClosed.
	// A setup never starts while a render is busy and the other way round:
	// setup reinstalls the node_modules every render uses.
	setupMu      sync.Mutex
	setupRunning bool
	renderBusy   int
	// procs counts renders, setups and YouTube uploads in flight. Close
	// waits for them, so their process trees (node, Chrome) are killed and
	// uploads record their end before the server exits; once procsClosed is
	// set, none starts.
	procs       sync.WaitGroup
	procsClosed bool

	// fetchSlots holds the fetch and transcribe calls running server-wide
	// (at most fetchSlotCount).
	fetchSlots chan struct{}
	// ytdlpInstalling is set, under setupMu, from the moment an install is
	// accepted until it ends.
	ytdlpInstalling bool
	// nodeInstalling is the same for the managed Node, which must not be
	// swapped while a setup or render uses it and blocks setup meanwhile.
	nodeInstalling bool

	// onboardMu serializes read-modify-write of the onboarding setting.
	onboardMu sync.Mutex

	// oauth holds the YouTube OAuth flows started by connect.
	oauth oauthStates
	// ytMu serializes the writes of YouTube accounts and their tokens: the
	// legacy migration, the OAuth callback's find, update or create (there
	// is no unique index on the channel id), and the token deletes.
	ytMu sync.Mutex

	// gdrive holds the Drive OAuth flows and the archive runs in flight.
	gdrive driveRuntime

	// janitorDone is closed once the loop deleting expired uploads has
	// stopped; nil without UploadsRoot.
	janitorDone chan struct{}

	// addrMu guards addr, the HTTP listener's host:port (see SetAddr).
	addrMu sync.Mutex
	addr   string

	// bridgeLogins holds the label and account of the Google sign-in the
	// bridge is running (see startBridgeLogin).
	bridgeLogins bridgeLogins
}

// procWaitLimit bounds how long Close waits for renders and setups to kill
// their processes, and YouTube uploads to stop, after cancelling them.
var procWaitLimit = 15 * time.Second

// beginProcLocked registers a render, setup or YouTube upload for Close to
// wait on; false once the server is closing. Call with setupMu held.
func (s *Server) beginProcLocked() bool {
	if s.procsClosed {
		return false
	}
	s.procs.Add(1)
	return true
}

// waitProcs stops new renders, Remotion setups and YouTube uploads, then
// waits (bounded) for the ones in flight, already cancelled through s.ctx, to
// finish.
func (s *Server) waitProcs() {
	s.setupMu.Lock()
	s.procsClosed = true
	s.setupMu.Unlock()
	done := make(chan struct{})
	go func() {
		s.procs.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(procWaitLimit):
		log.Printf("openace: a render, Remotion setup, or YouTube upload has not stopped after %s", procWaitLimit)
	}
}

func New(cfg Config) *Server {
	if cfg.Bin != "" && cfg.Sessions != nil {
		cfg.Sessions.Bin = cfg.Bin
	}
	s := &Server{cfg: cfg, events: newHub(), accounts: newAccountPool(), live: map[string]store.SessionRecord{},
		taskOf: map[string]string{}, directorOf: map[string]directorLive{}, dirty: map[string]bool{}, renderSlot: make(chan struct{}, 1),
		fetchSlots: make(chan struct{}, fetchSlotCount)}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	if e := cfg.Pipeline; e != nil {
		if e.Starter == nil {
			e.Starter = starter{s}
		}
		if e.OnChange == nil {
			e.OnChange = s.taskChanged
		}
		if e.OnNotice == nil {
			e.OnNotice = s.onNotice
		}
		if e.QuotaWait == nil {
			e.QuotaWait = s.quotaWait
		}
		if e.QuotaNote == nil {
			e.QuotaNote = s.quotaNote
		}
	}
	// Before anything can push to it: OnNotice may run from the first call.
	s.changes = newChangeQueue()
	go s.changes.run(s.forwardChange)
	if cfg.UploadsRoot != "" {
		s.cleanUploads(time.Now())
		s.janitorDone = make(chan struct{})
		go s.uploadJanitor()
	}
	s.startDriveWorker()
	if cfg.Store != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := s.migrateLegacyYouTube(ctx); err != nil {
			log.Printf("openace: move the YouTube connection to Social accounts: %v", err)
		}
		cancel()
	}
	return s
}

// Close stops forwarding session changes to the pipeline, cancels the
// pipeline calls in flight and stops starting task sessions (waiting for one
// being started) and the deleting of expired uploads. Call it before ending the sessions on shutdown, so their
// exits are left to Recover rather than failing their tasks, and every task
// session is one the Manager knows. It returns once the renders and
// Remotion setups in flight have killed their processes and the YouTube
// uploads in flight have recorded their end (bounded by procWaitLimit).
func (s *Server) Close() {
	s.startMu.Lock()
	s.cancel() // first, so the change in progress ends sooner
	s.startMu.Unlock()
	s.changes.close()
	s.waitProcs()
	if s.janitorDone != nil {
		<-s.janitorDone
	}
}

// Handler serves the API and the UI. Requests naming a host other than this
// machine (DNS rebinding) and state-changing requests from other origins
// are refused: a web page must not drive local agents.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/agents", s.listAgents)
	mux.HandleFunc("GET /api/profiles", s.listProfiles)
	mux.HandleFunc("POST /api/profiles", s.createProfile)
	mux.HandleFunc("PUT /api/profiles/{id}", s.updateProfile)
	mux.HandleFunc("DELETE /api/profiles/{id}", s.deleteProfile)
	mux.HandleFunc("GET /api/agents/{id}/models", s.agentModels)
	mux.HandleFunc("GET /api/sessions", s.listSessions)
	mux.HandleFunc("POST /api/sessions", s.createSession)
	mux.HandleFunc("DELETE /api/sessions/{id}", s.killSession)
	mux.HandleFunc("GET /api/sessions/{id}/term", s.term)
	mux.HandleFunc("GET /api/events", s.eventStream)
	mux.HandleFunc("GET /api/productions", s.listProductions)
	mux.HandleFunc("POST /api/productions", s.createProduction)
	mux.HandleFunc("GET /api/productions/{id}", s.getProduction)
	mux.HandleFunc("GET /api/productions/{id}/files/{path...}", s.productionFile)
	mux.HandleFunc("GET /api/tasks/{id}", s.getTask)
	mux.HandleFunc("POST /api/tasks/{id}/retry", s.retryTask)
	mux.HandleFunc("POST /api/tasks/{id}/approve", s.approveTask)
	mux.HandleFunc("GET /api/tasks/{id}/revision", s.taskRevision)
	mux.HandleFunc("POST /api/tasks/{id}/revise", s.reviseTask)
	mux.HandleFunc("POST /api/tasks/{id}/stop", s.stopTask)
	mux.HandleFunc("POST /api/tasks/{id}/answer", s.answerTask)
	mux.HandleFunc("GET /api/credentials", s.listCredentials)
	mux.HandleFunc("PUT /api/credentials/{provider}", s.putCredential)
	mux.HandleFunc("DELETE /api/credentials/{provider}", s.deleteCredential)
	mux.HandleFunc("POST /api/credentials/{provider}/accounts", s.addAccount)
	mux.HandleFunc("PATCH /api/credentials/{provider}/accounts/{id}", s.patchAccount)
	mux.HandleFunc("DELETE /api/credentials/{provider}/accounts/{id}", s.deleteAccount)
	mux.HandleFunc("PUT /api/credentials/{provider}/order", s.reorderAccounts)
	mux.HandleFunc("GET /api/settings", s.getSettings)
	mux.HandleFunc("PUT /api/settings", s.putSettings)
	for _, add := range apiRoutes {
		add(s, mux)
	}
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})
	mux.HandleFunc("GET /", s.static)
	return localOnly(http.NewCrossOriginProtection().Handler(mux))
}

// localOnly refuses requests whose Host is not a loopback name. A page on
// a name its owner points at 127.0.0.1 is same-origin to the browser, so
// only the Host header tells it apart.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackHost(r.Host) {
			writeError(w, http.StatusForbidden, "host not allowed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isLoopbackHost reports whether host (a Host header, port optional) is
// 127.0.0.1, ::1 or localhost.
func isLoopbackHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	} else {
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	}
	switch strings.ToLower(host) {
	case "127.0.0.1", "::1", "localhost":
		return true
	}
	return false
}

// SessionChanged persists sess's state and announces it on /api/events;
// a task session's change is queued for the pipeline. It is the Manager's
// onChange, so it never calls the pipeline itself: Manager.Start may report
// a change while the pipeline, holding its lock, starts a task.
func (s *Server) SessionChanged(sess *session.Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.live[sess.ID()]
	if !ok {
		return // not started by this server, or already ended
	}
	s.changedLocked(s.persistLocked(rec, sess))
}

// changedLocked hands a stored session change on: to the pipeline when it
// is a task's session, to the Director's handling when it is a Director's,
// and out of live once it exited.
func (s *Server) changedLocked(rec store.SessionRecord) {
	if task, ok := s.taskOf[rec.ID]; ok {
		s.changes.push(sessionChange{id: rec.ID, task: task, state: rec.State, exitCode: rec.ExitCode})
	}
	if d, ok := s.directorOf[rec.ID]; ok {
		if rec.State == string(session.StateWorking) {
			// It took the last delivery, if any.
			d.seenWorking, d.deliveredAt = true, time.Time{}
			s.directorOf[rec.ID] = d
		}
		s.changes.push(sessionChange{id: rec.ID, director: d.production, state: rec.State, exitCode: rec.ExitCode})
	}
	if rec.State == string(session.StateExited) {
		delete(s.live, rec.ID)
		delete(s.taskOf, rec.ID)
		delete(s.directorOf, rec.ID)
	}
}

// persistLocked writes sess's current state into rec, stores and announces
// it. Reading the state under mu means the last write is the newest state.
func (s *Server) persistLocked(rec store.SessionRecord, sess *session.Session) store.SessionRecord {
	rec.State = string(sess.State())
	if code, exited := sess.ExitCode(); exited {
		rec.ExitCode = &code
		now := time.Now().UTC()
		rec.EndedAt = &now
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.cfg.Store.PutSession(ctx, rec); err != nil {
		log.Printf("openace: save session log %s: %v", rec.ID, err)
	}
	s.events.publish("session", info(rec))
	return rec
}

func info(r store.SessionRecord) SessionInfo {
	return SessionInfo{
		ID: r.ID, ProfileID: r.ProfileID, AgentID: r.AgentID, Dir: r.Dir,
		State: r.State, ExitCode: r.ExitCode, CreatedAt: r.CreatedAt,
	}
}

// static serves the UI's files, and index.html for any path that is not
// one, so the UI can route on the client.
func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Web == nil {
		http.Error(w, "UI not built", http.StatusNotFound)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name != "" && name != "index.html" {
		if fi, err := fs.Stat(s.cfg.Web, name); err == nil && !fi.IsDir() {
			http.ServeFileFS(w, r, s.cfg.Web, name)
			return
		}
	}
	f, err := s.cfg.Web.Open("index.html")
	if err != nil {
		http.Error(w, "UI not built", http.StatusNotFound)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = io.Copy(w, f)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

const maxBody = 1 << 20

// readJSON decodes r's body into v, writing a 400 when it cannot.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "body is too large")
		} else {
			writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		}
		return false
	}
	return true
}
