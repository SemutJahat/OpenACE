package app

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestHookCommand(t *testing.T) {
	t.Setenv("OPENACE_SESSION", "")
	t.Setenv("OPENACE_TOKEN", "")
	t.Setenv("OPENACE_SOCKET", "")
	var out, errOut bytes.Buffer
	if code := Run([]string{"hook", "--agent=x", "--event", "turn.done", "--reply", `{"decision":"stop"}`}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if out.String() != `{"decision":"stop"}` || errOut.Len() != 0 {
		t.Fatalf("stdout %q stderr %q", out.String(), errOut.String())
	}
}

func TestServeRejectsNonLoopbackAddr(t *testing.T) {
	for _, a := range []string{"0.0.0.0:7878", "192.168.1.5:7878", "example.com:80", ":7878", "7878"} {
		var out, errOut bytes.Buffer
		code := Run([]string{"serve", "--addr", a}, &out, &errOut)
		if code == 0 || errOut.Len() == 0 {
			t.Errorf("addr %q: exit %d, stderr %q; want non-zero and a message", a, code, errOut.String())
		}
	}
}

func TestCheckLoopbackAddr(t *testing.T) {
	for _, a := range []string{"127.0.0.1:7878", "[::1]:9000", "localhost:1", "LOCALHOST:5"} {
		if err := checkLoopbackAddr(a); err != nil {
			t.Errorf("%q: %v", a, err)
		}
	}
}

func TestServeOnChosenPort(t *testing.T) {
	// Short path: unix socket paths are limited to about 104 bytes on macOS.
	home, err := os.MkdirTemp("", "oa")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv("OPENACE_HOME", home)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	ctx, cancel := context.WithCancel(context.Background())
	var errOut bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, addr, &errOut) }()

	var resp *http.Response
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err = http.Get("http://" + addr + "/api/agents")
		if err == nil {
			break
		}
		select {
		case e := <-done:
			t.Fatalf("serve ended early: %v; stderr %q", e, errOut.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("server not up: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/api/agents status %d", resp.StatusCode)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not stop")
	}
}

func TestUsageListsAgentCommands(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Run(nil, &out, &errOut); code != 2 {
		t.Fatalf("exit %d", code)
	}
	for _, c := range []string{"report", "ask", "artifact", "task", "skill", "tts", "image", "asset", "render", "fetch", "transcribe", "export", "say", "director"} {
		if !strings.Contains(errOut.String(), c) {
			t.Errorf("usage lacks %q: %s", c, errOut.String())
		}
	}
}

func TestAgentCommandsDispatch(t *testing.T) {
	for _, c := range []string{"report", "ask", "artifact", "task", "skill", "tts", "image", "asset", "render", "fetch", "transcribe", "export", "say", "director"} {
		t.Setenv("OPENACE_TASK", "")
		t.Setenv("OPENACE_DIRECTOR", "p1")
		var out, errOut bytes.Buffer
		args := []string{c, "x"}
		switch c {
		case "report":
			args = []string{c, "--outcome", "done"}
		case "artifact":
			args = []string{c, "list"}
		case "task":
			args = []string{c, "show"}
		case "skill":
			args = []string{c, "show", "x"}
		case "tts":
			args = []string{c, "voices"}
		case "image":
			args = []string{c, "engines"}
		case "asset":
			args = []string{c, "list"}
		case "render":
			args = []string{c, "video"}
		case "fetch":
			args = []string{c, "https://example.com/v"}
		case "transcribe":
			args = []string{c, "source/x.mp4"}
		case "export":
			args = []string{c, "pack", "--platform", "youtube-shorts"}
		case "director":
			args = []string{c, "status"}
		}
		want := "not an OpenACE task session"
		if c == "say" || c == "director" {
			want = "not an OpenACE Director session"
		}
		if code := Run(args, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), want) {
			t.Errorf("%s: exit %d stderr %q", c, code, errOut.String())
		}
	}
}

// A server that shuts down after a newer one replaced its socket must leave
// the newer socket alone: agents of the new server reach it there.
func TestListenSocketLeavesReplacedSocket(t *testing.T) {
	sock := filepath.Join(shortTempDir(t), "s.sock")
	oldLn, removeOld, err := listenSocket(sock)
	if err != nil {
		t.Fatal(err)
	}
	newLn, removeNew, err := listenSocket(sock)
	if err != nil {
		t.Fatal(err)
	}
	oldLn.Close()
	removeOld()
	if _, err := os.Lstat(sock); err != nil {
		t.Fatalf("old server removed the new socket: %v", err)
	}
	if fi, _ := os.Lstat(sock); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode %v", fi.Mode().Perm())
	}
	newLn.Close()
	removeNew()
	if _, err := os.Lstat(sock); !os.IsNotExist(err) {
		t.Fatalf("own socket left behind: %v", err)
	}
}

// shortTempDir is a temp dir with a path short enough for a Unix socket.
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "oa")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func TestMainDispatchesMasterCommands(t *testing.T) {
	for _, args := range [][]string{{"frames", "source/v.mp4"}, {"copywriting", "list"}, {"visual", "list"}} {
		t.Setenv("OPENACE_TASK", "")
		var out, errOut bytes.Buffer
		code := Run(args, &out, &errOut)
		if code != 1 || !strings.Contains(errOut.String(), "not an OpenACE task session") || strings.Contains(errOut.String(), "unknown") {
			t.Errorf("%v: exit %d stderr %q", args, code, errOut.String())
		}
	}
}
