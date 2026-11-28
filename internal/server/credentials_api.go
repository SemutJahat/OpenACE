package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"openace/internal/store"
)

// ErrNoCredential is wrapped by Credential when a provider's key is not set.
var ErrNoCredential = errors.New("key is not set")

// credentialProviders are the providers a key can be stored for.
var credentialProviders = []string{"gemini", "openai"}

// settingKeys are the settings PUT /api/settings accepts.
var settingKeys = map[string]bool{"tts.voice": true, "tts.gemini.model": true, "stt.model": true, settingRenderGPU: true}

type noCredentialError struct{ provider string }

func (e noCredentialError) Error() string {
	return fmt.Sprintf("the %s key is not set on the Service keys page", e.provider)
}
func (e noCredentialError) Is(target error) bool { return target == ErrNoCredential }

// Credential returns the decrypted key of provider's first account that is
// not resting for any use (else the first account), for tools to use. It
// never logs or publishes the key. Calls made with it get no failover; use
// WithAccount for that.
func (s *Server) Credential(ctx context.Context, provider string) (string, error) {
	if s.cfg.Secrets == nil {
		return "", errors.New("key storage is not enabled")
	}
	keys, err := s.cfg.Store.AccountKeys(ctx, provider)
	if err != nil {
		return "", err
	}
	if len(keys) == 0 {
		return "", noCredentialError{provider}
	}
	pick := keys[0]
	for _, k := range keys {
		if len(s.accounts.activeRests(k.ID)) == 0 {
			pick = k
			break
		}
	}
	plain, err := s.cfg.Secrets.Open(pick.Sealed)
	if err != nil {
		return "", fmt.Errorf("the %s key cannot be opened: %w", provider, err)
	}
	return string(plain), nil
}

func (s *Server) needSecrets(w http.ResponseWriter) bool {
	if s.cfg.Secrets == nil {
		writeError(w, http.StatusServiceUnavailable, "key storage is not enabled")
		return false
	}
	return true
}

func knownProvider(p string) bool {
	for _, k := range credentialProviders {
		if k == p {
			return true
		}
	}
	return false
}

// restItem is one rest of an account as the UI sees it.
type restItem struct {
	Use     string     `json:"use"`
	Kind    string     `json:"kind"`
	Until   *time.Time `json:"until,omitempty"`
	Message string     `json:"message"`
}

// accountItem is an account as the UI sees it: never its key.
type accountItem struct {
	ID         string     `json:"id"`
	Label      string     `json:"label"`
	Position   int        `json:"position"`
	UpdatedAt  time.Time  `json:"updatedAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	Rests      []restItem `json:"rests"`
}

func (s *Server) accountItem(a store.CredentialAccount) accountItem {
	it := accountItem{ID: a.ID, Label: a.Label, Position: a.Position, UpdatedAt: a.UpdatedAt, Rests: []restItem{}}
	if t, ok := s.accounts.lastUsed(a.ID); ok {
		it.LastUsedAt = &t
	}
	rests := s.accounts.activeRests(a.ID)
	for _, use := range []string{useImage, useTTS, useSTT} {
		r, ok := rests[use]
		if !ok {
			continue
		}
		ri := restItem{Use: use, Kind: string(r.Kind), Message: r.Message}
		if !r.Until.IsZero() {
			u := r.Until
			ri.Until = &u
		}
		it.Rests = append(it.Rests, ri)
	}
	return it
}

func (s *Server) listCredentials(w http.ResponseWriter, r *http.Request) {
	if !s.needSecrets(w) {
		return
	}
	type item struct {
		Provider  string        `json:"provider"`
		Set       bool          `json:"set"`
		UpdatedAt *time.Time    `json:"updatedAt"`
		Accounts  []accountItem `json:"accounts"`
	}
	out := []item{}
	for _, p := range credentialProviders {
		list, err := s.cfg.Store.ListAccounts(r.Context(), p)
		if err != nil {
			log.Printf("openace: list keys: %v", err)
			writeError(w, http.StatusInternalServerError, "could not read the keys")
			return
		}
		it := item{Provider: p, Set: len(list) > 0, Accounts: []accountItem{}}
		for _, a := range list {
			if it.UpdatedAt == nil || a.UpdatedAt.After(*it.UpdatedAt) {
				t := a.UpdatedAt
				it.UpdatedAt = &t
			}
			it.Accounts = append(it.Accounts, s.accountItem(a))
		}
		out = append(out, it)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) putCredential(w http.ResponseWriter, r *http.Request) {
	if !s.needSecrets(w) {
		return
	}
	p := r.PathValue("provider")
	if !knownProvider(p) {
		writeError(w, http.StatusBadRequest, "unknown provider: "+p)
		return
	}
	var body struct {
		Value string `json:"value"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	v := strings.TrimSpace(body.Value)
	if v == "" {
		writeError(w, http.StatusBadRequest, errEmptyKey)
		return
	}
	sealed, err := s.cfg.Secrets.Seal([]byte(v))
	var id string
	if err == nil {
		id, err = s.cfg.Store.ReplaceFirstAccount(r.Context(), p, sealed)
	}
	if err != nil {
		log.Printf("openace: save key %s: %v", p, err)
		writeError(w, http.StatusInternalServerError, "could not save the key")
		return
	}
	s.accounts.forget(id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteCredential(w http.ResponseWriter, r *http.Request) {
	if !s.needSecrets(w) {
		return
	}
	p := r.PathValue("provider")
	if !knownProvider(p) {
		writeError(w, http.StatusBadRequest, "unknown provider: "+p)
		return
	}
	list, err := s.cfg.Store.ListAccounts(r.Context(), p)
	if err == nil {
		err = s.cfg.Store.DeleteAccounts(r.Context(), p)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete the key")
		return
	}
	for _, a := range list {
		s.accounts.forget(a.ID)
	}
	w.WriteHeader(http.StatusNoContent)
}

const (
	errLabel      = "label must be 1 to 60 characters"
	errLabelTaken = "an account with this label already exists"
	errNoAccount  = "unknown account"
	errBadOrder   = "the order must list every account exactly once"
	errEmptyKey   = "key must not be empty"
)

// cleanLabel trims a label and checks its length.
func cleanLabel(l string) (string, bool) {
	l = strings.TrimSpace(l)
	n := utf8.RuneCountInString(l)
	return l, n >= 1 && n <= 60
}

// accountRequest checks Secrets and the provider; ok false means the answer
// was written.
func (s *Server) accountRequest(w http.ResponseWriter, r *http.Request) (string, bool) {
	if !s.needSecrets(w) {
		return "", false
	}
	p := r.PathValue("provider")
	if !knownProvider(p) {
		writeError(w, http.StatusBadRequest, "unknown provider: "+p)
		return "", false
	}
	return p, true
}

// accountStoreError answers a store error of an account change.
func accountStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrLabelTaken):
		writeError(w, http.StatusBadRequest, errLabelTaken)
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusBadRequest, errNoAccount)
	case errors.Is(err, store.ErrBadOrder):
		writeError(w, http.StatusBadRequest, errBadOrder)
	default:
		log.Printf("openace: change key account: %v", err)
		writeError(w, http.StatusInternalServerError, "could not save the key")
	}
}

