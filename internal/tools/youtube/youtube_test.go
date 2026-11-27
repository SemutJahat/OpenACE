package youtube

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

var testApp = App{ClientID: "cid", ClientSecret: "csecret"}

func newClient(srv *httptest.Server) (*Client, *[]time.Duration) {
	var sleeps []time.Duration
	return &Client{
		HTTP:  srv.Client(),
		EP:    Endpoints{Auth: srv.URL + "/auth", Token: srv.URL + "/token", Revoke: srv.URL + "/revoke", API: srv.URL + "/api", Upload: srv.URL + "/upload"},
		Sleep: func(d time.Duration) { sleeps = append(sleeps, d) },
	}, &sleeps
}

func TestAuthURL(t *testing.T) {
	c := &Client{EP: Google}
	raw := c.AuthURL(testApp, "http://127.0.0.1:8080/api/youtube/callback", "st", "ch")
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme+"://"+u.Host+u.Path != Google.Auth {
		t.Fatalf("base = %s", raw)
	}
	q := u.Query()
	want := map[string]string{
		"client_id": "cid", "redirect_uri": "http://127.0.0.1:8080/api/youtube/callback", "response_type": "code",
		"scope": Scope, "access_type": "offline", "prompt": "consent", "state": "st",
		"code_challenge": "ch", "code_challenge_method": "S256",
	}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
	if !strings.Contains(q.Get("scope"), "youtube.upload") || !strings.Contains(q.Get("scope"), "youtube.readonly") {
		t.Error("scope")
	}
}

func TestPKCE(t *testing.T) {
	v, ch, err := NewPKCE()
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 64 {
		t.Fatalf("verifier len %d", len(v))
	}
	sum := sha256.Sum256([]byte(v))
	if ch != base64.RawURLEncoding.EncodeToString(sum[:]) || strings.Contains(ch, "=") {
		t.Fatalf("challenge %q", ch)
	}
	v2, _, _ := NewPKCE()
	if v == v2 {
		t.Fatal("verifier not random")
	}
	s, err := NewState()
	if err != nil {
		t.Fatal(err)
	}
	if b, err := base64.RawURLEncoding.DecodeString(s); err != nil || len(b) != 32 {
		t.Fatalf("state %q", s)
	}
}

func TestExchange(t *testing.T) {
	var form url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		form = r.PostForm
		fmt.Fprint(w, `{"access_token":"acc","refresh_token":"ref","scope":"s1 s2","expires_in":3600}`)
	}))
	defer srv.Close()
	c, _ := newClient(srv)
	ref, acc, scope, err := c.Exchange(context.Background(), testApp, "thecode", "ver", "http://127.0.0.1/cb")
	if err != nil {
		t.Fatal(err)
	}
	if ref != "ref" || acc != "acc" || scope != "s1 s2" {
		t.Fatalf("%q %q %q", ref, acc, scope)
	}
	for k, v := range map[string]string{
		"code": "thecode", "code_verifier": "ver", "grant_type": "authorization_code",
		"client_id": "cid", "client_secret": "csecret", "redirect_uri": "http://127.0.0.1/cb",
	} {
		if form.Get(k) != v {
			t.Errorf("%s = %q", k, form.Get(k))
		}
	}
}

func TestAccess(t *testing.T) {
	var form url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		form = r.PostForm
		fmt.Fprint(w, `{"access_token":"acc2"}`)
	}))
	defer srv.Close()
	c, _ := newClient(srv)
	a, err := c.Access(context.Background(), testApp, "ref")
	if err != nil || a != "acc2" {
		t.Fatal(a, err)
	}
	if form.Get("grant_type") != "refresh_token" || form.Get("refresh_token") != "ref" {
		t.Fatal(form)
	}
}

func TestAccessRevoked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`)
	}))
	defer srv.Close()
	c, _ := newClient(srv)
	if _, err := c.Access(context.Background(), testApp, "ref"); !errors.Is(err, ErrRevoked) {
		t.Fatalf("err = %v", err)
	}
}

func TestChannel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/channels" || r.URL.Query().Get("mine") != "true" || r.URL.Query().Get("part") != "snippet" {
			t.Errorf("url %s", r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Error("auth header")
		}
		fmt.Fprint(w, `{"items":[{"id":"UC1","snippet":{"title":"Kanal Saya"}}]}`)
	}))
	defer srv.Close()
	c, _ := newClient(srv)
	id, title, err := c.Channel(context.Background(), "tok")
	if err != nil || id != "UC1" || title != "Kanal Saya" {
		t.Fatal(id, title, err)
	}
}

func TestChannelNone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"pageInfo":{"totalResults":0}}`)
	}))
	defer srv.Close()
	c, _ := newClient(srv)
	if _, _, err := c.Channel(context.Background(), "tok"); !errors.Is(err, ErrNoChannel) {
		t.Fatalf("err = %v", err)
	}
	if ErrNoChannel.Error() != "this Google account has no YouTube channel yet" {
		t.Fatal(ErrNoChannel)
	}
}

