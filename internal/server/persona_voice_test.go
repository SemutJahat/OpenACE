package server

import (
	"encoding/json"
	"strings"
	"testing"

	"openace/internal/store"
)

func TestPersonaVoiceNotInMD(t *testing.T) {
	id, _ := json.Marshal(map[string]string{"slogan": "Halo", "voice": "zzvoicezz"})
	md := personaMD(store.Persona{Name: "N", Identity: id})
	if !strings.Contains(md, "Halo") || strings.Contains(md, "zzvoicezz") {
		t.Fatal(md)
	}
}

// persona.md always has a Language section, since prompts send a persona
// production to it; an empty field says how to choose.
func TestPersonaMDLanguage(t *testing.T) {
	bare := personaMD(store.Persona{Name: "Bare", Identity: []byte(`{}`)})
	if !strings.Contains(bare, "## Language\n\nNot set.") {
		t.Fatalf("bare persona.md: %s", bare)
	}
	set := personaMD(store.Persona{Name: "Set", Identity: []byte(`{"language":"Casual Indonesian"}`)})
	if !strings.Contains(set, "## Language\n\nCasual Indonesian\n") {
		t.Fatalf("persona.md: %s", set)
	}
}
