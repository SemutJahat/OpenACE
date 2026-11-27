package stt

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openace/internal/tools/apifault"
)

const wordsAnswer = `{"status":"completed","steps":[
{"type":"user_input","content":[{"type":"text","text":"ignored"}]},
{"type":"model_output","content":[{"type":"text","text":"Halo semua","annotations":[
{"type":"word_info","text":"Halo","start_offset":"0.100s","end_offset":"0.400s"},
{"type":"other","text":"x"},
{"type":"word_info","text":"semua","start_offset":"1.5s","end_offset":2}]}]}]}`

func writeAudio(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

type seenRequest struct {
	path, key string
	body      map[string]any
}

func fakeGemini(t *testing.T, status int, answer string) (*httptest.Server, *[]seenRequest) {
	t.Helper()
	var seen []seenRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		seen = append(seen, seenRequest{r.URL.Path, r.Header.Get("x-goog-api-key"), body})
		w.WriteHeader(status)
		io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	return srv, &seen
}

func TestTranscribeRequest(t *testing.T) {
	srv, seen := fakeGemini(t, 200, wordsAnswer)
	c := &Client{BaseURL: srv.URL}
	mp3 := writeAudio(t, "a.mp3", []byte("ID3fake"))
	if _, err := c.Transcribe(context.Background(), "KEY1", "", "id", mp3); err != nil {
		t.Fatal(err)
	}
	r := (*seen)[0]
	if r.path != "/v1beta/interactions" || r.key != "KEY1" || r.body["model"] != "models/gemini-3.5-transcribe" {
		t.Fatalf("request %+v", r)
	}
	in := r.body["input"].([]any)
	item := in[0].(map[string]any)
	if len(in) != 1 || item["type"] != "audio" || item["mime_type"] != "audio/mpeg" ||
		item["data"] != base64.StdEncoding.EncodeToString([]byte("ID3fake")) {
		t.Fatalf("input %+v", in)
	}
	tc := r.body["generation_config"].(map[string]any)["transcription_config"].(map[string]any)
	mode, _ := json.Marshal(tc["mode"])
	if string(mode) != `{"timestamp_granularities":["word"],"type":"verbatim"}` {
		t.Fatalf("mode %s", mode)
	}
	langs, _ := json.Marshal(tc["language_codes"])
	if string(langs) != `["id-ID"]` {
		t.Fatalf("language_codes %s", langs)
	}

	// A WAV with no language: audio/wav and no language_codes at all; a
	// model set by the caller is used.
	wav := writeAudio(t, "n.wav", []byte("RIFFfake"))
	if _, err := c.Transcribe(context.Background(), "KEY1", "my-model", "", wav); err != nil {
		t.Fatal(err)
	}
	r = (*seen)[1]
	item = r.body["input"].([]any)[0].(map[string]any)
	tc = r.body["generation_config"].(map[string]any)["transcription_config"].(map[string]any)
	if item["mime_type"] != "audio/wav" || r.body["model"] != "models/my-model" {
		t.Fatalf("wav request %+v", r.body)
	}
	if _, ok := tc["language_codes"]; ok {
		t.Fatalf("language_codes sent without a language: %+v", tc)
	}
}

func TestTranscribeParsesWords(t *testing.T) {
	srv, _ := fakeGemini(t, 200, wordsAnswer)
	res, err := (&Client{BaseURL: srv.URL}).Transcribe(context.Background(), "k", "", "", writeAudio(t, "a.mp3", []byte("x")))
	if err != nil {
		t.Fatal(err)
	}
	want := []Word{{"Halo", 0.1, 0.4}, {"semua", 1.5, 2}}
	if len(res.Words) != 2 || res.Words[0] != want[0] || res.Words[1] != want[1] {
		t.Fatalf("words %+v", res.Words)
	}
}

func TestTranscribeNoWordTimings(t *testing.T) {
	srv, _ := fakeGemini(t, 200, `{"status":"completed","steps":[{"type":"model_output","content":[{"type":"text","text":"Halo semua"}]}]}`)
	_, err := (&Client{BaseURL: srv.URL}).Transcribe(context.Background(), "k", "", "", writeAudio(t, "a.mp3", []byte("x")))
	if err == nil || err.Error() != "transcription failed: no word timings in the answer" {
		t.Fatalf("got %v", err)
	}
}

func TestTranscribeErrors(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   string
		reason string
	}{
		{401, `{}`, "the Gemini key was refused", ""},
		{403, `{"error":{"message":"denied SECRETKEY"}}`, "the Gemini key was refused", ""},
		{400, `{"error":{"code":400,"message":"API key not valid. SECRETKEY","status":"INVALID_ARGUMENT","details":[{"reason":"API_KEY_INVALID"}]}}`, "the Gemini key was refused", "API_KEY_INVALID"},
		{429, `{"error":{"status":"RESOURCE_EXHAUSTED","message":"quota SECRETKEY"}}`, "transcription failed: 429 quota ***", "RESOURCE_EXHAUSTED"},
		{500, `not json`, "transcription failed: 500 Internal Server Error", ""},
	}
	for _, tc := range cases {
		srv, _ := fakeGemini(t, tc.status, tc.body)
		_, err := (&Client{BaseURL: srv.URL}).Transcribe(context.Background(), "SECRETKEY", "", "", writeAudio(t, "a.mp3", []byte("x")))
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != tc.status || ae.Reason != tc.reason || err.Error() != tc.want {
			t.Errorf("%d: %v (%+v)", tc.status, err, ae)
		}
		if err != nil && strings.Contains(err.Error(), "SECRETKEY") {
			t.Errorf("%d: key leaked: %v", tc.status, err)
		}
	}
}