func TestRevoke(t *testing.T) {
	var tok string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		tok = r.PostForm.Get("token")
	}))
	defer srv.Close()
	c, _ := newClient(srv)
	if err := c.Revoke(context.Background(), "ref"); err != nil || tok != "ref" {
		t.Fatal(tok, err)
	}
}

// fakeUpload is a fake resumable-upload server.
type fakeUpload struct {
	mu       sync.Mutex
	srv      *httptest.Server
	data     []byte
	meta     map[string]any
	startHdr http.Header
	puts     int // chunk PUTs (not queries)
	queries  int
	// chunkHook may return a status to fail the n-th chunk PUT (1-based).
	// It runs after the partial store hook.
	chunkHook func(n int, start int64, body []byte, f *fakeUpload) int
	tokens    []string
	startHook func(n int) int
	starts    int
}

func newFakeUpload(t *testing.T) *fakeUpload {
	f := &fakeUpload{}
	f.srv = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeUpload) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokens = append(f.tokens, r.Header.Get("Authorization"))
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/upload":
		f.starts++
		if f.startHook != nil {
			if st := f.startHook(f.starts); st != 0 {
				w.WriteHeader(st)
				fmt.Fprint(w, `{"error":{"errors":[{"reason":"authError"}],"message":"bad"}}`)
				return
			}
		}
		f.startHdr = r.Header.Clone()
		f.startHdr.Set("X-Query", r.URL.RawQuery)
		json.NewDecoder(r.Body).Decode(&f.meta)
		w.Header().Set("Location", f.srv.URL+"/session/abc")
	case r.Method == http.MethodPut && r.URL.Path == "/session/abc":
		cr := r.Header.Get("Content-Range")
		body := new(bytes.Buffer)
		body.ReadFrom(r.Body)
		if strings.HasPrefix(cr, "bytes */") {
			f.queries++
			total, _ := strconv.ParseInt(strings.TrimPrefix(cr, "bytes */"), 10, 64)
			f.reply(w, total)
			return
		}
		var s, e, total int64
		if _, err := fmt.Sscanf(cr, "bytes %d-%d/%d", &s, &e, &total); err != nil {
			w.WriteHeader(400)
			return
		}
		if int64(body.Len()) != e-s+1 || r.ContentLength != e-s+1 {
			w.WriteHeader(400)
			return
		}
		if s != int64(len(f.data)) {
			w.WriteHeader(400) // out of order / re-sent bytes
			fmt.Fprint(w, `{"error":{"errors":[{"reason":"badOffset"}],"message":"offset"}}`)
			return
		}
		f.puts++
		if f.chunkHook != nil {
			if st := f.chunkHook(f.puts, s, body.Bytes(), f); st != 0 {
				w.WriteHeader(st)
				return
			}
		}
		f.data = append(f.data, body.Bytes()...)
		f.reply(w, total)
	default:
		w.WriteHeader(404)
	}
}

func (f *fakeUpload) reply(w http.ResponseWriter, total int64) {
	n := int64(len(f.data))
	if n >= total {
		w.WriteHeader(200)
		fmt.Fprint(w, `{"id":"vid123"}`)
		return
	}
	if n > 0 {
		w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", n-1))
	}
	w.WriteHeader(308)
}

func writeFile(t *testing.T, size int) (string, []byte) {
	b := make([]byte, size)
	for i := range b {
		b[i] = byte(i*7 + i/251)
	}
	p := filepath.Join(t.TempDir(), "video.mp4")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p, b
}

func setSmall(t *testing.T, chunk int64) {
	oc, od := ChunkSize, RetryDelays
	ChunkSize = chunk
	t.Cleanup(func() { ChunkSize, RetryDelays = oc, od })
}

func accessFn(tok ...string) func(context.Context) (string, error) {
	i := 0
	return func(context.Context) (string, error) {
		t := tok[min(i, len(tok)-1)]
		i++
		return t, nil
	}
}

