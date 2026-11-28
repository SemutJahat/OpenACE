package server

import (
	"context"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"openace/internal/agent"
	"openace/internal/catalog"
	"openace/internal/secrets"
	"openace/internal/store"
	"openace/internal/tools/stt"
)

// ttsEnv is a production env with secrets and, with narrating, a
// researcher role that has the narration-tts skill.
func ttsEnv(t *testing.T, scripts map[string]string, narrating bool, edit func(*Config)) *prodEnv {
	t.Helper()
	return newProdEnv(t, scripts, func(c *Config) {
		b, err := secrets.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		c.Secrets = b
		lib := catalog.NewLibrary(c.Store, nil)
		ctx := context.Background()
		if err := lib.Seed(ctx); err != nil {
			t.Fatal(err)
		}
		if narrating {
			r, err := lib.Role(ctx, "researcher")
			if err != nil {
				t.Fatal(err)
			}
			r.Skills = append(r.Skills, "narration-tts")
			if err := lib.SaveRole(ctx, r); err != nil {
				t.Fatal(err)
			}
		}
		c.Library = lib
		if edit != nil {
			edit(c)
		}
	})
}

func writeProdFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func ttsBody(tid, sid, token string, kv ...string) map[string]any {
	b := map[string]any{"session": sid, "token": token, "task": tid}
	for i := 0; i+1 < len(kv); i += 2 {
		b[kv[i]] = kv[i+1]
	}
	return b
}

// A second call replaces the audio as a new version; without --alignment
// only the audio is written.
func TestTTSRewriteIsNewVersion(t *testing.T) {
	g := newGemEnv(t, true)
	writeProdFile(t, g.dir, "n.txt", "Hai dunia")
	for i := 0; i < 2; i++ {
		code, out := g.tts(t, "in", "n.txt", "out", "audio/n.wav", "voice", "gemini:Kore")
		if code != 200 || !strings.Contains(out, `"alignment":""`) {
			t.Fatalf("tts %d: %d %s", i, code, out)
		}
	}
	arts, _ := g.st.ListArtifacts(context.Background(), g.taskProduction(t, g.tid))
	n := 0
	for _, a := range arts {
		if a.Path == "audio/n.wav" {
			n = max(n, a.Version)
		}
	}
	if n != 2 || len(arts) != 1 || g.sc.callCount() != 0 {
		t.Fatalf("artifacts %+v, transcription %d", arts, g.sc.callCount())
	}
	assertNoTemps(t, filepath.Join(g.dir, "audio")) // the replaced WAV's backup is gone too
}

// assertNoTemps fails when folder holds a leftover tts temp file.
func assertNoTemps(t *testing.T, folder string) {
	t.Helper()
	ents, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range ents {
		if ok, _ := filepath.Match(".openace-tts-*", en.Name()); ok {
			t.Fatalf("temp file left in %s: %s", folder, en.Name())
		}
	}
}

// assertNothingWritten fails when folder rel exists in the production or
// the production has any artifact.
func (e *prodEnv) assertNothingWritten(t *testing.T, tid, dir, rel string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, rel)); !os.IsNotExist(err) {
		t.Fatalf("%s written: %v", rel, err)
	}
	arts, err := e.st.ListArtifacts(context.Background(), e.taskProduction(t, tid))
	if err != nil || len(arts) != 0 {
		t.Fatalf("artifacts recorded: %+v %v", arts, err)
	}
}

func (e *prodEnv) taskProduction(t *testing.T, tid string) string {
	t.Helper()
	tk, err := e.st.GetTask(context.Background(), tid)
	if err != nil {
		t.Fatal(err)
	}
	return tk.ProductionID
}

