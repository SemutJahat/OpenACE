package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"sync"
	"time"

	"openace/internal/gembridge"
	"openace/internal/home"
	"openace/internal/pipeline"
	"openace/internal/session"
	"openace/internal/store"
)

// stopGrace is how long a graceful StopSession waits before it kills a
// task's session: the session asked for it by reporting, and its `openace
// report` must get its reply first.
var stopGrace = 3 * time.Second

// injectTimeout bounds typing an answer into a session: the pipeline waits
// for it with its lock held.
var injectTimeout = 2 * time.Second

var errNoInput = errors.New("session does not accept input")

// submitDelay separates a typed line from its closing Enter. Written in one
// burst, a long line reads as a paste to Claude Code, whose \r then lands in
// the input box instead of submitting it.
var submitDelay = 300 * time.Millisecond

// tickEvery is how often the pipeline checks turns that ended unreported.
var tickEvery = 5 * time.Second

// starter is the pipeline's view of this server's sessions. The pipeline
// calls it with its lock held; it never calls back into the pipeline.
type starter struct{ s *Server }

// StartTask starts task t's session in its production's folder, as its
// profile's agent with prompt. Once Close began it refuses with
// pipeline.ErrUnavailable, so the task stays queued for the next start and
// no session appears that the shutdown's CloseAll would miss.
func (st starter) StartTask(t store.Task, p store.Production, prompt string) (string, error) {
	s := st.s
	s.startMu.Lock()
	defer s.startMu.Unlock()
	if s.ctx.Err() != nil {
		return "", fmt.Errorf("%w: server is shutting down", pipeline.ErrUnavailable)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	prof, err := s.cfg.Store.GetProfile(ctx, t.ProfileID)
	if errors.Is(err, store.ErrNotFound) {
		return "", errors.New("profile not found")
	}
	if err != nil {
		return "", err
	}
	if p.Dir == "" {
		return "", errors.New("the production folder does not exist yet")
	}
	// Agents see their working folder with symlinks resolved, so that is
	// the folder trusted and run in.
	dir, err := filepath.EvalSymlinks(p.Dir)
	if err != nil {
		return "", err
	}
	launch, err := s.launchFor(prof, prompt)
	if err != nil {
		return "", err
	}
	s.trustOwnDir(prof.AgentID, dir)
	rec, err := s.run(store.SessionRecord{ID: newSessionID(), ProfileID: prof.ID, AgentID: prof.AgentID, Dir: dir}, launch, runAs{task: t.ID})
	if err != nil {
		return "", err
	}
	return rec.ID, nil
}

// StopSession kills the session (SIGTERM, then SIGKILL if it is still
// running after the Manager's grace): after stopGrace with grace, else now.
// It is safe for a session that already ended.
func (st starter) StopSession(id string, grace bool) {
	mgr := st.s.cfg.Sessions
	if !grace {
		_ = mgr.Kill(id)
		return
	}
	time.AfterFunc(stopGrace, func() { _ = mgr.Kill(id) })
}

// Inject types text into the session, giving up after injectTimeout.
func (st starter) Inject(id, text string) error {
	sess, ok := st.s.cfg.Sessions.Get(id)
	if !ok {
		return errors.New("session is not running")
	}
	return writeWithin(sess.Write, []byte(text), injectTimeout)
}

// writeWithin calls write(p), returning errNoInput if it has not returned
// after d. A p ending in \r after some text is written in two parts, the
// text and then the \r after submitDelay (see submitDelay). A write that
// timed out keeps blocking in its goroutine until the session reads its
// input or ends (which closes its PTY).
func writeWithin(write func([]byte) error, p []byte, d time.Duration) error {
	done := make(chan error, 1)
	go func() {
		if n := len(p) - 1; n > 0 && p[n] == '\r' {
			if err := write(p[:n]); err != nil {
				done <- err
				return
			}
			time.Sleep(submitDelay)
			p = p[n:]
		}
		done <- write(p)
	}()
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		return errNoInput
	}
}

// SessionState returns the session's state and whether it still runs.
func (st starter) SessionState(id string) (string, bool) {
	return st.s.sessionState(id)
}

// LastOutput returns when the session last printed anything and whether it
// still runs.
func (st starter) LastOutput(id string) (time.Time, bool) {
	if id == "" {
		return time.Time{}, false
	}
	sess, ok := st.s.cfg.Sessions.Get(id)
	if !ok || sess.State() == session.StateExited {
		return time.Time{}, false
	}
	return sess.LastOutput(), true
}

// quotaWait is the pipeline's QuotaWait: a task on a Gemini (bridge)
// profile waits while every Google account that supports the profile's
// model is resting, until the earliest reset.
func (s *Server) quotaWait(t store.Task) (time.Time, bool) {
	b, prof, ok := s.bridgeProfile(t)
	if !ok {
		return time.Time{}, false
	}
	return b.WaitUntil(prof.Model)
}

// quotaNote is the pipeline's QuotaNote: for a task on a Gemini (bridge)
// profile while every Google account needs a sign-in or is blocked, the
// first account's reason. It never carries more than that text.
func (s *Server) quotaNote(t store.Task) string {
	b, _, ok := s.bridgeProfile(t)
	if !ok {
		return ""
	}
	accts := b.Accounts()
	if len(accts) == 0 {
		return ""
	}
	for _, a := range accts {
		if a.Status != gembridge.StatusNeedsSignIn && a.Status != gembridge.StatusBlocked {
			return ""
		}
	}
	first := accts[0]
	switch {
	case first.Reason != "":
		return first.Reason
	case first.Status == gembridge.StatusNeedsSignIn:
		return "Needs sign-in"
	}
	return "Blocked"
}

