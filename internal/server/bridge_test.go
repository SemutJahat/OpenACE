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

	"openace/internal/agent"
	"openace/internal/gembridge"
	"openace/internal/store"
)

// fakeBridge is a Bridge with no network, browser or gsb behind it.
type fakeBridge struct {
	mu sync.Mutex

	accounts []gembridge.Account
	models   []gembridge.Model

	loginHeader  string
	loginErr     error
	loginWait    bool          // Login waits for its context to end
	loginStarted chan struct{} // closed when a waiting Login starts

	importAs     gembridge.Account // what Import returns (and adds)
	importErr    error
	importForErr error
	refreshErr   error
	deleteErr    error

	imports    int
	importFors int
	headers    []string
	orders     [][]string
	deleted    []string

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

func (f *fakeBridge) Accounts() []gembridge.Account {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]gembridge.Account(nil), f.accounts...)
}

func (f *fakeBridge) Models() []gembridge.Model {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]gembridge.Model(nil), f.models...)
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
func (f *fakeBridge) setAccounts(a ...gembridge.Account) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.accounts = a
}

func (f *fakeBridge) Login(ctx context.Context) (string, error) {
	if f.loginWait {
		if f.loginStarted != nil {
			close(f.loginStarted)
		}
		<-ctx.Done()
		return "", fmt.Errorf("Google sign-in not finished: %w", ctx.Err())
	}
	return f.loginHeader, f.loginErr
}

func (f *fakeBridge) Import(ctx context.Context, h string) (gembridge.Account, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.imports++
	f.headers = append(f.headers, h)
	if f.importErr != nil {
		return gembridge.Account{}, f.importErr
	}
	for i, a := range f.accounts {
		if a.ID == f.importAs.ID {
			f.accounts[i] = f.importAs
			return f.importAs, nil
		}
	}
	f.accounts = append(f.accounts, f.importAs)
	return f.importAs, nil
}

func (f *fakeBridge) ImportFor(ctx context.Context, id, h string) (gembridge.Account, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.importFors++
	f.headers = append(f.headers, h)
	if f.importForErr != nil {
		return gembridge.Account{}, f.importForErr
	}
	for _, a := range f.accounts {
		if a.ID == id {
			a.Status = gembridge.StatusReady
			return a, nil
		}
	}
	return gembridge.Account{}, fmt.Errorf("account %q: %w", id, gembridge.ErrUnknownAccount)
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
	return fmt.Errorf("account %q: %w", id, gembridge.ErrUnknownAccount)
}

func (f *fakeBridge) SetOrder(ids []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.orders = append(f.orders, append([]string(nil), ids...))
}

func (f *fakeBridge) Refresh(ctx context.Context) error { return f.refreshErr }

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
	LastUsedAt *string `json:"lastUsedAt"`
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

func alice() gembridge.Account {
	used := time.Date(2026, 11, 28, 9, 30, 0, 0, time.UTC)
	return gembridge.Account{ID: "acct-alice", Email: "alice@example.com", Status: gembridge.StatusReady,
		Models:   []string{"gemini-3-pro"},
		Quota:    []gembridge.Quota{{Label: "Pro", Remaining: 3, Total: 5, ResetAt: time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)}},
		LastUsed: &used}
}

