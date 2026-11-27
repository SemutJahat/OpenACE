package masterdata

import "strings"

// ShotPatternHeading is the style text section a reference breakdown writes.
const ShotPatternHeading = "## Shot pattern"

// HasShotPattern reports whether style text has a "## Shot pattern" heading
// line (any letter case, surrounding spaces ignored) outside fenced code.
func HasShotPattern(style string) bool {
	fenced := false
	for _, line := range strings.Split(style, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") {
			fenced = !fenced
			continue
		}
		if !fenced && strings.EqualFold(t, ShotPatternHeading) {
			return true
		}
	}
	return false
}
