package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"openace/internal/agent"
	"openace/internal/gembridge"
	"openace/internal/store"
)

// Bridge is the in-process Gemini bridge (*gembridge.Bridge in production).
// Its cookie headers and key never leave the server: no response, event or
// log line carries them, nor any error text it returns.
type Bridge interface {
	Handler() http.Handler
	Key() string
	Accounts() []gembridge.Account
	Models() []gembridge.Model
	WaitUntil(model string) (time.Time, bool)
	Login(ctx context.Context) (string, error)
	Import(ctx context.Context, cookieHeader string) (gembridge.Account, error)
	ImportFor(ctx context.Context, id, cookieHeader string) (gembridge.Account, error)
	Delete(id string) error
	SetOrder(ids []string)
	Refresh(ctx context.Context) error
}

// User-facing answers of the bridge routes. Nothing gsb says is passed on:
// its text can hold cookie remnants or hints for gsb's own CLI.
const (
	errBridgeOff       = "The Gemini bridge is not running."
	errBridgeLabel     = "Give the account a label."
	errBridgeNoBrowser = "Install Google Chrome, Chromium, Brave or Edge to add an account."
	errBridgeTimeout   = "Sign-in timed out after 5 minutes."
	errBridgeBusy      = "Another sign-in window is already open."
	errBridgeNoSession = "No Google sign-in was found in that window."
	errBridgeRejected  = "Google did not accept that sign-in. Try again."
	errBridgeRefresh   = "Could not refresh Google quota."
	errBridgeDelete    = "Could not remove the account."
	errBridgeOther     = "That window signed in as another Google account"
	bridgeOrphanReason = "OpenACE has no sign-in saved for this account. Remove it and add it again."
)

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/bridge/accounts", s.listBridgeAccounts)
		mux.HandleFunc("POST /api/bridge/accounts", s.addBridgeAccount)
		mux.HandleFunc("POST /api/bridge/accounts/refresh", s.refreshBridge)
		mux.HandleFunc("PUT /api/bridge/accounts/order", s.reorderBridgeAccounts)
		mux.HandleFunc("POST /api/bridge/accounts/{id}/signin", s.signinBridgeAccount)
		mux.HandleFunc("PATCH /api/bridge/accounts/{id}", s.renameBridgeAccount)
		mux.HandleFunc("DELETE /api/bridge/accounts/{id}", s.deleteBridgeAccount)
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

// bridgeAccountItem is a Google account as the UI sees it. It has no
// cookie field.
type bridgeAccountItem struct {
	ID         string        `json:"id"`
	Label      string        `json:"label"`
	Email      string        `json:"email"`
	Status     string        `json:"status"`
	Reason     string        `json:"reason"`
	Models     []string      `json:"models"`
	Quota      []bridgeQuota `json:"quota"`
	LastUsedAt *time.Time    `json:"lastUsedAt,omitempty"`
}

