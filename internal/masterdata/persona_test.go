package masterdata

import (
	"strings"
	"testing"
)

func TestPersonaVoice(t *testing.T) {
	ok := PersonaIdentity{Voice: "abc123"}
	if err := ok.Clean(); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"a b", strings.Repeat("a", 101)} {
		p := PersonaIdentity{Voice: v}
		if err := p.Clean(); err == nil || err.Error() != "suara tidak valid" {
			t.Fatalf("%q: %v", v, err)
		}
	}
	p := PersonaIdentity{Voice: strings.Repeat("a", 100)}
	if err := p.Clean(); err != nil {
		t.Fatal(err)
	}
}
