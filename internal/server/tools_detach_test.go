package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// agentCallCtx posts an agent action under ctx and returns the error the
// client saw (a cancelled ctx ends the request early).
func (e *prodEnv) agentCallCtx(ctx context.Context, action string, body map[string]any) error {
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", e.sock)
		},
	}}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", "http://openace/agent/"+action, bytes.NewReader(b))
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	return nil
}

// waitFor polls cond for up to 5 s.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// hasArtifact reports whether production pid has an artifact at rel.
func (e *prodEnv) hasArtifact(t *testing.T, pid, rel, origin string) bool {
	arts, err := e.st.ListArtifacts(context.Background(), pid)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range arts {
		if a.Path == rel && a.Origin == origin {
			return true
		}
	}
	return false
}

// dropMidCall starts action under a context it cancels once started is
// closed, waits until the client gave up and the server saw it, then closes
// release so the provider answers.
func (e *prodEnv) dropMidCall(t *testing.T, action string, body map[string]any, started <-chan struct{}, release chan<- struct{}) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.agentCallCtx(ctx, action, body) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("provider never called")
	}
	cancel()
	if err := <-done; err == nil {
		t.Fatal("client call should have been cut off")
	}
	// Give the server time to notice the dropped connection.
	time.Sleep(300 * time.Millisecond)
	close(release)
}

func TestImageFinishesAfterClientDrops(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	gem, _ := fakeGeminiHook(t, testPNG(t), func() {
		close(started)
		<-release
	})
	e := newImageEnv(t, nil, func(c *Config) { c.GeminiBaseURL = gem.URL })
	if code, body := e.do(t, "PUT", "/api/credentials/gemini", map[string]string{"value": "AIza-x"}); code != http.StatusNoContent {
		t.Fatalf("put key: %d %s", code, body)
	}
	it := e.imageTask(t)
	e.dropMidCall(t, "image", it.body(map[string]any{"prompt": "p", "out": "visual/late.png"}), started, release)
	waitFor(t, "image artifact", func() bool { return e.hasArtifact(t, it.pid, "visual/late.png", "tool:image:gemini") })
	if _, err := os.Stat(filepath.Join(it.dir, "visual", "late.png")); err != nil {
		t.Fatal(err)
	}
}

func TestTTSFinishesAfterClientDrops(t *testing.T) {
	f := newFakeEleven(t)
	started, release := make(chan struct{}), make(chan struct{})
	f.during = func() {
		close(started)
		<-release
	}
	e := ttsEnv(t, map[string]string{"": sleepScript}, f, true, nil)
	e.putElevenKey(t)
	tid, sid, token, dir := e.runningTask(t)
	writeProdFile(t, dir, "script/narasi.txt", "Hai dunia")
	if err := e.st.PutSetting(context.Background(), "tts.voice", "v1"); err != nil {
		t.Fatal(err)
	}
	e.dropMidCall(t, "tts", ttsBody(tid, sid, token, "in", "script/narasi.txt", "out", "audio/late.mp3"), started, release)
	pid := filepath.Base(dir)
	waitFor(t, "tts artifact", func() bool { return e.hasArtifact(t, pid, "audio/late.mp3", "tool:tts") })
	if b, err := os.ReadFile(filepath.Join(dir, "audio", "late.mp3")); err != nil || string(b) != "ID3-fake-mp3" {
		t.Fatalf("mp3 %q %v", b, err)
	}
}

// recordArtifact publishes the task as it is in the store, not as it was
// loaded before a long tool call.
func TestToolArtifactPublishesCurrentTask(t *testing.T) {
	var e *prodEnv
	var tid string
	gem, _ := fakeGeminiHook(t, testPNG(t), func() {
		ctx := context.Background()
		tk, err := e.st.GetTask(ctx, tid)
		if err != nil {
			t.Error(err)
			return
		}
		tk.Note = "diubah selama alat berjalan"
		if err := e.st.UpdateTask(ctx, tk); err != nil {
			t.Error(err)
		}
	})
	e = newImageEnv(t, nil, func(c *Config) { c.GeminiBaseURL = gem.URL })
	if code, body := e.do(t, "PUT", "/api/credentials/gemini", map[string]string{"value": "AIza-x"}); code != http.StatusNoContent {
		t.Fatalf("put key: %d %s", code, body)
	}
	it := e.imageTask(t)
	tid = it.id
	events, stop := e.srv.events.subscribe()
	defer stop()
	if code, body := e.agentCall(t, "image", it.body(map[string]any{"prompt": "p", "out": "visual/a.png"})); code != http.StatusOK {
		t.Fatalf("image: %d %s", code, body)
	}
	for {
		select {
		case raw := <-events:
			var ev struct {
				Type string
				Data struct {
					ID, Note string
				}
			}
			if json.Unmarshal(raw, &ev) == nil && ev.Type == "task" && ev.Data.ID == tid && ev.Data.Note == "diubah selama alat berjalan" {
				return
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no task event with the current note")
		}
	}
}
