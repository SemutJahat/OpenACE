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
	"slices"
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
	// StatusWaitingQuota is a task on a Gemini (bridge) profile waiting for
	// a Google account's quota to come back: it holds no session nor a
	// parallel slot, and resumes by itself at WaitUntil plus a minute.
	StatusWaitingQuota = "waiting_quota"
)

// Production statuses.
const (
	ProductionActive = "active"
	ProductionDone   = "done"
	ProductionFailed = "failed" // only when creating the folder or tasks failed
)

// Notes the engine writes on a task.
const (
	noteMissingArtifacts = "required artifact missing: "
	noteTurnDone         = "turn ended without a report"
	noteExited           = "session ended without a report"
	noteExitedWaiting    = "session ended"
	noteStopped          = "stopped by the owner"
	noteLost             = "session lost when the server stopped"
	noteStartFailed      = "couldn't start the session: "
	noteReviewInvalid    = "review.json is invalid: "
	noteAwaitApproval    = "waiting for the owner's final approval"
	noteAwaitRevision    = "Reviewer asked for a revision, waiting for the owner's decision"
	noteApproved         = "approved by the owner"
	noteQuotaWait        = "waiting for Google quota"
	// noteGoogleAccounts prefixes the bridge's reason on a turn that ended
	// while no Google account could be used.
	noteGoogleAccounts = "Google accounts: "
)

// resumeNoteQuota is the retry note of a task resumed after waiting for
// Google quota.
const resumeNoteQuota = "Your previous turn was cut off because every Google account ran out of quota. " +
	"Continue from the files already written in this production folder; do not start over."

// MaxAnswerBytes is the longest answer the owner may type into a session.
const MaxAnswerBytes = 8 << 10

const (
	defaultMaxParallel = 3
	// turnDoneGrace is how long a running task's session may sit in "done"
	// without a report before the task needs the owner.
	turnDoneGrace = 30 * time.Second
	// quotaResumeAfter is how long after the quota reset a waiting task
	// resumes.
	quotaResumeAfter = time.Minute
	// quotaStall is how long QuotaWait may hold, without a break, for a
	// running task before its turn counts as ended: on a 429 Codex keeps
	// "working", and no turn can progress while every account is resting,
	// whatever its terminal shows.
	quotaStall = 2 * time.Minute
	// quotaUnknownWait is how long a task waits when the bridge gives no
	// usable reset time (zero, or already past).
	quotaUnknownWait = 5 * time.Minute
)

// Errors returned by the engine. An unknown task ID returns store.ErrNotFound.
var (
	ErrForbidden  = errors.New("this session is not the active session of that task")
	ErrConflict   = errors.New("the task status does not allow this action")
	ErrBadOutcome = errors.New("invalid outcome")
	ErrBadInput   = errors.New("invalid input")
	// ErrUnavailable is returned (wrapped) by a Starter that no longer starts
	// sessions, e.g. while the server shuts down. The task stays queued, so
	// the next Schedule (or Recover at the next start) picks it up.
	ErrUnavailable = errors.New("a new session cannot be started right now")
)

// outcomeLabels are the valid report outcomes, with the label shown to the owner.
var outcomeLabels = map[string]string{"done": "Done", "partly": "Partly done", "nothing": "No result",
	"blocked": "Blocked", "refused": "Refused", "failed": "Failed"}

// statusLabels are the task statuses as the owner reads them in the history.
var statusLabels = map[string]string{StatusBacklog: "Backlog", StatusQueued: "Queued", StatusRunning: "In progress",
	StatusNeedsYou: "Needs you", StatusDone: "Done", StatusFailed: "Failed", StatusWaitingQuota: "Waiting for quota"}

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
	// OnNotice receives the engine's notices for a production's Director
	// (reports, questions, tasks needing attention, reviews, production
	// done). It is called with the mutex held and must not call the Engine;
	// nil means none.
	OnNotice func(productionID, text string)
	// QuotaWait says whether task t must wait for Google quota, and until
	// when: its profile runs on the Gemini bridge and every Google account
	// that supports its model is resting. Called with the mutex held; it
	// must not call the Engine. nil means tasks never wait.
	QuotaWait func(t store.Task) (until time.Time, ok bool)
	// QuotaNote is what to add to the note of task t whose turn ended
	// without a report while no Google account can be used (every one needs
	// a sign-in or is blocked); "" adds nothing. Called with the mutex held;
	// nil adds nothing.
	QuotaNote   func(t store.Task) string
	mu          sync.Mutex
	doneSince   map[string]time.Time // session ID -> when its turn ended (done, or idle after working)
	seenWorking map[string]bool      // sessions seen "working"; only then does idle mean turn ended
	toolCalls   map[string]int       // session ID -> tool calls (tts, image...) in progress
	// quotaSince is, per running task ID, the first Tick since which
	// QuotaWait has held without a break (see stalledForQuota).
	quotaSince map[string]time.Time
}

