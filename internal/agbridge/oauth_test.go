package agbridge

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRefreshTokensRotation(t *testing.T) {
	var body string
	var status int
	var gotForm url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		gotForm = r.PostForm
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	b, err := Start(context.Background(), Options{Home: filepath.Join(t.TempDir(), "ab"), Sealer: fakeSealer{}, tokenURL: srv.URL, manifestURL: offlineURL})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ctx := context.Background()

	status, body = 200, `{"access_token":"a2","refresh_token":"r2","expires_in":120}`
	tk, err := b.refreshTokens(ctx, "r1")
	if err != nil || tk.Access != "a2" || tk.Refresh != "r2" {
		t.Fatalf("rotation: %+v %v", tk, err)
	}
	if gotForm.Get("grant_type") != "refresh_token" || gotForm.Get("refresh_token") != "r1" || gotForm.Get("client_secret") != clientSecret {
		t.Errorf("form = %v", gotForm)
	}
	if d := time.Until(tk.Expiry); d < 100*time.Second || d > 121*time.Second {
		t.Errorf("expiry in %v", d)
	}

	status, body = 200, `{"access_token":"a3"}`
	tk, err = b.refreshTokens(ctx, "r1")
	if err != nil || tk.Refresh != "r1" {
		t.Fatalf("no rotation: %+v %v", tk, err)
	}
	if d := time.Until(tk.Expiry); d < 3590*time.Second || d > 3601*time.Second {
		t.Errorf("default expiry in %v", d)
	}

	status, body = 400, `{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`
	if _, err = b.refreshTokens(ctx, "r1"); !errors.Is(err, errNeedsSignIn) {
		t.Errorf("invalid_grant: %v", err)
	}
	status, body = 503, `upstream busy`
	if _, err = b.refreshTokens(ctx, "r1"); err == nil || errors.Is(err, errNeedsSignIn) {
		t.Errorf("503: %v", err)
	}
}

func TestLoginErrorsHaveNoTokens(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":"bad","error_description":"code secret-code refresh secret-refresh"}`)
	}))
	defer srv.Close()
	b, err := Start(context.Background(), Options{Home: filepath.Join(t.TempDir(), "ab"), Sealer: fakeSealer{}, tokenURL: srv.URL, manifestURL: offlineURL})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	_, e1 := b.exchangeCode(context.Background(), "secret-code", "v")
	_, e2 := b.refreshTokens(context.Background(), "secret-refresh")
	for _, e := range []error{e1, e2} {
		if e == nil {
			t.Fatal("expected error")
		}
		if s := e.Error(); strings.Contains(s, "secret-code") || strings.Contains(s, "secret-refresh") || strings.Contains(s, clientSecret) {
			t.Errorf("error leaks: %q", s)
		}
	}
}

func TestClientSecretNotLiteral(t *testing.T) {
	full := strings.Join(clientSecretParts[:], "")
	if full != clientSecret || len(clientSecretParts) < 2 {
		t.Fatal("secret is not assembled from pieces")
	}
	src, err := os.ReadFile("oauth.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), full) {
		t.Error("oauth.go holds the client secret as one literal")
	}
}

func TestAuthorizeURLParams(t *testing.T) {
	f := newLoginFixture(t)
	st := f.start(t, "")
	u, err := url.Parse(st.AuthURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	want := map[string]string{
		"client_id":             clientID,
		"redirect_uri":          "http://127.0.0.1:51121/oauth-callback",
		"response_type":         "code",
		"access_type":           "offline",
		"prompt":                "consent",
		"code_challenge_method": "S256",
	}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
	if got := strings.Fields(q.Get("scope")); len(got) != 6 || !strings.Contains(q.Get("scope"), "https://www.googleapis.com/auth/aicode") {
		t.Errorf("scope = %v", got)
	}
	f.b.loginMu.Lock()
	verifier := f.b.login.verifier
	f.b.loginMu.Unlock()
	sum := sha256.Sum256([]byte(verifier))
	if q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(sum[:]) {
		t.Error("code_challenge does not match the verifier")
	}
	if len(q.Get("state")) < 20 {
		t.Errorf("state = %q", q.Get("state"))
	}
}
