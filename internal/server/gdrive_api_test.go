package server

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"openace/internal/gdrive"
	"openace/internal/secrets"
	"openace/internal/store"
)

const testDriveEmail = "owner@example.com"

// fakeDriveFile is one file or folder kept by fakeDrive.
type fakeDriveFile struct {
	ID, Name, Parent string
	Folder, Trashed  bool
	Data             []byte
}

type fakeDriveSession struct {
	replace, name, parent string
	data                  []byte
}

// fakeDrive is Google's OAuth, revoke and Drive v3 endpoints (about, folders,
// file metadata and resumable uploads), enough for the server's Drive routes.
// Files live in memory with their content, so md5Checksum is real unless a
// test asks for a wrong one.
type fakeDrive struct {
	srv *httptest.Server

	mu         sync.Mutex
	challenges map[string]string // code -> PKCE challenge (set by the test)
	usedCodes  map[string]bool
	redirect   string // redirect_uri of the last code exchange
	scope      string // granted scope; empty: gdrive.Scope
	revoked    bool   // refresh answers invalid_grant
	// honorRevoke: revoking the refresh token sets revoked and makes the
	// access token answer 401, as Google does.
	honorRevoke bool
	accessDead  bool
	revokes    []string
	files      map[string]*fakeDriveFile
	nextID     int
	sessions   map[string]*fakeDriveSession
	started    int             // upload sessions started (create and replace)
	patched    []string        // file IDs whose content was replaced
	badMD5     map[string]bool // file names reported with a wrong md5Checksum
	quota      bool            // upload sessions answer storageQuotaExceeded
	aboutFail  bool            // /drive/about answers 500
	block      chan struct{}   // non-nil: session PUTs wait for it to close
	putStarted chan struct{}   // receives once a session PUT has begun
	requests   int             // every request served
}

func newFakeDrive(t *testing.T) *fakeDrive {
	f := &fakeDrive{challenges: map[string]string{}, usedCodes: map[string]bool{}, files: map[string]*fakeDriveFile{},
		sessions: map[string]*fakeDriveSession{}, badMD5: map[string]bool{}, putStarted: make(chan struct{}, 64)}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", f.token)
	mux.HandleFunc("POST /revoke", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.revokes = append(f.revokes, r.FormValue("token"))
		if f.honorRevoke && r.FormValue("token") == testRefresh {
			f.revoked, f.accessDead = true, true
		}
		f.mu.Unlock()
		w.WriteHeader(400) // already revoked: the server must not care
	})
	mux.HandleFunc("GET /drive/about", f.authed(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		fail := f.aboutFail
		f.mu.Unlock()
		if fail {
			w.WriteHeader(500)
			io.WriteString(w, `{"error":{"message":"Backend Error","errors":[{"reason":"backendError"}]}}`)
			return
		}
		fmt.Fprintf(w, `{"user":{"emailAddress":%q,"displayName":"Owner"}}`, testDriveEmail)
	}))
	mux.HandleFunc("POST /drive/files", f.authed(func(w http.ResponseWriter, r *http.Request) {
		var meta struct {
			Name     string   `json:"name"`
			MimeType string   `json:"mimeType"`
			Parents  []string `json:"parents"`
		}
		_ = json.NewDecoder(r.Body).Decode(&meta)
		f.mu.Lock()
		defer f.mu.Unlock()
		file := f.addLocked(meta.Name, meta.Parents, meta.MimeType == "application/vnd.google-apps.folder", nil)
		f.writeFileLocked(w, file)
	}))
	mux.HandleFunc("GET /drive/files/{id}", f.authed(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		file, ok := f.files[r.PathValue("id")]
		if !ok {
			w.WriteHeader(404)
			io.WriteString(w, `{"error":{"message":"File not found.","errors":[{"reason":"notFound"}]}}`)
			return
		}
		f.writeFileLocked(w, file)
	}))
	start := func(w http.ResponseWriter, r *http.Request, replace string) {
		var meta struct {
			Name    string   `json:"name"`
			Parents []string `json:"parents"`
		}
		_ = json.NewDecoder(r.Body).Decode(&meta)
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.quota {
			w.WriteHeader(403)
			io.WriteString(w, `{"error":{"message":"The user's Drive storage quota has been exceeded.","errors":[{"reason":"storageQuotaExceeded"}]}}`)
			return
		}
		if replace != "" {
			if _, ok := f.files[replace]; !ok {
				w.WriteHeader(404)
				io.WriteString(w, `{"error":{"message":"File not found.","errors":[{"reason":"notFound"}]}}`)
				return
			}
		}
		f.started++
		sid := strconv.Itoa(f.started)
		s := &fakeDriveSession{replace: replace, name: meta.Name}
		if len(meta.Parents) > 0 {
			s.parent = meta.Parents[0]
		}
		f.sessions[sid] = s
		w.Header().Set("Location", f.srv.URL+"/session/"+sid)
		w.WriteHeader(200)
	}
	mux.HandleFunc("POST /upload/files", f.authed(func(w http.ResponseWriter, r *http.Request) { start(w, r, "") }))
	mux.HandleFunc("PATCH /upload/files/{id}", f.authed(func(w http.ResponseWriter, r *http.Request) { start(w, r, r.PathValue("id")) }))
	mux.HandleFunc("PUT /session/{sid}", f.authed(f.put))
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests++
		f.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		f.mu.Lock()
		if f.block != nil {
			select {
			case <-f.block:
			default:
				close(f.block)
			}
		}
		f.mu.Unlock()
		f.srv.Close()
	})
	return f
}

