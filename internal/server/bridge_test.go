package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"openace/internal/agbridge"
	"openace/internal/agent"
	"openace/internal/store"
)

// fakeBridge is a Bridge with no network, browser or Google behind it.
type fakeBridge struct {
	mu sync.Mutex

	accounts []agbridge.Account
	models   []agbridge.Model

	startErr    error
	loginSeq    int
	logins      map[string]chan struct{} // open sign-ins; closed by CancelLogin
	startedFor  []string                 // the account id of each StartLogin
	waitAs      agbridge.Account         // what WaitLogin returns (and adds)
	waitErr     error
	waitBlock   bool          // WaitLogin waits for its context or a cancel
	waitStarted chan struct{} // closed when a blocking WaitLogin starts
	codeErr     error
	codes       []string // what SubmitLoginCode got
	cancelled   []string
	refreshErr  error
	refreshes   []string // "refresh" (lifts verification blocks) or "reload", per call
	deleteErr   error

	orders  [][]string
	deleted []string

	disabledSets  [][]string // what SetDisabled got, per call
	refreshedIDs  []string   // RefreshAccount calls
	refreshOneErr error

	hits    int
	gotAuth string
	handler http.Handler // answers bridge requests when set

	waitAt    time.Time // what WaitUntil returns while waitOK
	waitOK    bool
	waitAsked []string // models WaitUntil was asked about
}

func (f *fakeBridge) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.hits++
		f.gotAuth = r.Header.Get("Authorization")
		h := f.handler
		f.mu.Unlock()
		if h != nil {
			h.ServeHTTP(w, r)
			return
		}
		io.WriteString(w, "bridge-ok "+r.Method+" "+r.URL.Path)
	})
}

func (f *fakeBridge) Key() string { return "test-bridge-key" }

func (f *fakeBridge) Accounts() []agbridge.Account {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]agbridge.Account(nil), f.accounts...)
}

func (f *fakeBridge) Models() []agbridge.Model {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]agbridge.Model(nil), f.models...)
}

func (f *fakeBridge) WaitUntil(model string) (time.Time, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.waitAsked = append(f.waitAsked, model)
	if !f.waitOK {
		return time.Time{}, false
	}
	return f.waitAt, true
}

// setWait makes WaitUntil answer at, ok.
func (f *fakeBridge) setWait(at time.Time, ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.waitAt, f.waitOK = at, ok
}

// setAccounts replaces the accounts.
func (f *fakeBridge) setAccounts(a ...agbridge.Account) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.accounts = a
}

func (f *fakeBridge) StartLogin(ctx context.Context, accountID string) (agbridge.LoginStart, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return agbridge.LoginStart{}, f.startErr
	}
	if accountID != "" && !slices.ContainsFunc(f.accounts, func(a agbridge.Account) bool { return a.ID == accountID }) {
		return agbridge.LoginStart{}, fmt.Errorf("account %q: %w", accountID, agbridge.ErrUnknownAccount)
	}
	f.loginSeq++
	id := fmt.Sprintf("login-%d", f.loginSeq)
	if f.logins == nil {
		f.logins = map[string]chan struct{}{}
	}
	f.logins[id] = make(chan struct{})
	f.startedFor = append(f.startedFor, accountID)
	return agbridge.LoginStart{ID: id, AuthURL: "https://accounts.example/auth?state=s-" + id, Listening: true}, nil
}

func (f *fakeBridge) SubmitLoginCode(loginID, pasted string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.logins[loginID]; !ok {
		return agbridge.ErrUnknownLogin
	}
	if f.codeErr != nil {
		return f.codeErr
	}
	f.codes = append(f.codes, pasted)
	return nil
}

func (f *fakeBridge) WaitLogin(ctx context.Context, loginID string) (agbridge.Account, error) {
	f.mu.Lock()
	cancelled, ok := f.logins[loginID]
	block, started := f.waitBlock, f.waitStarted
	f.mu.Unlock()
	if !ok {
		return agbridge.Account{}, agbridge.ErrUnknownLogin
	}
	defer func() {
		f.mu.Lock()
		delete(f.logins, loginID)
		f.mu.Unlock()
	}()
	if block {
		if started != nil {
			close(started)
		}
		select {
		case <-ctx.Done():
			return agbridge.Account{}, ctx.Err()
		case <-cancelled:
			return agbridge.Account{}, agbridge.ErrLoginCancelled
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.waitErr != nil {
		return agbridge.Account{}, f.waitErr
	}
	for i, a := range f.accounts {
		if a.ID == f.waitAs.ID {
			f.accounts[i] = f.waitAs
			return f.waitAs, nil
		}
	}
	f.accounts = append(f.accounts, f.waitAs)
	return f.waitAs, nil
}

func (f *fakeBridge) CancelLogin(loginID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	ch, ok := f.logins[loginID]
	if !ok {
		return agbridge.ErrUnknownLogin
	}
	select {
	case <-ch:
	default:
		close(ch)
	}
	f.cancelled = append(f.cancelled, loginID)
	return nil
}

func (f *fakeBridge) Delete(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleteErr != nil {
		return f.deleteErr
	}
	for i, a := range f.accounts {
		if a.ID == id {
			f.accounts = append(f.accounts[:i], f.accounts[i+1:]...)
			f.deleted = append(f.deleted, id)
			return nil
		}
	}
	return fmt.Errorf("account %q: %w", id, agbridge.ErrUnknownAccount)
}

func (f *fakeBridge) SetOrder(ids []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.orders = append(f.orders, append([]string(nil), ids...))
}

func (f *fakeBridge) SetDisabled(ids []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disabledSets = append(f.disabledSets, append([]string{}, ids...))
}

func (f *fakeBridge) lastDisabled() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.disabledSets) == 0 {
		return nil
	}
	return f.disabledSets[len(f.disabledSets)-1]
}

func (f *fakeBridge) RefreshAccount(ctx context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.ContainsFunc(f.accounts, func(a agbridge.Account) bool { return a.ID == id }) {
		return fmt.Errorf("account %q: %w", id, agbridge.ErrUnknownAccount)
	}
	f.refreshedIDs = append(f.refreshedIDs, id)
	return f.refreshOneErr
}

func (f *fakeBridge) Refresh(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refreshes = append(f.refreshes, "refresh")
	return f.refreshErr
}

func (f *fakeBridge) Reload(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refreshes = append(f.refreshes, "reload")
	return f.refreshErr
}

func (f *fakeBridge) lastOrder() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.orders) == 0 {
		return nil
	}
	return f.orders[len(f.orders)-1]
}

func bridgeEnv(t *testing.T, f *fakeBridge) *testEnv {
	t.Helper()
	return newEnvWith(t, func(c *Config) { c.Bridge = f })
}

type bridgeAccountOut struct {
	ID     string   `json:"id"`
	Label  string   `json:"label"`
	Email  string   `json:"email"`
	Status string   `json:"status"`
	Reason string   `json:"reason"`
	Models []string `json:"models"`
	Quota  []struct {
		Label     string  `json:"label"`
		Remaining int     `json:"remaining"`
		Total     int     `json:"total"`
		ResetAt   *string `json:"resetAt"`
	} `json:"quota"`
	LastUsedAt      *string `json:"lastUsedAt"`
	Enabled         bool    `json:"enabled"`
	LastRefreshedAt *string `json:"lastRefreshedAt"`
	Cooldowns       []struct {
		Model string `json:"model"`
		Until string `json:"until"`
	} `json:"cooldowns"`
}

