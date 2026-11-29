package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"

	"openace/internal/agbridge"
	"openace/internal/agent"
	"openace/internal/store"
)

// Bridge is the in-process Antigravity bridge (*agbridge.Bridge in
// production). Its tokens and key never leave the server: no response,
// event or log line carries them, nor any error text it returns.
type Bridge interface {
	Handler() http.Handler
	Key() string
	Accounts() []agbridge.Account
	Models() []agbridge.Model
	WaitUntil(model string) (time.Time, bool)
	StartLogin(ctx context.Context, accountID string) (agbridge.LoginStart, error)
	SubmitLoginCode(loginID, pasted string) error
	WaitLogin(ctx context.Context, loginID string) (agbridge.Account, error)
	CancelLogin(loginID string) error
	Delete(id string) error
	SetOrder(ids []string)
	SetDisabled(ids []string)                            // replaces the whole turned-off set
	RefreshAccount(ctx context.Context, id string) error // one account's models and quota
	Refresh(ctx context.Context) error                   // also lifts verification blocks
	Reload(ctx context.Context) error                    // Refresh that keeps verification blocks
}

// User-facing answers of the bridge routes. Nothing the bridge's errors say
// is passed on: their text may hold remnants of Google's answers.
const (
	errBridgeOff       = "The Antigravity bridge is not running."
	errBridgeLabel     = "Give the account a label."
	errBridgeStart     = "Could not start the sign-in."
	errBridgeTimeout   = "Sign-in timed out after 5 minutes."
	errBridgeBusy      = "Another sign-in is already waiting."
	errBridgeCancelled = "Sign-in was cancelled."
	errBridgeRejected  = "Google did not accept that sign-in. Try again."
	errBridgeState     = "That address is from another sign-in. Use the newest one."
	errBridgeCode      = "That address has no sign-in code. Paste the whole address you landed on."
	errBridgeRefresh   = "Could not refresh Google quota."
	errBridgeDelete    = "Could not remove the account."
	bridgeOrphanReason = "OpenACE has no sign-in saved for this account. Remove it and add it again."
)

// bridgeDefaultContext is the context window Codex is told about when the
// bridge does not know the chosen model's.
const bridgeDefaultContext = 1000000

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/bridge/accounts", s.listBridgeAccounts)
		mux.HandleFunc("POST /api/bridge/accounts/refresh", s.refreshBridge)
		mux.HandleFunc("PUT /api/bridge/accounts/order", s.reorderBridgeAccounts)
		mux.HandleFunc("PATCH /api/bridge/accounts/{id}", s.patchBridgeAccount)
		mux.HandleFunc("POST /api/bridge/accounts/{id}/refresh", s.refreshBridgeAccount)
		mux.HandleFunc("DELETE /api/bridge/accounts/{id}", s.deleteBridgeAccount)
		mux.HandleFunc("POST /api/bridge/logins", s.startBridgeLogin)
		mux.HandleFunc("POST /api/bridge/logins/{id}/wait", s.waitBridgeLogin)
		mux.HandleFunc("POST /api/bridge/logins/{id}/code", s.codeBridgeLogin)
		mux.HandleFunc("DELETE /api/bridge/logins/{id}", s.cancelBridgeLogin)
		// The bridge's OpenAI-compatible API for local agents. It sits behind
		// the same loopback-Host and cross-origin checks as the rest: Codex
		// sends neither Origin nor Sec-Fetch-Site, so it passes, while a web
		// page on another origin is refused. The bridge checks its own key.
		// Only GET and POST: a method-less "/bridge/" would conflict with
		// "GET /".
		bridge := s.bridgeHandler()
		mux.Handle("GET /bridge/", bridge)
		mux.Handle("POST /bridge/", bridge)
	})
}

// SetAddr records the address the HTTP listener really got (host:port), so
// agents are pointed at the bridge on it.
func (s *Server) SetAddr(addr string) {
	s.addrMu.Lock()
	s.addr = addr
	s.addrMu.Unlock()
}

