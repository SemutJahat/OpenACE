package gembridge

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"openace/internal/gembridge/cookies"
	"openace/internal/gembridge/gemini"
	"openace/internal/gembridge/server"
)

// mediaClient is a fakeClient whose generation returns one image, which it
// can also download.
type mediaClient struct {
	*fakeClient
	png []byte
}

func (c *mediaClient) StreamGenerateLive(ctx context.Context, promptText string, opts gemini.StreamOptions, onFrame func(update *gemini.LineParseResult) error) (*gemini.StreamResponse, error) {
	err := onFrame(&gemini.LineParseResult{Frames: []gemini.Frame{{
		Done:            true,
		GeneratedImages: []gemini.GeneratedImage{{URL: "https://lh3.googleusercontent.com/fake-image=s1024", Title: "cat"}},
	}}})
	if err != nil {
		return nil, err
	}
	return &gemini.StreamResponse{Status: http.StatusOK}, nil
}

func (c *mediaClient) DownloadMedia(ctx context.Context, rawURL, fallbackURL string) ([]byte, string, error) {
	return c.png, "image/png", nil
}

// TestHandlerMediaURLHasBridgePrefix: a media URL made for a request that came
// through Handler points back at the bridge (/bridge/v1/media/...), and that
// URL serves the image with the key and only with it.
func TestHandlerMediaURLHasBridgePrefix(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n-fake-png-bytes")
	f := &fakeUpstream{users: map[string]*fakeUser{
		"alice": {email: "alice@example.com", models: []string{"gemini-4-neon"}},
	}}
	t.Cleanup(func() { cookies.SetSealer(nil) })
	b, err := Start(context.Background(), Options{
		Home:   filepath.Join(t.TempDir(), "gemini-bridge"),
		Sealer: newTestSealer(t),
		upstream: func(a *server.AccountState) server.UpstreamClient {
			return &mediaClient{fakeClient: f.factory(a).(*fakeClient), png: png}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	mustImport(t, b, hdr("alice", "s1"))

	do := func(method, target, body, auth string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Host = "127.0.0.1:7878"
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		b.Handler().ServeHTTP(rec, req)
		return rec
	}
	key := "Bearer " + b.Key()
	rec := do(http.MethodPost, "/bridge/v1/images/generations", `{"prompt":"a cat","response_format":"url"}`, key)
	var ans struct {
		Data []struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &ans) != nil || len(ans.Data) == 0 {
		t.Fatalf("generate: %d %s", rec.Code, rec.Body)
	}
	raw := ans.Data[0].URL
	if !strings.HasPrefix(raw, "http://127.0.0.1:7878/bridge/v1/media/") {
		t.Fatalf("media url %q", raw)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if rec := do(http.MethodGet, u.Path, "", key); rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), png) {
		t.Fatalf("download: %d %q", rec.Code, rec.Body)
	}
	if rec := do(http.MethodGet, u.Path, "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("download without key: %d", rec.Code)
	}
}
