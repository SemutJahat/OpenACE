package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"openace/internal/gdrive"
	"openace/internal/store"
)

// The Google Drive credentials are kept out of credentialProviders, like
// YouTube's: they never show in the ordinary key list, and only the Drive
// routes read them. The Drive settings are written only by these routes.
const (
	gdClientProvider = "gdrive-client"
	gdTokenProvider  = "gdrive-token"

	gdAccountKey    = "gdrive.account"
	gdFolderIDKey   = "gdrive.folderId"
	gdFolderNameKey = "gdrive.folderName"
	gdFolderURLKey  = "gdrive.folderUrl"
	gdAutoKey       = "gdrive.auto"
	gdAutoSkipKey   = "gdrive.autoSkip"

	errGDDisabled      = "Google Drive is not active"
	errGDNoClient      = "Set the Google Drive OAuth client first"
	errGDNotConnected  = "Connect Google Drive on the Google Drive page"
	errGDNoFolder      = "Create a Drive folder on the Google Drive page"
	errGDFolderGone    = "The Drive folder is gone or in the trash; create a folder on the Google Drive page"
	errGDRevoked       = "Google Drive connection expired or was revoked; reconnect on the Google Drive page"
	errGDNoScope       = "Google Drive permission was not granted. Connect again and allow access to files OpenACE creates."
	errGDBadState      = "Unknown or expired sign-in state; click Connect again on the Google Drive page"
	gdClientSuffix     = ".apps.googleusercontent.com"
	gdFolderURLPrefix  = "https://drive.google.com/drive/folders/"
	maxDriveFolderName = 200 // runes
)

// driveRuntime is the Drive state kept in memory: the OAuth flows started by
// connect and the archive runs in flight (by production ID). The zero value
// is ready.
type driveRuntime struct {
	mu     sync.Mutex
	oauth  oauthStates
	active map[string]*driveProgress
	// goneFolder is the chosen folder ID an automatic run found gone or
	// trashed: automatic uploads pause while gdrive.folderId still names it.
	goneFolder string
}

// driveProgress is the live byte count of one archive run, guarded by
// driveRuntime.mu.
type driveProgress struct {
	sent, total int64
}

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/gdrive", s.getDrive)
		mux.HandleFunc("PUT /api/gdrive/client", s.putDriveClient)
		mux.HandleFunc("DELETE /api/gdrive/client", s.deleteDriveClient)
		mux.HandleFunc("POST /api/gdrive/connect", s.connectDrive)
		mux.HandleFunc("GET /api/gdrive/callback", s.driveCallback)
		mux.HandleFunc("POST /api/gdrive/disconnect", s.disconnectDrive)
		mux.HandleFunc("PUT /api/gdrive/folder", s.putDriveFolder)
		mux.HandleFunc("PUT /api/gdrive/auto", s.putDriveAuto)
		mux.HandleFunc("GET /api/productions/{id}/gdrive", s.getDriveArchive)
		mux.HandleFunc("POST /api/productions/{id}/gdrive", s.postDriveArchive)
	})
}

// gdClientJSON and gdTokenJSON are the sealed credential values.
type gdClientJSON struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

type gdTokenJSON struct {
	RefreshToken string `json:"refreshToken"`
	Scope        string `json:"scope"`
}

// driveStatusJSON is GET /api/gdrive and the "gdrive" event. The client
// secret and the tokens are never part of it.
type driveStatusJSON struct {
	ClientSet  bool   `json:"clientSet"`
	ClientID   string `json:"clientId"`
	Connected  bool   `json:"connected"`
	Account    string `json:"account"`
	FolderID   string `json:"folderId"`
	FolderName string `json:"folderName"`
	FolderURL  string `json:"folderUrl"`
	Auto       bool   `json:"auto"`
}

// needDrive writes a 503 unless the Drive client and the key store are
// configured.
func (s *Server) needDrive(w http.ResponseWriter) bool {
	if s.cfg.Drive == nil {
		writeError(w, http.StatusServiceUnavailable, errGDDisabled)
		return false
	}
	return s.needSecrets(w)
}

// driveApp returns the owner's OAuth client; false when none is set.
func (s *Server) driveApp(ctx context.Context) (gdrive.App, bool, error) {
	var c gdClientJSON
	ok, err := s.openSealed(ctx, gdClientProvider, &c)
	if !ok || err != nil {
		return gdrive.App{}, false, err
	}
	return gdrive.App{ClientID: c.ClientID, ClientSecret: c.ClientSecret}, true, nil
}

