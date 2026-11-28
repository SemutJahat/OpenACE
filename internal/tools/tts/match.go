package tts

import (
	"strings"
	"unicode"
)

// MatchWords lays the word timings the transcription heard onto the narration script's
// own words, so subtitles keep the script's spelling and the transcription only supplies
// the times. It returns exactly len(script) words with times that never
// decrease and never pass duration.
//
// The two sequences are aligned in order (longest common subsequence over
// normalised words). Script words with no counterpart get times from the gap
// around them: if the transcription heard unmatched words there (a spoken number written
// as digits, say) the script words share that span evenly; otherwise they
// share the space between their matched neighbours, or 0 / duration at the
// edges.
func MatchWords(script []string, heard []Word, duration float64) []Word {
	out := make([]Word, len(script))
	if len(script) == 0 {
		return out
	}
	if duration < 0 {
		duration = 0
	}

	ns := make([]string, len(script))
	for i, w := range script {
		ns[i] = normalizeWord(w)
	}
	nh := make([]string, len(heard))
	for i, w := range heard {
		nh[i] = normalizeWord(w.Text)
	}
	match := alignWords(ns, nh) // match[i] = heard index or -1

	cursor := 0.0 // end of the previous output word
	clamp := func(v float64) float64 {
		if v > duration {
			v = duration
		}
		if v < cursor {
			v = cursor
		}
		return v
	}
	place := func(i int, start, end float64) {
		s := clamp(start)
		e := clamp(end)
		if e < s {
			e = s
		}
		out[i] = Word{Text: script[i], Start: s, End: e}
		cursor = e
	}

	hp := 0 // first heard word not yet consumed
	i := 0
	for i < len(script) {
		if match[i] >= 0 {
			h := heard[match[i]]
			place(i, h.Start, h.End)
			hp = match[i] + 1
			i++
			continue
		}
		// Gap: script words i..j-1 are unmatched.
		j := i
		for j < len(script) && match[j] < 0 {
			j++
		}
		hEnd := len(heard) // heard words hp..hEnd-1 sit inside the gap
		right := duration
		if j < len(script) {
			hEnd = match[j]
			right = clamp(heard[match[j]].Start)
		}
		left := cursor
		if hEnd > hp {
			if s := heard[hp].Start; s > left {
				left = s
			}
			if e := heard[hEnd-1].End; e < right {
				right = e
			}
		}
		if left > duration {
			left = duration
		}
		if right < left {
			right = left
		}
		n := float64(j - i)
		for k := i; k < j; k++ {
			f := float64(k - i)
			place(k, left+(right-left)*f/n, left+(right-left)*(f+1)/n)
		}
		i = j
	}
	return out
}

// normalizeWord lowercases and strips everything but letters and digits.
func normalizeWord(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// wordsMatch reports whether a script word and a heard word are the same word
// for alignment: equal, or one a prefix of the other with length >= 3.
func wordsMatch(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	return len(a) >= 3 && strings.HasPrefix(b, a)
}

// alignWords pairs script and heard words in order, maximising the number of
// matches. It returns, per script word, the matched heard index or -1.
func alignWords(script, heard []string) []int {
	n, m := len(script), len(heard)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			best := dp[i+1][j]
			if dp[i][j+1] > best {
				best = dp[i][j+1]
			}
			if wordsMatch(script[i], heard[j]) && dp[i+1][j+1]+1 > best {
				best = dp[i+1][j+1] + 1
			}
			dp[i][j] = best
		}
	}
	match := make([]int, n)
	for i := range match {
		match[i] = -1
	}
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case wordsMatch(script[i], heard[j]) && dp[i][j] == dp[i+1][j+1]+1:
			match[i] = j
			i++
			j++
		case dp[i][j] == dp[i+1][j]:
			i++
		default:
			j++
		}
	}
	return match
}
