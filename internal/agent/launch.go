package agent

import "strings"

// Launch is a ready-to-run agent command. Files holds paths relative to the
// session folder, filled in by the hooks code.
type Launch struct {
	Argv  []string
	Env   []string
	Files map[string][]byte
}

// BuildLaunch assembles argv: command, args, skip-permissions, model, effort,
// extra, then the prompt. Empty values and flags a preset lacks are skipped.
func BuildLaunch(p Preset, model, effort, prompt string, extra []string) Launch {
	argv := []string{p.Command}
	argv = append(argv, p.Args...)
	argv = append(argv, p.SkipPermissions...)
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
	return Launch{Argv: argv}
}

func fill(flag []string, v string) []string {
	out := make([]string, len(flag))
	for i, f := range flag {
		out[i] = strings.ReplaceAll(f, "%s", v)
	}
	return out
}
