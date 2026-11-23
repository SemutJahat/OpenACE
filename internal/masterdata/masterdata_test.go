package masterdata

import (
	"strings"
	"testing"
)

func TestSourceKeyFromURL(t *testing.T) {
	cases := map[string]string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=3":               "youtube:dQw4w9WgXcQ",
		"https://youtu.be/dQw4w9WgXcQ?si=x":                             "youtube:dQw4w9WgXcQ",
		"https://youtube.com/shorts/dQw4w9WgXcQ":                        "youtube:dQw4w9WgXcQ",
		"https://m.youtube.com/watch?v=dQw4w9WgXcQ":                     "youtube:dQw4w9WgXcQ",
		"https://www.tiktok.com/@a.b/video/7301234567890123456?lang=id": "tiktok:7301234567890123456",
		"https://www.instagram.com/reel/C1a2B3c4D5e/":                   "instagram:C1a2B3c4D5e",
		"https://www.instagram.com/reels/C1a2B3c4D5e":                   "instagram:C1a2B3c4D5e",
		"https://instagram.com/p/C1a2B3c4D5e/?igsh=1":                   "instagram:C1a2B3c4D5e",
	}
	for in, want := range cases {
		if got, ok := SourceKeyFromURL(in); !ok || got != want {
			t.Errorf("%s: %q %v, want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"https://vm.tiktok.com/ZSabc/", "https://vt.tiktok.com/ZSabc/",
		"https://www.youtube.com/watch?v=short", "https://example.com/watch?v=dQw4w9WgXcQ", "not a url"} {
		if _, ok := SourceKeyFromURL(in); ok {
			t.Errorf("%s resolved", in)
		}
	}
}

func TestSourceKeyFromMeta(t *testing.T) {
	key, src, err := SourceKeyFromMeta([]byte(`{"platform":"YouTube","id":"dQw4w9WgXcQ","webpageUrl":"u","creator":"c","title":"t"}`))
	if err != nil || key != "youtube:dQw4w9WgXcQ" || src != (Source{"u", "youtube", "c", "t"}) {
		t.Errorf("ytdlp: %q %+v %v", key, src, err)
	}
	hex := strings.Repeat("ab", 32)
	key, src, err = SourceKeyFromMeta([]byte(`{"origin":"upload","fileName":"a.mp4","sha256":"` + hex + `"}`))
	if err != nil || key != "upload:"+hex || src != (Source{Platform: "upload", Title: "a.mp4"}) {
		t.Errorf("upload: %q %+v %v", key, src, err)
	}
	for _, in := range []string{`{"origin":"upload"}`, `{"origin":"upload","sha256":"zz"}`, `{}`, `not json`} {
		if _, _, err := SourceKeyFromMeta([]byte(in)); err == nil || err.Error() != "meta.json tidak dikenali" {
			t.Errorf("%s: err %v", in, err)
		}
	}
}

func TestCopyKeySameness(t *testing.T) {
	a := CopySignature{HookType: "Pertanyaan  Retoris", Structure: []string{"Hook", "Masalah", "Solusi"}, CTAPattern: "Follow untuk part 2"}
	b := CopySignature{HookType: " pertanyaan retoris", Structure: []string{"hook", "masalah", "solusi"}, CTAPattern: "follow untuk part 2 "}
	if CopyKey(a) != CopyKey(b) {
		t.Errorf("%q != %q", CopyKey(a), CopyKey(b))
	}
	c := b
	c.Structure = []string{"masalah", "hook", "solusi"}
	if CopyKey(b) == CopyKey(c) {
		t.Error("reordered structure gave same key")
	}
}

func TestCopyKeyIgnoresBlankStructure(t *testing.T) {
	a := CopySignature{HookType: "h", Structure: []string{"Hook", "", "  ", "CTA"}, CTAPattern: "c"}
	b := CopySignature{HookType: "h", Structure: []string{"Hook", "CTA"}, CTAPattern: "c"}
	if CopyKey(a) != CopyKey(b) {
		t.Errorf("%q != %q", CopyKey(a), CopyKey(b))
	}
}

func TestCopySignatureCompact(t *testing.T) {
	s := CopySignature{HookType: "h", Structure: []string{" ", "Hook", "", "CTA", "\t"}, CTAPattern: "c", Length: "short"}
	got := s.Compact()
	if len(got.Structure) != 2 || got.Structure[0] != "Hook" || got.Structure[1] != "CTA" {
		t.Errorf("structure %q", got.Structure)
	}
	if len(s.Structure) != 5 {
		t.Errorf("Compact changed its receiver: %q", s.Structure)
	}
}

func TestCopySignatureValidate(t *testing.T) {
	ok := CopySignature{HookType: "h", Structure: []string{"a"}, CTAPattern: "c", Length: "short"}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := []CopySignature{
		{Structure: []string{"a"}, CTAPattern: "c", Length: "short"},
		{HookType: "h", Structure: []string{" "}, CTAPattern: "c", Length: "short"},
		{HookType: "h", CTAPattern: "c", Length: "short"},
		{HookType: "h", Structure: []string{"a"}, Length: "short"},
		{HookType: "h", Structure: []string{"a"}, CTAPattern: "c", Length: "xl"},
	}
	for i, s := range bad {
		if s.Validate() == nil {
			t.Errorf("case %d valid", i)
		}
	}
}

func TestVisualKeyAndFamily(t *testing.T) {
	if VisualKey("Tactile & Stop-Motion", "Claymation") != VisualKey(" tactile & stop-motion ", "claymation") {
		t.Error("keys differ")
	}
	if f, ok := CanonicalFamily("3d & cgi"); !ok || f != "3D & CGI" {
		t.Errorf("%q %v", f, ok)
	}
	if f, ok := CanonicalFamily("motion  GRAPHICS"); !ok || f != "Motion Graphics" {
		t.Errorf("%q %v", f, ok)
	}
	if _, ok := CanonicalFamily("anime"); ok {
		t.Error("anime resolved")
	}
	if len(ArtStyles["Painterly & Graphic"]) != 8 {
		t.Error("painterly count")
	}
}

func TestVisualSignatureValidate(t *testing.T) {
	if err := (VisualSignature{Palette: []string{"#AABBCC"}, Pacing: "fast"}).Validate(); err != nil {
		t.Fatal(err)
	}
	if (VisualSignature{Palette: []string{"#abc"}, Pacing: "fast"}).Validate() == nil {
		t.Error("short hex valid")
	}
	if (VisualSignature{Palette: []string{"#AABBCC"}, Pacing: "kilat"}).Validate() == nil {
		t.Error("bad pacing valid")
	}
	if (VisualSignature{Pacing: "fast"}).Validate() == nil {
		t.Error("empty palette valid")
	}
}

func TestPersonaIdentityClean(t *testing.T) {
	p := PersonaIdentity{Slogan: "  hi ", Colors: []PersonaColor{{Name: "Utama", Hex: "f38020"}}}
	if err := p.Clean(); err != nil || p.Colors[0].Hex != "#F38020" || p.Slogan != "hi" {
		t.Errorf("%+v %v", p, err)
	}
	p = PersonaIdentity{Colors: []PersonaColor{{Name: "Utama", Hex: "#12345"}}}
	if err := p.Clean(); err == nil || !strings.Contains(err.Error(), "warna Utama") {
		t.Errorf("bad hex: %v", err)
	}
	p = PersonaIdentity{Colors: make([]PersonaColor, 13)}
	for i := range p.Colors {
		p.Colors[i] = PersonaColor{Name: "x", Hex: "#000000"}
	}
	if p.Clean() == nil {
		t.Error("13 colors valid")
	}
	p = PersonaIdentity{Story: strings.Repeat("é", 4001)}
	if err := p.Clean(); err == nil || err.Error() != "story terlalu panjang" {
		t.Errorf("story: %v", err)
	}
}
