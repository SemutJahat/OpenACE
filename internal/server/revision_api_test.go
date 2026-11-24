package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openace/internal/catalog"
	"openace/internal/pipeline"
)

// revisionEnv is a research -> design -> review production whose review task
// waits in needs_you with a pending revision naming the designer.
func revisionEnv(t *testing.T) (*prodEnv, string, string, string) {
	return revisionEnvWith(t, newProdEnv(t, map[string]string{"": sleepScript}, nil))
}

func revisionEnvWith(t *testing.T, e *prodEnv) (_ *prodEnv, pid string, review, design string) {
	t.Helper()
	ctx := context.Background()
	if err := e.srv.cfg.Library.SaveTeam(ctx, catalog.Team{ID: "tim-review", Name: "Tim Review", ContentType: "video", Stages: []catalog.Stage{
		{ID: "research", Role: "researcher"},
		{ID: "design", Role: "designer", After: []string{"research"}},
		{ID: "review", Role: "reviewer", After: []string{"design"}},
	}}); err != nil {
		t.Fatal(err)
	}
	p := e.profile(t, "claude")
	code, body := e.do(t, "POST", "/api/productions", map[string]any{
		"title": "Lebah", "brief": "b", "teamId": "tim-review", "platforms": []string{"tiktok"},
		"roles": map[string]string{"researcher": p, "designer": p, "reviewer": p},
	})
	wantCode(t, "create", code, body, http.StatusCreated)
	r := decode[prodResp](t, body)
	pid = r.Production["id"].(string)
	prod, err := e.st.GetProduction(ctx, pid)
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := e.st.ListTasks(ctx, pid)
	if err != nil {
		t.Fatal(err)
	}
	for _, tk := range tasks {
		switch tk.StageID {
		case "research", "design":
			tk.Status = "done"
			if tk.StageID == "design" {
				design = tk.ID
			}
		case "review":
			review = tk.ID
			tk.Status, tk.Outcome, tk.AwaitingApproval, tk.PendingReview = "needs_you", "done", true, "reviews/round-1.json"
		}
		if err := e.st.UpdateTask(ctx, tk); err != nil {
			t.Fatal(err)
		}
	}
	rv, err := json.Marshal(pipeline.Review{Decision: "revisi", Scores: map[string]int{"isi": 4, "visual": 3, "teknis": 5},
		Issues: []pipeline.ReviewIssue{{Role: "designer", Target: "design/style.md", Problem: "warna pucat", Fix: "naikkan kontras"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(prod.Dir, "reviews"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(prod.Dir, "reviews", "round-1.json"), rv, 0o644); err != nil {
		t.Fatal(err)
	}
	return e, pid, review, design
}

func TestRevisionRoute(t *testing.T) {
	e, _, review, design := revisionEnv(t)
	code, body := e.do(t, "GET", "/api/tasks/"+review+"/revision", nil)
	wantCode(t, "revision", code, body, 200)
	got := decode[struct {
		Round  string
		Issues []map[string]string
	}](t, body)
	if got.Round != "reviews/round-1.json" || len(got.Issues) != 1 {
		t.Fatalf("revision %s", body)
	}
	for k, want := range map[string]string{"role": "designer", "roleName": "Designer", "target": "design/style.md",
		"problem": "warna pucat", "fix": "naikkan kontras"} {
		if got.Issues[0][k] != want {
			t.Fatalf("issue %s = %q, want %q (%s)", k, got.Issues[0][k], want, body)
		}
	}
	if tk := e.task(t, review); tk["pendingReview"] != "reviews/round-1.json" {
		t.Fatalf("task json %v", tk)
	}
	// nothing pending on the designer task
	if code, body := e.do(t, "GET", "/api/tasks/"+design+"/revision", nil); code != http.StatusConflict {
		t.Fatalf("not pending: %d %s", code, body)
	}
}

func TestReviseRouteThenConflict(t *testing.T) {
	e, _, review, design := revisionEnv(t)
	code, body := e.do(t, "POST", "/api/tasks/"+review+"/revise", nil)
	wantCode(t, "revise", code, body, 200)
	got := decode[map[string]any](t, body)
	if got["id"] != review || got["pendingReview"] != "" || got["awaitingApproval"] != false {
		t.Fatalf("revised review %v", got)
	}
	if tk := e.task(t, design); tk["status"] == "done" || tk["attempt"] != float64(2) {
		t.Fatalf("designer not queued: %v", tk)
	}
	if code, body := e.do(t, "POST", "/api/tasks/"+review+"/revise", nil); code != http.StatusConflict {
		t.Fatalf("second revise: %d %s", code, body)
	}
}

func TestReviseBrokenCopy400(t *testing.T) {
	e, pid, review, _ := revisionEnv(t)
	prod, _ := e.st.GetProduction(context.Background(), pid)
	if err := os.WriteFile(filepath.Join(prod.Dir, "reviews", "round-1.json"), []byte(`{"decision":`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, body := e.do(t, "POST", "/api/tasks/"+review+"/revise", nil)
	if code != http.StatusBadRequest || !strings.Contains(string(body), "review tidak bisa dibaca") {
		t.Fatalf("broken copy: %d %s", code, body)
	}
	if tk := e.task(t, review); tk["pendingReview"] != "reviews/round-1.json" || tk["status"] != "needs_you" {
		t.Fatalf("task changed: %v", tk)
	}
}

func TestDirectorStatusPendingReview(t *testing.T) {
	e, pid, _, _ := revisionEnvWith(t, newDirEnv(t, "", nil))
	d := e.startDirector(t, pid, e.namedProfile(t, "director", "claude"))
	code, out := e.directorCall(t, "director-status", d.SessionID, pid, nil)
	var r struct{ Tasks []map[string]any }
	if code != http.StatusOK || json.Unmarshal([]byte(out), &r) != nil {
		t.Fatalf("status: %d %s", code, out)
	}
	for _, tk := range r.Tasks {
		want := ""
		if tk["stage"] == "review" {
			want = "reviews/round-1.json"
		}
		if got, ok := tk["pendingReview"]; !ok || got != want {
			t.Fatalf("task %v pendingReview = %v (present %v), want %q", tk, got, ok, want)
		}
	}
}
