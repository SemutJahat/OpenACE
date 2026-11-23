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