// driveConnection returns the client and the refresh token. clientSet is
// false when no client is stored; connected is false unless both are.
func (s *Server) driveConnection(ctx context.Context) (app gdrive.App, refresh string, clientSet, connected bool, err error) {
	app, clientSet, err = s.driveApp(ctx)
	if !clientSet || err != nil {
		return app, "", clientSet, false, err
	}
	var tok gdTokenJSON
	ok, err := s.openSealed(ctx, gdTokenProvider, &tok)
	if !ok || err != nil || tok.RefreshToken == "" {
		return app, "", true, false, err
	}
	return app, tok.RefreshToken, true, true, nil
}

// clearDriveConnection forgets the token and the account. The folder
// settings stay. There is no setting delete: an empty value is "not set".
func (s *Server) clearDriveConnection(ctx context.Context) error {
	if err := s.cfg.Store.DeleteCredential(ctx, gdTokenProvider); err != nil {
		return err
	}
	return s.cfg.Store.PutSetting(ctx, gdAccountKey, "")
}

// clearDriveTokenIf forgets the connection when its refresh token is still
// refresh: a reconnect made meanwhile is kept.
func (s *Server) clearDriveTokenIf(ctx context.Context, refresh string) {
	var tok gdTokenJSON
	ok, err := s.openSealed(ctx, gdTokenProvider, &tok)
	if err != nil || !ok || tok.RefreshToken != refresh {
		return
	}
	if err := s.clearDriveConnection(ctx); err != nil {
		log.Printf("openace: clear the Google Drive connection: %v", err)
	}
}

func (s *Server) driveStatus(ctx context.Context) (driveStatusJSON, error) {
	var st driveStatusJSON
	app, clientSet, err := s.driveApp(ctx)
	if err != nil {
		return st, err
	}
	st.ClientSet, st.ClientID = clientSet, app.ClientID
	if clientSet {
		if _, _, err := s.cfg.Store.GetCredential(ctx, gdTokenProvider); err == nil {
			st.Connected = true
		} else if !errors.Is(err, store.ErrNotFound) {
			return st, err
		}
	}
	if st.Connected {
		if st.Account, err = s.cfg.Store.GetSetting(ctx, gdAccountKey); err != nil {
			return st, err
		}
	}
	for key, dst := range map[string]*string{gdFolderIDKey: &st.FolderID, gdFolderNameKey: &st.FolderName, gdFolderURLKey: &st.FolderURL} {
		if *dst, err = s.cfg.Store.GetSetting(ctx, key); err != nil {
			return st, err
		}
	}
	auto, err := s.cfg.Store.GetSetting(ctx, gdAutoKey)
	if err != nil {
		return st, err
	}
	st.Auto = auto == "1"
	return st, nil
}

// publishDriveStatus sends the current status as a "gdrive" event.
func (s *Server) publishDriveStatus(ctx context.Context) {
	st, err := s.driveStatus(ctx)
	if err != nil {
		log.Printf("openace: Google Drive status: %v", err)
		return
	}
	s.events.publish("gdrive", st)
}

// writeDriveStatus answers code with the current status.
func (s *Server) writeDriveStatus(w http.ResponseWriter, ctx context.Context, code int) {
	st, err := s.driveStatus(ctx)
	if err != nil {
		log.Printf("openace: Google Drive status: %v", err)
		writeError(w, http.StatusInternalServerError, "Could not read the Google Drive status")
		return
	}
	writeJSON(w, code, st)
}

func (s *Server) getDrive(w http.ResponseWriter, r *http.Request) {
	if !s.needDrive(w) {
		return
	}
	s.writeDriveStatus(w, r.Context(), http.StatusOK)
}

