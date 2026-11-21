package pipeline

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openace/internal/catalog"
	"openace/internal/store"
)

var reviewRoles = map[string]string{"researcher": "p1", "scriptwriter": "p2", "designer": "p4", "reviewer": "p5"}

// reviewProd makes a research -> script -> design -> review production and
// runs it up to a running review task.
func (r *rig) reviewProd(t *testing.T) store.Production {
	t.Helper()
	r.addTeam(t, catalog.Team{ID: "uji-review", Stages: []catalog.Stage{
		{ID: "research", Role: "researcher"},
		{ID: "script", Role: "scriptwriter", After: []string{"research"}},
		{ID: "design", Role: "designer", After: []string{"script"}},
		{ID: "review", Role: "reviewer", After: []string{"design"}},
	}})
	p, _, err := r.e.NewProduction(ctx, NewProduction{Title: "Judul", Brief: "Isi", TeamID: "uji-review", Language: "id",
		Roles: reviewRoles, Root: r.root})
	if err != nil {
		t.Fatal(err)
	}
	r.finish(t, p, "research", "research/research.md")
	r.finish(t, p, "script", "script/script.md", "script/storyboard.json")
	r.finish(t, p, "design", "design/style.md")
	wantStatus(t, r.task(t, p.ID, "review"), "running")
	return p
}

func reviewJSON(decision string, issues ...ReviewIssue) string {
	b, err := json.Marshal(Review{Decision: decision, Scores: map[string]int{"isi": 4, "visual": 3, "teknis": 5}, Issues: issues})
	if err != nil {
		panic(err)
	}
	return string(b)
}

