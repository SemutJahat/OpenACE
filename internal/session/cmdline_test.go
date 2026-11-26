package session

import (
	"strings"
	"testing"
)

// modernShim is what npm's cmd-shim writes for a global install today.
const modernShim = "@ECHO off\r\n" +
	"GOTO start\r\n" +
	":find_dp0\r\n" +
	"SET dp0=%~dp0\r\n" +
	"EXIT /b\r\n" +
	":start\r\n" +
	"SETLOCAL\r\n" +
	"CALL :find_dp0\r\n" +
	"\r\n" +
	"IF EXIST \"%dp0%\\node.exe\" (\r\n" +
	"  SET \"_prog=%dp0%\\node.exe\"\r\n" +
	") ELSE (\r\n" +
	"  SET \"_prog=node\"\r\n" +
	"  SET PATHEXT=%PATHEXT:;.JS;=;%\r\n" +
	")\r\n" +
	"\r\n" +
	"endLocal & goto #_undefined_# 2>NUL || title %COMSPEC% & \"%_prog%\"  \"%dp0%\\node_modules\\@openai\\codex\\bin\\codex.js\" %*\r\n"

// oldShim is the format of older npm releases.
const oldShim = "@IF EXIST \"%~dp0\\node.exe\" (\r\n" +
	"  \"%~dp0\\node.exe\"  \"%~dp0\\node_modules\\opencode-ai\\bin\\opencode\" %*\r\n" +
	") ELSE (\r\n" +
	"  @SETLOCAL\r\n" +
	"  @SET PATHEXT=%PATHEXT:;.JS;=;%\r\n" +
	"  node  \"%~dp0\\node_modules\\opencode-ai\\bin\\opencode\" %*\r\n" +
	")\r\n"

func TestNpmShimScriptModern(t *testing.T) {
	got, ok := npmShimScript(modernShim, `C:\Users\u\AppData\Roaming\npm`)
	want := `C:\Users\u\AppData\Roaming\npm\node_modules\@openai\codex\bin\codex.js`
	if !ok || got != want {
		t.Fatalf("npmShimScript = %q, %v; want %q, true", got, ok, want)
	}
}

func TestNpmShimScriptOld(t *testing.T) {
	got, ok := npmShimScript(oldShim, `C:\npm\`)
	want := `C:\npm\node_modules\opencode-ai\bin\opencode`
	if !ok || got != want {
		t.Fatalf("npmShimScript = %q, %v; want %q, true", got, ok, want)
	}
}

func TestNpmShimScriptOldNodeOnly(t *testing.T) {
	text := "@SETLOCAL\r\nnode  \"%~dp0\\lib/cli.js\" %*\r\n"
	got, ok := npmShimScript(text, `C:\npm`)
	if want := `C:\npm\lib\cli.js`; !ok || got != want {
		t.Fatalf("npmShimScript = %q, %v; want %q, true", got, ok, want)
	}
}

func TestNpmShimScriptRefusesOthers(t *testing.T) {
	for name, text := range map[string]string{
		"not a shim": "@echo off\r\necho hi %*\r\n",
		// cmd-shim for a #!/bin/sh script: _prog is sh, not node.
		"sh shim":            strings.ReplaceAll(strings.ReplaceAll(modernShim, `node.exe`, `sh.exe`), `"_prog=node"`, `"_prog=sh"`),
		"variable in script": "node  \"%~dp0\\%SCRIPT%\" %*\r\n",
		"no %*":              "node  \"%~dp0\\cli.js\"\r\n",
	} {
		if got, ok := npmShimScript(text, `C:\npm`); ok {
			t.Errorf("%s: npmShimScript = %q, true; want false", name, got)
		}
	}
}

func TestBatchCommandLine(t *testing.T) {
	got := batchCommandLine(`C:\npm\codex.CMD`, []string{"codex", "-c", `model="gpt 5"`, "a b"})
	want := `cmd.exe /d /e:on /v:off /s /c ""C:\npm\codex.CMD" "-c" "model=""gpt 5""" "a b""`
	if got != want {
		t.Fatalf("batchCommandLine = %s, want %s", got, want)
	}
}

func TestBatchQuoteNeutralisesCmdSyntax(t *testing.T) {
	for in, want := range map[string]string{
		"a&b|c>d<e^f":  `"a&b|c>d<e^f"`,
		"100%":         `"100%%cd:~,%"`,
		"%PATH%":       `"%%cd:~,%PATH%%cd:~,%"`,
		`say "hi" & x`: `"say ""hi"" & x"`,
		`C:\dir\`:      `"C:\dir\\"`,
		`a\"b`:         `"a\\""b"`,
		"":             `""`,
	} {
		if got := batchQuote(in); got != want {
			t.Errorf("batchQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestCheckBatchArgsRefusesNewline(t *testing.T) {
	for _, bad := range []string{"line1\nline2", "a\rb", "a\x00b"} {
		err := checkBatchArgs(`C:\x\tool.bat`, []string{"tool", "ok", bad})
		if err == nil || !strings.Contains(err.Error(), "tidak bisa menerimanya dengan aman") {
			t.Errorf("checkBatchArgs(%q) = %v, want refusal", bad, err)
		}
	}
	if err := checkBatchArgs(`C:\x\tool.bat`, []string{"tool", `a "b" & 100%`}); err != nil {
		t.Errorf("checkBatchArgs: %v, want nil", err)
	}
}

func TestIsBatch(t *testing.T) {
	for p, want := range map[string]bool{
		`C:\a\x.cmd`: true, `C:\a\x.CMD`: true, `C:\a\x.Bat`: true,
		`C:\a\x.exe`: false, `C:\a\cmd`: false,
	} {
		if got := isBatch(p); got != want {
			t.Errorf("isBatch(%q) = %v, want %v", p, got, want)
		}
	}
}
