package server

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"sync"
	"time"

	"openace/internal/home"
	"openace/internal/session"
	"openace/internal/store"
)

// stopGrace is how long StopSession waits before it kills a task's
// session: the session asked for it by reporting, and its `openace report`
// must get its reply first.
var stopGrace = 3 * time.Second

// tickEvery is how often the pipeline checks turns that ended unreported.
var tickEvery = 5 * time.Second

// starter is the pipeline's view of this server's sessions. The pipeline
// calls it with its lock held; it never calls back into the pipeline.
type starter struct{ s *Server }

// StartTask starts task t's session in its production's folder, as its
// profile's agent with prompt.
func (st starter) StartTask(t store.Task, p store.Production, prompt string) (string, error) {
	s := st.s
	// Not s.ctx: a task started while shutting down should still start.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	prof, err := s.cfg.Store.GetProfile(ctx, t.ProfileID)
	if errors.Is(err, store.ErrNotFound) {
		return "", errors.New("profil tidak ditemukan")
	}
	if err != nil {
		return "", err
	}
	if p.Dir == "" {
		return "", errors.New("folder produksi belum ada")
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
	rec, err := s.run(store.SessionRecord{ID: newSessionID(), ProfileID: prof.ID, AgentID: prof.AgentID, Dir: dir}, launch, t.ID)
	if err != nil {
		return "", err
	}
	return rec.ID, nil
}

// StopSession kills the session after stopGrace. It is safe for a session
// that already ended.
func (st starter) StopSession(id string) {
	mgr := st.s.cfg.Sessions
	time.AfterFunc(stopGrace, func() { _ = mgr.Kill(id) })
}

// Inject types text into the session.
func (st starter) Inject(id, text string) error {
	sess, ok := st.s.cfg.Sessions.Get(id)
	if !ok {
		return errors.New("sesi tidak berjalan")
	}
	return sess.Write([]byte(text))
}

// SessionState returns the session's state and whether it still runs.
func (st starter) SessionState(id string) (string, bool) {
	return st.s.sessionState(id)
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
			log.Printf("openace: produksi %s: %v", id, err)
		}
	}
}

// sessionChange is a task session's stored state change.
type sessionChange struct {
	id, task, state string
	exitCode        *int
}

// forwardChange hands one session change to the pipeline, then announces
// the task: its column follows the session's state.
func (s *Server) forwardChange(c sessionChange) {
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

// StartPipeline recovers the tasks whose sessions were lost while no server
// ran, then checks the pipeline every tickEvery until ctx ends or the
// returned stop is called (stop waits for the loop to end). Without a
// pipeline it does nothing.
func (s *Server) StartPipeline(ctx context.Context) (stop func()) {
	e := s.cfg.Pipeline
	if e == nil {
		return func() {}
	}
	if err := e.Recover(ctx); err != nil {
		log.Printf("openace: pulihkan produksi: %v", err)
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
					log.Printf("openace: tick produksi: %v", err)
				}
				s.flushProductions()
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
