package hookcli

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestHookCLIAlwaysZero(t *testing.T) {
	dir, err := os.MkdirTemp("", "oa")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	env := envOf(map[string]string{
		"OPENACE_SESSION": "s1",
		"OPENACE_TOKEN":   "t1",
		"OPENACE_SOCKET":  filepath.Join(dir, "nowhere.sock"),
	})

	var out bytes.Buffer
	if code := Run([]string{"--event", "turn.done", "--state", "done"}, env, strings.NewReader(`{}`), &out); code != 0 {
		t.Fatalf("exit %d, want 0", code)
	}
	if out.Len() != 0 {
		t.Fatalf("stdout %q, want empty", out.String())
	}

	out.Reset()
	if code := Run([]string{"--event", "turn.done", "--reply", "{}"}, env, strings.NewReader(``), &out); code != 0 {
		t.Fatalf("exit %d, want 0", code)
	}
	if out.String() != "{}" {
		t.Fatalf("stdout %q, want {}", out.String())
	}

	// No environment at all, bad flags: still 0, still the reply.
	out.Reset()
	if code := Run([]string{"--bogus", "--reply", `{"decision":"stop"}`, "--event"}, envOf(nil), nil, &out); code != 0 {
		t.Fatalf("exit %d, want 0", code)
	}
	if out.String() != `{"decision":"stop"}` {
		t.Fatalf("stdout %q", out.String())
	}
}

type captured struct {
	Session, Token, Event, State string
	Payload                      json.RawMessage
}

// fakeServer listens on a short unix socket path and records each /hook body.
func fakeServer(t *testing.T) (string, <-chan captured) {
	t.Helper()
	dir, err := os.MkdirTemp("", "oa")
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "h.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan captured, 4)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/hook" {
			http.NotFound(w, r)
			return
		}
		var c captured
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			t.Errorf("decode: %v", err)
		}
		got <- c
		w.WriteHeader(http.StatusNoContent)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() {
		srv.Close()
		os.RemoveAll(dir)
	})
	return sock, got
}

func TestHookCLIReports(t *testing.T) {
	sock, got := fakeServer(t)
	env := envOf(map[string]string{"OPENACE_SESSION": "s1", "OPENACE_TOKEN": "t1", "OPENACE_SOCKET": sock})

	var out bytes.Buffer
	args := []string{"--agent=codex", "--event", "turn.done", "--state=done", "extra"}
	if code := Run(args, env, strings.NewReader(`{"a":1}`), &out); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if out.Len() != 0 {
		t.Fatalf("stdout %q, want empty", out.String())
	}
	select {
	case c := <-got:
		if c.Session != "s1" || c.Token != "t1" || c.Event != "turn.done" || c.State != "done" {
			t.Fatalf("body %+v", c)
		}
		if string(c.Payload) != `{"a":1}` {
			t.Fatalf("payload %s", c.Payload)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no hook received")
	}

	// State only: no event.
	if code := Run([]string{"--state", "done"}, env, strings.NewReader(""), &out); code != 0 {
		t.Fatalf("exit %d", code)
	}
	select {
	case c := <-got:
		if c.Event != "" || c.State != "done" {
			t.Fatalf("body %+v", c)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no hook received")
	}
}
