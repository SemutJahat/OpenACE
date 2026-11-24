package tts

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ScriptLine is one narrated line with an optional delivery style.
type ScriptLine struct {
	Text  string `json:"text"`
	Style string `json:"style"`
}

// Script is a narration: a base style and its lines.
type Script struct {
	Style string       `json:"style"`
	Lines []ScriptLine `json:"lines"`
}

var allowedTags = map[string]bool{
	"<short pause>": true, "<long pause>": true, "<breath>": true,
	"<laugh>": true, "<chuckle>": true, "<sigh>": true, "<gasp>": true,
}

var tagRE = regexp.MustCompile(`<[^<>]*>`)

// ParseScriptJSON reads a narration.json: "style" must be present and
// there must be at least one line with text.
func ParseScriptJSON(b []byte) (Script, error) {
	var raw struct {
		Style *string `json:"style"`
		Lines []struct {
			Text  string `json:"text"`
			Style string `json:"style"`
		} `json:"lines"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return Script{}, InputError{"naskah JSON tidak valid: " + err.Error()}
	}
	if raw.Style == nil {
		return Script{}, InputError{"naskah JSON tidak punya style"}
	}
	if len(raw.Lines) == 0 {
		return Script{}, InputError{"naskah JSON tidak punya baris"}
	}
	sc := Script{Style: *raw.Style}
	for i, l := range raw.Lines {
		if strings.TrimSpace(l.Text) == "" {
			return Script{}, InputError{"baris naskah kosong: " + strconv.Itoa(i+1)}
		}
		sc.Lines = append(sc.Lines, ScriptLine{Text: l.Text, Style: l.Style})
	}
	return sc, nil
}

// ScriptFromText makes a Script with one line per non-empty line of s.
func ScriptFromText(s string) Script {
	sc := Script{}
	for _, l := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			sc.Lines = append(sc.Lines, ScriptLine{Text: t})
		}
	}
	return sc
}

// CheckTags rejects any <...> that is not an allowed expression tag.
func CheckTags(sc Script) error {
	for _, l := range sc.Lines {
		for _, t := range tagRE.FindAllString(l.Text, -1) {
			if !allowedTags[t] {
				return InputError{"tag tidak dikenal: " + t}
			}
		}
	}
	return nil
}

// SpokenText removes the allowed tags and collapses whitespace.
func SpokenText(line string) string {
	line = tagRE.ReplaceAllStringFunc(line, func(t string) string {
		if allowedTags[t] {
			return " "
		}
		return t
	})
	return strings.Join(strings.Fields(line), " ")
}

// Spoken is the spoken text of each line.
func (sc Script) Spoken() []string {
	out := make([]string, len(sc.Lines))
	for i, l := range sc.Lines {
		out[i] = SpokenText(l.Text)
	}
	return out
}

// SpokenLen counts the runes that are spoken (tags excluded).
func (sc Script) SpokenLen() int {
	n := 0
	for _, s := range sc.Spoken() {
		n += utf8.RuneCountInString(s)
	}
	return n
}

// MatchesText compares the spoken lines with the non-empty lines of txt,
// ignoring whitespace differences. It returns the first differing 1-based
// line number, or (0, true) when they match.
func MatchesText(sc Script, txt string) (int, bool) {
	var want []string
	for _, l := range strings.Split(txt, "\n") {
		if t := strings.Join(strings.Fields(l), " "); t != "" {
			want = append(want, t)
		}
	}
	got := sc.Spoken()
	for i := 0; i < len(got) || i < len(want); i++ {
		if i >= len(got) || i >= len(want) || got[i] != want[i] {
			return i + 1, false
		}
	}
	return 0, true
}
