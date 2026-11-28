package pipeline

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"openace/internal/store"
)

// quotaRig is a rig whose QuotaWait says profiles in wait are waiting for
// Google quota until until.
type quotaRig struct {
	*rig
	mu    sync.Mutex
	until time.Time
	wait  map[string]bool // profile ID -> every Google account is resting
	note  string          // what QuotaNote returns
}

func newQuotaRig(t *testing.T, maxParallel int) *quotaRig {
	t.Helper()
	r := newRig(t, maxParallel)
	q := &quotaRig{rig: r, until: r.clk.Now().Add(time.Hour), wait: map[string]bool{}}
	r.e.QuotaWait = q.quotaWait
	r.e.QuotaNote = func(store.Task) string {
		q.mu.Lock()
		defer q.mu.Unlock()
		return q.note
	}
	return q
}

func (q *quotaRig) quotaWait(t store.Task) (time.Time, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.wait[t.ProfileID] {
		return q.until, true
	}
	return time.Time{}, false
}

func (q *quotaRig) setWait(profile string, on bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.wait[profile] = on
}

// prod makes a tim-uji production whose researcher runs profile research.
func (q *quotaRig) prod(t *testing.T, research string) store.Production {
	t.Helper()
	p, _, err := q.e.NewProduction(ctx, NewProduction{Title: "Judul", Brief: "Isi brief", TeamID: "tim-uji",
		Language: "id", Platforms: []string{"tiktok"}, Roles: map[string]string{"researcher": research, "scriptwriter": "p2"}, Root: q.root})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (q *quotaRig) startCount() int {
	q.fake.mu.Lock()
	defer q.fake.mu.Unlock()
	return len(q.fake.starts)
}

func (q *quotaRig) lastPrompt() string {
	q.fake.mu.Lock()
	defer q.fake.mu.Unlock()
	return q.fake.starts[len(q.fake.starts)-1].prompt
}

func eventTexts(t *testing.T, st *store.Store, taskID string) []string {
	t.Helper()
	evs, err := st.ListTaskEvents(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range evs {
		out = append(out, e.Text)
	}
	return out
}

func wantWaiting(t *testing.T, tk store.Task, until time.Time) {
	t.Helper()
	wantStatus(t, tk, "waiting_quota")
	if tk.WaitUntil == nil || !tk.WaitUntil.Equal(until) || tk.Note != "waiting for Google quota" {
		t.Fatalf("%+v", tk)
	}
}

func TestQuotaWaitBeforeStart(t *testing.T) {
	q := newQuotaRig(t, 1)
	q.setWait("gb", true)
	pa := q.prod(t, "gb")
	a := q.task(t, pa.ID, "research")
	wantWaiting(t, a, q.until)
	if a.SessionID != "" || q.startCount() != 0 {
		t.Fatalf("no session may start: %+v, %d starts", a, q.startCount())
	}
	want := "Waiting for Google quota until " + q.until.Format(time.RFC3339)
	// events at the same instant may list in any order
	if evs := eventTexts(t, q.st, a.ID); !slices.Contains(evs, want) {
		t.Fatalf("events %q", evs)
	}
	// A waiting task holds no slot: with one slot, the next task still starts.
	pb := q.prod(t, "p1")
	wantStatus(t, q.task(t, pb.ID, "research"), "running")
	wantWaiting(t, q.task(t, pa.ID, "research"), q.until)
}

func TestQuotaWaitAfterTurn(t *testing.T) {
	q := newQuotaRig(t, 0)
	p := q.prod(t, "gb")
	res := q.task(t, p.ID, "research")
	wantStatus(t, res, "running")
	q.setWait("gb", true)
	q.e.SessionChanged(ctx, res.SessionID, "done", nil)
	q.clk.advance(31 * time.Second)
	if err := q.e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	got := q.task(t, p.ID, "research")
	wantWaiting(t, got, q.until)
	if !q.fake.stoppedNow(res.SessionID) || got.SessionID != res.SessionID {
		t.Fatalf("session must be stopped at once and kept for its log: %+v", got)
	}
	// its exit changes nothing
	q.e.SessionChanged(ctx, res.SessionID, "exited", nil)
	wantWaiting(t, q.task(t, p.ID, "research"), q.until)
}

func TestQuotaWaitResumesNeverStarted(t *testing.T) {
	q := newQuotaRig(t, 0)
	q.setWait("gb", true)
	p := q.prod(t, "gb")
	q.setWait("gb", false)
	q.clk.advance(time.Hour + time.Minute)
	if err := q.e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	got := q.task(t, p.ID, "research")
	wantStatus(t, got, "running")
	if got.Attempt != 1 || got.WaitUntil != nil || got.RetryNote != "" || got.Note != "" || got.SessionID != "s1" {
		t.Fatalf("%+v", got)
	}
	// events at the same instant may list in any order
	evs := eventTexts(t, q.st, got.ID)
	queued := 0
	for _, ev := range evs {
		if ev == "Queued" {
			queued++
		}
	}
	if queued != 2 || !slices.Contains(evs, "In progress") {
		t.Fatalf("events %q", evs)
	}
}

func TestQuotaWaitResumesWithNote(t *testing.T) {
	q := newQuotaRig(t, 0)
	p := q.prod(t, "gb")
	res := q.task(t, p.ID, "research")
	q.setWait("gb", true)
	q.e.SessionChanged(ctx, res.SessionID, "done", nil)
	q.clk.advance(31 * time.Second)
	q.e.Tick(ctx)
	wantWaiting(t, q.task(t, p.ID, "research"), q.until)

	// At the time the bridge still says resting, now until a later reset:
	// the retried task waits again, this time without a session.
	first := q.until
	q.mu.Lock()
	q.until = first.Add(2 * time.Hour)
	q.mu.Unlock()
	q.clk.advance(time.Hour + time.Minute)
	if err := q.e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	got := q.task(t, p.ID, "research")
	wantWaiting(t, got, first.Add(2*time.Hour))
	if got.Attempt != 2 || got.RetryNote != resumeNoteQuota || got.SessionID != "" || got.ProfileID != "gb" {
		t.Fatalf("%+v", got)
	}

	q.setWait("gb", false)
	q.clk.advance(2*time.Hour + time.Minute)
	if err := q.e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	got = q.task(t, p.ID, "research")
	wantStatus(t, got, "running")
	if got.Attempt != 2 || got.RetryNote != resumeNoteQuota || got.WaitUntil != nil || got.ProfileID != "gb" || got.SessionID != "s2" {
		t.Fatalf("%+v", got)
	}
	if resumeNoteQuota != "Your previous turn was cut off because every Google account ran out of quota. Continue from the files already written in this production folder; do not start over." {
		t.Fatalf("resume note %q", resumeNoteQuota)
	}
	if !strings.Contains(q.lastPrompt(), resumeNoteQuota) {
		t.Fatalf("prompt lacks the resume note:\n%s", q.lastPrompt())
	}
}

func TestQuotaWaitNotBeforeTime(t *testing.T) {
	q := newQuotaRig(t, 0)
	q.setWait("gb", true)
	p := q.prod(t, "gb")
	q.setWait("gb", false)
	q.clk.advance(time.Hour + 59*time.Second)
	q.e.Tick(ctx)
	wantWaiting(t, q.task(t, p.ID, "research"), q.until)
	q.clk.advance(time.Second)
	q.e.Tick(ctx)
	wantStatus(t, q.task(t, p.ID, "research"), "running")
}

func TestQuotaWaitSurvivesRecover(t *testing.T) {
	q := newQuotaRig(t, 0)
	pb := q.prod(t, "gb") // runs on s1
	b := q.task(t, pb.ID, "research")
	q.setWait("gb", true)
	pa := q.prod(t, "gb") // never starts
	q.e.SessionChanged(ctx, b.SessionID, "done", nil)
	q.clk.advance(31 * time.Second)
	q.e.Tick(ctx)
	wantWaiting(t, q.task(t, pa.ID, "research"), q.until)
	wantWaiting(t, q.task(t, pb.ID, "research"), q.until)

	// the server restarts; the quota came back meanwhile
	f2 := newFake("x")
	e2 := &Engine{Store: q.st, Library: q.e.Library, Starter: f2, Now: q.clk.Now, QuotaWait: func(store.Task) (time.Time, bool) {
		return time.Time{}, false
	}}
	if err := e2.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	wantWaiting(t, q.task(t, pa.ID, "research"), q.until)
	wantWaiting(t, q.task(t, pb.ID, "research"), q.until)
	q.clk.advance(time.Hour + time.Minute)
	if err := e2.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	a := q.task(t, pa.ID, "research")
	wantStatus(t, a, "running")
	if a.Attempt != 1 || !strings.HasPrefix(a.SessionID, "x") {
		t.Fatalf("%+v", a)
	}
	b = q.task(t, pb.ID, "research")
	wantStatus(t, b, "running")
	if b.Attempt != 2 || b.RetryNote != resumeNoteQuota || !strings.HasPrefix(b.SessionID, "x") {
		t.Fatalf("%+v", b)
	}
}

func TestRetryAndStopFromWaiting(t *testing.T) {
	q := newQuotaRig(t, 0)
	q.setWait("gb", true)

	// Retry on another profile: it is not a bridge one, so it starts.
	pa := q.prod(t, "gb")
	a := q.task(t, pa.ID, "research")
	if err := q.e.RetryWithNote(ctx, a.ID, "p1", "lagi"); err != nil {
		t.Fatal(err)
	}
	a = q.task(t, pa.ID, "research")
	wantStatus(t, a, "running")
	if a.Attempt != 2 || a.ProfileID != "p1" || a.WaitUntil != nil || a.RetryNote != "lagi" {
		t.Fatalf("%+v", a)
	}

	pb := q.prod(t, "gb")
	b := q.task(t, pb.ID, "research")
	if err := q.e.Stop(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	b = q.task(t, pb.ID, "research")
	wantStatus(t, b, "failed")
	if b.WaitUntil != nil || b.Note != "stopped by the owner" {
		t.Fatalf("%+v", b)
	}

	pc := q.prod(t, "gb")
	c := q.task(t, pc.ID, "research")
	if err := q.e.Cancel(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	c = q.task(t, pc.ID, "research")
	wantStatus(t, c, "failed")
	if c.WaitUntil != nil {
		t.Fatalf("%+v", c)
	}
	// stopped tasks never resume
	q.setWait("gb", false)
	q.clk.advance(2 * time.Hour)
	q.e.Tick(ctx)
	wantStatus(t, q.task(t, pb.ID, "research"), "failed")
	wantStatus(t, q.task(t, pc.ID, "research"), "failed")
}

func TestColumnWaitingQuota(t *testing.T) {
	if got := Column(store.Task{Status: StatusWaitingQuota, RoleID: "researcher"}, ""); got != "antre" {
		t.Fatalf("column %q", got)
	}
	if StatusWaitingQuota != "waiting_quota" || statusText(StatusWaitingQuota, "") != "Waiting for quota" {
		t.Fatalf("%q %q", StatusWaitingQuota, statusText(StatusWaitingQuota, ""))
	}
}

func TestQuotaNoteOnNeedsYou(t *testing.T) {
	q := newQuotaRig(t, 0)
	q.note = "Needs sign-in"
	p := q.prod(t, "gb")
	res := q.task(t, p.ID, "research")
	q.e.SessionChanged(ctx, res.SessionID, "done", nil)
	q.clk.advance(31 * time.Second)
	q.e.Tick(ctx)
	got := q.task(t, p.ID, "research")
	wantStatus(t, got, "needs_you")
	if got.Note != "turn ended without a report; Google accounts: Needs sign-in" || got.WaitUntil != nil {
		t.Fatalf("%+v", got)
	}
}

func TestQuotaWaitStalledSession(t *testing.T) {
	q := newQuotaRig(t, 0)
	pa := q.prod(t, "gb")
	pb := q.prod(t, "p1") // not a bridge profile: QuotaWait is false
	a := q.task(t, pa.ID, "research")
	b := q.task(t, pb.ID, "research")
	wantStatus(t, a, "running")
	q.e.SessionChanged(ctx, a.SessionID, "working", nil)
	q.e.SessionChanged(ctx, b.SessionID, "working", nil)
	// step advances the clock while both sessions keep printing (Codex
	// redraws its timer), then ticks.
	step := func(d time.Duration) {
		t.Helper()
		q.clk.advance(d)
		q.fake.output(a.SessionID, q.clk.Now())
		q.fake.output(b.SessionID, q.clk.Now())
		if err := q.e.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	running := func(why string) {
		t.Helper()
		if got := q.task(t, pa.ID, "research"); got.Status != "running" {
			t.Fatalf("%s: %+v", why, got)
		}
	}

	// every account resting: first seen at this tick
	q.setWait("gb", true)
	step(0)
	step(time.Minute)
	running("1:00")
	// the accounts come back for a moment: the window restarts
	q.setWait("gb", false)
	step(0)
	q.setWait("gb", true)
	step(0) // first seen again
	step(time.Minute + 59*time.Second)
	running("1:59 after the restart")

	// an open tool call holds it; the window restarts when it ends
	q.e.ToolStarted(a.SessionID)
	step(2 * time.Second)
	step(5 * time.Minute)
	running("tool call open")
	q.e.ToolEnded(a.SessionID)
	step(0) // first seen again
	step(time.Minute + 59*time.Second)
	running("1:59 after the tool call")
	step(time.Second)
	got := q.task(t, pa.ID, "research")
	wantWaiting(t, got, q.until)
	if !q.fake.stoppedNow(a.SessionID) {
		t.Fatal("session must be stopped without grace")
	}
	// QuotaWait false the whole time: untouched by this rule
	wantStatus(t, q.task(t, pb.ID, "research"), "running")
	if q.fake.stopped(b.SessionID) {
		t.Fatal("non-bridge session stopped")
	}
}

// cutForQuota ends the running task's turn while QuotaWait holds for its
// profile, so it goes to waiting_quota, then lets the quota come back and
// resumes it.
func (q *quotaRig) cutForQuota(t *testing.T, p store.Production, stage, profile string) {
	t.Helper()
	tk := q.task(t, p.ID, stage)
	wantStatus(t, tk, "running")
	q.setWait(profile, true)
	q.e.SessionChanged(ctx, tk.SessionID, "done", nil)
	q.clk.advance(31 * time.Second)
	if err := q.e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, q.task(t, p.ID, stage), "waiting_quota")
	q.setWait(profile, false)
	q.mu.Lock()
	q.until = q.clk.Now().Add(time.Hour)
	q.mu.Unlock()
	// the stored WaitUntil is the earlier until: an hour and a minute is enough
	q.clk.advance(time.Hour + time.Minute)
	if err := q.e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestQuotaResumeKeepsRevisionNotes(t *testing.T) {
	q := newQuotaRig(t, 0)
	p := q.reviewProd(t)
	q.reportReview(t, p, reviewJSON("revisi",
		ReviewIssue{Role: "designer", Problem: "gelap", Fix: "terangkan"},
		ReviewIssue{Role: "researcher", Target: "research/research.md", Problem: "sumber lama", Fix: "cari sumber 2026"}), "")
	q.clk.advance(time.Second) // events of one instant have no order
	q.runRevision(t, p)

	resNote := "Revision from Reviewer (revision 1). Full review: reviews/round-1.json\n- research/research.md: sumber lama → cari sumber 2026"
	designNote := "Revision from Reviewer (revision 1). Full review: reviews/round-1.json\n- gelap → terangkan"
	reviewNote := reReviewNote(1, "reviews/round-1.json")
	res := q.task(t, p.ID, "research")
	wantStatus(t, res, "running")
	if res.Attempt != 2 || res.RetryNote != resNote {
		t.Fatalf("research %+v", res)
	}
	before := map[string]store.Task{}
	for _, s := range []string{"script", "design", "review"} {
		before[s] = q.task(t, p.ID, s)
	}

	check := func(attempt int) {
		t.Helper()
		res := q.task(t, p.ID, "research")
		wantStatus(t, res, "running")
		if res.Attempt != attempt || res.RetryNote != resNote+"\n\n"+resumeNoteQuota {
			t.Fatalf("research %+v", res)
		}
		if !strings.Contains(q.lastPrompt(), resNote) || !strings.Contains(q.lastPrompt(), resumeNoteQuota) {
			t.Fatalf("prompt:\n%s", q.lastPrompt())
		}
		for s, want := range map[string]string{"script": "", "design": designNote, "review": reviewNote} {
			got := q.task(t, p.ID, s)
			wantStatus(t, got, "backlog")
			if got.RetryNote != want || got.Attempt != before[s].Attempt || got.ReviewRounds != before[s].ReviewRounds {
				t.Fatalf("%s: %+v (before %+v)", s, got, before[s])
			}
		}
	}
	q.cutForQuota(t, p, "research", "p1")
	check(3)
	// a second cut does not add the resume note again
	q.cutForQuota(t, p, "research", "p1")
	check(4)
}

func TestQuotaResumeKeepsOwnerNote(t *testing.T) {
	q := newQuotaRig(t, 0)
	p := q.prod(t, "gb")
	res := q.task(t, p.ID, "research")
	q.e.SessionChanged(ctx, res.SessionID, "done", nil)
	q.clk.advance(31 * time.Second)
	q.e.Tick(ctx) // needs_you
	if err := q.e.RetryWithNote(ctx, res.ID, "", "Note from the owner:\npakai sumber resmi"); err != nil {
		t.Fatal(err)
	}
	q.cutForQuota(t, p, "research", "gb")
	got := q.task(t, p.ID, "research")
	wantStatus(t, got, "running")
	if got.Attempt != 3 || got.RetryNote != "Note from the owner:\npakai sumber resmi\n\n"+resumeNoteQuota {
		t.Fatalf("%+v", got)
	}
}

func TestQuotaWaitUnknownReset(t *testing.T) {
	q := newQuotaRig(t, 0)
	q.until = time.Time{} // the bridge could not read a reset time
	q.setWait("gb", true)
	p := q.prod(t, "gb")
	start := q.clk.Now()
	a := q.task(t, p.ID, "research")
	wantWaiting(t, a, start.Add(5*time.Minute))
	n := len(eventTexts(t, q.st, a.ID))
	for i := 0; i < 5; i++ {
		q.clk.advance(time.Minute)
		if err := q.e.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	a = q.task(t, p.ID, "research")
	wantWaiting(t, a, start.Add(5*time.Minute))
	if got := len(eventTexts(t, q.st, a.ID)); got != n {
		t.Fatalf("flapping: %d events, want %d", got, n)
	}

	// a reset already past, on the turn-ended path, also waits five minutes
	pb := q.prod(t, "p1")
	b := q.task(t, pb.ID, "research")
	q.mu.Lock()
	q.until = q.clk.Now().Add(-time.Hour)
	q.mu.Unlock()
	q.setWait("p1", true)
	q.e.SessionChanged(ctx, b.SessionID, "done", nil)
	q.clk.advance(31 * time.Second)
	q.e.Tick(ctx)
	wantWaiting(t, q.task(t, pb.ID, "research"), q.clk.Now().Add(5*time.Minute))
}