func TestTTSRequiresNarrationSkill(t *testing.T) {
	gem := newFakeGemTTS(t)
	e := ttsEnv(t, map[string]string{
		"research": `set -e
mkdir -p research
echo "# temuan" > research/research.md
"$OPENACE_BIN" artifact put research/research.md
"$OPENACE_BIN" report --outcome done
sleep 30`,
		"script": sleepScript,
	}, false, func(c *Config) { c.GeminiBaseURL = gem.URL })
	e.putGeminiKey(t)
	r := e.createProduction(t, e.namedProfile(t, "research", "claude"), e.namedProfile(t, "script", "claude"))
	st := e.waitStatus(t, r.Tasks[1]["id"].(string), "running")
	if st["roleId"] != "scriptwriter" {
		t.Fatalf("task %v", st)
	}
	sess, ok := e.mgr.Get(st["sessionId"].(string))
	if !ok {
		t.Fatal("no session")
	}
	dir := filepath.Join(realHome(t), "productions", r.Production["id"].(string))
	writeProdFile(t, dir, "script/narasi.txt", "Hai dunia")

	code, out := e.agentCall(t, "tts", ttsBody(st["id"].(string), sess.ID(), sess.Token(),
		"in", "script/narasi.txt", "out", "suara/n.wav", "alignment", "suara/n.json", "voice", "gemini:Kore"))
	if code != http.StatusForbidden || !strings.Contains(out, "this role may not use tts") {
		t.Fatalf("tts as scriptwriter: %d %s", code, out)
	}
	if gem.count() != 0 {
		t.Fatalf("provider called %d times", gem.count())
	}
	if _, err := os.Stat(filepath.Join(dir, "suara")); !os.IsNotExist(err) {
		t.Fatalf("output folder written: %v", err)
	}
	// Any role may list voices.
	if code, out := e.agentCall(t, "tts-voices", ttsBody(st["id"].(string), sess.ID(), sess.Token())); code != 200 {
		t.Fatalf("voices as scriptwriter: %d %s", code, out)
	}
}

func TestTTSPathEscapeRejected(t *testing.T) {
	g := newGemEnv(t, true)
	e, tid, sid, token, dir := g.prodEnv, g.tid, g.sid, g.token, g.dir
	writeProdFile(t, dir, "script/narasi.txt", "Hai dunia")
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("rahasia"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "luar")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, kv := range map[string][]string{
		"in up":             {"in", "../../etc/passwd", "out", "suara/n.wav"},
		"in absolute":       {"in", "/etc/passwd", "out", "suara/n.wav"},
		"in via symlink":    {"in", "luar/secret.txt", "out", "suara/n.wav"},
		"in folder":         {"in", "script", "out", "suara/n.wav"},
		"in missing":        {"in", "script/nope.txt", "out", "suara/n.wav"},
		"out up":            {"in", "script/narasi.txt", "out", "../evil.wav"},
		"out absolute":      {"in", "script/narasi.txt", "out", filepath.Join(outside, "evil.wav")},
		"out via symlink":   {"in", "script/narasi.txt", "out", "luar/evil.wav"},
		"out is folder":     {"in", "script/narasi.txt", "out", "folder"},
		"align up":          {"in", "script/narasi.txt", "out", "suara/n.wav", "alignment", "../../evil.json"},
		"align via link":    {"in", "script/narasi.txt", "out", "suara/n.wav", "alignment", "luar/evil.json"},
		"align same output": {"in", "script/narasi.txt", "out", "suara/n.wav", "alignment", "suara/./n.wav"},
		"out empty":         {"in", "script/narasi.txt", "out", ""},
		"in empty":          {"in", "", "out", "suara/n.wav"},
	} {
		kv = append(kv, "voice", "gemini:Kore")
		code, out := e.agentCall(t, "tts", ttsBody(tid, sid, token, kv...))
		if code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s, want 400", name, code, out)
		}
	}
	if g.gem.count() != 0 {
		t.Fatalf("provider called %d times", g.gem.count())
	}
	if _, err := os.Stat(filepath.Join(dir, "suara")); !os.IsNotExist(err) {
		t.Fatalf("output folder written: %v", err)
	}
	ents, _ := os.ReadDir(outside)
	if len(ents) != 1 {
		t.Fatalf("outside folder touched: %v", ents)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "evil.wav")); !os.IsNotExist(err) {
		t.Fatal("wrote above the production")
	}
}