// loginOut is the answer of POST /api/bridge/logins.
type loginOut struct {
	ID        string `json:"id"`
	AuthURL   string `json:"authUrl"`
	Listening bool   `json:"listening"`
}

func bridgeRows(t *testing.T, e *testEnv) []store.BridgeAccount {
	t.Helper()
	rows, err := e.st.ListBridgeAccounts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func errorText(t *testing.T, body []byte) string {
	t.Helper()
	var v struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("not an error body: %s", body)
	}
	return v.Error
}

func alice() agbridge.Account {
	used := time.Date(2026, 11, 28, 9, 30, 0, 0, time.UTC)
	return agbridge.Account{ID: "acct-alice", Email: "alice@example.com", Status: agbridge.StatusReady,
		Models:   []string{"gemini-3-pro"},
		Quota:    []agbridge.Quota{{Label: "Pro", Remaining: 3, Total: 5, ResetAt: time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)}},
		LastUsed: &used}
}

// startLogin starts a sign-in with body and returns its id.
func startLogin(t *testing.T, e *testEnv, body map[string]string) string {
	t.Helper()
	code, out := e.do(t, "POST", "/api/bridge/logins", body)
	if code != http.StatusCreated {
		t.Fatalf("start login: %d %s", code, out)
	}
	var l loginOut
	if err := json.Unmarshal(out, &l); err != nil || l.ID == "" {
		t.Fatalf("start login body %s: %v", out, err)
	}
	return l.ID
}

// secretWords are what no bridge answer, event or log line may carry: the
// fake's token texts, the bridge key and names of secret fields.
var secretWords = []string{"zzz", "test-bridge-key", "ya29", "token", "cookie", "secret"}

func hasSecret(b []byte) bool {
	low := strings.ToLower(string(b))
	return slices.ContainsFunc(secretWords, func(w string) bool { return strings.Contains(low, w) })
}

func TestBridgeAccountsNoSecrets(t *testing.T) {
	logs := captureLog(t)
	f := &fakeBridge{waitAs: alice()}
	e := bridgeEnv(t, f)
	evs, unsub := e.srv.events.subscribe()
	defer unsub()

	var bodies [][]byte
	code, body := e.do(t, "POST", "/api/bridge/logins", map[string]string{"label": " Main "})
	if code != http.StatusCreated {
		t.Fatalf("start: %d %s", code, body)
	}
	bodies = append(bodies, body)
	var l loginOut
	json.Unmarshal(body, &l)
	code, body = e.do(t, "POST", "/api/bridge/logins/"+l.ID+"/wait", nil)
	if code != http.StatusCreated {
		t.Fatalf("wait: %d %s", code, body)
	}
	bodies = append(bodies, body)
	var a bridgeAccountOut
	if err := json.Unmarshal(body, &a); err != nil {
		t.Fatal(err)
	}
	if a.ID != "acct-alice" || a.Label != "Main" || a.Email != "alice@example.com" {
		t.Fatalf("account %s", body)
	}
	code, body = e.do(t, "GET", "/api/bridge/accounts", nil)
	if code != 200 {
		t.Fatalf("list: %d %s", code, body)
	}
	bodies = append(bodies, body)
	var list []bridgeAccountOut
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].LastUsedAt == nil || *list[0].LastUsedAt != "2026-11-28T09:30:00Z" ||
		len(list[0].Quota) != 1 || list[0].Quota[0].ResetAt == nil || *list[0].Quota[0].ResetAt != "2026-11-29T00:00:00Z" {
		t.Fatalf("list %s", body)
	}

	// Failures whose texts carry token remnants are answered with fixed text.
	leak := errors.New("token exchange failed: refresh_token=zzz access ya29.zzz key test-bridge-key")
	id := startLogin(t, e, map[string]string{"label": "Other"})
	f.mu.Lock()
	f.codeErr = leak
	f.mu.Unlock()
	code, body = e.do(t, "POST", "/api/bridge/logins/"+id+"/code", map[string]string{"url": "http://127.0.0.1:51121/oauth-callback?code=zzz"})
	if code != http.StatusBadRequest {
		t.Fatalf("failed code: %d %s", code, body)
	}
	bodies = append(bodies, body)
	f.mu.Lock()
	f.waitErr = leak
	f.mu.Unlock()
	code, body = e.do(t, "POST", "/api/bridge/logins/"+id+"/wait", nil)
	if code != http.StatusBadGateway {
		t.Fatalf("failed wait: %d %s", code, body)
	}
	bodies = append(bodies, body)
	f.mu.Lock()
	f.startErr, f.refreshErr = leak, leak
	f.mu.Unlock()
	code, body = e.do(t, "POST", "/api/bridge/logins", map[string]string{"label": "Third"})
	if code < 400 {
		t.Fatalf("failed start: %d %s", code, body)
	}
	bodies = append(bodies, body)
	code, body = e.do(t, "POST", "/api/bridge/accounts/refresh", nil)
	if code != http.StatusBadGateway {
		t.Fatalf("failed refresh: %d %s", code, body)
	}
	bodies = append(bodies, body)

	for _, b := range bodies {
		if hasSecret(b) {
			t.Fatalf("secret in response %s", b)
		}
	}
	for done := false; !done; {
		select {
		case ev := <-evs:
			if hasSecret(ev) {
				t.Fatalf("secret in event %s", ev)
			}
		default:
			done = true
		}
	}
	if hasSecret([]byte(logs.String())) {
		t.Fatalf("secret in log: %s", logs.String())
	}
}

func TestBridgeLoginStartAndWait(t *testing.T) {
	f := &fakeBridge{waitAs: alice()}
	e := bridgeEnv(t, f)
	code, body := e.do(t, "POST", "/api/bridge/logins", map[string]string{"label": "Work"})
	if code != http.StatusCreated {
		t.Fatalf("start: %d %s", code, body)
	}
	var l loginOut
	if err := json.Unmarshal(body, &l); err != nil || l.ID != "login-1" || l.AuthURL != "https://accounts.example/auth?state=s-login-1" || !l.Listening {
		t.Fatalf("start body %s", body)
	}
	if !reflect.DeepEqual(f.startedFor, []string{""}) {
		t.Fatalf("started for %q", f.startedFor)
	}
	code, body = e.do(t, "POST", "/api/bridge/logins/"+l.ID+"/wait", nil)
	if code != http.StatusCreated {
		t.Fatalf("wait: %d %s", code, body)
	}
	var fields map[string]any
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if want := []string{"cooldowns", "email", "enabled", "id", "label", "lastUsedAt", "models", "quota", "reason", "status"}; !slices.Equal(keys, want) {
		t.Fatalf("item fields %q, want %q", keys, want)
	}
	if fields["id"] != "acct-alice" || fields["label"] != "Work" || fields["status"] != agbridge.StatusReady {
		t.Fatalf("item %s", body)
	}
	if rows := bridgeRows(t, e); len(rows) != 1 || rows[0].ID != "acct-alice" || rows[0].Label != "Work" {
		t.Fatalf("rows %v", rows)
	}
	if got := f.lastOrder(); !reflect.DeepEqual(got, []string{"acct-alice"}) {
		t.Fatalf("order %v", got)
	}
	// The login is over: waiting on it again is 404.
	if code, body := e.do(t, "POST", "/api/bridge/logins/"+l.ID+"/wait", nil); code != http.StatusNotFound {
		t.Fatalf("second wait: %d %s", code, body)
	}

	// The same Google account added again keeps its label.
	id := startLogin(t, e, map[string]string{"label": "Second"})
	code, body = e.do(t, "POST", "/api/bridge/logins/"+id+"/wait", nil)
	var a bridgeAccountOut
	json.Unmarshal(body, &a)
	if code != http.StatusOK || a.Label != "Work" {
		t.Fatalf("known email: %d %s", code, body)
	}
	if rows := bridgeRows(t, e); len(rows) != 1 || rows[0].Label != "Work" {
		t.Fatalf("rows %v", rows)
	}

	// A new account needs a label.
	for _, body := range []map[string]string{{}, {"label": ""}, {"label": "   "}, {"label": strings.Repeat("x", 61)}} {
		code, out := e.do(t, "POST", "/api/bridge/logins", body)
		if code != 400 || errorText(t, out) != "Give the account a label." {
			t.Fatalf("label %q: %d %s", body, code, out)
		}
	}
	if len(f.startedFor) != 2 {
		t.Fatalf("started without a label: %q", f.startedFor)
	}
}

