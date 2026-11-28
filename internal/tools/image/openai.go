package image

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// DefaultOpenAIBaseURL is the OpenAI API.
const DefaultOpenAIBaseURL = "https://api.openai.com"

// ErrNoRefs is an OpenAI-compatible engine asked to use reference images.
var ErrNoRefs error = InputError{"this engine does not support reference images; use the gemini or codex-cli engine"}

// OpenAI makes images through an OpenAI-compatible images endpoint (OpenAI
// itself, or a local bridge). It takes no reference images.
type OpenAI struct {
	BaseURL string // "" is DefaultOpenAIBaseURL
	Key     string // "" sends no Authorization header
	HTTP    *http.Client
	// KeyOnSameHostDownload also sends Key when downloading an image URL the
	// provider answered with (only ever from its own host and port). Off,
	// the download carries no key. Only the embedded Gemini bridge, which
	// guards its media URLs with the key, sets it.
	KeyOnSameHostDownload bool
}

func (o OpenAI) Generate(ctx context.Context, req Request) (Result, error) {
	if len(req.Refs) > 0 || len(req.RefData) > 0 {
		return Result{}, ErrNoRefs
	}
	base := strings.TrimRight(o.BaseURL, "/")
	if base == "" {
		base = DefaultOpenAIBaseURL
	}
	baseURL, err := url.Parse(base)
	if err != nil || (baseURL.Scheme != "http" && baseURL.Scheme != "https") || baseURL.Host == "" {
		return Result{}, ProviderError{"invalid image engine address"}
	}
	body := map[string]any{"prompt": req.Prompt, "size": req.Size, "response_format": "b64_json"}
	if req.Model != "" {
		body["model"] = req.Model
	}
	headers := map[string]string{}
	if o.Key != "" {
		headers["Authorization"] = "Bearer " + o.Key
	}
	status, data, err := postJSON(ctx, o.HTTP, "OpenAI", base+"/v1/images/generations", headers, body, o.Key)
	if err != nil {
		return Result{}, err
	}
	if status < 200 || status > 299 {
		return Result{}, apiError("OpenAI", status, data, o.Key)
	}
	var ans struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
			URL     string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &ans); err != nil || len(ans.Data) == 0 {
		return Result{}, ProviderError{"OpenAI did not return an image"}
	}
	d := ans.Data[0]
	var img []byte
	switch {
	case d.B64JSON != "":
		if img, err = base64.StdEncoding.DecodeString(d.B64JSON); err != nil {
			return Result{}, ProviderError{"the image from OpenAI is corrupt"}
		}
	case d.URL != "":
		if img, err = o.download(ctx, baseURL, d.URL); err != nil {
			return Result{}, err
		}
	default:
		return Result{}, ProviderError{"OpenAI did not return an image"}
	}
	return imageResult("OpenAI", img, req.Model)
}

// download fetches an image URL the provider answered with, only from the
// provider's own host and port. No key is sent unless KeyOnSameHostDownload.
func (o OpenAI) download(ctx context.Context, base *url.URL, raw string) ([]byte, error) {
	u, err := base.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, ProviderError{"OpenAI gave an invalid image URL; rejected"}
	}
	if !sameHostPort(base, u) {
		return nil, ProviderError{"OpenAI gave an image URL on a different host (" + truncate(u.Host, 100) + "); rejected"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, ProviderError{"invalid image URL"}
	}
	if o.KeyOnSameHostDownload && o.Key != "" {
		req.Header.Set("Authorization", "Bearer "+o.Key)
	}
	res, err := apiClient(o.HTTP).Do(req)
	if err != nil {
		return nil, requestError(ctx, "OpenAI", err, o.Key)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, ProviderError{"could not download the image from OpenAI (" + res.Status + ")"}
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxResponse))
	if err != nil {
		return nil, requestError(ctx, "OpenAI", err, o.Key)
	}
	return b, nil
}

func sameHostPort(a, b *url.URL) bool {
	return strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

func port(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}
