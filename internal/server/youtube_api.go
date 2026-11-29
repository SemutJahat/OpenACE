package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"openace/internal/export"
	"openace/internal/store"
	"openace/internal/tools/youtube"
)

// The YouTube credentials are kept out of credentialProviders: they never
// show in the ordinary key list, and only these routes read them. Each
// channel's token is under ytTokenKey(account id); ytTokenProvider alone,
// ytChannelKey and ytChannelIDKey are the single connection of older
// versions, read only by migrateLegacyYouTube.
const (
	ytClientProvider = "youtube-client"
	ytTokenProvider  = "youtube-token"
	ytChannelKey     = "youtube.channel"
	ytChannelIDKey   = "youtube.channelId"
	ytPlatform       = "youtube-shorts"

	errYTDisabled      = "YouTube is not enabled"
	errYTNoClient      = "set the YouTube OAuth client first"
	errYTNotConnected  = "YouTube is not connected on the Social accounts page"
	errYTReconnect     = "Reconnect this channel on the Social accounts page"
	errYTUnknownAcct   = "unknown channel"
	errYTRevoked       = "The YouTube connection expired or was revoked; reconnect it on the Social accounts page"
	errYTBadState      = "unknown or expired state"
	errYTInterrupted   = "the server stopped during the upload"
	errYTNoUploadScope = "YouTube upload permission was not granted. Reconnect and check the permission to manage YouTube videos."
	ytClientSuffix     = ".apps.googleusercontent.com"
	ytCategory         = "22"     // People & Blogs
	maxPackageText     = 64 << 10 // each packaged text file read for an upload
)

// uploadEventEvery is the least time between two progress youtubeUpload
// events of one upload.
var uploadEventEvery = 500 * time.Millisecond

// OAuth states live in memory: single use, oauthStateTTL long, at most
// maxOAuthStates at once (the oldest goes first).
const (
	oauthStateTTL  = 10 * time.Minute
	maxOAuthStates = 8
)

type oauthState struct {
	verifier, redirect, clientID string
	accountID                    string // the account to reconnect; "" for a new channel
	at                           time.Time
	seq                          uint64 // insertion order, set by put
}

// oauthStates holds the OAuth flows started by connect; the zero value is
// ready.
type oauthStates struct {
	mu   sync.Mutex
	m    map[string]oauthState
	next uint64
}

func (o *oauthStates) put(key string, st oauthState) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.m == nil {
		o.m = map[string]oauthState{}
	}
	for k, v := range o.m {
		if st.at.Sub(v.at) > oauthStateTTL {
			delete(o.m, k)
		}
	}
	// Evict by insertion order, not by at: on Windows the clock is coarse, so
	// states made in quick succession can share one timestamp.
	for len(o.m) >= maxOAuthStates {
		oldest := ""
		for k, v := range o.m {
			if oldest == "" || v.seq < o.m[oldest].seq {
				oldest = k
			}
		}
		delete(o.m, oldest)
	}
	o.next++
	st.seq = o.next
	o.m[key] = st
}

// take removes key's state and returns it when it was there and fresh.
func (o *oauthStates) take(key string) (oauthState, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	st, ok := o.m[key]
	delete(o.m, key)
	if !ok || key == "" || time.Since(st.at) > oauthStateTTL {
		return oauthState{}, false
	}
	return st, true
}

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/youtube", s.getYouTube)
		mux.HandleFunc("PUT /api/youtube/client", s.putYouTubeClient)
		mux.HandleFunc("DELETE /api/youtube/client", s.deleteYouTubeClient)
		mux.HandleFunc("POST /api/social-accounts/youtube/connect", s.connectYouTube)
		mux.HandleFunc("GET /api/youtube/callback", s.youtubeCallback)
		mux.HandleFunc("POST /api/productions/{id}/youtube", s.uploadYouTube)
	})
}

// ytClientJSON and ytTokenJSON are the sealed credential values.
type ytClientJSON struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