func TestUploadChunks(t *testing.T) {
	setSmall(t, 256<<10)
	file, want := writeFile(t, 20<<20)
	f := newFakeUpload(t)
	c, _ := newClient(f.srv)
	var last [2]int64
	calls := 0
	id, err := c.Upload(context.Background(), accessFn("tok"), file, Video{Title: "t", Privacy: "private"}, func(s, tot int64) {
		if s < last[0] {
			t.Errorf("progress went backwards %d < %d", s, last[0])
		}
		last = [2]int64{s, tot}
		calls++
	})
	if err != nil || id != "vid123" {
		t.Fatal(id, err)
	}
	if !bytes.Equal(f.data, want) {
		t.Fatal("received bytes differ")
	}
	if f.puts != 80 || f.queries != 0 {
		t.Fatalf("puts=%d queries=%d", f.puts, f.queries)
	}
	if last != [2]int64{20 << 20, 20 << 20} || calls == 0 {
		t.Fatalf("progress %v", last)
	}
	h := f.startHdr
	if h.Get("X-Upload-Content-Type") != "video/mp4" || h.Get("X-Upload-Content-Length") != strconv.Itoa(20<<20) ||
		h.Get("Authorization") != "Bearer tok" || h.Get("Content-Type") != "application/json; charset=UTF-8" {
		t.Fatalf("start headers %v", h)
	}
	q, _ := url.ParseQuery(h.Get("X-Query"))
	if q.Get("uploadType") != "resumable" || q.Get("part") != "snippet,status" {
		t.Fatalf("query %v", q)
	}
}

// A video truncated after the upload has begun (and after Stat) is refused
// instead of sending a short chunk under a full Content-Range.
func TestUploadFileShrinks(t *testing.T) {
	setSmall(t, 100)
	file, _ := writeFile(t, 350)
	f := newFakeUpload(t)
	f.chunkHook = func(n int, start int64, body []byte, f *fakeUpload) int {
		if n == 1 {
			if err := os.Truncate(file, 150); err != nil {
				t.Error(err)
			}
		}
		return 0
	}
	c, _ := newClient(f.srv)
	_, err := c.Upload(context.Background(), accessFn("tok"), file, Video{Title: "t"}, nil)
	if err == nil || !strings.Contains(err.Error(), "youtube: the video file changed during upload") {
		t.Fatalf("err %v", err)
	}
	if f.puts != 1 {
		t.Fatalf("puts=%d", f.puts)
	}
}

func TestUploadResumesAfter503(t *testing.T) {
	setSmall(t, 100)
	file, want := writeFile(t, 350)
	f := newFakeUpload(t)
	var starts []int64
	f.chunkHook = func(n int, start int64, body []byte, f *fakeUpload) int {
		starts = append(starts, start)
		if n == 2 {
			// server stored 40 bytes of the second chunk, then failed.
			f.data = append(f.data, body[:40]...)
			return 503
		}
		return 0
	}
	c, sleeps := newClient(f.srv)
	id, err := c.Upload(context.Background(), accessFn("tok"), file, Video{Title: "t"}, nil)
	if err != nil || id != "vid123" {
		t.Fatal(id, err)
	}
	if !bytes.Equal(f.data, want) {
		t.Fatal("bytes differ (duplicated or missing)")
	}
	if f.queries != 1 {
		t.Fatalf("queries = %d", f.queries)
	}
	// chunk starts: 0, 100 (fails), then resume at 140, 240, 340.
	wantStarts := []int64{0, 100, 140, 240, 340}
	if fmt.Sprint(starts) != fmt.Sprint(wantStarts) {
		t.Fatalf("starts = %v, want %v", starts, wantStarts)
	}
	if len(*sleeps) != 1 || (*sleeps)[0] != time.Second {
		t.Fatalf("sleeps = %v", *sleeps)
	}
}

func TestUploadResumeFromNothingStored(t *testing.T) {
	setSmall(t, 100)
	file, want := writeFile(t, 150)
	f := newFakeUpload(t)
	f.chunkHook = func(n int, start int64, body []byte, f *fakeUpload) int {
		if n == 1 {
			return 500 // nothing stored; query answers 308 without Range
		}
		return 0
	}
	c, _ := newClient(f.srv)
	id, err := c.Upload(context.Background(), accessFn("tok"), file, Video{Title: "t"}, nil)
	if err != nil || id != "vid123" || !bytes.Equal(f.data, want) {
		t.Fatal(id, err)
	}
}

func TestUploadGivesUpAfterRetries(t *testing.T) {
	setSmall(t, 100)
	file, _ := writeFile(t, 250)
	f := newFakeUpload(t)
	f.chunkHook = func(n int, start int64, body []byte, f *fakeUpload) int {
		if n >= 2 {
			return 503
		}
		return 0
	}
	c, sleeps := newClient(f.srv)
	_, err := c.Upload(context.Background(), accessFn("tok"), file, Video{Title: "t"}, nil)
	if err == nil {
		t.Fatal("expected error")
	}
	want := []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}
	if fmt.Sprint(*sleeps) != fmt.Sprint(want) {
		t.Fatalf("sleeps = %v", *sleeps)
	}
}

