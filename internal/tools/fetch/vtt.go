package fetch

import (
	"bufio"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Segment is one piece of a transcript, in seconds.
type Segment struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

// PickCaption chooses the one caption track to download. Keys that are
// not plain [A-Za-z0-9_-] names are skipped; ok is false when there is
// none.
//
// With an explicit lang (the agent's --lang) the order is: subtitles in
// lang (key lang or lang-*), automatic captions in lang (lang-orig first),
// subtitles in en, automatic captions in en.
//
// Without one, the video's own language wins, so a foreign video is not
// read through a machine translation: subtitles in m.Language, then any
// <spoken>-orig automatic track (the one in m.Language first), then
// subtitles and automatic captions in fallback (the production's
// language), then in en.
func PickCaption(m Meta, lang, fallback string) (key string, auto bool, ok bool) {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if lang != "" {
		return pickIn(m, lang, "en")
	}
	if src := strings.ToLower(strings.TrimSpace(m.Language)); src != "" {
		if k := matchLang(m.Subtitles, src, false); k != "" {
			return k, false, true
		}
		if base, _, cut := strings.Cut(src, "-"); cut {
			if k := matchLang(m.Subtitles, base, false); k != "" {
				return k, false, true
			}
		}
	}
	if k := origTrack(m.AutoCaptions, m.Language); k != "" {
		return k, true, true
	}
	return pickIn(m, strings.ToLower(strings.TrimSpace(fallback)), "en")
}

// pickIn looks for subtitles then automatic captions in each language in
// turn, skipping empty ones.
func pickIn(m Meta, langs ...string) (key string, auto bool, ok bool) {
	for _, l := range langs {
		if l == "" {
			continue
		}
		if k := matchLang(m.Subtitles, l, false); k != "" {
			return k, false, true
		}
		if k := matchLang(m.AutoCaptions, l, true); k != "" {
			return k, true, true
		}
	}
	return "", false, false
}

// origTrack returns an automatic track in the spoken language (key
// <lang>-orig): the one for language (or its base) if there is one, else
// the first in sorted order.
func origTrack(tracks map[string]bool, language string) string {
	language = strings.ToLower(strings.TrimSpace(language))
	base, _, _ := strings.Cut(language, "-")
	var origs []string
	for k, has := range tracks {
		lk := strings.ToLower(k)
		if !has || !validCaptionKey(k) || !strings.HasSuffix(lk, "-orig") {
			continue
		}
		if l := strings.TrimSuffix(lk, "-orig"); language != "" && (l == language || l == base) {
			return k
		}
		origs = append(origs, k)
	}
	if len(origs) == 0 {
		return ""
	}
	sort.Strings(origs)
	return origs[0]
}

// matchLang returns the key in tracks for lang: <lang>-orig first when
// preferOrig, then lang itself, then the first lang-* in sorted order.
func matchLang(tracks map[string]bool, lang string, preferOrig bool) string {
	var exact, orig string
	var prefixed []string
	for k, has := range tracks {
		if !has || !validCaptionKey(k) {
			continue
		}
		lk := strings.ToLower(k)
		switch {
		case lk == lang:
			exact = k
		case lk == lang+"-orig":
			orig = k
			prefixed = append(prefixed, k)
		case strings.HasPrefix(lk, lang+"-"):
			prefixed = append(prefixed, k)
		}
	}
	if preferOrig && orig != "" {
		return orig
	}
	if exact != "" {
		return exact
	}
	if len(prefixed) > 0 {
		sort.Strings(prefixed)
		return prefixed[0]
	}
	return ""
}

var (
	vttTag   = regexp.MustCompile(`<[^>]*>`)
	vttSpace = regexp.MustCompile(`\s+`)
)

// ParseVTT reads WebVTT captions into segments. Tags (<c>, <v …>, inline
// timestamps and the like) are dropped and entities decoded. A line that
// was already in the previous cue is not written again, which turns
// YouTube's rolling auto-captions into plain segments. Empty cues are
// dropped.
func ParseVTT(r io.Reader) ([]Segment, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	var (
		segs   []Segment
		block  []string
		prev   []string    // cleaned lines of the previous cue
		orphan *[2]float64 // timing of a cue with no text lines
		first  = true
	)
	flush := func() {
		defer func() { block = block[:0] }()
		if first {
			// The header block ("WEBVTT", Kind:, Language:) is no cue.
			first = false
			if len(block) > 0 && strings.HasPrefix(block[0], "WEBVTT") {
				return
			}
		}
		i := 0
		for i < len(block) && !strings.Contains(block[i], "-->") {
			i++
		}
		var start, end float64
		var text []string
		switch {
		case i == len(block) && orphan != nil && !strings.HasPrefix(block[0], "NOTE"):
			// Text cut off from its timing line by a blank line: a
			// whitespace-only line, like YouTube's " ", that was stripped.
			start, end, text = orphan[0], orphan[1], block
			orphan = nil
		case i >= len(block) || i > 1:
			orphan = nil
			return // NOTE, STYLE, REGION, or no timing line
		default:
			var ok bool
			start, end, ok = parseTiming(block[i])
			orphan = nil
			if !ok {
				return
			}
			text = block[i+1:]
			if len(text) == 0 {
				orphan = &[2]float64{start, end}
				return
			}
		}
		var lines, fresh []string
		for _, l := range text {
			c := cleanCueLine(l)
			if c == "" {
				continue
			}
			lines = append(lines, c)
			if !slices.Contains(prev, c) {
				fresh = append(fresh, c)
			}
		}
		prev = lines
		if len(fresh) == 0 {
			return
		}
		segs = append(segs, Segment{Start: start, End: max(start, end), Text: strings.Join(fresh, " ")})
	}
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if first && len(block) == 0 {
			line = strings.TrimPrefix(line, "\ufeff")
		}
		// Only a truly empty line ends a block: YouTube writes " " lines
		// inside cues, which clean to nothing.
		if line == "" {
			if len(block) > 0 {
				flush()
			}
			continue
		}
		block = append(block, line)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(block) > 0 {
		flush()
	}
	return segs, nil
}

// cleanCueLine drops tags, decodes entities and collapses spaces.
func cleanCueLine(l string) string {
	l = vttTag.ReplaceAllString(l, "")
	l = html.UnescapeString(l)
	return strings.TrimSpace(vttSpace.ReplaceAllString(l, " "))
}

// parseTiming reads "start --> end [settings]".
func parseTiming(l string) (start, end float64, ok bool) {
	a, b, found := strings.Cut(l, "-->")
	if !found {
		return 0, 0, false
	}
	bf := strings.Fields(b)
	if len(bf) == 0 {
		return 0, 0, false
	}
	start, ok1 := parseTimestamp(strings.TrimSpace(a))
	end, ok2 := parseTimestamp(bf[0])
	return start, end, ok1 && ok2
}

// parseTimestamp reads [hh:]mm:ss.ttt (a comma also works) as seconds.
func parseTimestamp(s string) (float64, bool) {
	s = strings.ReplaceAll(s, ",", ".")
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	var total float64
	for _, p := range parts {
		v, err := strconv.ParseFloat(p, 64)
		if err != nil || v < 0 {
			return 0, false
		}
		total = total*60 + v
	}
	return total, true
}

// transcript is the shape of transcript.json.
type transcript struct {
	Source   string    `json:"source"`
	Language string    `json:"language"`
	Segments []Segment `json:"segments"`
}

// WriteTranscript writes transcript.json and transcript.txt ("[m:ss] text"
// per segment) into dir. source is captions, auto-captions or stt.
func WriteTranscript(dir string, source, lang string, segs []Segment) error {
	if segs == nil {
		segs = []Segment{}
	}
	b, err := json.MarshalIndent(transcript{Source: source, Language: lang, Segments: segs}, "", "  ")
	if err != nil {
		return err
	}
	var txt strings.Builder
	for _, s := range segs {
		sec := int(max(0, s.Start))
		fmt.Fprintf(&txt, "[%d:%02d] %s\n", sec/60, sec%60, s.Text)
	}
	if err := os.WriteFile(filepath.Join(dir, "transcript.json"), append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "transcript.txt"), []byte(txt.String()), 0o644)
}
