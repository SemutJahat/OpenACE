package agbridge

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	tokenMargin       = 5 * time.Minute  // refresh an access token with less left
	defaultRefresh    = 30 * time.Minute // models and quota
	defaultModelRetry = time.Minute      // first retry of a failed model read
	defaultVersion    = 24 * time.Hour   // User-Agent version
	quotaDefaultRest  = time.Hour        // a quota error with no stated reset
	bareLimitRest     = 2 * time.Minute
	capacityRest      = 2 * time.Minute
	transientRest     = 30 * time.Second
	bareRereadEvery   = time.Minute
	setupFailedPrefix = "setup_failed:"
	setupFailedReason = "Google could not set up this account for Antigravity. Sign in again to retry."
	needsSignInReason = "Google no longer accepts this sign-in. Sign in again."
)

// lease is one account handed to one upstream attempt. gen ties a report to
// the sign-in the attempt used: after Sign in again or Delete the report is
// dropped.
type lease struct {
	id, token, project string
	gen                uint64
}

// allOutError means no account can serve the model now. Until is the
// earliest moment one comes back; zero when none is resting (every account
// needs sign-in, is blocked, does not list the model or was already tried).
type allOutError struct {
	Model string
	Until time.Time
}

func (e *allOutError) Error() string {
	if e.Until.IsZero() {
		return "No Google account can use " + e.Model + " right now."
	}
	return "Every Google account that can use " + e.Model + " is resting until " + e.Until.Local().Format("15:04") + "."
}

// cooldown sets one (account, model) pair aside until a time. A licence gap
// lasts until the next model refresh.
type cooldown struct {
	until   time.Time
	license bool
}

// tokenFlight is one access-token refresh that concurrent callers share.
type tokenFlight struct {
	done chan struct{}
	tok  string
	err  error
}

// acct is the in-memory state of one account. A sign-in again or a delete
// replaces the whole struct, so a holder of an old one never touches the new.
// Every field is guarded by Bridge.mu.
type acct struct {
	id     string
	gen    uint64
	file   accountFile
	access string
	expiry time.Time
	flight *tokenFlight

	needsSignIn bool
	blocked     string // verification reason

	models       []remoteModel
	modelsKnown  bool
	modelFails   int       // model reads failed in a row
	modelRetryAt time.Time // wall clock: when the loop retries a failed model read
	groups       []quotaGroup
	cool         map[string]cooldown // by model id as requested
	aside        time.Time           // whole account (transient errors)
	lastReread   time.Time           // last bare-limit quota re-read
	lastUsed     *time.Time
	refreshedAt  *time.Time // last refresh where the models or the quota read worked
}

func (a *acct) setupFailed() bool { return strings.HasPrefix(a.file.Tier, setupFailedPrefix) }

// usable is false for an account that cannot take requests until the owner acts.
func (a *acct) usable() bool { return !a.needsSignIn && a.blocked == "" && !a.setupFailed() }

// lists reports whether the account's model list names model.
func (a *acct) lists(model string) bool {
	for _, m := range a.models {
		if m.ID == model || logicalModel(m.ID) == model {
			return true
		}
	}
	return false
}

// mayServe is true when the account lists model, or its list is not known yet.
func (a *acct) mayServe(model string) bool { return !a.modelsKnown || a.lists(model) }

