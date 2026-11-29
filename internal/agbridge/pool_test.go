package agbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// offlineURL is a local address nothing listens on, so a test never reaches
// the network (the auto-updater manifest is fetched at Start).
const offlineURL = "http://127.0.0.1:9/manifest"

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// fakeAccount is one Google account as the fake token and Cloud Code servers see it.
type fakeAccount struct {
	email, refresh, access string
	models                 string // the "models" object of fetchAvailableModels
	quota                  string // the retrieveUserQuotaSummary answer
}

// poolFixture is a fake Google (token, Cloud Code, manifest) plus a fake clock.
type poolFixture struct {
	t     *testing.T
	srv   *httptest.Server
	clock *fakeClock
	home  string
	opts  Options

	mu          sync.Mutex
	accts       map[string]*fakeAccount // by refresh token
	tokenStatus int                     // non-zero: the token endpoint answers this with tokenBody
	tokenBody   string
	tokenDelay  time.Duration

	tokenCalls, modelCalls, quotaCalls, manifestCalls atomic.Int64
	block                                             atomic.Bool // token and quota calls hang until the client gives up
}

// hang holds a call while block is set, until the client cancels it.
func (f *poolFixture) hang(r *http.Request) bool {
	if !f.block.Load() {
		return false
	}
	// The server notices the client hanging up only once the body is read.
	io.Copy(io.Discard, r.Body)
	select {
	case <-r.Context().Done():
	case <-time.After(5 * time.Second):
	}
	return true
}

