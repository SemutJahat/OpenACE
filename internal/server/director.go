package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"openace/internal/agent"
	"openace/internal/catalog"
	"openace/internal/pipeline"
	"openace/internal/session"
	"openace/internal/store"
)

// A production's Director is an optional agent session outside the kanban:
// it runs in the production's folder with OPENACE_DIRECTOR set, hears the
// engine's notices and the owner's messages (typed into it while it is not
// working), talks back with `openace say` and may retry or answer the tasks
// of its own production.

const (
	// maxChatBytes bounds a chat message, the owner's or the Director's.
	maxChatBytes = 8 << 10
	// maxDelivery bounds one delivery typed into a Director session,
	// its closing \r included.
	maxDelivery = 8 << 10

	errDirectorRunning    = "Director is already running"
	errDirectorNotRunning = "Director is not running"
	errChatTooLong        = "message is too long"
)

// directorTakeWait is how long after a delivery a Director that was not
// seen working since (so may not have taken it yet) gets no other one.
var directorTakeWait = 10 * time.Second

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/productions/{id}/director", s.getDirector)
		mux.HandleFunc("POST /api/productions/{id}/director", s.postDirector)
		mux.HandleFunc("DELETE /api/productions/{id}/director", s.deleteDirector)
		mux.HandleFunc("POST /api/productions/{id}/director/messages", s.postDirectorMessage)
	})
}

// directorLive is a live Director session started here: the production it
// directs, whether the owner stopped it (it may still be exiting, but is no
// longer anyone's Director), and whether it was ever seen working: only
// then does idle mean its turn ended (before, it may still be booting).
// deliveredAt is when the last delivery was typed into it, zero once it was
// seen working after that: until then it still reads done but may not have
// taken the line yet, so the next delivery waits (see directorTakeWait).
type directorLive struct {
	production  string
	stopped     bool
	seenWorking bool
	deliveredAt time.Time
}

// directorDeliverable reports whether a Director session in state may be
// typed into: done always, idle only once it has been seen working.
func directorDeliverable(state session.State, seenWorking bool) bool {
	return state == session.StateDone || (state == session.StateIdle && seenWorking)
}

// liveDirectorLocked returns the session directing production pid. Call
// with mu held.
func (s *Server) liveDirectorLocked(pid string) (string, bool) {
	for sid, d := range s.directorOf {
		if d.production == pid && !d.stopped {
			return sid, true
		}
	}
	return "", false
}

func (s *Server) liveDirector(pid string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.liveDirectorLocked(pid)
}

// directorFor returns the production session sid directs, if it is a live
// Director.
func (s *Server) directorFor(sid string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.directorOf[sid]
	if !ok || d.stopped {
		return "", false
	}
	return d.production, true
}

// directorItem is one queued line for a Director: an engine notice, or the
// owner's message when owner is set.
type directorItem struct {
	owner bool
	text  string
}

// line is the item as typed: its prefix, every newline or other control
// character a space (an agent's note must not send keys to the Director),
// and the prefixes inside its text in parentheses (a worker's note must not
// pass for the owner's message).
func (it directorItem) line() string {
	prefix := "[OpenACE] "
	if it.owner {
		prefix = "[Owner] "
	}
	return prefix + prefixMasks.Replace(oneLine(it.text))
}

var prefixMasks = strings.NewReplacer("[Owner]", "(Owner)", "[OpenACE]", "(OpenACE)", "[Pemilik]", "(Pemilik)")

// oneLine is text typed as one line: \r\n, and then every newline or
// other control character, a space, so it sends no keys to a terminal.
func oneLine(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
}

// directorQueue holds, per production, what waits for its Director. Its
// zero value is ready. It keeps at most maxDelivery bytes per production,
// counting the oldest items it dropped.
type directorQueue struct {
	mu    sync.Mutex
	items map[string][]string // production -> lines, oldest first
	lost  map[string]int      // production -> lines dropped
}

func (q *directorQueue) push(pid string, it directorItem) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.items == nil {
		q.items, q.lost = map[string][]string{}, map[string]int{}
	}
	lines := append(q.items[pid], it.line())
	size := -1
	for _, l := range lines {
		size += len(l) + 1
	}
	for len(lines) > 1 && size > maxDelivery {
		size -= len(lines[0]) + 1
		lines = lines[1:]
		q.lost[pid]++
	}
	q.items[pid] = lines
}

