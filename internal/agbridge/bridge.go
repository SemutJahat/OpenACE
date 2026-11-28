// Package agbridge talks to Google's Antigravity (Cloud Code) backend and
// serves it to OpenACE as an OpenAI Responses-shaped local API.
package agbridge

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Sealer encrypts and decrypts account files. *secrets.Box satisfies it.
type Sealer interface {
	Seal([]byte) ([]byte, error)
	Open([]byte) ([]byte, error)
}

// Options configures Start. The unexported fields are test hooks; zero
// values mean production.
type Options struct {
	Home   string   // bridge folder, created with mode 0700
	Sealer Sealer   // seals account files; required
	Order  []string // account ids in the user's preferred order

	cloudBase    string        // Cloud Code production host
	cloudSandbox string        // Cloud Code sandbox host (empty with a custom cloudBase disables failover)
	manifestURL  string        // auto-updater manifest
	httpClient   *http.Client  // client for Cloud Code and the manifest
	pollEvery    time.Duration // onboarding poll interval

	authURL      string             // Google authorize endpoint
	tokenURL     string             // Google token endpoint
	userinfoURL  string             // Google userinfo endpoint
	callbackAddr string             // sign-in listen address; the redirect URI stays on 51121
	openBrowser  func(string) error // opens the authorize URL; nil means the system browser
	loginTimeout time.Duration      // sign-in limit; zero means 5 minutes
}

// Account statuses.
const (
	StatusReady       = "ready"
	StatusResting     = "resting"
	StatusNeedsSignIn = "needs_sign_in"
	StatusBlocked     = "blocked"
)

// Quota is one quota bucket of an account.
type Quota struct {
	Label            string
	Remaining, Total int
	ResetAt          time.Time
}

// Account is the public view of a signed-in Google account.
type Account struct {
	ID, Email, Status, Reason string
	Models                    []string
	Quota                     []Quota
	LastUsed                  *time.Time
}

// Model is one model the bridge offers.
type Model struct {
	ID, Label     string
	ContextWindow int
}

// ErrUnknownAccount is returned for an account id the bridge does not hold.
var ErrUnknownAccount = errors.New("unknown account")

// Bridge is a running Antigravity bridge.
type Bridge struct {
	opts      Options
	key       string
	cancel    context.CancelFunc
	closeOnce sync.Once
	storeMu   sync.Mutex
	cloud     *cloudClient
	loginMu   sync.Mutex
	login     *loginState
}

// Start creates Home and its accounts folder and returns a bridge with a
// fresh random key. Background workers (later tasks) run until Close.
func Start(ctx context.Context, o Options) (*Bridge, error) {
	if strings.TrimSpace(o.Home) == "" {
		return nil, errors.New("agbridge: empty home")
	}
	if o.Sealer == nil {
		return nil, errors.New("agbridge: sealer required")
	}
	if err := os.MkdirAll(filepath.Join(o.Home, "accounts"), 0o700); err != nil {
		return nil, errors.New("agbridge: create home")
	}
	// MkdirAll applies the umask; make the modes exact.
	for _, d := range []string{o.Home, filepath.Join(o.Home, "accounts")} {
		if err := os.Chmod(d, 0o700); err != nil {
			return nil, errors.New("agbridge: set home mode")
		}
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, errors.New("agbridge: key")
	}
	_, cancel := context.WithCancel(ctx)
	return &Bridge{opts: o, key: hex.EncodeToString(raw), cancel: cancel, cloud: newCloudClient(o)}, nil
}

// Key is the bearer key for Handler. It is never logged.
func (b *Bridge) Key() string { return b.key }

// Close stops background work. It is safe to call twice.
func (b *Bridge) Close() { b.closeOnce.Do(b.cancel) }

// Handler serves /bridge/v1/... after checking the bridge key.
func (b *Bridge) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Key check shape adapted from gemini-stealth-bridge (MIT).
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
		switch {
		case r.Method == http.MethodPost && rest == "responses":
			b.handleResponses(w, r)
		case r.Method == http.MethodPost && rest == "images/generations":
			b.handleImages(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}

func notImplemented(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotImplemented)
	fmt.Fprint(w, `{"error":{"type":"server_error","code":"not_implemented","message":"not implemented"}}`)
}

// handleResponses is filled in by a later task.
func (b *Bridge) handleResponses(w http.ResponseWriter, _ *http.Request) { notImplemented(w) }

// handleImages is filled in by a later task.
func (b *Bridge) handleImages(w http.ResponseWriter, _ *http.Request) { notImplemented(w) }
