package image

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// DefaultGeminiBaseURL is the Gemini API.
const DefaultGeminiBaseURL = "https://generativelanguage.googleapis.com"

// Gemini makes images with the Gemini API, which takes reference images.
type Gemini struct {
	BaseURL string // "" is DefaultGeminiBaseURL
	Key     string
	HTTP    *http.Client // nil is a plain client
}

type geminiInline struct {
	MimeType string `json:"mime_type"`
	Data     string `json:"data"`
}

type geminiPart struct {
	Text       string        `json:"text,omitempty"`
	InlineData *geminiInline `json:"inline_data,omitempty"`
}

// geminiAnswerPart is a response part; the API answers in camelCase, and
// snake_case is accepted too.
type geminiAnswerPart struct {
	Text       string `json:"text"`
	InlineData *struct {
		MimeType string `json:"mimeType"`
		Data     string `json:"data"`
	} `json:"inlineData"`
	InlineDataSnake *geminiInline `json:"inline_data"`
}

func (g Gemini) Generate(ctx context.Context, req Request) (Result, error) {
	model := req.Model
	if model == "" {
		model = DefaultGeminiModel
	}
	parts := []geminiPart{{Text: req.Prompt}}
	for _, ref := range req.Refs {
		b, err := os.ReadFile(ref)
		if err != nil {
			return Result{}, InputError{"gambar referensi tidak bisa dibaca"}
		}
		mime := Sniff(b)
		if mime == "" {
			return Result{}, InputError{"gambar referensi harus PNG, JPEG, atau WebP"}
		}
		parts = append(parts, geminiPart{InlineData: &geminiInline{MimeType: mime, Data: base64.StdEncoding.EncodeToString(b)}})
	}
	body := map[string]any{
		"contents": []any{map[string]any{"parts": parts}},
		"generationConfig": map[string]any{
			"responseModalities": []string{"IMAGE"},
			"imageConfig":        map[string]any{"aspectRatio": AspectRatio(req.Size)},
		},
	}
	base := strings.TrimRight(g.BaseURL, "/")
	if base == "" {
		base = DefaultGeminiBaseURL
	}
	endpoint := base + "/v1beta/models/" + url.PathEscape(model) + ":generateContent"
	status, data, err := postJSON(ctx, g.HTTP, "Gemini", endpoint, map[string]string{"x-goog-api-key": g.Key}, body, g.Key)
	if err != nil {
		return Result{}, err
	}
	if status < 200 || status > 299 {
		return Result{}, apiError("Gemini", status, data, g.Key)
	}
	var ans struct {
		Candidates []struct {
			Content struct {
				Parts []geminiAnswerPart `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(data, &ans); err != nil {
		return Result{}, ProviderError{"jawaban Gemini tidak bisa dibaca"}
	}
	var text []string
	for _, c := range ans.Candidates {
		for _, p := range c.Content.Parts {
			b64 := ""
			if p.InlineData != nil {
				b64 = p.InlineData.Data
			} else if p.InlineDataSnake != nil {
				b64 = p.InlineDataSnake.Data
			}
			if b64 == "" {
				if p.Text != "" {
					text = append(text, p.Text)
				}
				continue
			}
			img, err := base64.StdEncoding.DecodeString(b64)
			if err != nil {
				return Result{}, ProviderError{"gambar dari Gemini rusak"}
			}
			if err := writeImage("Gemini", req.Out, img); err != nil {
				return Result{}, err
			}
			return Result{Model: model}, nil
		}
	}
	msg := "Gemini tidak mengembalikan gambar"
	if t := truncate(redact(strings.Join(text, " "), g.Key), 200); t != "" {
		msg += ": " + t
	}
	return Result{}, ProviderError{msg}
}