// take empties pid's queue and returns it as one delivery (see
// deliveryText); "" when nothing waits.
func (q *directorQueue) take(pid string) string {
	q.mu.Lock()
	lines, lost := q.items[pid], q.lost[pid]
	delete(q.items, pid)
	delete(q.lost, pid)
	q.mu.Unlock()
	if len(lines) == 0 {
		return ""
	}
	return deliveryText(lines, lost)
}

// drop forgets pid's queue.
func (q *directorQueue) drop(pid string) {
	q.mu.Lock()
	delete(q.items, pid)
	delete(q.lost, pid)
	q.mu.Unlock()
}

// deliveryText joins lines with spaces and ends them with \r, in at most
// maxDelivery bytes: the oldest lines are dropped to fit, and when any was
// (here or before, lost), the delivery opens with how many. A last line
// too long on its own is cut, ending with "…" so the cut shows.
func deliveryText(lines []string, lost int) string {
	size := func() int {
		n := 1 // \r
		for _, l := range lines {
			n += len(l) + 1
		}
		n-- // no space before the first
		if lost > 0 {
			n += len(leadIn(lost)) + 1
		}
		return n
	}
	for len(lines) > 1 && size() > maxDelivery {
		lines = lines[1:]
		lost++
	}
	if over := size() - maxDelivery; over > 0 {
		const mark = "…"
		last := lines[0]
		cut := len(last) - over - len(mark)
		for cut > 0 && !utf8.RuneStart(last[cut]) {
			cut--
		}
		lines = []string{last[:max(cut, 0)] + mark}
	}
	text := strings.Join(lines, " ")
	if lost > 0 {
		text = leadIn(lost) + " " + text
	}
	return text + "\r"
}

func leadIn(n int) string {
	return fmt.Sprintf("[OpenACE] (%d older notices skipped)", n)
}

// enqueueDirector queues it for pid's Director and delivers at once when the
// Director may take it. Without a live Director the item is dropped.
func (s *Server) enqueueDirector(pid string, it directorItem) {
	if _, ok := s.liveDirector(pid); !ok {
		return
	}
	s.dirQueue.push(pid, it)
	s.kickDirector(pid)
}

// kickDirector runs deliverDirector for pid on a goroutine of its own, so a
// Director slow to read its input never holds up the caller (the changes
// goroutine, an HTTP handler, a timer). One runs per production at a time;
// a kick while it runs makes it go once more.
func (s *Server) kickDirector(pid string) {
	if s.ctx.Err() != nil {
		return
	}
	s.kickMu.Lock()
	if _, running := s.kicks[pid]; running {
		s.kicks[pid] = true
		s.kickMu.Unlock()
		return
	}
	if s.kicks == nil {
		s.kicks = map[string]bool{}
	}
	s.kicks[pid] = false
	s.kickMu.Unlock()
	go func() {
		for {
			s.deliverDirector(pid)
			s.kickMu.Lock()
			if !s.kicks[pid] {
				delete(s.kicks, pid)
				s.kickMu.Unlock()
				return
			}
			s.kicks[pid] = false
			s.kickMu.Unlock()
		}
	}()
}

// deliverDirector types everything queued for pid's Director into its
// session, when that session is done, or idle after having worked (see
// directorDeliverable), and has been seen working since the last delivery
// or that delivery is directorTakeWait old; otherwise the queue waits for
// the session's next change or that wait's end. Only kickDirector calls it.
func (s *Server) deliverDirector(pid string) {
	s.mu.Lock()
	sid, ok := s.liveDirectorLocked(pid)
	d := s.directorOf[sid]
	s.mu.Unlock()
	if !ok {
		s.dirQueue.drop(pid)
		return
	}
	sess, ok := s.cfg.Sessions.Get(sid)
	if !ok {
		return
	}
	if !directorDeliverable(sess.State(), d.seenWorking) {
		return
	}
	if !d.deliveredAt.IsZero() && time.Since(d.deliveredAt) < directorTakeWait {
		return // the last delivery's timer kicks again
	}
	text := s.dirQueue.take(pid)
	if text == "" {
		return
	}
	s.mu.Lock()
	if d, ok := s.directorOf[sid]; ok {
		d.deliveredAt = time.Now()
		s.directorOf[sid] = d
	}
	s.mu.Unlock()
	time.AfterFunc(directorTakeWait, func() { s.kickDirector(pid) })
	if err := writeWithin(sess.Write, []byte(text), injectTimeout); err != nil {
		log.Printf("openace: send to Director of production %s: %v", pid, err)
	}
}

