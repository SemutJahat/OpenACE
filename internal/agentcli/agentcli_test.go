package agentcli

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fake struct {
	sock   string
	path   string
	body   map[string]any
	status int
	resp   string
}

func newFake(t *testing.T, status int, resp string) *fake {
	t.Helper()
	dir, err := os.MkdirTemp("", "oa")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	f := &fake{sock: filepath.Join(dir, "s"), status: status, resp: resp}
	ln, err := net.Listen("unix", f.sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.path = r.Method + " " + r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &f.body)
		w.WriteHeader(f.status)
		_, _ = io.WriteString(w, f.resp)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return f
}

func envFor(sock string) func(string) string {
	m := map[string]string{"OPENACE_SESSION": "s1", "OPENACE_TOKEN": "tok", "OPENACE_SOCKET": sock, "OPENACE_TASK": "t1"}
	return func(k string) string { return m[k] }
}

func run(cmd string, args []string, env func(string) string) (int, string, string) {
	var o, e bytes.Buffer
	c := Run(cmd, args, env, &o, &e)
	return c, o.String(), e.String()
}

func TestReportSendsBody(t *testing.T) {
	f := newFake(t, 204, "")
	c, _, e := run("report", []string{"--outcome", "done", "--note", "selesai"}, envFor(f.sock))
	if c != 0 {
		t.Fatalf("exit %d: %s", c, e)
	}
	if f.path != "POST /agent/report" {
		t.Fatalf("path %q", f.path)
	}
	for k, v := range map[string]string{"session": "s1", "token": "tok", "task": "t1", "outcome": "done", "note": "selesai"} {
		if f.body[k] != v {
			t.Errorf("%s = %v, want %s", k, f.body[k], v)
		}
	}
}

func TestAskSendsQuestion(t *testing.T) {
	f := newFake(t, 204, "")
	c, o, _ := run("ask", []string{"mau", "pakai", "gaya", "apa?"}, envFor(f.sock))
	if c != 0 || f.path != "POST /agent/ask" || f.body["question"] != "mau pakai gaya apa?" {
		t.Fatalf("exit %d path %q body %v", c, f.path, f.body)
	}
	if !strings.Contains(o, "pertanyaan terkirim; jawabannya akan diketik ke sesi ini") {
		t.Fatalf("stdout %q", o)
	}
}

func TestArtifactPutPrintsVersion(t *testing.T) {
	f := newFake(t, 200, `{"version":3}`)
	c, o, e := run("artifact", []string{"put", "script/a.md", "--kind", "naskah"}, envFor(f.sock))
	if c != 0 {
		t.Fatalf("exit %d: %s", c, e)
	}
	if strings.TrimSpace(o) != "script/a.md v3" {
		t.Fatalf("stdout %q", o)
	}
	if f.path != "POST /agent/artifact-put" || f.body["path"] != "script/a.md" || f.body["kind"] != "naskah" {
		t.Fatalf("%q %v", f.path, f.body)
	}
}

func TestArtifactListAndGet(t *testing.T) {
	f := newFake(t, 200, `[{"path":"a.md","kind":"k","version":2}]`)
	c, o, _ := run("artifact", []string{"list"}, envFor(f.sock))
	if c != 0 || f.path != "POST /agent/artifact-list" || !strings.Contains(o, "a.md") || !strings.Contains(o, "v2") {
		t.Fatalf("exit %d %q %q", c, f.path, o)
	}
	f2 := newFake(t, 200, `{"abs":"/p/a.md"}`)
	c, o, _ = run("artifact", []string{"get", "a.md"}, envFor(f2.sock))
	if c != 0 || strings.TrimSpace(o) != "/p/a.md" || f2.body["path"] != "a.md" {
		t.Fatalf("exit %d %q %v", c, o, f2.body)
	}
}

func TestServerErrorExit1(t *testing.T) {
	f := newFake(t, 409, `{"error":"tugas sudah selesai"}`)
	c, _, e := run("report", []string{"--outcome", "done"}, envFor(f.sock))
	if c != 1 || !strings.Contains(e, "tugas sudah selesai") {
		t.Fatalf("exit %d stderr %q", c, e)
	}
}

func TestMissingEnvExit1(t *testing.T) {
	c, _, e := run("report", []string{"--outcome", "done"}, func(string) string { return "" })
	if c != 1 || !strings.Contains(e, "openace: bukan sesi tugas OpenACE (OPENACE_TASK kosong)") {
		t.Fatalf("exit %d stderr %q", c, e)
	}
}

func TestBadFlagsExit2(t *testing.T) {
	f := newFake(t, 204, "")
	env := envFor(f.sock)
	for _, tc := range []struct {
		cmd  string
		args []string
	}{
		{"report", nil},
		{"report", []string{"--outcome", "ngawur"}},
		{"report", []string{"--bogus"}},
		{"ask", nil},
		{"artifact", nil},
		{"artifact", []string{"put"}},
		{"artifact", []string{"put", "a", "--bogus"}},
		{"artifact", []string{"nope"}},
		{"task", []string{"nope"}},
		{"nope", nil},
	} {
		if c, _, _ := run(tc.cmd, tc.args, env); c != 2 {
			t.Errorf("%s %v: exit %d, want 2", tc.cmd, tc.args, c)
		}
	}
	if f.path != "" {
		t.Errorf("request sent: %s", f.path)
	}
}

func TestTaskShowPrintsPrompt(t *testing.T) {
	f := newFake(t, 200, `{"prompt":"tulis naskah\nbaris dua"}`)
	c, o, _ := run("task", []string{"show"}, envFor(f.sock))
	if c != 0 || o != "tulis naskah\nbaris dua" || f.path != "POST /agent/task" {
		t.Fatalf("exit %d %q %q", c, o, f.path)
	}
}