// bridgeBase is the bridge's base URL on this server's listener, for
// example http://127.0.0.1:7878/bridge; "" before SetAddr.
func (s *Server) bridgeBase() string {
	s.addrMu.Lock()
	defer s.addrMu.Unlock()
	if s.addr == "" {
		return ""
	}
	return "http://" + s.addr + "/bridge"
}

func (s *Server) bridgeHandler() http.Handler {
	if s.cfg.Bridge == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusServiceUnavailable, errBridgeOff)
		})
	}
	return s.cfg.Bridge.Handler()
}

// needBridge answers 503 without a bridge.
func (s *Server) needBridge(w http.ResponseWriter) (Bridge, bool) {
	if s.cfg.Bridge == nil {
		writeError(w, http.StatusServiceUnavailable, errBridgeOff)
		return nil, false
	}
	return s.cfg.Bridge, true
}

// bridgeQuota is one quota window as the UI sees it.
type bridgeQuota struct {
	Label     string     `json:"label"`
	Remaining int        `json:"remaining"`
	Total     int        `json:"total"`
	ResetAt   *time.Time `json:"resetAt,omitempty"`
}

// bridgeAccountItem is a Google account as the UI sees it. It has no token
// field.
type bridgeAccountItem struct {
	ID         string        `json:"id"`
	Label      string        `json:"label"`
	Email      string        `json:"email"`
	Status     string        `json:"status"`
	Reason     string        `json:"reason"`
	Models     []string      `json:"models"`
	Quota      []bridgeQuota `json:"quota"`
	LastUsedAt *time.Time    `json:"lastUsedAt,omitempty"`
	Enabled    bool          `json:"enabled"`
	// LastRefreshedAt is when Google last answered this account's read.
	LastRefreshedAt *time.Time       `json:"lastRefreshedAt,omitempty"`
	Cooldowns       []bridgeCooldown `json:"cooldowns"`
}

// bridgeCooldown is a model (or, with an empty model, the whole account) that
// rests until a time.
type bridgeCooldown struct {
	Model string    `json:"model"`
	Until time.Time `json:"until"`
}

func bridgeItem(a agbridge.Account, label string, enabled bool) bridgeAccountItem {
	it := bridgeAccountItem{ID: a.ID, Label: label, Email: a.Email, Status: a.Status, Reason: a.Reason,
		Models: append([]string{}, a.Models...), Quota: []bridgeQuota{}, Enabled: enabled, Cooldowns: []bridgeCooldown{}}
	for _, c := range a.Cooldowns {
		it.Cooldowns = append(it.Cooldowns, bridgeCooldown{Model: c.Model, Until: c.Until.UTC()})
	}
	if a.LastRefreshed != nil && !a.LastRefreshed.IsZero() {
		t := a.LastRefreshed.UTC()
		it.LastRefreshedAt = &t
	}
	for _, q := range a.Quota {
		bq := bridgeQuota{Label: q.Label, Remaining: q.Remaining, Total: q.Total}
		if !q.ResetAt.IsZero() {
			t := q.ResetAt.UTC()
			bq.ResetAt = &t
		}
		it.Quota = append(it.Quota, bq)
	}
	if a.LastUsed != nil && !a.LastUsed.IsZero() {
		t := a.LastUsed.UTC()
		it.LastUsedAt = &t
	}
	return it
}

// pushBridgeOrder gives the bridge the store's account order and the ids of
// the accounts that are turned off (the bridge replaces its whole set, so
// this also drops a deleted account).
func (s *Server) pushBridgeOrder(ctx context.Context, b Bridge) {
	rows, err := s.cfg.Store.ListBridgeAccounts(ctx)
	if err != nil {
		log.Printf("openace: antigravity bridge: reading the account order failed")
		return
	}
	ids := make([]string, len(rows))
	off := []string{}
	for i, r := range rows {
		ids[i] = r.ID
		if !r.Enabled {
			off = append(off, r.ID)
		}
	}
	b.SetOrder(ids)
	b.SetDisabled(off)
}

