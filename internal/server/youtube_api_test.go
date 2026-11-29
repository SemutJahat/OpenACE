package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"openace/internal/secrets"
	"openace/internal/store"
	"openace/internal/tools/youtube"
)

const (
	testClientID     = "123-abc.apps.googleusercontent.com"
	testClientSecret = "GOCSPX-sekret-uji-123"
	testRefresh      = "1//refresh-token-uji"
	testAccess       = "ya29.access-token-uji"
	testCode         = "4/kode-otorisasi-uji"
	testChannelTitle = "Kanal <Uji> & Co"
)

// fakeGoogle is Google's OAuth, channel, revoke and resumable upload
// endpoints, enough for the server's YouTube routes.
type fakeGoogle struct {
	srv *httptest.Server

	mu         sync.Mutex
	challenges map[string]string // code -> PKCE challenge (set by the test)
	usedCodes  map[string]bool
	redirect   string // redirect_uri of the last code exchange
	scope      string // granted scope of a code exchange; empty: youtube.Scope
	revoked    bool   // refresh answers invalid_grant
	revokes    []string
	meta       []byte
	uploaded   []byte
	block      chan struct{} // non-nil: session PUTs wait for it to close
	putStarted chan struct{} // receives once a session PUT has begun
}

func newFakeGoogle(t *testing.T) *fakeGoogle {
	g := &fakeGoogle{challenges: map[string]string{}, usedCodes: map[string]bool{}, putStarted: make(chan struct{}, 8)}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", g.token)
	mux.HandleFunc("GET /yt/channels", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testAccess {
			w.WriteHeader(401)
			return
		}
		fmt.Fprintf(w, `{"items":[{"id":"UC123","snippet":{"title":%q}}]}`, testChannelTitle)
	})
	mux.HandleFunc("POST /revoke", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.revokes = append(g.revokes, r.FormValue("token"))
		g.mu.Unlock()
		w.WriteHeader(400) // already revoked: the server must not care
	})
	mux.HandleFunc("POST /upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testAccess {
			w.WriteHeader(401)
			return
		}
		b, _ := io.ReadAll(r.Body)
		g.mu.Lock()
		g.meta = b
		g.mu.Unlock()
		w.Header().Set("Location", g.srv.URL+"/session/1")
		w.WriteHeader(200)
	})
	mux.HandleFunc("PUT /session/1", func(w http.ResponseWriter, r *http.Request) {
		g.putStarted <- struct{}{}
		g.mu.Lock()
		block := g.block
		g.mu.Unlock()
		if block != nil {
			select {
			case <-block:
			case <-r.Context().Done():
				return
			case <-time.After(20 * time.Second):
			}
		}
		b, _ := io.ReadAll(r.Body)
		g.mu.Lock()
		g.uploaded = append(g.uploaded, b...)
		n := len(g.uploaded)
		g.mu.Unlock()
		var first, last, total int
		if _, err := fmt.Sscanf(r.Header.Get("Content-Range"), "bytes %d-%d/%d", &first, &last, &total); err == nil && n < total {
			w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", n-1))
			w.WriteHeader(308)
			return
		}
		w.Write([]byte(`{"id":"vid123"}`))
	})
	g.srv = httptest.NewServer(mux)
	t.Cleanup(func() {
		g.mu.Lock()
		if g.block != nil {
			select {
			case <-g.block:
			default:
				close(g.block)
			}
		}
		g.mu.Unlock()
		g.srv.Close()
	})
	return g
}

func (g *fakeGoogle) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	g.mu.Lock()
	defer g.mu.Unlock()
	fail := func(code int, e, desc string) {
		w.WriteHeader(code)
		fmt.Fprintf(w, `{"error":%q,"error_description":%q}`, e, desc)
	}
	if r.Form.Get("client_id") != testClientID || r.Form.Get("client_secret") != testClientSecret {
		fail(401, "invalid_client", "Unauthorized")
		return
	}
	switch r.Form.Get("grant_type") {
	case "authorization_code":
		code := r.Form.Get("code")
		if code == "leaky" {
			// A careless error message echoing what it was sent.
			fail(400, "invalid_request", "bad code leaky for "+testClientSecret)
			return
		}
		ch, ok := g.challenges[code]
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if !ok || g.usedCodes[code] || base64.RawURLEncoding.EncodeToString(sum[:]) != ch {
			fail(400, "invalid_grant", "Bad Request")
			return
		}
		g.usedCodes[code] = true
		g.redirect = r.Form.Get("redirect_uri")
		scope := youtube.Scope
		if g.scope != "" {
			scope = g.scope
		}
		fmt.Fprintf(w, `{"access_token":%q,"refresh_token":%q,"scope":%q}`, testAccess, testRefresh, scope)
	case "refresh_token":
		if g.revoked || r.Form.Get("refresh_token") != testRefresh {
			fail(400, "invalid_grant", "Token has been expired or revoked.")
			return
		}
		fmt.Fprintf(w, `{"access_token":%q}`, testAccess)
	default:
		fail(400, "unsupported_grant_type", "")
	}
}