func TestBridgeAccountsNoCookies(t *testing.T) {
	logs := captureLog(t)
	f := &fakeBridge{loginHeader: "SAPISID=zzz; __Secure-1PSID=zzz", importAs: alice()}
	e := bridgeEnv(t, f)
	evs, unsub := e.srv.events.subscribe()
	defer unsub()

	code, body := e.do(t, "POST", "/api/bridge/accounts", map[string]string{"label": " Main "})
	if code != http.StatusCreated {
		t.Fatalf("add: %d %s", code, body)
	}
	if len(f.headers) != 1 || !strings.Contains(f.headers[0], "SAPISID=zzz") {
		t.Fatalf("import got %q", f.headers)
	}
	var a bridgeAccountOut
	if err := json.Unmarshal(body, &a); err != nil {
		t.Fatal(err)
	}
	if a.ID != "acct-alice" || a.Label != "Main" || a.Email != "alice@example.com" {
		t.Fatalf("account %s", body)
	}
	bodies := [][]byte{body}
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
	if strings.Contains(strings.ToLower(string(body)), "cookie") {
		t.Fatalf("cookie field in %s", body)
	}

	// A failing import whose text carries cookies and a gsb hint.
	f.importErr = errors.New("probe failed for SAPISID=zzz; run gsb --login")
	code, body = e.do(t, "POST", "/api/bridge/accounts", map[string]string{"label": "Other"})
	if code != http.StatusBadGateway {
		t.Fatalf("failed import: %d %s", code, body)
	}
	bodies = append(bodies, body)
	f.importErr = nil
	code, body = e.do(t, "POST", "/api/bridge/accounts/acct-alice/signin", nil)
	if code != 200 {
		t.Fatalf("signin: %d %s", code, body)
	}
	bodies = append(bodies, body)

	for _, b := range bodies {
		if bytes.Contains(b, []byte("zzz")) || bytes.Contains(b, []byte("gsb")) {
			t.Fatalf("secret or gsb text in response %s", b)
		}
	}
	for done := false; !done; {
		select {
		case ev := <-evs:
			if bytes.Contains(ev, []byte("zzz")) {
				t.Fatalf("cookie in event %s", ev)
			}
		default:
			done = true
		}
	}
	if strings.Contains(logs.String(), "zzz") || strings.Contains(logs.String(), "gsb") {
		t.Fatalf("secret in log: %s", logs.String())
	}
}

func TestBridgeAddCancelled(t *testing.T) {
	f := &fakeBridge{loginWait: true, loginStarted: make(chan struct{}), importAs: alice()}
	e := bridgeEnv(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest("POST", "/api/bridge/accounts", strings.NewReader(`{"label":"Main"}`)).WithContext(ctx)
	req.Host = "127.0.0.1:7878"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		e.srv.Handler().ServeHTTP(rec, req)
		close(done)
	}()
	select {
	case <-f.loginStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("login never started")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not return after the client left")
	}
	if f.imports != 0 || f.importFors != 0 {
		t.Fatalf("imported after cancel: %d %d", f.imports, f.importFors)
	}
	if rows := bridgeRows(t, e); len(rows) != 0 {
		t.Fatalf("store rows %v", rows)
	}
}

func TestBridgeAddKnownEmail(t *testing.T) {
	f := &fakeBridge{loginHeader: "SAPISID=x", importAs: alice()}
	e := bridgeEnv(t, f)
	code, body := e.do(t, "POST", "/api/bridge/accounts", map[string]string{"label": "First"})
	if code != http.StatusCreated {
		t.Fatalf("first: %d %s", code, body)
	}
	code, body = e.do(t, "POST", "/api/bridge/accounts", map[string]string{"label": "Second"})
	if code != http.StatusOK {
		t.Fatalf("second: %d %s", code, body)
	}
	var a bridgeAccountOut
	json.Unmarshal(body, &a)
	if a.Label != "First" {
		t.Fatalf("label %q", a.Label)
	}
	rows := bridgeRows(t, e)
	if len(rows) != 1 || rows[0].Label != "First" {
		t.Fatalf("rows %v", rows)
	}
	if got := f.lastOrder(); !reflect.DeepEqual(got, []string{"acct-alice"}) {
		t.Fatalf("order %v", got)
	}
	for _, l := range []string{"", "   ", strings.Repeat("x", 61)} {
		code, body := e.do(t, "POST", "/api/bridge/accounts", map[string]string{"label": l})
		if code != 400 || errorText(t, body) != "Give the account a label." {
			t.Fatalf("label %q: %d %s", l, code, body)
		}
	}
}