func writeReview(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "review.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// reportReview writes review.json and reports the running review task done.
func (r *rig) reportReview(t *testing.T, p store.Production, content, note string) store.Task {
	t.Helper()
	rv := r.task(t, p.ID, "review")
	wantStatus(t, rv, "running")
	writeReview(t, p.Dir, content)
	if err := r.e.Report(ctx, rv.SessionID, rv.ID, "done", note); err != nil {
		t.Fatal(err)
	}
	return rv
}

func (r *rig) events(t *testing.T, taskID, kind string) []string {
	t.Helper()
	ev, err := r.st.ListTaskEvents(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ev {
		if e.Kind == kind {
			out = append(out, e.Text)
		}
	}
	return out
}

func TestParseReview(t *testing.T) {
	roles := map[string]bool{"designer": true, "scriptwriter": true}
	scores := `"scores":{"isi":4,"visual":2,"teknis":5}`
	good := []struct{ name, data string }{
		{"lolos tanpa issue", `{"decision":"lolos",` + scores + `}`},
		{"lolos dengan issue", `{"decision":"lolos",` + scores + `,"issues":[{"role":"editor","problem":"p","fix":"f"}]}`},
		{"revisi", `{"decision":"revisi",` + scores + `,"issues":[{"role":"designer","target":"design/s3.png","problem":"beda","fix":"ulang"}]}`},
		{"revisi peran lain diabaikan", `{"decision":"revisi",` + scores + `,"issues":[{"role":"editor","problem":"p","fix":"f"},{"role":"scriptwriter","problem":"p","fix":"f"}]}`},
		{"field lain diabaikan", `{"decision":"lolos","summary":"oke",` + scores + `}`},
	}
	for _, c := range good {
		t.Run(c.name, func(t *testing.T) {
			if _, err := ParseReview([]byte(c.data), roles); err != nil {
				t.Fatalf("rejected: %v", err)
			}
		})
	}
	rv, err := ParseReview([]byte(good[2].data), roles)
	if err != nil || rv.Decision != "revisi" || rv.Scores["visual"] != 2 || len(rv.Issues) != 1 ||
		rv.Issues[0] != (ReviewIssue{Role: "designer", Target: "design/s3.png", Problem: "beda", Fix: "ulang"}) {
		t.Fatalf("%+v %v", rv, err)
	}

	bad := []struct{ name, data, want string }{
		{"terlalu besar", `{"decision":"lolos",` + scores + `}` + strings.Repeat(" ", MaxReviewBytes), "256 KiB"},
		{"json rusak", `{"decision":`, "JSON rusak"},
		{"kosong", ``, "JSON rusak"},
		{"bukan objek", `[1]`, "salah"},
		{"keputusan salah", `{"decision":"bagus",` + scores + `}`, "decision"},
		{"tanpa keputusan", `{` + scores + `}`, "decision"},
		{"tanpa skor", `{"decision":"lolos"}`, "isi"},
		{"skor kurang", `{"decision":"lolos","scores":{"isi":4,"visual":2}}`, "teknis"},
		{"skor 0", `{"decision":"lolos","scores":{"isi":0,"visual":2,"teknis":5}}`, "isi"},
		{"skor 6", `{"decision":"lolos","scores":{"isi":4,"visual":6,"teknis":5}}`, "visual"},
		{"skor pecahan", `{"decision":"lolos","scores":{"isi":4,"visual":2,"teknis":4.5}}`, "teknis"},
		{"skor teks", `{"decision":"lolos","scores":{"isi":"4","visual":2,"teknis":5}}`, "isi"},
		{"issue tanpa fix", `{"decision":"lolos",` + scores + `,"issues":[{"role":"designer","problem":"p"}]}`, "issue ke-1"},
		{"issue problem kosong", `{"decision":"revisi",` + scores + `,"issues":[{"role":"designer","problem":"p","fix":"f"},{"role":"designer","problem":"  ","fix":"f"}]}`, "issue ke-2"},
		{"issue tanpa peran", `{"decision":"lolos",` + scores + `,"issues":[{"problem":"p","fix":"f"}]}`, "issue ke-1"},
		{"issues bukan daftar", `{"decision":"lolos",` + scores + `,"issues":{"role":"designer"}}`, "salah"},
		{"revisi tanpa issue", `{"decision":"revisi",` + scores + `}`, "peran"},
		{"revisi hanya reviewer", `{"decision":"revisi",` + scores + `,"issues":[{"role":"reviewer","problem":"p","fix":"f"}]}`, "peran"},
		{"revisi peran tak dikenal", `{"decision":"revisi",` + scores + `,"issues":[{"role":"editor","problem":"p","fix":"f"}]}`, "peran"},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseReview([]byte(c.data), roles)
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error %q lacks %q", err, c.want)
			}
		})
	}
	// reviewer never counts, even when the caller lists it
	if _, err := ParseReview([]byte(`{"decision":"revisi",`+scores+`,"issues":[{"role":"reviewer","problem":"p","fix":"f"}]}`),
		map[string]bool{"reviewer": true}); err == nil {
		t.Fatal("revisi for the reviewer accepted")
	}
}

func TestReviewLolosAwaitsApproval(t *testing.T) {
	r := newRig(t, 0)
	p := r.reviewProd(t)
	content := reviewJSON("lolos")
	rv := r.reportReview(t, p, content, "bagus")
	got := r.task(t, p.ID, "review")
	wantStatus(t, got, "needs_you")
	if !got.AwaitingApproval || got.Note != "bagus; menunggu persetujuan akhir pemilik" || got.ReviewRounds != 0 || got.Outcome != "done" {
		t.Fatalf("%+v", got)
	}
	if !r.fake.stopped(rv.SessionID) || r.fake.stoppedNow(rv.SessionID) {
		t.Fatal("review session must be stopped with grace")
	}
	b, err := os.ReadFile(filepath.Join(p.Dir, "reviews", "round-1.json"))
	if err != nil || string(b) != content {
		t.Fatalf("copy %q %v", b, err)
	}
	for _, s := range []string{"research", "script", "design"} {
		if tk := r.task(t, p.ID, s); tk.Status != "done" || tk.Attempt != 1 {
			t.Fatalf("%+v", tk)
		}
	}
	if pr, _ := r.st.GetProduction(ctx, p.ID); pr.Status != "active" {
		t.Fatal(pr.Status)
	}
	// a waiting task takes no further report
	if err := r.e.Report(ctx, rv.SessionID, rv.ID, "done", "lagi"); !errors.Is(err, ErrConflict) {
		t.Fatalf("report while awaiting approval: %v", err)
	}
}

