package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"openace/internal/tools/stt"
)

// fakeSTT is a Gemini Transcribe stand-in: it answers with body (or a
// status) and records what it was sent.
type fakeSTT struct {
	*httptest.Server
	mu     sync.Mutex
	calls  int
	keys   []string
	model  string // without "models/"
	lang   string // the first language code, "" when none was sent
	file   string // the decoded audio
	mime   string
	status int
	body   string
	delay  time.Duration
}

func newFakeSTT(t *testing.T, body string) *fakeSTT {
	t.Helper()
	f := &fakeSTT{body: body}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model string `json:"model"`
			Input []struct {
				Type     string `json:"type"`
				Data     string `json:"data"`
				MimeType string `json:"mime_type"`
			} `json:"input"`
			GenerationConfig struct {
				TranscriptionConfig struct {
					LanguageCodes []string `json:"language_codes"`
				} `json:"transcription_config"`
			} `json:"generation_config"`
		}
		raw, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/v1beta/interactions" || json.Unmarshal(raw, &in) != nil || len(in.Input) != 1 {
			http.Error(w, "bad", 400)
			return
		}
		audio, _ := base64.StdEncoding.DecodeString(in.Input[0].Data)
		f.mu.Lock()
		f.calls++
		f.keys = append(f.keys, r.Header.Get("x-goog-api-key"))
		f.model = strings.TrimPrefix(in.Model, "models/")
		f.lang = ""
		if l := in.GenerationConfig.TranscriptionConfig.LanguageCodes; len(l) > 0 {
			f.lang = l[0]
		}
		f.file, f.mime = string(audio), in.Input[0].MimeType
		status, body, delay := f.status, f.body, f.delay
		f.mu.Unlock()
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		if status != 0 {
			w.WriteHeader(status)
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeSTT) sentKeys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.keys...)
}

func (f *fakeSTT) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// sttAnswer is a Gemini Transcribe answer with words as word_info
// annotations.
func sttAnswer(words ...stt.Word) string {
	var ann, text []string
	for _, w := range words {
		ann = append(ann, fmt.Sprintf(`{"type":"word_info","text":%q,"start_offset":"%gs","end_offset":"%gs"}`, w.Text, w.Start, w.End))
		text = append(text, w.Text)
	}
	return fmt.Sprintf(`{"status":"completed","steps":[{"type":"model_output","content":[{"type":"text","text":%q,"annotations":[%s]}]}]}`,
		strings.Join(text, " "), strings.Join(ann, ","))
}

// fetchWords are three words in two segments ("Halo semua", "lagi").
var fetchWords = sttAnswer(stt.Word{Text: "Halo", Start: 0, End: 0.4}, stt.Word{Text: "semua", Start: 0.5, End: 1.0},
	stt.Word{Text: "lagi", Start: 2.5, End: 3.0})

// narrWords are the words of narrJSON as heard.
var narrWords = sttAnswer(stt.Word{Text: "Halo", Start: 0, End: 0.3}, stt.Word{Text: "semua", Start: 0.3, End: 0.7},
	stt.Word{Text: "selamat", Start: 0.9, End: 1.2}, stt.Word{Text: "datang", Start: 1.2, End: 1.5},
	stt.Word{Text: "Ini", Start: 1.6, End: 1.8}, stt.Word{Text: "baris", Start: 1.8, End: 2.0},
	stt.Word{Text: "dua", Start: 2.0, End: 2.4})