// putDriveClient stores the owner's OAuth client (Desktop app). A new
// client invalidates the old token, so the connection is dropped.
func (s *Server) putDriveClient(w http.ResponseWriter, r *http.Request) {
	if !s.needDrive(w) {
		return
	}
	var body gdClientJSON
	if !readJSON(w, r, &body) {
		return
	}
	switch {
	case body.ClientID == "" || body.ClientSecret == "":
		writeError(w, http.StatusBadRequest, "clientId and clientSecret are required")
		return
	case strings.TrimSpace(body.ClientID) != body.ClientID || strings.TrimSpace(body.ClientSecret) != body.ClientSecret:
		writeError(w, http.StatusBadRequest, "clientId and clientSecret must not start or end with spaces")
		return
	case !strings.HasSuffix(body.ClientID, gdClientSuffix) || body.ClientID == gdClientSuffix:
		writeError(w, http.StatusBadRequest, "clientId must end with "+gdClientSuffix)
		return
	}
	ctx := r.Context()
	err := s.putSealed(ctx, gdClientProvider, body)
	if err == nil {
		err = s.clearDriveConnection(ctx)
	}
	if err != nil {
		log.Printf("openace: save the Google Drive OAuth client: %v", err)
		writeError(w, http.StatusInternalServerError, "Could not save the Google Drive OAuth client")
		return
	}
	s.publishDriveStatus(ctx)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteDriveClient(w http.ResponseWriter, r *http.Request) {
	if !s.needDrive(w) {
		return
	}
	ctx := r.Context()
	err := s.cfg.Store.DeleteCredential(ctx, gdClientProvider)
	if err == nil {
		err = s.clearDriveConnection(ctx)
	}
	if err != nil {
		log.Printf("openace: delete the Google Drive OAuth client: %v", err)
		writeError(w, http.StatusInternalServerError, "Could not delete the Google Drive OAuth client")
		return
	}
	s.publishDriveStatus(ctx)
	w.WriteHeader(http.StatusNoContent)
}

// driveCallbackURL is the loopback redirect for a connect request made to
// host (already checked to be loopback), with localhost spelled 127.0.0.1.
func driveCallbackURL(host string) string {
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
	return "http://" + h + "/api/gdrive/callback"
}

// connectDrive starts the OAuth flow: a fresh state and PKCE verifier, kept
// here, and the consent URL for the owner's browser.
func (s *Server) connectDrive(w http.ResponseWriter, r *http.Request) {
	if !s.needDrive(w) {
		return
	}
	app, ok, err := s.driveApp(r.Context())
	if err != nil {
		log.Printf("openace: read the Google Drive OAuth client: %v", err)
		writeError(w, http.StatusInternalServerError, "Could not read the Google Drive OAuth client")
		return
	}
	if !ok {
		writeError(w, http.StatusConflict, errGDNoClient)
		return
	}
	verifier, challenge, err := gdrive.NewPKCE()
	var state string
	if err == nil {
		state, err = gdrive.NewState()
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not create the OAuth state")
		return
	}
	redirect := driveCallbackURL(r.Host)
	s.gdrive.oauth.put(state, oauthState{verifier: verifier, redirect: redirect, clientID: app.ClientID, at: time.Now()})
	writeJSON(w, http.StatusOK, map[string]string{"authUrl": s.cfg.Drive.AuthURL(app, redirect, state, challenge)})
}

// driveCallbackPage answers the OAuth redirect with a short page; msg is
// escaped.
func driveCallbackPage(w http.ResponseWriter, code int, msg string) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.WriteHeader(code)
	fmt.Fprintf(w, `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>OpenACE · Google Drive</title></head>
<body style="font-family:system-ui,sans-serif;max-width:36rem;margin:4rem auto;padding:0 1rem">
<p>%s</p>
</body></html>
`, html.EscapeString(msg))
}

