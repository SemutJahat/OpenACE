package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"openace/internal/catalog"
	"openace/internal/store"
)

var ctx = context.Background()

// fakeStarter records calls; sessions are named <prefix><n>.
type fakeStarter struct {
	mu      sync.Mutex
	prefix  string
	n       int
	failErr error
	starts  []startCall
	stops   []string
	nowStop map[string]bool // stops without the report grace
	injects [][2]string
	state   map[string]string
	alive   map[string]bool
}

type startCall struct {
	task   store.Task
	prod   store.Production
	prompt string
	sid    string
}

func newFake(prefix string) *fakeStarter {
	return &fakeStarter{prefix: prefix, state: map[string]string{}, alive: map[string]bool{}, nowStop: map[string]bool{}}
}

func (f *fakeStarter) StartTask(t store.Task, p store.Production, prompt string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failErr != nil {
		return "", f.failErr
	}
	f.n++
	sid := fmt.Sprintf("%s%d", f.prefix, f.n)
	f.starts = append(f.starts, startCall{t, p, prompt, sid})
	f.state[sid], f.alive[sid] = "starting", true
	return sid, nil
}

func (f *fakeStarter) StopSession(sid string, grace bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stops = append(f.stops, sid)
	f.nowStop[sid] = !grace
	f.state[sid], f.alive[sid] = "exited", false
}

func (f *fakeStarter) Inject(sid, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.alive[sid] {
		return errors.New("sesi mati")
	}
	f.injects = append(f.injects, [2]string{sid, text})
	return nil
}

func (f *fakeStarter) SessionState(sid string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state[sid], f.alive[sid]
}

func (f *fakeStarter) kill(sid string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state[sid], f.alive[sid] = "exited", false
}

func (f *fakeStarter) stopped(sid string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.stops {
		if s == sid {
			return true
		}
	}
	return false
}

// stoppedNow reports whether sid was stopped without the report grace.
func (f *fakeStarter) stoppedNow(sid string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.nowStop[sid]
}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type rig struct {
	e       *Engine
	st      *store.Store
	fake    *fakeStarter
	clk     *clock
	root    string
	mu      sync.Mutex
	saved   []store.Task
	notices [][2]string // production ID, text
}

// noticeTexts returns the notices' texts in order.
func (r *rig) noticeTexts() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, n := range r.notices {
		out = append(out, n[1])
	}
	return out
}

func newRig(t *testing.T, maxParallel int) *rig {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lib := catalog.NewLibrary(st, nil)
	if err := lib.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	if err := lib.SaveTeam(ctx, catalog.Team{ID: "tim-uji", Name: "Tim Uji", ContentType: "video", Stages: []catalog.Stage{
		{ID: "research", Role: "researcher"},
		{ID: "script", Role: "scriptwriter", After: []string{"research"}},
	}}); err != nil {
		t.Fatal(err)
	}
	r := &rig{st: st, fake: newFake("s"), clk: &clock{now: time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)}, root: root}
	r.e = &Engine{Store: st, Library: lib, Starter: r.fake, MaxParallel: maxParallel, Now: r.clk.Now, OnChange: func(t store.Task) {
		r.mu.Lock()
		r.saved = append(r.saved, t)
		r.mu.Unlock()
	}}
	r.e.OnNotice = func(productionID, text string) {
		r.mu.Lock()
		r.notices = append(r.notices, [2]string{productionID, text})
		r.mu.Unlock()
	}
	return r
}

var allRoles = map[string]string{"researcher": "p1", "scriptwriter": "p2", "designer": "p4"}

