// Adapted from enowX (MIT), core/agent/presets.go.
package agent

// Preset describes how to launch one CLI agent. ModelFlag and EffortFlag
// use %s as the placeholder for the value.
type Preset struct {
	ID, Name, Command string
	Args              []string
	PromptFlag        []string
	SkipPermissions   []string
	ModelFlag         []string
	EffortFlag        []string
	SignIn            []string
	// ModelList prints the model ids; ModelHints is a fixed list for agents without one.
	ModelList, ModelHints []string
	Install, Homepage     string
	// InstallWindows is the install command on Windows; empty when the UI
	// should show only the homepage.
	InstallWindows string
}

// InstallFor returns the install command for goos.
func (p Preset) InstallFor(goos string) string {
	if goos == "windows" {
		return p.InstallWindows
	}
	return p.Install
}

// Presets are the built-in agents, in display order.
var Presets = []Preset{
	{
		ID: "claude", Name: "Claude Code", Command: "claude",
		SkipPermissions: []string{"--dangerously-skip-permissions"},
		ModelFlag:       []string{"--model", "%s"},
		EffortFlag:      []string{"--effort", "%s"},
		SignIn:          []string{"claude", "auth", "login"},
		ModelHints:      []string{"fable", "opus", "sonnet", "haiku"},
		Install:         "curl -fsSL https://claude.ai/install.sh | bash",
		InstallWindows:  "irm https://claude.ai/install.ps1 | iex",
		Homepage:        "https://code.claude.com/docs",
	},
	{
		ID: "codex", Name: "Codex", Command: "codex",
		SkipPermissions: []string{"--dangerously-bypass-approvals-and-sandbox"},
		ModelFlag:       []string{"-c", `model="%s"`},
		EffortFlag:      []string{"-c", `model_reasoning_effort="%s"`},
		SignIn:          []string{"codex", "login", "--device-auth"},
		Install:         "curl -fsSL https://chatgpt.com/codex/install.sh | sh",
		InstallWindows:  "npm install -g @openai/codex",
		Homepage:        "https://github.com/openai/codex",
	},
	{
		ID: "antigravity", Name: "Antigravity CLI", Command: "agy",
		PromptFlag:      []string{"-i"},
		SkipPermissions: []string{"--dangerously-skip-permissions"},
		ModelFlag:       []string{"--model", "%s"},
		EffortFlag:      []string{"--effort", "%s"},
		// No login command: it opens the browser on first run.
		SignIn:    []string{"agy"},
		ModelList: []string{"agy", "models"},
		Install:   "curl -fsSL https://antigravity.google/cli/install.sh | bash",
		Homepage:  "https://antigravity.google/docs/cli/",
	},
	{
		// Codex pointed at the embedded Antigravity bridge: its own login is
		// not used, and the bridge has no reasoning-effort setting. The id
		// stays gemini-bridge, which stored profiles and engines use.
		ID: "gemini-bridge", Name: "Antigravity (bridge)", Command: "codex",
		SkipPermissions: []string{"--dangerously-bypass-approvals-and-sandbox"},
		ModelFlag:       []string{"-c", `model="%s"`},
		Install:         "curl -fsSL https://chatgpt.com/codex/install.sh | sh",
		InstallWindows:  "npm install -g @openai/codex",
		Homepage:        "https://github.com/openai/codex",
	},
	{
		ID: "opencode", Name: "OpenCode", Command: "opencode",
		PromptFlag:      []string{"--prompt"},
		SkipPermissions: []string{"--auto"},
		ModelFlag:       []string{"--model", "%s"},
		SignIn:          []string{"opencode", "auth", "login"},
		ModelList:       []string{"opencode", "models"},
		Install:         "curl -fsSL https://opencode.ai/install | bash",
		InstallWindows:  "npm install -g opencode-ai",
		Homepage:        "https://opencode.ai/docs/cli/",
	},
}

// Find returns the preset with the given ID.
func Find(id string) (Preset, bool) {
	for _, p := range Presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}
