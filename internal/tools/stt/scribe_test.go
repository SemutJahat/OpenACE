package stt

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func audioFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "audio.mp3")
	if err := os.WriteFile(p, []byte("ID3fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTranscribeSendsMultipart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/speech-to-text" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("xi-api-key"); got != "k-123" {
			t.Errorf("xi-api-key = %q", got)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		want := map[string]string{"model_id": "scribe_v2", "language_code": "id", "timestamps_granularity": "word", "tag_audio_events": "false"}
		for k, v := range want {
			if got := r.FormValue(k); got != v {
				t.Errorf("field %s = %q, want %q", k, got, v)
			}
		}
		f, h, err := r.FormFile("file")
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
		if h.Filename != "audio.mp3" {
			t.Errorf("filename = %q", h.Filename)
		}
		w.Write([]byte(`{"language_code":"ind","words":[{"text":"halo","start":0,"end":0.5,"type":"word"}]}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL}
	res, err := c.Transcribe(context.Background(), "k-123", "scribe_v2", "id", audioFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if res.Language != "ind" || len(res.Words) != 1 || res.Words[0].Text != "halo" || res.Words[0].End != 0.5 {
		t.Errorf("result = %+v", res)
	}
}

func TestTranscribeOmitsEmptyLanguage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseMultipartForm(1 << 20)
		if _, ok := r.MultipartForm.Value["language_code"]; ok {
			t.Error("language_code sent for empty lang")
		}
		w.Write([]byte(`{"words":[]}`))
	}))
	defer srv.Close()
	if _, err := (&Client{BaseURL: srv.URL}).Transcribe(context.Background(), "k", "scribe_v2", "", audioFile(t)); err != nil {
		t.Fatal(err)
	}
}

func TestTranscribeSkipsAudioEvents(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"language_code":"en","words":[
			{"text":"hi","start":0,"end":1,"type":"word"},
			{"text":" ","start":1,"end":1.1,"type":"spacing"},
			{"text":"(laughs)","start":1.1,"end":2,"type":"audio_event"},
			{"text":"there","start":2,"end":3,"type":"word"}]}`))
	}))
	defer srv.Close()
	res, err := (&Client{BaseURL: srv.URL}).Transcribe(context.Background(), "k", "m", "en", audioFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Words) != 2 || res.Words[0].Text != "hi" || res.Words[1].Text != "there" {
		t.Errorf("words = %+v", res.Words)
	}
}

func TestSegmentsSplitOnPauseAndLength(t *testing.T) {
	var ws []Word
	// 13 words back to back: split 12 + 1.
	for i := 0; i < 13; i++ {
		ws = append(ws, Word{Text: "w", Start: float64(i) * 0.3, End: float64(i)*0.3 + 0.2})
	}
	segs := Segments(ws)
	if len(segs) != 2 || segs[0].Text != strings.TrimSpace(strings.Repeat("w ", 12)) || segs[1].Text != "w" {
		t.Fatalf("length split = %+v", segs)
	}
	if segs[0].Start != 0 || segs[0].End != 11*0.3+0.2 {
		t.Errorf("timing = %+v", segs[0])
	}
	// A pause over 0.8s splits; exactly 0.8s does not.
	segs = Segments([]Word{
		{Text: "a", Start: 0, End: 1}, {Text: "b", Start: 1.5, End: 2},
		{Text: "c", Start: 2.9, End: 3},
	})
	if len(segs) != 2 || segs[0].Text != "a b" || segs[1].Text != "c" || segs[1].Start != 2.9 {
		t.Errorf("pause split = %+v", segs)
	}
	if got := Segments(nil); len(got) != 0 {
		t.Errorf("nil = %+v", got)
	}
}

func TestErrorNeverContainsKey(t *testing.T) {
	const key = "sk-secret-key"
	status := 401
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		w.Write([]byte(`{"detail":{"message":"bad key ` + key + ` used"}}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL}
	_, err := c.Transcribe(context.Background(), key, "m", "", audioFile(t))
	if err == nil || err.Error() != "the ElevenLabs key was rejected" {
		t.Errorf("401 err = %v", err)
	}
	status = 422
	_, err = c.Transcribe(context.Background(), key, "m", "", audioFile(t))
	if err == nil || strings.Contains(err.Error(), key) || !strings.HasPrefix(err.Error(), "transcription failed: 422 ") {
		t.Errorf("422 err = %v", err)
	}
}
