//go:build windows

package session

import (
	"bytes"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"
)

func TestWindowsCommandLineForCmdShim(t *testing.T) {
	got := commandLine(`C:\npm\codex.CMD`, []string{"codex", "-c", `model="gpt 5"`, "a b"})
	want := `cmd.exe /d /s /c ""C:\npm\codex.CMD" -c "model=\"gpt 5\"" "a b""`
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
