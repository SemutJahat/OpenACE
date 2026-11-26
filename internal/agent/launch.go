package agent

import (
	"runtime"
	"strings"
)

// Launch is a ready-to-run agent command. Files holds paths relative to the
// session folder, filled in by the hooks code.
type Launch struct {
	Argv  []string
	Env   []string
	Files map[string][]byte
}

// BuildLaunch assembles argv: command, args, skip-permissions, hook args, model, effort,
// extra, then the prompt. Empty values and flags a preset lacks are skipped.
func BuildLaunch(p Preset, model, effort, prompt string, extra []string) Launch {
	return buildLaunchFor(p, model, effort, prompt, extra, runtime.GOOS)
}

func buildLaunchFor(p Preset, model, effort, prompt string, extra []string, goos string) Launch {
	argv := []string{p.Command}
	argv = append(argv, p.Args...)
	argv = append(argv, p.SkipPermissions...)
	argv = append(argv, hookArgsFor(p.ID, goos)...)
	if model != "" {
		argv = append(argv, fill(p.ModelFlag, model)...)
	}
	if effort != "" {
		argv = append(argv, fill(p.EffortFlag, effort)...)
	}
	argv = append(argv, extra...)
	if prompt != "" {
		argv = append(argv, p.PromptFlag...)
		argv = append(argv, prompt)
	}
	l := Launch{Argv: argv}
	if p.ID == "claude" {
		// `openace image` may take 10 minutes and `openace tts` 2; Claude
		// Code's Bash default (2 min) would cut them off.
		l.Env = append(l.Env, ClaudeBashTimeoutEnv...)
	}
	if p.ID == "antigravity" && HooksFor(p.ID, goos) {
		l.Files = map[string][]byte{".agents/hooks.json": AntigravityHooks()}
	}
	return l
}

// ClaudeBashTimeoutEnv raises Claude Code's Bash command timeouts (default
// 17 minutes, at most 20) so long OpenACE tools finish inside one command:
// the agent CLI waits up to 16 minutes for a render (900 s plus queue time).
// A command cut short would make the agent run the render again.
var ClaudeBashTimeoutEnv = []string{"BASH_DEFAULT_TIMEOUT_MS=1020000", "BASH_MAX_TIMEOUT_MS=1200000"}

func fill(flag []string, v string) []string {
	out := make([]string, len(flag))
	for i, f := range flag {
		out[i] = strings.ReplaceAll(f, "%s", v)
	}
	return out
}
