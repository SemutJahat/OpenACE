package agbridge

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Sign-in errors.
var (
	ErrLoginBusy      = errors.New("another sign-in is in progress")
	ErrUnknownLogin   = errors.New("unknown sign-in")
	ErrLoginTimeout   = errors.New("sign-in timed out")
	ErrLoginCancelled = errors.New("sign-in cancelled")
	ErrStateMismatch  = errors.New("sign-in state mismatch")
	ErrLoginRejected  = errors.New("Google refused the sign-in")
)

// OtherAccountError is returned when Sign in again lands on a different Google account.
type OtherAccountError struct{ Email string }

func (e *OtherAccountError) Error() string {
	return "signed in as another Google account: " + e.Email
}

// LoginStart describes a sign-in that was just started.
type LoginStart struct {
	ID, AuthURL string
	Listening   bool // false when the callback port was busy: use SubmitLoginCode
}

type loginResult struct {
	code string
	err  error
}

type loginState struct {
	id, state, verifier, want string
	ln                        net.Listener
	srv                       *http.Server
	res                       chan loginResult // holds the first outcome only
	mu                        sync.Mutex       // guards timer and srv during setup
	timer                     *time.Timer
	ended                     atomic.Bool // timed out or cancelled: no longer blocks a new sign-in
	taken                     atomic.Bool // WaitLogin has the outcome
}

// deliver records the first outcome and reports whether it was the first.
func (l *loginState) deliver(r loginResult) bool {
	select {
	case l.res <- r:
		return true
	default:
		return false
	}
}

// terminate ends a sign-in nobody has picked up: it replaces any pending
// outcome with err, frees the port and releases the slot. Once WaitLogin has
// taken the result it does nothing.
func (l *loginState) terminate(err error) {
	if l.taken.Load() {
		return
	}
	select {
	case <-l.res:
	default:
	}
	l.deliver(loginResult{err: err})
	l.ended.Store(true)
	l.shutdown()
}

func (l *loginState) closePort() {
	l.mu.Lock()
	srv := l.srv
	l.mu.Unlock()
	if srv != nil {
		srv.Close()
	}
}

// shutdown stops the timer and frees the callback port.
func (l *loginState) shutdown() {
	l.mu.Lock()
	l.timer.Stop()
	l.mu.Unlock()
	l.closePort()
}

// shutdownAfterReply frees the port once the response in flight is flushed.
// The sign-in limit keeps running.
func (l *loginState) shutdownAfterReply() {
	l.mu.Lock()
	srv := l.srv
	l.mu.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
	}
	l.closePort()
}

func randB64(n int) (string, error) {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", errors.New("agbridge: random")
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func defaultOpenBrowser(u string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	return cmd.Start()
}

// StartLogin begins a sign-in. accountID is empty for a new account, or the
// id of an existing account to Sign in again.
func (b *Bridge) StartLogin(ctx context.Context, accountID string) (LoginStart, error) {
	if accountID != "" {
		accts, err := b.loadAccounts()
		if err != nil {
			return LoginStart{}, err
		}
		if _, ok := accts[accountID]; !ok {
			return LoginStart{}, ErrUnknownAccount
		}
	}
	verifier, err := randB64(32)
	if err != nil {
		return LoginStart{}, err
	}
	state, err := randB64(16)
	if err != nil {
		return LoginStart{}, err
	}
	id, err := randB64(9)
	if err != nil {
		return LoginStart{}, err
	}
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"client_id": {clientID}, "response_type": {"code"}, "redirect_uri": {redirectURI},
		"scope": {strings.Join(oauthScopes, " ")}, "state": {state},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
		"access_type": {"offline"}, "prompt": {"consent"},
	}
	authURL := orDefault(b.opts.authURL, defaultAuthURL) + "?" + q.Encode()

	b.loginMu.Lock()
	if b.login != nil && !b.login.ended.Load() {
		b.loginMu.Unlock()
		return LoginStart{}, ErrLoginBusy
	}
	timeout := b.opts.loginTimeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	l := &loginState{id: id, state: state, verifier: verifier, want: accountID, res: make(chan loginResult, 1)}
	l.mu.Lock() // the timer may fire before setup below is done
	l.timer = time.AfterFunc(timeout, func() { l.terminate(ErrLoginTimeout) })
	if ln, err := net.Listen("tcp", orDefault(b.opts.callbackAddr, defaultCallback)); err == nil {
		l.ln = ln
		mux := http.NewServeMux()
		mux.HandleFunc("GET /oauth-callback", l.callback)
		l.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
		go l.srv.Serve(ln)
	}
	l.mu.Unlock()
	b.login = l
	b.loginMu.Unlock()

	open := b.opts.openBrowser
	if open == nil {
		open = defaultOpenBrowser
	}
	_ = open(authURL) // a failure only means the user opens the link by hand
	return LoginStart{ID: id, AuthURL: authURL, Listening: l.ln != nil}, nil
}