// addAccount serves POST /api/credentials/{provider}/accounts {label, value}.
func (s *Server) addAccount(w http.ResponseWriter, r *http.Request) {
	p, ok := s.accountRequest(w, r)
	if !ok {
		return
	}
	var body struct {
		Label string `json:"label"`
		Value string `json:"value"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	label, ok := cleanLabel(body.Label)
	if !ok {
		writeError(w, http.StatusBadRequest, errLabel)
		return
	}
	v := strings.TrimSpace(body.Value)
	if v == "" {
		writeError(w, http.StatusBadRequest, errEmptyKey)
		return
	}
	sealed, err := s.cfg.Secrets.Seal([]byte(v))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the key")
		return
	}
	a, err := s.cfg.Store.CreateAccount(r.Context(), p, label, sealed)
	if err != nil {
		accountStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.accountItem(a))
}

// patchAccount serves PATCH /api/credentials/{provider}/accounts/{id}
// {label?, value?}. A new key clears the account's rests.
func (s *Server) patchAccount(w http.ResponseWriter, r *http.Request) {
	p, ok := s.accountRequest(w, r)
	if !ok {
		return
	}
	var body struct {
		Label *string `json:"label"`
		Value *string `json:"value"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	var label *string
	if body.Label != nil {
		l, ok := cleanLabel(*body.Label)
		if !ok {
			writeError(w, http.StatusBadRequest, errLabel)
			return
		}
		label = &l
	}
	var sealed []byte
	if body.Value != nil {
		v := strings.TrimSpace(*body.Value)
		if v == "" {
			writeError(w, http.StatusBadRequest, errEmptyKey)
			return
		}
		var err error
		if sealed, err = s.cfg.Secrets.Seal([]byte(v)); err != nil {
			writeError(w, http.StatusInternalServerError, "could not save the key")
			return
		}
	}
	if label == nil && sealed == nil {
		writeError(w, http.StatusBadRequest, "nothing to change")
		return
	}
	id := r.PathValue("id")
	if err := s.cfg.Store.UpdateAccount(r.Context(), p, id, label, sealed); err != nil {
		accountStoreError(w, err)
		return
	}
	if sealed != nil {
		s.accounts.forget(id)
	}
	w.WriteHeader(http.StatusNoContent)
}

// deleteAccount serves DELETE /api/credentials/{provider}/accounts/{id}.
func (s *Server) deleteAccount(w http.ResponseWriter, r *http.Request) {
	p, ok := s.accountRequest(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if err := s.cfg.Store.DeleteAccount(r.Context(), p, id); err != nil {
		accountStoreError(w, err)
		return
	}
	s.accounts.forget(id)
	w.WriteHeader(http.StatusNoContent)
}

// reorderAccounts serves PUT /api/credentials/{provider}/order {ids}.
func (s *Server) reorderAccounts(w http.ResponseWriter, r *http.Request) {
	p, ok := s.accountRequest(w, r)
	if !ok {
		return
	}
	var body struct {
		IDs []string `json:"ids"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if err := s.cfg.Store.ReorderAccounts(r.Context(), p, body.IDs); err != nil {
		accountStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	m, err := s.cfg.Store.AllSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the settings")
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var body map[string]string
	if !readJSON(w, r, &body) {
		return
	}
	for k := range body {
		if !settingKeys[k] {
			writeError(w, http.StatusBadRequest, "unknown setting: "+k)
			return
		}
	}
	for k, v := range body {
		if err := s.cfg.Store.PutSetting(r.Context(), k, strings.TrimSpace(v)); err != nil {
			writeError(w, http.StatusInternalServerError, "could not save the settings")
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
