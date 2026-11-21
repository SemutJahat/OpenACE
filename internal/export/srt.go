package export

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

// ErrBadAlignment marks an unusable alignment.json.
var ErrBadAlignment = errors.New("alignment tidak sah")

const (
	srtMaxRunes = 42
	srtMaxDurMs = 3000
	srtMaxGapMs = 600
)

type alignWord struct {
	Text  string  `json:"text"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// SRT builds subtitles from alignment.json ({"words":[{text,start,end}]}).
func SRT(alignmentJSON []byte) ([]byte, error) {
	var a struct {
		Words []alignWord `json:"words"`
	}
	if err := json.Unmarshal(alignmentJSON, &a); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadAlignment, err)
	}
	var words []alignWord
	for i, w := range a.Words {
		if math.IsNaN(w.Start) || math.IsNaN(w.End) || w.Start < 0 || w.End < 0 || w.End < w.Start {
			return nil, fmt.Errorf("%w: kata %d", ErrBadAlignment, i+1)
		}
		w.Text = strings.TrimSpace(w.Text)
		if w.Text != "" {
			words = append(words, w)
		}
	}
	var out strings.Builder
	n := 0
	flush := func(text string, start, end float64) {
		n++
		if n > 1 {
			out.WriteByte('\n')
		}
		fmt.Fprintf(&out, "%d\n%s --> %s\n%s\n", n, srtTime(start), srtTime(end), text)
	}
	var cue string
	var start, end float64
	for i, w := range words {
		if i == 0 {
			cue, start, end = w.Text, w.Start, w.End
			continue
		}
		if utf8.RuneCountInString(cue)+1+utf8.RuneCountInString(w.Text) > srtMaxRunes ||
			ms(w.End)-ms(start) > srtMaxDurMs || ms(w.Start)-ms(end) > srtMaxGapMs {
			flush(cue, start, end)
			cue, start, end = w.Text, w.Start, w.End
			continue
		}
		cue += " " + w.Text
		end = w.End
	}
	if len(words) > 0 {
		flush(cue, start, end)
	}
	return []byte(out.String()), nil
}

// ms converts seconds to whole milliseconds so limits compare exactly.
func ms(s float64) int64 { return int64(math.Round(s * 1000)) }

func srtTime(s float64) string {
	ms := ms(s)
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}
