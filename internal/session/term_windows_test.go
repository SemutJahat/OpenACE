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
	want := `cmd.exe /d /s /c ""C:\npm\codex.CMD" "-c" "model=""gpt 5""" "a b""`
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
	if err == nil || !strings.Contains(err.Error(), "berisi baris baru") {
		t.Fatalf("startTerm = %v, want a newline refusal", err)
	}
}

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
	found := make(chan struct{})
	go func() {
		var out []byte
		buf := make([]byte, 4096)
		for {
			n, err := tm.Read(buf)
			out = append(out, buf[:n]...)
			if bytes.Contains(out, []byte("hello")) {
				close(found)
				// Keep draining so the console never blocks on its output.
				for err == nil {
					_, err = tm.Read(buf)
				}
				return
			}
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-found:
	case <-time.After(5 * time.Second):
		t.Fatal(`"hello" not read in 5s`)
	}
	if code := tm.Wait(); code != 0 {
		t.Fatalf("Wait() = %d, want 0", code)
	}
}