func TestReviewRevisiRetriesNamedRole(t *testing.T) {
	r := newRig(t, 0)
	p := r.reviewProd(t)
	design := r.task(t, p.ID, "design")
	r.fake.failErr = fmt.Errorf("%w: uji", ErrUnavailable) // keep the named task queued
	rv := r.reportReview(t, p, reviewJSON("revisi",
		ReviewIssue{Role: "designer", Target: "design/s3.png", Problem: "karakter berbeda", Fix: "buat ulang s3"},
		ReviewIssue{Role: "editor", Problem: "tidak dikenal", Fix: "abaikan"},
		ReviewIssue{Role: "designer", Problem: "warna pucat", Fix: "naikkan kontras"}), "perlu revisi")

	d := r.task(t, p.ID, "design")
	wantStatus(t, d, "queued")
	wantNote := "Revisi dari Reviewer (revisi ke-1 dari 3). Review lengkap: reviews/round-1.json\n" +
		"- design/s3.png: karakter berbeda → buat ulang s3\n" +
		"- warna pucat → naikkan kontras"
	if d.Attempt != design.Attempt+1 || d.RetryNote != wantNote || d.Outcome != "" || d.Note != "" || d.EndedAt != nil {
		t.Fatalf("design %+v\nnote %q", d, d.RetryNote)
	}
	got := r.task(t, p.ID, "review")
	wantStatus(t, got, "backlog")
	wantReviewNote := "Review ulang setelah revisi ke-1 (maksimal 3). Review sebelumnya: reviews/round-1.json. Periksa dulu apakah masalah di sana sudah diperbaiki."
	if got.RetryNote != wantReviewNote || got.ReviewRounds != 1 || got.Outcome != "" || got.Note != "" || got.AwaitingApproval {
		t.Fatalf("review %+v", got)
	}
	if !r.fake.stopped(rv.SessionID) || r.fake.stoppedNow(rv.SessionID) {
		t.Fatal("review session must be stopped with grace")
	}
	if ev := r.events(t, rv.ID, "review"); len(ev) != 1 || ev[0] != "revisi ke-1: Designer" {
		t.Fatalf("review events %q", ev)
	}
	if ev := r.events(t, rv.ID, "report"); len(ev) != 1 || ev[0] != "Selesai: perlu revisi" {
		t.Fatalf("report events %q", ev)
	}
	for _, s := range []string{"research", "script"} {
		if tk := r.task(t, p.ID, s); tk.Status != "done" || tk.Attempt != 1 || tk.RetryNote != "" {
			t.Fatalf("%+v", tk)
		}
	}
	if _, err := os.Stat(filepath.Join(p.Dir, "reviews", "round-1.json")); err != nil {
		t.Fatal(err)
	}

	// the named task starts with its note, then the reviewer with its own
	r.fake.failErr = nil
	if err := r.e.Schedule(ctx); err != nil {
		t.Fatal(err)
	}
	if pr := r.lastPrompt(t); !strings.Contains(pr, "## Catatan untuk percobaan ini\n"+wantNote) {
		t.Fatalf("design prompt:\n%s", pr)
	}
	r.finish(t, p, "design")
	wantStatus(t, r.task(t, p.ID, "review"), "running")
	if pr := r.lastPrompt(t); !strings.Contains(pr, "## Catatan untuk percobaan ini\n"+wantReviewNote) {
		t.Fatalf("review prompt:\n%s", pr)
	}
}