func (g *fakeGoogle) client() *youtube.Client {
	u := g.srv.URL
	return &youtube.Client{
		EP:    youtube.Endpoints{Auth: u + "/auth", Token: u + "/token", Revoke: u + "/revoke", API: u + "/yt", Upload: u + "/upload"},
		Sleep: func(time.Duration) {},
	}
}

func ytEnv(t *testing.T, g *fakeGoogle) *testEnv {
	t.Helper()
	return newEnvWith(t, func(c *Config) {
		b, err := secrets.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		c.Secrets = b
		if g != nil {
			c.YouTube = g.client()
		}
	})
}

func (e *testEnv) setYTClient(t *testing.T) {
	t.Helper()
	if code, b := e.do(t, "PUT", "/api/youtube/client", map[string]string{"clientId": testClientID, "clientSecret": testClientSecret}); code != 204 {
		t.Fatalf("put client: %d %s", code, b)
	}
}

// seedYTToken stores the client and a connected token directly.
func (e *testEnv) seedYTToken(t *testing.T) {
	t.Helper()
	e.setYTClient(t)
	ctx := context.Background()
	sealed, err := e.srv.cfg.Secrets.Seal([]byte(`{"refreshToken":"` + testRefresh + `","scope":"s"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.PutCredential(ctx, "youtube-token", sealed); err != nil {
		t.Fatal(err)
	}
	_ = e.st.PutSetting(ctx, "youtube.channel", testChannelTitle)
	_ = e.st.PutSetting(ctx, "youtube.channelId", "UC123")
}

type ytStatus struct {
	ClientSet bool   `json:"clientSet"`
	ClientID  string `json:"clientId"`
	Connected bool   `json:"connected"`
	Channel   string `json:"channel"`
	ChannelID string `json:"channelId"`
}

func (e *testEnv) ytStatus(t *testing.T) (ytStatus, string) {
	t.Helper()
	code, body := e.do(t, "GET", "/api/youtube", nil)
	if code != 200 {
		t.Fatalf("status: %d %s", code, body)
	}
	var s ytStatus
	if err := json.Unmarshal(body, &s); err != nil {
		t.Fatal(err)
	}
	return s, string(body)
}

// connect asks for an auth URL with the given Host header and returns the
// URL's query.
func (e *testEnv) connect(t *testing.T, host string) url.Values {
	t.Helper()
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/youtube/connect", nil)
	if host != "" {
		req.Host = host
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("connect: %d %s", res.StatusCode, body)
	}
	var out struct {
		AuthURL string `json:"authUrl"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(out.AuthURL)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query()
}

// callback GETs the OAuth callback and returns status, Content-Type and body.
func (e *testEnv) callback(t *testing.T, q url.Values) (int, string, string) {
	t.Helper()
	res, err := http.Get(e.ts.URL + "/api/youtube/callback?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header.Get("Content-Type"), string(body)
}

// captureLog sends the standard logger to a buffer for the test.
func captureLog(t *testing.T) *syncBuffer {
	b := &syncBuffer{}
	log.SetOutput(b)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return b
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestYouTubeDisabled503(t *testing.T) {
	e := ytEnv(t, nil)
	for _, r := range [][2]string{{"GET", "/api/youtube"}, {"POST", "/api/youtube/connect"}, {"GET", "/api/youtube/callback"}} {
		code, body := e.do(t, r[0], r[1], nil)
		if code != 503 || !strings.Contains(string(body), "YouTube is not enabled") {
			t.Fatalf("%v: %d %s", r, code, body)
		}
	}
}

func TestYouTubeClientValidation(t *testing.T) {
	g := newFakeGoogle(t)
	e := ytEnv(t, g)
	for _, body := range []map[string]string{
		{"clientId": "", "clientSecret": "x"},
		{"clientId": testClientID, "clientSecret": ""},
		{"clientId": " " + testClientID, "clientSecret": "x"},
		{"clientId": testClientID, "clientSecret": "x\n"},
		{"clientId": "123.example.com", "clientSecret": "x"},
	} {
		if code, b := e.do(t, "PUT", "/api/youtube/client", body); code != 400 {
			t.Fatalf("%v: %d %s", body, code, b)
		}
	}
	if code, b := e.do(t, "POST", "/api/youtube/connect", nil); code != 409 || !strings.Contains(string(b), "set the YouTube OAuth client first") {
		t.Fatalf("connect without client: %d %s", code, b)
	}
	e.seedYTToken(t)
	if s, _ := e.ytStatus(t); !s.Connected || s.Channel != testChannelTitle {
		t.Fatalf("seeded %+v", s)
	}
	// Replacing the client drops the token and the channel.
	e.setYTClient(t)
	s, _ := e.ytStatus(t)
	if !s.ClientSet || s.ClientID != testClientID || s.Connected || s.Channel != "" || s.ChannelID != "" {
		t.Fatalf("after replace %+v", s)
	}
	e.seedYTToken(t)
	if code, _ := e.do(t, "DELETE", "/api/youtube/client", nil); code != 204 {
		t.Fatal(code)
	}
	if s, _ := e.ytStatus(t); s.ClientSet || s.Connected || s.Channel != "" || s.ClientID != "" {
		t.Fatalf("after delete %+v", s)
	}
}

func TestYouTubeClientSecretNeverReturned(t *testing.T) {
	g := newFakeGoogle(t)
	e := ytEnv(t, g)
	logs := captureLog(t)
	ch, cancel := e.srv.events.subscribe()
	defer cancel()
	e.setYTClient(t)

	raw, _, err := e.st.GetCredential(context.Background(), "youtube-client")
	if err != nil || strings.Contains(string(raw), testClientSecret) {
		t.Fatalf("client stored in the clear: %v", err)
	}
	s, body := e.ytStatus(t)
	if !s.ClientSet || s.ClientID != testClientID || s.Connected || strings.Contains(body, testClientSecret) || strings.Contains(body, "Secret") {
		t.Fatalf("status %s", body)
	}
	// Not among the ordinary credentials either.
	_, list := e.do(t, "GET", "/api/credentials", nil)
	if strings.Contains(string(list), "youtube") {
		t.Fatalf("credentials list %s", list)
	}
	// A Google error echoing the code and secret is scrubbed from the page.
	q := e.connect(t, "")
	_, _, page := e.callback(t, url.Values{"state": {q.Get("state")}, "code": {"leaky"}})
	if strings.Contains(page, testClientSecret) || strings.Contains(page, "leaky") {
		t.Fatalf("page leaks: %s", page)
	}
	// A code Google refuses.
	q = e.connect(t, "")
	_, _, page = e.callback(t, url.Values{"state": {q.Get("state")}, "code": {testCode}})
	if strings.Contains(page, testCode) || strings.Contains(page, testClientSecret) {
		t.Fatalf("page leaks: %s", page)
	}
	if s, _ := e.ytStatus(t); s.Connected {
		t.Fatal("connected after a refused code")
	}
	for {
		select {
		case ev := <-ch:
			if strings.Contains(string(ev), testClientSecret) {
				t.Fatalf("secret in event %s", ev)
			}
			continue
		default:
		}
		break
	}
	if l := logs.String(); strings.Contains(l, testClientSecret) || strings.Contains(l, testCode) || strings.Contains(l, "leaky") {
		t.Fatalf("log leaks: %s", l)
	}
}

func TestYouTubeConnectFlow(t *testing.T) {
	g := newFakeGoogle(t)
	e := ytEnv(t, g)
	logs := captureLog(t)
	e.setYTClient(t)
	ch, cancel := e.srv.events.subscribe()
	defer cancel()

	port := e.ts.Listener.Addr().(*net.TCPAddr).Port
	q := e.connect(t, fmt.Sprintf("localhost:%d", port))
	wantRedirect := fmt.Sprintf("http://127.0.0.1:%d/api/youtube/callback", port)
	if q.Get("redirect_uri") != wantRedirect || q.Get("client_id") != testClientID || q.Get("state") == "" ||
		q.Get("code_challenge_method") != "S256" || q.Get("access_type") != "offline" {
		t.Fatalf("auth url query %v", q)
	}
	g.mu.Lock()
	g.challenges[testCode] = q.Get("code_challenge")
	g.mu.Unlock()

	cb := url.Values{"state": {q.Get("state")}, "code": {testCode}}
	code, ct, page := e.callback(t, cb)
	if code != 200 || ct != "text/html; charset=utf-8" ||
		!strings.Contains(page, "YouTube connected to channel Kanal &lt;Uji&gt; &amp; Co. You can close this tab.") {
		t.Fatalf("callback %d %q %s", code, ct, page)
	}
	if g.redirect != wantRedirect {
		t.Fatalf("exchange redirect %q", g.redirect)
	}
	ctx := context.Background()
	raw, at, err := e.st.GetCredential(ctx, "youtube-token")
	if err != nil || strings.Contains(string(raw), testRefresh) {
		t.Fatalf("token stored in the clear: %v", err)
	}
	plain, err := e.srv.cfg.Secrets.Open(raw)
	if err != nil {
		t.Fatal(err)
	}
	var tok struct{ RefreshToken, Scope string }
	if err := json.Unmarshal(plain, &tok); err != nil || tok.RefreshToken != testRefresh || tok.Scope != youtube.Scope {
		t.Fatalf("token %s", plain)
	}
	s, body := e.ytStatus(t)
	if !s.Connected || s.Channel != testChannelTitle || s.ChannelID != "UC123" {
		t.Fatalf("status %s", body)
	}
	if !waitEvent(ch, "youtube", func(d json.RawMessage) bool { return strings.Contains(string(d), `"connected":true`) }) {
		t.Fatal("no youtube event")
	}

	// The same callback again: refused, token untouched.
	code, _, page = e.callback(t, cb)
	if code != 400 || !strings.Contains(page, "unknown or expired state") {
		t.Fatalf("replay %d %s", code, page)
	}
	raw2, at2, err := e.st.GetCredential(ctx, "youtube-token")
	if err != nil || !bytes.Equal(raw, raw2) || !at.Equal(at2) {
		t.Fatalf("token changed on replay: %v", err)
	}
	// A refused exchange on a fresh state keeps the stored token too.
	q2 := e.connect(t, "")
	if code, _, _ := e.callback(t, url.Values{"state": {q2.Get("state")}, "code": {testCode}}); code != 400 {
		t.Fatalf("reused code %d", code)
	}
	if raw3, _, err := e.st.GetCredential(ctx, "youtube-token"); err != nil || !bytes.Equal(raw, raw3) {
		t.Fatalf("token lost on failed exchange: %v", err)
	}
	if l := logs.String(); strings.Contains(l, testRefresh) || strings.Contains(l, testAccess) || strings.Contains(l, testCode) {
		t.Fatalf("log leaks: %s", l)
	}

	// Disconnect: best-effort revoke (the fake answers 400), token gone.
	if code, b := e.do(t, "POST", "/api/youtube/disconnect", nil); code != 204 {
		t.Fatalf("disconnect %d %s", code, b)
	}
	if len(g.revokes) != 1 || g.revokes[0] != testRefresh {
		t.Fatalf("revokes %v", g.revokes)
	}
	if s, _ := e.ytStatus(t); s.Connected || s.Channel != "" || !s.ClientSet {
		t.Fatalf("after disconnect %+v", s)
	}
}

func TestYouTubeCallbackExpiredState(t *testing.T) {
	g := newFakeGoogle(t)
	e := ytEnv(t, g)
	e.setYTClient(t)
	q := e.connect(t, "")
	g.mu.Lock()
	g.challenges[testCode] = q.Get("code_challenge")
	g.mu.Unlock()
	e.srv.oauth.mu.Lock()
	for k, st := range e.srv.oauth.m {
		st.at = st.at.Add(-11 * time.Minute)
		e.srv.oauth.m[k] = st
	}
	e.srv.oauth.mu.Unlock()
	code, ct, page := e.callback(t, url.Values{"state": {q.Get("state")}, "code": {testCode}})
	if code != 400 || ct != "text/html; charset=utf-8" || !strings.Contains(page, "unknown or expired state") {
		t.Fatalf("%d %q %s", code, ct, page)
	}
	if _, _, err := e.st.GetCredential(context.Background(), "youtube-token"); err != store.ErrNotFound {
		t.Fatalf("token stored: %v", err)
	}
	// Only the 8 newest states stay.
	first := e.connect(t, "").Get("state")
	for range 8 {
		e.connect(t, "")
	}
	if _, _, page := e.callback(t, url.Values{"state": {first}, "code": {"x"}}); !strings.Contains(page, "unknown or expired state") {
		t.Fatalf("oldest state kept: %s", page)
	}
	e.srv.oauth.mu.Lock()
	n := len(e.srv.oauth.m)
	e.srv.oauth.mu.Unlock()
	if n != 8 {
		t.Fatalf("%d states", n)
	}
}

func TestYouTubeCallbackGoogleError(t *testing.T) {
	g := newFakeGoogle(t)
	e := ytEnv(t, g)
	e.setYTClient(t)
	q := e.connect(t, "")
	code, ct, page := e.callback(t, url.Values{"state": {q.Get("state")}, "error": {"access_denied"}})
	if code != 400 || ct != "text/html; charset=utf-8" || !strings.Contains(page, "Google refused: access_denied") {
		t.Fatalf("%d %q %s", code, ct, page)
	}
	if _, _, err := e.st.GetCredential(context.Background(), "youtube-token"); err != store.ErrNotFound {
		t.Fatalf("token stored: %v", err)
	}
	// The state was spent.
	if _, _, page := e.callback(t, url.Values{"state": {q.Get("state")}, "code": {testCode}}); !strings.Contains(page, "unknown or expired state") {
		t.Fatalf("state reusable: %s", page)
	}
	// Dynamic text is escaped.
	q = e.connect(t, "")
	_, _, page = e.callback(t, url.Values{"state": {q.Get("state")}, "error": {"<script>x</script>"}})
	if strings.Contains(page, "<script>") || !strings.Contains(page, "&lt;script&gt;") {
		t.Fatalf("unescaped: %s", page)
	}
}

// With granular consent the owner can untick the upload permission: nothing
// is stored, the token is revoked and the page says what to do.
func TestYouTubeCallbackMissingUploadScope(t *testing.T) {
	g := newFakeGoogle(t)
	g.scope = "https://www.googleapis.com/auth/youtube.readonly"
	e := ytEnv(t, g)
	e.setYTClient(t)
	q := e.connect(t, "")
	g.mu.Lock()
	g.challenges[testCode] = q.Get("code_challenge")
	g.mu.Unlock()
	code, ct, page := e.callback(t, url.Values{"state": {q.Get("state")}, "code": {testCode}})
	if code != 400 || ct != "text/html; charset=utf-8" ||
		!strings.Contains(page, "YouTube upload permission was not granted. Reconnect and check the permission to manage YouTube videos.") {
		t.Fatalf("%d %q %s", code, ct, page)
	}
	if _, _, err := e.st.GetCredential(context.Background(), "youtube-token"); err != store.ErrNotFound {
		t.Fatalf("token stored: %v", err)
	}
	if s, _ := e.ytStatus(t); s.Connected || s.Channel != "" || s.ChannelID != "" {
		t.Fatalf("status %+v", s)
	}
	g.mu.Lock()
	revokes := slices.Clone(g.revokes)
	g.mu.Unlock()
	if len(revokes) != 1 || revokes[0] != testRefresh {
		t.Fatalf("revokes %v", revokes)
	}
}

// waitEvent reads events from ch until one of typ satisfies ok (5 s).
func waitEvent(ch <-chan []byte, typ string, ok func(json.RawMessage) bool) bool {
	deadline := time.After(5 * time.Second)
	for {
		select {
		case b := <-ch:
			var ev struct {
				Type string          `json:"type"`
				Data json.RawMessage `json:"data"`
			}
			if json.Unmarshal(b, &ev) == nil && ev.Type == typ && ok(ev.Data) {
				return true
			}
		case <-deadline:
			return false
		}
	}
}

// testPost is a newer post.json than the packaged text files: a Publisher
// rewrote it and pack then failed. The upload must send what was packaged.
const testPost = `{"title":"Judul Baru Belum Dipaketkan","description":"Lain","tags":["x"]}`

// ytPackageFiles is a complete youtube-shorts package; the trailing ", " of
// tags.txt makes an empty tag that the upload drops.
func ytPackageFiles() map[string]string {
	return map[string]string{
		"export/youtube-shorts/files.json":      testManifest,
		"export/youtube-shorts/video.mp4":       "fake-mp4-content",
		"export/youtube-shorts/post.json":       testPost,
		"export/youtube-shorts/title.txt":       "Halo Shorts",
		"export/youtube-shorts/description.txt": "Deskripsi",
		"export/youtube-shorts/tags.txt":        "satu, dua, ",
	}
}

// ytProduction is a production with a complete youtube-shorts package.
func ytProduction(t *testing.T, e *testEnv) (string, string) {
	t.Helper()
	return exportProduction(t, e, "Video Uji", ytPackageFiles())
}

type ytUploadResp struct {
	ID           string `json:"id"`
	ProductionID string `json:"productionId"`
	Privacy      string `json:"privacy"`
	Status       string `json:"status"`
	VideoID      string `json:"videoId"`
	Error        string `json:"error"`
	BytesSent    int64  `json:"bytesSent"`
	BytesTotal   int64  `json:"bytesTotal"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
}

func (e *testEnv) startUpload(t *testing.T, id string, body any) (int, ytUploadResp, string) {
	t.Helper()
	code, b := e.do(t, "POST", "/api/productions/"+id+"/youtube", body)
	var u ytUploadResp
	_ = json.Unmarshal(b, &u)
	return code, u, string(b)
}

func (e *testEnv) waitUpload(t *testing.T, id string, done func(store.YouTubeUpload) bool) store.YouTubeUpload {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		u, err := e.st.GetYouTubeUpload(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if done(u) {
			return u
		}
		if time.Now().After(deadline) {
			t.Fatalf("upload stuck: %+v", u)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func ended(u store.YouTubeUpload) bool { return u.Status == "done" || u.Status == "failed" }

var defaultUpload = map[string]any{"privacy": "unlisted", "madeForKids": false, "syntheticMedia": true}

func TestUploadFlow(t *testing.T) {
	g := newFakeGoogle(t)
	e := ytEnv(t, g)
	logs := captureLog(t)
	e.seedYTToken(t)
	id, _ := ytProduction(t, e)
	ch, cancel := e.srv.events.subscribe()
	defer cancel()

	for _, bad := range []map[string]any{{"privacy": "public"}, {"privacy": ""}} {
		if code, _, b := e.startUpload(t, id, bad); code != 400 {
			t.Fatalf("%v: %d %s", bad, code, b)
		}
	}
	if code, _, _ := e.startUpload(t, "nope", defaultUpload); code != 404 {
		t.Fatalf("unknown production %d", code)
	}

	code, u, b := e.startUpload(t, id, defaultUpload)
	if code != 202 || u.ID == "" || u.ProductionID != id || u.Privacy != "unlisted" || u.Status != "queued" || u.BytesTotal != 16 {
		t.Fatalf("start %d %s", code, b)
	}
	final := e.waitUpload(t, u.ID, ended)
	if final.Status != "done" || final.VideoID != "vid123" || final.BytesSent != 16 || final.Error != "" {
		t.Fatalf("final %+v", final)
	}
	if !waitEvent(ch, "youtubeUpload", func(d json.RawMessage) bool {
		var ev ytUploadResp
		return json.Unmarshal(d, &ev) == nil && ev.ID == u.ID && ev.Status == "done" && ev.VideoID == "vid123"
	}) {
		t.Fatal("no done youtubeUpload event")
	}
	g.mu.Lock()
	meta, uploaded := g.meta, string(g.uploaded)
	g.mu.Unlock()
	if uploaded != "fake-mp4-content" {
		t.Fatalf("uploaded %q", uploaded)
	}
	var m struct {
		Snippet struct {
			Title, Description, CategoryID, DefaultLanguage string
			Tags                                            []string
		}
		Status struct {
			PrivacyStatus           string
			SelfDeclaredMadeForKids bool
			ContainsSyntheticMedia  bool
		}
	}
	if err := json.Unmarshal(meta, &m); err != nil {
		t.Fatal(err)
	}
	if m.Snippet.Title != "Halo Shorts" || m.Snippet.Description != "Deskripsi" || !slices.Equal(m.Snippet.Tags, []string{"satu", "dua"}) ||
		m.Snippet.CategoryID != "22" || m.Snippet.DefaultLanguage != "id" ||
		m.Status.PrivacyStatus != "unlisted" || m.Status.SelfDeclaredMadeForKids || !m.Status.ContainsSyntheticMedia {
		t.Fatalf("metadata %s", meta)
	}

	_, body := e.do(t, "GET", "/api/productions/"+id+"/export", nil)
	var list struct {
		Uploads []ytUploadResp `json:"uploads"`
	}
	if err := json.Unmarshal(body, &list); err != nil || len(list.Uploads) != 1 || list.Uploads[0].Status != "done" || list.Uploads[0].VideoID != "vid123" {
		t.Fatalf("export uploads %s", body)
	}
	if l := logs.String(); strings.Contains(l, testRefresh) || strings.Contains(l, testAccess) || strings.Contains(l, testClientSecret) {
		t.Fatalf("log leaks: %s", l)
	}
}

func TestUploadPackageChecks(t *testing.T) {
	g := newFakeGoogle(t)
	e := ytEnv(t, g)
	e.seedYTToken(t)

	empty, _ := exportProduction(t, e, "Kosong", nil)
	if code, _, b := e.startUpload(t, empty, defaultUpload); code != 409 {
		t.Fatalf("no package: %d %s", code, b)
	}
	// pkg is the complete package with the given files replaced, or removed
	// when the content is "-".
	pkg := func(title string, change map[string]string) (string, string) {
		files := ytPackageFiles()
		for k, v := range change {
			if v == "-" {
				delete(files, "export/youtube-shorts/"+k)
			} else {
				files["export/youtube-shorts/"+k] = v
			}
		}
		return exportProduction(t, e, title, files)
	}
	// post.json is no longer read: a broken or missing one does not matter.
	for _, post := range []string{"-", `{"title":"a<b"}`} {
		id, _ := pkg("Tanpa post", map[string]string{"post.json": post})
		code, u, b := e.startUpload(t, id, defaultUpload)
		if code != 202 {
			t.Fatalf("post.json %q: %d %s", post, code, b)
		}
		e.waitUpload(t, u.ID, ended)
	}
	for _, c := range []struct {
		name    string
		change  map[string]string
		code    int
		message string
	}{
		{"no title.txt", map[string]string{"title.txt": "-"}, 409, "the youtube-shorts package is incomplete: title.txt"},
		{"no description.txt", map[string]string{"description.txt": "-"}, 409, "the youtube-shorts package is incomplete: description.txt"},
		{"no tags.txt", map[string]string{"tags.txt": "-"}, 409, "the youtube-shorts package is incomplete: tags.txt"},
		{"no files.json", map[string]string{"files.json": "-"}, 409, "the youtube-shorts package does not exist yet"},
		{"bad title", map[string]string{"title.txt": "a<b"}, 400, "the youtube-shorts package is invalid: title must not contain"},
		{"empty title", map[string]string{"title.txt": ""}, 400, "title is required"},
		{"long title", map[string]string{"title.txt": strings.Repeat("a", 101)}, 400, "title is longer than 100 characters"},
		{"bad tag", map[string]string{"tags.txt": strings.Repeat("t", 101)}, 400, "tags[0] is longer than 100 characters"},
		{"huge description", map[string]string{"description.txt": strings.Repeat("d", 64<<10+1)}, 400, "description.txt is larger than 64 KiB"},
		{"not utf-8", map[string]string{"description.txt": "\xff"}, 400, "description.txt is not UTF-8"},
	} {
		id, _ := pkg(c.name, c.change)
		if code, _, b := e.startUpload(t, id, defaultUpload); code != c.code || !strings.Contains(b, c.message) {
			t.Fatalf("%s: %d %s", c.name, code, b)
		}
	}
	// A symlinked title.txt is not read.
	titled, tdir := pkg("Judul symlink", map[string]string{"title.txt": "-"})
	elsewhere := filepath.Join(t.TempDir(), "title.txt")
	_ = os.WriteFile(elsewhere, []byte("Dari luar"), 0o600)
	if err := os.Symlink(elsewhere, filepath.Join(tdir, "export/youtube-shorts/title.txt")); err != nil {
		t.Fatal(err)
	}
	if code, _, b := e.startUpload(t, titled, defaultUpload); code != 409 || !strings.Contains(b, "is incomplete: title.txt") {
		t.Fatalf("symlinked title: %d %s", code, b)
	}
	linked, dir := pkg("Symlink", map[string]string{"video.mp4": "-"})
	outside := filepath.Join(t.TempDir(), "secret.mp4")
	_ = os.WriteFile(outside, []byte("secret"), 0o600)
	if err := os.Symlink(outside, filepath.Join(dir, "export/youtube-shorts/video.mp4")); err != nil {
		t.Fatal(err)
	}
	if code, _, b := e.startUpload(t, linked, defaultUpload); code != 409 {
		t.Fatalf("symlinked video: %d %s", code, b)
	}
}

func TestUploadSecondIs409(t *testing.T) {
	g := newFakeGoogle(t)
	g.block = make(chan struct{})
	e := ytEnv(t, g)
	e.seedYTToken(t)
	id, _ := ytProduction(t, e)
	code, u, b := e.startUpload(t, id, defaultUpload)
	if code != 202 {
		t.Fatalf("%d %s", code, b)
	}
	code, _, b = e.startUpload(t, id, defaultUpload)
	if code != 409 || !strings.Contains(b, "a YouTube upload is already running") {
		t.Fatalf("second %d %s", code, b)
	}
	g.mu.Lock()
	close(g.block)
	g.mu.Unlock()
	if final := e.waitUpload(t, u.ID, ended); final.Status != "done" {
		t.Fatalf("final %+v", final)
	}
}

func TestUploadNotConnected409(t *testing.T) {
	g := newFakeGoogle(t)
	e := ytEnv(t, g)
	id, _ := ytProduction(t, e)
	for range 2 { // without a client, then with a client but no token
		code, _, b := e.startUpload(t, id, defaultUpload)
		if code != 409 || !strings.Contains(b, "YouTube is not connected on the Social accounts page") {
			t.Fatalf("%d %s", code, b)
		}
		e.setYTClient(t)
	}
}

func TestUploadRevokedClearsToken(t *testing.T) {
	g := newFakeGoogle(t)
	g.revoked = true
	e := ytEnv(t, g)
	e.seedYTToken(t)
	id, _ := ytProduction(t, e)
	ch, cancel := e.srv.events.subscribe()
	defer cancel()
	code, u, b := e.startUpload(t, id, defaultUpload)
	if code != 202 {
		t.Fatalf("%d %s", code, b)
	}
	final := e.waitUpload(t, u.ID, ended)
	if final.Status != "failed" || final.Error != "The YouTube connection expired or was revoked; reconnect it on the Social accounts page" {
		t.Fatalf("final %+v", final)
	}
	if _, _, err := e.st.GetCredential(context.Background(), "youtube-token"); err != store.ErrNotFound {
		t.Fatalf("token kept: %v", err)
	}
	if s, _ := e.ytStatus(t); s.Connected || s.Channel != "" || s.ChannelID != "" || !s.ClientSet {
		t.Fatalf("status %+v", s)
	}
	if !waitEvent(ch, "youtube", func(d json.RawMessage) bool { return strings.Contains(string(d), `"connected":false`) }) {
		t.Fatal("no youtube event")
	}
}

func TestInterruptedUploadsFailOnStart(t *testing.T) {
	e := ytEnv(t, nil)
	ctx := context.Background()
	a, err := e.st.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: "p1", Privacy: "private"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.st.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: "p2", Privacy: "private"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.UpdateYouTubeUpload(ctx, b.ID, func(u *store.YouTubeUpload) { u.Status = "uploading" }); err != nil {
		t.Fatal(err)
	}
	stop := e.srv.StartPipeline(ctx)
	stop()
	for _, id := range []string{a.ID, b.ID} {
		u, err := e.st.GetYouTubeUpload(ctx, id)
		if err != nil || u.Status != "failed" || u.Error != "the server stopped during the upload" {
			t.Fatalf("%+v %v", u, err)
		}
	}
}

func TestUploadCanceledOnClose(t *testing.T) {
	g := newFakeGoogle(t)
	g.block = make(chan struct{})
	e := ytEnv(t, g)
	e.seedYTToken(t)
	id, _ := ytProduction(t, e)
	code, u, b := e.startUpload(t, id, defaultUpload)
	if code != 202 {
		t.Fatalf("%d %s", code, b)
	}
	select {
	case <-g.putStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("upload never reached the session")
	}
	e.srv.Close()
	got, err := e.st.GetYouTubeUpload(context.Background(), u.ID)
	if err != nil || got.Status != "failed" || got.Error != "the server stopped during the upload" {
		t.Fatalf("after close %+v %v", got, err)
	}
	if code, _, b := e.startUpload(t, id, defaultUpload); code != 503 {
		t.Fatalf("upload after close: %d %s", code, b)
	}
}

func TestUploadProgressThrottled(t *testing.T) {
	oldChunk, oldEvery := youtube.ChunkSize, uploadEventEvery
	t.Cleanup(func() { youtube.ChunkSize, uploadEventEvery = oldChunk, oldEvery })
	youtube.ChunkSize = 4 // 16 bytes: 4 chunks, 4 progress calls

	for _, c := range []struct {
		every time.Duration
		want  []string
	}{
		{time.Hour, []string{"queued/0", "uploading/0", "done/16"}},
		{0, []string{"queued/0", "uploading/0", "uploading/4", "uploading/8", "uploading/12", "uploading/16", "done/16"}},
	} {
		uploadEventEvery = c.every
		g := newFakeGoogle(t)
		e := ytEnv(t, g)
		e.seedYTToken(t)
		id, _ := ytProduction(t, e)
		ch, cancel := e.srv.events.subscribe()
		code, u, b := e.startUpload(t, id, defaultUpload)
		if code != 202 {
			t.Fatalf("%d %s", code, b)
		}
		var got []string
		waitEvent(ch, "youtubeUpload", func(d json.RawMessage) bool {
			var ev ytUploadResp
			if json.Unmarshal(d, &ev) != nil || ev.ID != u.ID {
				return false
			}
			got = append(got, fmt.Sprintf("%s/%d", ev.Status, ev.BytesSent))
			return ev.Status == "done" || ev.Status == "failed"
		})
		cancel()
		if strings.Join(got, " ") != strings.Join(c.want, " ") {
			t.Fatalf("every %v: events %v, want %v", c.every, got, c.want)
		}
		if g.uploaded == nil || string(g.uploaded) != "fake-mp4-content" {
			t.Fatalf("uploaded %q", g.uploaded)
		}
	}
}

// States made within one clock tick (common on Windows) share a timestamp;
// the first one put must still be the one evicted.
func TestOAuthStatesEvictSameTimestamp(t *testing.T) {
	var o oauthStates
	now := time.Now()
	for i := range maxOAuthStates + 1 {
		o.put(fmt.Sprintf("s%d", i), oauthState{at: now})
	}
	if _, ok := o.m["s0"]; ok {
		t.Fatal("oldest state kept")
	}
	if len(o.m) != maxOAuthStates {
		t.Fatalf("%d states", len(o.m))
	}
}
