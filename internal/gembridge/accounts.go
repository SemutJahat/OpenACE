package gembridge

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"openace/internal/gembridge/cookies"
	"openace/internal/gembridge/gemini"
	"openace/internal/gembridge/server"
)

// Account statuses.
const (
	StatusReady       = "ready"
	StatusResting     = "resting"
	StatusNeedsSignIn = "needs_sign_in"
	StatusBlocked     = "blocked"
)

// Quota is one quota window of an account.
type Quota struct {
	Label            string
	Remaining, Total int
	ResetAt          time.Time
}

// Account is what OpenACE shows of one Google account. It has no cookie field.
type Account struct {
	ID, Email, Status, Reason string
	Models                    []string
	Quota                     []Quota
	LastUsed                  *time.Time
}

// Model is one model the bridge can serve.
type Model struct {
	ID, Label string
}

var (
	// ErrNoBrowser means no Chrome-family browser was found for Login.
	ErrNoBrowser = errors.New("no Chrome-family browser found")
	// ErrNoSession means the cookies hold no Google session.
	ErrNoSession = errors.New("no Google session in that sign-in")
	// ErrOtherAccount means ImportFor got a sign-in for a different Google
	// account; the error text names that account's email.
	ErrOtherAccount = errors.New("that sign-in is for another Google account")
	// ErrLoginBusy means a Login is already waiting for the user.
	ErrLoginBusy = errors.New("a Google sign-in window is already open")
	// ErrUnknownAccount means no loaded account has the id given to Delete
	// or ImportFor.
	ErrUnknownAccount = server.ErrAccountNotFound
)

// Browser login hooks; tests replace them so no browser is launched.
var (
	findBrowser     = func() string { return cookies.FindBrowserBinary("") }
	runBrowserLogin = func(ctx context.Context, bin string) (string, error) {
		res, err := cookies.RunIsolatedBrowserLogin(ctx, bin)
		if err != nil {
			return "", err
		}
		return res.CookieHeader, nil
	}
	loginTimeout = 5 * time.Minute
)

// Accounts lists the accounts in Order; ids not in Order come last.
func (b *Bridge) Accounts() []Account {
	now := b.srv.Now()
	views := b.srv.AccountViews()
	out := make([]Account, 0, len(views))
	for _, v := range views {
		out = append(out, toAccount(v, now))
	}
	return out
}

func toAccount(v server.AccountView, now time.Time) Account {
	a := Account{ID: v.ID, Email: v.Email}
	a.Status, a.Reason = accountStatus(v, now)
	for _, m := range v.Models {
		a.Models = append(a.Models, m.ModelName)
	}
	for _, q := range v.Quota {
		reset := parseReset(q.ResetAt)
		if isSynthetic(q) {
			// gsb's per-model cooldown after repeated limits: shown while active
			// so the UI can say when the model is tried again.
			if reset.After(now) {
				a.Quota = append(a.Quota, Quota{Label: bucketLabel(q), ResetAt: reset})
			}
			continue
		}
		a.Quota = append(a.Quota, Quota{Label: q.Label, Remaining: q.Remaining, Total: q.Total, ResetAt: reset})
	}
	if !v.LastUsed.IsZero() {
		t := v.LastUsed
		a.LastUsed = &t
	}
	return a
}

// accountStatus maps gsb's account state to the four OpenACE statuses.
//
// gsb quarantines only when Google restricts the account (code account_banned);
// a rejected session is recorded as an auth error on the last model listing or
// request, which gsb reports as "expired". So needs_sign_in is gsb's expired
// verdict, or a quarantine whose reason reads like an auth failure; any other
// quarantine (or ban-like error) is blocked with gsb's reason.
func accountStatus(v server.AccountView, now time.Time) (string, string) {
	if v.Disabled {
		return StatusBlocked, "paused"
	}
	if v.Quarantined {
		if server.LooksLikeAuthFailure(v.QuarantineReason) {
			return StatusNeedsSignIn, "Google rejected the saved sign-in"
		}
		if r := strings.TrimSpace(v.QuarantineReason); r != "" {
			return StatusBlocked, r
		}
		return StatusBlocked, "restricted by Google"
	}
	switch v.Status {
	case server.StatusQuarantined:
		return StatusBlocked, v.StatusReason
	case server.StatusExpired:
		return StatusNeedsSignIn, "Google rejected the saved sign-in"
	}
	if reason, ok := restingWindow(v.Quota, now); ok {
		return StatusResting, reason
	}
	if len(v.Models) > 0 {
		reason := ""
		for _, m := range v.Models {
			spent := server.SpentQuotaForModel(v.Quota, m.ModelName, now)
			if len(spent) == 0 {
				return StatusReady, ""
			}
			if reason == "" {
				reason = bucketLabel(spent[0])
				if !isSynthetic(spent[0]) {
					reason += " used up"
				}
			}
		}
		return StatusResting, reason
	}
	return StatusReady, ""
}

