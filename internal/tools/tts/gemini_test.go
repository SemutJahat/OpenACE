package tts

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openace/internal/tools/apifault"
)

func audioReply(items ...map[string]any) string {
	b, _ := json.Marshal(map[string]any{"steps": []map[string]any{
		{"type": "model_output", "content": items},
	}})
	return string(b)
}

func audioItem(b []byte) map[string]any {
	return map[string]any{"type": "audio", "data": base64.StdEncoding.EncodeToString(b)}
}

func TestGeminiSpeakRequestAndSingleWAV(t *testing.T) {
	wav := testWAV(24000, 1)
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/interactions" || r.Header.Get("x-goog-api-key") != "k" {
			t.Errorf("path %s key %q", r.URL.Path, r.Header.Get("x-goog-api-key"))
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		_, _ = io.WriteString(w, audioReply(audioItem(wav)))
	}))
	defer srv.Close()
	c := &GeminiClient{BaseURL: srv.URL}
	sc := Script{Style: "hangat", Lines: []ScriptLine{{"Halo", "tegas"}, {"Dunia", ""}}}
	out, err := c.Speak(context.Background(), "k", "gemini-3.8-flash-tts", "Kore", sc)
	if err != nil || string(out) != string(wav) {
		t.Fatalf("out equal=%v err=%v", string(out) == string(wav), err)
	}
	if gotBody["model"] != "gemini-3.8-flash-tts" {
		t.Errorf("model = %v", gotBody["model"])
	}
	if rf := gotBody["response_format"].(map[string]any); rf["type"] != "audio" {
		t.Errorf("response_format = %v", rf)
	}
	gc := gotBody["generation_config"].(map[string]any)
	if v := gc["speech_config"].([]any)[0].(map[string]any)["voice"]; v != "Kore" {
		t.Errorf("voice = %v", v)
	}
	content := gotBody["input"].([]any)[0].(map[string]any)["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("content len %d", len(content))
	}
	first := content[0].(map[string]any)
	ann := first["annotations"].([]any)[0].(map[string]any)
	if first["text"] != "Halo" || ann["type"] != "speech_metadata" || ann["style"] != "hangat; tegas" {
		t.Errorf("first = %v", first)
	}
	second := content[1].(map[string]any)
	if ann := second["annotations"].([]any)[0].(map[string]any); ann["style"] != "hangat" {
		t.Errorf("second style = %v", ann)
	}
}

func TestGeminiSpeakNoStyleOmitsAnnotation(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		_, _ = io.WriteString(w, audioReply(audioItem(testWAV(24000, 1))))
	}))
	defer srv.Close()
	c := &GeminiClient{BaseURL: srv.URL}
	if _, err := c.Speak(context.Background(), "k", "m", "Kore", ScriptFromText("Halo")); err != nil {
		t.Fatal(err)
	}
	item := gotBody["input"].([]any)[0].(map[string]any)["content"].([]any)[0].(map[string]any)
	if _, has := item["annotations"]; has {
		t.Errorf("annotations present: %v", item)
	}
}

func TestGeminiSpeakJoinsParts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, audioReply(audioItem(testWAV(24000, 1)), audioItem(testWAV(24000, 2))))
	}))
	defer srv.Close()
	c := &GeminiClient{BaseURL: srv.URL}
	out, err := c.Speak(context.Background(), "k", "m", "Kore", ScriptFromText("a\nb"))
	if err != nil {
		t.Fatal(err)
	}
	if d, err := WAVDuration(out); err != nil || math.Abs(d-3) > 1e-9 {
		t.Fatalf("duration %v %v", d, err)
	}
	if n := strings.Count(string(out), "RIFF"); n != 1 {
		t.Fatalf("RIFF headers: %d", n)
	}
}

func TestGeminiSpeakWrapsRawPCM(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, audioReply(map[string]any{
			"type": "audio", "mimeType": "audio/l16;rate=24000",
			"data": base64.StdEncoding.EncodeToString(make([]byte, 48000)),
		}))
	}))
	defer srv.Close()
	out, err := (&GeminiClient{BaseURL: srv.URL}).Speak(context.Background(), "k", "m", "Kore", ScriptFromText("a"))
	if err != nil {
		t.Fatal(err)
	}
	if d, err := WAVDuration(out); err != nil || math.Abs(d-1) > 1e-9 {
		t.Fatalf("duration %v %v", d, err)
	}
}

