package stt

import (
	"strings"
	"testing"
)

func TestSegmentsSplitOnPauseAndLength(t *testing.T) {
	var ws []Word
	// 13 words back to back: split 12 + 1.
	for i := 0; i < 13; i++ {
		ws = append(ws, Word{Text: "w", Start: float64(i) * 0.3, End: float64(i)*0.3 + 0.2})
	}
	segs := Segments(ws)
	if len(segs) != 2 || segs[0].Text != strings.TrimSpace(strings.Repeat("w ", 12)) || segs[1].Text != "w" {
		t.Fatalf("length split = %+v", segs)
	}
	if segs[0].Start != 0 || segs[0].End != 11*0.3+0.2 {
		t.Errorf("timing = %+v", segs[0])
	}
	// A pause over 0.8s splits; exactly 0.8s does not.
	segs = Segments([]Word{
		{Text: "a", Start: 0, End: 1}, {Text: "b", Start: 1.5, End: 2},
		{Text: "c", Start: 2.9, End: 3},
	})
	if len(segs) != 2 || segs[0].Text != "a b" || segs[1].Text != "c" || segs[1].Start != 2.9 {
		t.Errorf("pause split = %+v", segs)
	}
	if got := Segments(nil); len(got) != 0 {
		t.Errorf("nil = %+v", got)
	}
}
