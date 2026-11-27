package tts

import (
	"errors"
	"testing"
)

func TestParseVoiceRef(t *testing.T) {
	r, err := ParseVoiceRef(" gemini:kore ")
	if err != nil || r != (VoiceRef{ProviderGemini, "Kore"}) || r.String() != "gemini:Kore" {
		t.Fatalf("gemini: %+v %v %q", r, err, r.String())
	}
	_, err = ParseVoiceRef("gemini:Nope")
	var ie InputError
	if !errors.As(err, &ie) || err.Error() != "unknown Gemini voice: Nope" {
		t.Fatalf("unknown: %v", err)
	}
	for _, s := range []string{"abc123", "elevenlabs:abc123", "elevenlabs:"} {
		if _, err := ParseVoiceRef(s); !errors.As(err, &ie) || err.Error() != "ElevenLabs voices are no longer supported; pick a Gemini voice" {
			t.Fatalf("%q: %v", s, err)
		}
	}
	if r, err := ParseVoiceRef(""); err != nil || r != (VoiceRef{}) {
		t.Fatalf("empty: %+v %v", r, err)
	}
}

func TestGeminiVoices(t *testing.T) {
	if len(GeminiVoices) != 30 {
		t.Fatalf("len = %d", len(GeminiVoices))
	}
	seen := map[string]bool{}
	for _, v := range GeminiVoices {
		if seen[v.Name] {
			t.Fatalf("duplicate %s", v.Name)
		}
		seen[v.Name] = true
	}
	if GeminiVoices[3] != (GeminiVoice{"Kore", "Firm"}) {
		t.Fatalf("Kore = %+v", GeminiVoices[3])
	}
}
