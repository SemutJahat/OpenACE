// Package tts turns text into narration audio with ElevenLabs, with the
// time of every character so subtitles can follow the words.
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
	"net/url"
	"strings"
	"unicode/utf8"
)

// DefaultBaseURL is the ElevenLabs API.
const DefaultBaseURL = "https://api.elevenlabs.io"

// outputFormat is the audio OpenACE asks for: MP3, 44.1 kHz, 128 kbps.
const outputFormat = "mp3_44100_128"

// maxResponse bounds what is read from ElevenLabs (5,000 characters of
// speech is a few MB of base64 MP3).
const maxResponse = 64 << 20

// ErrNoAlignment is a 2xx answer whose alignment is missing or empty.
var ErrNoAlignment = errors.New("ElevenLabs tidak mengembalikan alignment")

// Client calls ElevenLabs. The zero value works.
type Client struct {
	// BaseURL is the API root; "" is DefaultBaseURL.
	BaseURL string
	// HTTP is the client used; nil is http.DefaultClient.
	HTTP *http.Client
}

// Alignment is ElevenLabs' per-character timing, in seconds. It marshals
// with ElevenLabs' own field names.
type Alignment struct {
	Characters []string  `json:"characters"`
	Start      []float64 `json:"character_start_times_seconds"`
	End        []float64 `json:"character_end_times_seconds"`
}

// Word is one whitespace-separated word with its timing, in seconds.
type Word struct {
	Text  string  `json:"text"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// Voice is one ElevenLabs voice.
type Voice struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Labels map[string]string `json:"labels"`
}

// APIError is ElevenLabs answering with a non-2xx status. Its message
// never contains the key.
type APIError struct {
	Status int
	msg    string
}

func (e *APIError) Error() string { return e.msg }

// Speak reads text aloud with voice and model, and returns the MP3 and its
// alignment. key is sent only in the xi-api-key header.
func (c *Client) Speak(ctx context.Context, key, voice, model, text string) ([]byte, Alignment, error) {
	body, err := json.Marshal(map[string]string{"text": text, "model_id": model, "output_format": outputFormat})
	if err != nil {
		return nil, Alignment{}, err
	}
	var out struct {
		Audio     string    `json:"audio_base64"`
		Alignment Alignment `json:"alignment"`
	}
	path := "/v1/text-to-speech/" + url.PathEscape(voice) + "/with-timestamps"
	if err := c.do(ctx, http.MethodPost, path, key, body, &out); err != nil {
		return nil, Alignment{}, err
	}
	audio, err := base64.StdEncoding.DecodeString(out.Audio)
	if err != nil {
		return nil, Alignment{}, fmt.Errorf("ElevenLabs: audio tidak valid: %w", err)
	}
	if len(audio) == 0 {
		return nil, Alignment{}, fmt.Errorf("ElevenLabs: audio kosong")
	}
	if a := out.Alignment; len(a.Characters) == 0 || len(a.Start) == 0 || len(a.End) == 0 {
		return nil, Alignment{}, ErrNoAlignment
	}
	return audio, out.Alignment, nil
}

// Voices lists the voices key can use.
func (c *Client) Voices(ctx context.Context, key string) ([]Voice, error) {
	var out struct {
		Voices []struct {
			ID     string            `json:"voice_id"`
			Name   string            `json:"name"`
			Labels map[string]string `json:"labels"`
		} `json:"voices"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/voices", key, nil, &out); err != nil {
		return nil, err
	}
	vs := make([]Voice, 0, len(out.Voices))
	for _, v := range out.Voices {
		labels := v.Labels
		if labels == nil {
			labels = map[string]string{}
		}
		vs = append(vs, Voice{ID: v.ID, Name: v.Name, Labels: labels})
	}
	return vs, nil
}

// do sends one request and decodes a 2xx JSON answer into out.
func (c *Client) do(ctx context.Context, method, path, key string, body []byte, out any) error {
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = DefaultBaseURL
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("xi-api-key", key)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponse))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return statusError(res.StatusCode, data, key)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("ElevenLabs: jawaban tidak valid: %w", err)
	}
	return nil
}

// statusError maps a non-2xx answer to a clear message: 401 is the key
// refused; anything else is "ElevenLabs: <status> <detail>", with detail
// taken from the JSON body (detail.message, a detail string, or the first
// msg of a FastAPI-style detail list) and the key masked if ElevenLabs
// echoed it.
func statusError(status int, body []byte, key string) error {
	if status == http.StatusUnauthorized {
		return &APIError{Status: status, msg: "kunci ElevenLabs ditolak"}
	}
	var v struct {
		Detail json.RawMessage `json:"detail"`
	}
	detail := ""
	if json.Unmarshal(body, &v) == nil && len(v.Detail) > 0 {
		var s string
		var obj struct {
			Message string `json:"message"`
		}
		var list []struct {
			Msg string `json:"msg"`
		}
		switch {
		case json.Unmarshal(v.Detail, &s) == nil:
			detail = s
		case json.Unmarshal(v.Detail, &obj) == nil:
			detail = obj.Message
		case json.Unmarshal(v.Detail, &list) == nil && len(list) > 0:
			detail = list[0].Msg
		}
	}
	if key != "" {
		detail = strings.ReplaceAll(detail, key, "***")
	}
	detail = strings.Join(strings.Fields(detail), " ")
	if detail == "" {
		detail = http.StatusText(status)
	}
	detail = truncate(detail, 200)
	return &APIError{Status: status, msg: strings.TrimSpace(fmt.Sprintf("ElevenLabs: %d %s", status, detail))}
}

// truncate cuts s to at most n runes.
func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}

// Words groups a's characters into words split at whitespace. Each word
// starts when its first character starts and ends when its last ends.
func Words(a Alignment) []Word {
	at := func(ts []float64, i int) float64 {
		if i < len(ts) {
			return ts[i]
		}
		return 0
	}
	words := []Word{}
	var cur strings.Builder
	var w Word
	flush := func() {
		if cur.Len() > 0 {
			w.Text = cur.String()
			words = append(words, w)
			cur.Reset()
		}
	}
	for i, ch := range a.Characters {
		if strings.TrimSpace(ch) == "" {
			flush()
			continue
		}
		if cur.Len() == 0 {
			w = Word{Start: at(a.Start, i)}
		}
		cur.WriteString(ch)
		w.End = at(a.End, i)
	}
	flush()
	return words
}
