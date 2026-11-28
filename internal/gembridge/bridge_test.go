package gembridge

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func startTest(t *testing.T) *Bridge {
	t.Helper()
	b, err := Start(context.Background(), Options{Home: t.TempDir() + "/gemini-bridge"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

func get(b *Bridge, path, auth string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	b.Handler().ServeHTTP(rec, req)
	return rec
}

func TestHandlerNeedsKey(t *testing.T) {
	b := startTest(t)
	for _, auth := range []string{"", "Bearer wrong"} {
		rec := get(b, "/bridge/v1/models", auth)
		if rec.Code != 401 {
			t.Fatalf("auth %q: status %d", auth, rec.Code)
		}
		if got := strings.TrimSpace(rec.Body.String()); got != `{"error":{"message":"missing or invalid bridge key"}}` {
			t.Fatalf("body %q", got)
		}
	}
	if rec := get(b, "/bridge/v1/sessions", "Bearer "+b.Key()); rec.Code != 200 {
		t.Fatalf("sessions with key: %d %s", rec.Code, rec.Body.String())
	}
	// gsb answers 503 "no accounts configured" on /v1/models while no account
	// exists (not 200): the request got past both keys and reached gsb.
	rec := get(b, "/bridge/v1/models", "Bearer "+b.Key())
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), "no accounts configured") {
		t.Fatalf("models with key: %d %s", rec.Code, rec.Body.String())
	}
}

func TestHandlerOnlyBridgePaths(t *testing.T) {
	b := startTest(t)
	for _, p := range []string{"/v1/models", "/bridgex/v1/models", "/bridge/health", "/bridge/models", "/bridge/chat/completions", "/bridge/sessions", "/bridge/v1x/models"} {
		if rec := get(b, p, "Bearer "+b.Key()); rec.Code != 404 {
			t.Fatalf("%s: %d", p, rec.Code)
		}
	}
}

func TestStartIgnoresBridgeEnv(t *testing.T) {
	t.Setenv("BRIDGE_ACCOUNT_STRATEGY", "rotate")
	t.Setenv("BRIDGE_REJECT_DOWNGRADE", "0")
	t.Setenv("BRIDGE_DUMP_REQUEST", t.TempDir())
	t.Setenv("BRIDGE_DISABLE_IPV6", "1")
	b := startTest(t)
	cfg := b.srv.Config()
	if cfg.AccountStrategy != "fill-first" || !cfg.RejectDowngrade {
		t.Fatalf("strategy %q reject %v", cfg.AccountStrategy, cfg.RejectDowngrade)
	}
	if cfg.DumpRequestDir != "" || cfg.IPv6Mode != "auto" || cfg.LogRequests || cfg.WebUI || cfg.AdminKey != "" {
		t.Fatalf("env leaked: dump %q ipv6 %q log %v webui %v admin-set %v", cfg.DumpRequestDir, cfg.IPv6Mode, cfg.LogRequests, cfg.WebUI, cfg.AdminKey != "")
	}
}

func TestKeyNotInLog(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	b := startTest(t)
	get(b, "/bridge/v1/models", "Bearer "+b.Key())
	get(b, "/bridge/v1/models", "Bearer wrong")
	if strings.Contains(buf.String(), b.Key()) {
		t.Fatal("key in log")
	}
}

func TestCloseTwice(t *testing.T) {
	b := startTest(t)
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
}