type ytTokenJSON struct {
	RefreshToken string `json:"refreshToken"`
	Scope        string `json:"scope"`
}

// youtubeStatusJSON is GET /api/youtube and the "youtube" event: the OAuth
// client only (the channels are social accounts). The client secret and the
// tokens are never part of it.
type youtubeStatusJSON struct {
	ClientSet bool   `json:"clientSet"`
	ClientID  string `json:"clientId"`
}

// ytUploadJSON is a YouTube upload as the UI sees it (also the youtubeUpload
// event).
type ytUploadJSON struct {
	ID           string    `json:"id"`
	ProductionID string    `json:"productionId"`
	Privacy      string    `json:"privacy"`
	Status       string    `json:"status"`
	VideoID      string    `json:"videoId"`
	Error        string    `json:"error"`
	BytesSent    int64     `json:"bytesSent"`
	BytesTotal   int64     `json:"bytesTotal"`
	AccountID    string    `json:"accountId"` // the channel's social account; "" before several channels
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

func toYTUploadJSON(u store.YouTubeUpload) ytUploadJSON {
	return ytUploadJSON{ID: u.ID, ProductionID: u.ProductionID, Privacy: u.Privacy, Status: u.Status,
		VideoID: u.VideoID, Error: u.Error, BytesSent: u.BytesSent, BytesTotal: u.BytesTotal,
		AccountID: u.AccountID, CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt}
}

// needYouTube writes a 503 unless the YouTube client and the key store are
// configured.
func (s *Server) needYouTube(w http.ResponseWriter) bool {
	if s.cfg.YouTube == nil {
		writeError(w, http.StatusServiceUnavailable, errYTDisabled)
		return false
	}
	return s.needSecrets(w)
}

// scrub replaces every secret in msg, so an error string built from a
// provider's answer can be shown or logged.
func scrub(msg string, secrets ...string) string {
	for _, s := range secrets {
		if s != "" {
			msg = strings.ReplaceAll(msg, s, "[hidden]")
		}
	}
	return msg
}

// openSealed decodes provider's sealed JSON into v; false when none is
// stored.
func (s *Server) openSealed(ctx context.Context, provider string, v any) (bool, error) {
	sealed, _, err := s.cfg.Store.GetCredential(ctx, provider)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	plain, err := s.cfg.Secrets.Open(sealed)
	if err != nil {
		return false, fmt.Errorf("%s credentials could not be opened", provider)
	}
	if err := json.Unmarshal(plain, v); err != nil {
		return false, fmt.Errorf("%s credentials are corrupt", provider)
	}
	return true, nil
}

func (s *Server) putSealed(ctx context.Context, provider string, v any) error {
	plain, err := json.Marshal(v)
	if err != nil {
		return err
	}
	sealed, err := s.cfg.Secrets.Seal(plain)
	if err != nil {
		return err
	}
	return s.cfg.Store.PutCredential(ctx, provider, sealed)
}

// ytApp returns the owner's OAuth client; false when none is set.
func (s *Server) ytApp(ctx context.Context) (youtube.App, bool, error) {
	var c ytClientJSON
	ok, err := s.openSealed(ctx, ytClientProvider, &c)
	if !ok || err != nil {
		return youtube.App{}, false, err
	}
	return youtube.App{ClientID: c.ClientID, ClientSecret: c.ClientSecret}, true, nil
}

// ytConnection returns the client and account id's refresh token; false
// unless both are stored.
func (s *Server) ytConnection(ctx context.Context, id string) (youtube.App, string, bool, error) {
	app, ok, err := s.ytApp(ctx)
	if !ok || err != nil {
		return app, "", false, err
	}
	var tok ytTokenJSON
	ok, err = s.openSealed(ctx, ytTokenKey(id), &tok)
	if !ok || err != nil || tok.RefreshToken == "" {
		return app, "", false, err
	}
	return app, tok.RefreshToken, true, nil
}

// clearYTTokens forgets every channel's token (the accounts stay, needing a
// reconnect), and a legacy one too.
func (s *Server) clearYTTokens(ctx context.Context) error {
	s.ytMu.Lock()
	defer s.ytMu.Unlock()
	list, err := s.cfg.Store.ListSocialAccounts(ctx)
	if err != nil {
		return err
	}
	for _, a := range list {
		if a.Platform != "youtube" {
			continue
		}
		if err := s.cfg.Store.DeleteCredential(ctx, ytTokenKey(a.ID)); err != nil {
			return err
		}
	}
	return s.cfg.Store.DeleteCredential(ctx, ytTokenProvider)
}

// clearYTTokenIf forgets account id's token when it is still refresh: a
// reconnect made meanwhile is kept.
func (s *Server) clearYTTokenIf(ctx context.Context, id, refresh string) {
	s.ytMu.Lock()
	defer s.ytMu.Unlock()
	var tok ytTokenJSON
	ok, err := s.openSealed(ctx, ytTokenKey(id), &tok)
	if err != nil || !ok || tok.RefreshToken != refresh {
		return
	}
	if err := s.cfg.Store.DeleteCredential(ctx, ytTokenKey(id)); err != nil {
		log.Printf("openace: delete YouTube token: %v", err)
	}
}

func (s *Server) youtubeStatus(ctx context.Context) (youtubeStatusJSON, error) {
	app, clientSet, err := s.ytApp(ctx)
	if err != nil {
		return youtubeStatusJSON{}, err
	}
	return youtubeStatusJSON{ClientSet: clientSet, ClientID: app.ClientID}, nil
}

// publishYouTubeStatus sends the current status as a "youtube" event and
// the account list as a "social" event.
func (s *Server) publishYouTubeStatus(ctx context.Context) {
	st, err := s.youtubeStatus(ctx)
	if err != nil {
		log.Printf("openace: YouTube status: %v", err)
	} else {
		s.events.publish("youtube", st)
	}
	s.publishSocial(ctx)
}

func (s *Server) getYouTube(w http.ResponseWriter, r *http.Request) {
	if !s.needYouTube(w) {
		return
	}
	st, err := s.youtubeStatus(r.Context())
	if err != nil {
		log.Printf("openace: YouTube status: %v", err)
		writeError(w, http.StatusInternalServerError, "could not read the YouTube status")
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// putYouTubeClient stores the owner's OAuth client (Desktop app). A new
// client invalidates the old tokens, so every channel's is dropped.
func (s *Server) putYouTubeClient(w http.ResponseWriter, r *http.Request) {
	if !s.needYouTube(w) {
		return
	}
	var body ytClientJSON
	if !readJSON(w, r, &body) {
		return
	}
	switch {
	case body.ClientID == "" || body.ClientSecret == "":
		writeError(w, http.StatusBadRequest, "clientId and clientSecret are required")
		return
	case strings.TrimSpace(body.ClientID) != body.ClientID || strings.TrimSpace(body.ClientSecret) != body.ClientSecret:
		writeError(w, http.StatusBadRequest, "clientId and clientSecret must not start or end with a space")
		return
	case !strings.HasSuffix(body.ClientID, ytClientSuffix) || body.ClientID == ytClientSuffix:
		writeError(w, http.StatusBadRequest, "clientId must end with "+ytClientSuffix)
		return
	}
	ctx := r.Context()
	err := s.putSealed(ctx, ytClientProvider, body)
	if err == nil {
		err = s.clearYTTokens(ctx)
	}
	if err != nil {
		log.Printf("openace: save YouTube OAuth client: %v", err)
		writeError(w, http.StatusInternalServerError, "could not save the YouTube OAuth client")
		return
	}
	s.publishYouTubeStatus(ctx)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteYouTubeClient(w http.ResponseWriter, r *http.Request) {
	if !s.needYouTube(w) {
		return
	}
	ctx := r.Context()
	err := s.cfg.Store.DeleteCredential(ctx, ytClientProvider)
	if err == nil {
		err = s.clearYTTokens(ctx)
	}
	if err != nil {
		log.Printf("openace: delete YouTube OAuth client: %v", err)
		writeError(w, http.StatusInternalServerError, "could not delete the YouTube OAuth client")
		return
	}
	s.publishYouTubeStatus(ctx)
	w.WriteHeader(http.StatusNoContent)
}

// callbackURL is the loopback redirect for a connect request made to host
// (already checked to be loopback), with localhost spelled 127.0.0.1.
func callbackURL(host string) string {
	h, port, err := net.SplitHostPort(host)
	if err != nil {
		h, port = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]"), ""
	}
	if strings.EqualFold(h, "localhost") {
		h = "127.0.0.1"
	}
	if port != "" {
		h = net.JoinHostPort(h, port)
	} else if strings.Contains(h, ":") {
		h = "[" + h + "]"
	}
	return "http://" + h + "/api/youtube/callback"
}

// connectYouTube starts the OAuth flow: a fresh state and PKCE verifier,
// kept here, and the consent URL for the owner's browser. With accountId it
// reconnects that YouTube account: the callback then accepts only its
// channel. Without, the callback adds the channel or updates the account
// already recorded for it.
func (s *Server) connectYouTube(w http.ResponseWriter, r *http.Request) {
	if !s.needYouTube(w) {
		return
	}
	var body struct {
		AccountID string `json:"accountId"`
	}
	if !readOptionalJSON(w, r, &body) {
		return
	}
	app, ok, err := s.ytApp(r.Context())
	if err != nil {
		log.Printf("openace: read YouTube OAuth client: %v", err)
		writeError(w, http.StatusInternalServerError, "could not read the YouTube OAuth client")
		return
	}
	if !ok {
		writeError(w, http.StatusConflict, errYTNoClient)
		return
	}
	if body.AccountID != "" {
		a, err := s.cfg.Store.GetSocialAccount(r.Context(), body.AccountID)
		if err == nil && a.Platform != "youtube" {
			err = store.ErrNotFound
		}
		if err != nil {
			writeMasterError(w, err, errNoSocialAccount)
			return
		}
	}
	verifier, challenge, err := youtube.NewPKCE()
	var state string
	if err == nil {
		state, err = youtube.NewState()
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create the OAuth state")
		return
	}
	redirect := callbackURL(r.Host)
	s.oauth.put(state, oauthState{verifier: verifier, redirect: redirect, clientID: app.ClientID, accountID: body.AccountID, at: time.Now()})
	writeJSON(w, http.StatusOK, map[string]string{"authUrl": s.cfg.YouTube.AuthURL(app, redirect, state, challenge)})
}

// callbackPage answers the OAuth redirect with a short page; msg is escaped.
func callbackPage(w http.ResponseWriter, code int, msg string) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.WriteHeader(code)
	fmt.Fprintf(w, `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>OpenACE · YouTube</title></head>
<body style="font-family:system-ui,sans-serif;max-width:36rem;margin:4rem auto;padding:0 1rem">
<p>%s</p>
</body></html>
`, html.EscapeString(msg))
}

// youtubeCallback finishes the OAuth flow. It is a GET from Google's
// redirect, so cross-origin protection does not cover it: the single-use
// state is what ties it to a connect made here. A failure never touches the
// stored token.
func (s *Server) youtubeCallback(w http.ResponseWriter, r *http.Request) {
	if !s.needYouTube(w) {
		return
	}
	ctx := r.Context()
	q := r.URL.Query()
	st, fresh := s.oauth.take(q.Get("state")) // spent whatever happens next
	if e := q.Get("error"); e != "" {
		callbackPage(w, http.StatusBadRequest, "Google refused: "+e)
		return
	}
	if !fresh {
		callbackPage(w, http.StatusBadRequest, errYTBadState)
		return
	}
	code := q.Get("code")
	if code == "" {
		callbackPage(w, http.StatusBadRequest, "Google did not send an authorization code")
		return
	}
	fail := func(msg string, secrets ...string) {
		msg = scrub(msg, append(secrets, code, st.verifier)...)
		log.Printf("openace: connect YouTube: %s", msg)
		callbackPage(w, http.StatusBadRequest, msg)
	}
	app, ok, err := s.ytApp(ctx)
	if err != nil || !ok || app.ClientID != st.clientID {
		fail("The YouTube OAuth client changed or was deleted; click Connect again on the Social accounts page")
		return
	}
	yt := s.cfg.YouTube
	refresh, access, scope, err := yt.Exchange(ctx, app, code, st.verifier, st.redirect)
	if errors.Is(err, youtube.ErrRevoked) {
		fail("Google rejected the authorization code (expired or already used); click Connect again on the Social accounts page")
		return
	}
	if err != nil {
		fail("could not exchange the authorization code: "+err.Error(), app.ClientSecret)
		return
	}
	if !slices.Contains(strings.Fields(scope), youtube.UploadScope) {
		// Granular consent let the owner untick the upload permission:
		// keep nothing and hand the token back.
		if refresh != "" {
			rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			if err := yt.Revoke(rctx, refresh); err != nil {
				log.Printf("openace: revoke YouTube token (ignored): %s", scrub(err.Error(), refresh, access, app.ClientSecret))
			}
			cancel()
		}
		fail(errYTNoUploadScope)
		return
	}
	id, title, err := yt.Channel(ctx, access)
	if err != nil {
		fail("could not read the YouTube channel: "+err.Error(), app.ClientSecret, refresh, access)
		return
	}
	msg, err := s.saveYTChannel(ctx, st, id, title, ytTokenJSON{RefreshToken: refresh, Scope: scope})
	if err != nil {
		log.Printf("openace: save YouTube connection: %s", scrub(err.Error(), refresh, access, app.ClientSecret))
		callbackPage(w, http.StatusInternalServerError, "could not save the YouTube connection")
		return
	}
	if msg != "" {
		fail(msg, app.ClientSecret, refresh, access)
		return
	}
	s.publishYouTubeStatus(ctx)
	callbackPage(w, http.StatusOK, "YouTube connected to channel "+title+". You can close this tab.")
}

// saveYTChannel records the channel id (titled title) that st's flow
// connected, with its token: the account st reconnects, which must be that
// channel's, or else the account recorded for the channel, or a new one. A
// refusal comes back as msg, with nothing stored. Under ytMu, so callbacks
// arriving together for one new channel make one account, and a client
// replaced meanwhile is seen.
func (s *Server) saveYTChannel(ctx context.Context, st oauthState, id, title string, tok ytTokenJSON) (msg string, err error) {
	s.ytMu.Lock()
	defer s.ytMu.Unlock()
	if app, ok, err := s.ytApp(ctx); err != nil || !ok || app.ClientID != st.clientID {
		return "The YouTube OAuth client changed or was deleted; click Connect again on the Social accounts page", err
	}
	db := s.cfg.Store
	var a store.SocialAccount
	if st.accountID != "" {
		a, err = db.GetSocialAccount(ctx, st.accountID)
		if errors.Is(err, store.ErrNotFound) {
			return "That channel was removed from the Social accounts page; click Connect channel again", nil
		}
		if err != nil {
			return "", err
		}
		if a.ExternalID != id {
			return "That is a different channel; pick the channel " + a.Name, nil
		}
	} else {
		a, err = db.FindSocialAccountByExternal(ctx, "youtube", id)
		if errors.Is(err, store.ErrNotFound) {
			name := strings.TrimSpace(title)
			if name == "" {
				name = ytDefaultName
			}
			a, err = db.CreateSocialAccount(ctx, store.SocialAccount{Platform: "youtube", Name: name, ExternalID: id})
			if err != nil {
				return "", err
			}
			return "", s.putSealed(ctx, ytTokenKey(a.ID), tok)
		}
		if err != nil {
			return "", err
		}
	}
	if t := strings.TrimSpace(title); t != "" && t != a.Name {
		a.Name = t
		if a, err = db.UpdateSocialAccount(ctx, a); err != nil {
			return "", err
		}
	}
	return "", s.putSealed(ctx, ytTokenKey(a.ID), tok)
}

// ytPackage checks the production's youtube-shorts package: files.json,
// video.mp4, title.txt, description.txt and tags.txt present as regular files
// (no symlinks) in a real export/youtube-shorts folder. It returns the video's
// path and size and the metadata read from the packaged text files, the same
// the export panel shows. post.json is not read: a Publisher may have
// rewritten it after the last successful pack. The loaded values are checked
// against the export limits again, since the package may be hand-edited.
//
// A missing package is errNoYTPackage, a missing text file wraps
// errIncompleteYTPackage, and invalid metadata wraps errBadYTPackage.
func ytPackage(dir string) (video string, size int64, post export.Post, err error) {
	if dir == "" {
		return "", 0, post, errNoYTPackage
	}
	pkg, files, err := openPackage(dir, ytPlatform)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = errNoYTPackage
		}
		return "", 0, post, err
	}
	defer pkg.Close()
	have := map[string]bool{}
	for _, f := range files {
		have[f.name] = true
	}
	for _, need := range []string{"files.json", "video.mp4"} {
		if !have[need] {
			return "", 0, post, errNoYTPackage
		}
	}
	text := map[string]string{}
	for _, name := range []string{"title.txt", "description.txt", "tags.txt"} {
		if !have[name] {
			return "", 0, post, fmt.Errorf("%w: %s", errIncompleteYTPackage, name)
		}
		if text[name], err = readPackageText(pkg, name); err != nil {
			return "", 0, post, err
		}
	}
	post = export.Post{Title: text["title.txt"], Description: text["description.txt"]}
	for _, t := range strings.Split(text["tags.txt"], ", ") {
		if t != "" {
			post.Tags = append(post.Tags, t)
		}
	}
	if err := export.Validate(ytPlatform, post); err != nil {
		msg := strings.TrimPrefix(err.Error(), export.ErrInvalidPost.Error()+": ")
		return "", 0, post, fmt.Errorf("%w: %s", errBadYTPackage, msg)
	}
	video, err = store.SafeJoin(dir, path.Join("export", ytPlatform, "video.mp4"))
	if err != nil {
		return "", 0, post, errNoYTPackage
	}
	fi, err := os.Lstat(video)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
		return "", 0, post, errNoYTPackage
	}
	return video, fi.Size(), post, nil
}

