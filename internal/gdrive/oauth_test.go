package gdrive

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func newClient(ts *httptest.Server) *Client {
	return &Client{EP: Endpoints{Auth: ts.URL + "/auth", Token: ts.URL + "/token", Revoke: ts.URL + "/revoke", API: ts.URL + "/drive/v3", Upload: ts.URL + "/upload/drive/v3"}}
}

func TestAuthURL(t *testing.T) {
	c := &Client{EP: Google}
	u, err := url.Parse(c.AuthURL(App{ClientID: "cid"}, "http://127.0.0.1:1/cb", "st", "chal"))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	want := map[string]string{
		"client_id": "cid", "redirect_uri": "http://127.0.0.1:1/cb", "response_type": "code",
		"scope": Scope, "access_type": "offline", "prompt": "consent", "state": "st",
		"code_challenge": "chal", "code_challenge_method": "S256",
	}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
	if !strings.HasPrefix(u.String(), Google.Auth+"?") {
		t.Errorf("url = %s", u)
	}
}

func TestPKCEAndState(t *testing.T) {
	v, ch, err := NewPKCE()
	if err != nil || len(v) != 64 || ch == "" || ch == v {
		t.Fatalf("pkce %q %q %v", v, ch, err)
	}
	s, err := NewState()
	if err != nil || s == "" {
		t.Fatalf("state %q %v", s, err)
	}
}

func TestExchangeAndAccess(t *testing.T) {
	var forms []url.Values
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		forms = append(forms, r.PostForm)
		switch r.PostForm.Get("grant_type") {
		case "authorization_code":
			if r.PostForm.Get("code") == "norefresh" {
				w.Write([]byte(`{"access_token":"A","scope":"s"}`))
				return
			}
			w.Write([]byte(`{"access_token":"A","refresh_token":"R","scope":"s"}`))
		case "refresh_token":
			if r.PostForm.Get("refresh_token") == "dead" {
				w.WriteHeader(400)
				w.Write([]byte(`{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`))
				return
			}
			w.Write([]byte(`{"access_token":"A2"}`))
		}
	}))
	defer ts.Close()
	c := newClient(ts)
	app := App{ClientID: "cid", ClientSecret: "sec"}
	ctx := context.Background()

	refresh, access, scope, err := c.Exchange(ctx, app, "code1", "ver1", "http://x/cb")
	if err != nil || refresh != "R" || access != "A" || scope != "s" {
		t.Fatalf("exchange: %q %q %q %v", refresh, access, scope, err)
	}
	f := forms[0]
	if f.Get("grant_type") != "authorization_code" || f.Get("code_verifier") != "ver1" || f.Get("code") != "code1" || f.Get("redirect_uri") != "http://x/cb" || f.Get("client_secret") != "sec" {
		t.Errorf("form = %v", f)
	}
	if _, _, _, err := c.Exchange(ctx, app, "norefresh", "v", "r"); err == nil {
		t.Error("expected error without refresh_token")
	}
	got, err := c.Access(ctx, app, "R")
	if err != nil || got != "A2" {
		t.Fatalf("access: %q %v", got, err)
	}
	if _, err := c.Access(ctx, app, "dead"); !errors.Is(err, ErrRevoked) {
		t.Errorf("err = %v, want ErrRevoked", err)
	}
}

func TestAbout(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/drive/v3/about" || r.URL.Query().Get("fields") != "user(emailAddress,displayName)" {
			t.Errorf("request = %s", r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"message":"Invalid Credentials bad-token","errors":[{"reason":"authError"}]}}`))
			return
		}
		w.Write([]byte(`{"user":{"emailAddress":"a@b.c","displayName":"A"}}`))
	}))
	defer ts.Close()
	c := newClient(ts)
	email, name, err := c.About(context.Background(), "good")
	if err != nil || email != "a@b.c" || name != "A" {
		t.Fatalf("about: %q %q %v", email, name, err)
	}
	_, _, err = c.About(context.Background(), "bad-token")
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "bad-token") || !strings.Contains(err.Error(), "[hidden]") || !strings.HasPrefix(err.Error(), "gdrive: authError") {
		t.Errorf("err = %v", err)
	}
}

func TestRevoke(t *testing.T) {
	var got string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		got = r.PostForm.Get("token")
		if got == "bad" {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":"invalid_token"}`))
		}
	}))
	defer ts.Close()
	c := newClient(ts)
	if err := c.Revoke(context.Background(), "tok"); err != nil || got != "tok" {
		t.Fatalf("revoke: %q %v", got, err)
	}
	if err := c.Revoke(context.Background(), "bad"); err == nil || !strings.HasPrefix(err.Error(), "gdrive:") {
		t.Errorf("err = %v, want gdrive: prefix on 400", err)
	}
}
