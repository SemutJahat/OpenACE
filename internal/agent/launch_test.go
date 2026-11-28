package agent

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestBuildLaunch(t *testing.T) {
	tests := []struct {
		id, model, effort, prompt string
		extra                     []string
		want                      []string
	}{
		{"claude", "opus", "high", "halo", nil, []string{"claude", "--dangerously-skip-permissions", "--model", "opus", "--effort", "high", "halo"}},
		{"codex", "gpt-x", "high", "halo", nil, []string{"codex", "--dangerously-bypass-approvals-and-sandbox", "-c", `model="gpt-x"`, "-c", `model_reasoning_effort="high"`, "halo"}},
		{"antigravity", "gemini-4-neon", "high", "halo", nil, []string{"agy", "--dangerously-skip-permissions", "--model", "gemini-4-neon", "--effort", "high", "-i", "halo"}},
		{"opencode", "x/y", "high", "", []string{"--debug"}, []string{"opencode", "--auto", "--model", "x/y", "--debug"}},
	}
	for _, tc := range tests {
		p, ok := Find(tc.id)
		if !ok {
			t.Fatalf("preset %s not found", tc.id)
		}
		got := BuildLaunch(p, tc.model, tc.effort, tc.prompt, tc.extra).Argv
		// Hook args sit right after the skip-permissions flags.
		want := tc.want
		if hook := HookArgs(tc.id); len(hook) > 0 {
			n := 1 + len(p.Args) + len(p.SkipPermissions)
			want = append(append(append([]string{}, tc.want[:n]...), hook...), tc.want[n:]...)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %q want %q", tc.id, got, want)
		}
	}
}

func TestClaudeLaunchRaisesBashTimeout(t *testing.T) {
	for _, id := range []string{"claude", "codex", "antigravity", "gemini-bridge", "opencode"} {
		p, _ := Find(id)
		env := BuildLaunch(p, "", "", "halo", nil).Env
		want := id == "claude"
		got := slices.Contains(env, "BASH_DEFAULT_TIMEOUT_MS=1020000") && slices.Contains(env, "BASH_MAX_TIMEOUT_MS=1200000")
		if got != want {
			t.Errorf("%s: env %q", id, env)
		}
	}
}

func TestPresetOrder(t *testing.T) {
	var ids []string
	for _, p := range Presets {
		ids = append(ids, p.ID)
	}
	if !reflect.DeepEqual(ids, []string{"claude", "codex", "antigravity", "gemini-bridge", "opencode"}) {
		t.Fatalf("got %v", ids)
	}
	if _, ok := Find("nope"); ok {
		t.Fatal("Find(nope) should be false")
	}
}

func TestDetectMissing(t *testing.T) {
	_, _, err := Detect(Preset{Command: "openace-no-such-cli"})
	if err == nil || !strings.Contains(err.Error(), "not found in PATH") {
		t.Fatalf("got %v", err)
	}
}

func TestBuildLaunchWindowsHasNoAntigravityHooks(t *testing.T) {
	if l := buildLaunchFor(mustFind("antigravity"), "", "", "", nil, "windows"); l.Files != nil {
		t.Errorf("Files = %v", l.Files)
	}
	if l := buildLaunchFor(mustFind("antigravity"), "", "", "", nil, "darwin"); l.Files == nil {
		t.Error("darwin lacks hooks.json")
	}
}
