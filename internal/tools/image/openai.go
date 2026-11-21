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
var ErrNoRefs error = InputError{"mesin ini tidak mendukung gambar referensi; pakai mesin gemini atau codex-cli"}

// OpenAI makes images through an OpenAI-compatible images endpoint (OpenAI
// itself, or a local bridge). It takes no reference images.
type OpenAI struct {
	BaseURL string // "" is DefaultOpenAIBaseURL
	Key     string // "" sends no Authorization header
	HTTP    *http.Client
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
		return Result{}, ProviderError{"alamat mesin gambar tidak valid"}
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
		return Result{}, ProviderError{"OpenAI tidak mengembalikan gambar"}
	}
	d := ans.Data[0]
	var img []byte
	switch {
	case d.B64JSON != "":
		if img, err = base64.StdEncoding.DecodeString(d.B64JSON); err != nil {
			return Result{}, ProviderError{"gambar dari OpenAI rusak"}
		}
	case d.URL != "":
		if img, err = o.download(ctx, baseURL, d.URL); err != nil {
			return Result{}, err
		}
	default:
		return Result{}, ProviderError{"OpenAI tidak mengembalikan gambar"}
	}
	return imageResult("OpenAI", img, req.Model)
}

// download fetches an image URL the provider answered with, only from the
// provider's own host and port. No key is sent.
func (o OpenAI) download(ctx context.Context, base *url.URL, raw string) ([]byte, error) {
	u, err := base.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, ProviderError{"OpenAI memberi URL gambar yang tidak valid; ditolak"}
	}
	if !sameHostPort(base, u) {
		return nil, ProviderError{"OpenAI memberi URL gambar di host lain (" + truncate(u.Host, 100) + "); ditolak"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, ProviderError{"URL gambar tidak valid"}
	}
	res, err := apiClient(o.HTTP).Do(req)
	if err != nil {
		return nil, requestError(ctx, "OpenAI", err, o.Key)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, ProviderError{"gambar dari OpenAI tidak bisa diunduh (" + res.Status + ")"}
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
