// Package stt transcribes audio with ElevenLabs Scribe and groups the
// timed words into subtitle-sized segments.
package stt

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// DefaultBaseURL is the ElevenLabs API.
const DefaultBaseURL = "https://api.elevenlabs.io"

const maxResponse = 64 << 20

// Segment grouping rules: at most maxWords words, and a new segment when
// the gap between two words is longer than maxGap seconds.
const (
	maxWords = 12
	maxGap   = 0.8
)

// Client calls ElevenLabs. The zero value works.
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

// Segment is a run of words shown together, in seconds.
type Segment struct {
	Start, End float64
	Text       string
}

// Transcribe sends the audio file to Scribe. lang may be empty (auto
// detect). key is sent only in the xi-api-key header.
func (c *Client) Transcribe(ctx context.Context, key, model, lang, file string) (Result, error) {
	f, err := os.Open(file)
	if err != nil {
		return Result{}, fmt.Errorf("transcription failed: %w", err)
	}
	defer f.Close()

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fields := [][2]string{{"model_id", model}, {"timestamps_granularity", "word"}, {"tag_audio_events", "false"}}
	if lang != "" {
		fields = append(fields, [2]string{"language_code", lang})
	}
	for _, kv := range fields {
		if err := mw.WriteField(kv[0], kv[1]); err != nil {
			return Result{}, err
		}
	}
	part, err := mw.CreateFormFile("file", filepath.Base(file))
	if err != nil {
		return Result{}, err
	}
	if _, err := io.Copy(part, f); err != nil {
		return Result{}, fmt.Errorf("transcription failed: %w", err)
	}
	if err := mw.Close(); err != nil {
		return Result{}, err
	}

	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = DefaultBaseURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/speech-to-text", &buf)
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("xi-api-key", key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", mw.FormDataContentType())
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
	var out struct {
		Language string `json:"language_code"`
		Words    []struct {
			Text  string  `json:"text"`
			Start float64 `json:"start"`
			End   float64 `json:"end"`
			Type  string  `json:"type"`
		} `json:"words"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return Result{}, fmt.Errorf("transcription failed: invalid response")
	}
	r := Result{Language: out.Language}
	for _, w := range out.Words {
		if w.Type == "word" {
			r.Words = append(r.Words, Word{Text: w.Text, Start: w.Start, End: w.End})
		}
	}
	return r, nil
}

// Segments groups words into segments of at most 12 words, cut wherever
// the pause between two words is longer than 0.8 seconds.
func Segments(words []Word) []Segment {
	var segs []Segment
	var cur []Word
	flush := func() {
		if len(cur) == 0 {
			return
		}
		texts := make([]string, len(cur))
		for i, w := range cur {
			texts[i] = w.Text
		}
		segs = append(segs, Segment{Start: cur[0].Start, End: cur[len(cur)-1].End, Text: strings.Join(texts, " ")})
		cur = nil
	}
	for _, w := range words {
		if n := len(cur); n > 0 && (n >= maxWords || w.Start-cur[n-1].End > maxGap) {
			flush()
		}
		cur = append(cur, w)
	}
	flush()
	return segs
}

func scrub(s, key string) string {
	if key != "" {
		s = strings.ReplaceAll(s, key, "***")
	}
	return s
}

// statusError maps a non-2xx answer: 401 is the key refused; anything
// else is "transcription failed: <status> <message>" with the key masked.
func statusError(status int, body []byte, key string) error {
	if status == http.StatusUnauthorized {
		return fmt.Errorf("the ElevenLabs key was rejected")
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
	detail = strings.Join(strings.Fields(scrub(detail, key)), " ")
	if detail == "" {
		detail = http.StatusText(status)
	}
	if utf8.RuneCountInString(detail) > 200 {
		detail = string([]rune(detail)[:200])
	}
	return fmt.Errorf("%s", strings.TrimSpace(fmt.Sprintf("transcription failed: %d %s", status, detail)))
}