func bridgeItem(a gembridge.Account, label string) bridgeAccountItem {
	it := bridgeAccountItem{ID: a.ID, Label: label, Email: a.Email, Status: a.Status, Reason: a.Reason,
		Models: append([]string{}, a.Models...), Quota: []bridgeQuota{}}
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

// pushBridgeOrder gives the bridge the store's account order.
func (s *Server) pushBridgeOrder(ctx context.Context, b Bridge) {
	rows, err := s.cfg.Store.ListBridgeAccounts(ctx)
	if err != nil {
		log.Printf("openace: gemini bridge: reading the account order failed")
		return
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	b.SetOrder(ids)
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
		log.Printf("openace: gemini bridge: reading accounts failed")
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
			log.Printf("openace: gemini bridge: saving a missing account label failed")
			continue
		}
		added = true
	}
	if added {
		if rows, err = s.cfg.Store.ListBridgeAccounts(ctx); err != nil {
			log.Printf("openace: gemini bridge: reading accounts failed")
			writeError(w, http.StatusInternalServerError, "could not read the accounts")
			return
		}
		s.pushBridgeOrder(ctx, b)
	}
	byID := map[string]gembridge.Account{}
	for _, a := range accts {
		byID[a.ID] = a
	}
	out := []bridgeAccountItem{}
	listed := map[string]bool{}
	for _, row := range rows {
		a, ok := byID[row.ID]
		if !ok {
			a = gembridge.Account{ID: row.ID, Status: gembridge.StatusNeedsSignIn, Reason: bridgeOrphanReason}
		}
		out = append(out, bridgeItem(a, row.Label))
		listed[row.ID] = true
	}
	for _, a := range accts { // only when saving its row failed
		if !listed[a.ID] {
			out = append(out, bridgeItem(a, a.Email))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// addBridgeAccount serves POST /api/bridge/accounts {label}: a Google
// sign-in window, then the account's import, all within the request (a
// client that leaves cancels it). 201 with the account; a Google account
// already added keeps its label and answers 200.
func (s *Server) addBridgeAccount(w http.ResponseWriter, r *http.Request) {
	b, ok := s.needBridge(w)
	if !ok {
		return
	}
	var body struct {
		Label string `json:"label"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	label, ok := cleanLabel(body.Label)
	if !ok {
		writeError(w, http.StatusBadRequest, errBridgeLabel)
		return
	}
	header, ok := s.bridgeLogin(w, r, b)
	if !ok {
		return
	}
	acct, err := b.Import(r.Context(), header)
	if err != nil {
		bridgeImportError(w, r, err, "import")
		return
	}
	// The bridge has the account now; the store follows even if the client
	// has gone.
	ctx := context.WithoutCancel(r.Context())
	code, item, err := s.storeBridgeAccount(ctx, b, acct, label)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the account")
		return
	}
	writeJSON(w, code, item)
}

// signinBridgeAccount serves POST /api/bridge/accounts/{id}/signin: a new
// Google sign-in for an account whose sign-in expired. A window signed in
// to another Google account answers 409 and changes nothing.
func (s *Server) signinBridgeAccount(w http.ResponseWriter, r *http.Request) {
	b, ok := s.needBridge(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	known := false
	for _, a := range b.Accounts() {
		if a.ID == id {
			known = true
			break
		}
	}
	if !known {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	header, ok := s.bridgeLogin(w, r, b)
	if !ok {
		return
	}
	acct, err := b.ImportFor(r.Context(), id, header)
	if errors.Is(err, gembridge.ErrOtherAccount) {
		msg := errBridgeOther + "."
		if email := otherAccountEmail(err); email != "" {
			msg = errBridgeOther + " (" + email + ")."
		}
		writeError(w, http.StatusConflict, msg)
		return
	}
	if errors.Is(err, gembridge.ErrUnknownAccount) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		bridgeImportError(w, r, err, "sign-in")
		return
	}
	email := acct.Email
	if email == "" {
		email = acct.ID
	}
	_, item, err := s.storeBridgeAccount(context.WithoutCancel(r.Context()), b, acct, email)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the account")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// storeBridgeAccount adds acct's row with label unless it has one, which
// keeps its label; 201 when added, else 200.
func (s *Server) storeBridgeAccount(ctx context.Context, b Bridge, acct gembridge.Account, label string) (int, bridgeAccountItem, error) {
	rows, err := s.cfg.Store.ListBridgeAccounts(ctx)
	if err != nil {
		log.Printf("openace: gemini bridge: reading accounts failed")
		return 0, bridgeAccountItem{}, err
	}
	for _, row := range rows {
		if row.ID == acct.ID {
			return http.StatusOK, bridgeItem(acct, row.Label), nil
		}
	}
	if err := s.cfg.Store.AddBridgeAccount(ctx, acct.ID, label); err != nil {
		log.Printf("openace: gemini bridge: saving the account label failed")
		return 0, bridgeAccountItem{}, err
	}
	s.pushBridgeOrder(ctx, b)
	return http.StatusCreated, bridgeItem(acct, label), nil
}

// bridgeLogin runs the Google sign-in window and returns the cookie header;
// ok false means the answer was written, or the client is gone.
func (s *Server) bridgeLogin(w http.ResponseWriter, r *http.Request, b Bridge) (string, bool) {
	header, err := b.Login(r.Context())
	if r.Context().Err() != nil {
		return "", false // the client left: nothing to answer, nothing imported
	}
	switch {
	case err == nil:
		return header, true
	case errors.Is(err, gembridge.ErrNoBrowser):
		writeError(w, http.StatusBadRequest, errBridgeNoBrowser)
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusBadRequest, errBridgeTimeout)
	case errors.Is(err, gembridge.ErrLoginBusy):
		writeError(w, http.StatusConflict, errBridgeBusy)
	default:
		log.Printf("openace: gemini bridge: Google sign-in window failed")
		writeError(w, http.StatusBadGateway, errBridgeRejected)
	}
	return "", false
}

// bridgeImportError answers a failed Import or ImportFor; what names the
// step in the log line, which never carries the error's text.
func bridgeImportError(w http.ResponseWriter, r *http.Request, err error, what string) {
	if r.Context().Err() != nil {
		return
	}
	if errors.Is(err, gembridge.ErrNoSession) {
		writeError(w, http.StatusBadRequest, errBridgeNoSession)
		return
	}
	log.Printf("openace: gemini bridge: account %s failed", what)
	writeError(w, http.StatusBadGateway, errBridgeRejected)
}

// emailPattern is what otherAccountEmail accepts as an email.
var emailPattern = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)

// otherAccountEmail returns the email an ErrOtherAccount error names, or ""
// when it names none that looks like an email address.
func otherAccountEmail(err error) string {
	prefix := gembridge.ErrOtherAccount.Error() + ": "
	msg := err.Error()
	i := strings.Index(msg, prefix)
	if i < 0 {
		return ""
	}
	email := strings.TrimSpace(msg[i+len(prefix):])
	if len(email) > 254 || !emailPattern.MatchString(email) {
		return ""
	}
	return email
}

// renameBridgeAccount serves PATCH /api/bridge/accounts/{id} {label}.
func (s *Server) renameBridgeAccount(w http.ResponseWriter, r *http.Request) {
	b, ok := s.needBridge(w)
	if !ok {
		return
	}
	var body struct {
		Label string `json:"label"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	label, ok := cleanLabel(body.Label)
	if !ok {
		writeError(w, http.StatusBadRequest, errBridgeLabel)
		return
	}
	err := s.cfg.Store.RenameBridgeAccount(r.Context(), r.PathValue("id"), label)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		log.Printf("openace: gemini bridge: renaming an account failed")
		writeError(w, http.StatusInternalServerError, "could not save the label")
		return
	}
	s.pushBridgeOrder(r.Context(), b)
	w.WriteHeader(http.StatusNoContent)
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
		log.Printf("openace: gemini bridge: saving the account order failed")
		writeError(w, http.StatusInternalServerError, "could not save the order")
		return
	}
	s.pushBridgeOrder(r.Context(), b)
	w.WriteHeader(http.StatusNoContent)
}

// deleteBridgeAccount serves DELETE /api/bridge/accounts/{id}: the bridge
// removes the account and its cookie file, then the store row goes. A row
// the bridge no longer has still goes; an id neither knows is 404.
func (s *Server) deleteBridgeAccount(w http.ResponseWriter, r *http.Request) {
	b, ok := s.needBridge(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	ctx := r.Context()
	err := b.Delete(id)
	unknown := errors.Is(err, gembridge.ErrUnknownAccount)
	if err != nil && !unknown {
		log.Printf("openace: gemini bridge: removing an account failed")
		writeError(w, http.StatusInternalServerError, errBridgeDelete)
		return
	}
	rows, err := s.cfg.Store.ListBridgeAccounts(ctx)
	if err != nil {
		log.Printf("openace: gemini bridge: reading accounts failed")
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
			log.Printf("openace: gemini bridge: removing an account label failed")
			writeError(w, http.StatusInternalServerError, errBridgeDelete)
			return
		}
	}
	s.pushBridgeOrder(context.WithoutCancel(ctx), b)
	w.WriteHeader(http.StatusNoContent)
}

// refreshBridge serves POST /api/bridge/accounts/refresh: live models and
// quota for every account.
func (s *Server) refreshBridge(w http.ResponseWriter, r *http.Request) {
	b, ok := s.needBridge(w)
	if !ok {
		return
	}
	if err := b.Refresh(r.Context()); err != nil {
		if r.Context().Err() != nil {
			return
		}
		log.Printf("openace: gemini bridge: quota refresh failed")
		writeError(w, http.StatusBadGateway, errBridgeRefresh)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// bridgeLaunch is what the Gemini (bridge) agent adds to Codex's command for
// profile p: the bridge arguments before the profile's own, and the bridge
// key as an environment variable, its only way to the agent. Its errors are
// fit for the user.
func (s *Server) bridgeLaunch(p store.AgentProfile) (args, env []string, err error) {
	b := s.cfg.Bridge
	if b == nil || s.bridgeBase() == "" {
		return nil, nil, errors.New(errBridgeOff)
	}
	if len(b.Accounts()) == 0 {
		return nil, nil, errors.New("Add a Google account on the Agents page first.")
	}
	if p.Model == "" {
		return nil, nil, errors.New("Pick a model for this profile.")
	}
	if !slices.ContainsFunc(b.Models(), func(m gembridge.Model) bool { return m.ID == p.Model }) {
		return nil, nil, errors.New("No Google account can use " + p.Model + ". Pick another model or add an account that has it.")
	}
	args = append(agent.BridgeArgs(s.bridgeBase()), p.ExtraArgs...)
	return args, []string{agent.BridgeKeyEnv + "=" + b.Key()}, nil
}
