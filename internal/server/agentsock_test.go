package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runningTask creates a production whose research task sleeps, and returns
// the task ID, its session's ID and token.
func (e *prodEnv) runningTask(t *testing.T) (taskID, sid, token, dir string) {
	t.Helper()
	p := e.profile(t, "claude")
	r := e.createProduction(t, p, p)
	tk := r.Tasks[0]
	if tk["status"] != "running" {
		t.Fatalf("task %v", tk)
	}
	sess, ok := e.mgr.Get(tk["sessionId"].(string))
	if !ok {
		t.Fatal("task session not running")
	}
	return tk["id"].(string), sess.ID(), sess.Token(), filepath.Join(realHome(t), "productions", r.Production["id"].(string))
}

func TestAgentSocketRejectsForeignToken(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": sleepScript}, nil)
	tid, sid, token, _ := e.runningTask(t)
	plain := e.startSession(t) // a session that is no task's
	ps, _ := e.mgr.Get(plain.ID)

	for name, body := range map[string]map[string]any{
		"wrong token":     {"session": sid, "token": "bad", "task": tid},
		"empty token":     {"session": sid, "token": "", "task": tid},
		"other's token":   {"session": sid, "token": ps.Token(), "task": tid},
		"unknown session": {"session": "nope", "token": token, "task": tid},
		"plain session":   {"session": plain.ID, "token": ps.Token(), "task": tid},
	} {
		for _, action := range []string{"report", "ask", "artifact-put", "artifact-list", "artifact-get", "task"} {
			b := map[string]any{"outcome": "failed", "question": "q", "path": "brief.md"}
			for k, v := range body {
				b[k] = v
			}
			code, out := e.agentCall(t, action, b)
			if code != http.StatusForbidden || !strings.Contains(out, `"error"`) {
				t.Fatalf("%s %s: %d %s, want 403", name, action, code, out)
			}
		}
	}
	if tk := e.task(t, tid); tk["status"] != "running" || tk["outcome"] != "" {
		t.Fatalf("task changed by rejected calls: %v", tk)
	}

	// The right token works; once the session ended it no longer does.
	code, out := e.agentCall(t, "task", map[string]any{"session": sid, "token": token, "task": tid})
	if code != 200 || !strings.Contains(out, `"prompt"`) {
		t.Fatalf("task show: %d %s", code, out)
	}
	code, out = e.agentCall(t, "artifact-list", map[string]any{"session": sid, "token": token, "task": tid})
	if code != 200 || strings.TrimSpace(out) != "[]" {
		t.Fatalf("artifact list: %d %s", code, out)
	}
	if code, out := e.agentCall(t, "nope", map[string]any{"session": sid, "token": token, "task": tid}); code != http.StatusNotFound {
		t.Fatalf("unknown action: %d %s", code, out)
	}
	sess, _ := e.mgr.Get(sid)
	if err := e.mgr.Kill(sid); err != nil {
		t.Fatal(err)
	}
	<-sess.Done()
	if code, out := e.agentCall(t, "report", map[string]any{"session": sid, "token": token, "task": tid, "outcome": "done"}); code != http.StatusForbidden {
		t.Fatalf("ended session: %d %s, want 403", code, out)
	}
}

func TestAgentSocketRejectsOtherTask(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": sleepScript}, nil)
	ta, sa, tokA, dirA := e.runningTask(t)
	tb, _, _, _ := e.runningTask(t)

	for _, action := range []string{"report", "ask", "artifact-put", "artifact-list", "artifact-get", "task"} {
		code, out := e.agentCall(t, action, map[string]any{
			"session": sa, "token": tokA, "task": tb, "outcome": "done", "question": "q", "path": "brief.md",
		})
		if code != http.StatusForbidden {
			t.Fatalf("%s for another task: %d %s, want 403", action, code, out)
		}
		code, out = e.agentCall(t, action, map[string]any{
			"session": sa, "token": tokA, "task": "nope", "outcome": "done", "question": "q", "path": "brief.md",
		})
		if code != http.StatusForbidden {
			t.Fatalf("%s for unknown task: %d %s, want 403", action, code, out)
		}
	}
	if tk := e.task(t, tb); tk["status"] != "running" || tk["outcome"] != "" {
		t.Fatalf("other task changed: %v", tk)
	}

	call := func(action string, extra map[string]any) (int, string) {
		b := map[string]any{"session": sa, "token": tokA, "task": ta}
		for k, v := range extra {
			b[k] = v
		}
		return e.agentCall(t, action, b)
	}
	if code, out := call("report", map[string]any{"outcome": "great"}); code != http.StatusBadRequest {
		t.Fatalf("bad outcome: %d %s, want 400", code, out)
	}
	if code, out := call("ask", map[string]any{"question": "  "}); code != http.StatusBadRequest {
		t.Fatalf("empty question: %d %s, want 400", code, out)
	}
	if code, out := call("artifact-put", map[string]any{"path": ""}); code != http.StatusBadRequest {
		t.Fatalf("empty path: %d %s, want 400", code, out)
	}
	if err := os.WriteFile(filepath.Join(dirA, "research", "research.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := call("artifact-get", map[string]any{"path": "research/research.md"}); code != 200 ||
		!strings.Contains(out, filepath.Join(dirA, "research", "research.md")) {
		t.Fatalf("artifact get: %d %s", code, out)
	}
	if code, out := call("report", map[string]any{"outcome": "done", "note": "ok"}); code/100 != 2 {
		t.Fatalf("report: %d %s", code, out)
	}
	if tk := e.task(t, ta); tk["status"] != "done" {
		t.Fatalf("reported task %v", tk)
	}
	// A second report, and anything changing the task after it, conflicts.
	if code, out := call("report", map[string]any{"outcome": "failed"}); code != http.StatusConflict {
		t.Fatalf("second report: %d %s, want 409", code, out)
	}
	if code, out := call("ask", map[string]any{"question": "again?"}); code != http.StatusConflict {
		t.Fatalf("ask after done: %d %s, want 409", code, out)
	}
	if code, out := call("artifact-put", map[string]any{"path": "research/research.md"}); code != http.StatusConflict {
		t.Fatalf("artifact put after done: %d %s, want 409", code, out)
	}
	if tk := e.task(t, ta); tk["status"] != "done" || tk["outcome"] != "done" {
		t.Fatalf("task after rejected report %v", tk)
	}
}