// onNotice is the engine's OnNotice. The engine's lock is held, so it only
// queues the notice for the changes goroutine (handleNotice).
func (s *Server) onNotice(pid, text string) {
	s.changes.push(sessionChange{director: pid, notice: true, text: text})
}

// handleNotice keeps an engine notice as a system message and hands it to
// the production's Director.
func (s *Server) handleNotice(pid, text string) {
	s.addChat(pid, "system", text)
	s.enqueueDirector(pid, directorItem{text: text})
}

// directorChanged handles a Director session's change: it delivers the
// queue once the session is done or idle, and ends the Director once the
// session exited.
func (s *Server) directorChanged(c sessionChange) {
	switch session.State(c.state) {
	case session.StateDone, session.StateIdle:
		s.kickDirector(c.director)
	case session.StateExited:
		s.directorExited(c.director, c.id)
	}
}

// directorExited ends production pid's Director whose session sid exited,
// unless another session directs it by now. The director event goes out
// only when this ends it (a stop already announced the end); the system
// message "Director stopped" is stored once per session, here.
func (s *Server) directorExited(pid, sid string) {
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	s.dirMu.Lock()
	d, err := s.cfg.Store.GetDirector(ctx, pid)
	if err != nil || d.SessionID != sid {
		s.dirMu.Unlock()
		return
	}
	wasEnded := d.Ended
	if !wasEnded {
		if err := s.cfg.Store.SetDirectorEnded(ctx, pid); err != nil {
			log.Printf("openace: Director of production %s: %v", pid, err)
		}
		d.Ended = true
	}
	s.dirQueue.drop(pid)
	s.dirMu.Unlock()
	if !wasEnded {
		s.events.publish("director", s.directorEvent(d))
	}
	s.addChat(pid, "system", "Director stopped")
}

// addChat stores and announces a chat message.
func (s *Server) addChat(pid, author, text string) (store.ChatMessage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m, err := s.cfg.Store.AddChatMessage(ctx, store.ChatMessage{ProductionID: pid, Author: author, Text: text})
	if err != nil {
		log.Printf("openace: save chat of production %s: %v", pid, err)
		return store.ChatMessage{}, err
	}
	s.events.publish("chat", toChatJSON(m))
	return m, nil
}

type chatJSON struct {
	ID           string    `json:"id"`
	ProductionID string    `json:"productionId"`
	Author       string    `json:"author"`
	Text         string    `json:"text"`
	At           time.Time `json:"at"`
}

func toChatJSON(m store.ChatMessage) chatJSON {
	return chatJSON{ID: m.ID, ProductionID: m.ProductionID, Author: m.Author, Text: m.Text, At: m.At}
}

// directorEventJSON is a production's Director as /api/events announces it.
type directorEventJSON struct {
	ProductionID string     `json:"productionId"`
	State        string     `json:"state"` // none, running or ended
	SessionID    string     `json:"sessionId"`
	ProfileID    string     `json:"profileId"`
	StartedAt    *time.Time `json:"startedAt"`
}

// directorEvent is d with its state: running while its session is the
// production's live Director.
func (s *Server) directorEvent(d store.Director) directorEventJSON {
	state := "ended"
	if sid, ok := s.liveDirector(d.ProductionID); ok && !d.Ended && sid == d.SessionID {
		state = "running"
	}
	at := d.StartedAt
	return directorEventJSON{ProductionID: d.ProductionID, State: state, SessionID: d.SessionID, ProfileID: d.ProfileID, StartedAt: &at}
}

type directorJSON struct {
	State     string     `json:"state"`
	SessionID string     `json:"sessionId"`
	ProfileID string     `json:"profileId"`
	StartedAt *time.Time `json:"startedAt"`
	Messages  []chatJSON `json:"messages"`
}