func newPoolFixture(t *testing.T, accts ...*fakeAccount) *poolFixture {
	t.Helper()
	f := &poolFixture{t: t, clock: &fakeClock{t: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)},
		home: filepath.Join(t.TempDir(), "ab"), accts: map[string]*fakeAccount{}}
	for _, a := range accts {
		f.accts[a.refresh] = a
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	if err := os.MkdirAll(filepath.Join(f.home, "accounts"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.opts = Options{
		Home: f.home, Sealer: fakeSealer{},
		cloudBase: f.srv.URL, manifestURL: f.srv.URL + "/manifest", tokenURL: f.srv.URL + "/token",
		now: f.clock.now,
	}
	return f
}

func (f *poolFixture) byAccess(r *http.Request) *fakeAccount {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, a := range f.accts {
		if a.access == tok {
			return a
		}
	}
	return nil
}

func (f *poolFixture) serve(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/manifest":
		f.manifestCalls.Add(1)
		w.WriteHeader(404)
	case "/token":
		f.tokenCalls.Add(1)
		if f.hang(r) {
			return
		}
		r.ParseForm()
		f.mu.Lock()
		status, body, delay := f.tokenStatus, f.tokenBody, f.tokenDelay
		a := f.accts[r.PostForm.Get("refresh_token")]
		f.mu.Unlock()
		time.Sleep(delay)
		if status != 0 {
			w.WriteHeader(status)
			fmt.Fprint(w, body)
			return
		}
		if a == nil {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"invalid_grant"}`)
			return
		}
		fmt.Fprintf(w, `{"access_token":%q,"expires_in":3600}`, a.access)
	case "/v1internal:fetchAvailableModels":
		f.modelCalls.Add(1)
		a := f.byAccess(r)
		if a == nil {
			w.WriteHeader(401)
			return
		}
		f.mu.Lock()
		fmt.Fprintf(w, `{"models":%s}`, orDefault(a.models, "{}"))
		f.mu.Unlock()
	case "/v1internal:retrieveUserQuotaSummary":
		f.quotaCalls.Add(1)
		if f.hang(r) {
			return
		}
		a := f.byAccess(r)
		if a == nil {
			w.WriteHeader(401)
			return
		}
		f.mu.Lock()
		fmt.Fprint(w, orDefault(a.quota, `{"groups":[]}`))
		f.mu.Unlock()
	default:
		w.WriteHeader(404)
	}
}

func (f *poolFixture) setQuota(a *fakeAccount, q string) {
	f.mu.Lock()
	a.quota = q
	f.mu.Unlock()
}

// seed writes a sealed account file, as a past sign-in would have.
func (f *poolFixture) seed(a *fakeAccount, tier string) string {
	f.t.Helper()
	data, _ := json.Marshal(accountFile{Email: a.email, RefreshToken: a.refresh, Project: "p-" + a.email, Tier: tier,
		Created: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)})
	sealed, _ := fakeSealer{}.Seal(data)
	id := accountID(a.email)
	if err := os.WriteFile(filepath.Join(f.home, "accounts", id+".json"), sealed, 0o600); err != nil {
		f.t.Fatal(err)
	}
	return id
}

// start starts the bridge and waits for the first background refresh.
func (f *poolFixture) start(order ...string) *Bridge {
	f.t.Helper()
	o := f.opts
	o.Order = order
	b, err := Start(context.Background(), o)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(b.Close)
	select {
	case <-b.firstRefresh:
	case <-time.After(5 * time.Second):
		f.t.Fatal("first refresh did not finish")
	}
	return b
}

func modelsJSON(ids ...string) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprintf(`%q:{"displayName":"Label %s","maxTokens":%d}`, id, id, 100000+i)
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func quotaJSON(group, window string, frac float64, reset time.Time) string {
	return fmt.Sprintf(`{"groups":[{"displayName":%q,"buckets":[{"window":%q,"remainingFraction":%g,"resetTime":%q}]}]}`,
		group, window, frac, reset.UTC().Format(time.RFC3339))
}

func quotaErr(reset time.Duration) error {
	return &upstreamError{Status: 429, Code: "RESOURCE_EXHAUSTED", Reason: "QUOTA_EXHAUSTED", Reset: reset}
}

func bareErr() error {
	return &upstreamError{Status: 429, Code: "RESOURCE_EXHAUSTED", Message: "Resource has been exhausted (e.g. check quota)."}
}

func acctA() *fakeAccount {
	return &fakeAccount{email: "a@x", refresh: "rt-a", access: "at-a",
		models: modelsJSON("gemini-4-neon-high", "gemini-3.1-flash-image", "claude-sonnet-4-6")}
}

func acctB() *fakeAccount {
	return &fakeAccount{email: "b@x", refresh: "rt-b", access: "at-b",
		models: modelsJSON("gemini-4-neon-high", "claude-sonnet-4-6")}
}

func mustPick(t *testing.T, b *Bridge, model string, tried map[string]bool) lease {
	t.Helper()
	l, err := b.pick(context.Background(), model, tried)
	if err != nil {
		t.Fatalf("pick %s: %v", model, err)
	}
	return l
}

func accountByID(t *testing.T, b *Bridge, id string) Account {
	t.Helper()
	for _, a := range b.Accounts() {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("no account %s", id)
	return Account{}
}

func TestAccountsOrderAndNoSecrets(t *testing.T) {
	f := newPoolFixture(t, acctA(), acctB())
	a, b := f.seed(f.accts["rt-a"], "free-tier"), f.seed(f.accts["rt-b"], "free-tier")
	br := f.start(b, a)
	got := br.Accounts()
	if len(got) != 2 || got[0].ID != b || got[1].ID != a || got[0].Email != "b@x" {
		t.Fatalf("order: %+v", got)
	}
	mustPick(t, br, "claude-sonnet-4-6", nil)
	raw, _ := json.Marshal(br.Accounts())
	for _, s := range []string{"rt-a", "rt-b", "at-a", "at-b"} {
		if strings.Contains(string(raw), s) {
			t.Fatalf("secret %q in %s", s, raw)
		}
	}
	if got[0].Status != StatusReady || len(got[1].Models) != 3 {
		t.Fatalf("view: %+v", got[1])
	}
}

func TestAccountsUnorderedSortedByEmail(t *testing.T) {
	c := &fakeAccount{email: "c@x", refresh: "rt-c", access: "at-c"}
	f := newPoolFixture(t, acctA(), acctB(), c)
	a, b, cid := f.seed(f.accts["rt-a"], "free-tier"), f.seed(f.accts["rt-b"], "free-tier"), f.seed(c, "free-tier")
	got := f.start(cid).Accounts()
	if len(got) != 3 || got[0].ID != cid || got[1].ID != a || got[2].ID != b {
		t.Fatalf("order: %+v", got)
	}
}

func TestModelsUnion(t *testing.T) {
	a := &fakeAccount{email: "a@x", refresh: "rt-a", access: "at-a", models: modelsJSON("gemini-4-neon-high", "gemini-3.1-flash-image")}
	b := &fakeAccount{email: "b@x", refresh: "rt-b", access: "at-b", models: modelsJSON("claude-sonnet-4-6")}
	f := newPoolFixture(t, a, b)
	ida, idb := f.seed(a, "free-tier"), f.seed(b, "free-tier")
	br := f.start(ida, idb)
	ms := br.Models()
	if len(ms) != 2 || ms[0].ID != "claude-sonnet-4-6" || ms[1].ID != "gemini-4-neon" {
		t.Fatalf("models: %+v", ms)
	}
	if ms[1].Label != "Label gemini-4-neon-high" || ms[1].ContextWindow != 100000 {
		t.Fatalf("label/window: %+v", ms[1])
	}

	// A resting account's models stay listed.
	lb := mustPick(t, br, "claude-sonnet-4-6", nil)
	br.report(lb, "claude-sonnet-4-6", quotaErr(time.Hour))
	if accountByID(t, br, idb).Status != StatusResting || len(br.Models()) != 2 {
		t.Fatalf("resting: %+v %+v", accountByID(t, br, idb), br.Models())
	}
	// A blocked account's models are left out.
	la := mustPick(t, br, "gemini-4-neon", nil)
	br.report(la, "gemini-4-neon", &upstreamError{Status: 403, Reason: "VALIDATION_REQUIRED", ValidationURL: "https://v.example/x"})
	if ms := br.Models(); len(ms) != 1 || ms[0].ID != "claude-sonnet-4-6" {
		t.Fatalf("blocked: %+v", ms)
	}
}

func TestModelsLargestWindowWins(t *testing.T) {
	a := &fakeAccount{email: "a@x", refresh: "rt-a", access: "at-a",
		models: `{"gemini-4-neon-low":{"displayName":"Neon low","maxTokens":500},"gemini-4-neon-high":{"displayName":"Neon high","maxTokens":900}}`}
	f := newPoolFixture(t, a)
	ms := f.start(f.seed(a, "free-tier")).Models()
	if len(ms) != 1 || ms[0].ContextWindow != 900 || ms[0].Label != "Neon high" {
		t.Fatalf("models: %+v", ms)
	}
}

func TestPickFillFirstAndRotate(t *testing.T) {
	f := newPoolFixture(t, acctA(), acctB())
	a, b := f.seed(f.accts["rt-a"], "free-tier"), f.seed(f.accts["rt-b"], "free-tier")
	br := f.start(a, b)
	l := mustPick(t, br, "gemini-4-neon", nil)
	if l.id != a || l.token != "at-a" || l.project != "p-a@x" {
		t.Fatalf("first: %+v", l)
	}
	if l2 := mustPick(t, br, "gemini-4-neon", nil); l2.id != a {
		t.Fatalf("fill-first: %+v", l2)
	}
	br.report(l, "gemini-4-neon", quotaErr(time.Hour))
	if l2 := mustPick(t, br, "gemini-4-neon", nil); l2.id != b {
		t.Fatalf("rotate: %+v", l2)
	}
	if l3 := mustPick(t, br, "claude-sonnet-4-6", nil); l3.id != a {
		t.Fatalf("per model: %+v", l3)
	}
	if l4 := mustPick(t, br, "claude-sonnet-4-6", map[string]bool{a: true}); l4.id != b {
		t.Fatalf("tried: %+v", l4)
	}
	f.clock.advance(time.Hour + time.Second)
	if l5 := mustPick(t, br, "gemini-4-neon", nil); l5.id != a {
		t.Fatalf("after reset: %+v", l5)
	}
}

func TestPickSkipsTriedAndUnlisted(t *testing.T) {
	a := &fakeAccount{email: "a@x", refresh: "rt-a", access: "at-a", models: modelsJSON("claude-sonnet-4-6")}
	f := newPoolFixture(t, a, acctB())
	ida, idb := f.seed(a, "free-tier"), f.seed(f.accts["rt-b"], "free-tier")
	br := f.start(ida, idb)
	if l := mustPick(t, br, "gemini-4-neon", nil); l.id != idb {
		t.Fatalf("unlisted: %+v", l)
	}
	var out *allOutError
	if _, err := br.pick(context.Background(), "gemini-4-neon", map[string]bool{idb: true}); !errors.As(err, &out) || !out.Until.IsZero() {
		t.Fatalf("tried all: %v", err)
	}
}

func TestBareLimitRereadsQuota(t *testing.T) {
	f := newPoolFixture(t, acctA(), acctB())
	a, b := f.seed(f.accts["rt-a"], "free-tier"), f.seed(f.accts["rt-b"], "free-tier")
	br := f.start(a, b)
	t0 := f.clock.now()
	base := f.quotaCalls.Load()

	f.setQuota(f.accts["rt-a"], quotaJSON("Gemini models", "5h", 0, t0.Add(3*time.Hour)))
	l := mustPick(t, br, "gemini-4-neon", nil)
	br.report(l, "gemini-4-neon", bareErr())
	br.rereads.Wait()
	if n := f.quotaCalls.Load() - base; n != 1 {
		t.Fatalf("quota calls: %d", n)
	}
	// A second bare 429 within a minute does not read again.
	f.clock.advance(30 * time.Second)
	br.report(l, "gemini-4-neon", bareErr())
	br.rereads.Wait()
	if n := f.quotaCalls.Load() - base; n != 1 {
		t.Fatalf("quota calls within a minute: %d", n)
	}
	until, ok := br.WaitUntil("claude-sonnet-4-6")
	if ok {
		t.Fatalf("claude must stay usable: %v", until)
	}
	f.clock.advance(2 * time.Hour)
	if l := mustPick(t, br, "gemini-4-neon", nil); l.id != b {
		t.Fatalf("a must be out for Gemini until +3h: %+v", l)
	}
	// The Gemini pool is out for every Gemini model on a (b does not list the image model).
	if until, ok := br.WaitUntil("gemini-3.1-flash-image"); !ok || !until.Equal(t0.Add(3*time.Hour)) {
		t.Fatalf("image model on a: %v %v", until, ok)
	}
	f.clock.advance(time.Hour)
	if l := mustPick(t, br, "gemini-4-neon", nil); l.id != a {
		t.Fatalf("after the window reset: %+v", l)
	}

	// With quota left, a bare 429 rests the pair 2 minutes.
	f.setQuota(f.accts["rt-a"], quotaJSON("Gemini models", "5h", 0.4, f.clock.now().Add(3*time.Hour)))
	f.clock.advance(time.Minute)
	br.report(l, "gemini-4-neon", bareErr())
	br.rereads.Wait()
	if n := f.quotaCalls.Load() - base; n != 2 {
		t.Fatalf("quota calls: %d", n)
	}
	if l := mustPick(t, br, "gemini-4-neon", nil); l.id != b {
		t.Fatalf("rest 2 minutes: %+v", l)
	}
	f.clock.advance(2*time.Minute + time.Second)
	if l := mustPick(t, br, "gemini-4-neon", nil); l.id != a {
		t.Fatalf("after 2 minutes: %+v", l)
	}
}

func TestTransientSetsAsideAccount(t *testing.T) {
	f := newPoolFixture(t, acctA(), acctB())
	a, b := f.seed(f.accts["rt-a"], "free-tier"), f.seed(f.accts["rt-b"], "free-tier")
	br := f.start(a, b)
	l := mustPick(t, br, "gemini-4-neon", nil)
	br.report(l, "gemini-4-neon", &upstreamError{Status: 500, Code: "INTERNAL"})
	for _, m := range []string{"gemini-4-neon", "claude-sonnet-4-6"} {
		if l := mustPick(t, br, m, nil); l.id != b {
			t.Fatalf("%s: %+v", m, l)
		}
	}
	f.clock.advance(31 * time.Second)
	if l := mustPick(t, br, "claude-sonnet-4-6", nil); l.id != a {
		t.Fatalf("after 30s: %+v", l)
	}
}

func TestCapacityLicenseAndRequestErrors(t *testing.T) {
	f := newPoolFixture(t, acctA())
	a := f.seed(f.accts["rt-a"], "free-tier")
	br := f.start(a)
	l := mustPick(t, br, "gemini-4-neon", nil)

	// Request problems never cool the account.
	for _, err := range []error{
		&upstreamError{Status: 400, Code: "INVALID_ARGUMENT", Message: "Request contains an invalid argument."},
		&upstreamError{Status: 400, Code: "INVALID_ARGUMENT", Message: "input token count exceeds the limit"},
		&upstreamError{Status: 404, Code: "NOT_FOUND"},
		context.Canceled,
	} {
		br.report(l, "gemini-4-neon", err)
		if _, err := br.pick(context.Background(), "gemini-4-neon", nil); err != nil {
			t.Fatalf("cooled by a request error: %v", err)
		}
	}

	br.report(l, "gemini-4-neon", &upstreamError{Status: 503, Code: "UNAVAILABLE"})
	var out *allOutError
	if _, err := br.pick(context.Background(), "gemini-4-neon", nil); !errors.As(err, &out) || !out.Until.Equal(f.clock.now().Add(2*time.Minute)) {
		t.Fatalf("capacity: %v", err)
	}
	mustPick(t, br, "claude-sonnet-4-6", nil)

	br.report(l, "claude-sonnet-4-6", &upstreamError{Status: 403, Code: "PERMISSION_DENIED", Message: "You do not have a valid license"})
	if _, err := br.pick(context.Background(), "claude-sonnet-4-6", nil); !errors.As(err, &out) {
		t.Fatalf("license: %v", err)
	}
	if err := br.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	mustPick(t, br, "claude-sonnet-4-6", nil)
}

func TestWaitUntilEarliestReset(t *testing.T) {
	c := &fakeAccount{email: "c@x", refresh: "rt-c", access: "at-c", models: modelsJSON("claude-sonnet-4-6")}
	f := newPoolFixture(t, acctA(), acctB(), c)
	a, b, cid := f.seed(f.accts["rt-a"], "free-tier"), f.seed(f.accts["rt-b"], "free-tier"), f.seed(c, "free-tier")
	br := f.start(a, b, cid)
	const m = "gemini-4-neon"
	la := mustPick(t, br, m, nil)
	br.report(la, m, quotaErr(2*time.Hour))
	if _, ok := br.WaitUntil(m); ok {
		t.Fatal("b is still free")
	}
	lb := mustPick(t, br, m, nil)
	if lb.id != b {
		t.Fatalf("pick: %+v", lb)
	}
	br.report(lb, m, quotaErr(40*time.Minute))
	// c is free but does not list the model: ignored.
	until, ok := br.WaitUntil(m)
	if !ok || !until.Equal(f.clock.now().Add(40*time.Minute)) {
		t.Fatalf("WaitUntil: %v %v", until, ok)
	}
	if _, ok := br.WaitUntil("claude-sonnet-4-6"); ok {
		t.Fatal("claude is free")
	}
}

func TestPickAllOut(t *testing.T) {
	f := newPoolFixture(t, acctA(), acctB())
	a, b := f.seed(f.accts["rt-a"], "free-tier"), f.seed(f.accts["rt-b"], "free-tier")
	br := f.start(a, b)
	const m = "claude-sonnet-4-6"
	br.report(mustPick(t, br, m, nil), m, quotaErr(2*time.Hour))
	br.report(mustPick(t, br, m, nil), m, quotaErr(40*time.Minute))
	_, err := br.pick(context.Background(), m, nil)
	var out *allOutError
	if !errors.As(err, &out) || out.Model != m || !out.Until.Equal(f.clock.now().Add(40*time.Minute)) {
		t.Fatalf("all out: %v", err)
	}
	want := "Every Google account that can use claude-sonnet-4-6 is resting until " + out.Until.Local().Format("15:04") + "."
	if err.Error() != want {
		t.Fatalf("text: %q", err.Error())
	}
}

func TestStatuses(t *testing.T) {
	t.Run("needs sign-in", func(t *testing.T) {
		f := newPoolFixture(t, acctA())
		a := f.seed(f.accts["rt-a"], "free-tier")
		br := f.start(a)
		f.mu.Lock()
		f.tokenStatus, f.tokenBody = 400, `{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`
		f.mu.Unlock()
		f.clock.advance(56 * time.Minute)
		var out *allOutError
		if _, err := br.pick(context.Background(), "gemini-4-neon", nil); !errors.As(err, &out) {
			t.Fatalf("pick: %v", err)
		}
		if got := accountByID(t, br, a); got.Status != StatusNeedsSignIn {
			t.Fatalf("status: %+v", got)
		}
		if _, ok := br.WaitUntil("gemini-4-neon"); ok {
			t.Fatal("a needs-sign-in account does not count for WaitUntil")
		}
	})
	t.Run("401 needs sign-in", func(t *testing.T) {
		f := newPoolFixture(t, acctA())
		a := f.seed(f.accts["rt-a"], "free-tier")
		br := f.start(a)
		br.report(mustPick(t, br, "gemini-4-neon", nil), "gemini-4-neon", &upstreamError{Status: 401, Code: "UNAUTHENTICATED"})
		if got := accountByID(t, br, a); got.Status != StatusNeedsSignIn {
			t.Fatalf("status: %+v", got)
		}
	})
	t.Run("verify", func(t *testing.T) {
		f := newPoolFixture(t, acctA())
		a := f.seed(f.accts["rt-a"], "free-tier")
		br := f.start(a)
		br.report(mustPick(t, br, "gemini-4-neon", nil), "gemini-4-neon",
			&upstreamError{Status: 403, Code: "PERMISSION_DENIED", Reason: "VALIDATION_REQUIRED", ValidationURL: "https://accounts.google.com/v?x=1"})
		got := accountByID(t, br, a)
		if got.Status != StatusBlocked || got.Reason != "Google asks you to verify this account: https://accounts.google.com/v?x=1" {
			t.Fatalf("status: %+v", got)
		}
		if _, err := br.pick(context.Background(), "claude-sonnet-4-6", nil); err == nil {
			t.Fatal("a blocked account must not be picked")
		}
	})
	t.Run("setup failed", func(t *testing.T) {
		f := newPoolFixture(t, acctA())
		a := f.seed(f.accts["rt-a"], "setup_failed:project discovery failed")
		br := f.start(a)
		got := accountByID(t, br, a)
		if got.Status != StatusBlocked || got.Reason != "Google could not set up this account for Antigravity. Sign in again to retry." {
			t.Fatalf("status: %+v", got)
		}
		if len(br.Models()) != 0 {
			t.Fatal("a blocked account offers no models")
		}
	})
	t.Run("resting", func(t *testing.T) {
		f := newPoolFixture(t, acctB())
		b := f.seed(f.accts["rt-b"], "free-tier")
		br := f.start(b)
		br.report(mustPick(t, br, "gemini-4-neon", nil), "gemini-4-neon", quotaErr(2*time.Hour))
		if got := accountByID(t, br, b); got.Status != StatusReady {
			t.Fatalf("one model out: %+v", got)
		}
		br.report(mustPick(t, br, "claude-sonnet-4-6", nil), "claude-sonnet-4-6", quotaErr(40*time.Minute))
		got := accountByID(t, br, b)
		want := "Resting until " + f.clock.now().Add(40*time.Minute).Local().Format("15:04")
		if got.Status != StatusResting || got.Reason != want {
			t.Fatalf("status: %+v want %q", got, want)
		}
	})
	t.Run("claude pool out", func(t *testing.T) {
		a := acctA()
		f := newPoolFixture(t, a)
		reset := time.Date(2026, 11, 28, 10, 52, 0, 0, time.UTC)
		a.quota = fmt.Sprintf(`{"groups":[{"displayName":"Claude and GPT models","buckets":[{"window":"weekly","remainingFraction":0,"resetTime":%q}]},`+
			`{"displayName":"Gemini models","buckets":[{"window":"5h","remainingFraction":0.75,"resetTime":%q}]}]}`,
			reset.Format(time.RFC3339), reset.Add(time.Hour).Format(time.RFC3339))
		id := f.seed(a, "free-tier")
		br := f.start(id)
		got := accountByID(t, br, id)
		if got.Status != StatusReady || got.Reason != "Claude & GPT resting until "+reset.Local().Format("15:04") {
			t.Fatalf("status: %+v", got)
		}
		if len(got.Quota) != 2 || got.Quota[0].Label != "Claude & GPT · weekly" || got.Quota[0].Remaining != 0 ||
			got.Quota[1].Remaining != 75 || got.Quota[1].Total != 100 || !got.Quota[1].ResetAt.Equal(reset.Add(time.Hour)) {
			t.Fatalf("quota: %+v", got.Quota)
		}
		if _, err := br.pick(context.Background(), "claude-sonnet-4-6", nil); err == nil {
			t.Fatal("the Claude pool is out")
		}
		mustPick(t, br, "gemini-4-neon", nil)
	})
	t.Run("model quota out", func(t *testing.T) {
		reset := time.Date(2026, 11, 28, 11, 0, 0, 0, time.UTC)
		a := &fakeAccount{email: "a@x", refresh: "rt-a", access: "at-a",
			models: fmt.Sprintf(`{"claude-sonnet-4-6":{"quotaInfo":{"resetTime":%q}},"gemini-4-neon-high":{"quotaInfo":{"remainingFraction":0.5}}}`, reset.Format(time.RFC3339))}
		f := newPoolFixture(t, a)
		id := f.seed(a, "g1-pro-tier")
		br := f.start(id)
		until, ok := br.WaitUntil("claude-sonnet-4-6")
		if !ok || !until.Equal(reset) {
			t.Fatalf("WaitUntil: %v %v", until, ok)
		}
		mustPick(t, br, "gemini-4-neon", nil)
	})
}

func TestAccessTokenSingleRefresh(t *testing.T) {
	f := newPoolFixture(t, acctA())
	a := f.seed(f.accts["rt-a"], "free-tier")
	br := f.start(a)
	f.clock.advance(59 * time.Minute) // the token has 1 minute left
	f.mu.Lock()
	f.tokenDelay = 50 * time.Millisecond
	f.mu.Unlock()
	base := f.tokenCalls.Load()
	var wg sync.WaitGroup
	errs := make(chan error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, err := br.pick(context.Background(), "gemini-4-neon", nil)
			if err == nil && l.token != "at-a" {
				err = fmt.Errorf("token %q", l.token)
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := f.tokenCalls.Load() - base; n != 1 {
		t.Fatalf("token requests: %d", n)
	}
	// A fresh token is reused.
	mustPick(t, br, "gemini-4-neon", nil)
	if n := f.tokenCalls.Load() - base; n != 1 {
		t.Fatalf("token requests after: %d", n)
	}
}

func TestRotatedRefreshTokenSaved(t *testing.T) {
	f := newPoolFixture(t, acctA())
	a := f.seed(f.accts["rt-a"], "free-tier")
	br := f.start(a)
	f.mu.Lock()
	f.tokenStatus, f.tokenBody = 200, `{"access_token":"at-a","refresh_token":"rt-a2","expires_in":3600}`
	f.mu.Unlock()
	f.clock.advance(58 * time.Minute)
	mustPick(t, br, "gemini-4-neon", nil)
	accts, _ := br.loadAccounts()
	if accts[a].RefreshToken != "rt-a2" {
		t.Fatalf("file: %+v", accts[a])
	}
}

func TestDeleteAndSetOrder(t *testing.T) {
	f := newPoolFixture(t, acctA(), acctB())
	a, b := f.seed(f.accts["rt-a"], "free-tier"), f.seed(f.accts["rt-b"], "free-tier")
	br := f.start(a, b)
	if l := mustPick(t, br, "gemini-4-neon", nil); l.id != a {
		t.Fatalf("pick: %+v", l)
	}
	br.SetOrder([]string{b, a})
	if l := mustPick(t, br, "gemini-4-neon", nil); l.id != b {
		t.Fatalf("after SetOrder: %+v", l)
	}
	if got := br.Accounts(); got[0].ID != b {
		t.Fatalf("accounts order: %+v", got)
	}
	l := mustPick(t, br, "gemini-4-neon", nil)
	if err := br.Delete(b); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.home, "accounts", b+".json")); !os.IsNotExist(err) {
		t.Fatal("file kept")
	}
	if got := br.Accounts(); len(got) != 1 || got[0].ID != a {
		t.Fatalf("accounts: %+v", got)
	}
	br.report(l, "gemini-4-neon", nil) // a lease of a deleted account is ignored
	if err := br.Delete(b); !errors.Is(err, ErrUnknownAccount) {
		t.Fatalf("twice: %v", err)
	}
	if err := br.Delete("0123456789abcdef"); !errors.Is(err, ErrUnknownAccount) {
		t.Fatalf("unknown: %v", err)
	}
}

func TestStartLoadsAccounts(t *testing.T) {
	f := newPoolFixture(t, acctA(), acctB())
	a, b := f.seed(f.accts["rt-a"], "free-tier"), f.seed(f.accts["rt-b"], "free-tier")
	if err := os.WriteFile(filepath.Join(f.home, "accounts", "fedcba9876543210.json"), []byte("plain"), 0o600); err != nil {
		t.Fatal(err)
	}
	br := f.start()
	got := br.Accounts()
	if len(got) != 2 || got[0].ID != a || got[1].ID != b {
		t.Fatalf("accounts: %+v", got)
	}
	// The version refresh follows the first model refresh.
	deadline := time.Now().Add(5 * time.Second)
	for f.manifestCalls.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if f.manifestCalls.Load() != 1 {
		t.Fatalf("version refresh at start: %d", f.manifestCalls.Load())
	}
	if f.modelCalls.Load() != 2 || f.quotaCalls.Load() != 2 {
		t.Fatalf("first refresh: models %d quota %d", f.modelCalls.Load(), f.quotaCalls.Load())
	}
}

func TestLastUsedOnSuccess(t *testing.T) {
	f := newPoolFixture(t, acctA())
	a := f.seed(f.accts["rt-a"], "free-tier")
	br := f.start(a)
	if accountByID(t, br, a).LastUsed != nil {
		t.Fatal("unused account has LastUsed")
	}
	br.report(mustPick(t, br, "gemini-4-neon", nil), "gemini-4-neon", nil)
	if lu := accountByID(t, br, a).LastUsed; lu == nil || !lu.Equal(f.clock.now()) {
		t.Fatalf("LastUsed: %v", lu)
	}
}

// countingRT counts the bridge's outgoing HTTP calls on the client side. The
// fake server's own counters can rise after Close for a request that was sent
// before it (the client gives up on cancel, the handler runs later), so
// "nothing after Close" is checked here. linger keeps a call counted as in
// flight a little after it returns, so a goroutine Close did not wait for is
// seen.
type countingRT struct {
	started, inflight atomic.Int64
	linger            time.Duration
}

func (c *countingRT) RoundTrip(r *http.Request) (*http.Response, error) {
	c.started.Add(1)
	c.inflight.Add(1)
	defer func() {
		time.Sleep(c.linger)
		c.inflight.Add(-1)
	}()
	return http.DefaultTransport.RoundTrip(r)
}

func TestCloseStopsBackground(t *testing.T) {
	f := newPoolFixture(t, acctA())
	f.seed(f.accts["rt-a"], "free-tier")
	f.opts.refreshEvery = 5 * time.Millisecond
	f.opts.versionEvery = 5 * time.Millisecond
	rt := &countingRT{linger: 10 * time.Millisecond}
	f.opts.httpClient = &http.Client{Transport: rt}
	br := f.start()
	deadline := time.Now().Add(5 * time.Second)
	for f.modelCalls.Load() < 3 || f.manifestCalls.Load() < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("loop did not tick: models %d manifest %d", f.modelCalls.Load(), f.manifestCalls.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}
	br.Close()
	select {
	case <-br.loopDone:
	default:
		t.Fatal("Close returned before the loop stopped")
	}
	if n := rt.inflight.Load(); n != 0 {
		t.Fatalf("%d calls still in flight after Close", n)
	}
	n := rt.started.Load()
	time.Sleep(50 * time.Millisecond)
	if rt.started.Load() != n {
		t.Fatal("background work after Close")
	}
	br.Close()
}

func TestCloseWaitsForOwnedWork(t *testing.T) {
	f := newPoolFixture(t, acctA())
	f.seed(f.accts["rt-a"], "free-tier")
	rt := &countingRT{linger: 20 * time.Millisecond}
	f.opts.httpClient = &http.Client{Transport: rt}
	br := f.start()
	l := mustPick(t, br, "gemini-4-neon", nil)
	base := rt.started.Load()
	f.block.Store(true) // token and quota calls now hang until the client gives up

	// A token refresh flight (the token has 1 minute left) and a bare-limit
	// quota re-read, both hanging when Close is called.
	f.clock.advance(59 * time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	picked := make(chan error, 1)
	go func() {
		_, err := br.pick(ctx, "claude-sonnet-4-6", nil) // not the model the report below cools
		picked <- err
	}()
	br.report(l, "gemini-4-neon", bareErr())
	deadline := time.Now().Add(5 * time.Second)
	for rt.started.Load() < base+2 {
		if time.Now().After(deadline) {
			t.Fatalf("calls did not start: %d", rt.started.Load()-base)
		}
		time.Sleep(time.Millisecond)
	}
	br.Close()
	if n := rt.inflight.Load(); n != 0 {
		t.Fatalf("Close returned with %d owned calls in flight", n)
	}
	cancel()
	<-picked

	// After Close nothing new starts: a fresh flight or re-read is refused.
	n := rt.started.Load()
	f.clock.advance(2 * time.Minute)
	if _, err := br.accessToken(context.Background(), br.accts[l.id]); !errors.Is(err, errClosed) {
		t.Fatalf("token after Close: %v", err)
	}
	br.report(l, "gemini-4-neon", bareErr())
	br.rereads.Wait()
	time.Sleep(20 * time.Millisecond)
	if rt.started.Load() != n {
		t.Fatal("a call started after Close")
	}
}

func TestRefreshKeepsOldValuesOnFailure(t *testing.T) {
	a := acctA()
	f := newPoolFixture(t, a)
	id := f.seed(a, "free-tier")
	br := f.start(id)
	f.mu.Lock()
	a.models = "not json"
	a.quota = "not json"
	f.mu.Unlock()
	br.Refresh(context.Background())
	if got := accountByID(t, br, id); len(got.Models) != 3 {
		t.Fatalf("models lost: %+v", got)
	}
}

// signInAgain plays a finished Sign in again for account a with a new refresh token.
func signInAgain(t *testing.T, f *poolFixture, br *Bridge, a *fakeAccount, refresh, access string) Account {
	t.Helper()
	f.mu.Lock()
	delete(f.accts, a.refresh)
	a.refresh, a.access = refresh, access
	f.accts[refresh] = a
	f.mu.Unlock()
	acc, err := br.addSignedIn(context.Background(),
		accountFile{Email: a.email, RefreshToken: refresh, Project: "p-" + a.email, Tier: "free-tier", Created: time.Now().UTC()},
		tokens{Access: access, Refresh: refresh, Expiry: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	return acc
}

func TestStaleReportAfterSignInAgain(t *testing.T) {
	a := acctA()
	f := newPoolFixture(t, a, acctB())
	id, idb := f.seed(a, "free-tier"), f.seed(f.accts["rt-b"], "free-tier")
	br := f.start(id, idb)
	old := mustPick(t, br, "gemini-4-neon", nil)
	br.report(mustPick(t, br, "claude-sonnet-4-6", nil), "claude-sonnet-4-6", &upstreamError{Status: 401})
	if accountByID(t, br, id).Status != StatusNeedsSignIn {
		t.Fatal("setup: a must need sign-in")
	}

	acc := signInAgain(t, f, br, a, "rt-a2", "at-a2")
	if acc.Status != StatusReady || len(acc.Models) != 3 {
		t.Fatalf("after sign-in: %+v", acc)
	}
	// The request that started on the old token fails now: nothing changes.
	br.report(old, "gemini-4-neon", &upstreamError{Status: 401})
	br.report(old, "gemini-4-neon", quotaErr(time.Hour))
	br.report(old, "gemini-4-neon", &upstreamError{Status: 500})
	br.report(old, "gemini-4-neon", bareErr())
	if got := accountByID(t, br, id); got.Status != StatusReady || got.Reason != "" {
		t.Fatalf("stale report applied: %+v", got)
	}
	l := mustPick(t, br, "gemini-4-neon", nil)
	if l.id != id || l.token != "at-a2" {
		t.Fatalf("pick: %+v", l)
	}
}

func TestSignInAgainKeepsCreated(t *testing.T) {
	a := acctA()
	f := newPoolFixture(t, a)
	id := f.seed(a, "free-tier")
	br := f.start(id)
	signInAgain(t, f, br, a, "rt-a2", "at-a2")
	accts, _ := br.loadAccounts()
	if got := accts[id]; got.RefreshToken != "rt-a2" || !got.Created.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Fatalf("file: %+v", got)
	}
}

func TestAddSignedInNewAccount(t *testing.T) {
	a := acctA()
	f := newPoolFixture(t, a)
	br := f.start()
	acc := signInAgain(t, f, br, a, "rt-a", "at-a")
	if acc.ID != accountID("a@x") || acc.Email != "a@x" || acc.Status != StatusReady || len(acc.Models) != 3 {
		t.Fatalf("account: %+v", acc)
	}
	if l := mustPick(t, br, "claude-sonnet-4-6", nil); l.id != acc.ID {
		t.Fatalf("pick: %+v", l)
	}
	if n := f.tokenCalls.Load(); n != 0 {
		t.Fatalf("the sign-in's access token must be used: %d token calls", n)
	}
}

func TestWaitUntilUnknownModelList(t *testing.T) {
	a := &fakeAccount{email: "a@x", refresh: "rt-a", access: "at-a", models: "not json"}
	f := newPoolFixture(t, a)
	id := f.seed(a, "free-tier")
	br := f.start(id)
	l := mustPick(t, br, "gemini-4-neon", nil) // the model list is not known: still tried
	br.report(l, "gemini-4-neon", quotaErr(time.Hour))
	want := f.clock.now().Add(time.Hour)
	var out *allOutError
	if _, err := br.pick(context.Background(), "gemini-4-neon", nil); !errors.As(err, &out) || !out.Until.Equal(want) {
		t.Fatalf("pick: %v", err)
	}
	if until, ok := br.WaitUntil("gemini-4-neon"); !ok || !until.Equal(want) {
		t.Fatalf("WaitUntil must agree with pick: %v %v", until, ok)
	}
}

func TestVerifyBlockStaysUntilOwnerRefresh(t *testing.T) {
	verify := &upstreamError{Status: 403, Code: "PERMISSION_DENIED", Reason: "VALIDATION_REQUIRED", ValidationURL: "https://v.example/x"}
	t.Run("background keeps it, Refresh lifts it", func(t *testing.T) {
		f := newPoolFixture(t, acctA())
		id := f.seed(f.accts["rt-a"], "free-tier")
		f.opts.refreshEvery = 5 * time.Millisecond
		br := f.start(id)
		br.report(mustPick(t, br, "gemini-4-neon", nil), "gemini-4-neon", verify)
		base := f.modelCalls.Load()
		deadline := time.Now().Add(5 * time.Second)
		for f.modelCalls.Load() < base+3 {
			if time.Now().After(deadline) {
				t.Fatal("background refresh did not run")
			}
			time.Sleep(5 * time.Millisecond)
		}
		if got := accountByID(t, br, id); got.Status != StatusBlocked {
			t.Fatalf("background refresh lifted the block: %+v", got)
		}
		// The Quota page's timer reloads without lifting it.
		if err := br.Reload(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got := accountByID(t, br, id); got.Status != StatusBlocked {
			t.Fatalf("Reload lifted the block: %+v", got)
		}
		if err := br.Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got := accountByID(t, br, id); got.Status != StatusReady {
			t.Fatalf("Refresh: %+v", got)
		}
	})
	t.Run("sign in again lifts it", func(t *testing.T) {
		a := acctA()
		f := newPoolFixture(t, a)
		id := f.seed(a, "free-tier")
		br := f.start(id)
		br.report(mustPick(t, br, "gemini-4-neon", nil), "gemini-4-neon", verify)
		if acc := signInAgain(t, f, br, a, "rt-a2", "at-a2"); acc.Status != StatusReady {
			t.Fatalf("sign in again: %+v", acc)
		}
	})
}

func TestVerifyWithoutURL(t *testing.T) {
	f := newPoolFixture(t, acctA())
	id := f.seed(f.accts["rt-a"], "free-tier")
	br := f.start(id)
	br.report(mustPick(t, br, "gemini-4-neon", nil), "gemini-4-neon", &upstreamError{Status: 403, Code: "PERMISSION_DENIED", Reason: "VALIDATION_REQUIRED"})
	if got := accountByID(t, br, id); got.Status != StatusBlocked || got.Reason != "Google asks you to verify this account." {
		t.Fatalf("status: %+v", got)
	}
}

func TestImageKeySeparateFromText(t *testing.T) {
	a := acctA()
	f := newPoolFixture(t, a)
	id := f.seed(a, "free-tier")
	br := f.start(id)
	img := imageKey("gemini-4-neon")
	if img != "image:gemini-4-neon" {
		t.Fatalf("imageKey: %q", img)
	}
	var out *allOutError

	// An image cooldown does not stop text.
	br.report(mustPick(t, br, img, nil), img, quotaErr(time.Hour))
	mustPick(t, br, "gemini-4-neon", nil)
	if _, err := br.pick(context.Background(), img, nil); !errors.As(err, &out) || out.Model != "gemini-4-neon" {
		t.Fatalf("image pick: %v", err)
	}
	if _, ok := br.WaitUntil("gemini-4-neon"); ok {
		t.Fatal("text is free")
	}
	if until, ok := br.WaitUntil(img); !ok || !until.Equal(f.clock.now().Add(time.Hour)) {
		t.Fatalf("image WaitUntil: %v %v", until, ok)
	}

	// A text cooldown does not stop images.
	f.clock.advance(time.Hour + time.Second)
	br.report(mustPick(t, br, "gemini-4-neon", nil), "gemini-4-neon", quotaErr(time.Hour))
	mustPick(t, br, img, nil)
	if _, err := br.pick(context.Background(), "gemini-4-neon", nil); !errors.As(err, &out) {
		t.Fatalf("text pick: %v", err)
	}

	// A Gemini pool at 0% stops both.
	f.clock.advance(time.Hour + time.Second)
	f.setQuota(a, quotaJSON("Gemini models", "5h", 0, f.clock.now().Add(3*time.Hour)))
	if err := br.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"gemini-4-neon", img} {
		if until, ok := br.WaitUntil(k); !ok || !until.Equal(f.clock.now().Add(3*time.Hour)) {
			t.Fatalf("%s: %v %v", k, until, ok)
		}
	}
}

// The first model read does not wait for a slow auto-updater manifest.
func TestFirstRefreshBeforeManifest(t *testing.T) {
	a := acctA()
	f := newPoolFixture(t, a)
	id := f.seed(a, "free-tier")
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	}))
	t.Cleanup(slow.Close)
	f.opts.manifestURL = slow.URL + "/manifest"
	start := time.Now()
	br := f.start(id)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("first refresh took %v", d)
	}
	if len(br.Models()) == 0 {
		t.Fatal("no models after the first refresh")
	}
}

// A failed model read is retried after 1 minute, doubling up to the normal
// refresh interval, instead of waiting 30 minutes.
func TestModelReadRetriedSooner(t *testing.T) {
	b := &Bridge{}
	for n, want := range map[int]time.Duration{1: time.Minute, 2: 2 * time.Minute, 3: 4 * time.Minute,
		5: 16 * time.Minute, 6: 30 * time.Minute, 64: 30 * time.Minute} {
		if got := b.modelRetryDelay(n); got != want {
			t.Errorf("delay(%d) = %v, want %v", n, got, want)
		}
	}

	a := acctA()
	a.models = "not json"
	f := newPoolFixture(t, a)
	id := f.seed(a, "free-tier")
	f.opts.modelRetryFirst = 40 * time.Millisecond
	br := f.start(id)
	if len(br.Models()) != 0 {
		t.Fatalf("models known after a failed read: %v", br.Models())
	}
	deadline := time.Now().Add(3 * time.Second)
	for f.modelCalls.Load() < 3 { // the first read and two retries
		if time.Now().After(deadline) {
			t.Fatalf("model read not retried: %d calls", f.modelCalls.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.mu.Lock()
	a.models = modelsJSON("gemini-4-neon-high")
	f.mu.Unlock()
	for len(br.Models()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("models still unknown")
		}
		time.Sleep(5 * time.Millisecond)
	}
	calls := f.modelCalls.Load()
	time.Sleep(300 * time.Millisecond)
	if n := f.modelCalls.Load(); n != calls {
		t.Errorf("retried after a good read: %d calls, then %d", calls, n)
	}
}

func TestRefreshAccountOnlyThatAccount(t *testing.T) {
	a, b := acctA(), acctB()
	f := newPoolFixture(t, a, b)
	ida, idb := f.seed(a, "free-tier"), f.seed(b, "free-tier")
	br := f.start(ida, idb)
	f.clock.advance(time.Minute)
	before := f.modelCalls.Load()
	if err := br.RefreshAccount(context.Background(), ida); err != nil {
		t.Fatal(err)
	}
	if got := f.modelCalls.Load() - before; got != 1 {
		t.Fatalf("model list calls: %d, want 1", got)
	}
	ga, gb := accountByID(t, br, ida), accountByID(t, br, idb)
	if ga.LastRefreshed == nil || !ga.LastRefreshed.Equal(f.clock.now()) {
		t.Fatalf("a not refreshed now: %+v", ga.LastRefreshed)
	}
	if gb.LastRefreshed == nil || gb.LastRefreshed.Equal(f.clock.now()) {
		t.Fatalf("b was refreshed too: %+v", gb.LastRefreshed)
	}
	if err := br.RefreshAccount(context.Background(), "nope"); !errors.Is(err, ErrUnknownAccount) {
		t.Fatalf("unknown id: %v", err)
	}
}

func TestRefreshAccountReportsFailedRead(t *testing.T) {
	a := acctA()
	f := newPoolFixture(t, a)
	id := f.seed(a, "free-tier")
	br := f.start(id)
	f.mu.Lock()
	a.models, a.quota = "not json", "not json"
	f.mu.Unlock()
	if err := br.RefreshAccount(context.Background(), id); err == nil {
		t.Fatal("want an error when both reads fail")
	}
}

func TestLastRefreshedSet(t *testing.T) {
	a := acctA()
	f := newPoolFixture(t, a)
	id := f.seed(a, "free-tier")
	// Load the pool with no refresh done yet: the loop's reads hang.
	f.block.Store(true)
	br, err := Start(context.Background(), f.opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := accountByID(t, br, id); got.LastRefreshed != nil {
		t.Fatalf("before the first refresh: %v", got.LastRefreshed)
	}
	br.Close()
	f.block.Store(false)
	br2 := f.start(id)
	got := accountByID(t, br2, id)
	if got.LastRefreshed == nil || !got.LastRefreshed.Equal(f.clock.now()) {
		t.Fatalf("after refresh: %v", got.LastRefreshed)
	}
}

func TestDisabledSkipped(t *testing.T) {
	a, b := acctA(), acctB()
	f := newPoolFixture(t, a, b)
	ida, idb := f.seed(a, "free-tier"), f.seed(b, "free-tier")
	br := f.start(ida, idb)
	br.SetDisabled([]string{ida})
	if l := mustPick(t, br, "gemini-4-neon", nil); l.id != idb {
		t.Fatalf("served by %s, want b", l.id)
	}
	if got := accountByID(t, br, ida); got.Status != StatusDisabled || got.Reason != "Turned off" {
		t.Fatalf("a: %+v", got)
	}
	br.SetDisabled([]string{ida, idb})
	_, err := br.pick(context.Background(), "gemini-4-neon", nil)
	var out *allOutError
	if !errors.As(err, &out) {
		t.Fatalf("pick: %v", err)
	}
	if len(br.Models()) != 0 {
		t.Fatalf("models: %+v", br.Models())
	}
	if _, ok := br.WaitUntil("gemini-4-neon"); ok {
		t.Fatal("WaitUntil must ignore disabled accounts")
	}
	for _, acc := range br.Accounts() {
		if acc.Status != StatusDisabled {
			t.Fatalf("%s: %s", acc.ID, acc.Status)
		}
	}
	// A turned-off account is still refreshed.
	before := f.modelCalls.Load()
	if err := br.RefreshAccount(context.Background(), ida); err != nil {
		t.Fatal(err)
	}
	if f.modelCalls.Load() != before+1 {
		t.Fatal("disabled account was not refreshed")
	}
	br.SetDisabled(nil)
	if l := mustPick(t, br, "gemini-4-neon", nil); l.id != ida {
		t.Fatalf("after turning on: %s", l.id)
	}
	// Both accounts out of quota: WaitUntil only counts accounts that are on.
	const m = "gemini-4-neon"
	br.report(mustPick(t, br, m, nil), m, quotaErr(time.Hour))
	br.report(mustPick(t, br, m, nil), m, quotaErr(2*time.Hour))
	if _, ok := br.WaitUntil(m); !ok {
		t.Fatal("both on and out of quota: WaitUntil must answer")
	}
	br.SetDisabled([]string{ida, idb})
	if until, ok := br.WaitUntil(m); ok {
		t.Fatalf("both turned off: WaitUntil %v", until)
	}
}

func TestDisabledKeptAfterSignInAgain(t *testing.T) {
	a := acctA()
	f := newPoolFixture(t, a)
	id := f.seed(a, "free-tier")
	br := f.start(id)
	br.SetDisabled([]string{id})
	if acc := signInAgain(t, f, br, a, "rt-a2", "at-a2"); acc.Status != StatusDisabled {
		t.Fatalf("after sign-in: %+v", acc)
	}
	if got := accountByID(t, br, id); got.Status != StatusDisabled {
		t.Fatalf("%+v", got)
	}
}

func TestDisabledSeededFromOptions(t *testing.T) {
	a := acctA()
	f := newPoolFixture(t, a)
	id := f.seed(a, "free-tier")
	f.opts.Disabled = []string{id}
	br := f.start(id)
	if got := accountByID(t, br, id); got.Status != StatusDisabled {
		t.Fatalf("%+v", got)
	}
}

func TestCooldownsListed(t *testing.T) {
	a := acctA()
	f := newPoolFixture(t, a)
	id := f.seed(a, "free-tier")
	br := f.start(id)
	if got := accountByID(t, br, id); len(got.Cooldowns) != 0 {
		t.Fatalf("fresh: %+v", got.Cooldowns)
	}
	const m = "claude-sonnet-4-6"
	br.report(mustPick(t, br, m, nil), m, quotaErr(time.Hour))
	want := f.clock.now().Add(time.Hour)
	got := accountByID(t, br, id).Cooldowns
	if len(got) != 1 || got[0].Model != m || !got[0].Until.Equal(want) {
		t.Fatalf("cooldowns: %+v", got)
	}
	br.report(mustPick(t, br, "gemini-4-neon", nil), "gemini-4-neon", &upstreamError{Status: 500})
	got = accountByID(t, br, id).Cooldowns
	if len(got) != 2 || got[0].Model != "" || got[1].Model != m {
		t.Fatalf("with aside: %+v", got)
	}
	f.clock.advance(2 * time.Hour)
	if got := accountByID(t, br, id).Cooldowns; len(got) != 0 {
		t.Fatalf("expired: %+v", got)
	}
}
