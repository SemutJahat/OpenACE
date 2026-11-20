package main

import (
	"bytes"
	"testing"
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
