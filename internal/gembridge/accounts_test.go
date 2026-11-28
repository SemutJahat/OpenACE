package gembridge

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"openace/internal/gembridge/cookies"
	"openace/internal/gembridge/gemini"
	"openace/internal/gembridge/server"
	"openace/internal/gembridge/transport"
)

// testSealer seals with AES-GCM under a random key.
type testSealer struct{ aead cipher.AEAD }

func newTestSealer(t *testing.T) *testSealer {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		t.Fatal(err)
	}
	return &testSealer{aead: g}
}

func (s *testSealer) Seal(p []byte) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return s.aead.Seal(nonce, nonce, p, nil), nil
}

func (s *testSealer) Open(b []byte) ([]byte, error) {
	n := s.aead.NonceSize()
	if len(b) < n {
		return nil, errors.New("short")
	}
	return s.aead.Open(nil, b[:n], b[n:], nil)
}

// fakeUser is one Google account as the fake upstream knows it. The account a
// cookie header belongs to is picked by its SID value.
type fakeUser struct {
	email     string
	models    []string
	quota     []gemini.QuotaBucket
	bootErrs  []error // returned by successive Bootstrap calls, then nil
	block     bool    // Bootstrap waits for the context to end
	modelsErr error   // returned by AvailableModels
	boots     int
}

type fakeUpstream struct {
	mu     sync.Mutex
	users  map[string]*fakeUser
	booted chan struct{}
}

func (f *fakeUpstream) user(sid string) fakeUser {
	f.mu.Lock()
	defer f.mu.Unlock()
	return *f.users[sid]
}

func (f *fakeUpstream) set(sid string, fn func(u *fakeUser)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f.users[sid])
}

// factory builds a client for an account from the cookies in its file.
func (f *fakeUpstream) factory(a *server.AccountState) server.UpstreamClient {
	sid := ""
	if rec, _, err := cookies.LoadAccountFile(a.FilePath); err == nil {
		sid = cookies.ParseHeader(rec.Cookies)["SID"]
	}
	return &fakeClient{f: f, sid: sid}
}

type fakeClient struct {
	f   *fakeUpstream
	sid string
}

var errNoUser = transport.NewUpstreamError("redirected to Google sign-in", 401, "upstream_auth_error", nil, nil)

func (c *fakeClient) Bootstrap(ctx context.Context) error {
	c.f.mu.Lock()
	u := c.f.users[c.sid]
	if u == nil {
		c.f.mu.Unlock()
		return errNoUser
	}
	u.boots++
	block := u.block
	var err error
	if len(u.bootErrs) > 0 {
		err, u.bootErrs = u.bootErrs[0], u.bootErrs[1:]
	}
	booted := c.f.booted
	c.f.mu.Unlock()
	if block {
		if booted != nil {
			booted <- struct{}{}
		}
		<-ctx.Done()
		return ctx.Err()
	}
	return err
}

func (c *fakeClient) AvailableModels(ctx context.Context, force bool) (*gemini.AvailableModelsResult, error) {
	c.f.mu.Lock()
	defer c.f.mu.Unlock()
	u := c.f.users[c.sid]
	if u == nil {
		return nil, errNoUser
	}
	if u.modelsErr != nil {
		return nil, u.modelsErr
	}
	res := &gemini.AvailableModelsResult{Status: 200, Capacity: 2}
	for _, m := range u.models {
		res.Models = append(res.Models, gemini.ModelInfo{ModelID: m, ModelName: m, DisplayName: strings.ToUpper(m)})
	}
	return res, nil
}

func (c *fakeClient) GetQuota(ctx context.Context) []gemini.QuotaBucket {
	c.f.mu.Lock()
	defer c.f.mu.Unlock()
	if u := c.f.users[c.sid]; u != nil {
		return append([]gemini.QuotaBucket(nil), u.quota...)
	}
	return nil
}

func (c *fakeClient) Email() string {
	c.f.mu.Lock()
	defer c.f.mu.Unlock()
	if u := c.f.users[c.sid]; u != nil {
		return u.email
	}
	return ""
}

