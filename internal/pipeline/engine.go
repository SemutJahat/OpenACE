// Package pipeline is the deterministic production engine: it derives tasks
// from a flow template, starts agent sessions in DAG order, and decides when a
// task is done from the agent's report and the required artifacts.
package pipeline

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"openace/internal/catalog"
	"openace/internal/store"
)

// Task statuses (stored).
const (
	StatusBacklog  = "backlog"
	StatusQueued   = "queued"
	StatusRunning  = "running"
	StatusNeedsYou = "needs_you"
	StatusDone     = "done"
	StatusFailed   = "failed"
)

// Production statuses.
const (
	ProductionActive = "active"
	ProductionDone   = "done"
	ProductionFailed = "failed" // only when creating the folder or tasks failed
)

// Notes the engine writes on a task.
const (
	noteMissingArtifacts = "artefak wajib belum ada: "
	noteTurnDone         = "giliran selesai tanpa laporan"
	noteExited           = "sesi berakhir tanpa laporan"
	noteExitedWaiting    = "sesi berakhir"
	noteStopped          = "dihentikan pemilik"
	noteLost             = "sesi hilang saat server mati"
	noteStartFailed      = "gagal memulai sesi: "
)

// MaxAnswerBytes is the longest answer the owner may type into a session.
const MaxAnswerBytes = 8 << 10

const (
	defaultMaxParallel = 3
	// turnDoneGrace is how long a running task's session may sit in "done"
	// without a report before the task needs the owner.
	turnDoneGrace = 30 * time.Second
)

// Errors returned by the engine. An unknown task ID returns store.ErrNotFound.
var (
	ErrForbidden  = errors.New("sesi ini bukan sesi aktif tugas tersebut")
	ErrConflict   = errors.New("status tugas tidak mengizinkan aksi ini")
	ErrBadOutcome = errors.New("outcome tidak sah")
	ErrBadInput   = errors.New("input tidak valid")
	// ErrUnavailable is returned (wrapped) by a Starter that no longer starts
	// sessions, e.g. while the server shuts down. The task stays queued, so
	// the next Schedule (or Recover at the next start) picks it up.
	ErrUnavailable = errors.New("sesi baru tidak bisa dimulai sekarang")
)

// outcomeLabels are the valid report outcomes, with the label shown to the owner.
var outcomeLabels = map[string]string{"done": "Selesai", "partly": "Sebagian", "nothing": "Tidak ada hasil",
	"blocked": "Terhambat", "refused": "Ditolak", "failed": "Gagal"}

// statusLabels are the task statuses as the owner reads them in the history.
var statusLabels = map[string]string{StatusBacklog: "Backlog", StatusQueued: "Antre", StatusRunning: "Dikerjakan",
	StatusNeedsYou: "Butuh kamu", StatusDone: "Selesai", StatusFailed: "Gagal"}

// productionSubdirs are created in every production folder.
var productionSubdirs = []string{"assets", "source", "research", "script", "design", "audio", "remotion", "renders", "export"}

// Starter is the engine's view of the session manager. Its methods are called
// while the engine mutex is held, so they must never call back into Engine
// nor block for long.
type Starter interface {
	// StartTask starts the task's session. An error wrapping ErrUnavailable
	// leaves the task queued; any other error makes it need the owner.
	StartTask(t store.Task, p store.Production, prompt string) (sessionID string, err error)
	// StopSession ends a session. With grace it waits a little first (the
	// session reported and must get its reply); without, it kills now.
	StopSession(sessionID string, grace bool)
	Inject(sessionID, text string) error
	SessionState(sessionID string) (state string, alive bool)
}