func TestReviseKeepsNotesForDownstreamNamed(t *testing.T) {
	r := newRig(t, 0)
	p := r.reviewProd(t)
	// an old note on a task the review does not name is dropped
	scr := r.task(t, p.ID, "script")
	scr.RetryNote = "catatan lama"
	if err := r.st.UpdateTask(ctx, scr); err != nil {
		t.Fatal(err)
	}
	r.fake.failErr = fmt.Errorf("%w: uji", ErrUnavailable)
	r.reportReview(t, p, reviewJSON("revisi",
		ReviewIssue{Role: "designer", Problem: "gelap", Fix: "terangkan"},
		ReviewIssue{Role: "researcher", Target: "research/research.md", Problem: "sumber lama", Fix: "cari sumber 2026"}), "")

	res := r.task(t, p.ID, "research")
	wantStatus(t, res, "queued")
	if res.Attempt != 2 || res.RetryNote != "Revisi dari Reviewer (revisi ke-1 dari 3). Review lengkap: reviews/round-1.json\n- research/research.md: sumber lama → cari sumber 2026" {
		t.Fatalf("research %+v", res)
	}
	scr = r.task(t, p.ID, "script")
	wantStatus(t, scr, "backlog")
	if scr.RetryNote != "" || scr.Attempt != 1 || scr.Outcome != "" {
		t.Fatalf("script %+v", scr)
	}
	designNote := "Revisi dari Reviewer (revisi ke-1 dari 3). Review lengkap: reviews/round-1.json\n- gelap → terangkan"
	d := r.task(t, p.ID, "design")
	wantStatus(t, d, "backlog")
	if d.RetryNote != designNote || d.Attempt != 1 || d.Outcome != "" {
		t.Fatalf("design %+v", d)
	}
	if ev := r.events(t, r.task(t, p.ID, "review").ID, "review"); len(ev) != 1 || ev[0] != "revisi ke-1: Designer, Researcher" {
		t.Fatalf("review events %q", ev)
	}

	r.fake.failErr = nil
	if err := r.e.Schedule(ctx); err != nil {
		t.Fatal(err)
	}
	r.finish(t, p, "research")
	if pr := r.lastPrompt(t); strings.Contains(pr, "## Catatan untuk percobaan ini") {
		t.Fatalf("script prompt has a note:\n%s", pr)
	}
	r.finish(t, p, "script")
	if pr := r.lastPrompt(t); !strings.Contains(pr, "## Catatan untuk percobaan ini\n"+designNote) {
		t.Fatalf("design prompt:\n%s", pr)
	}
}

func TestReviewStopsAfterThreeRounds(t *testing.T) {
	r := newRig(t, 0)
	p := r.reviewProd(t)
	issue := ReviewIssue{Role: "designer", Problem: "gelap", Fix: "terangkan"}
	for k := 1; k <= 3; k++ {
		r.reportReview(t, p, reviewJSON("revisi", issue), "")
		rv := r.task(t, p.ID, "review")
		if rv.ReviewRounds != k {
			t.Fatalf("round %d: %+v", k, rv)
		}
		if d := r.task(t, p.ID, "design"); d.Attempt != k+1 || !strings.HasPrefix(d.RetryNote, fmt.Sprintf("Revisi dari Reviewer (revisi ke-%d dari 3). Review lengkap: reviews/round-%d.json", k, k)) {
			t.Fatalf("design %+v", d)
		}
		r.finish(t, p, "design")
	}
	content := reviewJSON("revisi", issue)
	r.reportReview(t, p, content, "masih gelap")
	got := r.task(t, p.ID, "review")
	wantStatus(t, got, "needs_you")
	if !got.AwaitingApproval || got.ReviewRounds != 3 || got.Note != "masih gelap; batas 3 revisi tercapai, menunggu persetujuan akhir pemilik" {
		t.Fatalf("%+v", got)
	}
	if d := r.task(t, p.ID, "design"); d.Status != "done" || d.Attempt != 4 {
		t.Fatalf("design reset after the limit: %+v", d)
	}
	for n := 1; n <= 4; n++ {
		if _, err := os.Stat(filepath.Join(p.Dir, "reviews", fmt.Sprintf("round-%d.json", n))); err != nil {
			t.Fatalf("round %d: %v", n, err)
		}
	}
	if !r.fake.stopped(got.SessionID) || r.fake.stoppedNow(got.SessionID) {
		t.Fatal("review session must be stopped with grace")
	}
}

