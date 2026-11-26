package agent

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func mustFind(id string) Preset {
	p, ok := Find(id)
	if !ok {
		panic("preset " + id)
	}
	return p
}

// fakeBin is an OPENACE_BIN that records its arguments in log.
func fakeBin(t *testing.T, log string) string {
	t.Helper()
	needsSh(t)
	bin := filepath.Join(t.TempDir(), "openace")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"$@\" >> "+log+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestEventCommand(t *testing.T) {
	if got, want := eventCommand("turn.done", "done"), `[ -z "$OPENACE_BIN" ] || "$OPENACE_BIN" hook --event turn.done --state done`; got != want {
		t.Fatalf("got %s", got)
	}
	if got, want := eventCommand("session.start", ""), `[ -z "$OPENACE_BIN" ] || "$OPENACE_BIN" hook --event session.start`; got != want {
		t.Fatalf("got %s", got)
	}
}

func TestClaudeHookArgs(t *testing.T) {
	a := HookArgs("claude")
	if len(a) != 2 || a[0] != "--settings" {
		t.Fatalf("args = %q", a)
	}
	var s struct {
		Hooks map[string][]struct {
			Matcher string
			Hooks   []struct{ Type, Command string }
		}
	}
	if err := json.Unmarshal([]byte(a[1]), &s); err != nil {
		t.Fatal(err)
	}
	if got, want := s.Hooks["Stop"][0].Hooks[0].Command, `[ -z "$OPENACE_BIN" ] || "$OPENACE_BIN" hook --event turn.done --state done`; got != want {
		t.Fatalf("Stop = %s", got)
	}
	want := map[string]string{
		"SessionStart":       "--event session.start",
		"UserPromptSubmit":   "--event prompt.start --state working",
		"PostToolUse":        "--event tool.after --state working",
		"PostToolUseFailure": "--event tool.after --state working",
		"Notification":       "--event waiting --state waiting",
		"Stop":               "--event turn.done --state done",
		"SessionEnd":         "--event session.end",
	}
	if len(s.Hooks) != len(want) {
		t.Fatalf("got %d events, want %d", len(s.Hooks), len(want))
	}
	for ev, suffix := range want {
		g := s.Hooks[ev]
		if len(g) != 1 || !strings.HasSuffix(g[0].Hooks[0].Command, "hook "+suffix) {
			t.Errorf("%s: %+v", ev, g)
		}
	}
	if s.Hooks["Notification"][0].Matcher != "permission_prompt|elicitation_dialog" {
		t.Fatalf("matcher = %q", s.Hooks["Notification"][0].Matcher)
	}
}

func TestClaudeHooksReportEachState(t *testing.T) {
	needsSh(t)
	var s struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string }
		}
	}
	if err := json.Unmarshal([]byte(HookArgs("claude")[1]), &s); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "log")
	bin := fakeBin(t, log)
	for _, ev := range []string{"UserPromptSubmit", "Notification", "Stop"} {
		cmd := exec.Command("sh", "-c", s.Hooks[ev][0].Hooks[0].Command)
		cmd.Env = append(os.Environ(), "OPENACE_BIN="+bin)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s", ev, err, out)
		}
	}
	got, _ := os.ReadFile(log)
	if want := "hook --event prompt.start --state working\nhook --event waiting --state waiting\nhook --event turn.done --state done\n"; string(got) != want {
		t.Fatalf("ran %q", got)
	}
}