// directorJSON is production pid's Director with its last chat messages.
func (s *Server) directorJSON(ctx context.Context, pid string) (directorJSON, error) {
	out := directorJSON{State: "none"}
	d, err := s.cfg.Store.GetDirector(ctx, pid)
	switch {
	case err == nil:
		ev := s.directorEvent(d)
		out.State, out.SessionID, out.ProfileID, out.StartedAt = ev.State, ev.SessionID, ev.ProfileID, ev.StartedAt
	case !errors.Is(err, store.ErrNotFound):
		return directorJSON{}, err
	}
	msgs, err := s.cfg.Store.ListChatMessages(ctx, pid, 0)
	if err != nil {
		return directorJSON{}, err
	}
	out.Messages = make([]chatJSON, 0, len(msgs))
	for _, m := range msgs {
		out.Messages = append(out.Messages, toChatJSON(m))
	}
	return out, nil
}

var errDirectorBusy = errors.New(errDirectorRunning)

// startDirector starts production pid's Director as profile profileID.
// Errors: store.ErrNotFound (no production), errDirectorBusy, badInput (fit
// for the owner), pipeline.ErrUnavailable once the server is closing.
func (s *Server) startDirector(ctx context.Context, pid, profileID string) (store.Director, error) {
	s.dirMu.Lock()
	defer s.dirMu.Unlock()
	p, err := s.cfg.Store.GetProduction(ctx, pid)
	if err != nil {
		return store.Director{}, err
	}
	if _, ok := s.liveDirector(pid); ok {
		return store.Director{}, errDirectorBusy
	}
	prof, err := s.cfg.Store.GetProfile(ctx, strings.TrimSpace(profileID))
	if errors.Is(err, store.ErrNotFound) {
		return store.Director{}, badInput{"profile not found"}
	}
	if err != nil {
		return store.Director{}, err
	}
	if s.cfg.Library == nil {
		return store.Director{}, badInput{errNoLibrary}
	}
	role, err := s.cfg.Library.Role(ctx, "director")
	if errors.Is(err, catalog.ErrNotFound) || errors.Is(err, store.ErrNotFound) {
		return store.Director{}, badInput{"director role not found"}
	}
	if err != nil {
		return store.Director{}, err
	}
	tasks, err := s.cfg.Store.ListTasks(ctx, pid)
	if err != nil {
		return store.Director{}, err
	}
	stageOf := make(map[string]string, len(tasks))
	for _, t := range tasks {
		stageOf[t.ID] = t.StageID
	}
	stages := make([]catalog.StageInfo, 0, len(tasks))
	for _, t := range tasks {
		after := make([]string, 0, len(t.DependsOn))
		for _, dep := range t.DependsOn {
			after = append(after, stageOf[dep])
		}
		stages = append(stages, catalog.StageInfo{ID: t.StageID, Role: t.RoleID, RoleName: s.roleName(t.RoleID), After: after})
	}
	if p.Dir == "" {
		return store.Director{}, badInput{"the production folder does not exist yet"}
	}
	dir, err := filepath.EvalSymlinks(p.Dir)
	if err != nil {
		return store.Director{}, err
	}
	launch, err := s.launchFor(prof, catalog.DirectorPrompt(catalog.DirectorInput{Role: role, Production: p, Stages: stages}))
	if err != nil {
		return store.Director{}, badInput{err.Error()}
	}
	rec, err := s.runDirector(store.SessionRecord{ID: newSessionID(), ProfileID: prof.ID, AgentID: prof.AgentID, Dir: dir}, launch, pid)
	if err != nil {
		return store.Director{}, err
	}
	d := store.Director{ProductionID: pid, SessionID: rec.ID, ProfileID: prof.ID, StartedAt: time.Now().UTC()}
	if err := s.cfg.Store.PutDirector(ctx, d); err != nil {
		_ = s.cfg.Sessions.Kill(rec.ID)
		return store.Director{}, err
	}
	s.events.publish("director", s.directorEvent(d))
	return d, nil
}

// runDirector is run for a Director session, refused once Close began so
// no session starts that the shutdown's CloseAll would miss.
func (s *Server) runDirector(rec store.SessionRecord, launch agent.Launch, pid string) (store.SessionRecord, error) {
	s.startMu.Lock()
	defer s.startMu.Unlock()
	if s.ctx.Err() != nil {
		return store.SessionRecord{}, fmt.Errorf("%w: server is shutting down", pipeline.ErrUnavailable)
	}
	s.trustOwnDir(rec.AgentID, rec.Dir)
	rec, err := s.run(rec, launch, runAs{director: pid})
	if err != nil {
		return store.SessionRecord{}, badInput{err.Error()}
	}
	return rec, nil
}