func TestBridgeLoginSignInAgain(t *testing.T) {
	signedIn := alice()
	signedIn.Status = agbridge.StatusReady
	stale := alice()
	stale.Status = agbridge.StatusNeedsSignIn
	f := &fakeBridge{accounts: []agbridge.Account{stale}, waitAs: signedIn}
	e := bridgeEnv(t, f)
	if err := e.st.AddBridgeAccount(context.Background(), "acct-alice", "Main"); err != nil {
		t.Fatal(err)
	}
	id := startLogin(t, e, map[string]string{"account": "acct-alice"})
	if !reflect.DeepEqual(f.startedFor, []string{"acct-alice"}) {
		t.Fatalf("started for %q", f.startedFor)
	}
	code, body := e.do(t, "POST", "/api/bridge/logins/"+id+"/wait", nil)
	var a bridgeAccountOut
	if err := json.Unmarshal(body, &a); err != nil || code != http.StatusOK {
		t.Fatalf("wait: %d %s", code, body)
	}
	if a.ID != "acct-alice" || a.Label != "Main" || a.Status != agbridge.StatusReady {
		t.Fatalf("item %s", body)
	}
	if rows := bridgeRows(t, e); len(rows) != 1 || rows[0].Label != "Main" {
		t.Fatalf("rows %v", rows)
	}
	code, body = e.do(t, "POST", "/api/bridge/logins", map[string]string{"account": "nobody"})
	if code != http.StatusNotFound {
		t.Fatalf("unknown account: %d %s", code, body)
	}
}

func TestBridgeLoginErrors(t *testing.T) {
	logs := captureLog(t)
	const leak = "invalid_grant refresh_token=zzz"
	for _, tc := range []struct {
		name string
		err  error
		code int
		want string
	}{
		{"timeout", agbridge.ErrLoginTimeout, 408, "Sign-in timed out after 5 minutes."},
		{"cancelled", fmt.Errorf("login: %w", agbridge.ErrLoginCancelled), 409, "Sign-in was cancelled."},
		{"rejected", agbridge.ErrLoginRejected, 502, "Google did not accept that sign-in. Try again."},
		{"other account", &agbridge.OtherAccountError{Email: "bob@example.com"}, 409,
			"You signed in as bob@example.com. Sign in with the account you are replacing."},
		{"wrapped other account", fmt.Errorf("wait: %w", &agbridge.OtherAccountError{Email: "Bob.B@Example.org"}), 409,
			"You signed in as Bob.B@Example.org. Sign in with the account you are replacing."},
		{"unknown login", agbridge.ErrUnknownLogin, 404, "not found"},
		{"other error", errors.New(leak), 502, "Google did not accept that sign-in. Try again."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeBridge{accounts: []agbridge.Account{alice()}, waitAs: alice(), waitErr: tc.err}
			e := bridgeEnv(t, f)
			if err := e.st.AddBridgeAccount(context.Background(), "acct-alice", "Main"); err != nil {
				t.Fatal(err)
			}
			id := startLogin(t, e, map[string]string{"account": "acct-alice"})
			code, out := e.do(t, "POST", "/api/bridge/logins/"+id+"/wait", nil)
			if code != tc.code || errorText(t, out) != tc.want {
				t.Fatalf("%d %s, want %d %q", code, out, tc.code, tc.want)
			}
			if rows := bridgeRows(t, e); len(rows) != 1 || rows[0].Label != "Main" {
				t.Fatalf("store rows %v", rows)
			}
		})
	}
	t.Run("busy", func(t *testing.T) {
		f := &fakeBridge{startErr: agbridge.ErrLoginBusy}
		e := bridgeEnv(t, f)
		code, out := e.do(t, "POST", "/api/bridge/logins", map[string]string{"label": "Main"})
		if code != 409 || errorText(t, out) != "Another sign-in is already waiting." {
			t.Fatalf("%d %s", code, out)
		}
	})
	t.Run("start failed", func(t *testing.T) {
		f := &fakeBridge{startErr: errors.New(leak)}
		e := bridgeEnv(t, f)
		code, out := e.do(t, "POST", "/api/bridge/logins", map[string]string{"label": "Main"})
		if code != 500 || errorText(t, out) != "Could not start the sign-in." {
			t.Fatalf("%d %s", code, out)
		}
	})
	t.Run("unknown wait", func(t *testing.T) {
		e := bridgeEnv(t, &fakeBridge{})
		code, out := e.do(t, "POST", "/api/bridge/logins/nope/wait", nil)
		if code != 404 || errorText(t, out) != "not found" {
			t.Fatalf("%d %s", code, out)
		}
	})
	t.Run("refresh", func(t *testing.T) {
		e := bridgeEnv(t, &fakeBridge{refreshErr: errors.New(leak)})
		code, out := e.do(t, "POST", "/api/bridge/accounts/refresh", nil)
		if code != 502 || errorText(t, out) != "Could not refresh Google quota." {
			t.Fatalf("%d %s", code, out)
		}
		code, out = e.do(t, "POST", "/api/bridge/accounts/refresh?auto=1", nil)
		if code != 502 || errorText(t, out) != "Could not refresh Google quota." {
			t.Fatalf("auto: %d %s", code, out)
		}
		e = bridgeEnv(t, &fakeBridge{})
		if code, out := e.do(t, "POST", "/api/bridge/accounts/refresh", nil); code != http.StatusNoContent {
			t.Fatalf("refresh: %d %s", code, out)
		}
	})
	if hasSecret([]byte(logs.String())) {
		t.Fatalf("secret in log: %s", logs.String())
	}
}

