package agent

import "strings"

// replyCommand runs like eventCommand but passes reply to the server's hook
// command to print on stdout. Outside OpenACE it prints reply itself, so the
// agent always gets JSON.
func replyCommand(event, state, reply string) string {
	hook := `"$` + EnvBin + `" hook --event ` + event
	if state != "" {
		hook += " --state " + state
	}
	q := shellQuote(reply)
	return `if [ -n "$` + EnvBin + `" ]; then ` + hook + ` --reply ` + q + `; else printf '%s' ` + q + `; fi`
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// antigravityTimeout is in seconds.
const antigravityTimeout = 5

func agyHandler(event, state, reply string) agentHook {
	return agentHook{Type: "command", Command: replyCommand(event, state, reply), Timeout: antigravityTimeout}
}

// AntigravityHooks is the JSON for .agents/hooks.json in the session folder:
// one entry named "openace". Antigravity has no waiting-for-user event, so that
// state relies on the screen fallback.
func AntigravityHooks() []byte {
	hooks := map[string]map[string]any{
		"openace": {
			"SessionStart":  []agentHook{agyHandler(EventSessionStart, "", `{}`)},
			"PreInvocation": []agentHook{agyHandler(EventPromptStart, StateWorking, `{}`)},
			"PostToolUse": []agentMatcher{{Matcher: "*", Hooks: []agentHook{
				agyHandler(EventToolAfter, StateWorking, `{}`),
			}}},
			"Stop": []agentHook{agyHandler(EventTurnDone, StateDone, `{"decision":"stop"}`)},
		},
	}
	return []byte(marshal(hooks) + "\n")
}