func TestTranscribeTooLarge(t *testing.T) {
	srv, seen := fakeGemini(t, 200, wordsAnswer)
	big := writeAudio(t, "big.mp3", make([]byte, MaxInlineAudio+1))
	_, err := (&Client{BaseURL: srv.URL}).Transcribe(context.Background(), "k", "", "", big)
	if !errors.Is(err, ErrAudioTooLarge) || err.Error() != "transcription failed: the audio is too large to send (over 14 MB)" {
		t.Fatalf("got %v", err)
	}
	if len(*seen) != 0 {
		t.Fatal("server called")
	}
}

func TestLanguageCode(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "id": "id-ID", "en": "en-US", "ms": "ms-MY", "jv": "jv-ID", "su": "su-ID", "ja": "ja-JP",
		"ko": "ko-KR", "zh": "cmn-Hans-CN", "es": "es-ES", "pt": "pt-BR", "fr": "fr-FR", "de": "de-DE",
		"ar": "ar-SA", "hi": "hi-IN", "th": "th-TH", "vi": "vi-VN", "pt-BR": "pt-BR", "xx": "", " ID ": "id-ID",
	} {
		if got := LanguageCode(in); got != want {
			t.Errorf("LanguageCode(%q) = %q, want %q", in, got, want)
		}
	}
}

// An absent or null offset is zero (proto3 JSON leaves zero values out);
// it never fails the whole transcription.
func TestTranscribeAbsentOffsetIsZero(t *testing.T) {
	srv, _ := fakeGemini(t, 200, `{"status":"completed","steps":[{"type":"model_output","content":[{"type":"text","annotations":[
{"type":"word_info","text":"Halo","end_offset":"0.4s"},
{"type":"word_info","text":"semua","start_offset":null,"end_offset":"1s"}]}]}]}`)
	res, err := (&Client{BaseURL: srv.URL}).Transcribe(context.Background(), "k", "", "", writeAudio(t, "a.mp3", []byte("x")))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Words) != 2 || res.Words[0] != (Word{"Halo", 0, 0.4}) || res.Words[1] != (Word{"semua", 0, 1}) {
		t.Fatalf("words %+v", res.Words)
	}
}

// An answer that is not completed is refused, never taken as the whole
// transcription.
func TestTranscribeIncompleteRefused(t *testing.T) {
	for _, status := range []string{"incomplete", "in_progress", "failed"} {
		srv, _ := fakeGemini(t, 200, `{"status":"`+status+`","steps":[{"type":"model_output","content":[{"type":"text","annotations":[
{"type":"word_info","text":"Halo","start_offset":"0s","end_offset":"0.4s"}]}]}]}`)
		_, err := (&Client{BaseURL: srv.URL}).Transcribe(context.Background(), "k", "", "", writeAudio(t, "a.mp3", []byte("x")))
		if err == nil || err.Error() != "transcription failed: the answer is "+status {
			t.Errorf("%s: got %v", status, err)
		}
	}
}

func TestTranscribeAccountFault(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   apifault.Kind
	}{
		{429, `{"error":{"status":"RESOURCE_EXHAUSTED","message":"Quota exceeded for metric: requests_per_day SECRETKEY"}}`, apifault.Quota},
		{429, `{"error":{"status":"RESOURCE_EXHAUSTED","message":"slow down"}}`, apifault.Rate},
		{429, geminiQuotaBody("GenerateRequestsPerMinutePerProjectPerModel-FreeTier"), apifault.Rate},
		{429, geminiQuotaBody("GenerateRequestsPerDayPerProjectPerModel-FreeTier"), apifault.Quota},
		{401, `{}`, apifault.Refused},
		{500, `{}`, apifault.None},
	}
	for _, tc := range cases {
		srv, _ := fakeGemini(t, tc.status, tc.body)
		_, err := (&Client{BaseURL: srv.URL}).Transcribe(context.Background(), "SECRETKEY", "", "", writeAudio(t, "a.mp3", []byte("x")))
		var f apifault.Faulter
		if !errors.As(err, &f) || f.AccountFault() != tc.want {
			t.Errorf("%d: %v", tc.status, err)
		}
	}
}

// geminiQuotaBody is a Gemini 429 as it really comes: the same message for
// every limit, with the limit named only in the QuotaFailure violation.
func geminiQuotaBody(quotaID string) string {
	return `{"error":{"code":429,"message":"You exceeded your current quota, please check your plan and billing details. For more information on this error, head to: https://ai.google.dev/gemini-api/docs/rate-limits.","status":"RESOURCE_EXHAUSTED","details":[{"@type":"type.googleapis.com/google.rpc.QuotaFailure","violations":[{"quotaMetric":"generativelanguage.googleapis.com/generate_content_free_tier_requests","quotaId":"` + quotaID + `","quotaValue":"15"}]},{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"26s"}]}}`
}