func TestBridgeSigninOtherEmail(t *testing.T) {
	f := &fakeBridge{loginHeader: "SAPISID=x", accounts: []gembridge.Account{alice()},
		importForErr: fmt.Errorf("%w: %s", gembridge.ErrOtherAccount, "bob@example.com")}
	e := bridgeEnv(t, f)
	if err := e.st.AddBridgeAccount(context.Background(), "acct-alice", "Main"); err != nil {
		t.Fatal(err)
	}
	code, body := e.do(t, "POST", "/api/bridge/accounts/acct-alice/signin", nil)
	if code != http.StatusConflict {
		t.Fatalf("%d %s", code, body)
	}
	if got := errorText(t, body); got != "That window signed in as another Google account (bob@example.com)." {
		t.Fatalf("message %q", got)
	}
	if f.imports != 0 || len(f.Accounts()) != 1 || f.Accounts()[0].ID != "acct-alice" {
		t.Fatalf("bridge changed: imports %d, %v", f.imports, f.Accounts())
	}
	rows := bridgeRows(t, e)
	if len(rows) != 1 || rows[0].ID != "acct-alice" || rows[0].Label != "Main" {
		t.Fatalf("rows %v", rows)
	}
	code, body = e.do(t, "POST", "/api/bridge/accounts/nobody/signin", nil)
	if code != http.StatusNotFound {
		t.Fatalf("unknown id: %d %s", code, body)
	}
}

func TestBridgeOtherAccountEmail(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("%w: %s", gembridge.ErrOtherAccount, "bob@example.com"), "bob@example.com"},
		{fmt.Errorf("import: %w", fmt.Errorf("%w: %s", gembridge.ErrOtherAccount, "Bob.B@Example.org")), "Bob.B@Example.org"},
		{fmt.Errorf("%w: %s", gembridge.ErrOtherAccount, "unknown email"), ""},
		{fmt.Errorf("%w: %s", gembridge.ErrOtherAccount, "a@b c SAPISID=zzz"), ""},
		{gembridge.ErrOtherAccount, ""},
	} {
		if got := otherAccountEmail(tc.err); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.err, got, tc.want)
		}
	}
	f := &fakeBridge{loginHeader: "SAPISID=x", accounts: []gembridge.Account{alice()},
		importForErr: fmt.Errorf("%w: %s", gembridge.ErrOtherAccount, "unknown email")}
	e := bridgeEnv(t, f)
	code, body := e.do(t, "POST", "/api/bridge/accounts/acct-alice/signin", nil)
	if code != http.StatusConflict || errorText(t, body) != "That window signed in as another Google account." {
		t.Fatalf("%d %s", code, body)
	}
}