func (c *fakeClient) UploadFile(ctx context.Context, data []byte, filename, contentType string) (gemini.UploadedFile, error) {
	return gemini.UploadedFile{}, errors.New("not supported")
}

func (c *fakeClient) StreamGenerateLive(ctx context.Context, promptText string, opts gemini.StreamOptions, onFrame func(update *gemini.LineParseResult) error) (*gemini.StreamResponse, error) {
	return nil, errors.New("not supported")
}

func (c *fakeClient) RotateCookies(ctx context.Context) (*cookies.RotateResult, error) {
	return &cookies.RotateResult{Status: 200}, nil
}

func (c *fakeClient) ReloadFromDiskIfNewer() bool { return false }
func (c *fakeClient) InvalidateAuth()             {}

// hdr is a cookie header for the fake user sid.
func hdr(sid, sapisid string) string {
	return "SID=" + sid + "; SAPISID=" + sapisid + "; __Secure-1PSID=psid-" + sid + "; __Secure-1PSIDTS=ts-" + sid
}

func startFake(t *testing.T, order ...string) (*Bridge, *fakeUpstream) {
	t.Helper()
	f := &fakeUpstream{users: map[string]*fakeUser{}}
	for _, name := range []string{"alice", "bob", "carl", "dan", "eve"} {
		f.users[name] = &fakeUser{email: name + "@example.com", models: []string{"gemini-4-neon"}}
	}
	t.Cleanup(func() { cookies.SetSealer(nil) })
	b, err := Start(context.Background(), Options{
		Home:     filepath.Join(t.TempDir(), "gemini-bridge"),
		Sealer:   newTestSealer(t),
		Order:    order,
		upstream: f.factory,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return b, f
}

func mustImport(t *testing.T, b *Bridge, header string) Account {
	t.Helper()
	a, err := b.Import(context.Background(), header)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	return a
}

func accountIDs(b *Bridge) []string {
	var ids []string
	for _, a := range b.Accounts() {
		ids = append(ids, a.ID)
	}
	return ids
}

func findAccount(t *testing.T, b *Bridge, id string) Account {
	t.Helper()
	for _, a := range b.Accounts() {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("no account %q in %v", id, accountIDs(b))
	return Account{}
}

func savedCookies(t *testing.T, b *Bridge, id string) *cookies.CredentialFile {
	t.Helper()
	rec, _, err := cookies.LoadAccountFile(filepath.Join(b.opts.Home, "accounts", id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func spent(id string, reset time.Time) gemini.QuotaBucket {
	label := map[string]string{"5h": "5h Window", "weekly": "Weekly Pool"}[id]
	return gemini.QuotaBucket{ID: id, Label: label, Total: 2400, Remaining: 0, ResetAt: reset.UTC().Format(time.RFC3339)}
}

func TestAccountsHaveNoCookies(t *testing.T) {
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(old) })
	b, f := startFake(t)
	a := mustImport(t, b, hdr("alice", "secret-value"))
	if a.ID != "alice" || a.Email != "alice@example.com" || a.Status != StatusReady {
		t.Fatalf("account %+v", a)
	}
	raw, err := json.Marshal(b.Accounts())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "secret-value") || strings.Contains(string(raw), "psid-alice") {
		t.Fatalf("cookie in accounts: %s", raw)
	}
	// The account file on disk is sealed.
	file, err := os.ReadFile(filepath.Join(b.opts.Home, "accounts", "alice.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(file), "secret-value") {
		t.Fatal("account file is plain")
	}

	// A probe error that echoes the cookie never carries it out.
	f.set("eve", func(u *fakeUser) { u.bootErrs = []error{errors.New("upstream said: bad SAPISID=secret-other here")} })
	_, err = b.Import(context.Background(), hdr("eve", "secret-other"))
	if err == nil {
		t.Fatal("eve imported")
	}
	if strings.Contains(err.Error(), "secret-other") || strings.Contains(err.Error(), "psid-eve") {
		t.Fatalf("cookie in error: %v", err)
	}
	// Nor does the log.
	f.set("carl", func(u *fakeUser) {
		u.bootErrs = []error{transport.NewUpstreamError("rejected SAPISID=secret-third", 403, "account_banned", nil, nil)}
	})
	if _, err := b.Import(context.Background(), hdr("carl", "secret-third")); err == nil {
		t.Fatal("carl imported")
	}
	if !strings.Contains(logs.String(), "import probe failed") {
		t.Fatalf("probe failure not logged: %q", logs.String())
	}
	for _, secret := range []string{"secret-value", "secret-other", "secret-third", "psid-", "ts-alice"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("cookie %q in log: %s", secret, logs.String())
		}
	}

	for _, h := range []string{"", "not a cookie header", "SID=alice; HSID=x", "[not json"} {
		_, err := b.Import(context.Background(), h)
		if !errors.Is(err, ErrNoSession) {
			t.Fatalf("header %q: err %v", h, err)
		}
		if err.Error() != "no Google session in that sign-in" {
			t.Fatalf("text %q", err.Error())
		}
	}
}

func TestImportSameEmailReplaces(t *testing.T) {
	b, _ := startFake(t)
	mustImport(t, b, hdr("alice", "first"))
	a := mustImport(t, b, hdr("alice", "second"))
	if a.ID != "alice" {
		t.Fatalf("id %q", a.ID)
	}
	if ids := accountIDs(b); !reflect.DeepEqual(ids, []string{"alice"}) {
		t.Fatalf("accounts %v", ids)
	}
	if got := cookies.ExtractSAPISID(savedCookies(t, b, "alice").Cookies); got != "second" {
		t.Fatalf("file has SAPISID %q", got)
	}
	entries, _ := os.ReadDir(filepath.Join(b.opts.Home, "accounts"))
	if len(entries) != 1 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("accounts dir %v", names)
	}
}

func TestImportProbeRetriesOnce(t *testing.T) {
	b, f := startFake(t)
	f.set("bob", func(u *fakeUser) {
		u.bootErrs = []error{transport.NewUpstreamError("blip", 503, "upstream_transient", nil, nil)}
	})
	if _, err := b.Import(context.Background(), hdr("bob", "x")); err != nil {
		t.Fatalf("import after one transient error: %v", err)
	}
	if n := f.user("bob").boots; n != 2 {
		t.Fatalf("boots %d", n)
	}

	// A non-transient error is not retried.
	f.set("carl", func(u *fakeUser) {
		u.bootErrs = []error{transport.NewUpstreamError("restricted", 403, "account_banned", nil, nil)}
	})
	if _, err := b.Import(context.Background(), hdr("carl", "x")); err == nil {
		t.Fatal("carl imported")
	}
	if n := f.user("carl").boots; n != 1 {
		t.Fatalf("carl boots %d", n)
	}
	if ids := accountIDs(b); !reflect.DeepEqual(ids, []string{"bob"}) {
		t.Fatalf("accounts %v", ids)
	}
}

func listTree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out = append(out, p)
		return nil
	})
	sort.Strings(out)
	return out
}

