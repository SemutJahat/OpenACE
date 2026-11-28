// Package gembridge runs the embedded gemini-stealth-bridge in-process and
// guards it with a key that only OpenACE and its agents know.
package gembridge

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openace/internal/gembridge/config"
	"openace/internal/gembridge/cookies"
	"openace/internal/gembridge/server"
)

// Options configures Start.
type Options struct {
	// Home is <OPENACE_HOME>/gemini-bridge.
	Home string
	// Sealer encrypts account files at rest; nil keeps plain files.
	Sealer cookies.Sealer
	// Order is the account priority for the fill-first strategy.
	Order []string

	// upstream replaces the Google client in tests.
	upstream func(a *server.AccountState) server.UpstreamClient
}

// Bridge is a running in-process gemini-stealth-bridge.
type Bridge struct {
	srv  *server.Server
	cfg  config.Config
	opts Options
	key  string

	cancel    context.CancelFunc
	closeOnce sync.Once

	loginBusy atomic.Bool
}

// buildConfig builds the gsb config in code. It never reads BRIDGE_* env vars
// or config.env; every field the env loader would default is set here.
func buildConfig(o Options, key string) config.Config {
	const ua = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/150.0.0.0 Safari/537.36"
	return config.Config{
		Host:                    "127.0.0.1",
		Port:                    0, // never listens: the handler is mounted in OpenACE's server
		HomeDir:                 o.Home,
		CredFile:                filepath.Join(o.Home, "web-credentials.json"),
		AccountsDir:             filepath.Join(o.Home, "accounts"),
		APIKey:                  key,
		AccountTokens:           map[string]string{},
		GroupTokens:             map[string]string{},
		AccountGroups:           map[string]string{},
		EgressPerAccount:        map[string]string{},
		IncludeGrounding:        true,
		SearchTimeout:           180 * time.Second,
		RejectDowngrade:         true,
		LiveThoughts:            true,
		SessionCache:            true,
		MaxPromptChars:          850000,
		MaxOldToolChars:         32000,
		RotateCookiesEvery:      540 * time.Second,
		ModelRefreshEvery:       30 * time.Minute,
		StreamTimeout:           600 * time.Second,
		FirstByteTimeout:        60 * time.Second,
		StallTimeout:            90 * time.Second,
		NoFrameTimeout:          180 * time.Second,
		IdleSessionTimeout:      180 * time.Second,
		MaxSessions:             16,
		MaxQueueDepth:           4,
		SessionWaitTimeout:      10 * time.Second,
		ImpersonateProfile:      "chrome_150_psk",
		DefaultThinking:         config.ThinkingLevels["low"],
		UserAgent:               ua,
		SecCHUA:                 `"Google Chrome";v="150", "Chromium";v="150", "Not?A_Brand";v="24"`,
		SecCHUAPlatform:         `"macOS"`,
		ContextWindow:           1048576,
		MaxOutputTokens:         65536,
		TokenEstimator:          "script",
		EarlySSEGrace:           20 * time.Second,
		StreamBufferMode:        "verified",
		MaxAttempts:             3,
		MaxUpstreamAttempts:     3,
		RetryBudget:             150 * time.Second,
		ToolSchemaCompact:       true,
		ToolDescMaxChars:        400,
		QuotaPreflight:          "strict",
		LogRequests:             false,
		TLSExtOrder:             "fixed",
		FollowRedirects:         true,
		IPv6Mode:                "auto",
		ProtocolMode:            "bridge",
		PersonalContext:         "auto",
		Locale:                  "en",
		AcceptLanguage:          "en-US,en;q=0.9",
		MaxRPMPerAccount:        24,
		MaxConcurrentPerAccount: 2,
		HistoryOffload:          true,
		AccountStrategy:         "fill-first",
		AccountPriority:         append([]string(nil), o.Order...),
		FieldSources:            map[string]string{},
	}
}

// Start creates Home, builds the config in code and starts the background
// workers. They run until Close.
func Start(ctx context.Context, o Options) (*Bridge, error) {
	if strings.TrimSpace(o.Home) == "" {
		return nil, fmt.Errorf("gembridge: empty home")
	}
	if err := os.MkdirAll(o.Home, 0o700); err != nil {
		return nil, fmt.Errorf("gembridge: create home: %w", err)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("gembridge: key: %w", err)
	}
	key := hex.EncodeToString(raw)

	cookies.SetSealer(o.Sealer)
	cfg := buildConfig(o, key)
	if err := os.MkdirAll(cfg.AccountsDir, 0o700); err != nil {
		return nil, fmt.Errorf("gembridge: create accounts dir: %w", err)
	}
	srv := server.New(cfg)
	if o.upstream != nil {
		srv.SetClientFactory(o.upstream)
	}
	srv.LoadCredentials()

	wctx, cancel := context.WithCancel(ctx)
	srv.StartBackgroundWorkers(wctx)
	return &Bridge{srv: srv, cfg: cfg, opts: o, key: key, cancel: cancel}, nil
}

// Key is the bearer key for Handler. It is never logged.
func (b *Bridge) Key() string { return b.key }

// Handler serves /bridge/v1/... after checking the bridge key.
func (b *Bridge) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest, ok := strings.CutPrefix(r.URL.Path, "/bridge/v1/")
		if !ok {
			http.NotFound(w, r)
			return
		}
		tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if tok == "" || subtle.ConstantTimeCompare([]byte(tok), []byte(b.key)) != 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":{"message":"missing or invalid bridge key"}}`)
			return
		}
		// Media URLs gsb makes for this request point back here, under
		// /bridge, on the Host the request came to.
		r2 := r.Clone(server.WithBasePath(r.Context(), "/bridge"))
		u := *r.URL
		u.Path = "/v1/" + rest
		u.RawPath = ""
		r2.URL = &u
		b.srv.ServeHTTP(w, r2)
	})
}

// Close stops the background workers. It is safe to call twice.
func (b *Bridge) Close() error {
	b.closeOnce.Do(b.cancel)
	return nil
}