// logicalIDs is the account's distinct logical model ids, sorted.
func (a *acct) logicalIDs() []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range a.models {
		if id := logicalModel(m.ID); !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func earlier(a, b time.Time) time.Time {
	if a.IsZero() || (!b.IsZero() && b.Before(a)) {
		return b
	}
	return a
}

// poolOut is when family f's quota pool comes back, if a window of it is at
// 0% now.
func (a *acct) poolOut(f family, now time.Time) (time.Time, bool) {
	var until time.Time
	for _, g := range a.groups {
		if g.Family != f {
			continue
		}
		for _, w := range g.Windows {
			if w.Remaining == 0 && w.ResetAt.After(now) {
				until = later(until, w.ResetAt)
			}
		}
	}
	return until, !until.IsZero()
}

// modelQuotaOut is when model's own quotaInfo comes back, if it is at 0%. The
// entry for the wire id the request uses wins; otherwise any variant counts.
func (a *acct) modelQuotaOut(model string, now time.Time) (time.Time, bool) {
	wire := wireModel(model)
	var entries []remoteModel
	for _, m := range a.models {
		if m.ID == wire {
			entries = []remoteModel{m}
			break
		}
		if m.ID == model || logicalModel(m.ID) == model {
			entries = append(entries, m)
		}
	}
	var until time.Time
	for _, m := range entries {
		for _, w := range m.Quota {
			if w.Remaining == 0 && w.ResetAt.After(now) {
				until = later(until, w.ResetAt)
			}
		}
	}
	return until, !until.IsZero()
}

// imagePrefix marks a use key for image generation. The default image model
// is also a text model, so image cooldowns are kept apart from text ones.
const imagePrefix = "image:"

// imageKey is the use key pick, report and WaitUntil take for images of model.
func imageKey(model string) string { return imagePrefix + model }

// keyModel is the model a use key names: the key without its image prefix.
func keyModel(key string) string { return strings.TrimPrefix(key, imagePrefix) }

// verifyReason is the Blocked reason for a verification request.
func verifyReason(url string) string {
	if url == "" {
		return "Google asks you to verify this account."
	}
	return "Google asks you to verify this account: " + url
}

// excludedUntil is when the account can serve use key again, if it cannot
// now. Cooldowns are per key; the quota readings are per model.
func (a *acct) excludedUntil(key string, now time.Time) (time.Time, bool) {
	model := keyModel(key)
	var until time.Time
	if a.aside.After(now) {
		until = a.aside
	}
	if c, ok := a.cool[key]; ok && c.until.After(now) {
		until = later(until, c.until)
	}
	if t, ok := a.poolOut(modelFamily(model), now); ok {
		until = later(until, t)
	}
	if t, ok := a.modelQuotaOut(model, now); ok {
		until = later(until, t)
	}
	return until, !until.IsZero()
}

func (b *Bridge) now() time.Time {
	if b.opts.now != nil {
		return b.opts.now()
	}
	return time.Now()
}

// localExpiry turns a token expiry measured on the wall clock into the
// bridge's clock.
func (b *Bridge) localExpiry(t time.Time) time.Time { return b.now().Add(time.Until(t)) }

func newAcct(id string, gen uint64, f accountFile) *acct {
	return &acct{id: id, gen: gen, file: f, cool: map[string]cooldown{}}
}

// loadPool reads every account file into the pool.
func (b *Bridge) loadPool() error {
	files, err := b.loadAccounts()
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, f := range files {
		b.gens[id]++
		b.accts[id] = newAcct(id, b.gens[id], f)
	}
	return nil
}

// orderedLocked is every account id: the owner's order, then the rest by email.
func (b *Bridge) orderedLocked() []string {
	seen := map[string]bool{}
	var out []string
	for _, id := range b.order {
		if _, ok := b.accts[id]; ok && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	var rest []string
	for id := range b.accts {
		if !seen[id] {
			rest = append(rest, id)
		}
	}
	sort.Slice(rest, func(i, j int) bool {
		ei, ej := b.accts[rest[i]].file.Email, b.accts[rest[j]].file.Email
		if ei != ej {
			return ei < ej
		}
		return rest[i] < rest[j]
	})
	return append(out, rest...)
}

// accessToken returns an in-date access token for a, refreshing it when under
// tokenMargin is left. Concurrent callers share one refresh, which runs on
// the bridge context so one caller giving up does not fail the others.
func (b *Bridge) accessToken(ctx context.Context, a *acct) (string, error) {
	b.mu.Lock()
	if a.needsSignIn {
		b.mu.Unlock()
		return "", errNeedsSignIn
	}
	if a.access != "" && a.expiry.Sub(b.now()) > tokenMargin {
		tok := a.access
		b.mu.Unlock()
		return tok, nil
	}
	f := a.flight
	if f == nil {
		f = &tokenFlight{done: make(chan struct{})}
		refresh := a.file.RefreshToken
		if !b.goOwnedLocked(func() { b.runRefresh(a, f, refresh) }) {
			b.mu.Unlock()
			return "", errClosed
		}
		a.flight = f
	}
	b.mu.Unlock()
	select {
	case <-f.done:
		return f.tok, f.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (b *Bridge) runRefresh(a *acct, f *tokenFlight, refresh string) {
	t, err := b.refreshTokens(b.ctx, refresh)
	b.mu.Lock()
	switch {
	case err == nil:
		a.access, a.expiry = t.Access, b.localExpiry(t.Expiry)
		if t.Refresh != a.file.RefreshToken && b.accts[a.id] == a {
			a.file.RefreshToken = t.Refresh
			_, _ = b.saveAccount(a.file) // a failed save keeps the old token, which Google still honours for now
		}
		f.tok = t.Access
	case errors.Is(err, errNeedsSignIn):
		a.needsSignIn, a.access = true, ""
		f.err = errNeedsSignIn
	default:
		a.aside = later(a.aside, b.now().Add(transientRest))
		f.err = err
	}
	a.flight = nil
	b.mu.Unlock()
	close(f.done)
}

// pick returns the first account, in order, that can serve use key now (a
// model id, or imageKey(model) for images) and is not in tried. With none it
// returns *allOutError.
func (b *Bridge) pick(ctx context.Context, key string, tried map[string]bool) (lease, error) {
	model := keyModel(key)
	failed := map[string]bool{}
	for {
		if err := ctx.Err(); err != nil {
			return lease{}, err
		}
		b.mu.Lock()
		now := b.now()
		var cand *acct
		var project string
		var until time.Time
		for _, id := range b.orderedLocked() {
			a := b.accts[id]
			if !a.usable() || b.disabled[id] || !a.mayServe(model) {
				continue
			}
			if t, ok := a.excludedUntil(key, now); ok {
				until = earlier(until, t)
				continue
			}
			if !tried[id] && !failed[id] && cand == nil {
				cand, project = a, a.file.Project
			}
		}
		b.mu.Unlock()
		if cand == nil {
			return lease{}, &allOutError{Model: model, Until: until}
		}
		tok, err := b.accessToken(ctx, cand)
		if err != nil {
			if ctx.Err() != nil {
				return lease{}, ctx.Err()
			}
			if errors.Is(err, errClosed) {
				return lease{}, errClosed
			}
			failed[cand.id] = true
			continue
		}
		return lease{id: cand.id, token: tok, project: project, gen: cand.gen}, nil
	}
}

// currentLocked returns l's account if l still belongs to its sign-in. Caller holds b.mu.
func (b *Bridge) currentLocked(l lease) *acct {
	a := b.accts[l.id]
	if a == nil || a.gen != l.gen {
		return nil
	}
	return a
}

// report records the outcome of an attempt on l for use key (as given to
// pick). A nil err is a success. Request problems (invalid, context length,
// other) cool nothing.
func (b *Bridge) report(l lease, key string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	a := b.currentLocked(l)
	if a == nil {
		return
	}
	now := b.now()
	if err == nil {
		t := now
		a.lastUsed = &t
		return
	}
	class, d := classify(err)
	switch class {
	case classQuota:
		if d <= 0 {
			d = quotaDefaultRest
		}
		a.cool[key] = cooldown{until: now.Add(d)}
	case classRateLimit:
		a.cool[key] = cooldown{until: now.Add(d)}
	case classBareLimit:
		// The 2-minute rest always applies; when the re-read shows a pool at
		// 0%, its window keeps the account out for longer.
		a.cool[key] = cooldown{until: now.Add(bareLimitRest)}
		if now.Sub(a.lastReread) >= bareRereadEvery {
			b.rereads.Add(1)
			if b.goOwnedLocked(func() { b.rereadQuota(a, l.token, l.project) }) {
				a.lastReread = now
			} else {
				b.rereads.Done()
			}
		}
	case classCapacity:
		a.cool[key] = cooldown{until: now.Add(capacityRest)}
	case classTransient:
		a.aside = later(a.aside, now.Add(transientRest))
	case classLicense:
		a.cool[key] = cooldown{until: now.Add(b.refreshEvery()), license: true}
	case classAuth:
		a.needsSignIn, a.access = true, ""
	case classVerify:
		var ue *upstreamError
		errors.As(err, &ue)
		a.blocked = verifyReason(ue.ValidationURL)
	}
}

func (b *Bridge) rereadQuota(a *acct, token, project string) {
	defer b.rereads.Done()
	groups, err := b.cloud.quotaSummary(b.ctx, token, project)
	if err != nil {
		return
	}
	b.mu.Lock()
	if b.accts[a.id] == a {
		a.groups = groups
	}
	b.mu.Unlock()
}

func (b *Bridge) refreshEvery() time.Duration {
	if b.opts.refreshEvery > 0 {
		return b.opts.refreshEvery
	}
	return defaultRefresh
}

// modelRetryDelay is the wait before retrying an account's model read after
// n failures in a row: 1 minute, doubling, capped at the refresh interval.
func (b *Bridge) modelRetryDelay(n int) time.Duration {
	first := defaultModelRetry
	if b.opts.modelRetryFirst > 0 {
		first = b.opts.modelRetryFirst
	}
	limit := b.refreshEvery()
	d := first
	for i := 1; i < n && d < limit; i++ {
		d *= 2
	}
	return min(d, limit)
}

// noteModelReadLocked records whether a's model read worked; a failure
// schedules a retry and wakes the loop to plan it. Caller holds b.mu.
func (b *Bridge) noteModelReadLocked(a *acct, ok bool) {
	if ok {
		a.modelFails, a.modelRetryAt = 0, time.Time{}
		return
	}
	a.modelFails++
	a.modelRetryAt = time.Now().Add(b.modelRetryDelay(a.modelFails))
	select {
	case b.retryWake <- struct{}{}:
	default:
	}
}

// refreshable is false for an account no refresh reaches (it needs sign-in or
// its setup failed). Caller holds b.mu.
func (a *acct) refreshable() bool { return !a.needsSignIn && !a.setupFailed() }

// nextModelRetry is how long until the earliest planned model-read retry.
func (b *Bridge) nextModelRetry() (time.Duration, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var at time.Time
	for _, a := range b.accts {
		if a.modelFails > 0 && a.refreshable() {
			at = earlier(at, a.modelRetryAt)
		}
	}
	if at.IsZero() {
		return 0, false
	}
	return max(time.Until(at), 0), true
}

// retryModels refreshes every account whose model-read retry is due.
func (b *Bridge) retryModels(ctx context.Context) {
	b.mu.Lock()
	now := time.Now()
	var due []*acct
	for _, a := range b.accts {
		if a.modelFails > 0 && a.refreshable() && !a.modelRetryAt.After(now) {
			due = append(due, a)
		}
	}
	b.mu.Unlock()
	var wg sync.WaitGroup
	for _, a := range due {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.refreshAccount(ctx, a, false)
		}()
	}
	wg.Wait()
}

func (b *Bridge) versionEvery() time.Duration {
	if b.opts.versionEvery > 0 {
		return b.opts.versionEvery
	}
	return defaultVersion
}

// refreshAccount re-reads a's models and quota. A failed read keeps the old
// values. Only an owner's Refresh (unblock) lifts a verification block, when
// Google lists the models again. It reports whether either read worked.
func (b *Bridge) refreshAccount(ctx context.Context, a *acct, unblock bool) bool {
	b.mu.Lock()
	skip := !a.refreshable()
	project := a.file.Project
	b.mu.Unlock()
	if skip {
		return false
	}
	tok, err := b.accessToken(ctx, a)
	if err != nil {
		b.mu.Lock()
		if b.accts[a.id] == a && a.refreshable() && ctx.Err() == nil {
			b.noteModelReadLocked(a, false)
		}
		b.mu.Unlock()
		return false
	}
	models, merr := b.cloud.fetchModels(ctx, tok, project)
	groups, qerr := b.cloud.quotaSummary(ctx, tok, project)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.accts[a.id] != a {
		return false
	}
	if merr == nil || ctx.Err() == nil {
		b.noteModelReadLocked(a, merr == nil)
	}
	if merr == nil {
		a.models, a.modelsKnown = models, true
		if unblock {
			a.blocked = ""
		}
		for m, c := range a.cool {
			if c.license {
				delete(a.cool, m)
			}
		}
	}
	if qerr == nil {
		a.groups = groups
	}
	for _, e := range []error{merr, qerr} {
		if e == nil {
			continue
		}
		switch class, _ := classify(e); class {
		case classAuth:
			a.needsSignIn, a.access = true, ""
		case classVerify:
			var ue *upstreamError
			errors.As(e, &ue)
			a.blocked = verifyReason(ue.ValidationURL)
		}
	}
	ok := merr == nil || qerr == nil
	if ok {
		t := b.now()
		a.refreshedAt = &t
	}
	return ok
}

// RefreshAccount re-reads one account's models and quota now, lifting a
// verification block like Refresh. It returns ErrUnknownAccount for an id the
// bridge does not hold, and an error when the read failed.
func (b *Bridge) RefreshAccount(ctx context.Context, id string) error {
	b.mu.Lock()
	a := b.accts[id]
	b.mu.Unlock()
	if a == nil {
		return ErrUnknownAccount
	}
	ok := b.refreshAccount(ctx, a, true)
	if err := ctx.Err(); err != nil {
		return err
	}
	if !ok {
		return errors.New("agbridge: refresh failed")
	}
	return nil
}

// SetDisabled sets which accounts are turned off. A turned-off account takes
// no requests and lists no models, but is still refreshed.
func (b *Bridge) SetDisabled(ids []string) {
	m := make(map[string]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	b.mu.Lock()
	b.disabled = m
	b.mu.Unlock()
}

// refreshAll refreshes every account at once (unblock as in refreshAccount).
// It reports how many it tried and how many worked.
func (b *Bridge) refreshAll(ctx context.Context, unblock bool) (tried, ok int) {
	b.mu.Lock()
	var list []*acct
	for _, id := range b.orderedLocked() {
		if a := b.accts[id]; a.refreshable() {
			list = append(list, a)
		}
	}
	b.mu.Unlock()
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, a := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if b.refreshAccount(ctx, a, unblock) {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return len(list), ok
}

// loop refreshes every account's models and quota and then the User-Agent
// version at start (the models first: the manifest may be slow), then on
// their intervals, until the bridge closes. A failed model read is retried
// sooner, as modelRetryDelay plans.
func (b *Bridge) loop() {
	defer close(b.loopDone)
	b.refreshAll(b.ctx, false)
	close(b.firstRefresh)
	b.cloud.refreshVersion(b.ctx)
	models := time.NewTicker(b.refreshEvery())
	defer models.Stop()
	version := time.NewTicker(b.versionEvery())
	defer version.Stop()
	retry := time.NewTimer(0)
	defer retry.Stop()
	plan := func() {
		if d, ok := b.nextModelRetry(); ok {
			retry.Reset(d)
		} else {
			retry.Stop()
		}
	}
	plan()
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-models.C:
			b.refreshAll(b.ctx, false)
			plan()
		case <-version.C:
			b.cloud.refreshVersion(b.ctx)
		case <-b.retryWake:
			plan()
		case <-retry.C:
			b.retryModels(b.ctx)
			plan()
		}
	}
}

// Refresh re-reads every signed-in account's models and quota now. It also
// lifts a verification block from an account Google lists models for again.
func (b *Bridge) Refresh(ctx context.Context) error { return b.refreshNow(ctx, true) }

// Reload re-reads every signed-in account's models and quota now, like
// Refresh, but leaves verification blocks in place: it is the Quota page's
// automatic refresh, not the owner's.
func (b *Bridge) Reload(ctx context.Context) error { return b.refreshNow(ctx, false) }

func (b *Bridge) refreshNow(ctx context.Context, unblock bool) error {
	tried, ok := b.refreshAll(ctx, unblock)
	if err := ctx.Err(); err != nil {
		return err
	}
	if tried > 0 && ok == 0 {
		return errors.New("agbridge: refresh failed")
	}
	return nil
}

func percent(frac float64) int { return int(math.Round(frac * 100)) }

var familyNames = map[family]string{familyGemini: "Gemini", familyClaude: "Claude & GPT"}

// quotaView lists the account's quota windows. A family the summary does not
// cover falls back to its worst per-model reading.
func (a *acct) quotaView() []Quota {
	var out []Quota
	covered := map[family]bool{}
	for _, g := range a.groups {
		for _, w := range g.Windows {
			if w.Remaining < 0 {
				continue
			}
			covered[g.Family] = true
			out = append(out, Quota{Label: w.Label, Remaining: percent(w.Remaining), Total: 100, ResetAt: w.ResetAt})
		}
	}
	for _, f := range []family{familyGemini, familyClaude} {
		if covered[f] {
			continue
		}
		var worst *windowQuota
		for _, m := range a.models {
			if modelFamily(logicalModel(m.ID)) != f {
				continue
			}
			for i, w := range m.Quota {
				if w.Remaining >= 0 && (worst == nil || w.Remaining < worst.Remaining) {
					worst = &m.Quota[i]
				}
			}
		}
		if worst != nil {
			out = append(out, Quota{Label: familyNames[f], Remaining: percent(worst.Remaining), Total: 100, ResetAt: worst.ResetAt})
		}
	}
	return out
}

func clock(t time.Time) string { return t.Local().Format("15:04") }

// cooldowns lists what the account rests from after now: each model, sorted
// by model, and the whole account ("") first when it is set aside.
func (a *acct) cooldowns(now time.Time) []Cooldown {
	var out []Cooldown
	if a.aside.After(now) {
		out = append(out, Cooldown{Until: a.aside})
	}
	for key, c := range a.cool {
		if c.until.After(now) {
			out = append(out, Cooldown{Model: keyModel(key), Until: c.until})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Model < out[j].Model })
	return out
}

// viewLocked is the public view of a. Caller holds b.mu.
func (b *Bridge) viewLocked(a *acct, now time.Time) Account {
	v := Account{ID: a.id, Email: a.file.Email, Models: a.logicalIDs(), Quota: a.quotaView(), Status: StatusReady}
	if a.lastUsed != nil {
		t := *a.lastUsed
		v.LastUsed = &t
	}
	if a.refreshedAt != nil {
		t := *a.refreshedAt
		v.LastRefreshed = &t
	}
	v.Cooldowns = a.cooldowns(now)
	switch {
	case b.disabled[a.id]:
		v.Status, v.Reason = StatusDisabled, "Turned off"
		return v
	case a.setupFailed():
		v.Status, v.Reason = StatusBlocked, setupFailedReason
		return v
	case a.needsSignIn:
		v.Status, v.Reason = StatusNeedsSignIn, needsSignInReason
		return v
	case a.blocked != "":
		v.Status, v.Reason = StatusBlocked, a.blocked
		return v
	}
	// Resting when no model can be used; the time is when the first returns.
	var back time.Time
	resting := true
	if ids := v.Models; len(ids) > 0 {
		for _, m := range ids {
			key := m
			if imageOnly(m) {
				key = imageKey(m)
			}
			t, ok := a.excludedUntil(key, now)
			if !ok {
				resting = false
				break
			}
			back = earlier(back, t)
		}
	} else if a.aside.After(now) {
		back = a.aside
	} else {
		resting = false
	}
	if resting {
		v.Status, v.Reason = StatusResting, "Resting until "+clock(back)
		return v
	}
	var parts []string
	for _, f := range []family{familyGemini, familyClaude} {
		if t, ok := a.poolOut(f, now); ok {
			parts = append(parts, familyNames[f]+" resting until "+clock(t))
		}
	}
	v.Reason = strings.Join(parts, "; ")
	return v
}

// Accounts lists every account in the owner's order, then the others by email.
func (b *Bridge) Accounts() []Account {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	out := []Account{}
	for _, id := range b.orderedLocked() {
		out = append(out, b.viewLocked(b.accts[id], now))
	}
	return out
}

// Models is the union of the non-image models of every signed-in, unblocked
// account, resting or not, sorted by id. Variants of one logical id keep the
// largest context window and its label.
func (b *Bridge) Models() []Model {
	b.mu.Lock()
	defer b.mu.Unlock()
	byID := map[string]Model{}
	for _, id := range b.orderedLocked() {
		a := b.accts[id]
		if !a.usable() || b.disabled[id] {
			continue
		}
		for _, m := range a.models {
			if imageOnly(m.ID) {
				continue
			}
			lid := logicalModel(m.ID)
			if cur, ok := byID[lid]; !ok || m.ContextWindow > cur.ContextWindow {
				byID[lid] = Model{ID: lid, Label: m.Label, ContextWindow: m.ContextWindow}
			}
		}
	}
	out := make([]Model, 0, len(byID))
	for _, m := range byID {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// WaitUntil reports the earliest moment an account can serve use key again
// (as given to pick), when every signed-in, unblocked account that may serve
// it (lists the model, or its list is not known yet, as in pick) is excluded.
func (b *Bridge) WaitUntil(key string) (time.Time, bool) {
	model := keyModel(key)
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	var until time.Time
	for id, a := range b.accts {
		if !a.usable() || b.disabled[id] || !a.mayServe(model) {
			continue
		}
		t, ok := a.excludedUntil(key, now)
		if !ok {
			return time.Time{}, false
		}
		until = earlier(until, t)
	}
	return until, !until.IsZero()
}

// Delete removes an account and its file.
func (b *Bridge) Delete(id string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, held := b.accts[id]
	if err := b.removeAccountFile(id); err != nil && !(held && errors.Is(err, ErrUnknownAccount)) {
		return err
	}
	if !held {
		return nil
	}
	delete(b.accts, id)
	b.gens[id]++
	return nil
}

// SetOrder sets the order accounts are tried and listed in.
func (b *Bridge) SetOrder(ids []string) {
	b.mu.Lock()
	b.order = append([]string(nil), ids...)
	b.mu.Unlock()
}

// addSignedIn saves a signed-in account, adds it or replaces its state (a
// Sign in again keeps the original Created), reads its models and quota at
// once (best effort) and returns its view.
func (b *Bridge) addSignedIn(ctx context.Context, f accountFile, tok tokens) (Account, error) {
	id := accountID(f.Email)
	b.mu.Lock()
	old := b.accts[id]
	if old != nil && !old.file.Created.IsZero() {
		f.Created = old.file.Created
	}
	if _, err := b.saveAccount(f); err != nil {
		b.mu.Unlock()
		return Account{}, err
	}
	b.gens[id]++
	a := newAcct(id, b.gens[id], f)
	a.access, a.expiry = tok.Access, b.localExpiry(tok.Expiry)
	if old != nil {
		a.lastUsed = old.lastUsed
	}
	b.accts[id] = a
	b.mu.Unlock()

	b.refreshAccount(ctx, a, true)

	b.mu.Lock()
	defer b.mu.Unlock()
	return b.viewLocked(a, b.now()), nil
}