func TestTTSValidatesTextAndVoice(t *testing.T) {
	g := newGemEnv(t, true)
	e, tid, sid, token, dir := g.prodEnv, g.tid, g.sid, g.token, g.dir
	writeProdFile(t, dir, "t/ok.txt", strings.Repeat("é", 5000)) // 5000 runes, 10000 bytes
	writeProdFile(t, dir, "t/long.txt", strings.Repeat("a", 5001))
	writeProdFile(t, dir, "t/blank.txt", " \n\t ")
	call := func(in, voice string) (int, string) {
		return e.agentCall(t, "tts", ttsBody(tid, sid, token, "in", in, "out", "audio/n.wav", "voice", voice))
	}
	if code, out := call("t/long.txt", "gemini:Kore"); code != 400 || !strings.Contains(out, "5,000") {
		t.Fatalf("long: %d %s", code, out)
	}
	if code, out := call("t/blank.txt", "gemini:Kore"); code != 400 {
		t.Fatalf("blank: %d %s", code, out)
	}
	code, out := call("t/ok.txt", "")
	if code != 400 || !strings.Contains(out, "no voice chosen (set --voice or choose a default voice on the Agents page)") {
		t.Fatalf("no voice: %d %s", code, out)
	}
	if g.gem.count() != 0 {
		t.Fatalf("provider called %d times", g.gem.count())
	}
	if code, out := call("t/ok.txt", "gemini:Kore"); code != 200 {
		t.Fatalf("5000 runes: %d %s", code, out)
	}
}

// TestTTSOutputSwappedDuringCall: a folder swapped for a symlink while
// Gemini is answering is refused, and nothing is written through it.
func TestTTSOutputSwappedDuringCall(t *testing.T) {
	g := newGemEnv(t, true)
	e, tid, sid, token, dir, f := g.prodEnv, g.tid, g.sid, g.token, g.dir, g.gem
	writeProdFile(t, dir, "script/narasi.txt", "Hai dunia")
	outside := t.TempDir()
	for name, target := range map[string]string{
		"inside":  filepath.Join(dir, "research"), // another folder of the production
		"outside": outside,
	} {
		link := filepath.Join(dir, "suara-"+name)
		f.mu.Lock()
		f.during = func() {
			if err := os.Symlink(target, link); err != nil {
				t.Error(err)
			}
		}
		f.mu.Unlock()
		code, out := e.agentCall(t, "tts", ttsBody(tid, sid, token, "in", "script/narasi.txt", "out", "suara-"+name+"/n.wav", "voice", "gemini:Kore"))
		if code != http.StatusBadRequest || (name == "inside" && !strings.Contains(out, "the output path changed while the tool was running")) {
			t.Fatalf("%s: %d %s, want 400", name, code, out)
		}
		if _, err := os.Stat(filepath.Join(target, "n.wav")); !os.IsNotExist(err) {
			t.Fatalf("%s: wrote through the symlink", name)
		}
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Fatalf("outside written: %v", ents)
	}
	if arts, _ := e.st.ListArtifacts(context.Background(), e.taskProduction(t, tid)); len(arts) != 0 {
		t.Fatalf("artifacts: %+v", arts)
	}
}

