// Package gdrive is a Google OAuth (installed-app loopback flow with PKCE)
// and Google Drive API v3 client (resumable uploads).
package gdrive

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
	API:    "https://www.googleapis.com/drive/v3",
	Upload: "https://www.googleapis.com/upload/drive/v3",
}

// Scope is the OAuth scope requested: access only to files this app creates.
const Scope = "https://www.googleapis.com/auth/drive.file"

// ErrRevoked means the refresh token is expired or revoked (invalid_grant).
var ErrRevoked = errors.New("Google Drive connection expired or was revoked")

// Client talks to Google. EP must be set (use Google for production).
// HTTP nil means a client with a 60 s per-request timeout for API calls and no
// timeout for uploads. Sleep nil means time.Sleep.
type Client struct {
	HTTP  *http.Client
	EP    Endpoints
	Sleep func(time.Duration)
}

// TokenFunc returns a valid access token, refreshing it when needed.
type TokenFunc func(context.Context) (string, error)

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
	return fmt.Errorf("gdrive: network: %w", err)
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
		return nil, fmt.Errorf("gdrive: %s: %s", tr.Error, tr.ErrorDesc)
	}
	if resp.StatusCode != http.StatusOK || tr.AccessToken == "" {
		return nil, fmt.Errorf("gdrive: token: status %d", resp.StatusCode)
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
		return "", "", "", errors.New("gdrive: Google did not send a refresh token")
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

// About returns the signed-in account's email and display name.
func (c *Client) About(ctx context.Context, access string) (email, name string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.EP.API+"/about?fields=user(emailAddress,displayName)", nil)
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
		User struct {
			EmailAddress string `json:"emailAddress"`
			DisplayName  string `json:"displayName"`
		} `json:"user"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", "", errors.New("gdrive: could not read the account response")
	}
	return out.User.EmailAddress, out.User.DisplayName, nil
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

// apiError summarises a Google error body as "gdrive: <reason>: <message>",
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
	out := "gdrive: " + reason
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
