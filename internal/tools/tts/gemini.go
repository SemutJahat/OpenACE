package tts

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"openace/internal/tools/apifault"
)

// DefaultGeminiBaseURL is the Gemini API.
const DefaultGeminiBaseURL = "https://generativelanguage.googleapis.com"

// ErrNoAudio is a 2xx Gemini answer without any audio.
var ErrNoAudio = errors.New("Gemini did not return audio")

// GeminiClient calls Gemini speech generation. The zero value works.
type GeminiClient struct {
	// BaseURL is the API root; "" is DefaultGeminiBaseURL.
	BaseURL string
	// HTTP is the client used; nil is http.DefaultClient.
	HTTP *http.Client
}

// Speak reads sc aloud and returns one WAV (24 kHz, 16-bit, mono). key is
// sent only in the x-goog-api-key header.
func (c *GeminiClient) Speak(ctx context.Context, key, model, voice string, sc Script) ([]byte, error) {
	content := make([]map[string]any, 0, len(sc.Lines))
	for _, l := range sc.Lines {
		item := map[string]any{"type": "text", "text": l.Text}
		var styles []string
		for _, s := range []string{sc.Style, l.Style} {
			if s = strings.TrimSpace(s); s != "" {
				styles = append(styles, s)
			}
		}
		if len(styles) > 0 {
			item["annotations"] = []map[string]string{{"type": "speech_metadata", "style": strings.Join(styles, "; ")}}
		}
		content = append(content, item)
	}
	body, err := json.Marshal(map[string]any{
		"model":           model,
		"input":           []map[string]any{{"type": "user_input", "content": content}},
		"response_format": map[string]string{"type": "audio"},
		"generation_config": map[string]any{
			"speech_config": []map[string]string{{"voice": voice}},
		},
	})
	if err != nil {
		return nil, err
	}

	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = DefaultGeminiBaseURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1beta/interactions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-goog-api-key", key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, scrubErr(err, key)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponse))
	if err != nil {
		return nil, scrubErr(err, key)
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, geminiStatusError(res.StatusCode, data, key)
	}

	// Audio items sit in steps[].content[] with base64 "data"; the mime
	// field is snake_case in the docs but accept camelCase too.
	var out struct {
		Steps []struct {
			Content []struct {
				Type      string `json:"type"`
				Data      string `json:"data"`
				MimeSnake string `json:"mime_type"`
				MimeCamel string `json:"mimeType"`
			} `json:"content"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("Gemini: invalid response: %w", err)
	}
	var parts [][]byte
	for _, st := range out.Steps {
		for _, it := range st.Content {
			if it.Data == "" || (it.Type != "" && it.Type != "audio") {
				continue
			}
			raw, err := base64.StdEncoding.DecodeString(it.Data)
			if err != nil {
				return nil, fmt.Errorf("Gemini: invalid audio: %w", err)
			}
			if len(raw) == 0 {
				continue
			}
			if !bytes.HasPrefix(raw, []byte("RIFF")) {
				mime := it.MimeSnake
				if mime == "" {
					mime = it.MimeCamel
				}
				raw = buildWAV(pcmRate(mime), 1, 16, raw)
			}
			parts = append(parts, raw)
		}
	}
	if len(parts) == 0 {
		return nil, ErrNoAudio
	}
	return joinWAV(parts)
}

// pcmRate reads "rate=N" from a mime type such as "audio/l16;rate=24000";
// the default is 24000.
func pcmRate(mime string) uint32 {
	for _, p := range strings.Split(mime, ";") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(p), "rate="); ok {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				return uint32(n)
			}
		}
	}
	return 24000
}

func scrubErr(err error, key string) error {
	if key == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), key, "***"))
}

// geminiStatusError maps a non-2xx answer: 401/403 is the key refused;
// anything else is "Gemini: <status> <detail>" with the key masked. Reason
// is the provider's detail reason, else its status.
func geminiStatusError(status int, body []byte, key string) error {
	var v struct {
		Error struct {
			Message string `json:"message"`
			Status  string `json:"status"`
			Details []struct {
				Reason string `json:"reason"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &v)
	detail := v.Error.Message
	if key != "" {
		detail = strings.ReplaceAll(detail, key, "***")
	}
	detail = strings.Join(strings.Fields(detail), " ")
	reason := v.Error.Status
	for _, d := range v.Error.Details {
		if d.Reason != "" {
			reason = d.Reason
			break
		}
	}
	rejected := &APIError{Status: status, quota: apifault.QuotaIDs(body), Reason: reason, msg: "the Gemini key was rejected", detail: detail}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return rejected
	}
	// A bad key usually comes back as a 400, not a 401.
	if status == http.StatusBadRequest {
		bad := strings.Contains(strings.ToLower(detail), "api key not valid")
		for _, d := range v.Error.Details {
			bad = bad || d.Reason == "API_KEY_INVALID"
		}
		if bad {
			return rejected
		}
	}
	shown := detail
	if shown == "" {
		shown = http.StatusText(status)
	}
	shown = truncate(shown, 200)
	return &APIError{Status: status, quota: apifault.QuotaIDs(body), Reason: reason, msg: strings.TrimSpace(fmt.Sprintf("Gemini: %d %s", status, shown)), detail: detail}
}
