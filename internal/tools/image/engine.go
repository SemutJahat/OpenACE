// Package image makes images for `openace image`: through an API provider
// (Gemini, or any OpenAI-compatible server) or through an installed CLI run
// from a command template.
package image

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"openace/internal/safeopen"
	"openace/internal/store"
	"openace/internal/tools/apifault"
)

// Request is one image to make. Paths are absolute; the server has already
// checked them against the production folder.
type Request struct {
	Prompt  string
	Refs    []string // reference images, absolute paths (for CLI templates)
	RefData [][]byte // the same images' bytes, read once by the server (for API engines)
	Size    string   // e.g. "1080x1920"
	Out     string   // absolute path a CLI writes its image to; API engines ignore it
	Dir     string   // production folder
	Model   string
}

// Result is the image made: its bytes and type, the model and seed used.
type Result struct {
	Data  []byte
	Mime  string
	Seed  string
	Model string
}

// Engine makes one image and returns its bytes. API engines never write
// files; the CLI engine reads its tool's output back without following
// symlinks. Writing the image into the production is the caller's job.
type Engine interface {
	Generate(ctx context.Context, req Request) (Result, error)
}

// InputError is a request this engine cannot serve (the caller's fault).
type InputError struct{ Msg string }

func (e InputError) Error() string { return e.Msg }

// ProviderError is the engine or its provider failing. Its message never
// holds a key.
type ProviderError struct{ Msg string }

func (e ProviderError) Error() string { return e.Msg }

// ErrNoOutput is an engine finishing without a valid image at Out.
var ErrNoOutput error = ProviderError{"the image engine produced no file"}

// DefaultGeminiModel is the Gemini image model used when an engine names none.
const DefaultGeminiModel = "gemini-3.1-flash-image-preview"

// CodexTemplate is the tested command template for the Codex CLI. "--"
// ends the options: codex's -i takes several files, so without it the
// prompt after a reference is read as one more image.
const CodexTemplate = `codex exec --skip-git-repo-check --ephemeral -s workspace-write -C {dir} {refs_flags} -- "Create an image with your image-generation tool: {prompt}. Size/aspect ratio {size}. Save the result as a PNG file at {out}. Reply with only the file path."`

// oldCodexTemplate is the Plan 3 seed before "--"; a stored codex-cli
// command still equal to it is upgraded on start.
const oldCodexTemplate = `codex exec --skip-git-repo-check --ephemeral -s workspace-write -C {dir} {refs_flags} "Buat gambar dengan alat pembuat gambarmu: {prompt}. Ukuran/rasio {size}. Simpan hasilnya sebagai file PNG di {out}. Jawab hanya dengan path file."`

// oldCodexTemplateID is the seed with "--" and the Indonesian prompt, from
// before the English-only change; a stored command equal to it is upgraded.
const oldCodexTemplateID = `codex exec --skip-git-repo-check --ephemeral -s workspace-write -C {dir} {refs_flags} -- "Buat gambar dengan alat pembuat gambarmu: {prompt}. Ukuran/rasio {size}. Simpan hasilnya sebagai file PNG di {out}. Jawab hanya dengan path file."`

// bridgeName is the built-in name of the gemini-bridge engine.
const bridgeName = "Antigravity bridge (local)"

// oldBridgeNames are its built-in names before: in Indonesian, then for the
// Gemini web bridge. Only a row still named exactly one of them is renamed.
var oldBridgeNames = []string{"Gemini Bridge (lokal)", "Gemini Bridge (local)"}

// UpgradeBuiltins replaces built-in engine commands and names the owner never
// edited with their current versions.
func UpgradeBuiltins(ctx context.Context, st *store.Store) error {
	for _, old := range []string{oldCodexTemplate, oldCodexTemplateID} {
		if err := st.ReplaceImageEngineCommand(ctx, "codex-cli", old, CodexTemplate); err != nil {
			return err
		}
	}
	for _, old := range oldBridgeNames {
		if err := st.ReplaceImageEngineName(ctx, "gemini-bridge", old, bridgeName); err != nil {
			return err
		}
	}
	return nil
}

// Builtins are the engines seeded on first start; gemini is the default.
// gemini-bridge has no base URL: the server points it at the embedded
// Antigravity bridge. It has no model either, so the bridge's default
// (gemini-4-neon) applies until the owner sets one.
func Builtins() []store.ImageEngine {
	return []store.ImageEngine{
		{ID: "gemini", Name: "Gemini", Kind: "api", Provider: "gemini", Model: DefaultGeminiModel, IsDefault: true},
		{ID: "codex-cli", Name: "Codex CLI", Kind: "cli", Command: CodexTemplate},
		{ID: "gemini-bridge", Name: bridgeName, Kind: "api", Provider: "openai"},
	}
}

// Sniff returns the MIME type of a PNG, JPEG or WebP image from its first
// bytes, or "" for anything else.
func Sniff(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(b, []byte("\xFF\xD8\xFF")):
		return "image/jpeg"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}