// restingWindow reports an account-wide window (5h or weekly) that is used up
// and resets in the future. With both used up, the later reset wins.
func restingWindow(quota []gemini.QuotaBucket, now time.Time) (string, bool) {
	var reason string
	var until time.Time
	for _, q := range quota {
		if isSynthetic(q) || q.Unlimited || q.Total <= 0 || q.Remaining > 0 {
			continue
		}
		var r string
		switch q.ID {
		case "5h":
			r = "5h window used up"
		case "weekly":
			r = "weekly pool used up"
		default:
			continue
		}
		t := parseReset(q.ResetAt)
		if !t.After(now) {
			continue
		}
		if t.After(until) {
			reason, until = r, t
		}
	}
	return reason, reason != ""
}

func isSynthetic(q gemini.QuotaBucket) bool {
	return q.Synthetic || strings.HasPrefix(q.ID, "sub:")
}

// bucketLabel names a bucket for the UI: its label, or "<model> cooldown" for
// gsb's synthetic per-model cooldowns.
func bucketLabel(q gemini.QuotaBucket) string {
	if isSynthetic(q) {
		model := strings.TrimSpace(q.Label)
		if model == "" {
			model = strings.TrimPrefix(q.ID, "sub:")
		}
		return model + " cooldown"
	}
	if l := strings.TrimSpace(q.Label); l != "" {
		return l
	}
	return q.ID
}

