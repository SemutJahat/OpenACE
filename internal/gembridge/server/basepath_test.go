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
