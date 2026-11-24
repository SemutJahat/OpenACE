package tts

import (
	"math"
	"testing"
)

func approx(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestMatchWords(t *testing.T) {
	tests := []struct {
		name     string
		script   []string
		heard    []Word
		duration float64
		check    func(t *testing.T, got []Word)
	}{
		{
			name:     "identical words copy times",
			script:   []string{"saya", "makan", "nasi"},
			heard:    []Word{{"saya", 0.1, 0.4}, {"makan", 0.5, 0.9}, {"nasi", 1.0, 1.5}},
			duration: 2,
			check: func(t *testing.T, got []Word) {
				want := []Word{{"saya", 0.1, 0.4}, {"makan", 0.5, 0.9}, {"nasi", 1.0, 1.5}}
				for i := range want {
					if got[i] != want[i] {
						t.Errorf("word %d = %+v, want %+v", i, got[i], want[i])
					}
				}
			},
		},
		{
			name:     "punctuation and case ignored, script spelling kept",
			script:   []string{"Halo,", "dunia!"},
			heard:    []Word{{"halo", 0.2, 0.5}, {"Dunia", 0.6, 1.0}},
			duration: 2,
			check: func(t *testing.T, got []Word) {
				if got[0] != (Word{"Halo,", 0.2, 0.5}) || got[1] != (Word{"dunia!", 0.6, 1.0}) {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name:     "spoken number shares heard span",
			script:   []string{"dua", "ribu", "dua", "puluh", "lima", "orang"},
			heard:    []Word{{"2025", 1.0, 2.0}, {"orang", 2.1, 2.5}},
			duration: 3,
			check: func(t *testing.T, got []Word) {
				for i := 0; i < 5; i++ {
					if got[i].Start < 1.0 || got[i].End > 2.0 {
						t.Errorf("word %d = %+v outside [1,2]", i, got[i])
					}
				}
				if got[5] != (Word{"orang", 2.1, 2.5}) {
					t.Errorf("orang = %+v", got[5])
				}
			},
		},
		{
			name:     "missing heard word interpolated",
			script:   []string{"a1", "kata", "b2"},
			heard:    []Word{{"a1", 0, 1}, {"b2", 2, 3}},
			duration: 4,
			check: func(t *testing.T, got []Word) {
				if got[1].Start < 1 || got[1].End > 2 || got[1].End <= got[1].Start {
					t.Errorf("kata = %+v, want inside (1,2)", got[1])
				}
			},
		},
		{
			name:     "extra heard word ignored",
			script:   []string{"saya", "nasi"},
			heard:    []Word{{"saya", 0, 1}, {"eh", 1.1, 1.3}, {"nasi", 2, 3}},
			duration: 4,
			check: func(t *testing.T, got []Word) {
				if got[0] != (Word{"saya", 0, 1}) || got[1] != (Word{"nasi", 2, 3}) {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name:     "empty heard spreads evenly",
			script:   []string{"a", "b", "c", "d"},
			heard:    nil,
			duration: 4,
			check: func(t *testing.T, got []Word) {
				for i, w := range got {
					if !approx(w.Start, float64(i)) || !approx(w.End, float64(i+1)) {
						t.Errorf("word %d = %+v", i, w)
					}
				}
			},
		},
		{
			name:     "heard end past duration clamped",
			script:   []string{"saya", "nasi"},
			heard:    []Word{{"saya", 0, 1}, {"nasi", 1.5, 5}},
			duration: 2,
			check: func(t *testing.T, got []Word) {
				if got[1].End != 2 {
					t.Errorf("end = %v, want 2", got[1].End)
				}
			},
		},
		{
			name:     "prefix match with length 3",
			script:   []string{"membeli", "buku"},
			heard:    []Word{{"mem", 0, 0.3}, {"buku", 0.4, 0.8}},
			duration: 1,
			check: func(t *testing.T, got []Word) {
				if got[0] != (Word{"membeli", 0, 0.3}) {
					t.Errorf("got %+v", got[0])
				}
			},
		},
		{
			name:     "empty script",
			script:   nil,
			heard:    []Word{{"x", 0, 1}},
			duration: 1,
			check: func(t *testing.T, got []Word) {
				if len(got) != 0 {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name:     "nothing matches, equal counts",
			script:   []string{"alpha", "beta"},
			heard:    []Word{{"gamma", 0.5, 1}, {"delta", 1, 1.5}},
			duration: 2,
			check:    func(t *testing.T, got []Word) {},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := MatchWords(tt.script, tt.heard, tt.duration)
			// property check
			if len(got) != len(tt.script) {
				t.Fatalf("len = %d, want %d", len(got), len(tt.script))
			}
			prev := 0.0
			for i, w := range got {
				if w.Text != tt.script[i] {
					t.Errorf("word %d text = %q, want %q", i, w.Text, tt.script[i])
				}
				if w.Start < prev-1e-9 || w.End < w.Start {
					t.Errorf("word %d = %+v decreases (prev end %v)", i, w, prev)
				}
				prev = w.End
			}
			if len(got) > 0 && got[len(got)-1].End > tt.duration+1e-9 {
				t.Errorf("last end %v > duration %v", got[len(got)-1].End, tt.duration)
			}
			tt.check(t, got)
		})
	}
}