// The Quota page's timer (?auto=1) reloads without lifting a verification
// block; the Refresh button lifts it.
func TestBridgeRefreshAutoKeepsBlocks(t *testing.T) {
	f := &fakeBridge{}
	e := bridgeEnv(t, f)
	for _, path := range []string{"/api/bridge/accounts/refresh?auto=1", "/api/bridge/accounts/refresh"} {
		if code, out := e.do(t, "POST", path, nil); code != http.StatusNoContent {
			t.Fatalf("%s: %d %s", path, code, out)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.refreshes, []string{"reload", "refresh"}) {
		t.Fatalf("calls: %v", f.refreshes)
	}
}

func TestBridgeLoginCodeAndCancel(t *testing.T) {
	f := &fakeBridge{waitAs: alice()}
	e := bridgeEnv(t, f)
	id := startLogin(t, e, map[string]string{"label": "Main"})
	landing := "http://127.0.0.1:51121/oauth-callback?state=s-" + id + "&code=4/abc"
	code, body := e.do(t, "POST", "/api/bridge/logins/"+id+"/code", map[string]string{"url": landing})
	if code != http.StatusNoContent || !reflect.DeepEqual(f.codes, []string{landing}) {
		t.Fatalf("code: %d %s %q", code, body, f.codes)
	}
	f.mu.Lock()
	f.codeErr = fmt.Errorf("paste: %w", agbridge.ErrStateMismatch)
	f.mu.Unlock()
	code, body = e.do(t, "POST", "/api/bridge/logins/"+id+"/code", map[string]string{"url": landing})
	if code != 400 || errorText(t, body) != "That address is from another sign-in. Use the newest one." {
		t.Fatalf("state mismatch: %d %s", code, body)
	}
	if code, body := e.do(t, "POST", "/api/bridge/logins/nope/code", map[string]string{"url": landing}); code != 404 {
		t.Fatalf("unknown code: %d %s", code, body)
	}

	// Cancel while the UI waits: the wait answers 409, the cancel 204.
	f.mu.Lock()
	f.waitBlock, f.waitStarted = true, make(chan struct{})
	started := f.waitStarted
	f.mu.Unlock()
	type result struct {
		code int
		body []byte
	}
	waited := make(chan result, 1)
	go func() {
		res, err := http.Post(e.ts.URL+"/api/bridge/logins/"+id+"/wait", "application/json", nil)
		if err != nil {
			waited <- result{}
			return
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		waited <- result{res.StatusCode, b}
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("wait never started")
	}
	if code, body := e.do(t, "DELETE", "/api/bridge/logins/"+id, nil); code != http.StatusNoContent {
		t.Fatalf("cancel: %d %s", code, body)
	}
	var r result
	select {
	case r = <-waited:
	case <-time.After(5 * time.Second):
		t.Fatal("wait did not end after cancel")
	}
	if r.code != http.StatusConflict || errorText(t, r.body) != "Sign-in was cancelled." {
		t.Fatalf("wait after cancel: %d %s", r.code, r.body)
	}
	if !reflect.DeepEqual(f.cancelled, []string{id}) {
		t.Fatalf("cancelled %q", f.cancelled)
	}
	if code, body := e.do(t, "DELETE", "/api/bridge/logins/"+id, nil); code != http.StatusNotFound {
		t.Fatalf("cancel again: %d %s", code, body)
	}
	if rows := bridgeRows(t, e); len(rows) != 0 {
		t.Fatalf("store rows %v", rows)
	}
}

func TestBridgeWaitClientLeft(t *testing.T) {
	f := &fakeBridge{waitAs: alice(), waitBlock: true, waitStarted: make(chan struct{})}
	e := bridgeEnv(t, f)
	id := startLogin(t, e, map[string]string{"label": "Main"})
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest("POST", "/api/bridge/logins/"+id+"/wait", nil).WithContext(ctx)
	req.Host = "127.0.0.1:7878"
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		e.srv.Handler().ServeHTTP(rec, req)
		close(done)
	}()
	select {
	case <-f.waitStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("wait never started")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not return after the client left")
	}
	if len(f.Accounts()) != 0 {
		t.Fatalf("added after the client left: %v", f.Accounts())
	}
	if rows := bridgeRows(t, e); len(rows) != 0 {
		t.Fatalf("store rows %v", rows)
	}
}

func TestBridgeOldRoutesGone(t *testing.T) {
	f := &fakeBridge{accounts: []agbridge.Account{alice()}, waitAs: alice()}
	e := bridgeEnv(t, f)
	if code, body := e.do(t, "POST", "/api/bridge/accounts", map[string]string{"label": "Main"}); code != http.StatusMethodNotAllowed {
		t.Fatalf("POST accounts: %d %s", code, body)
	}
	if code, body := e.do(t, "POST", "/api/bridge/accounts/acct-alice/signin", nil); code < 400 {
		t.Fatalf("POST signin: %d %s", code, body)
	}
	if rows := bridgeRows(t, e); len(rows) != 0 {
		t.Fatalf("store rows %v", rows)
	}
}

func TestBridgeOrderPushed(t *testing.T) {
	bob := agbridge.Account{ID: "acct-bob", Email: "bob@example.com", Status: agbridge.StatusReady}
	f := &fakeBridge{accounts: []agbridge.Account{alice(), bob}}
	e := bridgeEnv(t, f)
	ctx := context.Background()
	e.st.AddBridgeAccount(ctx, "acct-alice", "Alice")
	e.st.AddBridgeAccount(ctx, "acct-bob", "Bob")

	code, body := e.do(t, "PUT", "/api/bridge/accounts/order", map[string]any{"ids": []string{"acct-bob", "acct-alice"}})
	if code != http.StatusNoContent {
		t.Fatalf("order: %d %s", code, body)
	}
	if got := f.lastOrder(); !reflect.DeepEqual(got, []string{"acct-bob", "acct-alice"}) {
		t.Fatalf("pushed %v", got)
	}
	code, body = e.do(t, "PUT", "/api/bridge/accounts/order", map[string]any{"ids": []string{"acct-bob"}})
	if code != 400 {
		t.Fatalf("bad order: %d %s", code, body)
	}

	f.mu.Lock()
	f.orders = nil
	f.mu.Unlock()
	code, body = e.do(t, "PATCH", "/api/bridge/accounts/acct-alice", map[string]string{"label": " Work "})
	if code != http.StatusNoContent {
		t.Fatalf("rename: %d %s", code, body)
	}
	if got := f.lastOrder(); !reflect.DeepEqual(got, []string{"acct-bob", "acct-alice"}) {
		t.Fatalf("pushed after rename %v", got)
	}
	rows := bridgeRows(t, e)
	if rows[1].Label != "Work" {
		t.Fatalf("rows %v", rows)
	}
	if code, body := e.do(t, "PATCH", "/api/bridge/accounts/nobody", map[string]string{"label": "X"}); code != 404 {
		t.Fatalf("rename unknown: %d %s", code, body)
	}
	if code, body := e.do(t, "PATCH", "/api/bridge/accounts/acct-alice", map[string]string{"label": " "}); code != 400 {
		t.Fatalf("rename empty: %d %s", code, body)
	}

	// The list follows the store order.
	code, body = e.do(t, "GET", "/api/bridge/accounts", nil)
	var list []bridgeAccountOut
	json.Unmarshal(body, &list)
	if code != 200 || len(list) != 2 || list[0].ID != "acct-bob" || list[1].Label != "Work" {
		t.Fatalf("list %d %s", code, body)
	}
}

func TestBridgeDelete(t *testing.T) {
	f := &fakeBridge{accounts: []agbridge.Account{alice()}}
	e := bridgeEnv(t, f)
	ctx := context.Background()
	e.st.AddBridgeAccount(ctx, "acct-alice", "Alice")
	e.st.AddBridgeAccount(ctx, "stale", "Stale")

	if code, body := e.do(t, "DELETE", "/api/bridge/accounts/acct-alice", nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", code, body)
	}
	if len(f.deleted) != 1 || len(f.Accounts()) != 0 {
		t.Fatalf("bridge not deleted: %v", f.Accounts())
	}
	if rows := bridgeRows(t, e); len(rows) != 1 || rows[0].ID != "stale" {
		t.Fatalf("rows %v", rows)
	}
	if got := f.lastOrder(); !reflect.DeepEqual(got, []string{"stale"}) {
		t.Fatalf("order %v", got)
	}
	// A row the bridge no longer has still goes.
	if code, body := e.do(t, "DELETE", "/api/bridge/accounts/stale", nil); code != http.StatusNoContent {
		t.Fatalf("delete stale: %d %s", code, body)
	}
	if rows := bridgeRows(t, e); len(rows) != 0 {
		t.Fatalf("rows %v", rows)
	}
	code, body := e.do(t, "DELETE", "/api/bridge/accounts/nobody", nil)
	if code != http.StatusNotFound || errorText(t, body) != "not found" {
		t.Fatalf("delete unknown: %d %s", code, body)
	}
	// A failing file removal keeps the row and says nothing of the cause.
	f.mu.Lock()
	f.accounts = []agbridge.Account{alice()}
	f.deleteErr = errors.New("remove /secret/path: gsb permission denied")
	f.mu.Unlock()
	e.st.AddBridgeAccount(ctx, "acct-alice", "Alice")
	code, body = e.do(t, "DELETE", "/api/bridge/accounts/acct-alice", nil)
	if code != http.StatusInternalServerError || bytes.Contains(body, []byte("gsb")) {
		t.Fatalf("failed delete: %d %s", code, body)
	}
	if rows := bridgeRows(t, e); len(rows) != 1 {
		t.Fatalf("rows %v", rows)
	}
}

func TestBridgeListAddsMissingRows(t *testing.T) {
	f := &fakeBridge{accounts: []agbridge.Account{alice()}}
	e := bridgeEnv(t, f)
	e.st.AddBridgeAccount(context.Background(), "orphan", "Old")
	code, body := e.do(t, "GET", "/api/bridge/accounts", nil)
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	var list []bridgeAccountOut
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != "orphan" || list[0].Status != agbridge.StatusNeedsSignIn || list[0].Models == nil || list[0].Quota == nil ||
		list[1].ID != "acct-alice" || list[1].Label != "alice@example.com" {
		t.Fatalf("list %s", body)
	}
	rows := bridgeRows(t, e)
	if len(rows) != 2 || rows[1].ID != "acct-alice" || rows[1].Label != "alice@example.com" {
		t.Fatalf("rows %v", rows)
	}
	if got := f.lastOrder(); !reflect.DeepEqual(got, []string{"orphan", "acct-alice"}) {
		t.Fatalf("order %v", got)
	}
}

func TestBridgeMountedOnHandler(t *testing.T) {
	f := &fakeBridge{}
	e := bridgeEnv(t, f)
	// What the local Codex process sends: no Origin, no Sec-Fetch-Site.
	req, _ := http.NewRequest("POST", e.ts.URL+"/bridge/v1/chat/completions", strings.NewReader(`{"model":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer test-bridge-key")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || string(out) != "bridge-ok POST /bridge/v1/chat/completions" {
		t.Fatalf("%d %s", res.StatusCode, out)
	}
	if f.hits != 1 || f.gotAuth != "Bearer test-bridge-key" {
		t.Fatalf("hits %d auth %q", f.hits, f.gotAuth)
	}
	if code, body := e.do(t, "GET", "/bridge/v1/models", nil); code != 200 || !strings.Contains(string(body), "bridge-ok GET") {
		t.Fatalf("GET models: %d %s", code, body)
	}

	// A browser page elsewhere, and a foreign Host, are still refused.
	req = httptest.NewRequest("POST", "/bridge/v1/chat/completions", strings.NewReader(`{}`))
	req.Host = "127.0.0.1:7878"
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site POST: %d", rec.Code)
	}
	req = httptest.NewRequest("POST", "/bridge/v1/chat/completions", strings.NewReader(`{}`))
	req.Host = "evil.example:7878"
	rec = httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign host: %d", rec.Code)
	}
	if f.hits != 2 {
		t.Fatalf("hits %d", f.hits)
	}
}

func TestBridgeBaseUsesListener(t *testing.T) {
	s := New(Config{})
	defer s.Close()
	if got := s.bridgeBase(); got != "" {
		t.Fatalf("before SetAddr: %q", got)
	}
	s.SetAddr("127.0.0.1:51234")
	if got := s.bridgeBase(); got != "http://127.0.0.1:51234/bridge" {
		t.Fatalf("base %q", got)
	}
}

func TestBridgeNilIs503(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/bridge/accounts"},
		{"POST", "/api/bridge/logins"},
		{"POST", "/api/bridge/logins/x/wait"},
		{"POST", "/api/bridge/logins/x/code"},
		{"DELETE", "/api/bridge/logins/x"},
		{"PATCH", "/api/bridge/accounts/x"},
		{"PUT", "/api/bridge/accounts/order"},
		{"DELETE", "/api/bridge/accounts/x"},
		{"POST", "/api/bridge/accounts/refresh"},
		{"GET", "/bridge/v1/models"},
		{"POST", "/bridge/v1/chat/completions"},
	} {
		code, body := e.do(t, c.method, c.path, map[string]string{"label": "x"})
		if code != http.StatusServiceUnavailable || errorText(t, body) != "The Antigravity bridge is not running." {
			t.Fatalf("%s %s: %d %s", c.method, c.path, code, body)
		}
	}
}

// fakeCodex puts an executable codex on PATH and a private CODEX_HOME.
func fakeCodex(t *testing.T) {
	t.Helper()
	needsSh(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/bin:/usr/bin")
	t.Setenv("CODEX_HOME", t.TempDir())
}

func TestLaunchForBridgeErrors(t *testing.T) {
	fakeCodex(t)
	prof := store.AgentProfile{AgentID: "gemini-bridge", Model: "gemini-3-pro"}
	check := func(s *Server, p store.AgentProfile, want string) {
		t.Helper()
		_, err := s.launchFor(p, "halo")
		if err == nil || err.Error() != want {
			t.Fatalf("got %v want %q", err, want)
		}
	}
	// No bridge, even with a LaunchOverride.
	e := newEnvWith(t, func(c *Config) {
		c.LaunchOverride = func(store.AgentProfile, string) agent.Launch { return agent.Launch{Argv: []string{"x"}} }
	})
	check(e.srv, prof, "The Antigravity bridge is not running.")

	f := &fakeBridge{}
	e = bridgeEnv(t, f)
	e.srv.SetAddr("127.0.0.1:7878")
	check(e.srv, prof, "Add a Google account on the Quota page first.")
	f.accounts = []agbridge.Account{alice()}
	check(e.srv, store.AgentProfile{AgentID: "gemini-bridge"}, "Pick a model for this profile.")
	f.models = []agbridge.Model{{ID: "gemini-3-flash"}}
	check(e.srv, prof, "No Google account can use gemini-3-pro. Pick another model or add an account that has it.")
}

// Turned-off accounts are named as such, not described as signed out or
// missing.
func TestLaunchForBridgeTurnedOff(t *testing.T) {
	fakeCodex(t)
	prof := store.AgentProfile{AgentID: "gemini-bridge", Model: "gemini-3-pro"}
	off, other := alice(), alice()
	off.Status = agbridge.StatusDisabled
	other.ID, other.Models = "acct-other", []string{"gemini-3-flash"}

	// Every account is off.
	f := &fakeBridge{accounts: []agbridge.Account{off}}
	e := bridgeEnv(t, f)
	e.srv.SetAddr("127.0.0.1:7878")
	_, err := e.srv.launchFor(prof, "halo")
	if err == nil || err.Error() != "Every Google account is turned off. Turn one on in the Quota page." {
		t.Fatalf("all off: %v", err)
	}

	// The only account with the model is off while another is usable.
	f.mu.Lock()
	f.accounts = []agbridge.Account{off, other}
	f.models = []agbridge.Model{{ID: "gemini-3-flash"}}
	f.mu.Unlock()
	_, err = e.srv.launchFor(prof, "halo")
	if err == nil || err.Error() != "The Google account that can use gemini-3-pro is turned off. Turn it on in the Quota page, or pick another model." {
		t.Fatalf("model off: %v", err)
	}
}

// While no model list is known yet (Google did not answer the first read),
// the bridge decides per request, so the launch goes ahead with the default
// context window.
func TestLaunchForBridgeModelsUnknown(t *testing.T) {
	fakeCodex(t)
	f := &fakeBridge{accounts: []agbridge.Account{alice()}}
	e := bridgeEnv(t, f)
	e.srv.SetAddr("127.0.0.1:7878")
	l, err := e.srv.launchFor(store.AgentProfile{AgentID: "gemini-bridge", Model: "gemini-3-pro"}, "halo")
	if err != nil {
		t.Fatal(err)
	}
	argv := strings.Join(l.Argv, "\x00")
	if !strings.Contains(argv, `model="gemini-3-pro"`) || !strings.Contains(argv, "-c\x00model_context_window=1000000\x00") {
		t.Fatalf("argv %q", l.Argv)
	}
}

// With no usable account at all (every one needs sign-in or is blocked),
// there is nothing to fall back on: the launch stops and says what to do. A
// resting account is usable, so it still gets the fallback.
func TestLaunchForBridgeNoUsableAccount(t *testing.T) {
	fakeCodex(t)
	stale, blocked, setup := alice(), alice(), alice()
	stale.ID, stale.Status, stale.Models = "acct-stale", agbridge.StatusNeedsSignIn, nil
	blocked.ID, blocked.Status, blocked.Models = "acct-blocked", agbridge.StatusBlocked, nil
	setup.ID, setup.Status, setup.Models = "acct-setup", agbridge.StatusBlocked, nil
	f := &fakeBridge{accounts: []agbridge.Account{stale, blocked, setup}}
	e := bridgeEnv(t, f)
	e.srv.SetAddr("127.0.0.1:7878")
	prof := store.AgentProfile{AgentID: "gemini-bridge", Model: "gemini-3-pro"}
	_, err := e.srv.launchFor(prof, "halo")
	if err == nil || err.Error() != "No Google account is ready. Sign in again on the Quota page." {
		t.Fatalf("got %v", err)
	}

	resting := alice()
	resting.ID, resting.Status, resting.Models = "acct-resting", agbridge.StatusResting, nil
	f.mu.Lock()
	f.accounts = append(f.accounts, resting)
	f.mu.Unlock()
	if _, err := e.srv.launchFor(prof, "halo"); err != nil {
		t.Fatalf("resting account: %v", err)
	}
}

func TestLaunchForBridgeArgv(t *testing.T) {
	fakeCodex(t)
	f := &fakeBridge{accounts: []agbridge.Account{alice()}, models: []agbridge.Model{{ID: "gemini-3-pro", Label: "Gemini 3 Pro"}}}
	e := bridgeEnv(t, f)
	e.srv.SetAddr("127.0.0.1:7878")
	l, err := e.srv.launchFor(store.AgentProfile{AgentID: "gemini-bridge", Model: "gemini-3-pro", ExtraArgs: []string{"--foo"}}, "halo")
	if err != nil {
		t.Fatal(err)
	}
	argv := strings.Join(l.Argv, "\x00")
	if !strings.Contains(argv, `base_url="http://127.0.0.1:7878/bridge/v1"`) || !strings.Contains(argv, `model="gemini-3-pro"`) {
		t.Fatalf("argv %q", l.Argv)
	}
	if bi, fi := strings.Index(argv, "model_providers."), strings.Index(argv, "--foo"); bi < 0 || fi < bi {
		t.Fatalf("bridge args must come before profile args: %q", l.Argv)
	}
	if l.Argv[len(l.Argv)-1] != "halo" {
		t.Fatalf("argv %q", l.Argv)
	}
	if !slices.Contains(l.Env, "OPENACE_BRIDGE_KEY=test-bridge-key") {
		t.Fatalf("env %q", l.Env)
	}
	// A model without a known context window gets 1000000.
	if !strings.Contains(argv, "-c\x00model_context_window=1000000\x00") {
		t.Fatalf("context window: %q", l.Argv)
	}
	// The key reaches Codex only through its environment.
	if strings.Contains(argv, "test-bridge-key") {
		t.Fatalf("key in argv: %q", l.Argv)
	}
	for name, content := range l.Files {
		if strings.Contains(string(content), "test-bridge-key") {
			t.Fatalf("key in launch file %s", name)
		}
	}

	// The chosen model's context window is passed on.
	f.mu.Lock()
	f.models = []agbridge.Model{{ID: "gemini-3-pro", Label: "Gemini 3 Pro", ContextWindow: 250000}, {ID: "claude-x", ContextWindow: 64000}}
	f.mu.Unlock()
	l, err = e.srv.launchFor(store.AgentProfile{AgentID: "gemini-bridge", Model: "gemini-3-pro"}, "halo")
	if err != nil {
		t.Fatal(err)
	}
	argv = strings.Join(l.Argv, "\x00")
	if !strings.Contains(argv, "-c\x00model_context_window=250000\x00") || strings.Contains(argv, "1000000") {
		t.Fatalf("context window: %q", l.Argv)
	}
}

func TestAgentModelsBridge(t *testing.T) {
	f := &fakeBridge{models: []agbridge.Model{{ID: "gemini-3-pro", Label: "Gemini 3 Pro"}, {ID: "gemini-3-flash", Label: "Flash"}}}
	e := bridgeEnv(t, f)
	code, body := e.do(t, "GET", "/api/agents/gemini-bridge/models", nil)
	var r struct {
		Models []map[string]string `json:"models"`
		Source string              `json:"source"`
		Error  string              `json:"error"`
	}
	if err := json.Unmarshal(body, &r); err != nil || code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if r.Source != "bridge" || len(r.Models) != 2 || r.Models[0]["id"] != "gemini-3-pro" || r.Models[0]["label"] != "Gemini 3 Pro" || r.Error != "" {
		t.Fatalf("%s", body)
	}
	// No bridge: empty list, source bridge, no crash.
	e = newEnv(t)
	code, body = e.do(t, "GET", "/api/agents/gemini-bridge/models", nil)
	if code != 200 || !strings.Contains(string(body), `"models":[]`) {
		t.Fatalf("%d %s", code, body)
	}
}

func TestListAgentsBridgeNote(t *testing.T) {
	fakeCodex(t)
	f := &fakeBridge{}
	e := bridgeEnv(t, f)
	notes := func() map[string]string {
		_, body := e.do(t, "GET", "/api/agents", nil)
		var list []struct {
			ID, Note  string
			Installed bool
		}
		if err := json.Unmarshal(body, &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, a := range list {
			out[a.ID] = a.Note
		}
		return out
	}
	n := notes()
	if n["gemini-bridge"] != "Add a Google account to use this agent." || n["codex"] != "" {
		t.Fatalf("%v", n)
	}
	f.accounts = []agbridge.Account{alice()}
	if n = notes(); n["gemini-bridge"] != "" {
		t.Fatalf("%v", n)
	}
}

func TestLaunchForBridgeUnsetAddr(t *testing.T) {
	fakeCodex(t)
	f := &fakeBridge{accounts: []agbridge.Account{alice()}, models: []agbridge.Model{{ID: "gemini-3-pro"}}}
	e := bridgeEnv(t, f) // SetAddr not called
	_, err := e.srv.launchFor(store.AgentProfile{AgentID: "gemini-bridge", Model: "gemini-3-pro"}, "halo")
	if err == nil || err.Error() != "The Antigravity bridge is not running." {
		t.Fatalf("got %v", err)
	}
}

func TestLaunchForBridgeOverride(t *testing.T) {
	override := func(store.AgentProfile, string) agent.Launch {
		return agent.Launch{Argv: []string{"fake-agent"}, Env: []string{"A=1"}}
	}
	prof := store.AgentProfile{AgentID: "gemini-bridge", Model: "gemini-3-pro"}
	e := newEnvWith(t, func(c *Config) { c.LaunchOverride = override })
	if _, err := e.srv.launchFor(prof, "halo"); err == nil || err.Error() != "The Antigravity bridge is not running." {
		t.Fatalf("got %v", err)
	}
	f := &fakeBridge{accounts: []agbridge.Account{alice()}, models: []agbridge.Model{{ID: "gemini-3-pro"}}}
	e = newEnvWith(t, func(c *Config) { c.LaunchOverride = override; c.Bridge = f })
	e.srv.SetAddr("127.0.0.1:7878")
	l, err := e.srv.launchFor(prof, "halo")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(l.Argv, []string{"fake-agent"}) || !slices.Contains(l.Env, "A=1") || !slices.Contains(l.Env, "OPENACE_BRIDGE_KEY=test-bridge-key") {
		t.Fatalf("got %+v", l)
	}
}

// bridgeProdEnv is a server with a fake bridge on a known address, task
// sessions running "sleep 30", and a gemini-bridge profile on gemini-3-pro.
func bridgeProdEnv(t *testing.T, f *fakeBridge) (*testEnv, string) {
	t.Helper()
	needsSh(t)
	e := newEnvWith(t, func(c *Config) {
		c.Bridge = f
		c.LaunchOverride = func(store.AgentProfile, string) agent.Launch {
			return agent.Launch{Argv: []string{"/bin/sh", "-c", "sleep 30"}}
		}
	})
	e.srv.SetAddr("127.0.0.1:7878")
	prof, err := e.st.CreateProfile(context.Background(), store.AgentProfile{Name: "gb", AgentID: "gemini-bridge", Model: "gemini-3-pro"})
	if err != nil {
		t.Fatal(err)
	}
	return e, prof.ID
}

func TestBridgeTaskNoAccountsNeedsYou(t *testing.T) {
	f := &fakeBridge{models: []agbridge.Model{{ID: "gemini-3-pro"}}}
	e, gb := bridgeProdEnv(t, f)
	p := e.createProduction(t, gb, e.profile(t, "codex"))
	var res string
	for _, tk := range p.Tasks {
		if tk["stageId"] == "research" {
			res = tk["id"].(string)
		}
	}
	got := e.waitStatus(t, res, "needs_you")
	if got["note"] != "couldn't start the session: Add a Google account on the Quota page first." {
		t.Fatalf("%v", got)
	}
	if _, ok := got["waitUntil"]; ok {
		t.Fatalf("waitUntil set: %v", got)
	}
}

func TestBridgeTaskWaitsForQuota(t *testing.T) {
	// In the future, so the engine keeps the bridge's time instead of its fallback.
	at := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	f := &fakeBridge{accounts: []agbridge.Account{alice()}, models: []agbridge.Model{{ID: "gemini-3-pro"}}}
	f.setWait(at, true)
	e, gb := bridgeProdEnv(t, f)
	p := e.createProduction(t, gb, e.profile(t, "codex"))
	var res string
	for _, tk := range p.Tasks {
		if tk["stageId"] == "research" {
			res = tk["id"].(string)
		}
	}
	got := e.waitStatus(t, res, "waiting_quota")
	if got["waitUntil"] != at.Format(time.RFC3339) || got["sessionId"] != "" || got["column"] != "antre" {
		t.Fatalf("%v", got)
	}
	f.mu.Lock()
	asked := slices.Clone(f.waitAsked)
	f.mu.Unlock()
	if !slices.Contains(asked, "gemini-3-pro") {
		t.Fatalf("asked %q", asked)
	}
	// A codex profile never asks the bridge.
	if _, ok := e.srv.quotaWait(store.Task{ProfileID: e.profile(t, "codex")}); ok {
		t.Fatal("codex profile waits")
	}
}

func TestBridgeQuotaNote(t *testing.T) {
	f := &fakeBridge{}
	e, gb := bridgeProdEnv(t, f)
	task := store.Task{ProfileID: gb}
	if n := e.srv.quotaNote(task); n != "" {
		t.Fatalf("no accounts: %q", n)
	}
	f.setAccounts(agbridge.Account{ID: "a", Status: agbridge.StatusNeedsSignIn},
		agbridge.Account{ID: "b", Status: agbridge.StatusBlocked, Reason: "restricted by Google"})
	if n := e.srv.quotaNote(task); n != "Needs sign-in" {
		t.Fatalf("%q", n)
	}
	f.setAccounts(agbridge.Account{ID: "b", Status: agbridge.StatusBlocked, Reason: "restricted by Google"},
		agbridge.Account{ID: "a", Status: agbridge.StatusNeedsSignIn, Reason: "Google rejected the saved sign-in"})
	if n := e.srv.quotaNote(task); n != "restricted by Google" {
		t.Fatalf("%q", n)
	}
	f.setAccounts(agbridge.Account{ID: "a", Status: agbridge.StatusNeedsSignIn}, alice())
	if n := e.srv.quotaNote(task); n != "" {
		t.Fatalf("one ready account: %q", n)
	}
	f.setAccounts(agbridge.Account{ID: "a", Status: agbridge.StatusDisabled, Reason: "Turned off"},
		agbridge.Account{ID: "b", Status: agbridge.StatusNeedsSignIn})
	if n := e.srv.quotaNote(task); n != "Turned off" {
		t.Fatalf("all unusable, first turned off: %q", n)
	}
	f.setAccounts(agbridge.Account{ID: "a", Status: agbridge.StatusDisabled}, agbridge.Account{ID: "b", Status: agbridge.StatusDisabled})
	if n := e.srv.quotaNote(task); n != "Turned off" {
		t.Fatalf("disabled without a reason: %q", n)
	}
	f.setAccounts(agbridge.Account{ID: "a", Status: agbridge.StatusDisabled, Reason: "Turned off"}, alice())
	if n := e.srv.quotaNote(task); n != "" {
		t.Fatalf("one ready account beside a disabled one: %q", n)
	}
	f.setAccounts(agbridge.Account{ID: "a", Status: agbridge.StatusNeedsSignIn})
	if n := e.srv.quotaNote(store.Task{ProfileID: e.profile(t, "codex")}); n != "" {
		t.Fatalf("codex profile: %q", n)
	}
}

func TestTaskJSONWaitUntil(t *testing.T) {
	e := newEnv(t)
	w := time.Date(2026, 11, 28, 10, 52, 0, 0, time.UTC)
	b, err := json.Marshal(e.srv.taskJSON(store.Task{ID: "t", Status: "waiting_quota", WaitUntil: &w}))
	if err != nil || !strings.Contains(string(b), `"waitUntil":"2026-11-28T10:52:00Z"`) {
		t.Fatalf("%v %s", err, b)
	}
	b, _ = json.Marshal(e.srv.taskJSON(store.Task{ID: "t", Status: "queued"}))
	if strings.Contains(string(b), "waitUntil") {
		t.Fatalf("%s", b)
	}
}

func TestBridgeAccountSwitch(t *testing.T) {
	bob := agbridge.Account{ID: "acct-bob", Email: "bob@example.com", Status: agbridge.StatusReady}
	at := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	a := alice()
	a.LastRefreshed = &at
	a.Cooldowns = []agbridge.Cooldown{{Model: "gemini-4-neon", Until: at.Add(time.Hour)}}
	f := &fakeBridge{accounts: []agbridge.Account{a, bob}}
	e := bridgeEnv(t, f)
	ctx := context.Background()
	e.st.AddBridgeAccount(ctx, "acct-alice", "Alice")
	e.st.AddBridgeAccount(ctx, "acct-bob", "Bob")

	code, body := e.do(t, "PATCH", "/api/bridge/accounts/acct-alice", map[string]any{"enabled": false})
	if code != http.StatusNoContent {
		t.Fatalf("off: %d %s", code, body)
	}
	if got := f.lastDisabled(); !reflect.DeepEqual(got, []string{"acct-alice"}) {
		t.Fatalf("pushed %v", got)
	}
	code, body = e.do(t, "GET", "/api/bridge/accounts", nil)
	var list []bridgeAccountOut
	if err := json.Unmarshal(body, &list); err != nil || code != 200 || len(list) != 2 {
		t.Fatalf("list %d %s", code, body)
	}
	if list[0].Enabled || !list[1].Enabled {
		t.Fatalf("enabled %s", body)
	}
	if list[0].LastRefreshedAt == nil || *list[0].LastRefreshedAt != "2026-11-28T09:00:00Z" ||
		len(list[0].Cooldowns) != 1 || list[0].Cooldowns[0].Model != "gemini-4-neon" || list[0].Cooldowns[0].Until != "2026-11-28T10:00:00Z" {
		t.Fatalf("refreshed/cooldowns %s", body)
	}
	if list[1].LastRefreshedAt != nil || list[1].Cooldowns == nil {
		t.Fatalf("empty: %s", body)
	}
	if strings.Contains(string(body), "refresh_token") {
		t.Fatalf("secret in %s", body)
	}

	// Label and switch together; the switch goes back on.
	code, body = e.do(t, "PATCH", "/api/bridge/accounts/acct-alice", map[string]any{"label": " Work ", "enabled": true})
	if code != http.StatusNoContent {
		t.Fatalf("both: %d %s", code, body)
	}
	if got := f.lastDisabled(); len(got) != 0 {
		t.Fatalf("pushed %v", got)
	}
	if rows := bridgeRows(t, e); rows[0].Label != "Work" || !rows[0].Enabled {
		t.Fatalf("rows %+v", rows)
	}

	for _, c := range []struct {
		path string
		body any
		want int
	}{
		{"/api/bridge/accounts/acct-alice", map[string]any{}, 400},
		{"/api/bridge/accounts/acct-alice", map[string]any{"label": " "}, 400},
		{"/api/bridge/accounts/nobody", map[string]any{"enabled": false}, 404},
	} {
		if code, body := e.do(t, "PATCH", c.path, c.body); code != c.want {
			t.Fatalf("%s %v: %d %s", c.path, c.body, code, body)
		}
	}
}

func TestBridgeRefreshOne(t *testing.T) {
	f := &fakeBridge{accounts: []agbridge.Account{alice()}}
	e := bridgeEnv(t, f)
	if code, body := e.do(t, "POST", "/api/bridge/accounts/acct-alice/refresh", nil); code != http.StatusNoContent {
		t.Fatalf("refresh: %d %s", code, body)
	}
	if !reflect.DeepEqual(f.refreshedIDs, []string{"acct-alice"}) {
		t.Fatalf("refreshed %v", f.refreshedIDs)
	}
	if code, body := e.do(t, "POST", "/api/bridge/accounts/nobody/refresh", nil); code != 404 {
		t.Fatalf("unknown: %d %s", code, body)
	}
	const leak = "refresh_token=1//secret"
	f.mu.Lock()
	f.refreshOneErr = errors.New(leak)
	f.mu.Unlock()
	code, body := e.do(t, "POST", "/api/bridge/accounts/acct-alice/refresh", nil)
	if code != 502 || errorText(t, body) != errBridgeRefresh || strings.Contains(string(body), "secret") {
		t.Fatalf("failed read: %d %s", code, body)
	}
	e2 := newEnv(t)
	if code, _ := e2.do(t, "POST", "/api/bridge/accounts/x/refresh", nil); code != 503 {
		t.Fatalf("no bridge: %d", code)
	}
}

// Deleting an account resyncs the disabled set, so a turned-off account that
// is signed in again later does not come back turned off.
func TestBridgeDeleteResyncsDisabled(t *testing.T) {
	bob := agbridge.Account{ID: "acct-bob", Email: "bob@example.com", Status: agbridge.StatusReady}
	f := &fakeBridge{accounts: []agbridge.Account{alice(), bob}}
	e := bridgeEnv(t, f)
	ctx := context.Background()
	e.st.AddBridgeAccount(ctx, "acct-alice", "Alice")
	e.st.AddBridgeAccount(ctx, "acct-bob", "Bob")
	for _, id := range []string{"acct-alice", "acct-bob"} {
		if code, body := e.do(t, "PATCH", "/api/bridge/accounts/"+id, map[string]any{"enabled": false}); code != 204 {
			t.Fatalf("off %s: %d %s", id, code, body)
		}
	}
	if got := f.lastDisabled(); !reflect.DeepEqual(got, []string{"acct-alice", "acct-bob"}) {
		t.Fatalf("pushed %v", got)
	}
	if code, body := e.do(t, "DELETE", "/api/bridge/accounts/acct-alice", nil); code != 204 {
		t.Fatalf("delete: %d %s", code, body)
	}
	if got := f.lastDisabled(); !reflect.DeepEqual(got, []string{"acct-bob"}) {
		t.Fatalf("after delete pushed %v", got)
	}
}
