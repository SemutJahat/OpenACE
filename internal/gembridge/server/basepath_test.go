package server

import (
	"net/http/httptest"
	"openace/internal/gembridge/gemini"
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
	cmd := mediaDownloadCommand(base+"/v1/media/abc.png", "abc.png", base)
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
		if cmd := mediaDownloadCommand(bad, "abc.png", "http://127.0.0.1:7878/bridge"); cmd != "" {
			t.Errorf("%s: %q", bad, cmd)
		}
	}
}

// TestMediaDownloadCommandBridgeKeyReference: through a base path the command
// authenticates with the env var reference (never a key value); without one it
// is upstream's command.
func TestMediaDownloadCommandBridgeKeyReference(t *testing.T) {
	cmd := mediaDownloadCommand("http://127.0.0.1:7878/bridge/v1/media/abc.png", "abc.png", "http://127.0.0.1:7878/bridge")
	want := `curl -q -fsS --globoff --proto '=http,https' --no-clobber -H "Authorization: Bearer $OPENACE_BRIDGE_KEY" -o 'abc.png' -- 'http://127.0.0.1:7878/bridge/v1/media/abc.png'`
	if cmd != want {
		t.Fatalf("with base path: %q; want %q", cmd, want)
	}
	plain := mediaDownloadCommand("http://127.0.0.1:7878/v1/media/abc.png", "abc.png", "http://127.0.0.1:7878")
	if strings.Contains(plain, "Authorization") || strings.Contains(plain, "OPENACE_BRIDGE_KEY") {
		t.Fatalf("without base path: %q", plain)
	}
}

// TestMediaDownloadCommandForeignURLGetsNoKey: the key reference is added only
// for a URL that starts with this request's own base URL, never for a foreign
// host that merely has a path before /v1/media/.
func TestMediaDownloadCommandForeignURLGetsNoKey(t *testing.T) {
	own := "http://127.0.0.1:7878/bridge"
	for _, foreign := range []string{
		"https://other.host/x/v1/media/a.png",
		"http://127.0.0.1:7878/bridgeX/v1/media/a.png",
		"http://127.0.0.1:9999/bridge/v1/media/a.png",
	} {
		cmd := mediaDownloadCommand(foreign, "a.png", own)
		if strings.Contains(cmd, "Authorization") || strings.Contains(cmd, "OPENACE_BRIDGE_KEY") {
			t.Errorf("%s: %q", foreign, cmd)
		}
	}
}

// TestRewriteFrameMediaProxiesForeignMediaPath: a Google-supplied URL that
// merely contains /v1/media/ is proxied; the bridge's own URL is left alone.
func TestRewriteFrameMediaProxiesForeignMediaPath(t *testing.T) {
	s := &Server{}
	r := httptest.NewRequest("POST", "/v1/images/generations", nil)
	r.Host = "127.0.0.1:7878"
	ctx := withRequestBaseURL(WithBasePath(r.Context(), "/bridge"), r, 0)
	own := "http://127.0.0.1:7878/bridge/v1/media/own.png"
	foreign := "https://other.host/x/v1/media/a.png"
	f := &gemini.Frame{GeneratedImages: []gemini.GeneratedImage{{URL: foreign}, {URL: own}}}
	s.rewriteFrameMedia(ctx, "acct", f)
	if f.GeneratedImages[0].URL == foreign || !strings.HasPrefix(f.GeneratedImages[0].URL, "http://127.0.0.1:7878/bridge/v1/media/") {
		t.Fatalf("foreign url not proxied: %q", f.GeneratedImages[0].URL)
	}
	if f.GeneratedImages[1].URL != own {
		t.Fatalf("own url changed: %q", f.GeneratedImages[1].URL)
	}
}
