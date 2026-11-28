package agbridge

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// loginFixture is a bridge wired to a fake Google (token, userinfo, Cloud Code).
type loginFixture struct {
	b       *Bridge
	mu      sync.Mutex
	email   string
	forms   []url.Values
	opened  []string
	refresh string
}

func newLoginFixture(t *testing.T) *loginFixture {
	t.Helper()
	f := &loginFixture{email: "a@x", refresh: "refresh-1"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.URL.Path {
		case "/token":
			r.ParseForm()
			f.forms = append(f.forms, r.PostForm)
			fmt.Fprintf(w, `{"access_token":"acc-1","refresh_token":%q,"expires_in":3600}`, f.refresh)
		case "/userinfo":
			if r.Header.Get("Authorization") != "Bearer acc-1" {
				w.WriteHeader(401)
				return
			}
			fmt.Fprintf(w, `{"email":%q}`, f.email)
		case "/v1internal:loadCodeAssist":
			fmt.Fprint(w, `{"cloudaicompanionProject":{"id":"p-1"},"currentTier":{"id":"free-tier"},"allowedTiers":[{"id":"free-tier"}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	b, err := Start(context.Background(), Options{
		Home: filepath.Join(t.TempDir(), "ab"), Sealer: fakeSealer{},
		cloudBase: srv.URL, tokenURL: srv.URL + "/token", userinfoURL: srv.URL + "/userinfo", manifestURL: offlineURL,
		callbackAddr: "127.0.0.1:0",
		openBrowser: func(u string) error {
			f.mu.Lock()
			f.opened = append(f.opened, u)
			f.mu.Unlock()
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	f.b = b
	return f
}

func (f *loginFixture) start(t *testing.T, id string) LoginStart {
	t.Helper()
	st, err := f.b.StartLogin(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func (f *loginFixture) state(t *testing.T, st LoginStart) string {
	t.Helper()
	u, _ := url.Parse(st.AuthURL)
	return u.Query().Get("state")
}

func (f *loginFixture) callbackURL() string {
	f.b.loginMu.Lock()
	defer f.b.loginMu.Unlock()
	return "http://" + f.b.login.ln.Addr().String() + "/oauth-callback"
}

func get(t *testing.T, u string) int {
	t.Helper()
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func wait(t *testing.T, f *loginFixture, id string) (Account, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return f.b.WaitLogin(ctx, id)
}

func TestLoginCallbackHappyPath(t *testing.T) {
	f := newLoginFixture(t)
	st := f.start(t, "")
	if !st.Listening {
		t.Fatal("not listening")
	}
	if len(f.opened) != 1 || f.opened[0] != st.AuthURL {
		t.Errorf("opened = %v", f.opened)
	}
	if code := get(t, f.callbackURL()+"?state="+f.state(t, st)+"&code=c1"); code != 200 {
		t.Fatalf("callback status %d", code)
	}
	acc, err := wait(t, f, st.ID)
	if err != nil {
		t.Fatal(err)
	}
	if acc.Email != "a@x" || acc.ID != accountID("a@x") || acc.Status != StatusReady {
		t.Errorf("account = %+v", acc)
	}
	form := f.forms[0]
	if form.Get("grant_type") != "authorization_code" || form.Get("code") != "c1" ||
		form.Get("code_verifier") == "" || form.Get("client_secret") != clientSecret ||
		form.Get("redirect_uri") != "http://127.0.0.1:51121/oauth-callback" {
		t.Errorf("token form = %v", form)
	}
	accts, _ := f.b.loadAccounts()
	got := accts[acc.ID]
	if got.RefreshToken != "refresh-1" || got.Project != "p-1" || got.Tier != "free-tier" {
		t.Errorf("file = %+v", got)
	}
}

func TestLoginStateMismatch(t *testing.T) {
	f := newLoginFixture(t)
	st := f.start(t, "")
	if code := get(t, f.callbackURL()+"?state=wrong&code=evil"); code != 400 {
		t.Fatalf("wrong state status %d", code)
	}
	if code := get(t, f.callbackURL()+"?state="+f.state(t, st)+"&code=c1"); code != 200 {
		t.Fatalf("right state status %d", code)
	}
	if _, err := wait(t, f, st.ID); err != nil {
		t.Fatal(err)
	}
	if f.forms[0].Get("code") != "c1" {
		t.Errorf("exchanged %q", f.forms[0].Get("code"))
	}
}

func TestLoginDenied(t *testing.T) {
	f := newLoginFixture(t)
	st := f.start(t, "")
	get(t, f.callbackURL()+"?state="+f.state(t, st)+"&error=access_denied")
	if _, err := wait(t, f, st.ID); !errors.Is(err, ErrLoginRejected) {
		t.Fatalf("err = %v", err)
	}
}

func TestLoginPortBusyPaste(t *testing.T) {
	f := newLoginFixture(t)
	hold, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	f.b.opts.callbackAddr = hold.Addr().String()
	st := f.start(t, "")
	if st.Listening {
		t.Fatal("should not be listening")
	}
	s := f.state(t, st)
	if err := f.b.SubmitLoginCode(st.ID, "http://127.0.0.1:51121/oauth-callback?state=bad&code=c9"); !errors.Is(err, ErrStateMismatch) {
		t.Fatalf("wrong state: %v", err)
	}
	if err := f.b.SubmitLoginCode(st.ID, "http://127.0.0.1:51121/oauth-callback?state="+s+"&code=c2"); err != nil {
		t.Fatal(err)
	}
	if _, err := wait(t, f, st.ID); err != nil {
		t.Fatal(err)
	}
	if f.forms[0].Get("code") != "c2" {
		t.Errorf("exchanged %q", f.forms[0].Get("code"))
	}

	st = f.start(t, "")
	if err := f.b.SubmitLoginCode(st.ID, "  c3 "); err != nil {
		t.Fatal(err)
	}
	if _, err := wait(t, f, st.ID); err != nil {
		t.Fatal(err)
	}
	if f.forms[1].Get("code") != "c3" {
		t.Errorf("exchanged %q", f.forms[1].Get("code"))
	}
}

func TestLoginBusy(t *testing.T) {
	f := newLoginFixture(t)
	f.start(t, "")
	if _, err := f.b.StartLogin(context.Background(), ""); !errors.Is(err, ErrLoginBusy) {
		t.Fatalf("err = %v", err)
	}
}

func TestLoginTimeoutAndCancel(t *testing.T) {
	f := newLoginFixture(t)
	f.b.opts.loginTimeout = 50 * time.Millisecond
	st := f.start(t, "")
	addr := f.callbackURL()[len("http://") : len(f.callbackURL())-len("/oauth-callback")]
	if _, err := wait(t, f, st.ID); !errors.Is(err, ErrLoginTimeout) {
		t.Fatalf("timeout: %v", err)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("port not freed after timeout: %v", err)
	}
	ln.Close()

	f.b.opts.loginTimeout = 0
	st = f.start(t, "")
	if err := f.b.CancelLogin(st.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := wait(t, f, st.ID); !errors.Is(err, ErrLoginCancelled) {
		t.Fatalf("cancel: %v", err)
	}
	if err := f.b.CancelLogin("nope"); !errors.Is(err, ErrUnknownLogin) {
		t.Errorf("unknown cancel: %v", err)
	}
	// A cancelled login does not block a new one.
	st = f.start(t, "")
	f.b.CancelLogin(st.ID)
}

func TestLoginContextCancel(t *testing.T) {
	f := newLoginFixture(t)
	st := f.start(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.b.WaitLogin(ctx, st.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	st = f.start(t, "") // the cancelled wait released the slot
	f.b.CancelLogin(st.ID)
}

func TestSignInAgainOtherEmail(t *testing.T) {
	f := newLoginFixture(t)
	if _, err := f.b.saveAccount(accountFile{Email: "a@x", RefreshToken: "old"}); err != nil {
		t.Fatal(err)
	}
	f.email = "b@x"
	st := f.start(t, accountID("a@x"))
	get(t, f.callbackURL()+"?state="+f.state(t, st)+"&code=c1")
	_, err := wait(t, f, st.ID)
	var oe *OtherAccountError
	if !errors.As(err, &oe) || oe.Email != "b@x" || err.Error() != "signed in as another Google account: b@x" {
		t.Fatalf("err = %v", err)
	}
	accts, _ := f.b.loadAccounts()
	if _, ok := accts[accountID("b@x")]; ok || accts[accountID("a@x")].RefreshToken != "old" {
		t.Errorf("accounts = %v", accts)
	}
}

func TestSignInAgainUnknownAccount(t *testing.T) {
	f := newLoginFixture(t)
	if _, err := f.b.StartLogin(context.Background(), accountID("nobody@x")); !errors.Is(err, ErrUnknownAccount) {
		t.Fatalf("err = %v", err)
	}
}

func TestLoginProjectFailureKept(t *testing.T) {
	f := newLoginFixture(t)
	f.b.cloud.base = "http://127.0.0.1:1" // Cloud Code unreachable
	st := f.start(t, "")
	get(t, f.callbackURL()+"?state="+f.state(t, st)+"&code=c1")
	acc, err := wait(t, f, st.ID)
	if err != nil {
		t.Fatal(err)
	}
	accts, _ := f.b.loadAccounts()
	if got := accts[acc.ID]; got.Tier != "setup_failed:project discovery failed" || got.Project != "" {
		t.Errorf("file = %+v", got)
	}
}