// TestWriteAllAtomicRestoresOnFailure: when a later rename fails, files
// already put in place get their previous content back.
func TestWriteAllAtomicRestoresOnFailure(t *testing.T) {
	dir := t.TempDir()
	a, fresh, b := filepath.Join(dir, "a.mp3"), filepath.Join(dir, "baru.mp3"), filepath.Join(dir, "b.json")
	if err := os.WriteFile(a, []byte("lama"), 0o644); err != nil {
		t.Fatal(err)
	}
	// b is a non-empty folder, so renaming onto it fails.
	if err := os.MkdirAll(filepath.Join(b, "isi"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := writeAllAtomic([]pendingFile{{abs: a, data: []byte("baru")}, {abs: fresh, data: []byte("x")}, {abs: b, data: []byte("{}")}})
	if err == nil {
		t.Fatal("want an error")
	}
	if got, _ := os.ReadFile(a); string(got) != "lama" {
		t.Fatalf("a not restored: %q", got)
	}
	if _, err := os.Stat(fresh); !os.IsNotExist(err) {
		t.Fatal("new file left after failure")
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 2 {
		t.Fatalf("leftovers: %v", ents)
	}
	// Success replaces and leaves no backups.
	if err := writeAllAtomic([]pendingFile{{abs: a, data: []byte("baru")}, {abs: fresh, data: []byte("x")}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(a); string(got) != "baru" {
		t.Fatalf("a %q", got)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 3 {
		t.Fatalf("leftovers: %v", ents)
	}
}

func TestKeyNeverInAgentEnv(t *testing.T) {
	gem, sc := newFakeGemTTS(t), newFakeSTT(t, sttAnswer(stt.Word{Text: "Hai", Start: 0, End: 0.5}, stt.Word{Text: "dunia", Start: 0.5, End: 1}))
	envFile := filepath.Join(t.TempDir(), "env.txt")
	var mu sync.Mutex
	var launches []string
	e := ttsEnv(t, map[string]string{"": `env > "` + envFile + `"; echo mulai; sleep 30`}, true, func(c *Config) {
		c.GeminiBaseURL = gem.URL
		c.STT = &stt.Client{BaseURL: sc.URL}
		prev := c.LaunchOverride
		c.LaunchOverride = func(p store.AgentProfile, prompt string) agent.Launch {
			l := prev(p, prompt)
			mu.Lock()
			launches = append(launches, prompt, strings.Join(l.Argv, " "), strings.Join(l.Env, "\n"))
			for path, content := range l.Files {
				launches = append(launches, path, string(content))
			}
			mu.Unlock()
			return l
		}
	})
	e.putGeminiKey(t)
	tid, sid, token, dir := e.runningTask(t)
	writeProdFile(t, dir, "script/narasi.txt", "Hai dunia")
	if code, out := e.agentCall(t, "tts", ttsBody(tid, sid, token, "in", "script/narasi.txt", "out", "audio/n.wav", "alignment", "audio/n.json", "voice", "gemini:Kore")); code != 200 {
		t.Fatalf("tts: %d %s", code, out)
	}
	if gem.keys[0] != geminiKey || sc.sentKeys()[0] != geminiKey {
		t.Fatal("key not sent to the provider")
	}

	deadline := time.Now().Add(10 * time.Second)
	var env []byte
	for {
		env, _ = os.ReadFile(envFile)
		if strings.Contains(string(env), "OPENACE_TOKEN=") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("agent never wrote its env: %q", env)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if strings.Contains(string(env), geminiKey) {
		t.Fatal("key in the agent's environment")
	}
	mu.Lock()
	if len(launches) == 0 {
		t.Fatal("no launch recorded")
	}
	for _, s := range launches {
		if strings.Contains(s, geminiKey) {
			t.Fatal("key in the agent's launch (prompt, argv, env or files)")
		}
	}
	mu.Unlock()
	code, prompt := e.agentCall(t, "task", ttsBody(tid, sid, token))
	if code != 200 || strings.Contains(prompt, geminiKey) {
		t.Fatalf("task prompt: %d", code)
	}
	scan := func(root string) {
		n := 0
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			n++
			b, _ := os.ReadFile(p)
			if strings.Contains(string(b), geminiKey) {
				t.Errorf("key in %s", p)
			}
			return nil
		})
		if n == 0 {
			t.Errorf("no files under %s", root)
		}
	}
	scan(dir) // the production folder
	// The session's terminal log is saved once it ends.
	sess, _ := e.mgr.Get(sid)
	if err := e.mgr.Kill(sid); err != nil {
		t.Fatal(err)
	}
	<-sess.Done()
	scan(e.mgr.LogDir)
}