func TestCodexNotifyReportsDoneAndRunsTheUsersOwn(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	user := []string{"sh", "-c", `echo "user $1 $2" >> ` + log, "x", "turn-ended"}
	args := codexHookArgs(user)
	if len(args) != 2+2*len(codexEvents) || args[0] != "-c" {
		t.Fatalf("args = %q", args)
	}
	for i := 2; i < len(args); i += 2 {
		var hooks map[string]any
		if _, err := toml.Decode(args[i+1], &hooks); err != nil {
			t.Fatalf("%s: %v", args[i+1], err)
		}
	}
	var cfg struct {
		Notify []string `toml:"notify"`
	}
	if _, err := toml.Decode(args[1], &cfg); err != nil {
		t.Fatalf("%s: %v", args[1], err)
	}
	needsSh(t) // the rest runs the notify command through sh
	cmd := exec.Command(cfg.Notify[0], append(cfg.Notify[1:], `{"type":"agent-turn-complete"}`)...)
	cmd.Env = append(os.Environ(), EnvBin+"="+fakeBin(t, log))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	got, _ := os.ReadFile(log)
	if want := "hook --event turn.done --state done\nuser turn-ended {\"type\":\"agent-turn-complete\"}\n"; string(got) != want {
		t.Fatalf("ran:\n%s\nwant:\n%s", got, want)
	}
	cfg.Notify = nil
	if _, err := toml.Decode(codexHookArgs(nil)[1], &cfg); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(cfg.Notify[0], append(cfg.Notify[1:], "{}")...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestCodexHookCommandsUseOnlyHookCLIFlags(t *testing.T) {
	args := codexHookArgs(nil)
	for i := 2; i < len(args); i += 2 {
		var cfg struct {
			Hooks map[string][]agentMatcher `toml:"hooks"`
		}
		if _, err := toml.Decode(args[i+1], &cfg); err != nil {
			t.Fatal(err)
		}
		for _, groups := range cfg.Hooks {
			if len(groups) != 1 || len(groups[0].Hooks) != 1 || strings.Contains(groups[0].Hooks[0].Command, "--agent") {
				t.Fatalf("unexpected --agent flag or shape: %s", args[i+1])
			}
		}
	}
}

func TestCodexHookTrust(t *testing.T) {
	h := agentHook{Type: "command", Command: "true", Timeout: 10}
	if got, want := codexHookHash("user_prompt_submit", h), "sha256:8d92cb18f47b2766730ec51ce987dd790a3e6ee9b3237b1aba8b3e00c9885990"; got != want {
		t.Fatalf("hash %s, want %s", got, want)
	}
	home := t.TempDir()
	user := "model = \"gpt\"\n\n[hooks.state.\"/x/hooks.json:stop:0:0\"]\nenabled = false\n"
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(user), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := TrustCodexHooks(home); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(filepath.Join(home, "config.toml"))
	var cfg struct {
		Model string
		Hooks struct {
			State map[string]struct {
				Enabled     *bool  `toml:"enabled"`
				TrustedHash string `toml:"trusted_hash"`
			}
		}
	}
	if _, err := toml.Decode(string(data), &cfg); err != nil {
		t.Fatalf("%v:\n%s", err, data)
	}
	if cfg.Model != "gpt" || cfg.Hooks.State["/x/hooks.json:stop:0:0"].Enabled == nil || len(cfg.Hooks.State) != 1+len(codexEvents) {
		t.Fatalf("config:\n%s", data)
	}
	e := codexEvents[2]
	g := codexOn(e.event, e.state, e.timeout)
	if got := cfg.Hooks.State[codexFlagsSource+":"+e.label+":0:0"].TrustedHash; got != codexHookHash(e.label, g.Hooks[0]) {
		t.Fatalf("%s trusted as %q", e.label, got)
	}
}

func TestAntigravityHooks(t *testing.T) {
	var cfg map[string]map[string]json.RawMessage
	if err := json.Unmarshal(AntigravityHooks(), &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg) != 1 {
		t.Fatalf("entries: %v", cfg)
	}
	type handler struct {
		Type, Command string
		Timeout       int
	}
	flat := func(ev string) []handler {
		var hs []handler
		if err := json.Unmarshal(cfg["openace"][ev], &hs); err != nil {
			t.Fatalf("%s: %v", ev, err)
		}
		return hs
	}
	stop := flat("Stop")
	if !strings.Contains(stop[0].Command, `hook --event turn.done --state done --reply '{"decision":"stop"}'`) || stop[0].Timeout != 5 || stop[0].Type != "command" {
		t.Fatalf("Stop = %+v", stop[0])
	}
	if c := flat("SessionStart")[0].Command; !strings.Contains(c, "hook --event session.start --reply '{}'") {
		t.Fatalf("SessionStart = %s", c)
	}
	if c := flat("PreInvocation")[0].Command; !strings.Contains(c, "hook --event prompt.start --state working --reply '{}'") {
		t.Fatalf("PreInvocation = %s", c)
	}
	var post []struct {
		Matcher string
		Hooks   []handler
	}
	if err := json.Unmarshal(cfg["openace"]["PostToolUse"], &post); err != nil {
		t.Fatal(err)
	}
	if post[0].Matcher != "*" || !strings.Contains(post[0].Hooks[0].Command, "hook --event tool.after --state working --reply '{}'") || post[0].Hooks[0].Timeout != 5 {
		t.Fatalf("PostToolUse = %+v", post)
	}
}

func TestReplyCommandOutsideOpenACE(t *testing.T) {
	needsSh(t)
	cmd := exec.Command("sh", "-c", replyCommand("turn.done", "done", `{"decision":"stop"}`))
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"decision":"stop"}` {
		t.Fatalf("stdout = %q", out)
	}
}

func TestReplyCommandInsideOpenACE(t *testing.T) {
	needsSh(t)
	log := filepath.Join(t.TempDir(), "log")
	cmd := exec.Command("sh", "-c", replyCommand("turn.done", "done", `{}`))
	cmd.Env = append(os.Environ(), "OPENACE_BIN="+fakeBin(t, log))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	got, _ := os.ReadFile(log)
	if string(got) != "hook --event turn.done --state done --reply {}\n" {
		t.Fatalf("ran %q", got)
	}
}

func TestBuildLaunchAddsHooks(t *testing.T) {
	l := buildLaunchFor(mustFind("antigravity"), "", "", "", nil, "darwin")
	if l.Files[".agents/hooks.json"] == nil {
		t.Fatal("no antigravity hooks file")
	}
	l = buildLaunchFor(mustFind("claude"), "opus", "", "halo", nil, "darwin")
	hook := hookArgsFor("claude", "darwin")
	want := append(append([]string{"claude", "--dangerously-skip-permissions"}, hook...), "--model", "opus", "halo")
	if !reflect.DeepEqual(l.Argv, want) {
		t.Fatalf("argv = %q", l.Argv)
	}
	if len(l.Files) != 0 {
		t.Fatalf("files = %v", l.Files)
	}
}

func TestNoHooksForOpencode(t *testing.T) {
	if HookArgs("opencode") != nil {
		t.Fatal("opencode has hooks")
	}
	if BuildLaunch(mustFind("opencode"), "", "", "", nil).Files != nil {
		t.Fatal("opencode has files")
	}
}

func TestNoHooksOnWindowsExceptClaude(t *testing.T) {
	if hookArgsFor("codex", "windows") != nil {
		t.Error("codex has hooks on windows")
	}
	if hookArgsFor("claude", "windows") == nil {
		t.Error("claude lacks hooks on windows")
	}
	if hookArgsFor("codex", "darwin") == nil {
		t.Error("codex lacks hooks on darwin")
	}
	if !HooksFor("antigravity", "darwin") || HooksFor("antigravity", "windows") {
		t.Error("HooksFor antigravity")
	}
}

func TestInstallFor(t *testing.T) {
	c := mustFind("claude")
	if got := c.InstallFor("windows"); got != "irm https://claude.ai/install.ps1 | iex" {
		t.Errorf("windows: %q", got)
	}
	if got := c.InstallFor("darwin"); !strings.HasPrefix(got, "curl ") {
		t.Errorf("darwin: %q", got)
	}
	if got := mustFind("antigravity").InstallFor("windows"); got != "" {
		t.Errorf("antigravity windows: %q", got)
	}
}