func (f *fakeDrive) authed(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		dead := f.accessDead
		f.mu.Unlock()
		if dead || r.Header.Get("Authorization") != "Bearer "+testAccess {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":{"message":"Invalid Credentials","errors":[{"reason":"authError"}]}}`)
			return
		}
		h(w, r)
	}
}

func (f *fakeDrive) put(w http.ResponseWriter, r *http.Request) {
	f.putStarted <- struct{}{}
	f.mu.Lock()
	block := f.block
	f.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-r.Context().Done():
			return
		case <-time.After(20 * time.Second):
		}
	}
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sessions[r.PathValue("sid")]
	if !ok {
		w.WriteHeader(404)
		return
	}
	cr := r.Header.Get("Content-Range")
	var first, last, total int
	if strings.HasPrefix(cr, "bytes */") {
		fmt.Sscanf(cr, "bytes */%d", &total)
	} else if _, err := fmt.Sscanf(cr, "bytes %d-%d/%d", &first, &last, &total); err != nil || first != len(s.data) || len(body) != last-first+1 {
		w.WriteHeader(400)
		return
	} else {
		s.data = append(s.data, body...)
	}
	if len(s.data) < total {
		if len(s.data) > 0 {
			w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", len(s.data)-1))
		}
		w.WriteHeader(308)
		return
	}
	var file *fakeDriveFile
	if s.replace != "" {
		file = f.files[s.replace]
		file.Data = slices.Clone(s.data)
		f.patched = append(f.patched, file.ID)
	} else {
		var parents []string
		if s.parent != "" {
			parents = []string{s.parent}
		}
		file = f.addLocked(s.name, parents, false, slices.Clone(s.data))
	}
	delete(f.sessions, r.PathValue("sid"))
	f.writeFileLocked(w, file)
}

func (f *fakeDrive) addLocked(name string, parents []string, folder bool, data []byte) *fakeDriveFile {
	f.nextID++
	file := &fakeDriveFile{ID: fmt.Sprintf("file%d", f.nextID), Name: name, Folder: folder, Data: data}
	if len(parents) > 0 {
		file.Parent = parents[0]
	}
	f.files[file.ID] = file
	return file
}

func (f *fakeDrive) writeFileLocked(w http.ResponseWriter, file *fakeDriveFile) {
	out := map[string]any{"id": file.ID, "name": file.Name, "trashed": file.Trashed,
		"webViewLink": "https://drive.example/" + file.ID}
	if !file.Folder {
		sum := md5.Sum(file.Data)
		m := hex.EncodeToString(sum[:])
		if f.badMD5[file.Name] {
			m = "0123456789abcdef0123456789abcdef"
		}
		out["size"] = strconv.Itoa(len(file.Data))
		out["md5Checksum"] = m
	}
	_ = json.NewEncoder(w).Encode(out)
}

