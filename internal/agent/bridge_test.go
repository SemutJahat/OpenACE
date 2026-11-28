package agent

import (
	"reflect"
	"runtime"
	"testing"
)

func TestBridgeArgs(t *testing.T) {
	got := BridgeArgs("http://127.0.0.1:7878/bridge", 250000)
	want := []string{
		"--disable", "multi_agent", "--disable", "goals",
		"-c", `web_search="disabled"`,
		"-c", "model_context_window=250000",
		"-c", `model_provider="openace-bridge"`,
		"-c", `model_providers.openace-bridge={name="OpenACE bridge",base_url="http://127.0.0.1:7878/bridge/v1",env_key="OPENACE_BRIDGE_KEY",wire_api="responses"}`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	if got := BridgeArgs("http://x/bridge", 1000000); got[7] != "model_context_window=1000000" {
		t.Fatalf("got %q", got)
	}
	if BridgeKeyEnv != "OPENACE_BRIDGE_KEY" {
		t.Fatal(BridgeKeyEnv)
	}
}

func TestGeminiBridgeHooksLikeCodex(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no hooks on Windows")
	}
	cx, _ := Find("codex")
	gb, ok := Find("gemini-bridge")
	if !ok {
		t.Fatal("no gemini-bridge preset")
	}
	if gb.Command != "codex" || len(gb.EffortFlag) != 0 || gb.Name != "Antigravity (bridge)" {
		t.Fatalf("preset: %+v", gb)
	}
	hooks := hookArgsFor("codex", "darwin")
	if len(hooks) == 0 || !reflect.DeepEqual(hookArgsFor("gemini-bridge", "darwin"), hooks) {
		t.Fatal("hook args differ")
	}
	if HooksFor("gemini-bridge", "windows") {
		t.Fatal("hooks on Windows")
	}
	got := buildLaunchFor(gb, "m", "high", "halo", nil, "darwin").Argv
	want := buildLaunchFor(cx, "m", "", "halo", nil, "darwin").Argv
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}
