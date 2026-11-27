//go:build windows

package session

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWindowsCommandLineForCmdShim(t *testing.T) {
	got := commandLine(`C:\npm\codex.CMD`, []string{"codex", "-c", `model="gpt 5"`, "a b"})
	want := `cmd.exe /d /e:on /v:off /s /c ""C:\npm\codex.CMD" "-c" "model=""gpt 5""" "a b""`
	if got != want {
		t.Fatalf("commandLine = %s, want %s", got, want)
	}
}

func TestWindowsCommandLineForExe(t *testing.T) {
	got := commandLine(`C:\Program Files\x\agent.exe`, []string{"agent", "-p", "a b", `q"t`})
	want := `"C:\Program Files\x\agent.exe" -p "a b" q\"t`
	if got != want {
		t.Fatalf("commandLine = %s, want %s", got, want)
	}
}

func TestWindowsDedupEnvLastWinsAnyCase(t *testing.T) {
	got := dedupEnv([]string{"=C:=C:\\a", "TERM=x", "A=1", "term=y", "=C:=C:\\b", "B=2"})
	want := []string{"A=1", "term=y", "=C:=C:\\b", "B=2"}
	if !slices.Equal(got, want) {
		t.Fatalf("dedupEnv = %q, want %q", got, want)
	}
}

func TestResolveNpmShim(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, data string) string {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	shim := write("codex.cmd", modernShim)
	if _, _, ok := resolveNpmShim(shim); ok {
		t.Fatal("resolved a shim whose script does not exist")
	}
	script := write(`node_modules\@openai\codex\bin\codex.js`, "")
	node := write("node.exe", "")
	gotNode, gotScript, ok := resolveNpmShim(shim)
	if !ok || gotNode != node || gotScript != script {
		t.Fatalf("resolveNpmShim = %q, %q, %v; want %q, %q, true", gotNode, gotScript, ok, node, script)
	}
	if _, _, ok := resolveNpmShim(write("other.cmd", "@echo off\r\necho %*\r\n")); ok {
		t.Fatal("resolved a .cmd that is not an npm shim")
	}
}

func TestStartTermRefusesNewlineForBatch(t *testing.T) {
	bat := filepath.Join(t.TempDir(), "tool.bat")
	if err := os.WriteFile(bat, []byte("@echo %*\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := startTerm(bat, []string{"tool", "baris 1\nbaris 2"}, os.Environ(), t.TempDir(), 80, 24)
	if err == nil || !strings.Contains(err.Error(), "contains a newline") {
		t.Fatalf("startTerm = %v, want a newline refusal", err)
	}
}

// TestConPTYEcho runs the console as a session does: Wait on its own
// goroutine, Read until an error. The output must reach the end (the final
// frame is not lost) within a second of the exit, with no Close.
func TestConPTYEcho(t *testing.T) {
	cmd, err := exec.LookPath("cmd.exe")
	if err != nil {
		t.Fatal(err)
	}
	tm, err := startTerm(cmd, []string{"cmd.exe", "/c", "echo hello"}, os.Environ(), t.TempDir(), 80, 24)
	if err != nil {
		t.Fatalf("startTerm: %v", err)
	}
	defer tm.Close()
	waited := make(chan int, 1)
	go func() { waited <- tm.Wait() }()
	read := make(chan []byte, 1)
	go func() {
		var out []byte
		buf := make([]byte, 4096)
		for {
			n, err := tm.Read(buf)
			out = append(out, buf[:n]...)
			if err != nil {
				read <- out
				return
			}
		}
	}()
	select {
	case code := <-waited:
		if code != 0 {
			t.Fatalf("Wait() = %d, want 0", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("process not exited in 5s")
	}
	select {
	case out := <-read:
		if !bytes.Contains(out, []byte("hello")) {
			t.Fatalf("output %q lacks hello", out)
		}
	case <-time.After(time.Second):
		t.Fatal("Read did not end within 1s of the exit")
	}
}

func TestWindowsEnvironmentBlockHidesValue(t *testing.T) {
	_, err := environmentBlock([]string{"OPENACE_TOKEN=rahasia\x00x"})
	if err == nil || !strings.Contains(err.Error(), "OPENACE_TOKEN") || strings.Contains(err.Error(), "rahasia") {
		t.Fatalf("environmentBlock error = %v, want the name only", err)
	}
}