func (f *fakeDrive) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f.mu.Lock()
	defer f.mu.Unlock()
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
		ch, ok := f.challenges[code]
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if !ok || f.usedCodes[code] || base64.RawURLEncoding.EncodeToString(sum[:]) != ch {
			fail(400, "invalid_grant", "Bad Request")
			return
		}
		f.usedCodes[code] = true
		f.redirect = r.Form.Get("redirect_uri")
		scope := gdrive.Scope
		if f.scope != "" {
			scope = f.scope
		}
		fmt.Fprintf(w, `{"access_token":%q,"refresh_token":%q,"scope":%q}`, testAccess, testRefresh, scope)
	case "refresh_token":
		if f.revoked || r.Form.Get("refresh_token") != testRefresh {
			fail(400, "invalid_grant", "Token has been expired or revoked.")
			return
		}
		fmt.Fprintf(w, `{"access_token":%q}`, testAccess)
	default:
		fail(400, "unsupported_grant_type", "")
	}
}

func (f *fakeDrive) client() *gdrive.Client {
	u := f.srv.URL
	return &gdrive.Client{
		EP:    gdrive.Endpoints{Auth: u + "/auth", Token: u + "/token", Revoke: u + "/revoke", API: u + "/drive", Upload: u + "/upload"},
		Sleep: func(time.Duration) {},
	}
}

// find returns the files (not folders) named name in parent; parent "*"
// means anywhere.
func (f *fakeDrive) find(name, parent string) []fakeDriveFile {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeDriveFile
	for _, file := range f.files {
		if file.Name == name && (parent == "*" || file.Parent == parent) {
			out = append(out, *file)
		}
	}
	slices.SortFunc(out, func(a, b fakeDriveFile) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// folders returns the folders in parent.
func (f *fakeDrive) folders(parent string) []fakeDriveFile {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeDriveFile
	for _, file := range f.files {
		if file.Folder && file.Parent == parent {
			out = append(out, *file)
		}
	}
	return out
}

// requestCount is the number of requests served so far.
func (f *fakeDrive) requestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests
}

func (f *fakeDrive) countFolders() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, file := range f.files {
		if file.Folder {
			n++
		}
	}
	return n
}

func (f *fakeDrive) trash(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files[id].Trashed = true
}

func driveEnv(t *testing.T, f *fakeDrive) *testEnv {
	t.Helper()
	return newEnvWith(t, func(c *Config) {
		b, err := secrets.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		c.Secrets = b
		if f != nil {
			c.Drive = f.client()
		}
	})
}

func (e *testEnv) setDriveClient(t *testing.T) {
	t.Helper()
	if code, b := e.do(t, "PUT", "/api/gdrive/client", map[string]string{"clientId": testClientID, "clientSecret": testClientSecret}); code != 204 {
		t.Fatalf("put client: %d %s", code, b)
	}
}