func TestGeminiSpeakErrors(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   string
		not    string
	}{
		{401, `{}`, "the Gemini key was rejected", ""},
		{403, `{}`, "the Gemini key was rejected", ""},
		{400, `{"error":{"code":400,"message":"API key not valid. Please pass a valid API key. SECRETKEY","status":"INVALID_ARGUMENT","details":[{"reason":"API_KEY_INVALID"}]}}`, "the Gemini key was rejected", "SECRETKEY"},
		{400, `{"error":{"message":"API key not valid. Please pass a valid API key."}}`, "the Gemini key was rejected", ""},
		{400, `{"error":{"message":"bad request SECRETKEY","status":"INVALID_ARGUMENT"}}`, "Gemini: 400 bad request ***", "SECRETKEY"},
		{500, `{"error":{"message":"bad key SECRETKEY here"}}`, "Gemini: 500 bad key *** here", "SECRETKEY"},
		{429, `not json`, "Gemini: 429 Too Many Requests", ""},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		}))
		_, err := (&GeminiClient{BaseURL: srv.URL}).Speak(context.Background(), "SECRETKEY", "m", "Kore", ScriptFromText("a"))
		srv.Close()
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != tc.status || err.Error() != tc.want {
			t.Errorf("%d: %v", tc.status, err)
		}
		if tc.not != "" && strings.Contains(err.Error(), tc.not) {
			t.Errorf("key leaked: %v", err)
		}
	}
}

func TestGeminiSpeakNoAudio(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, audioReply(map[string]any{"type": "text", "text": "hi"}))
	}))
	defer srv.Close()
	_, err := (&GeminiClient{BaseURL: srv.URL}).Speak(context.Background(), "k", "m", "Kore", ScriptFromText("a"))
	if !errors.Is(err, ErrNoAudio) {
		t.Fatalf("%v", err)
	}
}

func TestGeminiSpeakAccountFault(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   apifault.Kind
	}{
		{429, `{"error":{"status":"RESOURCE_EXHAUSTED","message":"Quota exceeded for metric: requests_per_day SECRETKEY"}}`, apifault.Quota},
		{429, `{"error":{"status":"RESOURCE_EXHAUSTED","message":"slow down"}}`, apifault.Rate},
		{429, geminiQuotaBody("GenerateRequestsPerMinutePerProjectPerModel-FreeTier"), apifault.Rate},
		{429, geminiQuotaBody("GenerateRequestsPerDayPerProjectPerModel-FreeTier"), apifault.Quota},
		{403, `{"error":{"message":"Quota exceeded: requests per day"}}`, apifault.Quota},
		{403, `{}`, apifault.Refused},
		{400, `{"error":{"message":"x","details":[{"reason":"API_KEY_INVALID"}]}}`, apifault.Refused},
		{400, `{"error":{"message":"bad request"}}`, apifault.None},
		{500, `{}`, apifault.None},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		}))
		_, err := (&GeminiClient{BaseURL: srv.URL}).Speak(context.Background(), "SECRETKEY", "m", "Kore", ScriptFromText("a"))
		srv.Close()
		var f apifault.Faulter
		if !errors.As(err, &f) || f.AccountFault() != tc.want {
			t.Errorf("%d %s: %v", tc.status, tc.body, err)
		}
	}
}

// geminiQuotaBody is a Gemini 429 as it really comes: the same message for
// every limit, with the limit named only in the QuotaFailure violation.
func geminiQuotaBody(quotaID string) string {
	return `{"error":{"code":429,"message":"You exceeded your current quota, please check your plan and billing details. For more information on this error, head to: https://ai.google.dev/gemini-api/docs/rate-limits.","status":"RESOURCE_EXHAUSTED","details":[{"@type":"type.googleapis.com/google.rpc.QuotaFailure","violations":[{"quotaMetric":"generativelanguage.googleapis.com/generate_content_free_tier_requests","quotaId":"` + quotaID + `","quotaValue":"15"}]},{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"26s"}]}}`
}
