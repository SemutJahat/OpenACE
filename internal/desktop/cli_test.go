package desktop

import (
	"slices"
	"testing"
)

func TestWantsCLI(t *testing.T) {
	app := "/Applications/OpenACE.app/Contents/MacOS/OpenACE"
	link := "/Users/x/.openace/run/bin/openace"
	cases := []struct {
		argv []string
		want bool
	}{
		{nil, false},
		{[]string{app}, false},
		{[]string{app, "-psn_0_12345"}, false},
		{[]string{app, "hook", "--event", "stop"}, true},
		{[]string{app, "artifact", "put", "x"}, true},
		{[]string{app, "artefact", "put", "x"}, true},
		{[]string{app, "--help"}, true},
		{[]string{app, "help"}, true},
		{[]string{app, "-psn_0_1", "version"}, true},
		{[]string{link}, true},
		{[]string{"openace"}, true},
		{[]string{link, "--help"}, true},
		{[]string{"/tmp/openace-app"}, false},
		{[]string{`C:\x\openace.exe`}, true},
		{[]string{`C:\x\openace.EXE`}, true},
		{[]string{`C:\x\OpenACE.exe`}, false},
		{[]string{"/a/openace"}, true},
	}
	for _, c := range cases {
		if got := WantsCLI(c.argv); got != c.want {
			t.Errorf("WantsCLI(%q) = %v, want %v", c.argv, got, c.want)
		}
	}
}

func TestCLIArgs(t *testing.T) {
	got := CLIArgs([]string{"openace", "-psn_0_1", "artifact", "list"})
	if want := []string{"artifact", "list"}; !slices.Equal(got, want) {
		t.Errorf("CLIArgs = %q, want %q", got, want)
	}
	if got := CLIArgs([]string{"openace"}); len(got) != 0 {
		t.Errorf("CLIArgs(bare) = %q", got)
	}
}
