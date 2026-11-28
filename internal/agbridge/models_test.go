package agbridge

import "testing"

func TestWireModelMapping(t *testing.T) {
	for in, want := range map[string]string{
		"gemini-4-neon":       "gemini-4-neon-high",
		"gemini-4-carbon":     "gemini-4-carbon-medium",
		"gemini-4-argon":      "gemini-4-argon-medium",
		"gemini-4-hydrogen":   "gemini-4-hydrogen-medium",
		"gemini-3.6-flash":    "gemini-3.6-flash-low",
		"gemini-3.7-flash":    "gemini-3.7-flash-low",
		"gemini-3.8-flash":    "gemini-3.8-flash-low",
		"claude-opus-5-5":     "claude-opus-5-5-high",
		"claude-sonnet-5-5":   "claude-sonnet-5-5-high",
		"gpt-oss-120b":        "gpt-oss-120b-medium",
		"claude-opus-4-6":     "claude-opus-4-6-thinking",
		"gemini-3.1-pro":      "gemini-pro-agent",
		"gemini-3.1-pro-high": "gemini-pro-agent",
		"gemini-4-neon-low":   "gemini-4-neon-low",
		"gemini-2.5-flash":    "gemini-2.5-flash",
	} {
		if got := wireModel(in); got != want {
			t.Errorf("wireModel(%q)=%q want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"gemini-4-neon-high":       "gemini-4-neon",
		"gemini-pro-agent":         "gemini-3.1-pro",
		"claude-opus-4-6-thinking": "claude-opus-4-6",
		"gemini-3.8-flash-tiered":  "gemini-3.8-flash",
		"gpt-oss-120b-medium":      "gpt-oss-120b",
		"gemini-2.5-flash-lite":    "gemini-2.5-flash-lite",
		"claude-sonnet-4-6":        "claude-sonnet-4-6",
	} {
		if got := logicalModel(in); got != want {
			t.Errorf("logicalModel(%q)=%q want %q", in, got, want)
		}
	}
}

func TestModelFamily(t *testing.T) {
	for _, id := range []string{"gemini-4-neon", "gemini_x", "tab_flash_lite_preview"} {
		if modelFamily(id) != familyGemini {
			t.Errorf("%s not gemini", id)
		}
	}
	for _, id := range []string{"claude-opus-4-6", "gpt-oss-120b"} {
		if modelFamily(id) != familyClaude {
			t.Errorf("%s not claude pool", id)
		}
	}
	if !isClaude("claude-sonnet-4-6") || isClaude("gpt-oss-120b") {
		t.Error("isClaude")
	}
	for id, want := range map[string]bool{"gemini-3-flash": true, "gemini-2.5-flash": false, "gemini-4-neon": true, "gemini-3.1-pro": true, "claude-opus-4-6": false} {
		if geminiThreePlus(id) != want {
			t.Errorf("geminiThreePlus(%q)", id)
		}
	}
	if !imageOnly("gemini-3.1-flash-image") || imageOnly("gemini-3-flash") {
		t.Error("imageOnly")
	}
}

func TestThinkingBudget(t *testing.T) {
	for id, want := range map[string]int{
		"gemini-4-neon-low": 1000, "gemini-4-neon-medium": 4000, "gemini-4-neon-high": 10000,
		"gemini-4-carbon": 10000, "gemini-3.1-pro": 10001, "gpt-oss-120b": 0,
		"claude-opus-4-6": 10000, "gemini-2.5-flash": 0,
	} {
		if got := thinkingBudget(id); got != want {
			t.Errorf("thinkingBudget(%q)=%d want %d", id, got, want)
		}
	}
}

func TestOutputCap(t *testing.T) {
	for id, want := range map[string]int{
		"claude-sonnet-4-6": 64000, "gemini-4-neon-high": 262144, "gpt-oss-120b-medium": 32768,
		"claude-opus-4-6-thinking": 64000, "claude-opus-5-5-low": 128000, "gemini-4-argon-high": 65536,
		"gemini-4-hydrogen-sonar": 65536, "gemini-3.8-flash-low": 65536, "gemini-2.5-flash": 65535,
		"tab_flash_lite_preview": 4096, "nope": 0,
	} {
		if got := outputCap(id); got != want {
			t.Errorf("outputCap(%q)=%d want %d", id, got, want)
		}
	}
	if modelEnum("claude-opus-4-6-thinking") != "MODEL_PLACEHOLDER_M26" ||
		modelEnum("claude-sonnet-5-5-medium") != "MODEL_PLACEHOLDER_M404" ||
		modelEnum("gemini-4-neon-high") != "" {
		t.Error("modelEnum")
	}
}