func (r *rig) newProd(t *testing.T, teamID string) store.Production {
	t.Helper()
	p, _, err := r.e.NewProduction(ctx, NewProduction{Title: "Judul", Brief: "Isi brief", TeamID: teamID,
		Language: "id", Platforms: []string{"tiktok"}, Roles: allRoles, Root: r.root})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (r *rig) task(t *testing.T, prodID, stage string) store.Task {
	t.Helper()
	l, err := r.st.ListTasks(ctx, prodID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tk := range l {
		if tk.StageID == stage {
			return tk
		}
	}
	t.Fatalf("no task for stage %s", stage)
	return store.Task{}
}

func writeFile(t *testing.T, dir, rel string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("isi"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// addTeam saves a test team in the rig's library.
func (r *rig) addTeam(t *testing.T, tm catalog.Team) {
	t.Helper()
	if tm.Name == "" {
		tm.Name = tm.ID
	}
	if err := r.e.Library.SaveTeam(ctx, tm); err != nil {
		t.Fatal(err)
	}
}

func wantStatus(t *testing.T, tk store.Task, status string) {
	t.Helper()
	if tk.Status != status {
		t.Fatalf("task %s: status %q, want %q (note %q)", tk.StageID, tk.Status, status, tk.Note)
	}
}

func TestNewProductionCreatesFolderAndTasks(t *testing.T) {
	r := newRig(t, 0)
	p, tasks, err := r.e.NewProduction(ctx, NewProduction{Title: "Judul", Brief: "Isi brief", TeamID: "tim-uji",
		Language: "id", Platforms: []string{"tiktok"}, Roles: map[string]string{"researcher": "p1", "scriptwriter": "p2"}, Root: r.root})
	if err != nil {
		t.Fatal(err)
	}
	if p.ID == "" || p.Dir != filepath.Join(r.root, p.ID) || p.Status != "active" {
		t.Fatalf("%+v", p)
	}
	got, err := r.st.GetProduction(ctx, p.ID)
	if err != nil || got.Dir != p.Dir || got.TemplateID != "tim-uji" || got.Roles["researcher"] != "p1" {
		t.Fatalf("%v %+v", err, got)
	}
	for _, sub := range []string{"assets", "source", "research", "script", "design", "audio", "remotion", "renders", "export"} {
		if fi, err := os.Stat(filepath.Join(p.Dir, sub)); err != nil || !fi.IsDir() {
			t.Errorf("subfolder %s: %v", sub, err)
		}
	}
	brief, _ := os.ReadFile(filepath.Join(p.Dir, "brief.md"))
	if !strings.Contains(string(brief), "Judul") || !strings.Contains(string(brief), "Isi brief") {
		t.Errorf("brief.md: %q", brief)
	}
	want := catalog.ProductionInstructions(got)
	for _, f := range []string{"CLAUDE.md", "AGENTS.md"} {
		b, _ := os.ReadFile(filepath.Join(p.Dir, f))
		if string(b) != want {
			t.Errorf("%s: %q", f, b)
		}
	}
	if len(tasks) != 2 {
		t.Fatalf("%+v", tasks)
	}
	res, scr := tasks[0], tasks[1]
	if res.StageID != "research" || res.RoleID != "researcher" || res.ProfileID != "p1" || res.Status != "running" ||
		res.SessionID != "s1" || res.StartedAt == nil || !res.StartedAt.Equal(r.clk.Now()) || res.Attempt != 1 {
		t.Fatalf("research %+v", res)
	}
	if scr.StageID != "script" || scr.ProfileID != "p2" || scr.Status != "backlog" || len(scr.DependsOn) != 1 || scr.DependsOn[0] != res.ID {
		t.Fatalf("script %+v", scr)
	}
	if len(r.fake.starts) != 1 {
		t.Fatalf("starts %+v", r.fake.starts)
	}
	sc := r.fake.starts[0]
	if sc.task.ID != res.ID || sc.prod.Dir != p.Dir || !strings.Contains(sc.prompt, "research/research.md") || !strings.Contains(sc.prompt, "Researcher") {
		t.Fatalf("start call %+v", sc)
	}
	r.mu.Lock()
	n := len(r.saved)
	r.mu.Unlock()
	if n == 0 {
		t.Error("OnChange not called")
	}
}

func TestNewProductionRejects(t *testing.T) {
	r := newRig(t, 0)
	if _, _, err := r.e.NewProduction(ctx, NewProduction{Title: "x", TeamID: "tidak-ada", Roles: allRoles, Root: r.root}); err == nil {
		t.Error("unknown template accepted")
	}
	if _, _, err := r.e.NewProduction(ctx, NewProduction{Title: "x", TeamID: "tim-uji",
		Roles: map[string]string{"researcher": "p1"}, Root: r.root}); err == nil {
		t.Error("role without profile accepted")
	}
	// A team without stages makes no production.
	if err := r.e.Library.SaveTeam(ctx, catalog.Team{ID: "kosong", Name: "Kosong"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.e.NewProduction(ctx, NewProduction{Title: "x", TeamID: "kosong", Roles: allRoles, Root: r.root}); err == nil {
		t.Error("team without stages accepted")
	}
	if l, _ := r.st.ListProductions(ctx); len(l) != 0 {
		t.Errorf("rejected production stored: %+v", l)
	}
	if ents, _ := os.ReadDir(r.root); len(ents) != 0 {
		t.Errorf("rejected production left folders: %v", ents)
	}
}

func TestScheduleRespectsDepsAndLimit(t *testing.T) {
	r := newRig(t, 1)
	r.addTeam(t, catalog.Team{ID: "uji-paralel", Stages: []catalog.Stage{
		{ID: "a", Role: "researcher"},
		{ID: "b", Role: "designer"},
		{ID: "c", Role: "scriptwriter", After: []string{"a", "b"}},
	}})
	p := r.newProd(t, "uji-paralel")
	a, b, c := r.task(t, p.ID, "a"), r.task(t, p.ID, "b"), r.task(t, p.ID, "c")
	wantStatus(t, a, "running")
	wantStatus(t, b, "queued")
	wantStatus(t, c, "backlog")

	writeFile(t, p.Dir, "research/research.md")
	if err := r.e.Report(ctx, a.SessionID, a.ID, "done", "ok"); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r.task(t, p.ID, "a"), "done")
	b = r.task(t, p.ID, "b")
	wantStatus(t, b, "running")
	wantStatus(t, r.task(t, p.ID, "c"), "backlog")

	writeFile(t, p.Dir, "design/style.md")
	if err := r.e.Report(ctx, b.SessionID, b.ID, "done", "ok"); err != nil {
		t.Fatal(err)
	}
	c = r.task(t, p.ID, "c")
	wantStatus(t, c, "running")
	// c's prompt lists the outputs of both upstream roles as inputs
	last := r.fake.starts[len(r.fake.starts)-1]
	for _, in := range []string{"research/research.md", "design/style.md"} {
		if !strings.Contains(last.prompt, in) {
			t.Errorf("prompt lacks input %s", in)
		}
	}
}

func TestReportDoneNeedsArtifacts(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")
	if err := r.e.Report(ctx, res.SessionID, res.ID, "done", "selesai"); err != nil {
		t.Fatal(err)
	}
	got := r.task(t, p.ID, "research")
	wantStatus(t, got, "needs_you")
	if !strings.Contains(got.Note, "artefak wajib belum ada: research/research.md") {
		t.Fatalf("note %q", got.Note)
	}
	if r.fake.stopped(res.SessionID) {
		t.Fatal("needs_you session must stay alive")
	}
	wantStatus(t, r.task(t, p.ID, "script"), "backlog")

	// a symlink leaving the production folder does not count
	outside := filepath.Join(t.TempDir(), "luar.md")
	os.WriteFile(outside, []byte("x"), 0o644)
	if err := os.Symlink(outside, filepath.Join(p.Dir, "research", "research.md")); err != nil {
		t.Fatal(err)
	}
	if err := r.e.Report(ctx, res.SessionID, res.ID, "done", "selesai"); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r.task(t, p.ID, "research"), "needs_you")
	os.Remove(filepath.Join(p.Dir, "research", "research.md"))

	writeFile(t, p.Dir, "research/research.md")
	if err := r.e.Report(ctx, res.SessionID, res.ID, "done", "selesai"); err != nil {
		t.Fatal(err)
	}
	got = r.task(t, p.ID, "research")
	wantStatus(t, got, "done")
	if got.Outcome != "done" || got.EndedAt == nil {
		t.Fatalf("%+v", got)
	}
	if !r.fake.stopped(res.SessionID) {
		t.Fatal("done session must be stopped")
	}
	wantStatus(t, r.task(t, p.ID, "script"), "running")
}

func TestReportOutcomes(t *testing.T) {
	cases := []struct {
		outcome, status, label string
		stop                   bool
	}{
		{"done", "done", "Selesai", true},
		{"partly", "needs_you", "Sebagian", false},
		{"nothing", "needs_you", "Tidak ada hasil", false},
		{"blocked", "needs_you", "Terhambat", false},
		{"refused", "needs_you", "Ditolak", false},
		{"failed", "failed", "Gagal", true},
	}
	for _, c := range cases {
		t.Run(c.outcome, func(t *testing.T) {
			r := newRig(t, 0)
			p := r.newProd(t, "tim-uji")
			writeFile(t, p.Dir, "research/research.md")
			res := r.task(t, p.ID, "research")
			if err := r.e.Report(ctx, res.SessionID, res.ID, c.outcome, "catatan agent"); err != nil {
				t.Fatal(err)
			}
			got := r.task(t, p.ID, "research")
			wantStatus(t, got, c.status)
			if got.Outcome != c.outcome {
				t.Errorf("outcome %q", got.Outcome)
			}
			if got.Note != "catatan agent" {
				t.Errorf("note %q", got.Note)
			}
			if r.fake.stopped(res.SessionID) != c.stop {
				t.Errorf("stopped=%v want %v", !c.stop, c.stop)
			}
			ev, _ := r.st.ListTaskEvents(ctx, res.ID)
			found := false
			for _, e := range ev {
				if e.Kind == "report" && e.Text == c.label+": catatan agent" {
					found = true
				}
			}
			if !found {
				t.Errorf("no report event: %+v", ev)
			}
		})
	}
	t.Run("bad", func(t *testing.T) {
		r := newRig(t, 0)
		p := r.newProd(t, "tim-uji")
		res := r.task(t, p.ID, "research")
		if err := r.e.Report(ctx, res.SessionID, res.ID, "selesai", ""); !errors.Is(err, ErrBadOutcome) {
			t.Fatalf("want ErrBadOutcome, got %v", err)
		}
		wantStatus(t, r.task(t, p.ID, "research"), "running")
	})
}

func TestReportForbiddenAndConflict(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res, scr := r.task(t, p.ID, "research"), r.task(t, p.ID, "script")
	writeFile(t, p.Dir, "research/research.md")

	if err := r.e.Report(ctx, "palsu", res.ID, "done", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("other session: %v", err)
	}
	if err := r.e.Report(ctx, res.SessionID, scr.ID, "done", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("not its task: %v", err)
	}
	wantStatus(t, r.task(t, p.ID, "research"), "running")
	if err := r.e.Report(ctx, res.SessionID, "tidak-ada", "done", ""); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown task: %v", err)
	}

	if err := r.e.Report(ctx, res.SessionID, res.ID, "done", ""); err != nil {
		t.Fatal(err)
	}
	if err := r.e.Report(ctx, res.SessionID, res.ID, "failed", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("second report: %v", err)
	}
	wantStatus(t, r.task(t, p.ID, "research"), "done")

	scr = r.task(t, p.ID, "script")
	wantStatus(t, scr, "running")
	if err := r.e.Stop(ctx, scr.ID); err != nil {
		t.Fatal(err)
	}
	got := r.task(t, p.ID, "script")
	wantStatus(t, got, "failed")
	if got.Note != "dihentikan pemilik" || !r.fake.stopped(scr.SessionID) || got.EndedAt == nil {
		t.Fatalf("%+v", got)
	}
	// the owner's stop kills at once; a done report keeps the grace
	if !r.fake.stoppedNow(scr.SessionID) || r.fake.stoppedNow(res.SessionID) || !r.fake.stopped(res.SessionID) {
		t.Fatalf("stop kinds: owner now=%v, report now=%v", r.fake.stoppedNow(scr.SessionID), r.fake.stoppedNow(res.SessionID))
	}
	if err := r.e.Report(ctx, scr.SessionID, scr.ID, "done", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("report after stop: %v", err)
	}
	wantStatus(t, r.task(t, p.ID, "script"), "failed")
	if err := r.e.Stop(ctx, scr.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("stop twice: %v", err)
	}
}

func TestTurnDoneWithoutReport(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")
	r.e.SessionChanged(ctx, res.SessionID, "done", nil)
	r.clk.advance(20 * time.Second)
	r.e.Tick(ctx)
	wantStatus(t, r.task(t, p.ID, "research"), "running")

	// working again resets the timer
	r.e.SessionChanged(ctx, res.SessionID, "working", nil)
	r.e.SessionChanged(ctx, res.SessionID, "done", nil)
	r.clk.advance(25 * time.Second)
	r.e.Tick(ctx)
	wantStatus(t, r.task(t, p.ID, "research"), "running")

	r.clk.advance(6 * time.Second)
	r.e.Tick(ctx)
	got := r.task(t, p.ID, "research")
	wantStatus(t, got, "needs_you")
	if got.Note != "giliran selesai tanpa laporan" {
		t.Fatalf("note %q", got.Note)
	}
	if r.fake.stopped(res.SessionID) || got.SessionID != res.SessionID {
		t.Fatal("session must stay alive for the owner")
	}
	// the agent may still report afterwards
	writeFile(t, p.Dir, "research/research.md")
	if err := r.e.Report(ctx, res.SessionID, res.ID, "done", ""); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r.task(t, p.ID, "research"), "done")
}

func TestExitWithoutReportFails(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")
	code := 1
	r.e.SessionChanged(ctx, res.SessionID, "exited", &code)
	got := r.task(t, p.ID, "research")
	wantStatus(t, got, "failed")
	if got.Note != "sesi berakhir tanpa laporan" || got.EndedAt == nil {
		t.Fatalf("%+v", got)
	}

	// needs_you: status stays, session kept (its log stays viewable), note extended
	p2 := r.newProd(t, "tim-uji")
	res2 := r.task(t, p2.ID, "research")
	if err := r.e.Report(ctx, res2.SessionID, res2.ID, "blocked", "butuh akses"); err != nil {
		t.Fatal(err)
	}
	r.fake.kill(res2.SessionID)
	r.e.SessionChanged(ctx, res2.SessionID, "exited", &code)
	got = r.task(t, p2.ID, "research")
	wantStatus(t, got, "needs_you")
	if got.SessionID != res2.SessionID || got.Note != "butuh akses; sesi berakhir" {
		t.Fatalf("%+v", got)
	}
	// a repeated exit changes nothing
	evBefore, _ := r.st.ListTaskEvents(ctx, res2.ID)
	r.e.SessionChanged(ctx, res2.SessionID, "exited", &code)
	evAfter, _ := r.st.ListTaskEvents(ctx, res2.ID)
	if got := r.task(t, p2.ID, "research"); got.Note != "butuh akses; sesi berakhir" || len(evAfter) != len(evBefore) {
		t.Fatalf("second exit: %+v, events %d -> %d", got, len(evBefore), len(evAfter))
	}
	// the dead session takes no answer
	if err := r.e.Answer(ctx, res2.ID, "ya"); !errors.Is(err, ErrConflict) {
		t.Fatalf("answer to dead session: %v", err)
	}
	// unknown or finished sessions are ignored
	r.e.SessionChanged(ctx, "tidak-ada", "exited", nil)
	r.e.SessionChanged(ctx, res.SessionID, "exited", nil)
	wantStatus(t, r.task(t, p.ID, "research"), "failed")
}

func TestRetryResetsDownstream(t *testing.T) {
	r := newRig(t, 0)
	r.addTeam(t, catalog.Team{ID: "uji-rantai", Stages: []catalog.Stage{
		{ID: "a", Role: "researcher"},
		{ID: "b", Role: "scriptwriter", After: []string{"a"}},
		{ID: "c", Role: "designer", After: []string{"b"}},
	}})
	p := r.newProd(t, "uji-rantai")
	writeFile(t, p.Dir, "research/research.md")
	writeFile(t, p.Dir, "script/script.md")
	writeFile(t, p.Dir, "script/storyboard.json")
	a := r.task(t, p.ID, "a")
	if err := r.e.Retry(ctx, a.ID, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("retry running: %v", err)
	}
	r.e.Report(ctx, a.SessionID, a.ID, "done", "")
	b := r.task(t, p.ID, "b")
	r.e.Report(ctx, b.SessionID, b.ID, "done", "")
	c := r.task(t, p.ID, "c")
	wantStatus(t, c, "running")

	if err := r.e.Retry(ctx, a.ID, "p9"); err != nil {
		t.Fatal(err)
	}
	a2 := r.task(t, p.ID, "a")
	wantStatus(t, a2, "running")
	if a2.Attempt != 2 || a2.ProfileID != "p9" || a2.Outcome != "" || a2.SessionID == a.SessionID || a2.EndedAt != nil {
		t.Fatalf("%+v", a2)
	}
	last := r.fake.starts[len(r.fake.starts)-1]
	if last.task.ID != a.ID || last.task.ProfileID != "p9" {
		t.Fatalf("restart %+v", last.task)
	}
	for _, s := range []string{"b", "c"} {
		got := r.task(t, p.ID, s)
		wantStatus(t, got, "backlog")
		if got.Outcome != "" || got.StartedAt != nil || got.EndedAt != nil {
			t.Fatalf("%+v", got)
		}
	}
	if !r.fake.stopped(c.SessionID) || !r.fake.stoppedNow(c.SessionID) {
		t.Fatal("running downstream session must be stopped")
	}
	ev, _ := r.st.ListTaskEvents(ctx, a.ID)
	found := false
	for _, e := range ev {
		found = found || e.Kind == "retry"
	}
	if !found {
		t.Fatalf("no retry event %+v", ev)
	}
	// a stale report from the stopped downstream session is rejected
	if err := r.e.Report(ctx, c.SessionID, c.ID, "done", ""); !errors.Is(err, ErrConflict) && !errors.Is(err, ErrForbidden) {
		t.Fatalf("stale report: %v", err)
	}
	// the chain runs again
	r.e.Report(ctx, a2.SessionID, a2.ID, "done", "")
	wantStatus(t, r.task(t, p.ID, "b"), "running")
}

func TestRetryReopensProduction(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	writeFile(t, p.Dir, "research/research.md")
	writeFile(t, p.Dir, "script/script.md")
	writeFile(t, p.Dir, "script/storyboard.json")
	res := r.task(t, p.ID, "research")
	r.e.Report(ctx, res.SessionID, res.ID, "done", "")
	scr := r.task(t, p.ID, "script")
	r.e.Report(ctx, scr.SessionID, scr.ID, "done", "")
	if got, _ := r.st.GetProduction(ctx, p.ID); got.Status != "done" {
		t.Fatal(got.Status)
	}
	if err := r.e.Retry(ctx, scr.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.st.GetProduction(ctx, p.ID); got.Status != "active" {
		t.Fatal(got.Status)
	}
	if got := r.task(t, p.ID, "script"); got.Attempt != 2 || got.ProfileID != "p2" {
		t.Fatalf("%+v", got)
	}
}

// A production keeps working after its team is deleted from the library:
// retrying a task still starts it, and the prompt lists the role's outputs.
func TestRetryTaskOfRetiredTeam(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	writeFile(t, p.Dir, "research/research.md")
	res := r.task(t, p.ID, "research")
	if err := r.e.Report(ctx, res.SessionID, res.ID, "done", ""); err != nil {
		t.Fatal(err)
	}
	if err := r.e.Library.DeleteTeam(ctx, "tim-uji"); err != nil {
		t.Fatal(err)
	}
	before := len(r.fake.starts)
	if err := r.e.Retry(ctx, res.ID, ""); err != nil {
		t.Fatalf("retry setelah team dihapus: %v", err)
	}
	if len(r.fake.starts) <= before {
		t.Fatal("tugas tidak dimulai ulang")
	}
	if last := r.fake.starts[len(r.fake.starts)-1]; !strings.Contains(last.prompt, "research/research.md") {
		t.Errorf("prompt tanpa output peran: %q", last.prompt)
	}
}

// An old Clone & Reproduce production: its team is retired and RetireBuiltins
// ran, yet retrying its cloner task still builds the prompt.
func TestRetryClonerTaskAfterRetire(t *testing.T) {
	r := newRig(t, 0)
	if err := r.e.Library.SaveRole(ctx, catalog.Role{ID: "cloner", Name: "Cloner", Goal: "g", Instructions: "i",
		Outputs: []string{"source/blueprint.md"}}); err != nil {
		t.Fatal(err)
	}
	r.addTeam(t, catalog.Team{ID: "tim-clone", Stages: []catalog.Stage{{ID: "clone", Role: "cloner"}}})
	p, _, err := r.e.NewProduction(ctx, NewProduction{Title: "Judul", Brief: "b", TeamID: "tim-clone",
		Language: "id", Roles: map[string]string{"cloner": "p3"}, Root: r.root})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, p.Dir, "source/blueprint.md")
	tk := r.task(t, p.ID, "clone")
	if err := r.e.Report(ctx, tk.SessionID, tk.ID, "done", ""); err != nil {
		t.Fatal(err)
	}
	if err := r.e.Library.DeleteTeam(ctx, "tim-clone"); err != nil {
		t.Fatal(err)
	}
	if err := r.e.Library.RetireBuiltins(ctx); err != nil {
		t.Fatal(err)
	}
	before := len(r.fake.starts)
	if err := r.e.Retry(ctx, tk.ID, ""); err != nil {
		t.Fatalf("retry tugas cloner: %v", err)
	}
	if len(r.fake.starts) <= before {
		t.Fatal("tugas tidak dimulai ulang")
	}
	if last := r.fake.starts[len(r.fake.starts)-1]; !strings.Contains(last.prompt, "source/blueprint.md") {
		t.Errorf("prompt tanpa output peran: %q", last.prompt)
	}
}

func TestAskAnswerInjects(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")
	if err := r.e.Answer(ctx, res.ID, "x"); !errors.Is(err, ErrConflict) {
		t.Fatalf("answer without question: %v", err)
	}
	if err := r.e.Ask(ctx, "palsu", res.ID, "Bahasa apa?"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("ask from other session: %v", err)
	}
	if err := r.e.Ask(ctx, res.SessionID, res.ID, "Bahasa apa?"); err != nil {
		t.Fatal(err)
	}
	got := r.task(t, p.ID, "research")
	wantStatus(t, got, "needs_you")
	if got.Question != "Bahasa apa?" {
		t.Fatalf("%+v", got)
	}
	if err := r.e.Ask(ctx, res.SessionID, res.ID, "lagi?"); !errors.Is(err, ErrConflict) {
		t.Fatalf("ask while needs_you: %v", err)
	}
	if err := r.e.Answer(ctx, res.ID, "Indonesia"); err != nil {
		t.Fatal(err)
	}
	if len(r.fake.injects) != 1 || r.fake.injects[0] != [2]string{res.SessionID, "Indonesia\r"} {
		t.Fatalf("injects %v", r.fake.injects)
	}
	got = r.task(t, p.ID, "research")
	wantStatus(t, got, "running")
	if got.Question != "" {
		t.Fatalf("%+v", got)
	}
	kinds := map[string]bool{}
	ev, _ := r.st.ListTaskEvents(ctx, res.ID)
	for _, e := range ev {
		kinds[e.Kind] = true
	}
	if !kinds["ask"] || !kinds["answer"] {
		t.Fatalf("events %+v", ev)
	}
	// dead session: answer rejected, question kept
	r.e.Ask(ctx, res.SessionID, res.ID, "Lagi?")
	r.fake.kill(res.SessionID)
	if err := r.e.Answer(ctx, res.ID, "ya"); !errors.Is(err, ErrConflict) {
		t.Fatalf("answer dead session: %v", err)
	}
	if got := r.task(t, p.ID, "research"); got.Question != "Lagi?" || got.Status != "needs_you" {
		t.Fatalf("%+v", got)
	}
}

func TestRecoverAfterRestart(t *testing.T) {
	r := newRig(t, 2)
	pa := r.newProd(t, "tim-uji") // s1 running
	pb := r.newProd(t, "tim-uji") // s2 running
	b := r.task(t, pb.ID, "research")
	if err := r.e.Ask(ctx, b.SessionID, b.ID, "Siapa?"); err != nil {
		t.Fatal(err)
	}
	pc := r.newProd(t, "tim-uji") // s3 running
	pd := r.newProd(t, "tim-uji") // queued
	wantStatus(t, r.task(t, pd.ID, "research"), "queued")

	// the server restarts: only b's session survived
	f2 := newFake("x")
	f2.state["s2"], f2.alive["s2"] = "waiting", true
	e2 := &Engine{Store: r.st, Library: r.e.Library, Starter: f2, MaxParallel: 2, Now: r.clk.Now}
	if err := e2.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	for _, pid := range []string{pa.ID, pc.ID} {
		got := r.task(t, pid, "research")
		wantStatus(t, got, "needs_you")
		if got.Note != "sesi hilang saat server mati" || got.SessionID == "" {
			t.Fatalf("%+v", got)
		}
	}
	gotB := r.task(t, pb.ID, "research")
	wantStatus(t, gotB, "needs_you")
	if gotB.SessionID != "s2" || gotB.Question != "Siapa?" {
		t.Fatalf("%+v", gotB)
	}
	gotD := r.task(t, pd.ID, "research")
	wantStatus(t, gotD, "running")
	if gotD.SessionID != "x1" {
		t.Fatalf("%+v", gotD)
	}
}

func TestProductionDoneWhenAllDone(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	writeFile(t, p.Dir, "research/research.md")
	res := r.task(t, p.ID, "research")
	r.e.Report(ctx, res.SessionID, res.ID, "done", "")
	if got, _ := r.st.GetProduction(ctx, p.ID); got.Status != "active" {
		t.Fatal(got.Status)
	}
	writeFile(t, p.Dir, "script/script.md")
	writeFile(t, p.Dir, "script/storyboard.json")
	scr := r.task(t, p.ID, "script")
	if err := r.e.Report(ctx, scr.SessionID, scr.ID, "done", ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.st.GetProduction(ctx, p.ID); got.Status != "done" {
		t.Fatal(got.Status)
	}
}

func TestStartFailureNeedsYou(t *testing.T) {
	r := newRig(t, 0)
	r.fake.failErr = errors.New("profil hilang")
	p := r.newProd(t, "tim-uji")
	got := r.task(t, p.ID, "research")
	wantStatus(t, got, "needs_you")
	if !strings.Contains(got.Note, "profil hilang") || got.SessionID != "" {
		t.Fatalf("%+v", got)
	}
	// it does not consume a slot nor get retried on the next schedule
	r.fake.failErr = nil
	if err := r.e.Schedule(ctx); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r.task(t, p.ID, "research"), "needs_you")
	if err := r.e.Retry(ctx, got.ID, ""); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r.task(t, p.ID, "research"), "running")
}

func TestTaskPromptFor(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	scr := r.task(t, p.ID, "script")
	s, err := r.e.TaskPromptFor(ctx, scr.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"Scriptwriter", "script/script.md", "research/research.md", "Judul"} {
		if !strings.Contains(s, w) {
			t.Errorf("prompt lacks %q", w)
		}
	}
	if _, err := r.e.TaskPromptFor(ctx, "tidak-ada"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestConcurrentCallsAreSafe(t *testing.T) {
	r := newRig(t, 2)
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")
	writeFile(t, p.Dir, "research/research.md")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			switch i % 4 {
			case 0:
				r.e.Tick(ctx)
			case 1:
				r.e.Schedule(ctx)
			case 2:
				r.e.SessionChanged(ctx, res.SessionID, "working", nil)
			case 3:
				r.e.Report(ctx, res.SessionID, res.ID, "done", "")
			}
		}(i)
	}
	wg.Wait()
	wantStatus(t, r.task(t, p.ID, "research"), "done")
	if l, _ := r.st.ListTasksByStatus(ctx, "running"); len(l) != 1 {
		t.Fatalf("running %+v", l)
	}
}

func TestTurnDoneWithoutHooks(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")

	// idle before any working (a hooked agent before its first hook) starts no timer
	r.e.SessionChanged(ctx, res.SessionID, "idle", nil)
	r.clk.advance(31 * time.Second)
	r.e.Tick(ctx)
	wantStatus(t, r.task(t, p.ID, "research"), "running")

	// an unhooked agent goes working -> idle when its turn ends
	r.e.SessionChanged(ctx, res.SessionID, "working", nil)
	r.e.SessionChanged(ctx, res.SessionID, "idle", nil)
	r.clk.advance(20 * time.Second)
	r.e.Tick(ctx)
	wantStatus(t, r.task(t, p.ID, "research"), "running")

	// working again resets the timer
	r.e.SessionChanged(ctx, res.SessionID, "working", nil)
	r.e.SessionChanged(ctx, res.SessionID, "idle", nil)
	r.clk.advance(25 * time.Second)
	r.e.Tick(ctx)
	wantStatus(t, r.task(t, p.ID, "research"), "running")

	r.clk.advance(6 * time.Second)
	r.e.Tick(ctx)
	got := r.task(t, p.ID, "research")
	wantStatus(t, got, "needs_you")
	if got.Note != "giliran selesai tanpa laporan" || r.fake.stopped(res.SessionID) {
		t.Fatalf("%+v", got)
	}
}

func TestBadInput(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")
	if err := r.e.Ask(ctx, res.SessionID, res.ID, "  "); !errors.Is(err, ErrBadInput) {
		t.Fatalf("empty question: %v", err)
	}
	wantStatus(t, r.task(t, p.ID, "research"), "running")
	if err := r.e.Ask(ctx, res.SessionID, res.ID, "Bahasa?"); err != nil {
		t.Fatal(err)
	}
	if err := r.e.Answer(ctx, res.ID, " \t"); !errors.Is(err, ErrBadInput) {
		t.Fatalf("empty answer: %v", err)
	}
	if got := r.task(t, p.ID, "research"); got.Status != "needs_you" || got.Question != "Bahasa?" || len(r.fake.injects) != 0 {
		t.Fatalf("%+v %v", got, r.fake.injects)
	}
}

func TestGlobOutputNeedsRegularFile(t *testing.T) {
	r := newRig(t, 0)
	r.addTeam(t, catalog.Team{ID: "uji-narasi", Stages: []catalog.Stage{{ID: "n", Role: "narrator"}}})
	p, _, err := r.e.NewProduction(ctx, NewProduction{Title: "x", TeamID: "uji-narasi",
		Roles: map[string]string{"narrator": "p5"}, Root: r.root})
	if err != nil {
		t.Fatal(err)
	}
	n := r.task(t, p.ID, "n")
	writeFile(t, p.Dir, "audio/alignment.json")
	// a directory matching the glob is not a file
	if err := os.MkdirAll(filepath.Join(p.Dir, "audio", "adegan1.mp3"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.e.Report(ctx, n.SessionID, n.ID, "done", ""); err != nil {
		t.Fatal(err)
	}
	got := r.task(t, p.ID, "n")
	wantStatus(t, got, "needs_you")
	if got.Note != "artefak wajib belum ada: audio/*.mp3" {
		t.Fatalf("note %q", got.Note)
	}
	writeFile(t, p.Dir, "audio/adegan2.mp3")
	if err := r.e.Report(ctx, n.SessionID, n.ID, "done", ""); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r.task(t, p.ID, "n"), "done")
}

func TestRecoverIsIdempotent(t *testing.T) {
	r := newRig(t, 1)
	pa := r.newProd(t, "tim-uji") // s1 running
	pb := r.newProd(t, "tim-uji") // queued
	f2 := newFake("x")
	e2 := &Engine{Store: r.st, Library: r.e.Library, Starter: f2, MaxParallel: 1, Now: r.clk.Now}
	if err := e2.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	snapshot := func() ([]store.Task, int) {
		var all []store.Task
		events := 0
		for _, pid := range []string{pa.ID, pb.ID} {
			l, _ := r.st.ListTasks(ctx, pid)
			for _, tk := range l {
				ev, _ := r.st.ListTaskEvents(ctx, tk.ID)
				events += len(ev)
			}
			all = append(all, l...)
		}
		return all, events
	}
	before, evBefore := snapshot()
	wantStatus(t, r.task(t, pa.ID, "research"), "needs_you")
	wantStatus(t, r.task(t, pb.ID, "research"), "running")
	if err := e2.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	after, evAfter := snapshot()
	if len(f2.starts) != 1 || evAfter != evBefore || len(before) != len(after) {
		t.Fatalf("second recover changed things: starts %d events %d->%d", len(f2.starts), evBefore, evAfter)
	}
	for i := range before {
		if before[i].Status != after[i].Status || before[i].SessionID != after[i].SessionID || before[i].Note != after[i].Note {
			t.Fatalf("task changed: %+v -> %+v", before[i], after[i])
		}
	}
}

func TestRetryFromNeedsYouStopsOwnSession(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")
	if err := r.e.Report(ctx, res.SessionID, res.ID, "partly", "setengah"); err != nil {
		t.Fatal(err)
	}
	if r.fake.stopped(res.SessionID) {
		t.Fatal("needs_you session stopped too early")
	}
	if err := r.e.Retry(ctx, res.ID, ""); err != nil {
		t.Fatal(err)
	}
	if !r.fake.stopped(res.SessionID) || !r.fake.stoppedNow(res.SessionID) {
		t.Fatal("old session not stopped at once")
	}
	got := r.task(t, p.ID, "research")
	wantStatus(t, got, "running")
	if got.SessionID == res.SessionID || got.SessionID == "" || got.Attempt != 2 {
		t.Fatalf("%+v", got)
	}
}

func TestOnChangeForEachChange(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res, scr := r.task(t, p.ID, "research"), r.task(t, p.ID, "script")
	writeFile(t, p.Dir, "research/research.md")
	if err := r.e.Report(ctx, res.SessionID, res.ID, "done", ""); err != nil {
		t.Fatal(err)
	}
	statuses := func(id string) []string {
		r.mu.Lock()
		defer r.mu.Unlock()
		var out []string
		for _, tk := range r.saved {
			if tk.ID == id {
				out = append(out, tk.Status)
			}
		}
		return out
	}
	if got := strings.Join(statuses(res.ID), ","); got != "backlog,queued,running,done" {
		t.Errorf("research changes %s", got)
	}
	if got := strings.Join(statuses(scr.ID), ","); got != "backlog,queued,running" {
		t.Errorf("script changes %s", got)
	}
	// every published change matches what was stored
	r.mu.Lock()
	last := r.saved[len(r.saved)-1]
	r.mu.Unlock()
	stored, _ := r.st.GetTask(ctx, last.ID)
	if stored.Status != last.Status || stored.SessionID != last.SessionID {
		t.Errorf("published %+v, stored %+v", last, stored)
	}
}

func TestAnswerWithoutQuestion(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")
	if err := r.e.Report(ctx, res.SessionID, res.ID, "partly", "setengah"); err != nil {
		t.Fatal(err)
	}
	got := r.task(t, p.ID, "research")
	wantStatus(t, got, "needs_you")
	if got.Question != "" {
		t.Fatalf("%+v", got)
	}
	if err := r.e.Answer(ctx, res.ID, "lanjutkan"); err != nil {
		t.Fatal(err)
	}
	if len(r.fake.injects) != 1 || r.fake.injects[0] != [2]string{res.SessionID, "lanjutkan\r"} {
		t.Fatalf("injects %v", r.fake.injects)
	}
	got = r.task(t, p.ID, "research")
	wantStatus(t, got, "running")
	ev, _ := r.st.ListTaskEvents(ctx, res.ID)
	answered := false
	for _, e := range ev {
		answered = answered || (e.Kind == "answer" && e.Text == "lanjutkan")
	}
	if !answered {
		t.Fatalf("no answer event: %+v", ev)
	}
	// running: no answer box, no answer
	if err := r.e.Answer(ctx, res.ID, "lagi"); !errors.Is(err, ErrConflict) {
		t.Fatalf("answer while running: %v", err)
	}
}

func TestAnswerTooLong(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")
	if err := r.e.Ask(ctx, res.SessionID, res.ID, "Apa?"); err != nil {
		t.Fatal(err)
	}
	err := r.e.Answer(ctx, res.ID, strings.Repeat("a", MaxAnswerBytes+1))
	if !errors.Is(err, ErrBadInput) || !strings.Contains(err.Error(), "jawaban terlalu panjang") {
		t.Fatalf("long answer: %v", err)
	}
	if len(r.fake.injects) != 0 {
		t.Fatalf("injects %v", r.fake.injects)
	}
	wantStatus(t, r.task(t, p.ID, "research"), "needs_you")
	if err := r.e.Answer(ctx, res.ID, strings.Repeat("a", MaxAnswerBytes)); err != nil {
		t.Fatalf("answer at the limit: %v", err)
	}
}

func TestStartRefusedStaysQueued(t *testing.T) {
	r := newRig(t, 0)
	r.fake.failErr = fmt.Errorf("%w: server berhenti", ErrUnavailable)
	p := r.newProd(t, "tim-uji")
	got := r.task(t, p.ID, "research")
	wantStatus(t, got, "queued")
	if got.Note != "" || got.SessionID != "" {
		t.Fatalf("%+v", got)
	}
	// the next start picks it up
	r.fake.failErr = nil
	if err := r.e.Schedule(ctx); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r.task(t, p.ID, "research"), "running")
}

func TestRecoverLeavesEndedSessions(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")
	if err := r.e.Report(ctx, res.SessionID, res.ID, "blocked", "butuh akses"); err != nil {
		t.Fatal(err)
	}
	r.fake.kill(res.SessionID)
	r.e.SessionChanged(ctx, res.SessionID, "exited", nil)
	r.fake.failErr = errors.New("profil hilang")
	p2 := r.newProd(t, "tim-uji")
	before := []store.Task{r.task(t, p.ID, "research"), r.task(t, p2.ID, "research")}

	e2 := &Engine{Store: r.st, Library: r.e.Library, Starter: newFake("x"), Now: r.clk.Now}
	if err := e2.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	after := []store.Task{r.task(t, p.ID, "research"), r.task(t, p2.ID, "research")}
	for i := range before {
		if before[i].Status != after[i].Status || before[i].Note != after[i].Note || before[i].SessionID != after[i].SessionID {
			t.Fatalf("recover changed %+v -> %+v", before[i], after[i])
		}
	}
}

func TestEventTextsIndonesian(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")
	if err := r.e.Report(ctx, res.SessionID, res.ID, "blocked", "butuh akses"); err != nil {
		t.Fatal(err)
	}
	r.e.SessionChanged(ctx, res.SessionID, "exited", nil)
	var texts []string
	ev, _ := r.st.ListTaskEvents(ctx, res.ID)
	for _, e := range ev {
		texts = append(texts, e.Kind+"="+e.Text)
	}
	// events of one instant come back in any order
	slices.Sort(texts)
	want := "report=Terhambat: butuh akses|status=Antre|status=Butuh kamu: butuh akses; sesi berakhir|status=Dikerjakan"
	if got := strings.Join(texts, "|"); got != want {
		t.Fatalf("events\n got %s\nwant %s", got, want)
	}
	scr := r.task(t, p.ID, "script")
	ev, _ = r.st.ListTaskEvents(ctx, scr.ID)
	if len(ev) != 0 {
		t.Fatalf("backlog task events %+v", ev)
	}
}

func TestRetryEventNamesChangedProfile(t *testing.T) {
	r := newRig(t, 0)
	prof, err := r.st.CreateProfile(ctx, store.AgentProfile{Name: "Codex cepat", AgentID: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")
	lastRetry := func() string {
		t.Helper()
		ev, _ := r.st.ListTaskEvents(ctx, res.ID)
		for i := len(ev) - 1; i >= 0; i-- {
			if ev[i].Kind == "retry" {
				return ev[i].Text
			}
		}
		t.Fatal("no retry event")
		return ""
	}
	r.e.Report(ctx, res.SessionID, res.ID, "failed", "")
	// the same profile is not mentioned
	if err := r.e.Retry(ctx, res.ID, res.ProfileID); err != nil {
		t.Fatal(err)
	}
	if got := lastRetry(); got != "percobaan ke-2" {
		t.Fatalf("retry same profile: %q", got)
	}
	cur := r.task(t, p.ID, "research")
	r.e.Report(ctx, cur.SessionID, cur.ID, "failed", "")
	r.clk.advance(time.Second) // events of one instant have no order
	if err := r.e.Retry(ctx, res.ID, prof.ID); err != nil {
		t.Fatal(err)
	}
	if got := lastRetry(); got != "percobaan ke-3, profil Codex cepat" {
		t.Fatalf("retry new profile: %q", got)
	}
	if got := r.task(t, p.ID, "research"); got.ProfileID != prof.ID {
		t.Fatalf("%+v", got)
	}
}

func (r *rig) lastPrompt(t *testing.T) string {
	t.Helper()
	r.fake.mu.Lock()
	defer r.fake.mu.Unlock()
	if len(r.fake.starts) == 0 {
		t.Fatal("no task started")
	}
	return r.fake.starts[len(r.fake.starts)-1].prompt
}

func TestPromptListsRoleSkills(t *testing.T) {
	r := newRig(t, 0)
	descs := map[string]string{"research-sources": "Cara mencari dan mencatat sumber.", "content-blueprint": "Blueprint."}
	r.e.SkillInfo = func(name string) (string, bool) { d, ok := descs[name]; return d, ok }
	role, err := r.e.Library.Role(ctx, "researcher")
	if err != nil {
		t.Fatal(err)
	}
	role.Skills = []string{"research-sources", "sudah-dihapus"}
	if err := r.e.Library.SaveRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	p := r.newProd(t, "tim-uji")
	prompt := r.lastPrompt(t)
	for _, w := range []string{"research-sources", "Cara mencari dan mencatat sumber.",
		`"$OPENACE_BIN" skill show <nama>`, `"$OPENACE_BIN" skill path <nama>`} {
		if !strings.Contains(prompt, w) {
			t.Errorf("prompt lacks %q:\n%s", w, prompt)
		}
	}
	for _, w := range []string{"sudah-dihapus", "content-blueprint"} {
		if strings.Contains(prompt, w) {
			t.Errorf("prompt names %q:\n%s", w, prompt)
		}
	}
	instr, err := os.ReadFile(filepath.Join(p.Dir, "CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`"$OPENACE_BIN" skill show <nama>`, `"$OPENACE_BIN" skill path <nama>`} {
		if !strings.Contains(string(instr), w) {
			t.Errorf("CLAUDE.md lacks %q", w)
		}
	}

	// Without SkillInfo the names are still listed.
	r.e.SkillInfo = nil
	scr := r.task(t, p.ID, "script")
	s, err := r.e.TaskPromptFor(ctx, scr.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"script-short-explainer", "storyboard-format", "platform-specs"} {
		if !strings.Contains(s, w) {
			t.Errorf("script prompt lacks %q", w)
		}
	}
}

func TestRoleEditAppliesToNextStart(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")
	if strings.Contains(r.lastPrompt(t), "INSTRUKSI-BARU") {
		t.Fatal("new instructions before the edit")
	}
	if err := r.e.Stop(ctx, res.ID); err != nil {
		t.Fatal(err)
	}
	role, err := r.e.Library.Role(ctx, "researcher")
	if err != nil {
		t.Fatal(err)
	}
	role.Instructions = "INSTRUKSI-BARU: cari tiga sumber saja."
	role.Outputs = []string{"research/catatan.md"}
	if err := r.e.Library.SaveRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	if err := r.e.Retry(ctx, res.ID, ""); err != nil {
		t.Fatal(err)
	}
	prompt := r.lastPrompt(t)
	if !strings.Contains(prompt, "INSTRUKSI-BARU") || !strings.Contains(prompt, "research/catatan.md") {
		t.Fatalf("retried prompt lacks the edit:\n%s", prompt)
	}
	// Report checks the role's outputs as they are now.
	got := r.task(t, p.ID, "research")
	writeFile(t, p.Dir, "research/catatan.md")
	if err := r.e.Report(ctx, got.SessionID, got.ID, "done", ""); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r.task(t, p.ID, "research"), "done")
}

func TestTeamEditDoesNotTouchProductions(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	before, err := r.st.ListTasks(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	tm, err := r.e.Library.Team(ctx, "tim-uji")
	if err != nil {
		t.Fatal(err)
	}
	tm.Stages = append(tm.Stages, catalog.Stage{ID: "design", Role: "designer", After: []string{"script"}})
	if err := r.e.Library.SaveTeam(ctx, tm); err != nil {
		t.Fatal(err)
	}
	// The running production keeps its tasks, through a retry too.
	res := r.task(t, p.ID, "research")
	if err := r.e.Stop(ctx, res.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.e.Retry(ctx, res.ID, ""); err != nil {
		t.Fatal(err)
	}
	after, err := r.st.ListTasks(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("tasks %d -> %d", len(before), len(after))
	}
	for i := range before {
		if after[i].ID != before[i].ID || after[i].StageID != before[i].StageID || after[i].RoleID != before[i].RoleID {
			t.Fatalf("task changed: %+v -> %+v", before[i], after[i])
		}
	}
	// A new production follows the edited team.
	p2 := r.newProd(t, "tim-uji")
	if l, _ := r.st.ListTasks(ctx, p2.ID); len(l) != 3 {
		t.Fatalf("new production tasks: %+v", l)
	}
}

func TestNewProductionPrepare(t *testing.T) {
	r := newRig(t, 0)
	var seen store.Production
	p, tasks, err := r.e.NewProduction(ctx, NewProduction{Title: "x", TeamID: "tim-uji", ImageEngine: "codex-cli",
		Roles: allRoles, Root: r.root, Prepare: func(ctx context.Context, p store.Production) error {
			seen = p
			if fi, err := os.Stat(filepath.Join(p.Dir, "brief.md")); err != nil || !fi.Mode().IsRegular() {
				t.Errorf("folder not ready: %v", err)
			}
			if l, _ := r.st.ListTasks(ctx, p.ID); len(l) != 0 {
				t.Errorf("tasks before Prepare: %+v", l)
			}
			if len(r.fake.starts) != 0 {
				t.Error("task started before Prepare")
			}
			return nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if seen.ID != p.ID || seen.Dir != p.Dir || seen.ImageEngine != "codex-cli" || len(tasks) != 2 {
		t.Fatalf("prepare saw %+v; got %+v %d tasks", seen, p, len(tasks))
	}
	if got, _ := r.st.GetProduction(ctx, p.ID); got.ImageEngine != "codex-cli" || got.TemplateID != "tim-uji" {
		t.Fatalf("stored %+v", got)
	}

	boom := errors.New("aset rusak")
	_, _, err = r.e.NewProduction(ctx, NewProduction{Title: "y", TeamID: "tim-uji", Roles: allRoles, Root: r.root,
		Prepare: func(context.Context, store.Production) error { return boom }})
	if !errors.Is(err, boom) {
		t.Fatalf("prepare error: %v", err)
	}
	l, _ := r.st.ListProductions(ctx)
	var failed store.Production
	for _, x := range l {
		if x.Title == "y" {
			failed = x
		}
	}
	if failed.ID == "" || failed.Status != ProductionFailed {
		t.Fatalf("failed production %+v", failed)
	}
	if ts, _ := r.st.ListTasks(ctx, failed.ID); len(ts) != 0 {
		t.Fatalf("failed production has tasks: %+v", ts)
	}
	if len(r.fake.starts) != 1 {
		t.Fatalf("starts %d, want 1", len(r.fake.starts))
	}
}

func TestToolCallHoldsTurnDone(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")

	r.e.ToolStarted(res.SessionID)
	r.e.SessionChanged(ctx, res.SessionID, "done", nil)
	r.clk.advance(10 * time.Minute)
	r.e.Tick(ctx)
	wantStatus(t, r.task(t, p.ID, "research"), "running")

	// the grace period restarts when the tool returns
	r.e.ToolEnded(res.SessionID)
	r.clk.advance(25 * time.Second)
	r.e.Tick(ctx)
	wantStatus(t, r.task(t, p.ID, "research"), "running")

	r.clk.advance(6 * time.Second)
	r.e.Tick(ctx)
	wantStatus(t, r.task(t, p.ID, "research"), "needs_you")
}

// finish writes files for a running task and reports it done.
func (r *rig) finish(t *testing.T, p store.Production, stage string, files ...string) {
	t.Helper()
	tk := r.task(t, p.ID, stage)
	wantStatus(t, tk, "running")
	for _, f := range files {
		writeFile(t, p.Dir, f)
	}
	if err := r.e.Report(ctx, tk.SessionID, tk.ID, "done", ""); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r.task(t, p.ID, stage), "done")
}

func TestStageOutputsOverrideRole(t *testing.T) {
	r := newRig(t, 0)
	p, _, err := r.e.NewProduction(ctx, NewProduction{Title: "Carousel", TeamID: "carousel", Language: "id", Root: r.root,
		Roles: map[string]string{"researcher": "p1", "scriptwriter": "p2", "designer": "p3", "composer": "p4", "reviewer": "p5", "publisher": "p6"}})
	if err != nil {
		t.Fatal(err)
	}
	r.finish(t, p, "research", "research/research.md")
	r.finish(t, p, "script", "script/script.md", "script/storyboard.json")
	r.finish(t, p, "design", "design/style.md", "design/carousel.md", "design/slide-1.png")
	compose := r.task(t, p.ID, "compose")
	wantStatus(t, compose, "running")
	prompt := r.lastPrompt(t)
	if !strings.Contains(prompt, "- slides/*.png") || strings.Contains(prompt, "- renders/*.mp4") {
		t.Fatalf("prompt compose tidak memakai output tahap:\n%s", prompt)
	}
	// The Designer's slide copy and images reach the Composer as inputs.
	for _, in := range []string{"- design/style.md", "- design/carousel.md", "- design/*.png"} {
		if !strings.Contains(prompt, in) {
			t.Fatalf("prompt compose tanpa input %q:\n%s", in, prompt)
		}
	}
	if err := r.e.Report(ctx, compose.SessionID, compose.ID, "done", ""); err != nil {
		t.Fatal(err)
	}
	got := r.task(t, p.ID, "compose")
	wantStatus(t, got, "needs_you")
	if !strings.Contains(got.Note, "slides/*.png") || strings.Contains(got.Note, "mp4") {
		t.Fatalf("note %q", got.Note)
	}
	writeFile(t, p.Dir, "slides/01.png")
	if err := r.e.Report(ctx, compose.SessionID, compose.ID, "done", ""); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r.task(t, p.ID, "compose"), "done")
}

func TestStageOutputsFeedNextInputs(t *testing.T) {
	r := newRig(t, 0)
	r.addTeam(t, catalog.Team{ID: "ringkas", Stages: []catalog.Stage{
		{ID: "a", Role: "researcher", Outputs: []string{"research/ringkas.md"}},
		{ID: "b", Role: "scriptwriter", After: []string{"a"}},
	}})
	p := r.newProd(t, "ringkas")
	if pr := r.lastPrompt(t); !strings.Contains(pr, "- research/ringkas.md") || strings.Contains(pr, "- research/research.md") {
		t.Fatalf("prompt a:\n%s", pr)
	}
	r.finish(t, p, "a", "research/ringkas.md")
	wantStatus(t, r.task(t, p.ID, "b"), "running")
	pr := r.lastPrompt(t)
	if !strings.Contains(pr, "- research/ringkas.md") || strings.Contains(pr, "research/research.md") {
		t.Fatalf("input b harus output tahap a:\n%s", pr)
	}
	// Stages without outputs keep the role's.
	if !strings.Contains(pr, "- script/storyboard.json") {
		t.Fatalf("output b:\n%s", pr)
	}
}

func TestRetryWithNoteInPrompt(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")
	if strings.Contains(r.lastPrompt(t), "## Catatan untuk percobaan ini") {
		t.Fatal("first prompt has a note")
	}
	if err := r.e.Report(ctx, res.SessionID, res.ID, "partly", "setengah"); err != nil {
		t.Fatal(err)
	}
	note := "Catatan dari pemilik:\npakai sumber 2026"
	if err := r.e.RetryWithNote(ctx, res.ID, "", note); err != nil {
		t.Fatal(err)
	}
	got := r.task(t, p.ID, "research")
	wantStatus(t, got, "running")
	if got.RetryNote != note || got.Attempt != 2 {
		t.Fatalf("%+v", got)
	}
	if pr := r.lastPrompt(t); !strings.Contains(pr, "## Catatan untuk percobaan ini\n"+note) {
		t.Fatalf("prompt:\n%s", pr)
	}
	if ev := lastEvent(t, r, res.ID, "retry"); ev != "percobaan ke-2" {
		t.Fatalf("retry event %q", ev)
	}
	// a plain Retry clears the note
	if err := r.e.Report(ctx, got.SessionID, got.ID, "partly", ""); err != nil {
		t.Fatal(err)
	}
	if err := r.e.Retry(ctx, res.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := r.task(t, p.ID, "research"); got.RetryNote != "" || got.Attempt != 3 {
		t.Fatalf("%+v", got)
	}
	if pr := r.lastPrompt(t); strings.Contains(pr, "## Catatan untuk percobaan ini") {
		t.Fatalf("prompt keeps the note:\n%s", pr)
	}
}

func lastEvent(t *testing.T, r *rig, taskID, kind string) string {
	t.Helper()
	ev, _ := r.st.ListTaskEvents(ctx, taskID)
	for i := len(ev) - 1; i >= 0; i-- {
		if ev[i].Kind == kind {
			return ev[i].Text
		}
	}
	return ""
}

func TestNoticesEmitted(t *testing.T) {
	r := newRig(t, 0)
	r.addTeam(t, catalog.Team{ID: "uji-review", Stages: []catalog.Stage{
		{ID: "research", Role: "researcher"},
		{ID: "script", Role: "scriptwriter", After: []string{"research"}},
		{ID: "design", Role: "designer", After: []string{"script"}},
		{ID: "review", Role: "reviewer", After: []string{"design"}},
	}})
	p, _, err := r.e.NewProduction(ctx, NewProduction{Title: "Judul", TeamID: "uji-review", Roles: reviewRoles, Root: r.root})
	if err != nil {
		t.Fatal(err)
	}
	res := r.task(t, p.ID, "research")
	if err := r.e.Ask(ctx, res.SessionID, res.ID, "Sumber mana?"); err != nil {
		t.Fatal(err)
	}
	if err := r.e.Answer(ctx, res.ID, "Jurnal"); err != nil {
		t.Fatal(err)
	}
	r.e.SessionChanged(ctx, res.SessionID, "done", nil)
	r.clk.advance(31 * time.Second)
	if err := r.e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	writeFile(t, p.Dir, "research/research.md")
	if err := r.e.Report(ctx, res.SessionID, res.ID, "done", "ok"); err != nil {
		t.Fatal(err)
	}
	r.finish(t, p, "script", "script/script.md", "script/storyboard.json")
	r.finish(t, p, "design", "design/style.md")
	r.reportReview(t, p, reviewJSON("revisi", ReviewIssue{Role: "designer", Problem: "gelap", Fix: "terangkan"}), "revisi")
	r.finish(t, p, "design")
	r.reportReview(t, p, reviewJSON("lolos"), "bagus")
	if err := r.e.Approve(ctx, r.task(t, p.ID, "review").ID); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Researcher (research) bertanya: Sumber mana?",
		"Researcher (research) butuh perhatian: giliran selesai tanpa laporan",
		"Researcher (research) melapor Selesai: ok",
		"Scriptwriter (script) melapor Selesai",
		"Designer (design) melapor Selesai",
		"Reviewer (review) melapor Selesai: revisi",
		"Review: revisi ke-1 untuk Designer",
		"Designer (design) melapor Selesai",
		"Reviewer (review) melapor Selesai: bagus",
		"Review: lolos, menunggu persetujuan akhir",
		"Produksi selesai",
	}
	if got := r.noticeTexts(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("notices\n got %q\nwant %q", got, want)
	}
	r.mu.Lock()
	for _, n := range r.notices {
		if n[0] != p.ID {
			t.Errorf("notice for %q: %q", n[0], n[1])
		}
	}
	r.notices = nil
	r.mu.Unlock()

	// the session ending and a failed start need attention too
	p2 := r.newProd(t, "tim-uji")
	res2 := r.task(t, p2.ID, "research")
	r.fake.kill(res2.SessionID)
	r.e.SessionChanged(ctx, res2.SessionID, "exited", nil)
	r.fake.failErr = errors.New("profil hilang")
	r.newProd(t, "tim-uji")
	want = []string{
		"Researcher (research) butuh perhatian: sesi berakhir tanpa laporan",
		"Researcher (research) butuh perhatian: gagal memulai sesi: profil hilang",
	}
	if got := r.noticeTexts(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("notices\n got %q\nwant %q", got, want)
	}
}

func TestAnswerAsRecordsBy(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "tim-uji")
	res := r.task(t, p.ID, "research")
	if err := r.e.Ask(ctx, res.SessionID, res.ID, "Bahasa?"); err != nil {
		t.Fatal(err)
	}
	if err := r.e.AnswerAs(ctx, res.ID, "Indonesia", "Director"); err != nil {
		t.Fatal(err)
	}
	if len(r.fake.injects) != 1 || r.fake.injects[0] != [2]string{res.SessionID, "Indonesia\r"} {
		t.Fatalf("injects %v", r.fake.injects)
	}
	wantStatus(t, r.task(t, p.ID, "research"), "running")
	if ev := lastEvent(t, r, res.ID, "answer"); ev != "Director: Indonesia" {
		t.Fatalf("answer event %q", ev)
	}
	if err := r.e.AnswerAs(ctx, res.ID, "lagi", "Director"); !errors.Is(err, ErrConflict) {
		t.Fatalf("answer while running: %v", err)
	}
	if err := r.e.Ask(ctx, res.SessionID, res.ID, "Lagi?"); err != nil {
		t.Fatal(err)
	}
	if err := r.e.AnswerAs(ctx, res.ID, " ", "Director"); !errors.Is(err, ErrBadInput) {
		t.Fatalf("blank answer: %v", err)
	}
	r.clk.advance(time.Second)
	if err := r.e.Answer(ctx, res.ID, "ya"); err != nil {
		t.Fatal(err)
	}
	if ev := lastEvent(t, r, res.ID, "answer"); ev != "ya" {
		t.Fatalf("owner answer event %q", ev)
	}
}

func TestNewProductionAnalysisKind(t *testing.T) {
	r := newRig(t, 0)
	roles := map[string]string{"researcher": "p1", "scriptwriter": "p2"}
	p, _, err := r.e.NewProduction(ctx, NewProduction{Title: "Analisis", Brief: "b", TeamID: "tim-uji",
		Kind: "visual", Language: "id", Roles: roles, Root: r.root})
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.st.GetProduction(ctx, p.ID)
	if err != nil || got.Kind != "visual" {
		t.Fatalf("%v %+v", err, got)
	}
	if fi, err := os.Stat(filepath.Join(p.Dir, "analysis")); err != nil || !fi.IsDir() {
		t.Fatalf("analysis/: %v", err)
	}
	instr, _ := os.ReadFile(filepath.Join(p.Dir, "CLAUDE.md"))
	if !strings.Contains(string(instr), "Hasil analisis ditulis di analysis/.") {
		t.Errorf("instructions: %s", instr)
	}

	p2, _, err := r.e.NewProduction(ctx, NewProduction{Title: "Biasa", Brief: "b", TeamID: "tim-uji",
		Language: "id", Roles: roles, Root: r.root})
	if err != nil {
		t.Fatal(err)
	}
	got2, _ := r.st.GetProduction(ctx, p2.ID)
	if got2.Kind != "content" {
		t.Errorf("kind %q", got2.Kind)
	}
	if _, err := os.Stat(filepath.Join(p2.Dir, "analysis")); err == nil {
		t.Error("content production has analysis/")
	}
	instr2, _ := os.ReadFile(filepath.Join(p2.Dir, "CLAUDE.md"))
	if strings.Contains(string(instr2), "analysis/") {
		t.Error("content instructions mention analysis/")
	}
}

func TestCancel(t *testing.T) {
	r := newRig(t, 1)
	pa := r.newProd(t, "tim-uji")
	pb := r.newProd(t, "tim-uji")
	wantStatus(t, r.task(t, pa.ID, "research"), "running")
	q := r.task(t, pb.ID, "research")
	wantStatus(t, q, "queued")

	if err := r.e.Cancel(ctx, q.ID); err != nil {
		t.Fatal(err)
	}
	got := r.task(t, pb.ID, "research")
	wantStatus(t, got, "failed")
	if got.Note != "dihentikan pemilik" || got.EndedAt == nil {
		t.Fatalf("%+v", got)
	}

	run := r.task(t, pa.ID, "research")
	writeFile(t, pa.Dir, "research/research.md")
	if err := r.e.Report(ctx, run.SessionID, run.ID, "done", ""); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r.task(t, pa.ID, "research"), "done")
	if err := r.e.Cancel(ctx, run.ID); err != nil {
		t.Fatalf("cancel done: %v", err)
	}
	if after := r.task(t, pa.ID, "research"); after.Status != "done" || after.Note != "" {
		t.Fatalf("done task changed: %+v", after)
	}
	if err := r.e.Cancel(ctx, "tidak-ada"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}
