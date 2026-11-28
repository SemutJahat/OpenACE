package server

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// TestMediaURLWithBasePath: a request marked with WithBasePath gets media URLs
// under that path, and gsb's media URL checks still accept them.
func TestMediaURLWithBasePath(t *testing.T) {
	s := &Server{}
	r := httptest.NewRequest("POST", "/v1/images/generations", nil)
	r.Host = "127.0.0.1:7878"
	ctx := withRequestBaseURL(WithBasePath(r.Context(), "/bridge"), r, 0)
	base := s.requestBaseURL(ctx)
	if base != "http://127.0.0.1:7878/bridge" {
		t.Fatalf("base %q", base)
	}
	if got := s.requestBaseURL(withRequestBaseURL(r.Context(), r, 0)); got != "http://127.0.0.1:7878" {
		t.Fatalf("unmarked base %q", got)
	}
	cmd := mediaDownloadCommand(base+"/v1/media/abc.png", "abc.png")
	if !strings.Contains(cmd, "'http://127.0.0.1:7878/bridge/v1/media/abc.png'") {
		t.Fatalf("download command %q", cmd)
	}
	for _, bad := range []string{
		"http://127.0.0.1:7878/../v1/media/abc.png",
		"http://127.0.0.1:7878/a/./v1/media/abc.png",
		"http://127.0.0.1:7878//v1/media/abc.png",
		"http://127.0.0.1:7878/bridge/v1/media/a/b.png",
		"http://127.0.0.1:7878/bridge/v1/other/abc.png",
	} {
		if cmd := mediaDownloadCommand(bad, "abc.png"); cmd != "" {
			t.Errorf("%s: %q", bad, cmd)
		}
	}
}

// TestMediaDownloadCommandBridgeKeyReference: through a base path the command
// authenticates with the env var reference (never a key value); without one it
// is upstream's command.
func TestMediaDownloadCommandBridgeKeyReference(t *testing.T) {
	cmd := mediaDownloadCommand("http://127.0.0.1:7878/bridge/v1/media/abc.png", "abc.png")
	want := `curl -q -fsS --globoff --proto '=http,https' --no-clobber -H "Authorization: Bearer $OPENACE_BRIDGE_KEY" -o 'abc.png' -- 'http://127.0.0.1:7878/bridge/v1/media/abc.png'`
	if cmd != want {
		t.Fatalf("with base path: %q; want %q", cmd, want)
	}
	plain := mediaDownloadCommand("http://127.0.0.1:7878/v1/media/abc.png", "abc.png")
	if strings.Contains(plain, "Authorization") || strings.Contains(plain, "OPENACE_BRIDGE_KEY") {
		t.Fatalf("without base path: %q", plain)
	}
}