// readPackageText reads the package's text file name: a regular file of at
// most maxPackageText bytes of UTF-8.
func readPackageText(pkg *os.Root, name string) (string, error) {
	f, _, err := openRegular(pkg, name)
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%w: %s", errIncompleteYTPackage, name)
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPackageText+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxPackageText {
		return "", fmt.Errorf("%w: %s is larger than 64 KiB", errBadYTPackage, name)
	}
	if !utf8.Valid(data) {
		return "", fmt.Errorf("%w: %s is not UTF-8", errBadYTPackage, name)
	}
	return string(data), nil
}

var (
	errIncompleteYTPackage = errors.New("the youtube-shorts package is incomplete")
	errBadYTPackage        = errors.New("the youtube-shorts package is invalid")
)

var errNoYTPackage = errors.New("the youtube-shorts package does not exist yet")

// The refusals of pickYouTubeAccount. errYTAccountUnusable is wrapped in a
// ytPickError that says why.
var (
	errYTAccountUnusable = errors.New("this YouTube channel cannot be used")
	errYTChooseChannel   = errors.New("Choose a YouTube channel for this upload")
	errYTNoneConnected   = errors.New(errYTNotConnected)
)

type ytPickError struct{ msg string }

func (e ytPickError) Error() string { return e.msg }
func (e ytPickError) Unwrap() error { return errYTAccountUnusable }

