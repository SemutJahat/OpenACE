package agent

import "strconv"

// BridgeKeyEnv names the variable that hands the bridge key to Codex. The
// key goes nowhere else: not argv, not a launch file.
const BridgeKeyEnv = "OPENACE_BRIDGE_KEY"

// BridgeArgs are the Codex arguments that point it at the embedded
// Antigravity bridge at baseURL (for example http://127.0.0.1:7878/bridge),
// tell it the model's context window, and switch off what the bridge cannot
// serve.
func BridgeArgs(baseURL string, contextWindow int) []string {
	return []string{
		"--disable", "multi_agent", "--disable", "goals",
		"-c", `web_search="disabled"`,
		"-c", "model_context_window=" + strconv.Itoa(contextWindow),
		"-c", `model_provider="openace-bridge"`,
		"-c", `model_providers.openace-bridge={name="OpenACE bridge",base_url="` + baseURL + `/v1",env_key="` + BridgeKeyEnv + `",wire_api="responses"}`,
	}
}