// listBridgeAccounts serves GET /api/bridge/accounts: the accounts in store
// order with their labels. An account the bridge has but the store lacks is
// stored with its email as label; a stored row the bridge lacks is listed as
// needing a sign-in, so it can be removed.
func (s *Server) listBridgeAccounts(w http.ResponseWriter, r *http.Request) {
	b, ok := s.needBridge(w)
	if !ok {
		return
	}
	ctx := r.Context()
	accts := b.Accounts()
	rows, err := s.cfg.Store.ListBridgeAccounts(ctx)
	if err != nil {
		log.Printf("openace: antigravity bridge: reading accounts failed")
		writeError(w, http.StatusInternalServerError, "could not read the accounts")
		return
	}
	stored := map[string]bool{}
	for _, row := range rows {
		stored[row.ID] = true
	}
	added := false
	for _, a := range accts {
		if stored[a.ID] {
			continue
		}
		label := a.Email
		if label == "" {
			label = a.ID
		}
		if err := s.cfg.Store.AddBridgeAccount(ctx, a.ID, label); err != nil {
			log.Printf("openace: antigravity bridge: saving a missing account label failed")
			continue
		}
		added = true
	}
	if added {
		if rows, err = s.cfg.Store.ListBridgeAccounts(ctx); err != nil {
			log.Printf("openace: antigravity bridge: reading accounts failed")
			writeError(w, http.StatusInternalServerError, "could not read the accounts")
			return
		}
		s.pushBridgeOrder(ctx, b)
	}
	byID := map[string]agbridge.Account{}
	for _, a := range accts {
		byID[a.ID] = a
	}
	out := []bridgeAccountItem{}
	listed := map[string]bool{}
	for _, row := range rows {
		a, ok := byID[row.ID]
		if !ok {
			a = agbridge.Account{ID: row.ID, Status: agbridge.StatusNeedsSignIn, Reason: bridgeOrphanReason}
		}
		out = append(out, bridgeItem(a, row.Label, row.Enabled))
		listed[row.ID] = true
	}
	for _, a := range accts { // only when saving its row failed
		if !listed[a.ID] {
			out = append(out, bridgeItem(a, a.Email, true))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// bridgeLogin is what a sign-in was started for.
type bridgeLogin struct {
	label   string // the new account's label; "" for Sign in again
	account string // the account signed in again; "" for a new one
}

// bridgeLogins remembers what each started sign-in is for, by its id. The
// bridge runs one sign-in at a time, so starting one forgets the others.
type bridgeLogins struct {
	mu sync.Mutex
	m  map[string]bridgeLogin
}

func (l *bridgeLogins) set(id string, v bridgeLogin) {
	l.mu.Lock()
	l.m = map[string]bridgeLogin{id: v}
	l.mu.Unlock()
}

func (l *bridgeLogins) get(id string) (bridgeLogin, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	v, ok := l.m[id]
	return v, ok
}

func (l *bridgeLogins) drop(id string) {
	l.mu.Lock()
	delete(l.m, id)
	l.mu.Unlock()
}

// startBridgeLogin serves POST /api/bridge/logins {label?, account?}: a
// Google sign-in in the system browser, for a new account (label needed) or
// to Sign in again (account). 201 {id, authUrl, listening}; the UI then
// waits on it, and offers authUrl and the paste field meanwhile.
func (s *Server) startBridgeLogin(w http.ResponseWriter, r *http.Request) {
	b, ok := s.needBridge(w)
	if !ok {
		return
	}
	var body struct {
		Label   string `json:"label"`
		Account string `json:"account"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	login := bridgeLogin{account: body.Account}
	if body.Account == "" {
		label, ok := cleanLabel(body.Label)
		if !ok {
			writeError(w, http.StatusBadRequest, errBridgeLabel)
			return
		}
		login.label = label
	}
	st, err := b.StartLogin(r.Context(), body.Account)
	switch {
	case errors.Is(err, agbridge.ErrUnknownAccount):
		writeError(w, http.StatusNotFound, "not found")
		return
	case errors.Is(err, agbridge.ErrLoginBusy):
		writeError(w, http.StatusConflict, errBridgeBusy)
		return
	case err != nil:
		log.Printf("openace: antigravity bridge: starting a sign-in failed")
		writeError(w, http.StatusInternalServerError, errBridgeStart)
		return
	}
	s.bridgeLogins.set(st.ID, login)
	writeJSON(w, http.StatusCreated, struct {
		ID        string `json:"id"`
		AuthURL   string `json:"authUrl"`
		Listening bool   `json:"listening"`
	}{st.ID, st.AuthURL, st.Listening})
}

// waitBridgeLogin serves POST /api/bridge/logins/{id}/wait: it blocks until
// the sign-in ends and answers the account. A new account's row is added
// with its label (201); an account already added, or signed in again, keeps
// its label (200).
func (s *Server) waitBridgeLogin(w http.ResponseWriter, r *http.Request) {
	b, ok := s.needBridge(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	login, ok := s.bridgeLogins.get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	acct, err := b.WaitLogin(r.Context(), id)
	s.bridgeLogins.drop(id) // WaitLogin always ends the sign-in
	if err != nil {
		if r.Context().Err() != nil {
			return // the client left: nothing to answer
		}
		var other *agbridge.OtherAccountError
		switch {
		case errors.As(err, &other):
			writeError(w, http.StatusConflict, "You signed in as "+other.Email+". Sign in with the account you are replacing.")
		case errors.Is(err, agbridge.ErrUnknownLogin):
			writeError(w, http.StatusNotFound, "not found")
		case errors.Is(err, agbridge.ErrLoginTimeout):
			writeError(w, http.StatusRequestTimeout, errBridgeTimeout)
		case errors.Is(err, agbridge.ErrLoginCancelled):
			writeError(w, http.StatusConflict, errBridgeCancelled)
		default:
			log.Printf("openace: antigravity bridge: Google sign-in failed")
			writeError(w, http.StatusBadGateway, errBridgeRejected)
		}
		return
	}
	// The bridge has the account now; the store follows even if the client
	// has gone.
	ctx := context.WithoutCancel(r.Context())
	label := login.label
	if login.account != "" {
		if label = acct.Email; label == "" {
			label = acct.ID
		}
	}
	code, item, err := s.storeBridgeAccount(ctx, b, acct, label)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the account")
		return
	}
	if login.account != "" {
		code = http.StatusOK
	}
	writeJSON(w, code, item)
}

// codeBridgeLogin serves POST /api/bridge/logins/{id}/code {url}: the
// address the browser landed on (or a bare code), for when the callback
// cannot reach OpenACE.
func (s *Server) codeBridgeLogin(w http.ResponseWriter, r *http.Request) {
	b, ok := s.needBridge(w)
	if !ok {
		return
	}
	var body struct {
		URL string `json:"url"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	err := b.SubmitLoginCode(r.PathValue("id"), body.URL)
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, agbridge.ErrUnknownLogin):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, agbridge.ErrStateMismatch):
		writeError(w, http.StatusBadRequest, errBridgeState)
	default:
		writeError(w, http.StatusBadRequest, errBridgeCode)
	}
}

// cancelBridgeLogin serves DELETE /api/bridge/logins/{id}: the sign-in ends
// and its listener closes; a waiting request answers 409.
func (s *Server) cancelBridgeLogin(w http.ResponseWriter, r *http.Request) {
	b, ok := s.needBridge(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if err := b.CancelLogin(id); err != nil { // only an unknown sign-in fails
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	s.bridgeLogins.drop(id)
	w.WriteHeader(http.StatusNoContent)
}

// storeBridgeAccount adds acct's row with label unless it has one, which
// keeps its label; 201 when added, else 200.
func (s *Server) storeBridgeAccount(ctx context.Context, b Bridge, acct agbridge.Account, label string) (int, bridgeAccountItem, error) {
	rows, err := s.cfg.Store.ListBridgeAccounts(ctx)
	if err != nil {
		log.Printf("openace: antigravity bridge: reading accounts failed")
		return 0, bridgeAccountItem{}, err
	}
	for _, row := range rows {
		if row.ID == acct.ID {
			return http.StatusOK, bridgeItem(acct, row.Label, row.Enabled), nil
		}
	}
	if err := s.cfg.Store.AddBridgeAccount(ctx, acct.ID, label); err != nil {
		log.Printf("openace: antigravity bridge: saving the account label failed")
		return 0, bridgeAccountItem{}, err
	}
	s.pushBridgeOrder(ctx, b)
	return http.StatusCreated, bridgeItem(acct, label, true), nil
}

// patchBridgeAccount serves PATCH /api/bridge/accounts/{id} {label?, enabled?}:
// at least one of them. An unknown id is 404 and changes nothing.
func (s *Server) patchBridgeAccount(w http.ResponseWriter, r *http.Request) {
	b, ok := s.needBridge(w)
	if !ok {
		return
	}
	var body struct {
		Label   *string `json:"label"`
		Enabled *bool   `json:"enabled"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Label == nil && body.Enabled == nil {
		writeError(w, http.StatusBadRequest, "Send a label or enabled.")
		return
	}
	var label string
	if body.Label != nil {
		if label, ok = cleanLabel(*body.Label); !ok {
			writeError(w, http.StatusBadRequest, errBridgeLabel)
			return
		}
	}
	id := r.PathValue("id")
	ctx := r.Context()
	var err error
	if body.Label != nil {
		err = s.cfg.Store.RenameBridgeAccount(ctx, id, label)
	}
	if err == nil && body.Enabled != nil {
		err = s.cfg.Store.SetBridgeAccountEnabled(ctx, id, *body.Enabled)
	}
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		log.Printf("openace: antigravity bridge: saving an account change failed")
		writeError(w, http.StatusInternalServerError, "could not save the change")
		return
	}
	s.pushBridgeOrder(ctx, b)
	w.WriteHeader(http.StatusNoContent)
}

// refreshBridgeAccount serves POST /api/bridge/accounts/{id}/refresh: one
// account's live models and quota. 404 for an unknown id.
func (s *Server) refreshBridgeAccount(w http.ResponseWriter, r *http.Request) {
	b, ok := s.needBridge(w)
	if !ok {
		return
	}
	err := b.RefreshAccount(r.Context(), r.PathValue("id"))
	switch {
	case errors.Is(err, agbridge.ErrUnknownAccount):
		writeError(w, http.StatusNotFound, "not found")
	case err != nil:
		if r.Context().Err() != nil {
			return
		}
		log.Printf("openace: antigravity bridge: account refresh failed")
		writeError(w, http.StatusBadGateway, errBridgeRefresh)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// reorderBridgeAccounts serves PUT /api/bridge/accounts/order {ids}.
func (s *Server) reorderBridgeAccounts(w http.ResponseWriter, r *http.Request) {
	b, ok := s.needBridge(w)
	if !ok {
		return
	}
	var body struct {
		IDs []string `json:"ids"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	err := s.cfg.Store.ReorderBridgeAccounts(r.Context(), body.IDs)
	if errors.Is(err, store.ErrBadOrder) {
		writeError(w, http.StatusBadRequest, errBadOrder)
		return
	}
	if err != nil {
		log.Printf("openace: antigravity bridge: saving the account order failed")
		writeError(w, http.StatusInternalServerError, "could not save the order")
		return
	}
	s.pushBridgeOrder(r.Context(), b)
	w.WriteHeader(http.StatusNoContent)
}

// deleteBridgeAccount serves DELETE /api/bridge/accounts/{id}: the bridge
// removes the account and its sealed file, then the store row goes. A row
// the bridge no longer has still goes; an id neither knows is 404.
func (s *Server) deleteBridgeAccount(w http.ResponseWriter, r *http.Request) {
	b, ok := s.needBridge(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	ctx := r.Context()
	err := b.Delete(id)
	unknown := errors.Is(err, agbridge.ErrUnknownAccount)
	if err != nil && !unknown {
		log.Printf("openace: antigravity bridge: removing an account failed")
		writeError(w, http.StatusInternalServerError, errBridgeDelete)
		return
	}
	rows, err := s.cfg.Store.ListBridgeAccounts(ctx)
	if err != nil {
		log.Printf("openace: antigravity bridge: reading accounts failed")
		writeError(w, http.StatusInternalServerError, errBridgeDelete)
		return
	}
	stored := false
	for _, row := range rows {
		if row.ID == id {
			stored = true
			break
		}
	}
	if unknown && !stored {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if stored {
		if err := s.cfg.Store.DeleteBridgeAccount(context.WithoutCancel(ctx), id); err != nil {
			log.Printf("openace: antigravity bridge: removing an account label failed")
			writeError(w, http.StatusInternalServerError, errBridgeDelete)
			return
		}
	}
	s.pushBridgeOrder(context.WithoutCancel(ctx), b)
	w.WriteHeader(http.StatusNoContent)
}

// refreshBridge serves POST /api/bridge/accounts/refresh: live models and
// quota for every account. The owner's Refresh also lifts verification
// blocks; the Quota page's timer (?auto=1) does not.
func (s *Server) refreshBridge(w http.ResponseWriter, r *http.Request) {
	b, ok := s.needBridge(w)
	if !ok {
		return
	}
	refresh := b.Refresh
	if r.URL.Query().Get("auto") == "1" {
		refresh = b.Reload
	}
	if err := refresh(r.Context()); err != nil {
		if r.Context().Err() != nil {
			return
		}
		log.Printf("openace: antigravity bridge: quota refresh failed")
		writeError(w, http.StatusBadGateway, errBridgeRefresh)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// bridgeLaunch is what the Antigravity (bridge) agent adds to Codex's
// command for profile p: the bridge arguments, with the model's context
// window, before the profile's own, and the bridge key as an environment
// variable, its only way to the agent. Its errors are fit for the user.
func (s *Server) bridgeLaunch(p store.AgentProfile) (args, env []string, err error) {
	b := s.cfg.Bridge
	if b == nil || s.bridgeBase() == "" {
		return nil, nil, errors.New(errBridgeOff)
	}
	accounts := b.Accounts()
	if len(accounts) == 0 {
		return nil, nil, errors.New("Add a Google account on the Quota page first.")
	}
	if p.Model == "" {
		return nil, nil, errors.New("Pick a model for this profile.")
	}
	window := 0
	if models := b.Models(); len(models) > 0 {
		i := slices.IndexFunc(models, func(m agbridge.Model) bool { return m.ID == p.Model })
		if i < 0 {
			if slices.ContainsFunc(accounts, func(a agbridge.Account) bool {
				return a.Status == agbridge.StatusDisabled && slices.Contains(a.Models, p.Model)
			}) {
				return nil, nil, errors.New("The Google account that can use " + p.Model + " is turned off. Turn it on in the Quota page, or pick another model.")
			}
			return nil, nil, errors.New("No Google account can use " + p.Model + ". Pick another model or add an account that has it.")
		}
		window = models[i].ContextWindow
	} else if !slices.ContainsFunc(accounts, func(a agbridge.Account) bool {
		return a.Status == agbridge.StatusReady || a.Status == agbridge.StatusResting
	}) {
		// Models() lists usable accounts only: none is usable at all.
		if !slices.ContainsFunc(accounts, func(a agbridge.Account) bool { return a.Status != agbridge.StatusDisabled }) {
			return nil, nil, errors.New("Every Google account is turned off. Turn one on in the Quota page.")
		}
		return nil, nil, errors.New("No Google account is ready. Sign in again on the Quota page.")
	}
	// Otherwise no usable account's model list is known yet (Google has not
	// answered a model read): the bridge decides per request, so launch with
	// the default window.
	if window <= 0 {
		window = bridgeDefaultContext
	}
	args = append(agent.BridgeArgs(s.bridgeBase(), window), p.ExtraArgs...)
	return args, []string{agent.BridgeKeyEnv + "=" + b.Key()}, nil
}