// seedDriveToken stores the client and a connected token directly.
func (e *testEnv) seedDriveToken(t *testing.T) {
	t.Helper()
	e.setDriveClient(t)
	ctx := context.Background()
	sealed, err := e.srv.cfg.Secrets.Seal([]byte(`{"refreshToken":"` + testRefresh + `","scope":"s"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.PutCredential(ctx, "gdrive-token", sealed); err != nil {
		t.Fatal(err)
	}
	_ = e.st.PutSetting(ctx, "gdrive.account", testDriveEmail)
}

type driveStatus struct {
	ClientSet  bool   `json:"clientSet"`
	ClientID   string `json:"clientId"`
	Connected  bool   `json:"connected"`
	Account    string `json:"account"`
	FolderID   string `json:"folderId"`
	FolderName string `json:"folderName"`
	FolderURL  string `json:"folderUrl"`
	Auto       bool   `json:"auto"`
}

func (e *testEnv) driveStatus(t *testing.T) (driveStatus, string) {
	t.Helper()
	code, body := e.do(t, "GET", "/api/gdrive", nil)
	if code != 200 {
		t.Fatalf("status: %d %s", code, body)
	}
	var s driveStatus
	if err := json.Unmarshal(body, &s); err != nil {
		t.Fatal(err)
	}
	return s, string(body)
}

// setDriveFolder creates the "OpenACE" folder through the route and returns
// its Drive ID.
func (e *testEnv) setDriveFolder(t *testing.T) string {
	t.Helper()
	code, body := e.do(t, "PUT", "/api/gdrive/folder", map[string]string{"name": "OpenACE"})
	if code != 200 {
		t.Fatalf("folder: %d %s", code, body)
	}
	var s driveStatus
	if err := json.Unmarshal(body, &s); err != nil || s.FolderID == "" {
		t.Fatalf("folder status %s", body)
	}
	return s.FolderID
}

// driveConnect asks for an auth URL with the given Host header and returns
// the URL's query.
func (e *testEnv) driveConnect(t *testing.T, host string) url.Values {
	t.Helper()
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/gdrive/connect", nil)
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

func (e *testEnv) driveCallback(t *testing.T, q url.Values) (int, string, string) {
	t.Helper()
	res, err := http.Get(e.ts.URL + "/api/gdrive/callback?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header.Get("Content-Type"), string(body)
}

func TestDriveDisabled503(t *testing.T) {
	e := driveEnv(t, nil)
	for _, r := range [][2]string{{"GET", "/api/gdrive"}, {"POST", "/api/gdrive/connect"}, {"GET", "/api/gdrive/callback"},
		{"GET", "/api/productions/x/gdrive"}, {"POST", "/api/productions/x/gdrive"}} {
		code, body := e.do(t, r[0], r[1], nil)
		if code != 503 || !strings.Contains(string(body), "Google Drive is not active") {
			t.Fatalf("%v: %d %s", r, code, body)
		}
	}
}

func TestDriveClientValidation(t *testing.T) {
	f := newFakeDrive(t)
	e := driveEnv(t, f)
	for _, body := range []map[string]string{
		{"clientId": "", "clientSecret": "x"},
		{"clientId": testClientID, "clientSecret": ""},
		{"clientId": " " + testClientID, "clientSecret": "x"},
		{"clientId": testClientID, "clientSecret": "x\n"},
		{"clientId": "123.example.com", "clientSecret": "x"},
		{"clientId": ".apps.googleusercontent.com", "clientSecret": "x"},
	} {
		if code, b := e.do(t, "PUT", "/api/gdrive/client", body); code != 400 {
			t.Fatalf("%v: %d %s", body, code, b)
		}
	}
	if code, b := e.do(t, "POST", "/api/gdrive/connect", nil); code != 409 || !strings.Contains(string(b), "Set the Google Drive OAuth client first") {
		t.Fatalf("connect without client: %d %s", code, b)
	}
	e.setDriveClient(t)
	s, body := e.driveStatus(t)
	if !s.ClientSet || s.ClientID != testClientID || s.Connected || strings.Contains(body, testClientSecret) {
		t.Fatalf("status %s", body)
	}
	raw, _, err := e.st.GetCredential(context.Background(), "gdrive-client")
	if err != nil || strings.Contains(string(raw), testClientSecret) {
		t.Fatalf("client stored in the clear: %v", err)
	}
	// Not among the ordinary credentials.
	if _, list := e.do(t, "GET", "/api/credentials", nil); strings.Contains(string(list), "gdrive") {
		t.Fatalf("credentials list %s", list)
	}
	// Replacing the client drops the connection; deleting it too.
	e.seedDriveToken(t)
	if s, _ := e.driveStatus(t); !s.Connected || s.Account != testDriveEmail {
		t.Fatalf("seeded %+v", s)
	}
	e.setDriveClient(t)
	if s, _ := e.driveStatus(t); s.Connected || s.Account != "" || !s.ClientSet {
		t.Fatalf("after replace %+v", s)
	}
	e.seedDriveToken(t)
	if code, _ := e.do(t, "DELETE", "/api/gdrive/client", nil); code != 204 {
		t.Fatal(code)
	}
	if s, _ := e.driveStatus(t); s.ClientSet || s.Connected || s.ClientID != "" {
		t.Fatalf("after delete %+v", s)
	}
}

func TestDriveConnectFlow(t *testing.T) {
	f := newFakeDrive(t)
	e := driveEnv(t, f)
	logs := captureLog(t)
	e.setDriveClient(t)
	ch, cancel := e.srv.events.subscribe()
	defer cancel()

	port := e.ts.Listener.Addr().(*net.TCPAddr).Port
	q := e.driveConnect(t, fmt.Sprintf("localhost:%d", port))
	wantRedirect := fmt.Sprintf("http://127.0.0.1:%d/api/gdrive/callback", port)
	if q.Get("redirect_uri") != wantRedirect || q.Get("client_id") != testClientID || q.Get("state") == "" ||
		q.Get("scope") != gdrive.Scope || !strings.HasSuffix(q.Get("scope"), "/drive.file") ||
		q.Get("code_challenge_method") != "S256" || q.Get("access_type") != "offline" {
		t.Fatalf("auth url query %v", q)
	}
	f.mu.Lock()
	f.challenges[testCode] = q.Get("code_challenge")
	f.mu.Unlock()

	cb := url.Values{"state": {q.Get("state")}, "code": {testCode}}
	code, ct, page := e.driveCallback(t, cb)
	if code != 200 || ct != "text/html; charset=utf-8" || !strings.Contains(page, "Google Drive is connected as "+testDriveEmail) ||
		!strings.Contains(page, `<html lang="en">`) || !strings.Contains(page, "<title>OpenACE · Google Drive</title>") {
		t.Fatalf("callback %d %q %s", code, ct, page)
	}
	if f.redirect != wantRedirect {
		t.Fatalf("exchange redirect %q", f.redirect)
	}
	raw, _, err := e.st.GetCredential(context.Background(), "gdrive-token")
	if err != nil || strings.Contains(string(raw), testRefresh) {
		t.Fatalf("token stored in the clear: %v", err)
	}
	s, body := e.driveStatus(t)
	if !s.Connected || s.Account != testDriveEmail {
		t.Fatalf("status %s", body)
	}
	if !waitEvent(ch, "gdrive", func(d json.RawMessage) bool { return strings.Contains(string(d), `"connected":true`) }) {
		t.Fatal("no gdrive event")
	}
	// The same state again: refused.
	if code, _, page := e.driveCallback(t, cb); code != 400 || !strings.Contains(page, "Unknown or expired sign-in state") {
		t.Fatalf("replay %d %s", code, page)
	}
	if l := logs.String(); strings.Contains(l, testRefresh) || strings.Contains(l, testAccess) || strings.Contains(l, testCode) {
		t.Fatalf("log leaks: %s", l)
	}
	// The YouTube connection is untouched.
	if _, _, err := e.st.GetCredential(context.Background(), "youtube-token"); err != store.ErrNotFound {
		t.Fatalf("youtube token: %v", err)
	}
}

func TestDriveCallbackMissingScope(t *testing.T) {
	f := newFakeDrive(t)
	f.scope = "https://www.googleapis.com/auth/drive.metadata.readonly"
	e := driveEnv(t, f)
	e.setDriveClient(t)
	q := e.driveConnect(t, "")
	f.mu.Lock()
	f.challenges[testCode] = q.Get("code_challenge")
	f.mu.Unlock()
	code, _, page := e.driveCallback(t, url.Values{"state": {q.Get("state")}, "code": {testCode}})
	if code != 400 || !strings.Contains(page, "Google Drive permission was not granted. Connect again and allow access to files OpenACE creates.") {
		t.Fatalf("%d %s", code, page)
	}
	if _, _, err := e.st.GetCredential(context.Background(), "gdrive-token"); err != store.ErrNotFound {
		t.Fatalf("token stored: %v", err)
	}
	if s, _ := e.driveStatus(t); s.Connected || s.Account != "" {
		t.Fatalf("status %+v", s)
	}
	f.mu.Lock()
	revokes := slices.Clone(f.revokes)
	f.mu.Unlock()
	if len(revokes) != 1 || revokes[0] != testRefresh {
		t.Fatalf("revokes %v", revokes)
	}
}

// A token whose account cannot be read is handed back, not dropped.
func TestDriveCallbackAboutFails(t *testing.T) {
	f := newFakeDrive(t)
	f.aboutFail = true
	e := driveEnv(t, f)
	e.setDriveClient(t)
	q := e.driveConnect(t, "")
	f.mu.Lock()
	f.challenges[testCode] = q.Get("code_challenge")
	f.mu.Unlock()
	code, _, page := e.driveCallback(t, url.Values{"state": {q.Get("state")}, "code": {testCode}})
	if code != 400 || !strings.Contains(page, "Could not read the Google account") || strings.Contains(page, testAccess) {
		t.Fatalf("%d %s", code, page)
	}
	if _, _, err := e.st.GetCredential(context.Background(), "gdrive-token"); err != store.ErrNotFound {
		t.Fatalf("token stored: %v", err)
	}
	f.mu.Lock()
	revokes := slices.Clone(f.revokes)
	f.mu.Unlock()
	if len(revokes) != 1 || revokes[0] != testRefresh {
		t.Fatalf("revokes %v", revokes)
	}
}

func TestDriveFolderAndAuto(t *testing.T) {
	f := newFakeDrive(t)
	e := driveEnv(t, f)
	if code, b := e.do(t, "PUT", "/api/gdrive/folder", map[string]string{"name": "OpenACE"}); code != 409 {
		t.Fatalf("folder without client: %d %s", code, b)
	}
	e.seedDriveToken(t)
	for _, name := range []string{"", "   ", strings.Repeat("x", 201)} {
		if code, b := e.do(t, "PUT", "/api/gdrive/folder", map[string]string{"name": name}); code != 400 {
			t.Fatalf("name %q: %d %s", name, code, b)
		}
	}
	id := e.setDriveFolder(t)
	top := f.folders("")
	if len(top) != 1 || top[0].ID != id || top[0].Name != "OpenACE" {
		t.Fatalf("drive folders %+v", top)
	}
	s, body := e.driveStatus(t)
	if s.FolderID != id || s.FolderName != "OpenACE" || s.FolderURL != "https://drive.example/"+id || s.Auto {
		t.Fatalf("status %s", body)
	}

	ctx := context.Background()
	var done []string
	for _, status := range []string{"done", "done", "active"} {
		p, err := e.st.CreateProduction(ctx, store.Production{Title: "P", Language: "en", Status: status})
		if err != nil {
			t.Fatal(err)
		}
		if status == "done" {
			done = append(done, p.ID)
		}
	}
	code, b := e.do(t, "PUT", "/api/gdrive/auto", map[string]bool{"enabled": true})
	if code != 200 || !strings.Contains(string(b), `"auto":true`) {
		t.Fatalf("auto: %d %s", code, b)
	}
	raw, _ := e.st.GetSetting(ctx, "gdrive.autoSkip")
	var skip []string
	if err := json.Unmarshal([]byte(raw), &skip); err != nil {
		t.Fatalf("autoSkip %q", raw)
	}
	slices.Sort(skip)
	slices.Sort(done)
	if !slices.Equal(skip, done) {
		t.Fatalf("autoSkip %v, want %v", skip, done)
	}
	if v, _ := e.st.GetSetting(ctx, "gdrive.auto"); v != "1" {
		t.Fatalf("gdrive.auto %q", v)
	}
	if code, b := e.do(t, "PUT", "/api/gdrive/auto", map[string]bool{"enabled": false}); code != 200 || !strings.Contains(string(b), `"auto":false`) {
		t.Fatalf("auto off: %d %s", code, b)
	}
}

func TestDriveDisconnect(t *testing.T) {
	f := newFakeDrive(t)
	e := driveEnv(t, f)
	e.seedDriveToken(t)
	id := e.setDriveFolder(t)
	if code, b := e.do(t, "POST", "/api/gdrive/disconnect", nil); code != 204 {
		t.Fatalf("disconnect %d %s", code, b)
	}
	f.mu.Lock()
	revokes := slices.Clone(f.revokes)
	f.mu.Unlock()
	if len(revokes) != 1 || revokes[0] != testRefresh {
		t.Fatalf("revokes %v", revokes)
	}
	if _, _, err := e.st.GetCredential(context.Background(), "gdrive-token"); err != store.ErrNotFound {
		t.Fatalf("token kept: %v", err)
	}
	s, body := e.driveStatus(t)
	if s.Connected || s.Account != "" || !s.ClientSet || s.FolderID != id || s.FolderName != "OpenACE" || s.FolderURL == "" {
		t.Fatalf("after disconnect %s", body)
	}
	if v, _ := e.st.GetSetting(context.Background(), "gdrive.account"); v != "" {
		t.Fatalf("account kept %q", v)
	}
}