// stopDirector kills production pid's Director session at once and marks
// the Director ended; it is fine when none runs.
func (s *Server) stopDirector(ctx context.Context, pid string) error {
	s.dirMu.Lock()
	defer s.dirMu.Unlock()
	if _, err := s.cfg.Store.GetProduction(ctx, pid); err != nil {
		return err
	}
	s.mu.Lock()
	sid, live := s.liveDirectorLocked(pid)
	if live {
		d := s.directorOf[sid]
		d.stopped = true
		s.directorOf[sid] = d
	}
	s.mu.Unlock()
	s.dirQueue.drop(pid)
	if live {
		(starter{s}).StopSession(sid, false)
	}
	d, err := s.cfg.Store.GetDirector(ctx, pid)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !d.Ended {
		if err := s.cfg.Store.SetDirectorEnded(ctx, pid); err != nil {
			return err
		}
		d.Ended = true
		s.events.publish("director", s.directorEvent(d))
	}
	return nil
}

// recoverDirectors marks ended every Director whose session is not a live
// Director of this server: sessions do not outlive the server that ran them.
func (s *Server) recoverDirectors(ctx context.Context) {
	s.dirMu.Lock()
	defer s.dirMu.Unlock()
	ds, err := s.cfg.Store.ListDirectors(ctx)
	if err != nil {
		log.Printf("openace: restore Director: %v", err)
		return
	}
	for _, d := range ds {
		if d.Ended {
			continue
		}
		if pid, ok := s.directorFor(d.SessionID); ok && pid == d.ProductionID {
			continue
		}
		if err := s.cfg.Store.SetDirectorEnded(ctx, d.ProductionID); err != nil {
			log.Printf("openace: restore Director of production %s: %v", d.ProductionID, err)
		}
	}
}

