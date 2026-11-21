package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestHookCommand(t *testing.T) {
	t.Setenv("OPENACE_SESSION", "")
	t.Setenv("OPENACE_TOKEN", "")
	t.Setenv("OPENACE_SOCKET", "")
	var out, errOut bytes.Buffer
	if code := run([]string{"hook", "--agent=x", "--event", "turn.done", "--reply", `{"decision":"stop"}`}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if out.String() != `{"decision":"stop"}` || errOut.Len() != 0 {
		t.Fatalf("stdout %q stderr %q", out.String(), errOut.String())
	}
}

func TestServeRejectsNonLoopbackAddr(t *testing.T) {
	for _, a := range []string{"0.0.0.0:7878", "192.168.1.5:7878", "example.com:80", ":7878", "7878"} {
		var out, errOut bytes.Buffer
		code := run([]string{"serve", "--addr", a}, &out, &errOut)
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
	go func() { done <- serve(ctx, addr, &errOut) }()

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
