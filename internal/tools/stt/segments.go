package stt

import "strings"

// Segment grouping rules: at most maxWords words, and a new segment when
// the gap between two words is longer than maxGap seconds.
const (
	maxWords = 12
	maxGap   = 0.8
)

// Segment is a run of words shown together, in seconds.
type Segment struct {
	Start, End float64
	Text       string
}

// Segments groups words into segments of at most 12 words, cut wherever
// the pause between two words is longer than 0.8 seconds.
func Segments(words []Word) []Segment {
	var segs []Segment
	var cur []Word
	flush := func() {
		if len(cur) == 0 {
			return
		}
		texts := make([]string, len(cur))
		for i, w := range cur {
			texts[i] = w.Text
		}
		segs = append(segs, Segment{Start: cur[0].Start, End: cur[len(cur)-1].End, Text: strings.Join(texts, " ")})
		cur = nil
	}
	for _, w := range words {
		if n := len(cur); n > 0 && (n >= maxWords || w.Start-cur[n-1].End > maxGap) {
			flush()
		}
		cur = append(cur, w)
	}
	flush()
	return segs
}
