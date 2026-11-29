package server

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"openace/internal/tools/apifault"
)

// Uses of a provider key. A rest applies to one use: a key whose image
// quota is gone may still speak.
const (
	useImage = "image"
	useTTS   = "tts"
	useSTT   = "stt"
)

// How long an account rests after the provider says it hit a limit. A
// refused key rests until it is replaced, the account is deleted, or the
// server restarts.
const (
	restRate  = time.Minute
	restQuota = time.Hour
)

// accountRest is why and until when an account is not used for one use.
// Until is zero for a refused key. Message is the provider's error, which
// never carries the key.
type accountRest struct {
	Kind    apifault.Kind
	Until   time.Time
	Message string
}

// accountPool keeps, in memory, the rests and last use of each account.
type accountPool struct {
	mu    sync.Mutex
	now   func() time.Time
	rests map[string]map[string]accountRest // account id -> use -> rest
	used  map[string]time.Time
	// gen counts forget calls per account: a call that started before its
	// key was replaced must not rest the new key.
	gen map[string]uint64
}

func newAccountPool() *accountPool {
	return &accountPool{now: time.Now, rests: map[string]map[string]accountRest{}, used: map[string]time.Time{}, gen: map[string]uint64{}}
}

func (r accountRest) activeAt(now time.Time) bool {
	return r.Kind == apifault.Refused || now.Before(r.Until)
}

// generation is account id's forget count, read before a call so the
// call's fault can be dropped (restIf) when the key changed meanwhile.
func (p *accountPool) generation(id string) uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.gen[id]
}

// restIf rests account id for use unless it was forgotten (its key replaced
// or the account deleted) since generation g was read.
func (p *accountPool) restIf(id, use string, kind apifault.Kind, msg string, g uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gen[id] == g {
		p.restLocked(id, use, kind, msg)
	}
}

// rest marks account id as resting for use, for as long as kind says.
func (p *accountPool) rest(id, use string, kind apifault.Kind, msg string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.restLocked(id, use, kind, msg)
}

func (p *accountPool) restLocked(id, use string, kind apifault.Kind, msg string) {
	r := accountRest{Kind: kind, Message: msg}
	switch kind {
	case apifault.Rate:
		r.Until = p.now().Add(restRate)
	case apifault.Quota:
		r.Until = p.now().Add(restQuota)
	}
	if p.rests[id] == nil {
		p.rests[id] = map[string]accountRest{}
	}
	p.rests[id][use] = r
}

// resting returns the active rest of account id for use.
func (p *accountPool) resting(id, use string) (accountRest, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, ok := p.rests[id][use]
	if !ok || !r.activeAt(p.now()) {
		return accountRest{}, false
	}
	return r, true
}

// activeRests copies account id's active rests, by use.
func (p *accountPool) activeRests(id string) map[string]accountRest {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]accountRest{}
	now := p.now()
	for use, r := range p.rests[id] {
		if r.activeAt(now) {
			out[use] = r
		}
	}
	return out
}

func (p *accountPool) markUsed(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.used[id] = p.now()
}

func (p *accountPool) lastUsed(id string) (time.Time, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	t, ok := p.used[id]
	return t, ok
}

// forget clears account id's rests (its key was replaced or it was deleted).
func (p *accountPool) forget(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.rests, id)
	p.gen[id]++
}

// fmtWait is a short wait: "42s" under a minute, else whole minutes
// rounded up ("3m").
func fmtWait(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(math.Max(1, math.Ceil(d.Seconds()))))
	}
	return fmt.Sprintf("%dm", int(math.Ceil(d.Minutes())))
}

// allRestingError is a call that found every account of provider resting
// or refused for use, so nothing was sent.
func (p *accountPool) allRestingError(provider, use string, ids []string) error {
	now := p.now()
	var next time.Time
	for _, id := range ids {
		if r, ok := p.resting(id, use); ok && !r.Until.IsZero() && (next.IsZero() || r.Until.Before(next)) {
			next = r.Until
		}
	}
	n := len(ids)
	switch {
	case !next.IsZero() && n == 1:
		return fmt.Errorf("the %s account is resting after hitting its limit; it is free again in %s", provider, fmtWait(next.Sub(now)))
	case !next.IsZero():
		return fmt.Errorf("all %d %s accounts are resting after hitting their limit; the next is free in %s", n, provider, fmtWait(next.Sub(now)))
	case n == 1:
		return fmt.Errorf("the %s key was refused; replace it on the Service keys page", provider)
	}
	return fmt.Errorf("every %s key was refused; replace them on the Service keys page", provider)
}

// WithAccount runs call with the key of provider's first account that is
// not resting for use. When the provider answers that the account hit a
// limit or refused the key (an apifault.Faulter), the account rests for
// that use and the call is tried with the next account. Any other error
// is returned at once. When no further account can be tried, the last
// fault is returned as it is; when none could be tried at all, an error
// says when the next is free. No account at all is ErrNoCredential.
//
// The key reaches only call. The accounts are read again before each try,
// so a deleted account is never used.
func (s *Server) WithAccount(ctx context.Context, provider, use string, call func(key string) error) error {
	if s.cfg.Secrets == nil {
		return errors.New("key storage is not enabled")
	}
	tried := map[string]bool{}
	var last error
	for {
		keys, err := s.cfg.Store.AccountKeys(ctx, provider)
		if err != nil {
			return err
		}
		if len(keys) == 0 && last == nil {
			return noCredentialError{provider}
		}
		var id string
		var sealed []byte
		for _, k := range keys {
			if tried[k.ID] {
				continue
			}
			if _, resting := s.accounts.resting(k.ID, use); resting {
				continue
			}
			id, sealed = k.ID, k.Sealed
			break
		}
		if id == "" {
			if last != nil {
				return last
			}
			ids := make([]string, len(keys))
			for i, k := range keys {
				ids[i] = k.ID
			}
			return s.accounts.allRestingError(provider, use, ids)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		plain, err := s.cfg.Secrets.Open(sealed)
		if err != nil {
			return fmt.Errorf("the %s key cannot be opened: %w", provider, err)
		}
		tried[id] = true
		g := s.accounts.generation(id)
		err = call(string(plain))
		if err == nil {
			s.accounts.markUsed(id)
			return nil
		}
		var f apifault.Faulter
		kind := apifault.None
		if errors.As(err, &f) {
			kind = f.AccountFault()
		}
		if kind == apifault.None || ctx.Err() != nil {
			return err
		}
		s.accounts.restIf(id, use, kind, err.Error(), g)
		last = err
	}
}
