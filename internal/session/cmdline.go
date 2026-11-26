package session

// Command lines for Windows batch files. They are plain functions, built on
// every OS so their tests run everywhere; only term_windows.go uses them.

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	// The line of a current npm cmd-shim that runs the script with node:
	//   "%_prog%"  "%dp0%\node_modules\pkg\bin\cli.js" %*
	shimModernRun = regexp.MustCompile(`(?i)"%_prog%"[ \t]+"%dp0%\\([^"%\r\n]+)"[ \t]+%\*`)
	// ...where _prog is node: SET "_prog=%dp0%\node.exe" or SET "_prog=node".
	shimModernNode = regexp.MustCompile(`(?i)SET[ \t]+"_prog=(?:%dp0%\\node\.exe|node)"`)
	// The line of an older cmd-shim:
	//   "%~dp0\node.exe"  "%~dp0\node_modules\pkg\bin\cli.js" %*
	//   node  "%~dp0\node_modules\pkg\bin\cli.js" %*
	shimOldRun = regexp.MustCompile(`(?im)(?:"%~dp0\\node\.exe"|(?:^|[\s&(@])node)[ \t]+"%~dp0\\([^"%\r\n]+)"[ \t]+%\*`)
)

// npmShimScript returns the script that the npm cmd-shim text, found in the
// folder dir, runs with node (dir\<script>), and false when text is not
// such a shim.
func npmShimScript(text, dir string) (string, bool) {
	var rel string
	if m := shimModernRun.FindStringSubmatch(text); m != nil && shimModernNode.MatchString(text) {
		rel = m[1]
	} else if m := shimOldRun.FindStringSubmatch(text); m != nil {
		rel = m[1]
	} else {
		return "", false
	}
	return strings.TrimRight(dir, `\/`) + `\` + strings.ReplaceAll(rel, "/", `\`), true
}

// isBatch reports whether path is a batch file, which only cmd.exe runs.
func isBatch(path string) bool {
	i := strings.LastIndexAny(path, `.\/`)
	if i < 0 || path[i] != '.' {
		return false
	}
	ext := path[i:]
	return strings.EqualFold(ext, ".cmd") || strings.EqualFold(ext, ".bat")
}

// checkBatchArgs refuses arguments that cmd.exe cannot pass on to a batch
// file as they are: a line break ends the command, and NUL ends the string.
func checkBatchArgs(path string, argv []string) error {
	for _, a := range argv[min(1, len(argv)):] {
		if strings.ContainsAny(a, "\r\n\x00") {
			return fmt.Errorf("argumen untuk %s berisi baris baru atau karakter NUL; program .cmd/.bat tidak bisa menerimanya dengan aman", path)
		}
	}
	return nil
}

// batchCommandLine is the command line that runs the batch file path with
// argv[1:] through cmd.exe: /d skips AutoRun, /e:on turns command
// extensions on (batchQuote's %cd:~,% needs them) and /v:off turns delayed
// !var! expansion off, whatever the registry says, /s takes the outer
// quotes off the rest of the line, and every part is quoted by batchQuote,
// so cmd.exe reads none of it as its own syntax. checkBatchArgs must accept argv.
func batchCommandLine(path string, argv []string) string {
	var b strings.Builder
	b.WriteString(`cmd.exe /d /e:on /v:off /s /c "` + batchQuote(path))
	for _, a := range argv[min(1, len(argv)):] {
		b.WriteString(" " + batchQuote(a))
	}
	b.WriteString(`"`)
	return b.String()
}

// batchQuote quotes s for a batch file's command line, as Rust's standard
// library does: inside quotes, cmd.exe takes & | < > ^ literally; an inner
// quote is doubled, which keeps cmd.exe inside the quotes and which the C
// runtime reads as one quote; backslashes before a quote are doubled for the
// C runtime; and each % is followed by %cd:~,% (an empty substring of %cd%),
// so cmd.exe expands no variable and the % stays.
func batchQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	backslashes := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\':
			backslashes++
			b.WriteByte(c)
			continue
		case '"':
			b.WriteString(strings.Repeat(`\`, backslashes) + `""`)
		case '%':
			b.WriteString(`%%cd:~,%`)
		default:
			b.WriteByte(c)
		}
		backslashes = 0
	}
	b.WriteString(strings.Repeat(`\`, backslashes) + `"`)
	return b.String()
}