// pickYouTubeAccount picks the channel of an upload of a production of
// persona personaID. A requested account must be a connected YouTube one.
// With none requested it is the persona's single connected YouTube account;
// "needs reconnect" ones do not count, and a production without a persona
// has none. Otherwise the owner must choose (errYTChooseChannel), unless no
// YouTube channel is connected at all (errYTNoneConnected).
func pickYouTubeAccount(accts []socialAccountJSON, personaID, requested string) (string, error) {
	if requested != "" {
		for _, a := range accts {
			if a.ID != requested {
				continue
			}
			if a.Platform != "youtube" {
				break
			}
			if !a.Connected {
				return "", ytPickError{errYTReconnect}
			}
			return a.ID, nil
		}
		return "", ytPickError{errYTUnknownAcct}
	}
	pick, connected, mine := "", 0, 0
	for _, a := range accts {
		if a.Platform != "youtube" || !a.Connected {
			continue
		}
		connected++
		if personaID != "" && a.PersonaID == personaID {
			pick = a.ID
			mine++
		}
	}
	switch {
	case connected == 0:
		return "", errYTNoneConnected
	case mine != 1:
		return "", errYTChooseChannel
	}
	return pick, nil
}

// uploadYouTube starts uploading the production's youtube-shorts package to
// a connected channel (accountId, or the one pickYouTubeAccount picks): 202
// with the queued upload. The upload runs in the background under the
// server's context; Close cancels and waits for it.
func (s *Server) uploadYouTube(w http.ResponseWriter, r *http.Request) {
	if !s.needYouTube(w) {
		return
	}
	var body struct {
		Privacy        string `json:"privacy"`
		MadeForKids    bool   `json:"madeForKids"`
		SyntheticMedia bool   `json:"syntheticMedia"`
		AccountID      string `json:"accountId"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Privacy != "private" && body.Privacy != "unlisted" {
		writeError(w, http.StatusBadRequest, "privacy must be private or unlisted")
		return
	}
	p, ok := s.productionForExport(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	accts, err := s.socialAccounts(ctx)
	if err != nil {
		log.Printf("openace: list social accounts: %v", err)
		writeError(w, http.StatusInternalServerError, "could not read the YouTube channels")
		return
	}
	acct, err := pickYouTubeAccount(accts, p.PersonaID, body.AccountID)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	app, refresh, connected, err := s.ytConnection(ctx, acct)
	if err != nil {
		log.Printf("openace: read YouTube connection: %v", err)
		writeError(w, http.StatusInternalServerError, "could not read the YouTube connection")
		return
	}
	if !connected {
		writeError(w, http.StatusConflict, errYTNotConnected)
		return
	}
	video, size, post, err := ytPackage(p.Dir)
	switch {
	case errors.Is(err, errNoYTPackage), errors.Is(err, errIncompleteYTPackage):
		writeError(w, http.StatusConflict, err.Error())
		return
	case errors.Is(err, errBadYTPackage):
		writeError(w, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		log.Printf("openace: read youtube-shorts package: %v", err)
		writeError(w, http.StatusInternalServerError, "could not read the youtube-shorts package")
		return
	}
	v := youtube.Video{Title: post.Title, Description: post.Description, Tags: post.Tags, CategoryID: ytCategory,
		Language: p.Language, Privacy: body.Privacy, MadeForKids: body.MadeForKids, Synthetic: body.SyntheticMedia}

	s.setupMu.Lock()
	started := s.beginProcLocked()
	s.setupMu.Unlock()
	if !started {
		writeError(w, http.StatusServiceUnavailable, errClosing)
		return
	}
	u, err := s.cfg.Store.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: p.ID, Privacy: body.Privacy, BytesTotal: size, AccountID: acct})
	if err != nil {
		s.procs.Done()
		if errors.Is(err, store.ErrUploadActive) {
			writeError(w, http.StatusConflict, store.ErrUploadActive.Error())
			return
		}
		log.Printf("openace: record YouTube upload: %v", err)
		writeError(w, http.StatusInternalServerError, "could not record the YouTube upload")
		return
	}
	s.events.publish("youtubeUpload", toYTUploadJSON(u))
	go s.runUpload(u, app, refresh, p.Dir, video, v)
	writeJSON(w, http.StatusAccepted, toYTUploadJSON(u))
}

// storeCtx bounds a store write of the upload runner. It is not under s.ctx:
// the final state must be written even when Close cancelled the upload.
func storeCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 5*time.Second)
}

// runUpload uploads video to u's channel (refresh is its token) and records
// the progress and the outcome. Call with a proc registered; it ends it.
func (s *Server) runUpload(u store.YouTubeUpload, app youtube.App, refresh, dir, video string, v youtube.Video) {
	defer s.procs.Done()
	id := u.ID
	update := func(fn func(*store.YouTubeUpload)) {
		ctx, cancel := storeCtx()
		defer cancel()
		nu, err := s.cfg.Store.UpdateYouTubeUpload(ctx, id, fn)
		if err != nil {
			log.Printf("openace: save YouTube upload %s: %v", id, err)
			return
		}
		u = nu
		s.events.publish("youtubeUpload", toYTUploadJSON(u))
	}
	update(func(x *store.YouTubeUpload) { x.Status = "uploading" })

	var accessTokens []string // to scrub from error strings
	access := func(ctx context.Context) (string, error) {
		t, err := s.cfg.YouTube.Access(ctx, app, refresh)
		if err == nil {
			accessTokens = append(accessTokens, t)
		}
		return t, err
	}
	lastPub := time.Now()
	var sent int64
	progress := func(n, total int64) {
		sent = n
		if time.Since(lastPub) < uploadEventEvery {
			return
		}
		lastPub = time.Now()
		update(func(x *store.YouTubeUpload) { x.BytesSent, x.BytesTotal = n, total })
	}

	// The retry pauses (up to 16 s) must not hold Close up: without a Sleep
	// of its own, the client sleeps until the server closes.
	yt := *s.cfg.YouTube
	if yt.Sleep == nil {
		yt.Sleep = func(d time.Duration) {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-t.C:
			case <-s.ctx.Done():
			}
		}
	}
	var videoID string
	err := recheckVideo(dir, video)
	if err == nil {
		videoID, err = yt.Upload(s.ctx, access, video, v, progress)
	}
	if err == nil {
		update(func(x *store.YouTubeUpload) {
			x.Status, x.VideoID, x.Error = "done", videoID, ""
			x.BytesSent = x.BytesTotal
		})
		return
	}
	var msg string
	switch {
	case errors.Is(err, youtube.ErrRevoked):
		msg = errYTRevoked
		ctx, cancel := storeCtx()
		s.clearYTTokenIf(ctx, u.AccountID, refresh)
		s.publishYouTubeStatus(ctx)
		cancel()
	case s.ctx.Err() != nil:
		msg = errYTInterrupted
	default:
		msg = scrub(err.Error(), append(accessTokens, refresh, app.ClientSecret)...)
	}
	log.Printf("openace: YouTube upload %s failed: %s", id, msg)
	update(func(x *store.YouTubeUpload) {
		x.Status, x.Error = "failed", msg
		if sent > x.BytesSent {
			x.BytesSent = sent
		}
	})
}

// recheckVideo makes sure, right before the upload opens it, that video is
// still the regular file inside the production's package folder.
func recheckVideo(dir, video string) error {
	again, err := store.SafeJoin(dir, path.Join("export", ytPlatform, "video.mp4"))
	if err != nil || again != video {
		return errNoYTPackage
	}
	pkg, _, err := openPackage(dir, ytPlatform)
	if err != nil {
		return errNoYTPackage
	}
	defer pkg.Close()
	fi, err := pkg.Lstat("video.mp4")
	if err != nil || !fi.Mode().IsRegular() {
		return errNoYTPackage
	}
	return nil
}