// ReadImageFile reads path, which must be a regular file (opened without
// following a symlink) holding a PNG, JPEG or WebP image of at most 64 MiB;
// anything else is ErrNoOutput.
func ReadImageFile(path string) ([]byte, string, error) {
	f, err := safeopen.NoFollow(path)
	if err != nil {
		return nil, "", ErrNoOutput
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxResponse {
		return nil, "", ErrNoOutput
	}
	b, err := io.ReadAll(io.LimitReader(f, maxResponse+1))
	if err != nil || len(b) > maxResponse {
		return nil, "", ErrNoOutput
	}
	mime := Sniff(b)
	if mime == "" {
		return nil, "", ErrNoOutput
	}
	return b, mime, nil
}

// ratios are the aspect ratios an API engine is asked for.
var ratios = []struct {
	name string
	w, h float64
}{{"9:16", 9, 16}, {"16:9", 16, 9}, {"1:1", 1, 1}, {"4:5", 4, 5}, {"5:4", 5, 4}}

// AspectRatio maps a "WxH" size to the nearest ratio in ratios (by
// log-ratio distance); "9:16" when size cannot be read.
func AspectRatio(size string) string {
	w, h, ok := ParseSize(size)
	if !ok {
		return "9:16"
	}
	r := math.Log(float64(w) / float64(h))
	best, bestD := ratios[0].name, math.Inf(1)
	for _, c := range ratios {
		if d := math.Abs(r - math.Log(c.w/c.h)); d < bestD {
			best, bestD = c.name, d
		}
	}
	return best
}

// ParseSize reads "WxH" with positive integers.
func ParseSize(size string) (w, h int, ok bool) {
	ws, hs, found := strings.Cut(size, "x")
	if !found {
		return 0, 0, false
	}
	w, err1 := strconv.Atoi(ws)
	h, err2 := strconv.Atoi(hs)
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return 0, 0, false
	}
	return w, h, true
}

// maxResponse caps what an API engine reads from its provider.
const maxResponse = 64 << 20

// apiClient is c (or a plain client) refusing redirects, so a key header is
// never replayed to another host.
func apiClient(c *http.Client) *http.Client {
	out := &http.Client{}
	if c != nil {
		*out = *c
	}
	out.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return out
}

// truncate cuts s to n runes, marking the cut.
func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

// redact removes key from s. Keys shorter than 8 characters are not real
// provider keys and would mangle ordinary text.
func redact(s, key string) string {
	if len(key) < 8 {
		return s
	}
	return strings.ReplaceAll(s, key, "***")
}

// APIError is a provider's non-2xx answer. It reads as, and unwraps to, a
// ProviderError; Reason is the provider's error status or code. Its message
// never carries the key.
type APIError struct {
	Status int
	Reason string
	msg    string
	detail string // the provider's message, without the key
	quota  string // the quota ids the answer names, for AccountFault only
}

func (e *APIError) Error() string { return e.msg }

// Unwrap lets errors.As find the ProviderError.
func (e *APIError) Unwrap() error { return ProviderError{e.msg} }

// AccountFault says whether the answer is about the account (its key or
// its limits).
func (e *APIError) AccountFault() apifault.Kind {
	return apifault.Classify(e.Status, e.Reason, e.detail+" "+e.quota)
}

// apiError maps a provider's non-2xx answer to an APIError naming the
// status and the provider's own message, without the key.
func apiError(provider string, status int, body []byte, key string) error {
	var v struct {
		Error struct {
			Message string          `json:"message"`
			Status  string          `json:"status"`
			Code    json.RawMessage `json:"code"`
			Type    string          `json:"type"`
			Details []struct {
				Reason string `json:"reason"`
			} `json:"details"`
		} `json:"error"`
	}
	msg := string(body)
	reason := ""
	if json.Unmarshal(body, &v) == nil {
		if v.Error.Message != "" {
			msg = v.Error.Message
		}
		// Gemini: a detail reason, else the status; OpenAI: a string code, else the type.
		var code string
		_ = json.Unmarshal(v.Error.Code, &code)
		for _, r := range []string{v.Error.Status, code, v.Error.Type} {
			if r != "" && reason == "" {
				reason = r
			}
		}
		for _, d := range v.Error.Details {
			if d.Reason != "" {
				reason = d.Reason
				break
			}
		}
	}
	detail := redact(msg, key)
	e := &APIError{Status: status, quota: apifault.QuotaIDs(body), Reason: reason, detail: detail}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		e.msg = "the " + provider + " key was rejected"
		return e
	}
	if shown := truncate(detail, 200); shown == "" {
		e.msg = fmt.Sprintf("%s replied %d", provider, status)
	} else {
		e.msg = fmt.Sprintf("%s replied %d: %s", provider, status, shown)
	}
	return e
}

// requestError maps a failed HTTP round trip: the context's own error stays
// (a timeout is 504), anything else is the provider unreachable.
func requestError(ctx context.Context, provider string, err error, key string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return ProviderError{provider + " could not be reached: " + truncate(redact(err.Error(), key), 200)}
}

// postJSON sends body to url with headers and returns the answer's status and
// body (capped).
func postJSON(ctx context.Context, c *http.Client, provider, url string, headers map[string]string, body any, key string) (int, []byte, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return 0, nil, ProviderError{"the " + provider + " address is invalid"}
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := apiClient(c).Do(req)
	if err != nil {
		return 0, nil, requestError(ctx, provider, err, key)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponse))
	if err != nil {
		return 0, nil, requestError(ctx, provider, err, key)
	}
	return res.StatusCode, data, nil
}

// imageResult is data as a Result, refusing data that is not an image.
func imageResult(provider string, data []byte, model string) (Result, error) {
	mime := Sniff(data)
	if mime == "" {
		return Result{}, ProviderError{provider + " returned data that is not a PNG, JPEG, or WebP image"}
	}
	return Result{Data: data, Mime: mime, Model: model}, nil
}