func TestOwnerRetryDoesNotCountRound(t *testing.T) {
	r := newRig(t, 0)
	p := r.reviewProd(t)
	r.reportReview(t, p, reviewJSON("revisi", ReviewIssue{Role: "designer", Problem: "gelap", Fix: "terangkan"}), "")
	r.finish(t, p, "design")
	r.reportReview(t, p, reviewJSON("lolos"), "")
	rv := r.task(t, p.ID, "review")
	if !rv.AwaitingApproval || rv.ReviewRounds != 1 {
		t.Fatalf("%+v", rv)
	}

	d := r.task(t, p.ID, "design")
	if err := r.e.RetryWithNote(ctx, d.ID, "", "Catatan dari pemilik:\nlebih terang"); err != nil {
		t.Fatal(err)
	}
	d = r.task(t, p.ID, "design")
	wantStatus(t, d, "running")
	if d.RetryNote != "Catatan dari pemilik:\nlebih terang" {
		t.Fatalf("design %+v", d)
	}
	rv = r.task(t, p.ID, "review")
	wantStatus(t, rv, "backlog")
	if rv.ReviewRounds != 1 || rv.AwaitingApproval || rv.RetryNote != "" {
		t.Fatalf("review %+v", rv)
	}
	if ev := r.events(t, rv.ID, "review"); len(ev) != 1 {
		t.Fatalf("owner retry added a review event: %q", ev)
	}
	r.finish(t, p, "design")
	r.clk.advance(time.Second) // events of one instant have no order
	r.reportReview(t, p, reviewJSON("revisi", ReviewIssue{Role: "designer", Problem: "p", Fix: "f"}), "")
	rv = r.task(t, p.ID, "review")
	if rv.ReviewRounds != 2 {
		t.Fatalf("review %+v", rv)
	}
	if ev := r.events(t, rv.ID, "review"); len(ev) != 2 || ev[1] != "revisi ke-2: Designer" {
		t.Fatalf("review events %q", ev)
	}
}

