package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"openace/internal/secrets"
)

func secretsEnv(t *testing.T) *testEnv {
	t.Helper()
	return newEnvWith(t, func(c *Config) {
		b, err := secrets.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		c.Secrets = b
	})
}

func TestCredentialsNeverReturnValue(t *testing.T) {
	e := secretsEnv(t)
	ch, cancel := e.srv.events.subscribe()
	defer cancel()
	const key = "AIza-super-secret-123"

	code, body := e.do(t, "GET", "/api/credentials", nil)
	if code != 200 || strings.Contains(string(body), `"set":true`) {
		t.Fatalf("%d %s", code, body)
	}
	for _, p := range []string{"gemini", "openai"} {
		if !strings.Contains(string(body), `"provider":"`+p+`"`) {
			t.Fatalf("missing %s in %s", p, body)
		}
	}
	if strings.Contains(string(body), "elevenlabs") {
		t.Fatalf("elevenlabs listed: %s", body)
	}
	if code, b := e.do(t, "PUT", "/api/credentials/gemini", map[string]string{"value": key}); code != 204 {
		t.Fatalf("%d %s", code, b)
	}
	code, body = e.do(t, "GET", "/api/credentials", nil)
	if code != 200 || strings.Contains(string(body), key) || !strings.Contains(string(body), `"set":true`) ||
		!strings.Contains(string(body), `"updatedAt"`) {
		t.Fatalf("%d %s", code, body)
	}
	// Stored encrypted.
	keys, err := e.st.AccountKeys(context.Background(), "gemini")
	if err != nil || len(keys) != 1 || strings.Contains(string(keys[0].Sealed), key) {
		t.Fatalf("stored plaintext: %v", err)
	}
	got, err := e.srv.Credential(context.Background(), "gemini")
	if err != nil || got != key {
		t.Fatalf("Credential: %q %v", got, err)
	}
	select {
	case ev := <-ch:
		if strings.Contains(string(ev), key) {
			t.Fatal("key in event")
		}
	case <-time.After(50 * time.Millisecond):
	}
	if code, _ := e.do(t, "DELETE", "/api/credentials/gemini", nil); code != 204 {
		t.Fatal(code)
	}
	_, err = e.srv.Credential(context.Background(), "gemini")
	if !errors.Is(err, ErrNoCredential) || err.Error() != "the gemini key is not set on the Service keys page" {
		t.Fatalf("got %v", err)
	}
}

func TestUnknownProvider400(t *testing.T) {
	e := secretsEnv(t)
	if code, _ := e.do(t, "PUT", "/api/credentials/nope", map[string]string{"value": "x"}); code != 400 {
		t.Fatal(code)
	}
	// ElevenLabs is no longer a provider.
	if code, _ := e.do(t, "PUT", "/api/credentials/elevenlabs", map[string]string{"value": "x"}); code != 400 {
		t.Fatal(code)
	}
	if code, _ := e.do(t, "PUT", "/api/credentials/gemini", map[string]string{"value": "  "}); code != 400 {
		t.Fatal(code)
	}
}

func TestCredentialsNoSecrets503(t *testing.T) {
	e := newEnv(t)
	if code, _ := e.do(t, "GET", "/api/credentials", nil); code != http.StatusServiceUnavailable {
		t.Fatal(code)
	}
	if code, _ := e.do(t, "PUT", "/api/credentials/gemini", map[string]string{"value": "x"}); code != 503 {
		t.Fatal(code)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	e := secretsEnv(t)
	if code, b := e.do(t, "PUT", "/api/settings", map[string]string{"tts.voice": "abc", "tts.gemini.model": "m"}); code != 204 {
		t.Fatalf("%d %s", code, b)
	}
	code, body := e.do(t, "GET", "/api/settings", nil)
	if code != 200 || !strings.Contains(string(body), `"tts.voice":"abc"`) || !strings.Contains(string(body), `"tts.gemini.model":"m"`) {
		t.Fatalf("%d %s", code, body)
	}
	if code, _ := e.do(t, "PUT", "/api/settings", map[string]string{"bogus": "x"}); code != 400 {
		t.Fatal(code)
	}
	// The ElevenLabs model setting is gone.
	if code, _ := e.do(t, "PUT", "/api/settings", map[string]string{"tts.model": "x"}); code != 400 {
		t.Fatal(code)
	}
	if v, _ := e.st.GetSetting(context.Background(), "bogus"); v != "" {
		t.Fatal("unknown key stored")
	}
}
