package desktop

import (
	"net"
	"strconv"
	"testing"
)

// heldPort returns a loopback port another listener holds until the test ends.
func heldPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln.Addr().(*net.TCPAddr).Port
}

// freePort returns a loopback port that was free a moment ago.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return p
}

func TestChooseListenerUsesPreferred(t *testing.T) {
	want := freePort(t)
	ln, port, err := ChooseListener(want)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if port != want {
		t.Fatalf("port = %d, want %d", port, want)
	}
	if ln.Addr().String() != "127.0.0.1:"+strconv.Itoa(want) {
		t.Fatalf("listens on %s", ln.Addr())
	}
}

func TestChooseListenerFallsBack(t *testing.T) {
	taken := heldPort(t)
	ln, port, err := ChooseListener(taken)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if port == taken || port == 0 {
		t.Fatalf("port = %d, want another free port than %d", port, taken)
	}
	if got := ln.Addr().(*net.TCPAddr).Port; got != port {
		t.Fatalf("listener port %d, returned %d", got, port)
	}
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatalf("dial fallback port: %v", err)
	}
	c.Close()
}