func parseReset(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

func signedIn(status string) bool {
	return status != StatusBlocked && status != StatusNeedsSignIn
}

// Models is the union of the models of every account that is not blocked and
// not waiting for sign-in (resting accounts count), sorted by id.
func (b *Bridge) Models() []Model {
	now := b.srv.Now()
	seen := map[string]bool{}
	var out []Model
	for _, v := range b.srv.AccountViews() {
		if st, _ := accountStatus(v, now); !signedIn(st) {
			continue
		}
		for _, m := range v.Models {
			if m.ModelName == "" || seen[m.ModelName] {
				continue
			}
			seen[m.ModelName] = true
			label := m.DisplayName
			if label == "" {
				label = m.ModelName
			}
			out = append(out, Model{ID: m.ModelName, Label: label})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// WaitUntil reports whether every signed-in, unblocked account that lists
// model is resting for it (and at least one does), and the earliest time one
// of them can serve it again.
func (b *Bridge) WaitUntil(model string) (time.Time, bool) {
	now := b.srv.Now()
	var earliest time.Time
	found := false
	for _, v := range b.srv.AccountViews() {
		if st, _ := accountStatus(v, now); !signedIn(st) {
			continue
		}
		var info *gemini.ModelInfo
		for i := range v.Models {
			if gemini.MatchesModel(v.Models[i], model) {
				info = &v.Models[i]
				break
			}
		}
		if info == nil {
			continue
		}
		spent := server.SpentQuotaForModel(v.Quota, info.ModelName, now)
		if len(spent) == 0 {
			return time.Time{}, false
		}
		// The account serves again once every bucket that stops it has reset.
		var until time.Time
		for _, q := range spent {
			if t := parseReset(q.ResetAt); t.After(until) {
				until = t
			}
		}
		if !found || until.Before(earliest) {
			earliest = until
		}
		found = true
	}
	return earliest, found
}

// Login opens a fresh browser profile for a Google sign-in and returns the
// session's cookie header. It gives up after 5 minutes with the context error.
func (b *Bridge) Login(ctx context.Context) (string, error) {
	bin := findBrowser()
	if bin == "" {
		return "", ErrNoBrowser
	}
	if !b.loginBusy.CompareAndSwap(false, true) {
		return "", ErrLoginBusy
	}
	defer b.loginBusy.Store(false)
	lctx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()
	header, err := runBrowserLogin(lctx, bin)
	if err != nil {
		if lctx.Err() != nil {
			return "", fmt.Errorf("Google sign-in not finished: %w", lctx.Err())
		}
		return "", err
	}
	return header, nil
}

// Import adds the Google account the cookies belong to, or replaces the
// cookies of the account with the same email. Nothing changes when the probe
// fails.
func (b *Bridge) Import(ctx context.Context, cookieHeader string) (Account, error) {
	return b.importAccount(ctx, cookieHeader, nil)
}

// ImportFor replaces the cookies of account id. When the sign-in belongs to a
// different Google account it returns ErrOtherAccount and changes nothing.
func (b *Bridge) ImportFor(ctx context.Context, id, cookieHeader string) (Account, error) {
	known := false
	for _, v := range b.srv.AccountViews() {
		if v.ID == id {
			known = true
			break
		}
	}
	if !known {
		return Account{}, fmt.Errorf("account %q: %w", id, ErrUnknownAccount)
	}
	return b.importAccount(ctx, cookieHeader, func(email, gotID string) error {
		if gotID == id {
			return nil
		}
		if email == "" {
			email = "unknown email"
		}
		return fmt.Errorf("%w: %s", ErrOtherAccount, email)
	})
}

func (b *Bridge) importAccount(ctx context.Context, cookieHeader string, check func(email, id string) error) (Account, error) {
	parsed, _, err := cookies.ParseImportPayload(cookieHeader)
	if err != nil || cookies.ExtractSAPISID(parsed) == "" {
		return Account{}, ErrNoSession
	}
	acct, err := b.srv.ImportAccount(ctx, server.ImportRequest{Cookie: cookieHeader, Check: check})
	if errors.Is(err, ErrOtherAccount) {
		return Account{}, err // our own text: the other account's email only
	}
	if err != nil {
		return Account{}, scrub(err, cookieHeader, parsed)
	}
	now := b.srv.Now()
	for _, v := range b.srv.AccountViews() {
		if v.ID == acct.ID {
			return toAccount(v, now), nil
		}
	}
	return Account{}, fmt.Errorf("imported account %q is not loaded", acct.ID)
}

// Delete removes the account and its cookie file.
func (b *Bridge) Delete(id string) error {
	_, err := b.srv.DeleteAccount(id)
	return err
}

// SetOrder sets the fill-first priority; ids not listed come last.
func (b *Bridge) SetOrder(ids []string) {
	b.srv.SetAccountPriority(ids)
}

// Refresh fetches live models and quota for every account.
func (b *Bridge) Refresh(ctx context.Context) error {
	b.srv.EnsureModels(ctx, true)
	return ctx.Err()
}

// cleanError is an error whose text had cookie content removed. It unwraps
// only to a context error, never to the original text.
type cleanError struct {
	msg string
	ctx error
}

func (e *cleanError) Error() string { return e.msg }
func (e *cleanError) Unwrap() error { return e.ctx }

// scrub removes the cookie header and every cookie value from err's text.
func scrub(err error, raw, header string) error {
	msg := err.Error()
	clean := msg
	for _, s := range []string{strings.TrimSpace(raw), header} {
		if s != "" {
			clean = strings.ReplaceAll(clean, s, "[cookies]")
		}
	}
	for _, v := range cookies.ParseHeader(header) {
		if len(v) >= 8 {
			clean = strings.ReplaceAll(clean, v, "[redacted]")
		}
	}
	if clean == msg {
		return err
	}
	ce := &cleanError{msg: clean}
	switch {
	case errors.Is(err, context.Canceled):
		ce.ctx = context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		ce.ctx = context.DeadlineExceeded
	}
	return ce
}