// Engine runs productions. All public methods are safe for concurrent use;
// they share one mutex.
type Engine struct {
	Store *store.Store
	// Library holds the roles and teams; required. Tasks read their role
	// from it when they start, so an edited role applies to the next start.
	Library *catalog.Library
	// SkillInfo returns a skill's description, ok false when the skill no
	// longer exists; nil lists the role's skill names without descriptions.
	SkillInfo   func(name string) (description string, ok bool)
	Starter     Starter
	MaxParallel int              // running tasks across all productions; 0 means 3
	Now         func() time.Time // nil means time.Now
	OnChange    func(store.Task) // called after every stored task change, mutex held
	mu          sync.Mutex
	doneSince   map[string]time.Time // session ID -> when its turn ended (done, or idle after working)
	seenWorking map[string]bool      // sessions seen "working"; only then does idle mean turn ended
	toolCalls   map[string]int       // session ID -> tool calls (tts, image...) in progress
}

// NewProduction is the input of Engine.NewProduction.
type NewProduction struct {
	Title, Brief, TeamID, Language string
	ImageEngine                    string // image engine for the whole production; "" picks per role
	Platforms                      []string
	SourceURLs                     []string          // reference video links, already checked
	SourceVideos                   []string          // uploaded reference videos' paths in the folder, placed by Prepare
	Roles                          map[string]string // role ID -> profile ID
	Root                           string            // <home>/productions, absolute and symlink-resolved
	// Prepare, when set, runs once the production's folder and record
	// exist and before its tasks are created, with the engine's lock held:
	// it must not call the Engine. An error fails the production.
	Prepare func(ctx context.Context, p store.Production) error
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

func (e *Engine) maxParallel() int {
	if e.MaxParallel > 0 {
		return e.MaxParallel
	}
	return defaultMaxParallel
}

// save stores t, records an event when kind is set, and publishes the change.
func (e *Engine) save(ctx context.Context, t store.Task, kind, text string) error {
	if err := e.Store.UpdateTask(ctx, t); err != nil {
		return err
	}
	if kind != "" {
		if err := e.Store.AddTaskEvent(ctx, store.TaskEvent{TaskID: t.ID, Kind: kind, Text: text, At: e.now()}); err != nil {
			return err
		}
	}
	e.changed(t)
	return nil
}

func (e *Engine) changed(t store.Task) {
	if e.OnChange != nil {
		e.OnChange(t)
	}
}

// labelText is label, then ": note" when there is a note.
func labelText(label, note string) string {
	if note == "" {
		return label
	}
	return label + ": " + note
}

// statusText is a status event's text: the status as the owner reads it.
func statusText(status, note string) string {
	label, ok := statusLabels[status]
	if !ok {
		label = status
	}
	return labelText(label, note)
}

// sessionEndNoted reports whether a needs_you task's note already says its
// session ended.
func sessionEndNoted(note string) bool {
	return strings.HasSuffix(note, noteExitedWaiting) || strings.HasSuffix(note, noteLost)
}

// addNote appends extra to note.
func addNote(note, extra string) string {
	if note == "" {
		return extra
	}
	return note + "; " + extra
}

// role returns role id from the Library.
func (e *Engine) role(ctx context.Context, id string) (catalog.Role, error) {
	if e.Library == nil {
		return catalog.Role{}, errNoLibrary
	}
	return e.Library.Role(ctx, id)
}

var errNoLibrary = errors.New("perpustakaan peran belum dipasang")

// NewProduction creates the production folder and record, runs in.Prepare,
// derives one task per stage of the team as it is now, and schedules. Later
// edits to the team never touch the production. It rejects unknown teams,
// teams without stages and roles without a profile before touching disk or
// the database.
func (e *Engine) NewProduction(ctx context.Context, in NewProduction) (store.Production, []store.Task, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Library == nil {
		return store.Production{}, nil, errNoLibrary
	}
	tpl, err := e.Library.Team(ctx, in.TeamID)
	if errors.Is(err, catalog.ErrNotFound) {
		return store.Production{}, nil, fmt.Errorf("%w: team tidak dikenal: %s", ErrBadInput, in.TeamID)
	}
	if err != nil {
		return store.Production{}, nil, err
	}
	if len(tpl.Stages) == 0 {
		return store.Production{}, nil, fmt.Errorf("%w: team %s belum punya tahap", ErrBadInput, tpl.ID)
	}
	var lookupErr error
	roleExists := func(id string) bool {
		_, err := e.Library.Role(ctx, id)
		if err != nil && !errors.Is(err, catalog.ErrNotFound) {
			lookupErr = err
		}
		return err == nil
	}
	if err := tpl.Validate(roleExists); err != nil {
		if lookupErr != nil {
			return store.Production{}, nil, lookupErr
		}
		return store.Production{}, nil, fmt.Errorf("%w: %v", ErrBadInput, err)
	}
	for _, s := range tpl.Stages {
		if in.Roles[s.Role] == "" {
			return store.Production{}, nil, fmt.Errorf("%w: peran %s belum punya profil", ErrBadInput, s.Role)
		}
	}
	if in.Root == "" || !filepath.IsAbs(in.Root) {
		return store.Production{}, nil, errors.New("folder produksi tidak valid")
	}
	if err := os.MkdirAll(in.Root, 0o755); err != nil {
		return store.Production{}, nil, err
	}

	// TemplateID keeps the team's ID: team IDs match the Plan 2 templates.
	p, err := e.Store.CreateProduction(ctx, store.Production{Title: in.Title, Brief: in.Brief, TemplateID: tpl.ID,
		Language: in.Language, Status: ProductionActive, Platforms: in.Platforms, Roles: in.Roles, ImageEngine: in.ImageEngine,
		SourceURLs: in.SourceURLs, SourceVideos: in.SourceVideos})
	if err != nil {
		return store.Production{}, nil, err
	}
	// The folder is named after the ID, which only exists now.
	p.Dir = filepath.Join(in.Root, p.ID)
	fail := func(err error) (store.Production, []store.Task, error) {
		os.RemoveAll(p.Dir)
		e.Store.SetProductionStatus(ctx, p.ID, ProductionFailed)
		return store.Production{}, nil, err
	}
	if err := writeProductionFolder(p); err != nil {
		return fail(err)
	}
	if err := e.Store.SetProductionDir(ctx, p.ID, p.Dir); err != nil {
		return fail(err)
	}
	if in.Prepare != nil {
		if err := in.Prepare(ctx, p); err != nil {
			return fail(err)
		}
	}

	in2 := make([]store.Task, len(tpl.Stages))
	for i, s := range tpl.Stages {
		var deps []string
		if len(s.After) > 0 {
			deps = append([]string(nil), s.After...)
		}
		in2[i] = store.Task{ProductionID: p.ID, StageID: s.ID, RoleID: s.Role, ProfileID: in.Roles[s.Role],
			Status: StatusBacklog, DependsOn: deps, Attempt: 1}
	}
	created, err := e.Store.CreateTasks(ctx, in2)
	if err != nil {
		return fail(err)
	}
	for _, t := range created {
		e.changed(t)
	}
	if err := e.schedule(ctx); err != nil {
		return p, created, err
	}
	tasks, err := e.Store.ListTasks(ctx, p.ID)
	if err != nil {
		return p, created, err
	}
	return p, tasks, nil
}

func writeProductionFolder(p store.Production) error {
	if err := os.Mkdir(p.Dir, 0o755); err != nil {
		return err
	}
	for _, d := range productionSubdirs {
		if err := os.Mkdir(filepath.Join(p.Dir, d), 0o755); err != nil {
			return err
		}
	}
	brief := fmt.Sprintf("# %s\n\n%s\n", p.Title, strings.TrimSpace(p.Brief))
	instr := catalog.ProductionInstructions(p)
	files := map[string]string{"brief.md": brief, "CLAUDE.md": instr, "AGENTS.md": instr}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(p.Dir, name), []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// Schedule promotes backlog tasks whose dependencies are done, starts queued
// tasks (oldest first) while fewer than MaxParallel run, and marks productions
// whose tasks are all done as done.
func (e *Engine) Schedule(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.schedule(ctx)
}

func (e *Engine) schedule(ctx context.Context) error {
	backlog, err := e.Store.ListTasksByStatus(ctx, StatusBacklog)
	if err != nil {
		return err
	}
	for _, t := range backlog {
		ready, err := e.depsDone(ctx, t)
		if err != nil {
			return err
		}
		if !ready {
			continue
		}
		t.Status = StatusQueued
		if err := e.save(ctx, t, "status", statusText(StatusQueued, "")); err != nil {
			return err
		}
	}

	running, err := e.Store.ListTasksByStatus(ctx, StatusRunning)
	if err != nil {
		return err
	}
	n := len(running)
	queued, err := e.Store.ListTasksByStatus(ctx, StatusQueued)
	if err != nil {
		return err
	}
	for _, t := range queued {
		if n >= e.maxParallel() {
			break
		}
		started, err := e.start(ctx, t)
		if err != nil {
			return err
		}
		if started {
			n++
		}
	}
	return e.finishProductions(ctx)
}

func (e *Engine) depsDone(ctx context.Context, t store.Task) (bool, error) {
	for _, id := range t.DependsOn {
		d, err := e.Store.GetTask(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if d.Status != StatusDone {
			return false, nil
		}
	}
	return true, nil
}

// start launches a queued task. A launch failure is not an error: the task
// needs the owner, with the error in its note, or stays queued when the
// Starter is unavailable.
func (e *Engine) start(ctx context.Context, t store.Task) (bool, error) {
	sid, err := e.launch(ctx, t)
	if errors.Is(err, ErrUnavailable) {
		return false, nil
	}
	if err != nil {
		t.Status, t.SessionID, t.Note = StatusNeedsYou, "", noteStartFailed+err.Error()
		return false, e.save(ctx, t, "status", statusText(t.Status, t.Note))
	}
	now := e.now()
	t.Status, t.SessionID, t.StartedAt, t.EndedAt = StatusRunning, sid, &now, nil
	e.clearDone(sid)
	return true, e.save(ctx, t, "status", statusText(StatusRunning, ""))
}

func (e *Engine) launch(ctx context.Context, t store.Task) (string, error) {
	p, err := e.Store.GetProduction(ctx, t.ProductionID)
	if err != nil {
		return "", err
	}
	prompt, err := e.prompt(ctx, t, p)
	if err != nil {
		return "", err
	}
	return e.Starter.StartTask(t, p, prompt)
}

// stageOutputs returns the outputs set on the stages of the production's
// team as it is now, keyed by stage and role ID. A deleted team sets none.
func (e *Engine) stageOutputs(ctx context.Context, p store.Production) (map[[2]string][]string, error) {
	tm, err := e.Library.Team(ctx, p.TemplateID)
	if errors.Is(err, catalog.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[[2]string][]string{}
	for _, s := range tm.Stages {
		if len(s.Outputs) > 0 {
			out[[2]string{s.ID, s.Role}] = s.Outputs
		}
	}
	return out, nil
}

// requiredOutputs is the task's stage outputs when set (see stageOutputs),
// else its role's.
func requiredOutputs(stages map[[2]string][]string, t store.Task, role catalog.Role) []string {
	if o := stages[[2]string{t.StageID, t.RoleID}]; len(o) > 0 {
		return o
	}
	return role.Outputs
}

// prompt builds the task's prompt. Inputs are the required outputs of the
// task's direct upstream tasks.
func (e *Engine) prompt(ctx context.Context, t store.Task, p store.Production) (string, error) {
	role, err := e.role(ctx, t.RoleID)
	if errors.Is(err, catalog.ErrNotFound) {
		return "", fmt.Errorf("peran tidak dikenal: %s", t.RoleID)
	}
	if err != nil {
		return "", err
	}
	stages, err := e.stageOutputs(ctx, p)
	if err != nil {
		return "", err
	}
	var inputs []string
	seen := map[string]bool{}
	for _, id := range t.DependsOn {
		d, err := e.Store.GetTask(ctx, id)
		if err != nil {
			return "", err
		}
		r, err := e.role(ctx, d.RoleID)
		if errors.Is(err, catalog.ErrNotFound) {
			continue
		}
		if err != nil {
			return "", err
		}
		for _, o := range requiredOutputs(stages, d, r) {
			if !seen[o] {
				seen[o] = true
				inputs = append(inputs, o)
			}
		}
	}
	// Retry carries no owner note yet; the field stays for later.
	return catalog.TaskPrompt(catalog.PromptInput{Role: role, Production: p, Inputs: inputs,
		Outputs: requiredOutputs(stages, t, role), Skills: e.skillRefs(role), Note: ""}), nil
}

// skillRefs lists role's skills that still exist, with their descriptions.
func (e *Engine) skillRefs(role catalog.Role) []catalog.SkillRef {
	var out []catalog.SkillRef
	for _, name := range role.Skills {
		if e.SkillInfo == nil {
			out = append(out, catalog.SkillRef{Name: name})
			continue
		}
		if desc, ok := e.SkillInfo(name); ok {
			out = append(out, catalog.SkillRef{Name: name, Description: desc})
		}
	}
	return out
}

func (e *Engine) finishProductions(ctx context.Context) error {
	prods, err := e.Store.ListProductions(ctx)
	if err != nil {
		return err
	}
	for _, p := range prods {
		if p.Status != ProductionActive {
			continue
		}
		tasks, err := e.Store.ListTasks(ctx, p.ID)
		if err != nil {
			return err
		}
		if len(tasks) == 0 {
			continue
		}
		all := true
		for _, t := range tasks {
			all = all && t.Status == StatusDone
		}
		if all {
			if err := e.Store.SetProductionStatus(ctx, p.ID, ProductionDone); err != nil {
				return err
			}
		}
	}
	return nil
}

// TaskPromptFor returns the prompt a task's session was (or will be) started with.
func (e *Engine) TaskPromptFor(ctx context.Context, taskID string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, err := e.Store.GetTask(ctx, taskID)
	if err != nil {
		return "", err
	}
	p, err := e.Store.GetProduction(ctx, t.ProductionID)
	if err != nil {
		return "", err
	}
	return e.prompt(ctx, t, p)
}

// activeTask loads a task and checks that sessionID is its active session.
func (e *Engine) activeTask(ctx context.Context, sessionID, taskID string) (store.Task, error) {
	t, err := e.Store.GetTask(ctx, taskID)
	if err != nil {
		return store.Task{}, err
	}
	if t.SessionID == "" || sessionID != t.SessionID {
		return store.Task{}, ErrForbidden
	}
	return t, nil
}

// Report applies an agent's report. sessionID must be the task's session
// (ErrForbidden), the task must be running or needs_you (ErrConflict), and
// the outcome must be valid (ErrBadOutcome).
func (e *Engine) Report(ctx context.Context, sessionID, taskID, outcome, note string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, err := e.activeTask(ctx, sessionID, taskID)
	if err != nil {
		return err
	}
	if t.Status != StatusRunning && t.Status != StatusNeedsYou {
		return ErrConflict
	}
	if _, ok := outcomeLabels[outcome]; !ok {
		return ErrBadOutcome
	}
	t.Outcome, t.Note, t.Question = outcome, note, ""
	switch outcome {
	case "done":
		p, err := e.Store.GetProduction(ctx, t.ProductionID)
		if err != nil {
			return err
		}
		// Outputs are the stage's or the role's as they are now; a role
		// deleted since the task started adds none.
		role, err := e.role(ctx, t.RoleID)
		if err != nil && !errors.Is(err, catalog.ErrNotFound) {
			return err
		}
		stages, err := e.stageOutputs(ctx, p)
		if err != nil {
			return err
		}
		if missing := missingOutputs(p.Dir, requiredOutputs(stages, t, role)); len(missing) > 0 {
			t.Status, t.Note = StatusNeedsYou, noteMissingArtifacts+strings.Join(missing, ", ")
		} else {
			t.Status = StatusDone
		}
	case "failed":
		t.Status = StatusFailed
	default:
		t.Status = StatusNeedsYou
	}
	if t.Status == StatusDone || t.Status == StatusFailed {
		now := e.now()
		t.EndedAt = &now
	}
	e.clearDone(t.SessionID)
	if err := e.save(ctx, t, "report", labelText(outcomeLabels[outcome], note)); err != nil {
		return err
	}
	if t.Status == StatusDone || t.Status == StatusFailed {
		e.forget(t.SessionID)
		// Graceful: the agent's `openace report` must get its reply first.
		e.Starter.StopSession(t.SessionID, true)
	}
	return e.schedule(ctx)
}

// missingOutputs returns the patterns that match no regular file inside dir.
// Matches reached through a symlink leaving dir do not count.
func missingOutputs(dir string, patterns []string) []string {
	var missing []string
	fsys := os.DirFS(dir)
	for _, pat := range patterns {
		found := false
		matches, _ := fs.Glob(fsys, pat)
		for _, m := range matches {
			real, err := store.SafeJoin(dir, filepath.FromSlash(m))
			if err != nil {
				continue
			}
			if fi, err := os.Stat(real); err == nil && fi.Mode().IsRegular() {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, pat)
		}
	}
	return missing
}

// Ask records a question from the agent; the task then needs the owner.
func (e *Engine) Ask(ctx context.Context, sessionID, taskID, question string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	question = strings.TrimSpace(question)
	if question == "" {
		return fmt.Errorf("%w: pertanyaan kosong", ErrBadInput)
	}
	t, err := e.activeTask(ctx, sessionID, taskID)
	if err != nil {
		return err
	}
	if t.Status != StatusRunning {
		return ErrConflict
	}
	t.Status, t.Question = StatusNeedsYou, question
	e.clearDone(t.SessionID)
	if err := e.save(ctx, t, "ask", question); err != nil {
		return err
	}
	return e.schedule(ctx)
}

// Answer types the owner's answer into the task's session. It needs a
// non-blank text of at most MaxAnswerBytes (ErrBadInput), a needs_you task
// (with or without a question) and a live session (ErrConflict otherwise).
func (e *Engine) Answer(ctx context.Context, taskID, text string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("%w: jawaban kosong", ErrBadInput)
	}
	if len(text) > MaxAnswerBytes {
		return fmt.Errorf("%w: jawaban terlalu panjang", ErrBadInput)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	t, err := e.Store.GetTask(ctx, taskID)
	if err != nil {
		return err
	}
	if t.Status != StatusNeedsYou || t.SessionID == "" {
		return ErrConflict
	}
	if _, alive := e.Starter.SessionState(t.SessionID); !alive {
		return ErrConflict
	}
	if err := e.Starter.Inject(t.SessionID, text+"\r"); err != nil {
		return fmt.Errorf("%w: %v", ErrConflict, err)
	}
	t.Status, t.Question = StatusRunning, ""
	return e.save(ctx, t, "answer", text)
}

// taskBySession finds the running or needs_you task whose session is sessionID.
func (e *Engine) taskBySession(ctx context.Context, sessionID string) (store.Task, bool, error) {
	if sessionID == "" {
		return store.Task{}, false, nil
	}
	tasks, err := e.Store.ListTasksByStatus(ctx, StatusRunning, StatusNeedsYou)
	if err != nil {
		return store.Task{}, false, err
	}
	for _, t := range tasks {
		if t.SessionID == sessionID {
			return t, true, nil
		}
	}
	return store.Task{}, false, nil
}

// ToolStarted records that a session's agent is waiting on an OpenACE tool
// call (tts, image, asset...). While any is in progress, its turn-done timer
// does not fire: an agent blocked on a slow tool is not idle.
func (e *Engine) ToolStarted(sessionID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.toolCalls == nil {
		e.toolCalls = map[string]int{}
	}
	e.toolCalls[sessionID]++
}

// ToolEnded records the end of a tool call started with ToolStarted. A
// turn-done timer that was running restarts, so the agent gets the full
// grace period to act on the tool's result.
func (e *Engine) ToolEnded(sessionID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.toolCalls[sessionID] <= 1 {
		delete(e.toolCalls, sessionID)
	} else {
		e.toolCalls[sessionID]--
	}
	if _, ok := e.doneSince[sessionID]; ok {
		e.doneSince[sessionID] = e.now()
	}
}

func (e *Engine) clearDone(sessionID string) {
	delete(e.doneSince, sessionID)
}

// forget drops everything tracked for a session that ended or was stopped.
func (e *Engine) forget(sessionID string) {
	delete(e.doneSince, sessionID)
	delete(e.seenWorking, sessionID)
}

// turnEnded starts the turn-done timer of a running task's session, unless it
// already runs.
func (e *Engine) turnEnded(t store.Task) {
	if t.Status != StatusRunning {
		return
	}
	if e.doneSince == nil {
		e.doneSince = map[string]time.Time{}
	}
	if _, seen := e.doneSince[t.SessionID]; !seen {
		e.doneSince[t.SessionID] = e.now()
	}
}

// SessionChanged is called by the server when a session changes state.
// Sessions that belong to no running/needs_you task are ignored. A turn ends
// on "done" (hooked agents) or on "idle" after "working" (agents without
// hooks; hooked sessions are idle only before their first hook).
func (e *Engine) SessionChanged(ctx context.Context, sessionID, state string, exitCode *int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, ok, err := e.taskBySession(ctx, sessionID)
	if err != nil || !ok {
		e.forget(sessionID)
		return
	}
	switch state {
	case "done":
		e.turnEnded(t)
	case "idle":
		if e.seenWorking[sessionID] {
			e.turnEnded(t)
		} else {
			e.clearDone(sessionID)
		}
	case "working":
		if e.seenWorking == nil {
			e.seenWorking = map[string]bool{}
		}
		e.seenWorking[sessionID] = true
		e.clearDone(sessionID)
	case "exited":
		e.forget(sessionID)
		code := ""
		if exitCode != nil {
			code = fmt.Sprintf(" (kode keluar %d)", *exitCode)
		}
		if t.Status == StatusRunning {
			now := e.now()
			t.Status, t.Note, t.EndedAt = StatusFailed, noteExited, &now
		} else {
			// needs_you: the session ID stays, so its saved log can still be
			// shown; liveness is checked wherever it matters.
			if sessionEndNoted(t.Note) {
				return // already recorded
			}
			t.Note = addNote(t.Note, noteExitedWaiting)
		}
		if err := e.save(ctx, t, "status", statusText(t.Status, t.Note)+code); err != nil {
			return
		}
		e.schedule(ctx)
	default:
		e.clearDone(sessionID)
	}
}

// Tick is called periodically: running tasks whose session finished its turn
// more than 30 seconds ago without a report need the owner. Then it schedules.
func (e *Engine) Tick(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	for sid, since := range e.doneSince {
		if now.Sub(since) <= turnDoneGrace || e.toolCalls[sid] > 0 {
			continue
		}
		e.clearDone(sid)
		t, ok, err := e.taskBySession(ctx, sid)
		if err != nil {
			return err
		}
		if !ok || t.Status != StatusRunning {
			continue
		}
		t.Status, t.Note = StatusNeedsYou, noteTurnDone
		if err := e.save(ctx, t, "status", statusText(t.Status, t.Note)); err != nil {
			return err
		}
	}
	return e.schedule(ctx)
}

// Retry sends a needs_you, failed or done task back to queued with attempt+1,
// a cleared report and optionally another profile. Every task after it in the
// DAG (transitively) returns to backlog and its live session is stopped. The
// production becomes active again.
func (e *Engine) Retry(ctx context.Context, taskID, profileID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, err := e.Store.GetTask(ctx, taskID)
	if err != nil {
		return err
	}
	if t.Status != StatusNeedsYou && t.Status != StatusFailed && t.Status != StatusDone {
		return ErrConflict
	}
	all, err := e.Store.ListTasks(ctx, t.ProductionID)
	if err != nil {
		return err
	}

	if t.Status == StatusNeedsYou && t.SessionID != "" {
		e.forget(t.SessionID)
		e.Starter.StopSession(t.SessionID, false)
	}
	t.Status, t.Attempt = StatusQueued, t.Attempt+1
	t.Outcome, t.Note, t.Question = "", "", ""
	t.StartedAt, t.EndedAt = nil, nil
	text := fmt.Sprintf("percobaan ke-%d", t.Attempt)
	if profileID != "" && profileID != t.ProfileID {
		t.ProfileID = profileID
		name := profileID
		if prof, err := e.Store.GetProfile(ctx, profileID); err == nil && prof.Name != "" {
			name = prof.Name
		}
		text += ", profil " + name
	}
	if err := e.save(ctx, t, "retry", text); err != nil {
		return err
	}

	for _, d := range downstream(all, t.ID) {
		if d.Status == StatusBacklog {
			continue
		}
		if (d.Status == StatusRunning || d.Status == StatusNeedsYou) && d.SessionID != "" {
			e.forget(d.SessionID)
			e.Starter.StopSession(d.SessionID, false)
		}
		d.Status, d.Outcome, d.Note, d.Question = StatusBacklog, "", "", ""
		d.StartedAt, d.EndedAt = nil, nil
		if err := e.save(ctx, d, "status", statusText(StatusBacklog, "tugas sebelumnya diulang")); err != nil {
			return err
		}
	}
	if err := e.Store.SetProductionStatus(ctx, t.ProductionID, ProductionActive); err != nil {
		return err
	}
	return e.schedule(ctx)
}

// downstream returns the tasks that depend on id, directly or transitively.
func downstream(all []store.Task, id string) []store.Task {
	byID := map[string]store.Task{}
	children := map[string][]string{}
	for _, t := range all {
		byID[t.ID] = t
		for _, d := range t.DependsOn {
			children[d] = append(children[d], t.ID)
		}
	}
	var out []store.Task
	seen := map[string]bool{id: true}
	queue := []string{id}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, c := range children[cur] {
			if seen[c] {
				continue
			}
			seen[c] = true
			out = append(out, byID[c])
			queue = append(queue, c)
		}
	}
	return out
}

// Stop ends a running or needs_you task on the owner's request: its session is
// killed at once (no report grace) and the task fails.
func (e *Engine) Stop(ctx context.Context, taskID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, err := e.Store.GetTask(ctx, taskID)
	if err != nil {
		return err
	}
	if t.Status != StatusRunning && t.Status != StatusNeedsYou {
		return ErrConflict
	}
	if t.SessionID != "" {
		e.forget(t.SessionID)
		e.Starter.StopSession(t.SessionID, false)
	}
	now := e.now()
	t.Status, t.Note, t.Question, t.EndedAt = StatusFailed, noteStopped, "", &now
	if err := e.save(ctx, t, "status", statusText(t.Status, t.Note)); err != nil {
		return err
	}
	return e.schedule(ctx)
}

// Recover runs once at server start: running and needs_you tasks whose session
// is gone need the owner (note "sesi hilang saat server mati"); then schedules.
// Session IDs stay, so the saved logs can still be shown. It is idempotent:
// needs_you tasks without a session, or whose note already says the session
// ended, are left alone.
func (e *Engine) Recover(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tasks, err := e.Store.ListTasksByStatus(ctx, StatusRunning, StatusNeedsYou)
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if _, alive := e.Starter.SessionState(t.SessionID); alive {
			continue
		}
		if t.Status == StatusNeedsYou {
			if t.SessionID == "" || sessionEndNoted(t.Note) {
				continue // never started, or its end is already recorded
			}
			t.Note = addNote(t.Note, noteLost)
		} else {
			t.Status, t.Note = StatusNeedsYou, noteLost
		}
		if err := e.save(ctx, t, "status", statusText(t.Status, t.Note)); err != nil {
			return err
		}
	}
	return e.schedule(ctx)
}
