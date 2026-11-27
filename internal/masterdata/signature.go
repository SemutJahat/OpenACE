package masterdata

import (
	"errors"
	"regexp"
	"strings"
)

// Normalize trims, lowercases and collapses inner whitespace to one space.
func Normalize(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// CopySignature is the structure of a copywriting format.
type CopySignature struct {
	HookType   string   `json:"hookType"`
	Structure  []string `json:"structure"`
	CTAPattern string   `json:"ctaPattern"`
	Persuasion string   `json:"persuasion"`
	Length     string   `json:"length"`
}

// Validate checks the required fields.
func (s CopySignature) Validate() error {
	if strings.TrimSpace(s.HookType) == "" {
		return errors.New("hookType is required")
	}
	if strings.TrimSpace(s.CTAPattern) == "" {
		return errors.New("ctaPattern is required")
	}
	has := false
	for _, it := range s.Structure {
		if strings.TrimSpace(it) != "" {
			has = true
		}
	}
	if !has {
		return errors.New("structure is required")
	}
	switch s.Length {
	case "short", "medium", "long":
	default:
		return errors.New("length must be short, medium, or long")
	}
	return nil
}

// Compact returns s without blank structure items.
func (s CopySignature) Compact() CopySignature {
	items := make([]string, 0, len(s.Structure))
	for _, it := range s.Structure {
		if Normalize(it) != "" {
			items = append(items, it)
		}
	}
	s.Structure = items
	return s
}

// CopyKey is the sameness key: hook type, structure order and CTA pattern.
// Blank structure items are ignored.
func CopyKey(s CopySignature) string {
	parts := make([]string, 0, len(s.Structure))
	for _, it := range s.Structure {
		if n := Normalize(it); n != "" {
			parts = append(parts, n)
		}
	}
	return Normalize(s.HookType) + "|" + strings.Join(parts, ">") + "|" + Normalize(s.CTAPattern)
}

// VisualSignature is the look of a visual style.
type VisualSignature struct {
	Palette    []string `json:"palette"`
	Typography string   `json:"typography"`
	Pacing     string   `json:"pacing"`
	Camera     string   `json:"camera"`
}

var hexRe = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// Validate checks the palette and pacing.
func (s VisualSignature) Validate() error {
	if len(s.Palette) < 1 || len(s.Palette) > 12 {
		return errors.New("palette must have 1 to 12 colors")
	}
	for _, c := range s.Palette {
		if !hexRe.MatchString(c) {
			return errors.New("palette colors must be #RRGGBB")
		}
	}
	switch s.Pacing {
	case "slow", "medium", "fast":
	default:
		return errors.New("pacing must be slow, medium, or fast")
	}
	return nil
}

// VisualKey is the sameness key: family and art style.
func VisualKey(family, artStyle string) string {
	return Normalize(family) + "|" + Normalize(artStyle)
}

// Families are the visual style families.
var Families = []string{"2D & Anime", "3D & CGI", "Tactile & Stop-Motion", "Painterly & Graphic", "Motion Graphics", "Live Action & Lainnya"}

// ArtStyles lists the art styles of each family.
var ArtStyles = map[string][]string{
	"2D & Anime":            {"Cel-shaded 2D", "90s anime", "Classical hand-drawn", "Rotoscoping", "Comic book", "Kinetic typography"},
	"3D & CGI":              {"Pixar-style 3D", "Low-poly 3D", "Isometric 3D", "Raytraced CGI", "Miniature diorama"},
	"Tactile & Stop-Motion": {"Claymation", "Paper cutout", "Paper stop-motion", "Wooden figurine", "Sand", "Mixed media"},
	"Painterly & Graphic":   {"Watercolor", "Gouache storybook", "Ink wash", "Woodcut", "Risograph", "Neon punk", "Graphic noir", "Pixel art"},
	"Motion Graphics":       {"Frame-by-Frame", "Isometric 2.5D", "Flat Vector", "Line Art", "3D Render", "Shape Morph", "Sticker Explainer", "Cyberpunk HUD", "Collage", "Aurora & Glassmorphism", "Geometric Bauhaus", "80s Synthwave", "Pixel Art", "Liquid Motion", "Variety Captions"},
}

// CanonicalFamily matches f to a family, ignoring case.
func CanonicalFamily(f string) (string, bool) {
	n := Normalize(f)
	for _, fam := range Families {
		if Normalize(fam) == n {
			return fam, true
		}
	}
	return "", false
}