// NewProduction is the input of Engine.NewProduction.
type NewProduction struct {
	Title, Brief, TeamID, Language          string
	Kind                                    string // content (default), copywriting, visual or plan
	PersonaID, CopywritingID, VisualStyleID string // master data the production was made from
	ImageEngine                             string // image engine for the whole production; "" picks per role
	Platforms                               []string
	SourceURLs                              []string          // reference video links, already checked
	SourceVideos                            []string          // uploaded reference videos' paths in the folder, placed by Prepare
	Roles                                   map[string]string // role ID -> profile ID
	Root                                    string            // <home>/productions, absolute and symlink-resolved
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

func (e *Engine) quotaWait(t store.Task) (time.Time, bool) {
	if e.QuotaWait == nil {
		return time.Time{}, false
	}
	return e.QuotaWait(t)
}

// waitQuota puts t in waiting_quota until until, or for quotaUnknownWait
// when until is zero or not after now (a reset the bridge could not read
// would otherwise resume and wait again at every Tick). Its session, if
// any, must already be stopped; its ID stays so the log can still be shown.
func (e *Engine) waitQuota(ctx context.Context, t store.Task, until time.Time) error {
	if now := e.now(); !until.After(now) {
		until = now.Add(quotaUnknownWait)
	}
	until = until.UTC()
	t.Status, t.Note, t.Question, t.WaitUntil = StatusWaitingQuota, noteQuotaWait, "", &until
	return e.save(ctx, t, "status", "Waiting for Google quota until "+until.Format(time.RFC3339))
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

func (e *Engine) notice(productionID, text string) {
	if e.OnNotice != nil {
		e.OnNotice(productionID, text)
	}
}

// noticeTask sends "<Role> (<stage>) <text>" for task t.
func (e *Engine) noticeTask(ctx context.Context, t store.Task, text string) {
	if e.OnNotice == nil {
		return
	}
	e.OnNotice(t.ProductionID, e.roleName(ctx, t.RoleID)+" ("+t.StageID+") "+text)
}

// roleName is the role's name as the owner reads it, else its ID.
func (e *Engine) roleName(ctx context.Context, id string) string {
	if r, err := e.role(ctx, id); err == nil && r.Name != "" {
		return r.Name
	}
	return id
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
	// Notes saved before the English translation end in the Indonesian texts.
	for _, legacy := range []string{"sesi berakhir", "sesi hilang saat server mati"} {
		if strings.HasSuffix(note, legacy) {
			return true
		}
	}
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

var errNoLibrary = errors.New("the role library is not available")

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
		return store.Production{}, nil, fmt.Errorf("%w: unknown team: %s", ErrBadInput, in.TeamID)
	}
	if err != nil {
		return store.Production{}, nil, err
	}
	if len(tpl.Stages) == 0 {
		return store.Production{}, nil, fmt.Errorf("%w: team %s has no stages yet", ErrBadInput, tpl.ID)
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
			return store.Production{}, nil, fmt.Errorf("%w: role %s has no profile yet", ErrBadInput, s.Role)
		}
	}
	if in.Root == "" || !filepath.IsAbs(in.Root) {
		return store.Production{}, nil, errors.New("invalid production folder")
	}
	if err := os.MkdirAll(in.Root, 0o755); err != nil {
		return store.Production{}, nil, err
	}

	// TemplateID keeps the team's ID: team IDs match the Plan 2 templates.
	p, err := e.Store.CreateProduction(ctx, store.Production{Title: in.Title, Brief: in.Brief, TemplateID: tpl.ID,
		Language: in.Language, Status: ProductionActive, Platforms: in.Platforms, Roles: in.Roles, ImageEngine: in.ImageEngine,
		SourceURLs: in.SourceURLs, SourceVideos: in.SourceVideos, Kind: in.Kind,
		PersonaID: in.PersonaID, CopywritingID: in.CopywritingID, VisualStyleID: in.VisualStyleID})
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
	if p.Kind == "copywriting" || p.Kind == "visual" {
		if err := os.Mkdir(filepath.Join(p.Dir, "analysis"), 0o755); err != nil {
			return err
		}
	}
	if p.Kind == catalog.PlanKind {
		if err := os.Mkdir(filepath.Join(p.Dir, "plan"), 0o755); err != nil {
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
	// No session that can only fail: the task waits for the quota instead,
	// without a session (an empty SessionID marks that this attempt never
	// had one).
	if until, ok := e.quotaWait(t); ok {
		t.SessionID = ""
		return false, e.waitQuota(ctx, t, until)
	}
	sid, err := e.launch(ctx, t)
	if errors.Is(err, ErrUnavailable) {
		return false, nil
	}
	if err != nil {
		t.Status, t.SessionID, t.Note = StatusNeedsYou, "", noteStartFailed+err.Error()
		if err := e.save(ctx, t, "status", statusText(t.Status, t.Note)); err != nil {
			return false, err
		}
		e.noticeTask(ctx, t, "needs attention: "+t.Note)
		return false, nil
	}
	now := e.now()
	t.Status, t.SessionID, t.StartedAt, t.EndedAt, t.WaitUntil = StatusRunning, sid, &now, nil, nil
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
// task's direct upstream tasks; a review task gets those of all its upstream
// tasks, transitively. The task's retry note, if any, is the prompt's note.
func (e *Engine) prompt(ctx context.Context, t store.Task, p store.Production) (string, error) {
	role, err := e.role(ctx, t.RoleID)
	if errors.Is(err, catalog.ErrNotFound) {
		return "", fmt.Errorf("unknown role: %s", t.RoleID)
	}
	if err != nil {
		return "", err
	}
	stages, err := e.stageOutputs(ctx, p)
	if err != nil {
		return "", err
	}
	ups := t.DependsOn
	if t.RoleID == reviewerRole {
		if ups, err = e.upstream(ctx, t); err != nil {
			return "", err
		}
	}
	var inputs []string
	seen := map[string]bool{}
	for _, id := range ups {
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
	return catalog.TaskPrompt(catalog.PromptInput{Role: role, Production: p, Inputs: inputs,
		Outputs: requiredOutputs(stages, t, role), Skills: e.skillRefs(role), Note: t.RetryNote}), nil
}

// upstream returns the IDs of the tasks t depends on, directly or
// transitively, in the production's task order.
func (e *Engine) upstream(ctx context.Context, t store.Task) ([]string, error) {
	all, err := e.Store.ListTasks(ctx, t.ProductionID)
	if err != nil {
		return nil, err
	}
	byID := map[string]store.Task{}
	for _, x := range all {
		byID[x.ID] = x
	}
	anc := map[string]bool{}
	queue := append([]string(nil), t.DependsOn...)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if anc[id] {
			continue
		}
		anc[id] = true
		queue = append(queue, byID[id].DependsOn...)
	}
	var out []string
	for _, x := range all {
		if anc[x.ID] {
			out = append(out, x.ID)
		}
	}
	return out, nil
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
			e.notice(p.ID, "Production done")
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
// (ErrForbidden), the task must be running or needs_you and not awaiting the
// final approval (ErrConflict), and the outcome must be valid (ErrBadOutcome).
// A review task reporting done with its outputs present goes through the
// review flow (see review) instead of becoming done.
func (e *Engine) Report(ctx context.Context, sessionID, taskID, outcome, note string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, err := e.activeTask(ctx, sessionID, taskID)
	if err != nil {
		return err
	}
	if (t.Status != StatusRunning && t.Status != StatusNeedsYou) || t.AwaitingApproval {
		return ErrConflict
	}
	if _, ok := outcomeLabels[outcome]; !ok {
		return ErrBadOutcome
	}
	t.Outcome, t.Note, t.Question = outcome, note, ""
	attention := false // done, but the task needs the owner: say why
	switch outcome {
	case "done":
		p, err := e.Store.GetProduction(ctx, t.ProductionID)
		if err != nil {
			return err
		}
		missing, err := e.missingFor(ctx, p, t)
		if err != nil {
			return err
		}
		if len(missing) > 0 {
			t.Status, t.Note = StatusNeedsYou, noteMissingArtifacts+strings.Join(missing, ", ")
			attention = true
		} else if t.RoleID == reviewerRole {
			return e.review(ctx, t, p, note)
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
	if attention {
		e.noticeTask(ctx, t, "needs attention: "+t.Note)
	} else {
		e.noticeTask(ctx, t, "reported "+labelText(outcomeLabels[outcome], note))
	}
	if t.Status == StatusDone || t.Status == StatusFailed {
		e.forget(t.SessionID)
		// Graceful: the agent's `openace report` must get its reply first.
		e.Starter.StopSession(t.SessionID, true)
	}
	return e.schedule(ctx)
}

// missingFor returns t's required outputs (the stage's or the role's as they
// are now; a role deleted since the task started adds none) that are missing.
func (e *Engine) missingFor(ctx context.Context, p store.Production, t store.Task) ([]string, error) {
	role, err := e.role(ctx, t.RoleID)
	if err != nil && !errors.Is(err, catalog.ErrNotFound) {
		return nil, err
	}
	stages, err := e.stageOutputs(ctx, p)
	if err != nil {
		return nil, err
	}
	return missingOutputs(p.Dir, requiredOutputs(stages, t, role)), nil
}

// review handles a review task t that reported done (with note) and has its
// outputs. A valid review.json written since t started is copied to
// reviews/round-<n>.json; then t awaits the owner, its session stopped with
// grace: a pass for the final approval, a revisi (its copy in PendingReview)
// for the owner to run it (see RunRevision) or approve t as it is. Anything
// else leaves t needing the owner with its session alive, and Report returns
// a reviewError.
func (e *Engine) review(ctx context.Context, t store.Task, p store.Production, note string) error {
	report := labelText(outcomeLabels["done"], note)
	e.clearDone(t.SessionID)
	all, err := e.Store.ListTasks(ctx, t.ProductionID)
	if err != nil {
		return err
	}
	roles := productionRoles(all)
	data, mtime, rerr := readReview(p.Dir)
	// Filesystems may keep whole seconds only.
	if rerr == nil && t.StartedAt != nil && mtime.Before(t.StartedAt.Truncate(time.Second)) {
		rerr = errReviewStale
	}
	var rv Review
	if rerr == nil {
		rv, rerr = ParseReview(data, roles)
	}
	var round string
	if rerr == nil {
		round, rerr = saveReviewCopy(p.Dir, t.ReviewRounds+1, data)
	}
	if rerr != nil {
		t.Status, t.Note = StatusNeedsYou, noteReviewInvalid+rerr.Error()
		if err := e.saveReview(ctx, t, report, "Review is invalid: "+rerr.Error()); err != nil {
			return err
		}
		if err := e.schedule(ctx); err != nil {
			return err
		}
		return &reviewError{rerr.Error()}
	}

	// Either way t waits for the owner, its session ended after the reply:
	// a pass for the final approval, a revisi for the owner to run it.
	t.Status, t.AwaitingApproval = StatusNeedsYou, true
	if rv.Decision == "lolos" {
		t.Note = addNote(note, noteAwaitApproval)
		if err := e.saveReview(ctx, t, report, "Review: passed, waiting for final approval"); err != nil {
			return err
		}
	} else {
		t.Note, t.PendingReview = addNote(note, noteAwaitRevision), round
		text := fmt.Sprintf("Review: revision requested for %s, waiting for the owner's decision",
			strings.Join(e.roleNames(ctx, revisionRoles(rv, roles)), ", "))
		if err := e.saveReview(ctx, t, report, text); err != nil {
			return err
		}
		if err := e.Store.AddTaskEvent(ctx, store.TaskEvent{TaskID: t.ID, Kind: "review", Text: text, At: e.now()}); err != nil {
			return err
		}
	}
	e.forget(t.SessionID)
	e.Starter.StopSession(t.SessionID, true)
	return e.schedule(ctx)
}

// productionRoles returns the roles that have a task among all, reviewer
// excluded: the roles a review may name.
func productionRoles(all []store.Task) map[string]bool {
	roles := map[string]bool{}
	for _, x := range all {
		if x.RoleID != reviewerRole {
			roles[x.RoleID] = true
		}
	}
	return roles
}

// roleNames returns the names of the roles ids, in order.
func (e *Engine) roleNames(ctx context.Context, ids []string) []string {
	names := make([]string, len(ids))
	for i, r := range ids {
		names[i] = e.roleName(ctx, r)
	}
	return names
}

// pendingRevision returns review task taskID with its production's tasks and
// roles and its pending revision, read again from the copy (ErrConflict
// unless the task is needs_you with a pending review; a copyError when the
// copy cannot be used). The caller holds e.mu.
func (e *Engine) pendingRevision(ctx context.Context, taskID string) (store.Task, []store.Task, map[string]bool, Review, error) {
	t, err := e.Store.GetTask(ctx, taskID)
	if err != nil {
		return store.Task{}, nil, nil, Review{}, err
	}
	if t.Status != StatusNeedsYou || t.PendingReview == "" {
		return store.Task{}, nil, nil, Review{}, ErrConflict
	}
	p, err := e.Store.GetProduction(ctx, t.ProductionID)
	if err != nil {
		return store.Task{}, nil, nil, Review{}, err
	}
	all, err := e.Store.ListTasks(ctx, t.ProductionID)
	if err != nil {
		return store.Task{}, nil, nil, Review{}, err
	}
	roles := productionRoles(all)
	rv, err := readRevision(p.Dir, t.PendingReview, roles)
	if err != nil {
		return store.Task{}, nil, nil, Review{}, err
	}
	return t, all, roles, rv, nil
}

// PendingRevision returns the review copy whose revision review task taskID
// waits on, with its issues for the roles the revision would revise
// (ErrConflict when nothing is pending; an error wrapping ErrBadInput,
// reading "review can't be read: …", when the copy cannot be used).
func (e *Engine) PendingRevision(ctx context.Context, taskID string) (string, []ReviewIssue, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, _, roles, rv, err := e.pendingRevision(ctx, taskID)
	if err != nil {
		return "", nil, err
	}
	named := revisionRoles(rv, roles)
	var issues []ReviewIssue
	for _, is := range rv.Issues {
		if slices.Contains(named, is.Role) {
			issues = append(issues, is)
		}
	}
	return t.PendingReview, issues, nil
}

// RunRevision is the owner running the revision review task taskID waits on
// (ErrConflict unless it is needs_you with a pending review). The copy is
// read again and parsed with the production's current roles; when it cannot
// be used, an error wrapping ErrBadInput (reading "review can't be read:
// …") is returned and every task is left as it was. Otherwise the named
// roles' tasks are revised and the review task returns to backlog (see
// startRevision).
func (e *Engine) RunRevision(ctx context.Context, taskID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, all, roles, rv, err := e.pendingRevision(ctx, taskID)
	if err != nil {
		return err
	}
	return e.startRevision(ctx, t, all, roles, rv, t.PendingReview)
}

// startRevision starts revision k (the review task's rounds + 1) from review
// rv, copied at round: the named roles' tasks get their revision notes and
// are revised, and review task t returns to backlog with its own note,
// whether or not it is downstream of a named task. Its session, if still
// alive, ends with grace. The caller holds e.mu.
func (e *Engine) startRevision(ctx context.Context, t store.Task, all []store.Task, roles map[string]bool, rv Review, round string) error {
	k := t.ReviewRounds + 1
	named := revisionRoles(rv, roles)
	names := e.roleNames(ctx, named)
	notes := map[string]string{}
	for _, x := range all {
		if slices.Contains(named, x.RoleID) {
			notes[x.ID] = revisionNote(k, round, rv, x.RoleID)
		}
	}
	if err := e.revise(ctx, all, notes, t.ID, func(r *store.Task) string {
		return fmt.Sprintf("attempt %d, revision %d from Reviewer", r.Attempt, k)
	}); err != nil {
		return err
	}
	sid := t.SessionID
	t.Status, t.Outcome, t.Note, t.Question = StatusBacklog, "", "", ""
	t.StartedAt, t.EndedAt = nil, nil
	t.ReviewRounds, t.RetryNote = k, reReviewNote(k, round)
	t.AwaitingApproval, t.PendingReview = false, ""
	if err := e.save(ctx, t, "review", fmt.Sprintf("revision %d: %s", k, strings.Join(names, ", "))); err != nil {
		return err
	}
	if sid != "" {
		e.forget(sid)
		if _, alive := e.Starter.SessionState(sid); alive {
			e.Starter.StopSession(sid, true)
		}
	}
	e.notice(t.ProductionID, fmt.Sprintf("Review: revision %d for %s", k, strings.Join(names, ", ")))
	return e.schedule(ctx)
}

// saveReview stores review task t with its report event, then sends its
// report notice and the review notice text.
func (e *Engine) saveReview(ctx context.Context, t store.Task, report, text string) error {
	if err := e.save(ctx, t, "report", report); err != nil {
		return err
	}
	e.noticeTask(ctx, t, "reported "+report)
	e.notice(t.ProductionID, text)
	return nil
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
		return fmt.Errorf("%w: empty question", ErrBadInput)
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
	e.noticeTask(ctx, t, "asked: "+question)
	return e.schedule(ctx)
}

// Answer types the owner's answer into the task's session. It needs a
// non-blank text of at most MaxAnswerBytes (ErrBadInput), a needs_you task
// (with or without a question) and a live session (ErrConflict otherwise).
func (e *Engine) Answer(ctx context.Context, taskID, text string) error {
	return e.AnswerAs(ctx, taskID, text, "")
}

// AnswerAs is Answer on behalf of by (e.g. "Director"): the answer event
// reads "<by>: <text>"; an empty by records the text alone.
func (e *Engine) AnswerAs(ctx context.Context, taskID, text, by string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("%w: empty answer", ErrBadInput)
	}
	if len(text) > MaxAnswerBytes {
		return fmt.Errorf("%w: answer too long", ErrBadInput)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	t, err := e.Store.GetTask(ctx, taskID)
	if err != nil {
		return err
	}
	// A task awaiting the final approval takes no answer, even while its
	// session is still in its stop grace.
	if t.Status != StatusNeedsYou || t.SessionID == "" || t.AwaitingApproval {
		return ErrConflict
	}
	if _, alive := e.Starter.SessionState(t.SessionID); !alive {
		return ErrConflict
	}
	if err := e.Starter.Inject(t.SessionID, text+"\r"); err != nil {
		return fmt.Errorf("%w: %v", ErrConflict, err)
	}
	t.Status, t.Question = StatusRunning, ""
	event := text
	if by != "" {
		event = by + ": " + text
	}
	return e.save(ctx, t, "answer", event)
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
			code = fmt.Sprintf(" (exit code %d)", *exitCode)
		}
		var attention string
		if t.Status == StatusRunning {
			now := e.now()
			t.Status, t.Note, t.EndedAt = StatusFailed, noteExited, &now
			attention = t.Note
		} else {
			// needs_you: the session ID stays, so its saved log can still be
			// shown; liveness is checked wherever it matters. A task awaiting
			// the final approval had its session stopped on purpose.
			if t.AwaitingApproval || sessionEndNoted(t.Note) {
				return // nothing to record, or already recorded
			}
			t.Note = addNote(t.Note, noteExitedWaiting)
			attention = noteExitedWaiting
		}
		if err := e.save(ctx, t, "status", statusText(t.Status, t.Note)+code); err != nil {
			return
		}
		e.noticeTask(ctx, t, "needs attention: "+attention)
		e.schedule(ctx)
	default:
		e.clearDone(sessionID)
	}
}

// Tick is called periodically: running tasks whose session finished its turn
// more than 30 seconds ago without a report need the owner, or wait for
// Google quota when every Google account their model needs is resting; so
// does a running task for which QuotaWait has held for quotaStall. Waiting
// tasks whose time came resume. Then it schedules.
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
		if until, ok := e.quotaWait(t); ok {
			if err := e.stopForQuota(ctx, t, until); err != nil {
				return err
			}
			continue
		}
		t.Status, t.Note = StatusNeedsYou, noteTurnDone
		if e.QuotaNote != nil {
			if why := e.QuotaNote(t); why != "" {
				t.Note = addNote(t.Note, noteGoogleAccounts+why)
			}
		}
		if err := e.save(ctx, t, "status", statusText(t.Status, t.Note)); err != nil {
			return err
		}
		e.noticeTask(ctx, t, "needs attention: "+t.Note)
	}
	if err := e.stalledForQuota(ctx, now); err != nil {
		return err
	}
	if err := e.resumeWaiting(ctx, now); err != nil {
		return err
	}
	return e.schedule(ctx)
}

// stopForQuota kills running task t's session at once and puts t in
// waiting_quota until until.
func (e *Engine) stopForQuota(ctx context.Context, t store.Task, until time.Time) error {
	e.forget(t.SessionID)
	e.Starter.StopSession(t.SessionID, false)
	return e.waitQuota(ctx, t, until)
}

// stalledForQuota stops, for the quota, each running task for which
// QuotaWait has held at every Tick for quotaStall: the first Tick it held
// is kept in memory and dropped whenever it does not hold, the task stops
// running, or the task's session waits on an OpenACE tool call (the window
// restarts once the call ends). A restart loses the times, which only
// restarts the windows.
func (e *Engine) stalledForQuota(ctx context.Context, now time.Time) error {
	if e.QuotaWait == nil {
		return nil
	}
	running, err := e.Store.ListTasksByStatus(ctx, StatusRunning)
	if err != nil {
		return err
	}
	since := map[string]time.Time{}
	defer func() { e.quotaSince = since }()
	for _, t := range running {
		if t.SessionID == "" || e.toolCalls[t.SessionID] > 0 {
			continue
		}
		until, ok := e.quotaWait(t)
		if !ok {
			continue
		}
		first, seen := e.quotaSince[t.ID]
		if !seen {
			first = now
		}
		if now.Sub(first) < quotaStall {
			since[t.ID] = first
			continue
		}
		if err := e.stopForQuota(ctx, t, until); err != nil {
			return err
		}
	}
	return nil
}

// resumeWaiting resumes each waiting_quota task whose WaitUntil plus
// quotaResumeAfter has come: one that never had a session this attempt goes
// back to queued; one whose session was cut off is retried on its own
// profile, as RetryWithNote does, with the resume note added to its retry
// note (once). The tasks after it keep their retry notes (a Reviewer's
// revision notes, the re-review note). The caller schedules.
func (e *Engine) resumeWaiting(ctx context.Context, now time.Time) error {
	waiting, err := e.Store.ListTasksByStatus(ctx, StatusWaitingQuota)
	if err != nil {
		return err
	}
	for _, t := range waiting {
		if t.WaitUntil != nil && now.Before(t.WaitUntil.Add(quotaResumeAfter)) {
			continue
		}
		if t.SessionID == "" {
			t.Status, t.Note, t.WaitUntil = StatusQueued, "", nil
			if err := e.save(ctx, t, "status", statusText(StatusQueued, "")); err != nil {
				return err
			}
			continue
		}
		all, err := e.Store.ListTasks(ctx, t.ProductionID)
		if err != nil {
			return err
		}
		notes := map[string]string{t.ID: withResumeNote(t.RetryNote)}
		for _, d := range downstream(all, t.ID) {
			notes[d.ID] = d.RetryNote
		}
		if err := e.revise(ctx, all, notes, "", func(r *store.Task) string {
			return fmt.Sprintf("attempt %d", r.Attempt)
		}); err != nil {
			return err
		}
	}
	return nil
}

// withResumeNote is note with resumeNoteQuota added, unless it has it.
func withResumeNote(note string) string {
	switch {
	case note == "":
		return resumeNoteQuota
	case strings.Contains(note, resumeNoteQuota):
		return note
	}
	return note + "\n\n" + resumeNoteQuota
}

// Retry is RetryWithNote with an empty note.
func (e *Engine) Retry(ctx context.Context, taskID, profileID string) error {
	return e.RetryWithNote(ctx, taskID, profileID, "")
}

// RetryWithNote sends a needs_you, waiting_quota, failed or done task back to queued with
// attempt+1, a cleared report, note as its retry note (empty clears it) and
// optionally another profile. Every task after it in the DAG (transitively)
// returns to backlog with its retry note cleared and its live session
// stopped. The production becomes active again. Review rounds are not
// counted nor changed.
func (e *Engine) RetryWithNote(ctx context.Context, taskID, profileID, note string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, err := e.Store.GetTask(ctx, taskID)
	if err != nil {
		return err
	}
	if t.Status != StatusNeedsYou && t.Status != StatusWaitingQuota && t.Status != StatusFailed && t.Status != StatusDone {
		return ErrConflict
	}
	all, err := e.Store.ListTasks(ctx, t.ProductionID)
	if err != nil {
		return err
	}
	if err := e.revise(ctx, all, map[string]string{t.ID: note}, "", func(r *store.Task) string {
		text := fmt.Sprintf("attempt %d", r.Attempt)
		if profileID != "" && profileID != r.ProfileID {
			r.ProfileID = profileID
			name := profileID
			if prof, err := e.Store.GetProfile(ctx, profileID); err == nil && prof.Name != "" {
				name = prof.Name
			}
			text += ", profile " + name
		}
		return text
	}); err != nil {
		return err
	}
	return e.schedule(ctx)
}

// revise resets the production's named tasks (notes: task ID -> retry note).
// Named tasks without a named ancestor get attempt+1, their note and a retry
// event whose text rootEvent returns (it may also change the task); they go
// to queued when their dependencies are done, else to backlog. The other named tasks and every task downstream of a named task
// go to backlog with a cleared report: named ones keep their note, the others
// lose theirs. Live sessions of reset tasks are killed. Task skip is left to
// the caller. Every reset task stops awaiting approval (and its pending
// review is cleared), and the production
// becomes active again. The caller schedules.
func (e *Engine) revise(ctx context.Context, all []store.Task, notes map[string]string, skip string, rootEvent func(*store.Task) string) error {
	below := map[string]bool{}
	for id := range notes {
		for _, d := range downstream(all, id) {
			below[d.ID] = true
		}
	}
	stopLive := func(t store.Task) {
		if (t.Status == StatusRunning || t.Status == StatusNeedsYou) && t.SessionID != "" {
			e.forget(t.SessionID)
			e.Starter.StopSession(t.SessionID, false)
		}
	}
	// Roots first, so their retry events come before the backlog ones.
	for _, t := range all {
		note, named := notes[t.ID]
		if t.ID == skip || !named || below[t.ID] {
			continue
		}
		stopLive(t)
		t.Status, t.Attempt = StatusQueued, t.Attempt+1
		t.Outcome, t.Note, t.Question = "", "", ""
		t.StartedAt, t.EndedAt = nil, nil
		t.RetryNote, t.AwaitingApproval, t.PendingReview = note, false, ""
		t.WaitUntil = nil
		ready, err := e.depsDone(ctx, t)
		if err != nil {
			return err
		}
		if !ready {
			t.Status = StatusBacklog
		}
		text := rootEvent(&t)
		if err := e.save(ctx, t, "retry", text); err != nil {
			return err
		}
	}
	for _, t := range all {
		if t.ID == skip || !below[t.ID] {
			continue
		}
		note := notes[t.ID] // "" when not named
		if t.Status == StatusBacklog {
			if t.RetryNote != note || t.AwaitingApproval || t.PendingReview != "" {
				t.RetryNote, t.AwaitingApproval, t.PendingReview = note, false, ""
				if err := e.save(ctx, t, "", ""); err != nil {
					return err
				}
			}
			continue
		}
		stopLive(t)
		t.Status, t.Outcome, t.Note, t.Question = StatusBacklog, "", "", ""
		t.StartedAt, t.EndedAt, t.WaitUntil = nil, nil, nil
		t.RetryNote, t.AwaitingApproval, t.PendingReview = note, false, ""
		if err := e.save(ctx, t, "status", statusText(StatusBacklog, "previous task retried")); err != nil {
			return err
		}
	}
	if len(all) == 0 {
		return nil
	}
	return e.Store.SetProductionStatus(ctx, all[0].ProductionID, ProductionActive)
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

// Stop ends a running, needs_you or waiting_quota task on the owner's
// request: its session is killed at once (no report grace) and the task fails.
func (e *Engine) Stop(ctx context.Context, taskID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, err := e.Store.GetTask(ctx, taskID)
	if err != nil {
		return err
	}
	if t.Status != StatusRunning && t.Status != StatusNeedsYou && t.Status != StatusWaitingQuota {
		return ErrConflict
	}
	return e.failStopped(ctx, t)
}

// Cancel ends a task that is not finished, for the owner dropping its job: a
// running, needs_you or waiting_quota task behaves like Stop, a queued or backlog task fails
// at once, and a done or failed task is left as it is.
func (e *Engine) Cancel(ctx context.Context, taskID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, err := e.Store.GetTask(ctx, taskID)
	if err != nil {
		return err
	}
	if t.Status == StatusDone || t.Status == StatusFailed {
		return nil
	}
	return e.failStopped(ctx, t)
}

// failStopped kills t's session, fails it as stopped by the owner and runs the
// schedule. The caller holds e.mu.
func (e *Engine) failStopped(ctx context.Context, t store.Task) error {
	// A waiting task's session was already stopped.
	if t.SessionID != "" && t.Status != StatusWaitingQuota {
		e.forget(t.SessionID)
		e.Starter.StopSession(t.SessionID, false)
	}
	now := e.now()
	t.Status, t.Note, t.Question, t.EndedAt = StatusFailed, noteStopped, "", &now
	t.AwaitingApproval, t.PendingReview, t.WaitUntil = false, "", nil
	if err := e.save(ctx, t, "status", statusText(t.Status, t.Note)); err != nil {
		return err
	}
	return e.schedule(ctx)
}

// missingError is Approve's error for missing outputs: it wraps ErrConflict
// and reads "required artifact missing: <pattern>, <pattern>".
type missingError struct{ missing []string }

func (m *missingError) Error() string { return noteMissingArtifacts + strings.Join(m.missing, ", ") }
func (m *missingError) Unwrap() error { return ErrConflict }

// othersDone reports whether every task of t's production but t is done.
func (e *Engine) othersDone(ctx context.Context, t store.Task) (bool, error) {
	tasks, err := e.Store.ListTasks(ctx, t.ProductionID)
	if err != nil {
		return false, err
	}
	for _, o := range tasks {
		if o.ID != t.ID && o.Status != StatusDone {
			return false, nil
		}
	}
	return true, nil
}

// Approve is the owner accepting a needs_you task (ErrConflict otherwise)
// whose required outputs exist (an error wrapping ErrConflict, reading
// "required artifact missing: …", otherwise). The task becomes done with
// "approved by the owner" added to its note, its live session is stopped with
// grace, and the schedule runs. Approving a task awaiting the final approval,
// or one that leaves every task of its production done, activates the
// production's draft assets.
func (e *Engine) Approve(ctx context.Context, taskID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, err := e.Store.GetTask(ctx, taskID)
	if err != nil {
		return err
	}
	if t.Status != StatusNeedsYou {
		return ErrConflict
	}
	p, err := e.Store.GetProduction(ctx, t.ProductionID)
	if err != nil {
		return err
	}
	missing, err := e.missingFor(ctx, p, t)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return &missingError{missing}
	}
	// Drafts first: a failure leaves the task as it was, so approving
	// again retries (activating is idempotent).
	finishes, err := e.othersDone(ctx, t)
	if err != nil {
		return err
	}
	if t.AwaitingApproval || finishes {
		if _, err := e.Store.ActivateDraftsOf(ctx, p.ID); err != nil {
			return err
		}
	}
	now := e.now()
	t.Status, t.Question, t.EndedAt, t.AwaitingApproval = StatusDone, "", &now, false
	t.PendingReview = ""
	t.Note = addNote(t.Note, noteApproved)
	e.clearDone(t.SessionID)
	if err := e.save(ctx, t, "approve", noteApproved); err != nil {
		return err
	}
	if t.SessionID != "" {
		e.forget(t.SessionID)
		if _, alive := e.Starter.SessionState(t.SessionID); alive {
			e.Starter.StopSession(t.SessionID, true)
		}
	}
	return e.schedule(ctx)
}

// Recover runs once at server start: running and needs_you tasks whose session
// is gone need the owner (note "session lost when the server stopped"); then schedules.
// Session IDs stay, so the saved logs can still be shown. It is idempotent:
// needs_you tasks without a session, or whose note already says the session
// ended, are left alone, and so are waiting_quota tasks: Tick resumes them.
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
			if t.SessionID == "" || t.AwaitingApproval || sessionEndNoted(t.Note) {
				continue // never started, stopped on purpose, or its end is already recorded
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
