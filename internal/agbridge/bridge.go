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
	Home     string   // bridge folder, created with mode 0700
	Sealer   Sealer   // seals account files; required
	Order    []string // account ids in the user's preferred order
	Disabled []string // account ids the owner turned off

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

	now             func() time.Time // clock for cooldowns, quota windows and token expiry
	refreshEvery    time.Duration    // model and quota refresh; zero means 30 minutes
	modelRetryFirst time.Duration    // first retry of a failed model read, doubling; zero means 1 minute
	versionEvery    time.Duration    // User-Agent version refresh; zero means 24 hours

	inProgressEvery time.Duration // response.in_progress while waiting for Google; zero means 60 s
	firstChunkLimit time.Duration // wait for Google's first meaningful chunk; zero means 200 s
	chunkIdleLimit  time.Duration // wait between Google's chunks; zero means 180 s
	planLimit       time.Duration // whole image planning step; zero means 60 s
}

// Account statuses.
const (
	StatusReady       = "ready"
	StatusResting     = "resting"
	StatusNeedsSignIn = "needs_sign_in"
	StatusBlocked     = "blocked"
	StatusDisabled    = "disabled"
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
	LastRefreshed             *time.Time // last successful models or quota read
	Cooldowns                 []Cooldown
}

// Cooldown is one model an account rests from until a time. Model is the id
// as requested, or "" for the whole account.
type Cooldown struct {
	Model string
	Until time.Time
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
	ctx       context.Context // background work; cancelled by Close
	cancel    context.CancelFunc
	closeOnce sync.Once
	storeMu   sync.Mutex
	cloud     *cloudClient
	sessions  sessionStore // Cloud Code session state per conversation
	loginMu   sync.Mutex
	login     *loginState

	mu       sync.Mutex // guards the pool below
	accts    map[string]*acct
	gens     map[string]uint64 // per account id, bumped on every replace or delete
	order    []string
	disabled map[string]bool // account ids turned off; by id so Sign in again keeps it

	loopDone     chan struct{}  // closed when the background loop has stopped
	firstRefresh chan struct{}  // closed after the refresh at start
	retryWake    chan struct{}  // a model read failed: the loop plans its retry
	rereads      sync.WaitGroup // bare-limit quota re-reads in flight (tests wait on it)
	closed       bool           // set by Close under mu; no owned goroutine starts after it
	owned        sync.WaitGroup // token refreshes and quota re-reads; Close waits for them
}

// Start creates Home and its accounts folder, loads the accounts and returns
// a bridge with a fresh random key. The background refresh runs until Close.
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
	b := &Bridge{
		opts: o, key: hex.EncodeToString(raw), cloud: newCloudClient(o),
		accts: map[string]*acct{}, gens: map[string]uint64{}, order: append([]string(nil), o.Order...),
		disabled: map[string]bool{},
		loopDone: make(chan struct{}), firstRefresh: make(chan struct{}), retryWake: make(chan struct{}, 1),
	}
	for _, id := range o.Disabled {
		b.disabled[id] = true
	}
	if err := b.loadPool(); err != nil {
		return nil, err
	}
	b.ctx, b.cancel = context.WithCancel(ctx)
	go b.loop()
	return b, nil
}

// Key is the bearer key for Handler. It is never logged.
func (b *Bridge) Key() string { return b.key }

// Close stops background work and waits for every goroutine the bridge owns
// (the loop, token refreshes, quota re-reads), so none calls Google after
// Close returns. It is safe to call twice.
func (b *Bridge) Close() {
	b.closeOnce.Do(func() {
		b.mu.Lock()
		b.closed = true // after this no goroutine is added to owned
		b.mu.Unlock()
		b.cancel()
		<-b.loopDone
		b.owned.Wait()
	})
}

// errClosed is returned for work asked of a closed bridge.
var errClosed = errors.New("agbridge: bridge closed")

// goOwnedLocked starts f as a goroutine Close waits for. It returns false,
// starting nothing, once the bridge is closed. Caller holds b.mu.
func (b *Bridge) goOwnedLocked(f func()) bool {
	if b.closed {
		return false
	}
	b.owned.Add(1)
	go func() {
		defer b.owned.Done()
		f()
	}()
	return true
}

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
