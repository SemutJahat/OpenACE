package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"openace/internal/store"
)

const (
	errNoSocialAccount = "social account not found"
	errNoBrand         = "brand not found"
	errSocialYouTube   = "Connect YouTube channels with Connect channel"
	errSocialPlatform  = "platform must be instagram, facebook or tiktok"
	errSocialName      = "name is required"
	errSocialHandle    = "handle must be at most 200 characters"
	errSocialURL       = "url must start with http:// or https://"
	socialHandleMax    = 200
	socialURLMax       = 2000
	ytDefaultName      = "YouTube channel"
)

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/social-accounts", s.listSocialAccounts)
		mux.HandleFunc("POST /api/social-accounts", s.createSocialAccount)
		mux.HandleFunc("PUT /api/social-accounts/{id}", s.putSocialAccount)
		mux.HandleFunc("DELETE /api/social-accounts/{id}", s.deleteSocialAccount)
	})
}

// socialAccountJSON is a social account as the UI sees it (also the "social"
// event, as a list). It never carries a token. Connected applies to YouTube
// only: a token is stored for the channel.
type socialAccountJSON struct {
	ID          string `json:"id"`
	Platform    string `json:"platform"`
	Name        string `json:"name"`
	Handle      string `json:"handle"`
	URL         string `json:"url"`
	PersonaID   string `json:"personaId"`
	PersonaName string `json:"personaName"`
	ExternalID  string `json:"externalId"`
	Connected   bool   `json:"connected"`
}

// ytTokenKey is the credential provider holding account id's sealed
// ytTokenJSON.
func ytTokenKey(id string) string { return ytTokenProvider + ":" + id }

// socialOut turns a into its JSON; names maps persona ids to names.
func (s *Server) socialOut(ctx context.Context, a store.SocialAccount, names map[string]string) (socialAccountJSON, error) {
	out := socialAccountJSON{ID: a.ID, Platform: a.Platform, Name: a.Name, Handle: a.Handle, URL: a.URL,
		PersonaID: a.PersonaID, PersonaName: names[a.PersonaID], ExternalID: a.ExternalID}
	if a.Platform == "youtube" {
		_, _, err := s.cfg.Store.GetCredential(ctx, ytTokenKey(a.ID))
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return out, err
		}
		out.Connected = err == nil
	}
	return out, nil
}

// personaNames maps every persona id to its name.
func (s *Server) personaNames(ctx context.Context) (map[string]string, error) {
	list, err := s.cfg.Store.ListPersonas(ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(list))
	for _, p := range list {
		names[p.ID] = p.Name
	}
	return names, nil
}

// socialAccounts lists every account, in the store's order.
func (s *Server) socialAccounts(ctx context.Context) ([]socialAccountJSON, error) {
	list, err := s.cfg.Store.ListSocialAccounts(ctx)
	if err != nil {
		return nil, err
	}
	names, err := s.personaNames(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]socialAccountJSON, 0, len(list))
	for _, a := range list {
		j, err := s.socialOut(ctx, a, names)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, nil
}

// socialAccountsOf lists the accounts linked to persona id.
func (s *Server) socialAccountsOf(ctx context.Context, id string) ([]socialAccountJSON, error) {
	all, err := s.socialAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := []socialAccountJSON{}
	for _, a := range all {
		if a.PersonaID == id {
			out = append(out, a)
		}
	}
	return out, nil
}

// socialAccountOut is one account's JSON.
func (s *Server) socialAccountOut(ctx context.Context, a store.SocialAccount) (socialAccountJSON, error) {
	names, err := s.personaNames(ctx)
	if err != nil {
		return socialAccountJSON{}, err
	}
	return s.socialOut(ctx, a, names)
}

// publishSocial sends the account list as a "social" event.
func (s *Server) publishSocial(ctx context.Context) {
	list, err := s.socialAccounts(ctx)
	if err != nil {
		log.Printf("openace: list social accounts: %v", err)
		return
	}
	s.events.publish("social", list)
}

