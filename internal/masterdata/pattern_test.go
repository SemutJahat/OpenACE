package masterdata

import "testing"

func TestHasShotPattern(t *testing.T) {
	for in, want := range map[string]bool{
		"# Style\n## Shot pattern\n| # |":       true,
		"## shot pattern  \nrows":               true,
		"```\n## Shot pattern\n```\n":           false,
		"### Shot pattern\n":                    false,
		"## Shot patterns\n":                    false,
		"text ## Shot pattern\n":                false,
		"```md\nx\n```\n\n## Shot Pattern\nrow": true,
		"":                                      false,
	} {
		if got := HasShotPattern(in); got != want {
			t.Errorf("%q: %v", in, got)
		}
	}
}
