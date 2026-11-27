package tts

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSpeakParsesAudioAndAlignment(t *testing.T) {
	var got struct {
		path, key string
		body      map[string]any
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path = r.Method + " " + r.URL.EscapedPath()
		got.key = r.Header.Get("xi-api-key")
		_ = json.NewDecoder(r.Body).Decode(&got.body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"audio_base64":"` + base64.StdEncoding.EncodeToString([]byte("ID3mp3")) + `",
			"alignment":{"characters":["H","i"," ","a"],
			"character_start_times_seconds":[0,0.1,0.2,0.3],
			"character_end_times_seconds":[0.1,0.2,0.3,0.45]}}`))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL}
	audio, a, err := c.Speak(context.Background(), "k-123", "voice/1", "eleven_multilingual_v2", "Hi a")
	if err != nil {
		t.Fatal(err)
	}
	if string(audio) != "ID3mp3" {
		t.Fatalf("audio %q", audio)
	}
	if got.path != "POST /v1/text-to-speech/voice%2F1/with-timestamps" || got.key != "k-123" {
		t.Fatalf("request %q key %q", got.path, got.key)
	}
	if got.body["text"] != "Hi a" || got.body["model_id"] != "eleven_multilingual_v2" || got.body["output_format"] != "mp3_44100_128" {
		t.Fatalf("body %v", got.body)
	}
	if len(a.Characters) != 4 || a.Characters[3] != "a" || a.End[3] != 0.45 || a.Start[1] != 0.1 {
		t.Fatalf("alignment %+v", a)
	}
	// The alignment marshals back to ElevenLabs' own field names.
	b, _ := json.Marshal(a)
	if !strings.Contains(string(b), `"character_start_times_seconds"`) || !strings.Contains(string(b), `"characters"`) {
		t.Fatalf("marshal %s", b)
	}
}

func TestWordsFromCharacters(t *testing.T) {
	a := Alignment{
		Characters: []string{" ", "H", "a", "i", " ", " ", "d", "u", "n", "i", "a", "\n", "!"},
		Start:      []float64{0, 0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 0.9, 1.0, 1.1, 1.2},
		End:        []float64{0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 0.9, 1.0, 1.1, 1.2, 1.3},
	}
	w := Words(a)
	want := []Word{{"Hai", 0.1, 0.4}, {"dunia", 0.6, 1.1}, {"!", 1.2, 1.3}}
	if len(w) != len(want) {
		t.Fatalf("got %+v", w)
	}
	for i := range want {
		if w[i] != want[i] {
			t.Fatalf("word %d: %+v, want %+v", i, w[i], want[i])
		}
	}
	if w := Words(Alignment{}); w == nil || len(w) != 0 {
		t.Fatalf("empty: %#v", w)
	}
	// Ragged times never panic.
	if w := Words(Alignment{Characters: []string{"a", "b"}, Start: []float64{0}}); len(w) != 1 || w[0].Text != "ab" {
		t.Fatalf("ragged: %+v", w)
	}
}

func TestKeyRejected401Message(t *testing.T) {
	const key = "sk_elevenlabs_SECRET"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":{"status":"invalid_api_key","message":"Invalid API key: ` + r.Header.Get("xi-api-key") + `"}}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL}
	_, _, err := c.Speak(context.Background(), key, "v", "m", "halo")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || err.Error() != "the ElevenLabs key was rejected" || strings.Contains(err.Error(), key) {
		t.Fatalf("speak: %v", err)
	}
	_, err = c.Voices(context.Background(), key)
	if err == nil || err.Error() != "the ElevenLabs key was rejected" {
		t.Fatalf("voices: %v", err)
	}
}

func TestOtherStatusMessage(t *testing.T) {
	const key = "sk_elevenlabs_SECRET"
	cases := map[string]string{
		`{"detail":{"status":"voice_not_found","message":"Voice ` + key + ` not found"}}`: "ElevenLabs: 404 Voice *** not found",
		`{"detail":"quota habis"}`: "ElevenLabs: 404 quota habis",
		`bukan json`:               "ElevenLabs: 404 Not Found",
		`{"detail":[{"loc":["body","text"],"msg":"teks ` + key + ` salah","type":"value_error"},{"msg":"kedua"}]}`: "ElevenLabs: 404 teks *** salah",
		`{"detail":[{"msg":"` + strings.Repeat("y", 300) + `"}]}`:                                                  "ElevenLabs: 404 " + strings.Repeat("y", 200),
		`{"detail":[]}`: "ElevenLabs: 404 Not Found",
		`{"detail":"` + strings.Repeat("x", 300) + `"}`: "ElevenLabs: 404 " + strings.Repeat("x", 200),
	}
	for body, want := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(body))
		}))
		_, _, err := (&Client{BaseURL: srv.URL}).Speak(context.Background(), key, "v", "m", "halo")
		srv.Close()
		if err == nil || err.Error() != want {
			t.Fatalf("body %s: got %v, want %q", body, err, want)
		}
	}
}

func TestVoices(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method+" "+r.URL.Path != "GET /v1/voices" || r.Header.Get("xi-api-key") != "k" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"voices":[{"voice_id":"v1","name":"Rani","labels":{"accent":"id"}},{"voice_id":"v2","name":"Budi"}]}`))
	}))
	defer srv.Close()
	vs, err := (&Client{BaseURL: srv.URL}).Voices(context.Background(), "k")
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 2 || vs[0].ID != "v1" || vs[0].Name != "Rani" || vs[0].Labels["accent"] != "id" || vs[1].Labels == nil {
		t.Fatalf("%+v", vs)
	}
}

func TestSpeakWithoutAlignmentFails(t *testing.T) {
	for _, body := range []string{
		`{"audio_base64":"SUQz"}`,
		`{"audio_base64":"SUQz","alignment":null}`,
		`{"audio_base64":"SUQz","alignment":{"characters":[],"character_start_times_seconds":[],"character_end_times_seconds":[]}}`,
		`{"audio_base64":"SUQz","alignment":{"characters":["a"],"character_start_times_seconds":[0],"character_end_times_seconds":[]}}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		audio, _, err := (&Client{BaseURL: srv.URL}).Speak(context.Background(), "k", "v", "m", "a")
		srv.Close()
		if !errors.Is(err, ErrNoAlignment) || err.Error() != "ElevenLabs did not return alignment" || audio != nil {
			t.Fatalf("body %s: %v", body, err)
		}
	}
}
