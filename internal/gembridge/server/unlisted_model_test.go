package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openace/internal/gembridge/gemini"
)

// A model the account does not list must be refused, never answered by another
// model: an agent told "carbon" but served "neon" would hallucinate.
func TestUnlistedModelRefused(t *testing.T) {
	srv, acct := newTestHarness(false, false)
	neon := gemini.ModelInfo{
		ModelName:   "gemini-4-neon",
		ModelID:     "cccccccccccccccc",
		DisplayName: "Neon",
		Description: "4 Neon",
		Capacity:    2,
		ModelNumber: 2,
	}
	acct.mu.Lock()
	acct.Models = []gemini.ModelInfo{neon}
	acct.ModelsAt = time.Now()
	var generated atomic.Int32
	acct.Client = &mockUpstream{
		modelsFn: func(ctx context.Context, force bool) (*gemini.AvailableModelsResult, error) {
			return &gemini.AvailableModelsResult{Status: 200, Models: []gemini.ModelInfo{neon}, Capacity: 2}, nil
		},
		streamFn: func(ctx context.Context, prompt string, opts gemini.StreamOptions, onFrame func(update *gemini.LineParseResult) error) (*gemini.StreamResponse, error) {
			generated.Add(1)
			_ = onFrame(&gemini.LineParseResult{
				CID: "c1", RID: "r1", AnsweredModelID: neon.ModelID,
				Frames: []gemini.Frame{makeFrame("served by neon", "", true, neon.ModelID)},
			})
			return &gemini.StreamResponse{Status: 200}, nil
		},
	}
	acct.mu.Unlock()

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gemini-4-carbon","input":"hi"}`))
	req.Header.Set("Authorization", "Bearer audit")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	t.Logf("status %d body %s", rec.Code, rec.Body.String())
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 404 or 429 (body %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "gemini-4-carbon") {
		t.Fatalf("body does not name the model: %s", rec.Body.String())
	}
	if n := generated.Load(); n != 0 {
		t.Fatalf("upstream got %d generate request(s), want 0", n)
	}
}
