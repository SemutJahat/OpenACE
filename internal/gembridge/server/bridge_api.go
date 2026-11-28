package server

// OpenACE: read and write access for the embedding gembridge.Bridge. This file
// is not part of upstream gsb.

import (
	"sort"
	"time"

	"openace/internal/gembridge/gemini"
)

// SetClientFactory replaces how upstream clients are built (tests pass a fake).
// Call it before StartBackgroundWorkers.
func (s *Server) SetClientFactory(f func(a *AccountState) UpstreamClient) {
	s.clientFactory = f
}

// AccountView is a copy of one account's state, taken under its lock. It holds
// no cookies.
type AccountView struct {
	ID               string
	Email            string
	Disabled         bool
	Quarantined      bool
	QuarantineReason string
	// Status and StatusReason are gsb's own verdict (AccountStatus).
	Status       string
	StatusReason string
	Models       []gemini.ModelInfo
	Quota        []gemini.QuotaBucket
	LastUsed     time.Time
}

// AccountViews returns every loaded account in pool order.
func (s *Server) AccountViews() []AccountView {
	now := s.now()
	accts := s.Accounts()
	out := make([]AccountView, 0, len(accts))
	for _, a := range accts {
		if a == nil {
			continue
		}
		status, reason := AccountStatus(a, now)
		a.mu.RLock()
		out = append(out, AccountView{
			ID:               a.ID,
			Email:            a.Email,
			Disabled:         a.Disabled,
			Quarantined:      a.Quarantined,
			QuarantineReason: a.QuarantineReason,
			Status:           status,
			StatusReason:     reason,
			Models:           append([]gemini.ModelInfo(nil), a.Models...),
			Quota:            cloneQuotaBuckets(a.Quota),
			LastUsed:         a.LastUsed,
		})
		a.mu.RUnlock()
	}
	return out
}

// Now is the server clock.
func (s *Server) Now() time.Time { return s.now() }

// SpentQuotaForModel returns the buckets with a future reset that stop model
// from being served: the 5h and weekly windows (not for lite models), the
// model family's buckets and gsb's per-model cooldowns.
func SpentQuotaForModel(quota []gemini.QuotaBucket, model string, now time.Time) []gemini.QuotaBucket {
	return spentQuotaForModel(quota, model, now, false)
}

// LooksLikeAuthFailure reports whether msg is Google rejecting the saved session.
func LooksLikeAuthFailure(msg string) bool { return looksLikeAuthFailure(msg) }

// SetAccountPriority sets the fill-first order and reorders the loaded
// accounts to match; ids not listed keep their relative order after the listed
// ones. Nothing is written to disk.
func (s *Server) SetAccountPriority(ids []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := s.cfgSnapshot().Clone()
	cfg.AccountPriority = append([]string(nil), ids...)
	s.cfgPtr.Store(&cfg)
	ordered := append([]*AccountState(nil), s.accounts...)
	ranks := s.accountRanks(ordered)
	sort.SliceStable(ordered, func(i, j int) bool { return ranks[ordered[i].ID] < ranks[ordered[j].ID] })
	s.accounts = ordered
}