// driveCallback finishes the OAuth flow. It is a GET from Google's redirect,
// so cross-origin protection does not cover it: the single-use state is what
// ties it to a connect made here. A failure never touches the stored token.
func (s *Server) driveCallback(w http.ResponseWriter, r *http.Request) {
	if !s.needDrive(w) {
		return
	}
	ctx := r.Context()
	q := r.URL.Query()
	st, fresh := s.gdrive.oauth.take(q.Get("state")) // spent whatever happens next
	if e := q.Get("error"); e != "" {
		driveCallbackPage(w, http.StatusBadRequest, "Google refused: "+e)
		return
	}
	if !fresh {
		driveCallbackPage(w, http.StatusBadRequest, errGDBadState)
		return
	}
	code := q.Get("code")
	if code == "" {
		driveCallbackPage(w, http.StatusBadRequest, "Google did not send an authorization code")
		return
	}
	fail := func(msg string, secrets ...string) {
		msg = scrub(msg, append(secrets, code, st.verifier)...)
		log.Printf("openace: connect Google Drive: %s", msg)
		driveCallbackPage(w, http.StatusBadRequest, msg)
	}
	app, ok, err := s.driveApp(ctx)
	if err != nil || !ok || app.ClientID != st.clientID {
		fail("The Google Drive OAuth client changed or was deleted; click Connect again on the Google Drive page")
		return
	}
	dc := s.cfg.Drive
	refresh, access, scope, err := dc.Exchange(ctx, app, code, st.verifier, st.redirect)
	if errors.Is(err, gdrive.ErrRevoked) {
		fail("Google refused the authorization code (expired or already used); click Connect again on the Google Drive page")
		return
	}
	if err != nil {
		fail("Could not exchange the authorization code: "+err.Error(), app.ClientSecret)
		return
	}
	// giveBack revokes the new token, best effort, when it is not kept.
	giveBack := func() {
		if refresh == "" {
			return
		}
		rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		if err := dc.Revoke(rctx, refresh); err != nil {
			log.Printf("openace: revoke the Google Drive token (ignored): %s", scrub(err.Error(), refresh, access, app.ClientSecret))
		}
		cancel()
	}
	if !slices.Contains(strings.Fields(scope), gdrive.Scope) {
		// Granular consent let the owner untick the Drive permission: keep
		// nothing and hand the token back.
		giveBack()
		fail(errGDNoScope)
		return
	}
	email, _, err := dc.About(ctx, access)
	if err != nil {
		giveBack()
		fail("Could not read the Google account: "+err.Error(), app.ClientSecret, refresh, access)
		return
	}
	err = s.putSealed(ctx, gdTokenProvider, gdTokenJSON{RefreshToken: refresh, Scope: scope})
	if err == nil {
		err = s.cfg.Store.PutSetting(ctx, gdAccountKey, email)
	}
	if err != nil {
		log.Printf("openace: save the Google Drive connection: %s", scrub(err.Error(), refresh, access))
		driveCallbackPage(w, http.StatusInternalServerError, "Could not save the Google Drive connection")
		return
	}
	s.publishDriveStatus(ctx)
	driveCallbackPage(w, http.StatusOK, "Google Drive is connected as "+email+". You can close this tab.")
}

// disconnectDrive revokes the token at Google, best effort (Google answers
// 400 for one already revoked), and always forgets it here. The folder
// settings stay.
func (s *Server) disconnectDrive(w http.ResponseWriter, r *http.Request) {
	if !s.needDrive(w) {
		return
	}
	ctx := r.Context()
	var tok gdTokenJSON
	ok, err := s.openSealed(ctx, gdTokenProvider, &tok)
	if err != nil {
		log.Printf("openace: read the Google Drive token: %v", err)
	}
	if ok && tok.RefreshToken != "" {
		rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		if err := s.cfg.Drive.Revoke(rctx, tok.RefreshToken); err != nil {
			log.Printf("openace: revoke the Google Drive token (ignored): %s", scrub(err.Error(), tok.RefreshToken))
		}
		cancel()
	}
	if err := s.clearDriveConnection(ctx); err != nil {
		log.Printf("openace: clear the Google Drive connection: %v", err)
		writeError(w, http.StatusInternalServerError, "Could not disconnect Google Drive")
		return
	}
	s.publishDriveStatus(ctx)
	w.WriteHeader(http.StatusNoContent)
}

// driveConnected loads the connection for a route, writing a 409 when the
// client or the token is missing.
func (s *Server) driveConnected(w http.ResponseWriter, ctx context.Context) (gdrive.App, string, bool) {
	app, refresh, clientSet, connected, err := s.driveConnection(ctx)
	switch {
	case err != nil:
		log.Printf("openace: read the Google Drive connection: %v", err)
		writeError(w, http.StatusInternalServerError, "Could not read the Google Drive connection")
		return app, "", false
	case !clientSet:
		writeError(w, http.StatusConflict, errGDNoClient)
		return app, "", false
	case !connected:
		writeError(w, http.StatusConflict, errGDNotConnected)
		return app, "", false
	}
	return app, refresh, true
}