// writeDirectorError answers a failed Director route.
func writeDirectorError(w http.ResponseWriter, err error) {
	var bad badInput
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "production not found")
	case errors.Is(err, errDirectorBusy):
		writeError(w, http.StatusConflict, errDirectorRunning)
	case errors.As(err, &bad):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, pipeline.ErrUnavailable):
		writeError(w, http.StatusServiceUnavailable, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

// productionOr404 checks production id exists, writing 404 when not.
func (s *Server) productionOr404(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if _, err := s.cfg.Store.GetProduction(r.Context(), id); err != nil {
		writeDirectorError(w, err)
		return "", false
	}
	return id, true
}

func (s *Server) getDirector(w http.ResponseWriter, r *http.Request) {
	pid, ok := s.productionOr404(w, r)
	if !ok {
		return
	}
	out, err := s.directorJSON(r.Context(), pid)
	if err != nil {
		writeDirectorError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) postDirector(w http.ResponseWriter, r *http.Request) {
	if s.pipelineOr503(w) == nil {
		return
	}
	var req struct {
		ProfileID string `json:"profileId"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	pid := r.PathValue("id")
	if _, err := s.startDirector(r.Context(), pid, req.ProfileID); err != nil {
		writeDirectorError(w, err)
		return
	}
	out, err := s.directorJSON(r.Context(), pid)
	if err != nil {
		writeDirectorError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) deleteDirector(w http.ResponseWriter, r *http.Request) {
	if err := s.stopDirector(r.Context(), r.PathValue("id")); err != nil {
		writeDirectorError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// cleanChat checks a chat message: not blank, at most maxChatBytes.
func cleanChat(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", badInput{"message is empty"}
	}
	if len(text) > maxChatBytes {
		return "", badInput{errChatTooLong}
	}
	return text, nil
}

// postDirectorMessage is the owner writing to the production's Director:
// stored, announced, then typed into the Director once it is not working.
func (s *Server) postDirectorMessage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	pid, ok := s.productionOr404(w, r)
	if !ok {
		return
	}
	text, err := cleanChat(req.Text)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, ok := s.liveDirector(pid); !ok {
		writeError(w, http.StatusConflict, errDirectorNotRunning)
		return
	}
	m, err := s.addChat(pid, "owner", text)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.enqueueDirector(pid, directorItem{owner: true, text: text})
	writeJSON(w, http.StatusCreated, toChatJSON(m))
}

// directorActions are the agent actions only a Director may call.
var directorActions = map[string]func(s *Server, w http.ResponseWriter, r *http.Request, b agentBody){
	"say":             (*Server).directorSay,
	"director-status": (*Server).directorStatus,
	"director-retry":  (*Server).directorRetry,
	"director-answer": (*Server).directorAnswer,
}

// directorAction serves the agent actions of a Director session, already
// authenticated: b.Production must be the production it directs. It
// reports whether it answered; a Director session gets 403 for any action
// that is not a Director's, and any other session 403 for a Director's.
func (s *Server) directorAction(w http.ResponseWriter, r *http.Request, b agentBody) bool {
	act, isDirectorAction := directorActions[r.PathValue("action")]
	pid, isDirector := s.directorFor(b.Session)
	if !isDirectorAction && !isDirector {
		return false // a task's action, checked as before
	}
	if !isDirectorAction || !isDirector || b.Production == "" || pid != b.Production {
		writeError(w, http.StatusForbidden, errAgentAuth)
		return true
	}
	act(s, w, r, b)
	return true
}

func (s *Server) directorSay(w http.ResponseWriter, r *http.Request, b agentBody) {
	text, err := cleanChat(b.Text)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	_, err = s.addChat(b.Production, "director", text)
	s.agentDone(w, err, nil)
}

type directorTaskJSON struct {
	Stage            string `json:"stage"`
	Role             string `json:"role"`
	RoleName         string `json:"roleName"`
	Status           string `json:"status"`
	Note             string `json:"note"`
	Question         string `json:"question"`
	Attempt          int    `json:"attempt"`
	AwaitingApproval bool   `json:"awaitingApproval"`
	PendingReview    string `json:"pendingReview"`
}

func (s *Server) directorStatus(w http.ResponseWriter, r *http.Request, b agentBody) {
	ctx := r.Context()
	p, err := s.cfg.Store.GetProduction(ctx, b.Production)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	tasks, err := s.cfg.Store.ListTasks(ctx, p.ID)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	out := make([]directorTaskJSON, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, directorTaskJSON{Stage: t.StageID, Role: t.RoleID, RoleName: s.roleName(t.RoleID), Status: t.Status,
			Note: t.Note, Question: t.Question, Attempt: t.Attempt, AwaitingApproval: t.AwaitingApproval,
			PendingReview: t.PendingReview})
	}
	s.agentDone(w, nil, map[string]any{
		"production": map[string]string{"title": p.Title, "status": p.Status},
		"tasks":      out,
	})
}

// stageTask is the task of stage in production pid.
func (s *Server) stageTask(ctx context.Context, pid, stage string) (store.Task, error) {
	tasks, err := s.cfg.Store.ListTasks(ctx, pid)
	if err != nil {
		return store.Task{}, err
	}
	for _, t := range tasks {
		if t.StageID == stage {
			return t, nil
		}
	}
	return store.Task{}, badInput{"unknown stage: " + stage}
}

func (s *Server) directorRetry(w http.ResponseWriter, r *http.Request, b agentBody) {
	note := strings.TrimSpace(b.Note)
	if len(note) > pipeline.MaxAnswerBytes {
		s.agentDone(w, badInput{"note is too long"}, nil)
		return
	}
	if note != "" {
		note = "Note from the Director:\n" + note
	}
	t, err := s.stageTask(r.Context(), b.Production, strings.TrimSpace(b.Stage))
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	err = s.cfg.Pipeline.RetryWithNote(r.Context(), t.ID, "", note)
	s.flushProductions()
	s.agentDone(w, err, nil)
}

func (s *Server) directorAnswer(w http.ResponseWriter, r *http.Request, b agentBody) {
	t, err := s.stageTask(r.Context(), b.Production, strings.TrimSpace(b.Stage))
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	// An agent's answer must not drive the worker's terminal either.
	err = s.cfg.Pipeline.AnswerAs(r.Context(), t.ID, oneLine(b.Text), "Director")
	s.flushProductions()
	s.agentDone(w, err, nil)
}