const (
	pageOK   = "<!doctype html><meta charset=utf-8><title>OpenACE</title><p>Signed in. You can close this tab and return to OpenACE."
	pageFail = "<!doctype html><meta charset=utf-8><title>OpenACE</title><p>Sign-in failed. Return to OpenACE and try again."
)

func (l *loginState) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(l.state)) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, pageFail)
		return
	}
	if code := q.Get("code"); code != "" && q.Get("error") == "" {
		l.deliver(loginResult{code: code})
		fmt.Fprint(w, pageOK)
	} else {
		l.deliver(loginResult{err: ErrLoginRejected})
		fmt.Fprint(w, pageFail)
	}
	go l.shutdownAfterReply()
}

func (b *Bridge) findLogin(id string) (*loginState, error) {
	b.loginMu.Lock()
	defer b.loginMu.Unlock()
	if b.login == nil || b.login.id != id {
		return nil, ErrUnknownLogin
	}
	return b.login, nil
}

// SubmitLoginCode finishes a sign-in whose callback could not be received.
// pasted is the landing URL, or a bare code.
func (b *Bridge) SubmitLoginCode(loginID, pasted string) error {
	l, err := b.findLogin(loginID)
	if err != nil {
		return err
	}
	pasted = strings.TrimSpace(pasted)
	if pasted == "" {
		return errors.New("agbridge: empty sign-in code")
	}
	code := pasted
	if strings.Contains(pasted, "://") || strings.Contains(pasted, "?") {
		if !strings.Contains(pasted, "://") {
			pasted = "http://" + pasted
		}
		u, err := url.Parse(pasted)
		if err != nil {
			return errors.New("agbridge: unreadable sign-in link")
		}
		q := u.Query()
		if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(l.state)) != 1 {
			return ErrStateMismatch
		}
		if q.Get("error") != "" {
			l.deliver(loginResult{err: ErrLoginRejected})
			return nil
		}
		if code = q.Get("code"); code == "" {
			return errors.New("agbridge: no code in sign-in link")
		}
	} else if strings.Contains(code, "%") {
		// Copied from the address bar: Google's slash arrives as %2F.
		if dec, err := url.QueryUnescape(code); err == nil {
			code = dec
		}
	}
	if !l.deliver(loginResult{code: code}) {
		return ErrUnknownLogin // already finished
	}
	return nil
}

// CancelLogin abandons a sign-in and frees the callback port.
func (b *Bridge) CancelLogin(loginID string) error {
	l, err := b.findLogin(loginID)
	if err != nil {
		return err
	}
	l.terminate(ErrLoginCancelled)
	return nil
}

// WaitLogin blocks until the sign-in finishes and returns the account. It
// always releases the sign-in slot and the callback port.
func (b *Bridge) WaitLogin(ctx context.Context, loginID string) (Account, error) {
	l, err := b.findLogin(loginID)
	if err != nil {
		return Account{}, err
	}
	defer func() {
		l.shutdown()
		b.loginMu.Lock()
		if b.login == l {
			b.login = nil
		}
		b.loginMu.Unlock()
	}()
	var r loginResult
	select {
	case r = <-l.res:
		l.taken.Store(true)
	case <-ctx.Done():
		return Account{}, ctx.Err()
	}
	if r.err != nil {
		return Account{}, r.err
	}
	l.shutdown()
	tok, err := b.exchangeCode(ctx, r.code, l.verifier)
	if err != nil {
		return Account{}, err
	}
	email, err := b.userEmail(ctx, tok.Access)
	if err != nil {
		return Account{}, err
	}
	if l.want != "" && accountID(email) != l.want {
		return Account{}, &OtherAccountError{Email: email}
	}
	f := accountFile{Email: email, RefreshToken: tok.Refresh, Created: time.Now().UTC()}
	if project, tier, err := b.cloud.discoverProject(ctx, tok.Access); err == nil {
		f.Project, f.Tier = project, tier
	} else {
		f.Tier = "setup_failed:project discovery failed"
	}
	return b.addSignedIn(ctx, f, tok)
}

// addSignedIn stores a freshly signed-in account. A later task extends it.
func (b *Bridge) addSignedIn(_ context.Context, f accountFile, _ tokens) (Account, error) {
	id, err := b.saveAccount(f)
	if err != nil {
		return Account{}, err
	}
	return Account{ID: id, Email: f.Email, Status: StatusReady}, nil
}