func TestImportCancelledLeavesNothing(t *testing.T) {
	b, f := startFake(t)
	f.booted = make(chan struct{}, 1)
	f.set("dan", func(u *fakeUser) { u.block = true })
	before := listTree(t, b.opts.Home)

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-f.booted
		cancel()
	}()
	_, err := b.Import(ctx, hdr("dan", "x"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	if ids := accountIDs(b); len(ids) != 0 {
		t.Fatalf("accounts %v", ids)
	}
	if after := listTree(t, b.opts.Home); !reflect.DeepEqual(before, after) {
		t.Fatalf("home changed:\nbefore %v\nafter  %v", before, after)
	}
}

func TestModelsCountsResting(t *testing.T) {
	b, f := startFake(t)
	reset := time.Now().Add(3 * time.Hour).Truncate(time.Second)
	f.set("alice", func(u *fakeUser) { u.quota = []gemini.QuotaBucket{spent("5h", reset)} })
	f.set("bob", func(u *fakeUser) { u.models = []string{"gemini-4-solo"} })
	mustImport(t, b, hdr("alice", "x"))
	mustImport(t, b, hdr("bob", "x"))

	f.set("bob", func(u *fakeUser) {
		u.modelsErr = transport.NewUpstreamError("account banned or restricted upstream (TOS_VIOLATION)", 403, "account_banned", nil, nil)
	})
	if err := b.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}

	alice := findAccount(t, b, "alice")
	if alice.Status != StatusResting || alice.Reason != "5h window used up" {
		t.Fatalf("alice %q %q", alice.Status, alice.Reason)
	}
	if len(alice.Quota) != 1 || alice.Quota[0].Label != "5h Window" || !alice.Quota[0].ResetAt.Equal(reset) {
		t.Fatalf("alice quota %+v", alice.Quota)
	}
	bob := findAccount(t, b, "bob")
	if bob.Status != StatusBlocked || !strings.Contains(bob.Reason, "TOS_VIOLATION") {
		t.Fatalf("bob %q %q", bob.Status, bob.Reason)
	}

	got := b.Models()
	want := []Model{{ID: "gemini-4-neon", Label: "GEMINI-4-NEON"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("models %+v", got)
	}
}

func TestCooldownShowsResetTime(t *testing.T) {
	b, f := startFake(t)
	reset := time.Now().Add(40 * time.Minute).Truncate(time.Second)
	f.set("alice", func(u *fakeUser) {
		u.quota = []gemini.QuotaBucket{
			{ID: "5h", Label: "5h Window", Total: 2400, Remaining: 1800},
			{ID: "sub:gemini-4-neon", Label: "gemini-4-neon", Total: 1, Remaining: 0, Synthetic: true, ResetAt: reset.UTC().Format(time.RFC3339)},
		}
	})
	a := mustImport(t, b, hdr("alice", "x"))
	if a.Status != StatusResting || a.Reason != "gemini-4-neon cooldown" {
		t.Fatalf("status %q %q", a.Status, a.Reason)
	}
	var cd *Quota
	for i := range a.Quota {
		if a.Quota[i].Label == "gemini-4-neon cooldown" {
			cd = &a.Quota[i]
		}
	}
	if cd == nil || !cd.ResetAt.Equal(reset) || cd.Remaining != 0 || cd.Total != 0 {
		t.Fatalf("quota %+v", a.Quota)
	}
	if len(a.Quota) != 2 || a.Quota[0].Label != "5h Window" {
		t.Fatalf("quota %+v", a.Quota)
	}
	if at, ok := b.WaitUntil("gemini-4-neon"); !ok || !at.Equal(reset) {
		t.Fatalf("wait %v %v", at, ok)
	}
}

func TestModelsSkipsNeedsSignIn(t *testing.T) {
	b, f := startFake(t)
	f.set("bob", func(u *fakeUser) { u.models = []string{"gemini-4-solo"} })
	mustImport(t, b, hdr("alice", "x"))
	mustImport(t, b, hdr("bob", "x"))
	f.set("bob", func(u *fakeUser) {
		u.modelsErr = transport.NewUpstreamError("redirected to Google sign-in", 401, "auth_redirect", nil, nil)
	})
	b.Refresh(context.Background())
	if bob := findAccount(t, b, "bob"); bob.Status != StatusNeedsSignIn {
		t.Fatalf("bob %q %q", bob.Status, bob.Reason)
	}
	if got := b.Models(); len(got) != 1 || got[0].ID != "gemini-4-neon" {
		t.Fatalf("models %+v", got)
	}
}

func TestWaitUntilEarliestReset(t *testing.T) {
	b, f := startFake(t)
	day := time.Now().Add(24 * time.Hour)
	early := time.Date(day.Year(), day.Month(), day.Day(), 10, 52, 0, 0, time.Local)
	late := time.Date(day.Year(), day.Month(), day.Day(), 11, 30, 0, 0, time.Local)
	f.set("alice", func(u *fakeUser) { u.quota = []gemini.QuotaBucket{spent("5h", late)} })
	f.set("bob", func(u *fakeUser) { u.quota = []gemini.QuotaBucket{spent("weekly", early)} })
	mustImport(t, b, hdr("alice", "x"))
	mustImport(t, b, hdr("bob", "x"))

	at, ok := b.WaitUntil("gemini-4-neon")
	if !ok || !at.Equal(early) {
		t.Fatalf("wait %v %v, want %v", at, ok, early)
	}
	if bob := findAccount(t, b, "bob"); bob.Status != StatusResting || bob.Reason != "weekly pool used up" {
		t.Fatalf("bob %q %q", bob.Status, bob.Reason)
	}
	if _, ok := b.WaitUntil("gemini-9-nobody"); ok {
		t.Fatal("unknown model waits")
	}

	f.set("bob", func(u *fakeUser) {
		u.quota = []gemini.QuotaBucket{{ID: "weekly", Label: "Weekly Pool", Total: 2400, Remaining: 900, ResetAt: early.UTC().Format(time.RFC3339)}}
	})
	if err := b.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if bob := findAccount(t, b, "bob"); bob.Status != StatusReady {
		t.Fatalf("bob %q %q", bob.Status, bob.Reason)
	}
	if at, ok := b.WaitUntil("gemini-4-neon"); ok {
		t.Fatalf("waits until %v with a ready account", at)
	}
}

func TestAccountsFollowOrder(t *testing.T) {
	b, _ := startFake(t, "carl", "alice")
	mustImport(t, b, hdr("alice", "x"))
	mustImport(t, b, hdr("bob", "x"))
	mustImport(t, b, hdr("carl", "x"))
	if ids := accountIDs(b); !reflect.DeepEqual(ids, []string{"carl", "alice", "bob"}) {
		t.Fatalf("order %v", ids)
	}
	b.SetOrder([]string{"bob", "carl", "alice"})
	if ids := accountIDs(b); !reflect.DeepEqual(ids, []string{"bob", "carl", "alice"}) {
		t.Fatalf("order after SetOrder %v", ids)
	}
	if prio := b.srv.Config().AccountPriority; !reflect.DeepEqual(prio, []string{"bob", "carl", "alice"}) {
		t.Fatalf("gsb priority %v", prio)
	}
	// A later import keeps the order; an id not in it goes last.
	mustImport(t, b, hdr("alice", "y"))
	mustImport(t, b, hdr("dan", "x"))
	if ids := accountIDs(b); !reflect.DeepEqual(ids, []string{"bob", "carl", "alice", "dan"}) {
		t.Fatalf("order after import %v", ids)
	}
}

func TestDeleteRemovesFile(t *testing.T) {
	b, _ := startFake(t)
	mustImport(t, b, hdr("alice", "x"))
	mustImport(t, b, hdr("bob", "x"))
	if err := b.Delete("alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(b.opts.Home, "accounts", "alice.json")); !os.IsNotExist(err) {
		t.Fatalf("file still there: %v", err)
	}
	if ids := accountIDs(b); !reflect.DeepEqual(ids, []string{"bob"}) {
		t.Fatalf("accounts %v", ids)
	}
	if err := b.Delete("alice"); !errors.Is(err, ErrUnknownAccount) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestImportForOtherAccount(t *testing.T) {
	b, _ := startFake(t)
	mustImport(t, b, hdr("alice", "orig"))
	_, err := b.ImportFor(context.Background(), "alice", hdr("bob", "x"))
	if !errors.Is(err, ErrOtherAccount) {
		t.Fatalf("err %v", err)
	}
	if !strings.Contains(err.Error(), "bob@example.com") {
		t.Fatalf("no email in %q", err.Error())
	}
	if ids := accountIDs(b); !reflect.DeepEqual(ids, []string{"alice"}) {
		t.Fatalf("accounts %v", ids)
	}
	if got := cookies.ExtractSAPISID(savedCookies(t, b, "alice").Cookies); got != "orig" {
		t.Fatalf("alice file changed: %q", got)
	}
	if entries, _ := os.ReadDir(filepath.Join(b.opts.Home, "accounts")); len(entries) != 1 {
		t.Fatalf("accounts dir has %d entries", len(entries))
	}
	if _, err := b.ImportFor(context.Background(), "nobody", hdr("alice", "x")); !errors.Is(err, ErrUnknownAccount) {
		t.Fatalf("import for unknown id: %v", err)
	}
}

func TestImportForSameAccount(t *testing.T) {
	b, _ := startFake(t)
	mustImport(t, b, hdr("alice", "orig"))
	a, err := b.ImportFor(context.Background(), "alice", hdr("alice", "fresh"))
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != "alice" || a.Status != StatusReady {
		t.Fatalf("account %+v", a)
	}
	if got := cookies.ExtractSAPISID(savedCookies(t, b, "alice").Cookies); got != "fresh" {
		t.Fatalf("file has %q", got)
	}
	if ids := accountIDs(b); !reflect.DeepEqual(ids, []string{"alice"}) {
		t.Fatalf("accounts %v", ids)
	}
}

func TestImportForClearsQuarantine(t *testing.T) {
	b, f := startFake(t)
	mustImport(t, b, hdr("bob", "orig"))
	f.set("bob", func(u *fakeUser) {
		u.modelsErr = transport.NewUpstreamError("account banned or restricted upstream (TOS_VIOLATION)", 403, "account_banned", nil, nil)
	})
	b.Refresh(context.Background())
	if bob := findAccount(t, b, "bob"); bob.Status != StatusBlocked {
		t.Fatalf("bob %q", bob.Status)
	}
	f.set("bob", func(u *fakeUser) { u.modelsErr = nil })
	a, err := b.ImportFor(context.Background(), "bob", hdr("bob", "fresh"))
	if err != nil {
		t.Fatal(err)
	}
	if a.Status != StatusReady || a.Reason != "" {
		t.Fatalf("after sign-in %q %q", a.Status, a.Reason)
	}
	if rec := savedCookies(t, b, "bob"); rec.Quarantined || rec.QuarantineReason != "" {
		t.Fatalf("file still quarantined: %v %q", rec.Quarantined, rec.QuarantineReason)
	}
}

func TestImportForFixesNeedsSignIn(t *testing.T) {
	b, f := startFake(t)
	mustImport(t, b, hdr("bob", "orig"))
	f.set("bob", func(u *fakeUser) {
		u.modelsErr = transport.NewUpstreamError("could not extract SNlM0e (at token); the saved session is expired", 401, "upstream_auth_error", nil, nil)
	})
	b.Refresh(context.Background())
	bob := findAccount(t, b, "bob")
	if bob.Status != StatusNeedsSignIn {
		t.Fatalf("bob %q %q", bob.Status, bob.Reason)
	}
	f.set("bob", func(u *fakeUser) { u.modelsErr = nil })
	a, err := b.ImportFor(context.Background(), "bob", hdr("bob", "fresh"))
	if err != nil {
		t.Fatal(err)
	}
	if a.Status != StatusReady {
		t.Fatalf("after sign-in %q %q", a.Status, a.Reason)
	}
}

func TestLogin(t *testing.T) {
	b, _ := startFake(t)
	oldFind, oldRun, oldTimeout := findBrowser, runBrowserLogin, loginTimeout
	t.Cleanup(func() { findBrowser, runBrowserLogin, loginTimeout = oldFind, oldRun, oldTimeout })

	runBrowserLogin = func(ctx context.Context, bin string) (string, error) {
		t.Error("browser launched without a browser")
		return "", nil
	}
	findBrowser = func() string { return "" }
	if _, err := b.Login(context.Background()); !errors.Is(err, ErrNoBrowser) {
		t.Fatalf("no browser: %v", err)
	}

	findBrowser = func() string { return "/fake/chrome" }
	loginTimeout = 50 * time.Millisecond
	runBrowserLogin = func(ctx context.Context, bin string) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	}
	if _, err := b.Login(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline: %v", err)
	}

	runBrowserLogin = func(ctx context.Context, bin string) (string, error) {
		if bin != "/fake/chrome" {
			t.Errorf("bin %q", bin)
		}
		return hdr("alice", "x"), nil
	}
	got, err := b.Login(context.Background())
	if err != nil || got != hdr("alice", "x") {
		t.Fatalf("login %q %v", got, err)
	}
}
