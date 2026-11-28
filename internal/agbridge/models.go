package agbridge

import (
	"strconv"
	"strings"
)

type family int

const (
	familyGemini family = iota
	familyClaude        // Claude and GPT share one quota pool
)

// defaultTier maps a logical id to the tier its wire id carries when the
// caller named none.
var defaultTier = map[string]string{
	"claude-opus-5-5":   "high",
	"claude-sonnet-5-5": "high",
	"gemini-3.6-flash":  "low",
	"gemini-3.7-flash":  "low",
	"gemini-3.8-flash":  "low",
	"gemini-4-argon":    "medium",
	"gemini-4-carbon":   "medium",
	"gemini-4-hydrogen": "medium",
	"gemini-4-neon":     "high",
	"gpt-oss-120b":      "medium",
}

// tierSuffixes are stripped to get the logical id (only low/medium/high
// carry thinking budgets).
var tierSuffixes = []string{"-extra-low", "-low", "-medium", "-high", "-tiered"}

// wireModel turns a logical model id into the id Cloud Code expects.
func wireModel(logical string) string {
	switch logical {
	case "claude-opus-4-6":
		return "claude-opus-4-6-thinking"
	case "gemini-3.1-pro", "gemini-3.1-pro-high":
		return "gemini-pro-agent"
	}
	if t, ok := defaultTier[logical]; ok {
		return logical + "-" + t
	}
	return logical
}

// logicalModel is the display id for a wire id (inverse of wireModel).
func logicalModel(wire string) string {
	switch wire {
	case "claude-opus-4-6-thinking":
		return "claude-opus-4-6"
	case "gemini-pro-agent":
		return "gemini-3.1-pro"
	}
	for _, s := range tierSuffixes {
		if v, ok := strings.CutSuffix(wire, s); ok {
			return v
		}
	}
	return wire
}

func modelFamily(id string) family {
	if strings.HasPrefix(id, "claude-") || strings.HasPrefix(id, "gpt-") {
		return familyClaude
	}
	return familyGemini
}

func isClaude(id string) bool { return strings.HasPrefix(id, "claude-") }

// geminiThreePlus reports a gemini id whose major version is 3 or higher.
func geminiThreePlus(id string) bool {
	v, ok := strings.CutPrefix(id, "gemini-")
	if !ok {
		return false
	}
	n := 0
	for n < len(v) && v[n] >= '0' && v[n] <= '9' {
		n++
	}
	major, err := strconv.Atoi(v[:n])
	return err == nil && major >= 3
}

func imageOnly(id string) bool { return strings.Contains(id, "-image") }

// thinkingBudget is computed from the logical id; 0 means no thinkingConfig.
func thinkingBudget(logical string) int {
	if !isClaude(logical) && !geminiThreePlus(logical) {
		return 0
	}
	switch {
	case strings.HasSuffix(logical, "-low"):
		return 1000
	case strings.HasSuffix(logical, "-medium"):
		return 4000
	case strings.HasSuffix(logical, "-high"):
		return 10000
	case strings.Contains(logical, "3.1-pro"):
		return 10001
	}
	return 10000
}

// outputCap is the forced maxOutputTokens of a wire id; 0 means unknown.
func outputCap(wire string) int {
	switch wire {
	case "claude-opus-4-6-thinking", "claude-sonnet-4-6":
		return 64000
	case "gemini-2.5-flash", "gemini-2.5-flash-thinking", "gemini-2.5-flash-lite", "gemini-2.5-pro",
		"gemini-3.1-flash-lite", "gemini-3.5-flash-lite":
		return 65535
	case "gemini-3-flash", "gemini-3.1-flash-image", "gemini-4-hydrogen-sonar":
		return 65536
	case "tab_flash_lite_preview", "tab_jump_flash_lite_preview":
		return 4096
	}
	switch {
	case strings.HasPrefix(wire, "claude-opus-5-5-"), strings.HasPrefix(wire, "claude-sonnet-5-5-"):
		return 128000
	case strings.HasPrefix(wire, "gemini-3.8-flash-"), strings.HasPrefix(wire, "gemini-4-argon-"):
		return 65536
	case strings.HasPrefix(wire, "gemini-4-carbon-"), strings.HasPrefix(wire, "gemini-4-hydrogen-"),
		strings.HasPrefix(wire, "gemini-4-neon-"):
		return 262144
	case wire == "gpt-oss-120b-medium":
		return 32768
	}
	return 0
}

var modelEnums = map[string]string{
	"claude-opus-4-6-thinking":    "MODEL_PLACEHOLDER_M26",
	"claude-sonnet-4-6":           "MODEL_PLACEHOLDER_M35",
	"claude-opus-5-5-low":         "MODEL_PLACEHOLDER_M400",
	"claude-opus-5-5-medium":      "MODEL_PLACEHOLDER_M401",
	"claude-opus-5-5-high":        "MODEL_PLACEHOLDER_M402",
	"claude-sonnet-5-5-low":       "MODEL_PLACEHOLDER_M403",
	"claude-sonnet-5-5-medium":    "MODEL_PLACEHOLDER_M404",
	"claude-sonnet-5-5-high":      "MODEL_PLACEHOLDER_M405",
	"gemini-2.5-flash":            "MODEL_GOOGLE_GEMINI_2_5_FLASH",
	"gemini-2.5-flash-thinking":   "MODEL_GOOGLE_GEMINI_2_5_FLASH_THINKING",
	"gemini-2.5-flash-lite":       "MODEL_GOOGLE_GEMINI_2_5_FLASH_LITE",
	"gemini-2.5-pro":              "MODEL_GOOGLE_GEMINI_2_5_PRO",
	"gemini-3-flash":              "MODEL_PLACEHOLDER_M18",
	"gemini-3.1-flash-lite":       "MODEL_PLACEHOLDER_M50",
	"gemini-3.1-flash-image":      "MODEL_PLACEHOLDER_M21",
	"gemini-3.5-flash-lite":       "MODEL_PLACEHOLDER_M198",
	"gemini-3.8-flash-low":        "MODEL_PLACEHOLDER_M320",
	"gemini-3.8-flash-medium":     "MODEL_PLACEHOLDER_M319",
	"gemini-3.8-flash-high":       "MODEL_PLACEHOLDER_M318",
	"gemini-3.8-flash-tiered":     "MODEL_PLACEHOLDER_M322",
	"gpt-oss-120b-medium":         "MODEL_OPENAI_GPT_OSS_120B_MEDIUM",
	"tab_flash_lite_preview":      "MODEL_PLACEHOLDER_M19",
	"tab_jump_flash_lite_preview": "MODEL_PLACEHOLDER_M28",
}

// modelEnum is the labels.model_enum value of a wire id ("" when none).
func modelEnum(wire string) string { return modelEnums[wire] }