func TestBridgeErrorMapping(t *testing.T) {
	logs := captureLog(t)
	const hint = "gsb --login SAPISID=zzz"
	for _, tc := range []struct {
		name string
		edit func(f *fakeBridge)
		path string
		code int
		want string
	}{
		{"no browser", func(f *fakeBridge) { f.loginErr = gembridge.ErrNoBrowser }, "/api/bridge/accounts", 400,
			"Install Google Chrome, Chromium, Brave or Edge to add an account."},
		{"timeout", func(f *fakeBridge) {
			f.loginErr = fmt.Errorf("Google sign-in not finished: %w", context.DeadlineExceeded)
		}, "/api/bridge/accounts", 400, "Sign-in timed out after 5 minutes."},
		{"busy", func(f *fakeBridge) { f.loginErr = gembridge.ErrLoginBusy }, "/api/bridge/accounts", 409,
			"Another sign-in window is already open."},
		{"other login error", func(f *fakeBridge) { f.loginErr = errors.New(hint) }, "/api/bridge/accounts", 502,
			"Google did not accept that sign-in. Try again."},
		{"no session", func(f *fakeBridge) { f.importErr = gembridge.ErrNoSession }, "/api/bridge/accounts", 400,
			"No Google sign-in was found in that window."},
		{"import error", func(f *fakeBridge) { f.importErr = errors.New(hint) }, "/api/bridge/accounts", 502,
			"Google did not accept that sign-in. Try again."},
		{"signin no session", func(f *fakeBridge) { f.importForErr = gembridge.ErrNoSession }, "/api/bridge/accounts/acct-alice/signin", 400,
			"No Google sign-in was found in that window."},
		{"signin timeout", func(f *fakeBridge) {
			f.loginErr = fmt.Errorf("Google sign-in not finished: %w", context.DeadlineExceeded)
		}, "/api/bridge/accounts/acct-alice/signin", 400, "Sign-in timed out after 5 minutes."},
		{"importfor error", func(f *fakeBridge) { f.importForErr = errors.New(hint) }, "/api/bridge/accounts/acct-alice/signin", 502,
			"Google did not accept that sign-in. Try again."},
		{"refresh error", func(f *fakeBridge) { f.refreshErr = errors.New(hint) }, "/api/bridge/accounts/refresh", 502,
			"Could not refresh Google quota."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeBridge{loginHeader: "SAPISID=zzz", importAs: alice(), accounts: []gembridge.Account{alice()}}
			tc.edit(f)
			e := bridgeEnv(t, f)
			code, out := e.do(t, "POST", tc.path, map[string]string{"label": "Main"})
			if code != tc.code || errorText(t, out) != tc.want {
				t.Fatalf("%d %s, want %d %q", code, out, tc.code, tc.want)
			}
			if bytes.Contains(out, []byte("gsb")) || bytes.Contains(out, []byte("zzz")) {
				t.Fatalf("gsb text in %s", out)
			}
			if rows := bridgeRows(t, e); len(rows) != 0 {
				t.Fatalf("store rows %v", rows)
			}
		})
	}
	if strings.Contains(logs.String(), "zzz") || strings.Contains(logs.String(), "gsb") {
		t.Fatalf("secret in log: %s", logs.String())
	}
	f := &fakeBridge{}
	e := bridgeEnv(t, f)
	if code, body := e.do(t, "POST", "/api/bridge/accounts/refresh", nil); code != http.StatusNoContent {
		t.Fatalf("refresh: %d %s", code, body)
	}
}