// bridgeProfile returns the bridge and task t's profile when the profile
// runs the Gemini (bridge) agent and a bridge is configured.
func (s *Server) bridgeProfile(t store.Task) (Bridge, store.AgentProfile, bool) {
	b := s.cfg.Bridge
	if b == nil || t.ProfileID == "" {
		return nil, store.AgentProfile{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	prof, err := s.cfg.Store.GetProfile(ctx, t.ProfileID)
	if err != nil || prof.AgentID != "gemini-bridge" {
		return nil, store.AgentProfile{}, false
	}
	return b, prof, true
}

func (s *Server) sessionState(id string) (string, bool) {
	if id == "" {
		return "", false
	}
	sess, ok := s.cfg.Sessions.Get(id)
	if !ok {
		return "", false
	}
	state := sess.State()
	return string(state), state != session.StateExited
}

// productionsRoot is <home>/productions, created, absolute and with
// symlinks resolved: the folder Claude Code is told to trust, and the
// parent of every production folder.
func productionsRoot() (string, error) {
	return resolvedDir(filepath.Join(home.Dir(), "productions"))
}

// taskChanged is the pipeline's OnChange: it announces the task and marks
// its production for a production event. It runs with the pipeline's lock
// held, so it only reads the Manager.
func (s *Server) taskChanged(t store.Task) {
	s.events.publish("task", s.taskJSON(t))
	s.dirtyMu.Lock()
	s.dirty[t.ProductionID] = true
	s.dirtyMu.Unlock()
}

// flushProductions announces each production whose tasks changed. Call it
// after every pipeline call, outside the pipeline's lock.
func (s *Server) flushProductions() {
	s.dirtyMu.Lock()
	ids := make([]string, 0, len(s.dirty))
	for id := range s.dirty {
		ids = append(ids, id)
	}
	clear(s.dirty)
	s.dirtyMu.Unlock()
	for _, id := range ids {
		ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
		p, err := s.cfg.Store.GetProduction(ctx, id)
		if err == nil {
			var pj productionJSON
			if pj, err = s.productionJSON(ctx, p); err == nil {
				s.events.publish("production", pj)
			}
		}
		cancel()
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("openace: production %s: %v", id, err)
		}
	}
}

// sessionChange is a task or Director session's stored state change, or
// (notice set) an engine notice for production director.
type sessionChange struct {
	id, task, state string
	exitCode        *int
	// director is the production of a Director session's change or of a
	// notice.
	director string
	notice   bool
	text     string
}

// forwardChange hands one session change to the pipeline, then announces
// the task: its column follows the session's state. A Director session's
// change and an engine notice go to the Director instead.
func (s *Server) forwardChange(c sessionChange) {
	switch {
	case c.notice:
		s.handleNotice(c.director, c.text)
		return
	case c.director != "":
		s.directorChanged(c)
		return
	}
	e := s.cfg.Pipeline
	if e == nil {
		return
	}
	e.SessionChanged(s.ctx, c.id, c.state, c.exitCode)
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	if t, err := s.cfg.Store.GetTask(ctx, c.task); err == nil {
		s.taskChanged(t)
	}
	s.flushProductions()
}

// changeQueue runs pushed changes one at a time, in order, on its own
// goroutine. push never blocks, so the Manager's onChange never waits on
// the pipeline.
type changeQueue struct {
	mu    sync.Mutex
	items []sessionChange
	wake  chan struct{}
	quit  chan struct{}
	done  chan struct{}
	once  sync.Once
}

func newChangeQueue() *changeQueue {
	return &changeQueue{wake: make(chan struct{}, 1), quit: make(chan struct{}), done: make(chan struct{})}
}

func (q *changeQueue) push(c sessionChange) {
	q.mu.Lock()
	q.items = append(q.items, c)
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// run calls f for each change until close.
func (q *changeQueue) run(f func(sessionChange)) {
	defer close(q.done)
	for {
		select {
		case <-q.quit:
			return
		case <-q.wake:
		}
		for {
			select {
			case <-q.quit:
				return
			default:
			}
			q.mu.Lock()
			if len(q.items) == 0 {
				q.mu.Unlock()
				break
			}
			c := q.items[0]
			q.items = q.items[1:]
			q.mu.Unlock()
			f(c)
		}
	}
}

// close stops run, waiting for the change in progress; later changes are
// dropped.
func (q *changeQueue) close() {
	q.once.Do(func() { close(q.quit) })
	<-q.done
}

// StartPipeline first marks the YouTube uploads left unfinished by the
// previous server as failed and ends the Directors whose sessions did not
// survive, always, even without a pipeline. With a pipeline it then recovers the tasks whose
// sessions were lost while no server ran and checks the pipeline every
// tickEvery until ctx ends or the returned stop is called (stop waits for the
// loop to end).
func (s *Server) StartPipeline(ctx context.Context) (stop func()) {
	// No upload survives a restart: an unfinished one never resumes.
	if _, err := s.cfg.Store.FailInterruptedUploads(ctx, errYTInterrupted); err != nil {
		log.Printf("openace: mark YouTube uploads as interrupted: %v", err)
	}
	s.recoverDirectors(ctx)
	e := s.cfg.Pipeline
	if e == nil {
		return func() {}
	}
	if err := e.Recover(ctx); err != nil {
		log.Printf("openace: restore productions: %v", err)
	}
	s.flushProductions()
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(tickEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := e.Tick(ctx); err != nil && ctx.Err() == nil {
					log.Printf("openace: tick production: %v", err)
				}
				s.flushProductions()
			}
		}
	}()
	schedDone := make(chan struct{})
	go func() {
		defer close(schedDone)
		s.runSchedule(ctx)
	}()
	return func() {
		cancel()
		<-done
		<-schedDone
	}
}
