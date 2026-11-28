// Adapted from enowX (MIT), core/agent/hooks.go.

package agent

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/BurntSushi/toml"
)

// Events OpenACE hooks hand the server.
const (
	EventSessionStart = "session.start"
	EventPromptStart  = "prompt.start"
	EventToolAfter    = "tool.after"
	EventWaiting      = "waiting"
	EventTurnDone     = "turn.done"
	EventSessionEnd   = "session.end"
)

// States an event can mean.
const (
	StateWorking = "working"
	StateWaiting = "waiting"
	StateDone    = "done"
)

// EnvBin names the variable holding the program the agents' hooks run, as
// "$OPENACE_BIN hook …". The server sets it in every session.
const EnvBin = "OPENACE_BIN"

// eventCommand is the shell command a hook runs to hand the server event,
// with the state it means ("" for none).
func eventCommand(event, state string) string {
	cmd := `[ -z "$` + EnvBin + `" ] || "$` + EnvBin + `" hook --event ` + event
	if state != "" {
		cmd += " --state " + state
	}
	return cmd
}

// HookArgs returns the arguments that make agent id report its state through
// its own hooks, or nil when OpenACE has none for it. They add to the user's
// configuration and replace none of it.
func HookArgs(id string) []string { return hookArgsFor(id, runtime.GOOS) }

// HooksFor reports whether OpenACE's hooks run for agent id on goos. Hook
// commands are POSIX shell, which only Claude Code runs on Windows (through
// Git Bash); the other agents run them with cmd.exe or PowerShell.
func HooksFor(id, goos string) bool {
	return goos != "windows" || id == "claude"
}

func hookArgsFor(id, goos string) []string {
	if !HooksFor(id, goos) {
		return nil
	}
	switch id {
	case "claude":
		return claudeHookArgs()
	case "codex", "gemini-bridge":
		return codexHookArgs(codexNotify())
	}
	return nil
}

// agentHook is one of an agent's hook handlers.
type agentHook struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

// agentMatcher is a group of handlers for the events matcher matches.
type agentMatcher struct {
	Matcher string      `json:"matcher,omitempty"`
	Hooks   []agentHook `json:"hooks"`
}

// waitTimeout is how long an agent waits for a hook on an event.
const waitTimeout = 300

// on is a group running event's command for what match matches.
func on(match, event, state string, timeout int) agentMatcher {
	return agentMatcher{Matcher: match, Hooks: []agentHook{{Type: "command", Command: eventCommand(event, state), Timeout: timeout}}}
}

// claudeHookArgs passes Claude Code hooks in --settings, which it merges with
// the user's settings.
func claudeHookArgs() []string {
	return []string{"--settings", marshal(map[string]any{"hooks": claudeHooks()})}
}

func claudeHooks() map[string][]agentMatcher {
	return map[string][]agentMatcher{
		"SessionStart":       {on("", EventSessionStart, "", waitTimeout)},
		"UserPromptSubmit":   {on("", EventPromptStart, StateWorking, waitTimeout)},
		"PostToolUse":        {on("", EventToolAfter, StateWorking, waitTimeout)},
		"PostToolUseFailure": {on("", EventToolAfter, StateWorking, waitTimeout)},
		"Notification":       {on("permission_prompt|elicitation_dialog", EventWaiting, StateWaiting, waitTimeout)},
		"Stop":               {on("", EventTurnDone, StateDone, waitTimeout)},
		"SessionEnd":         {on("", EventSessionEnd, "", 5)},
	}
}

// codexEvents are Codex's hook events OpenACE listens to: its name, the label
// its trust is kept under, the event and state it means, and how long it may take.
var codexEvents = []struct {
	name, label, event, state string
	timeout                   int
}{
	{"SessionStart", "session_start", EventSessionStart, "", waitTimeout},
	{"UserPromptSubmit", "user_prompt_submit", EventPromptStart, StateWorking, waitTimeout},
	{"PostToolUse", "post_tool_use", EventToolAfter, StateWorking, waitTimeout},
	{"PermissionRequest", "permission_request", EventWaiting, StateWaiting, waitTimeout},
	{"Stop", "stop", EventTurnDone, "", waitTimeout},
	{"SessionEnd", "session_end", EventSessionEnd, "", 3},
}

// codexOn builds the same definition for the command line and its trust hash.
func codexOn(event, state string, timeout int) agentMatcher {
	return on("", event, state, timeout)
}

// codexHookArgs sets Codex's hooks, and its notify, which it runs at the end
// of each turn with the turn as a last argument, to report done and then run
// the user's own notify command, if any, as Codex would have. Codex runs a
// hook only once trusted: TrustCodexHooks trusts these.
func codexHookArgs(user []string) []string {
	script := eventCommand(EventTurnDone, StateDone) + `; [ $# -lt 2 ] || exec "$@"`
	argv := append([]string{"/bin/sh", "-c", script, "openace-notify"}, user...)
	// A JSON array of strings is a TOML array too.
	args := []string{"-c", "notify=" + marshal(argv)}
	for _, e := range codexEvents {
		args = append(args, "-c", "hooks."+e.name+"="+tomlInline([]agentMatcher{codexOn(e.event, e.state, e.timeout)}))
	}
	return args
}

// codexNotify is the notify command of the user's Codex configuration.
func codexNotify() []string {
	var cfg struct {
		Notify []string `toml:"notify"`
	}
	if _, err := toml.DecodeFile(filepath.Join(codexHome(), "config.toml"), &cfg); err != nil {
		return nil
	}
	return cfg.Notify
}

// codexHome is Codex's home folder: $CODEX_HOME, else ~/.codex.
func codexHome() string {
	if home := os.Getenv("CODEX_HOME"); home != "" {
		return home
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(h, ".codex")
}

// marshal is JSON without HTML escapes, which TOML would keep literally.
func marshal(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSpace(b.String())
}