func (s *Server) listSocialAccounts(w http.ResponseWriter, r *http.Request) {
	list, err := s.socialAccounts(r.Context())
	if err != nil {
		log.Printf("openace: list social accounts: %v", err)
		writeError(w, http.StatusInternalServerError, "could not list the social accounts")
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// socialFields is the editable part of an account.
type socialFields struct {
	Name      string `json:"name"`
	Handle    string `json:"handle"`
	URL       string `json:"url"`
	PersonaID string `json:"personaId"`
}

// clean trims the fields and checks them; the name only when needName. It
// writes a 400 (or a 500) and returns false when they do not pass.
func (s *Server) cleanSocialFields(w http.ResponseWriter, r *http.Request, f *socialFields, needName bool) bool {
	f.Name, f.Handle, f.URL, f.PersonaID = strings.TrimSpace(f.Name), strings.TrimSpace(f.Handle), strings.TrimSpace(f.URL), strings.TrimSpace(f.PersonaID)
	if n := utf8.RuneCountInString(f.Name); needName && (n < 1 || n > masterNameMax) {
		writeError(w, http.StatusBadRequest, errSocialName)
		return false
	}
	if utf8.RuneCountInString(f.Handle) > socialHandleMax {
		writeError(w, http.StatusBadRequest, errSocialHandle)
		return false
	}
	if f.URL != "" {
		// The UI renders it as a link: only a web address, never javascript:.
		u, err := url.Parse(f.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(f.URL) > socialURLMax {
			writeError(w, http.StatusBadRequest, errSocialURL)
			return false
		}
	}
	if f.PersonaID != "" {
		if _, err := s.cfg.Store.GetPersona(r.Context(), f.PersonaID); errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, errNoBrand)
			return false
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return false
		}
	}
	return true
}

// createSocialAccount adds an Instagram, Facebook or TikTok account; a
// YouTube channel comes only from its OAuth connect.
func (s *Server) createSocialAccount(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform string `json:"platform"`
		socialFields
	}
	if !readJSON(w, r, &body) {
		return
	}
	switch body.Platform {
	case "youtube":
		writeError(w, http.StatusBadRequest, errSocialYouTube)
		return
	case "instagram", "facebook", "tiktok":
	default:
		writeError(w, http.StatusBadRequest, errSocialPlatform)
		return
	}
	f := body.socialFields
	if !s.cleanSocialFields(w, r, &f, true) {
		return
	}
	ctx := r.Context()
	a, err := s.cfg.Store.CreateSocialAccount(ctx, store.SocialAccount{Platform: body.Platform, Name: f.Name, Handle: f.Handle, URL: f.URL, PersonaID: f.PersonaID})
	if err != nil {
		log.Printf("openace: create social account: %v", err)
		writeError(w, http.StatusInternalServerError, "could not save the social account")
		return
	}
	out, err := s.socialAccountOut(ctx, a)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.publishSocial(ctx)
	writeJSON(w, http.StatusCreated, out)
}

// putSocialAccount sets the name, handle, link and brand. A YouTube
// channel's name follows the channel, so the body's is ignored.
func (s *Server) putSocialAccount(w http.ResponseWriter, r *http.Request) {
	var f socialFields
	if !readJSON(w, r, &f) {
		return
	}
	ctx := r.Context()
	a, err := s.cfg.Store.GetSocialAccount(ctx, r.PathValue("id"))
	if err != nil {
		writeMasterError(w, err, errNoSocialAccount)
		return
	}
	yt := a.Platform == "youtube"
	if !s.cleanSocialFields(w, r, &f, !yt) {
		return
	}
	if !yt {
		a.Name = f.Name
	}
	a.Handle, a.URL, a.PersonaID = f.Handle, f.URL, f.PersonaID
	if a, err = s.cfg.Store.UpdateSocialAccount(ctx, a); err != nil {
		writeMasterError(w, err, errNoSocialAccount)
		return
	}
	out, err := s.socialAccountOut(ctx, a)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.publishSocial(ctx)
	writeJSON(w, http.StatusOK, out)
}

