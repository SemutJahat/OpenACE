// Package stt transcribes audio with Gemini 3.5 Transcribe (word timings)
// and groups the timed words into subtitle-sized segments.
package stt

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"openace/internal/tools/apifault"
)

const (
	// DefaultBaseURL is the Gemini API.
	DefaultBaseURL = "https://generativelanguage.googleapis.com"
	// DefaultModel is used when the caller passes no model.
	DefaultModel = "gemini-3.5-transcribe"
	// MaxInlineAudio is the largest audio file sent inline (base64 makes
	// the request about a third larger).
	MaxInlineAudio = 14 << 20
)

const maxResponse = 64 << 20

// ErrAudioTooLarge is a file over MaxInlineAudio; nothing is sent.
var ErrAudioTooLarge = errors.New("transcription failed: the audio is too large to send (over 14 MB)")

var errNoWords = errors.New("transcription failed: no word timings in the answer")

// Client calls Gemini. The zero value works.
type Client struct {
	// BaseURL is the API root; "" is DefaultBaseURL.
	BaseURL string
	// HTTP is the client used; nil is http.DefaultClient.
	HTTP *http.Client
}

// Word is one spoken word with its timing, in seconds.
type Word struct {
	Text       string
	Start, End float64
}

// Result is a transcription.
type Result struct {
	Language string
	Words    []Word
}

// APIError is Gemini answering with a non-2xx status. Reason is the
// provider's error status or detail reason (RESOURCE_EXHAUSTED,
// API_KEY_INVALID, ...). Its message never carries the key.
type APIError struct {
	Status int
	Reason string
	msg    string
	detail string // the provider's message, without the key
	quota  string // the quota ids the answer names, for AccountFault only
}

func (e *APIError) Error() string { return e.msg }

// AccountFault says whether the answer is about the account (its key or
// its limits).
func (e *APIError) AccountFault() apifault.Kind {
	return apifault.Classify(e.Status, e.Reason, e.detail+" "+e.quota)
}

// Transcribe sends the audio file to Gemini Transcribe with word
// timestamps. model "" is DefaultModel; lang goes through LanguageCode, and
// "" lets the model detect the language. key is sent only in the
// x-goog-api-key header.
func (c *Client) Transcribe(ctx context.Context, key, model, lang, file string) (Result, error) {
	info, err := os.Stat(file)
	if err != nil {
		return Result{}, fmt.Errorf("transcription failed: %w", err)
	}
	if info.Size() > MaxInlineAudio {
		return Result{}, ErrAudioTooLarge
	}
	audio, err := os.ReadFile(file)
	if err != nil {
		return Result{}, fmt.Errorf("transcription failed: %w", err)
	}
	if model = strings.TrimSpace(model); model == "" {
		model = DefaultModel
	}
	tcfg := map[string]any{"mode": map[string]any{"type": "verbatim", "timestamp_granularities": []string{"word"}}}
	if code := LanguageCode(lang); code != "" {
		tcfg["language_codes"] = []string{code}
	}
	body, err := json.Marshal(map[string]any{
		"model":             "models/" + strings.TrimPrefix(model, "models/"),
		"input":             []any{map[string]any{"type": "audio", "data": base64.StdEncoding.EncodeToString(audio), "mime_type": mimeType(file)}},
		"generation_config": map[string]any{"transcription_config": tcfg},
	})
	if err != nil {
		return Result{}, err
	}
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = DefaultBaseURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1beta/interactions", bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("x-goog-api-key", key)
	req.Header.Set("Content-Type", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	res, err := hc.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("transcription failed: %s", scrub(err.Error(), key))
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponse))
	if err != nil {
		return Result{}, fmt.Errorf("transcription failed: %s", scrub(err.Error(), key))
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return Result{}, statusError(res.StatusCode, data, key)
	}
	return parseAnswer(data)
}

type answerAnnotation struct {
	Type  string          `json:"type"`
	Text  string          `json:"text"`
	Start json.RawMessage `json:"start_offset"`
	End   json.RawMessage `json:"end_offset"`
}

func parseAnswer(data []byte) (Result, error) {
	var out struct {
		Status       string `json:"status"`
		LanguageCode string `json:"language_code"`
		Language     string `json:"language"`
		Steps        []struct {
			Type    string `json:"type"`
			Content []struct {
				Type        string             `json:"type"`
				Annotations []answerAnnotation `json:"annotations"`
			} `json:"content"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return Result{}, errors.New("transcription failed: invalid response")
	}
	// A partial answer would silently cut the subtitles short.
	if out.Status != "" && out.Status != "completed" {
		return Result{}, errors.New("transcription failed: the answer is " + out.Status)
	}
	r := Result{Language: out.LanguageCode}
	if r.Language == "" {
		r.Language = out.Language
	}
	for _, st := range out.Steps {
		if st.Type != "model_output" {
			continue
		}
		for _, c := range st.Content {
			for _, a := range c.Annotations {
				if a.Type != "word_info" {
					continue
				}
				start, err1 := parseOffset(a.Start)
				end, err2 := parseOffset(a.End)
				if err1 != nil || err2 != nil {
					return Result{}, errors.New("transcription failed: invalid word timing")
				}
				r.Words = append(r.Words, Word{Text: a.Text, Start: start, End: end})
			}
		}
	}
	if len(r.Words) == 0 {
		return Result{}, errNoWords
	}
	return r, nil
}

// parseOffset reads "0.100s", "12s" or a JSON number, in seconds. An absent
// or null offset is 0 (proto3 JSON leaves zero values out).
func parseOffset(raw json.RawMessage) (float64, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, nil
	}
	var n float64
	if err := json.Unmarshal(raw, &n); err == nil {
		return n, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return 0, err
	}
	return strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(s), "s"), 64)
}

func mimeType(file string) string {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".wav":
		return "audio/wav"
	case ".m4a", ".mp4":
		return "audio/mp4"
	case ".ogg", ".opus":
		return "audio/ogg"
	case ".flac":
		return "audio/flac"
	case ".aac":
		return "audio/aac"
	default:
		return "audio/mpeg"
	}
}

func scrub(s, key string) string {
	if key != "" {
		s = strings.ReplaceAll(s, key, "***")
	}
	return s
}

// statusError maps a non-2xx answer: 401/403, or a 400 for an invalid key,
// is the key refused; anything else is "transcription failed: <status>
// <message>" with the key masked.
func statusError(status int, body []byte, key string) error {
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
	reason := ""
	for _, d := range v.Error.Details {
		if d.Reason != "" {
			reason = d.Reason
			break
		}
	}
	if reason == "" && v.Error.Status != "INVALID_ARGUMENT" {
		reason = v.Error.Status
	}
	badKey := reason == "API_KEY_INVALID" ||
		(status == http.StatusBadRequest && strings.Contains(strings.ToLower(v.Error.Message), "api key not valid"))
	detail := strings.Join(strings.Fields(scrub(v.Error.Message, key)), " ")
	if status == http.StatusUnauthorized || status == http.StatusForbidden || badKey {
		return &APIError{Status: status, quota: apifault.QuotaIDs(body), Reason: reason, msg: "the Gemini key was refused", detail: detail}
	}
	raw := detail
	if detail == "" {
		detail = http.StatusText(status)
	}
	if utf8.RuneCountInString(detail) > 200 {
		detail = string([]rune(detail)[:200])
	}
	return &APIError{Status: status, quota: apifault.QuotaIDs(body), Reason: reason, msg: strings.TrimSpace(fmt.Sprintf("transcription failed: %d %s", status, detail)), detail: raw}
}