func TestReviewInvalidNeedsOwner(t *testing.T) {
	cases := []struct {
		name, content, note string
	}{
		{"tidak ada", "", "artefak wajib belum ada: review.json"},
		{"terlalu besar", reviewJSON("lolos") + strings.Repeat(" ", MaxReviewBytes), "review.json tidak sah: "},
		{"json rusak", `{"decision":`, "review.json tidak sah: JSON rusak"},
		{"field salah", `{"decision":"bagus","scores":{"isi":4,"visual":3,"teknis":5}}`, "review.json tidak sah: "},
		{"skor kurang", `{"decision":"lolos","scores":{"isi":4,"visual":3}}`, "review.json tidak sah: "},
		{"revisi tanpa peran sah", reviewJSON("revisi", ReviewIssue{Role: "editor", Problem: "p", Fix: "f"}), "review.json tidak sah: "},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, 0)
			p := r.reviewProd(t)
			rv := r.task(t, p.ID, "review")
			if c.content != "" {
				writeReview(t, p.Dir, c.content)
			}
			if err := r.e.Report(ctx, rv.SessionID, rv.ID, "done", "selesai"); err != nil {
				t.Fatal(err)
			}
			got := r.task(t, p.ID, "review")
			wantStatus(t, got, "needs_you")
			if !strings.HasPrefix(got.Note, c.note) || got.AwaitingApproval || got.ReviewRounds != 0 {
				t.Fatalf("%+v", got)
			}
			if r.fake.stopped(rv.SessionID) {
				t.Fatal("session must stay alive")
			}
			if _, err := os.Stat(filepath.Join(p.Dir, "reviews", "round-1.json")); err == nil {
				t.Fatal("invalid review copied")
			}
			if c.content != "" {
				want := "Review tidak sah: " + strings.TrimPrefix(got.Note, "review.json tidak sah: ")
				if n := r.noticeTexts(); len(n) == 0 || n[len(n)-1] != want {
					t.Fatalf("notices %q, want last %q", n, want)
				}
			}
			for _, s := range []string{"design", "script"} {
				if tk := r.task(t, p.ID, s); tk.Status != "done" {
					t.Fatalf("%+v", tk)
				}
			}
			// the reviewer fixes the file and reports again
			writeReview(t, p.Dir, reviewJSON("lolos"))
			if err := r.e.Report(ctx, rv.SessionID, rv.ID, "done", "diperbaiki"); err != nil {
				t.Fatal(err)
			}
			got = r.task(t, p.ID, "review")
			if !got.AwaitingApproval || got.Note != "diperbaiki; menunggu persetujuan akhir pemilik" {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestApproveNeedsOutputs(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "riset-naskah")
	draft, err := r.st.CreateAsset(ctx, store.Asset{Kind: "style", Name: "x", Status: "draft", SourceProductionID: p.ID}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.finish(t, p, "research", "research/research.md")
	scr := r.task(t, p.ID, "script")
	if err := r.e.Report(ctx, scr.SessionID, scr.ID, "partly", "setengah"); err != nil {
		t.Fatal(err)
	}
	err = r.e.Approve(ctx, scr.ID)
	if !errors.Is(err, ErrConflict) || err.Error() != "artefak wajib belum ada: script/script.md, script/storyboard.json" {
		t.Fatalf("approve without outputs: %v", err)
	}
	wantStatus(t, r.task(t, p.ID, "script"), "needs_you")
	writeFile(t, p.Dir, "script/script.md")
	if err := r.e.Approve(ctx, scr.ID); err == nil || err.Error() != "artefak wajib belum ada: script/storyboard.json" {
		t.Fatalf("approve with one output: %v", err)
	}
	writeFile(t, p.Dir, "script/storyboard.json")
	if err := r.e.Approve(ctx, scr.ID); err != nil {
		t.Fatal(err)
	}
	got := r.task(t, p.ID, "script")
	wantStatus(t, got, "done")
	if got.Note != "setengah; disetujui pemilik" || got.EndedAt == nil || got.AwaitingApproval {
		t.Fatalf("%+v", got)
	}
	if ev := r.events(t, scr.ID, "approve"); len(ev) != 1 {
		t.Fatalf("approve events %q", ev)
	}
	if !r.fake.stopped(scr.SessionID) || r.fake.stoppedNow(scr.SessionID) {
		t.Fatal("session must be stopped with grace")
	}
	if pr, _ := r.st.GetProduction(ctx, p.ID); pr.Status != "done" {
		t.Fatal(pr.Status)
	}
	// only the final approval activates drafts
	if a, _ := r.st.GetAsset(ctx, draft.ID); a.Status != "draft" {
		t.Fatalf("draft activated: %s", a.Status)
	}
}

func TestApproveFinalActivatesDrafts(t *testing.T) {
	r := newRig(t, 0)
	p := r.reviewProd(t)
	mine, err := r.st.CreateAsset(ctx, store.Asset{Kind: "style", Name: "x", Status: "draft", SourceProductionID: p.ID}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	other, err := r.st.CreateAsset(ctx, store.Asset{Kind: "style", Name: "y", Status: "draft", SourceProductionID: "lain"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.reportReview(t, p, reviewJSON("lolos"), "bagus")
	rv := r.task(t, p.ID, "review")
	if err := r.e.Approve(ctx, rv.ID); err != nil {
		t.Fatal(err)
	}
	got := r.task(t, p.ID, "review")
	wantStatus(t, got, "done")
	if got.AwaitingApproval || got.Note != "bagus; menunggu persetujuan akhir pemilik; disetujui pemilik" || got.EndedAt == nil {
		t.Fatalf("%+v", got)
	}
	if a, _ := r.st.GetAsset(ctx, mine.ID); a.Status != "active" {
		t.Fatalf("own draft %s", a.Status)
	}
	if a, _ := r.st.GetAsset(ctx, other.ID); a.Status != "draft" {
		t.Fatalf("other production's draft %s", a.Status)
	}
	if pr, _ := r.st.GetProduction(ctx, p.ID); pr.Status != "done" {
		t.Fatal(pr.Status)
	}
}

func TestApproveRunningConflict(t *testing.T) {
	r := newRig(t, 0)
	p := r.newProd(t, "riset-naskah")
	res := r.task(t, p.ID, "research")
	writeFile(t, p.Dir, "research/research.md")
	if err := r.e.Approve(ctx, res.ID); !errors.Is(err, ErrConflict) || err.Error() != ErrConflict.Error() {
		t.Fatalf("approve running: %v", err)
	}
	wantStatus(t, r.task(t, p.ID, "research"), "running")
	if r.fake.stopped(res.SessionID) {
		t.Fatal("running session stopped")
	}
	r.finish(t, p, "research")
	if err := r.e.Approve(ctx, res.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("approve done: %v", err)
	}
	if err := r.e.Approve(ctx, "tidak-ada"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("approve unknown: %v", err)
	}
}

func TestReviewerGetsTransitiveInputs(t *testing.T) {
	r := newRig(t, 0)
	p := r.reviewProd(t)
	pr := r.lastPrompt(t)
	for _, in := range []string{"- research/research.md", "- script/script.md", "- script/storyboard.json", "- design/style.md"} {
		if !strings.Contains(pr, in) {
			t.Errorf("review prompt lacks input %q:\n%s", in, pr)
		}
	}
	// other tasks keep their direct inputs only
	d, err := r.e.TaskPromptFor(ctx, r.task(t, p.ID, "design").ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(d, "research/research.md") || !strings.Contains(d, "- script/script.md") {
		t.Fatalf("design prompt:\n%s", d)
	}
}

func TestAwaitingApprovalNoLostNote(t *testing.T) {
	r := newRig(t, 0)
	p := r.reviewProd(t)
	r.reportReview(t, p, reviewJSON("lolos"), "bagus")
	rv := r.task(t, p.ID, "review")
	evBefore, _ := r.st.ListTaskEvents(ctx, rv.ID)
	r.e.SessionChanged(ctx, rv.SessionID, "exited", nil)
	e2 := &Engine{Store: r.st, Library: r.e.Library, Starter: newFake("x"), Now: r.clk.Now}
	if err := e2.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	got := r.task(t, p.ID, "review")
	evAfter, _ := r.st.ListTaskEvents(ctx, rv.ID)
	if got.Status != "needs_you" || !got.AwaitingApproval || got.Note != "bagus; menunggu persetujuan akhir pemilik" || len(evAfter) != len(evBefore) {
		t.Fatalf("%+v; events %d -> %d", got, len(evBefore), len(evAfter))
	}
	// Stop clears the mark
	if err := r.e.Stop(ctx, rv.ID); err != nil {
		t.Fatal(err)
	}
	if got := r.task(t, p.ID, "review"); got.Status != "failed" || got.AwaitingApproval {
		t.Fatalf("%+v", got)
	}
}
