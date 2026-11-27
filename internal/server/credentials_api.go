package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"openace/internal/store"
)

// ErrNoCredential is wrapped by Credential when a provider's key is not set.
var ErrNoCredential = errors.New("key is not set")

// credentialProviders are the providers a key can be stored for.
var credentialProviders = []string{"gemini", "elevenlabs", "openai"}

// settingKeys are the settings PUT /api/settings accepts.
var settingKeys = map[string]bool{"tts.voice": true, "tts.model": true, "tts.gemini.model": true, "stt.model": true, settingRenderGPU: true}

type noCredentialError struct{ provider string }

func (e noCredentialError) Error() string {
	return fmt.Sprintf("the %s key is not set on the Agents page", e.provider)
}
func (e noCredentialError) Is(target error) bool { return target == ErrNoCredential }

// Credential returns provider's decrypted key, for tools to use. It never
// logs or publishes the key.
func (s *Server) Credential(ctx context.Context, provider string) (string, error) {
	if s.cfg.Secrets == nil {
		return "", errors.New("key storage is not enabled")
	}
	sealed, _, err := s.cfg.Store.GetCredential(ctx, provider)
	if errors.Is(err, store.ErrNotFound) {
		return "", noCredentialError{provider}
	}
	if err != nil {
		return "", err
	}
	plain, err := s.cfg.Secrets.Open(sealed)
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

func (s *Server) listCredentials(w http.ResponseWriter, r *http.Request) {
	if !s.needSecrets(w) {
		return
	}
	list, err := s.cfg.Store.ListCredentials(r.Context())
	if err != nil {
		log.Printf("openace: list keys: %v", err)
		writeError(w, http.StatusInternalServerError, "could not read the keys")
		return
	}
	at := map[string]time.Time{}
	for _, c := range list {
		at[c.Provider] = c.UpdatedAt
	}
	type item struct {
		Provider  string     `json:"provider"`
		Set       bool       `json:"set"`
		UpdatedAt *time.Time `json:"updatedAt"`
	}
	out := []item{}
	for _, p := range credentialProviders {
		it := item{Provider: p}
		if t, ok := at[p]; ok {
			it.Set, it.UpdatedAt = true, &t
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
		writeError(w, http.StatusBadRequest, "key must not be empty")
		return
	}
	sealed, err := s.cfg.Secrets.Seal([]byte(v))
	if err == nil {
		err = s.cfg.Store.PutCredential(r.Context(), p, sealed)
	}
	if err != nil {
		log.Printf("openace: save key %s: %v", p, err)
		writeError(w, http.StatusInternalServerError, "could not save the key")
		return
	}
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
	if err := s.cfg.Store.DeleteCredential(r.Context(), p); err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete the key")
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
