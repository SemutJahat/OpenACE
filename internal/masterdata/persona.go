package masterdata

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// PersonaColor is one brand color.
type PersonaColor struct {
	Name string `json:"name"`
	Hex  string `json:"hex"`
	Role string `json:"role"`
}

// PersonaFonts are the brand fonts.
type PersonaFonts struct {
	Heading string `json:"heading"`
	Body    string `json:"body"`
}

// PersonaIdentity is the brand identity of a persona.
type PersonaIdentity struct {
	Slogan        string         `json:"slogan"`
	Story         string         `json:"story"`
	Vision        string         `json:"vision"`
	Mission       string         `json:"mission"`
	Culture       string         `json:"culture"`
	Audience      string         `json:"audience"`
	Offerings     string         `json:"offerings"`
	Personality   string         `json:"personality"`
	Tone          string         `json:"tone"`
	Language      string         `json:"language"`
	Communication string         `json:"communication"`
	Behavior      string         `json:"behavior"`
	Colors        []PersonaColor `json:"colors"`
	Fonts         PersonaFonts   `json:"fonts"`
	Sensory       string         `json:"sensory"`
	DesignNotes   string         `json:"designNotes"`
	Voice         string         `json:"voice"`
}

const maxPersonaText = 4000

var bareHexRe = regexp.MustCompile(`^#?[0-9A-Fa-f]{6}$`)

// Clean trims every string, normalizes color hex values to #RRGGBB and
// rejects colors or text that are out of bounds.
func (p *PersonaIdentity) Clean() error {
	if len(p.Colors) > 12 {
		return errors.New("warna maksimal 12")
	}
	fields := []struct {
		key string
		v   *string
	}{
		{"slogan", &p.Slogan}, {"story", &p.Story}, {"vision", &p.Vision}, {"mission", &p.Mission},
		{"culture", &p.Culture}, {"audience", &p.Audience}, {"offerings", &p.Offerings},
		{"personality", &p.Personality}, {"tone", &p.Tone}, {"language", &p.Language},
		{"communication", &p.Communication}, {"behavior", &p.Behavior},
		{"fonts.heading", &p.Fonts.Heading}, {"fonts.body", &p.Fonts.Body},
		{"sensory", &p.Sensory}, {"designNotes", &p.DesignNotes},
	}
	for _, f := range fields {
		*f.v = strings.TrimSpace(*f.v)
		if utf8.RuneCountInString(*f.v) > maxPersonaText {
			return errors.New(f.key + " terlalu panjang")
		}
	}
	p.Voice = strings.TrimSpace(p.Voice)
	if utf8.RuneCountInString(p.Voice) > 100 || strings.IndexFunc(p.Voice, unicode.IsSpace) >= 0 {
		return errors.New("suara tidak valid")
	}
	for i := range p.Colors {
		c := &p.Colors[i]
		c.Name = strings.TrimSpace(c.Name)
		c.Role = strings.TrimSpace(c.Role)
		hex := strings.TrimSpace(c.Hex)
		if !bareHexRe.MatchString(hex) {
			return errors.New("warna " + c.Name + ": hex harus #RRGGBB")
		}
		c.Hex = "#" + strings.ToUpper(strings.TrimPrefix(hex, "#"))
	}
	return nil
}