func TestBridgeOrderPushed(t *testing.T) {
	bob := gembridge.Account{ID: "acct-bob", Email: "bob@example.com", Status: gembridge.StatusReady}
	f := &fakeBridge{accounts: []gembridge.Account{alice(), bob}}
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
	f := &fakeBridge{accounts: []gembridge.Account{alice()}}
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
	f.accounts = []gembridge.Account{alice()}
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
	f := &fakeBridge{accounts: []gembridge.Account{alice()}}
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
	if len(list) != 2 || list[0].ID != "orphan" || list[0].Status != gembridge.StatusNeedsSignIn || list[0].Models == nil || list[0].Quota == nil ||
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
		{"POST", "/api/bridge/accounts"},
		{"POST", "/api/bridge/accounts/x/signin"},
		{"PATCH", "/api/bridge/accounts/x"},
		{"PUT", "/api/bridge/accounts/order"},
		{"DELETE", "/api/bridge/accounts/x"},
		{"POST", "/api/bridge/accounts/refresh"},
		{"GET", "/bridge/v1/models"},
		{"POST", "/bridge/v1/chat/completions"},
	} {
		code, body := e.do(t, c.method, c.path, map[string]string{"label": "x"})
		if code != http.StatusServiceUnavailable || errorText(t, body) != "The Gemini bridge is not running." {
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
	check(e.srv, prof, "The Gemini bridge is not running.")

	f := &fakeBridge{}
	e = bridgeEnv(t, f)
	e.srv.SetAddr("127.0.0.1:7878")
	check(e.srv, prof, "Add a Google account on the Agents page first.")
	f.accounts = []gembridge.Account{alice()}
	check(e.srv, store.AgentProfile{AgentID: "gemini-bridge"}, "Pick a model for this profile.")
	check(e.srv, prof, "No Google account can use gemini-3-pro. Pick another model or add an account that has it.")
}

func TestLaunchForBridgeArgv(t *testing.T) {
	fakeCodex(t)
	f := &fakeBridge{accounts: []gembridge.Account{alice()}, models: []gembridge.Model{{ID: "gemini-3-pro", Label: "Gemini 3 Pro"}}}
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
	// The key reaches Codex only through its environment.
	if strings.Contains(argv, "test-bridge-key") {
		t.Fatalf("key in argv: %q", l.Argv)
	}
	for name, content := range l.Files {
		if strings.Contains(string(content), "test-bridge-key") {
			t.Fatalf("key in launch file %s", name)
		}
	}
}

func TestAgentModelsBridge(t *testing.T) {
	f := &fakeBridge{models: []gembridge.Model{{ID: "gemini-3-pro", Label: "Gemini 3 Pro"}, {ID: "gemini-3-flash", Label: "Flash"}}}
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
	f.accounts = []gembridge.Account{alice()}
	if n = notes(); n["gemini-bridge"] != "" {
		t.Fatalf("%v", n)
	}
}

func TestLaunchForBridgeUnsetAddr(t *testing.T) {
	fakeCodex(t)
	f := &fakeBridge{accounts: []gembridge.Account{alice()}, models: []gembridge.Model{{ID: "gemini-3-pro"}}}
	e := bridgeEnv(t, f) // SetAddr not called
	_, err := e.srv.launchFor(store.AgentProfile{AgentID: "gemini-bridge", Model: "gemini-3-pro"}, "halo")
	if err == nil || err.Error() != "The Gemini bridge is not running." {
		t.Fatalf("got %v", err)
	}
}

func TestLaunchForBridgeOverride(t *testing.T) {
	override := func(store.AgentProfile, string) agent.Launch {
		return agent.Launch{Argv: []string{"fake-agent"}, Env: []string{"A=1"}}
	}
	prof := store.AgentProfile{AgentID: "gemini-bridge", Model: "gemini-3-pro"}
	e := newEnvWith(t, func(c *Config) { c.LaunchOverride = override })
	if _, err := e.srv.launchFor(prof, "halo"); err == nil || err.Error() != "The Gemini bridge is not running." {
		t.Fatalf("got %v", err)
	}
	f := &fakeBridge{accounts: []gembridge.Account{alice()}, models: []gembridge.Model{{ID: "gemini-3-pro"}}}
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
	f := &fakeBridge{models: []gembridge.Model{{ID: "gemini-3-pro"}}}
	e, gb := bridgeProdEnv(t, f)
	p := e.createProduction(t, gb, e.profile(t, "codex"))
	var res string
	for _, tk := range p.Tasks {
		if tk["stageId"] == "research" {
			res = tk["id"].(string)
		}
	}
	got := e.waitStatus(t, res, "needs_you")
	if got["note"] != "couldn't start the session: Add a Google account on the Agents page first." {
		t.Fatalf("%v", got)
	}
	if _, ok := got["waitUntil"]; ok {
		t.Fatalf("waitUntil set: %v", got)
	}
}

func TestBridgeTaskWaitsForQuota(t *testing.T) {
	at := time.Date(2026, 11, 28, 10, 52, 0, 0, time.UTC)
	f := &fakeBridge{accounts: []gembridge.Account{alice()}, models: []gembridge.Model{{ID: "gemini-3-pro"}}}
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
	f.setAccounts(gembridge.Account{ID: "a", Status: gembridge.StatusNeedsSignIn},
		gembridge.Account{ID: "b", Status: gembridge.StatusBlocked, Reason: "restricted by Google"})
	if n := e.srv.quotaNote(task); n != "Needs sign-in" {
		t.Fatalf("%q", n)
	}
	f.setAccounts(gembridge.Account{ID: "b", Status: gembridge.StatusBlocked, Reason: "restricted by Google"},
		gembridge.Account{ID: "a", Status: gembridge.StatusNeedsSignIn, Reason: "Google rejected the saved sign-in"})
	if n := e.srv.quotaNote(task); n != "restricted by Google" {
		t.Fatalf("%q", n)
	}
	f.setAccounts(gembridge.Account{ID: "a", Status: gembridge.StatusNeedsSignIn}, alice())
	if n := e.srv.quotaNote(task); n != "" {
		t.Fatalf("one ready account: %q", n)
	}
	f.setAccounts(gembridge.Account{ID: "a", Status: gembridge.StatusNeedsSignIn})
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