func TestUploadRetriesNetworkError(t *testing.T) {
	setSmall(t, 100)
	file, want := writeFile(t, 250)
	f := newFakeUpload(t)
	f.chunkHook = func(n int, start int64, body []byte, f *fakeUpload) int {
		if n == 2 {
			f.srv.CloseClientConnections() // connection dies mid-request
			return 500
		}
		return 0
	}
	c, _ := newClient(f.srv)
	id, err := c.Upload(context.Background(), accessFn("tok"), file, Video{Title: "t"}, nil)
	if err != nil || id != "vid123" || !bytes.Equal(f.data, want) {
		t.Fatal(id, err)
	}
}

func TestUploadRefreshOn401(t *testing.T) {
	setSmall(t, 100)
	file, want := writeFile(t, 250)
	f := newFakeUpload(t)
	f.chunkHook = func(n int, start int64, body []byte, f *fakeUpload) int {
		if n == 2 {
			return 401
		}
		return 0
	}
	c, _ := newClient(f.srv)
	id, err := c.Upload(context.Background(), accessFn("old", "new"), file, Video{Title: "t"}, nil)
	if err != nil || id != "vid123" || !bytes.Equal(f.data, want) {
		t.Fatal(id, err)
	}
	if got := f.tokens[len(f.tokens)-1]; got != "Bearer new" {
		t.Fatalf("last token %q", got)
	}
}

func TestUploadSecond401Fails(t *testing.T) {
	setSmall(t, 100)
	file, _ := writeFile(t, 250)
	f := newFakeUpload(t)
	f.chunkHook = func(n int, start int64, body []byte, f *fakeUpload) int { return 401 }
	c, _ := newClient(f.srv)
	_, err := c.Upload(context.Background(), accessFn("old", "new"), file, Video{Title: "t"}, nil)
	if err == nil || strings.Contains(err.Error(), "old") || strings.Contains(err.Error(), "new") {
		t.Fatal(err)
	}
}

func TestUploadRevokedOn401Refresh(t *testing.T) {
	setSmall(t, 100)
	file, _ := writeFile(t, 250)
	f := newFakeUpload(t)
	f.startHook = func(n int) int { return 401 }
	c, _ := newClient(f.srv)
	calls := 0
	_, err := c.Upload(context.Background(), func(context.Context) (string, error) {
		calls++
		if calls > 1 {
			return "", ErrRevoked
		}
		return "old", nil
	}, file, Video{Title: "t"}, nil)
	if !errors.Is(err, ErrRevoked) {
		t.Fatal(err)
	}
}

func TestUploadMetadata(t *testing.T) {
	file, _ := writeFile(t, 10)
	f := newFakeUpload(t)
	c, _ := newClient(f.srv)
	_, err := c.Upload(context.Background(), accessFn("tok"), file, Video{
		Title: "Judul", Description: "Isi", Tags: []string{"a", "b"}, CategoryID: "22",
		Language: "id", Privacy: "unlisted", MadeForKids: true, Synthetic: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(f.meta)
	want := `{"snippet":{"categoryId":"22","defaultLanguage":"id","description":"Isi","tags":["a","b"],"title":"Judul"},"status":{"containsSyntheticMedia":true,"privacyStatus":"unlisted","selfDeclaredMadeForKids":true}}`
	if string(b) != want {
		t.Fatalf("meta = %s", b)
	}
}

func TestErrorsHideToken(t *testing.T) {
	file, _ := writeFile(t, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		// A hostile/odd server echoing the token back must still not leak it.
		fmt.Fprintf(w, `{"error":{"errors":[{"reason":"quotaExceeded"}],"message":"quota for %s"}}`, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	}))
	defer srv.Close()
	c, _ := newClient(srv)
	_, err := c.Upload(context.Background(), accessFn("SECRET-TOKEN"), file, Video{Title: "t"}, nil)
	if err == nil || !strings.HasPrefix(err.Error(), "youtube: quotaExceeded: ") || strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("err = %v", err)
	}
	_, _, err = c.Channel(context.Background(), "SECRET-TOKEN")
	if err == nil || strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("channel err = %v", err)
	}
}

func TestUploadContextCancel(t *testing.T) {
	setSmall(t, 100)
	file, _ := writeFile(t, 250)
	f := newFakeUpload(t)
	ctx, cancel := context.WithCancel(context.Background())
	f.chunkHook = func(n int, start int64, body []byte, f *fakeUpload) int {
		cancel()
		return 503
	}
	c, _ := newClient(f.srv)
	_, err := c.Upload(ctx, accessFn("tok"), file, Video{Title: "t"}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