// deleteSocialAccount removes an account. A YouTube channel's token is
// revoked at Google first, best effort (Google answers 400 for one already
// revoked), and always forgotten here.
func (s *Server) deleteSocialAccount(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	a, err := s.cfg.Store.GetSocialAccount(ctx, id)
	if err != nil {
		writeMasterError(w, err, errNoSocialAccount)
		return
	}
	if a.Platform == "youtube" {
		s.revokeYTToken(ctx, id)
		s.ytMu.Lock()
		err = s.cfg.Store.DeleteCredential(ctx, ytTokenKey(id))
		if err == nil {
			err = s.cfg.Store.DeleteSocialAccount(ctx, id)
		}
		s.ytMu.Unlock()
	} else {
		err = s.cfg.Store.DeleteSocialAccount(ctx, id)
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		log.Printf("openace: delete social account: %v", err)
		writeError(w, http.StatusInternalServerError, "could not delete the social account")
		return
	}
	s.publishSocial(ctx)
	w.WriteHeader(http.StatusNoContent)
}

// revokeYTToken revokes account id's refresh token at Google, if one is
// stored and YouTube and the key store are configured. Errors are logged
// (scrubbed) and ignored.
func (s *Server) revokeYTToken(ctx context.Context, id string) {
	if s.cfg.YouTube == nil || s.cfg.Secrets == nil {
		return
	}
	var tok ytTokenJSON
	ok, err := s.openSealed(ctx, ytTokenKey(id), &tok)
	if err != nil {
		log.Printf("openace: read YouTube token: %v", err)
	}
	if !ok || tok.RefreshToken == "" {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := s.cfg.YouTube.Revoke(rctx, tok.RefreshToken); err != nil {
		log.Printf("openace: revoke YouTube token (ignored): %s", scrub(err.Error(), tok.RefreshToken))
	}
}

// migrateLegacyYouTube turns the single YouTube connection of older
// versions (credential youtube-token and settings youtube.channel and
// youtube.channelId) into a YouTube social account with its token under
// the per-account key, then removes the legacy keys. An account already
// recorded for the channel is kept (given the token when it has none). It
// is idempotent: without a legacy token it does nothing.
func (s *Server) migrateLegacyYouTube(ctx context.Context) error {
	st := s.cfg.Store
	s.ytMu.Lock()
	defer s.ytMu.Unlock()
	// The sealed value is the same ytTokenJSON under either key: it is
	// copied as is, so the key store is not needed.
	sealed, _, err := st.GetCredential(ctx, ytTokenProvider)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	title, err := st.GetSetting(ctx, ytChannelKey)
	if err != nil {
		return err
	}
	channelID, err := st.GetSetting(ctx, ytChannelIDKey)
	if err != nil {
		return err
	}
	a, err := st.FindSocialAccountByExternal(ctx, "youtube", channelID)
	if errors.Is(err, store.ErrNotFound) {
		name := strings.TrimSpace(title)
		if name == "" {
			name = ytDefaultName
		}
		a, err = st.CreateSocialAccount(ctx, store.SocialAccount{Platform: "youtube", Name: name, ExternalID: channelID})
	}
	if err != nil {
		return err
	}
	if _, _, err := st.GetCredential(ctx, ytTokenKey(a.ID)); errors.Is(err, store.ErrNotFound) {
		if err := st.PutCredential(ctx, ytTokenKey(a.ID), sealed); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if err := st.DeleteCredential(ctx, ytTokenProvider); err != nil {
		return err
	}
	// There is no setting delete: an empty value is "not set".
	if err := st.PutSetting(ctx, ytChannelKey, ""); err != nil {
		return err
	}
	return st.PutSetting(ctx, ytChannelIDKey, "")
}