// putDriveFolder creates a folder at the top of My Drive and makes it the
// one productions go into. The old folder and what is in it stay in Drive.
func (s *Server) putDriveFolder(w http.ResponseWriter, r *http.Request) {
	if !s.needDrive(w) {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	name := strings.TrimSpace(body.Name)
	switch {
	case name == "":
		writeError(w, http.StatusBadRequest, "The folder name is required")
		return
	case utf8.RuneCountInString(name) > maxDriveFolderName || !utf8.ValidString(name):
		writeError(w, http.StatusBadRequest, fmt.Sprintf("The folder name must be valid text of at most %d characters", maxDriveFolderName))
		return
	}
	ctx := r.Context()
	app, refresh, ok := s.driveConnected(w, ctx)
	if !ok {
		return
	}
	var tokens []string
	tok := func(ctx context.Context) (string, error) {
		t, err := s.cfg.Drive.Access(ctx, app, refresh)
		if err == nil {
			tokens = append(tokens, t)
		}
		return t, err
	}
	f, err := s.cfg.Drive.CreateFolder(ctx, tok, name, "")
	if errors.Is(err, gdrive.ErrRevoked) {
		s.clearDriveTokenIf(ctx, refresh)
		s.publishDriveStatus(ctx)
		writeError(w, http.StatusConflict, errGDRevoked)
		return
	}
	if err != nil {
		msg := scrub(err.Error(), append(tokens, refresh, app.ClientSecret)...)
		log.Printf("openace: create the Drive folder: %s", msg)
		writeError(w, http.StatusBadGateway, "Could not create the Drive folder: "+msg)
		return
	}
	link := f.Link
	if link == "" {
		link = gdFolderURLPrefix + f.ID
	}
	folderName := f.Name
	if folderName == "" {
		folderName = name
	}
	for _, kv := range [][2]string{{gdFolderIDKey, f.ID}, {gdFolderNameKey, folderName}, {gdFolderURLKey, link}} {
		if err := s.cfg.Store.PutSetting(ctx, kv[0], kv[1]); err != nil {
			log.Printf("openace: save the Drive folder: %v", err)
			writeError(w, http.StatusInternalServerError, "Could not save the Drive folder")
			return
		}
	}
	s.publishDriveStatus(ctx)
	s.writeDriveStatus(w, ctx, http.StatusOK)
}

// putDriveAuto turns automatic uploads on or off. Turning them on adds the
// productions already done to gdrive.autoSkip, so they are never archived
// without the owner asking.
func (s *Server) putDriveAuto(w http.ResponseWriter, r *http.Request) {
	if !s.needDrive(w) {
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	ctx := r.Context()
	if err := s.setDriveAuto(ctx, body.Enabled); err != nil {
		log.Printf("openace: save automatic Drive uploads: %v", err)
		writeError(w, http.StatusInternalServerError, "Could not save the automatic upload setting")
		return
	}
	s.publishDriveStatus(ctx)
	s.writeDriveStatus(w, ctx, http.StatusOK)
}

func (s *Server) setDriveAuto(ctx context.Context, enabled bool) error {
	s.gdrive.mu.Lock()
	defer s.gdrive.mu.Unlock()
	if !enabled {
		return s.cfg.Store.PutSetting(ctx, gdAutoKey, "")
	}
	skip, err := s.driveAutoSkip(ctx)
	if err != nil {
		return err
	}
	list, err := s.cfg.Store.ListProductions(ctx)
	if err != nil {
		return err
	}
	for _, p := range list {
		if p.Status == "done" && !slices.Contains(skip, p.ID) {
			skip = append(skip, p.ID)
		}
	}
	b, err := json.Marshal(skip)
	if err != nil {
		return err
	}
	// The list first: the toggle must never be on without it.
	if err := s.cfg.Store.PutSetting(ctx, gdAutoSkipKey, string(b)); err != nil {
		return err
	}
	return s.cfg.Store.PutSetting(ctx, gdAutoKey, "1")
}

// driveAutoSkip reads gdrive.autoSkip; an empty or unreadable value is an
// empty list.
func (s *Server) driveAutoSkip(ctx context.Context) ([]string, error) {
	raw, err := s.cfg.Store.GetSetting(ctx, gdAutoSkipKey)
	if err != nil {
		return nil, err
	}
	skip := []string{}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &skip); err != nil {
			log.Printf("openace: %s is unreadable, starting a new list: %v", gdAutoSkipKey, err)
			skip = []string{}
		}
	}
	return skip, nil
}
