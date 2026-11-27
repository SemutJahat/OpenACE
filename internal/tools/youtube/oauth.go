// Package youtube is a Google OAuth (installed-app loopback flow with PKCE)
// and YouTube Data API v3 resumable-upload client.
package youtube

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Endpoints are the Google URLs the client talks to.
type Endpoints struct{ Auth, Token, Revoke, API, Upload string }

// Google holds the production endpoints.
var Google = Endpoints{
	Auth:   "https://accounts.google.com/o/oauth2/v2/auth",
	Token:  "https://oauth2.googleapis.com/token",
	Revoke: "https://oauth2.googleapis.com/revoke",
	API:    "https://www.googleapis.com/youtube/v3",
	Upload: "https://www.googleapis.com/upload/youtube/v3/videos",
}

// UploadScope is the scope an upload needs. With granular consent the owner
// can grant the others without it.
const UploadScope = "https://www.googleapis.com/auth/youtube.upload"

// Scope is the space-separated OAuth scope requested.
const Scope = UploadScope + " https://www.googleapis.com/auth/youtube.readonly"

var (
	// ErrRevoked means the refresh token is expired or revoked (invalid_grant).
	ErrRevoked = errors.New("the YouTube connection expired or was revoked")
	// ErrNoChannel means the Google account has no YouTube channel.
	ErrNoChannel = errors.New("this Google account has no YouTube channel yet")
)

// Client talks to Google. EP must be set (use Google for production).
// HTTP nil means a client with a 60 s per-request timeout for API calls and no
// timeout for uploads. Sleep nil means time.Sleep.
type Client struct {
	HTTP  *http.Client
	EP    Endpoints
	Sleep func(time.Duration)
}

// App is the user's own OAuth client.
type App struct{ ClientID, ClientSecret string }

func (c *Client) apiHTTP() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 60 * time.Second}
}

func (c *Client) uploadHTTP() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{}
}

func (c *Client) sleep(d time.Duration) {
	if c.Sleep != nil {
		c.Sleep(d)
		return
	}
	time.Sleep(d)
}

// NewPKCE returns a 64-char base64url verifier and its S256 challenge.
func NewPKCE() (verifier, challenge string, err error) {
	b := make([]byte, 48) // 48 bytes -> 64 base64url chars
	if _, err = rand.Read(b); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:]), nil
}

// NewState returns 32 random bytes as base64url.
func NewState() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// AuthURL builds the consent URL.
func (c *Client) AuthURL(app App, redirect, state, challenge string) string {
	q := url.Values{}
	q.Set("client_id", app.ClientID)
	q.Set("redirect_uri", redirect)
	q.Set("response_type", "code")
	q.Set("scope", Scope)
	q.Set("access_type", "offline")
	q.Set("prompt", "consent")
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	return c.EP.Auth + "?" + q.Encode()
}

type tokenResp struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
	Error        string `json:"error"`
	ErrorDesc    string `json:"error_description"`
}

// netErr strips the URL (which may carry a session id) from transport errors.
func netErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("youtube: jaringan: %w", err)
}

func (c *Client) postToken(ctx context.Context, form url.Values) (*tokenResp, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.EP.Token, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.apiHTTP().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, netErr(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var tr tokenResp
	_ = json.Unmarshal(body, &tr)
	if tr.Error == "invalid_grant" {
		return nil, ErrRevoked
	}
	if tr.Error != "" {
		return nil, fmt.Errorf("youtube: %s: %s", tr.Error, tr.ErrorDesc)
	}
	if resp.StatusCode != http.StatusOK || tr.AccessToken == "" {
		return nil, fmt.Errorf("youtube: token: status %d", resp.StatusCode)
	}
	return &tr, nil
}

// Exchange trades an authorization code for tokens.
func (c *Client) Exchange(ctx context.Context, app App, code, verifier, redirect string) (refresh, access, scope string, err error) {
	tr, err := c.postToken(ctx, url.Values{
		"code":          {code},
		"client_id":     {app.ClientID},
		"client_secret": {app.ClientSecret},
		"redirect_uri":  {redirect},
		"grant_type":    {"authorization_code"},
		"code_verifier": {verifier},
	})
	if err != nil {
		return "", "", "", err
	}
	if tr.RefreshToken == "" {
		return "", "", "", errors.New("youtube: Google did not send a refresh token")
	}
	return tr.RefreshToken, tr.AccessToken, tr.Scope, nil
}

// Access returns a fresh access token. invalid_grant yields ErrRevoked.
func (c *Client) Access(ctx context.Context, app App, refresh string) (string, error) {
	tr, err := c.postToken(ctx, url.Values{
		"client_id":     {app.ClientID},
		"client_secret": {app.ClientSecret},
		"refresh_token": {refresh},
		"grant_type":    {"refresh_token"},
	})
	if err != nil {
		return "", err
	}
	return tr.AccessToken, nil
}

// Channel returns the signed-in account's channel.
func (c *Client) Channel(ctx context.Context, access string) (id, title string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.EP.API+"/channels?part=snippet&mine=true", nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	resp, err := c.apiHTTP().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		return "", "", netErr(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", "", apiError(resp.StatusCode, body, access)
	}
	var out struct {
		Items []struct {
			ID      string `json:"id"`
			Snippet struct {
				Title string `json:"title"`
			} `json:"snippet"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", "", fmt.Errorf("youtube: could not read the channel response")
	}
	if len(out.Items) == 0 {
		return "", "", ErrNoChannel
	}
	return out.Items[0].ID, out.Items[0].Snippet.Title, nil
}

// Revoke revokes a refresh or access token.
func (c *Client) Revoke(ctx context.Context, token string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.EP.Revoke, strings.NewReader(url.Values{"token": {token}}.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.apiHTTP().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return netErr(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return apiError(resp.StatusCode, body, token)
	}
	return nil
}

// apiError summarises a Google error body as "youtube: <reason>: <message>",
// never including the token.
func apiError(status int, body []byte, secrets ...string) error {
	var e struct {
		Error json.RawMessage `json:"error"`
		Desc  string          `json:"error_description"`
	}
	reason, msg := "", ""
	if json.Unmarshal(body, &e) == nil && len(e.Error) > 0 {
		var obj struct {
			Message string `json:"message"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		}
		var s string
		if json.Unmarshal(e.Error, &obj) == nil && (obj.Message != "" || len(obj.Errors) > 0) {
			msg = obj.Message
			if len(obj.Errors) > 0 {
				reason = obj.Errors[0].Reason
			}
		} else if json.Unmarshal(e.Error, &s) == nil {
			reason, msg = s, e.Desc
		}
	}
	if reason == "" {
		reason = fmt.Sprintf("http%d", status)
	}
	out := "youtube: " + reason
	if msg != "" {
		out += ": " + msg
	}
	for _, s := range secrets {
		if s != "" {
			out = strings.ReplaceAll(out, s, "[hidden]")
		}
	}
	return errors.New(out)
}
