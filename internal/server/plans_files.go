package server

import (
	"encoding/json"
	"fmt"
	"strings"

	"openace/internal/masterdata"
	"openace/internal/store"
)

// slotJSON is one day of plan/slots.json.
type slotJSON struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

func personaMD(p store.Persona) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", p.Name)
	if d := strings.TrimSpace(p.Description); d != "" {
		b.WriteString(d + "\n\n")
	}
	var id masterdata.PersonaIdentity
	if len(p.Identity) > 0 {
		_ = json.Unmarshal(p.Identity, &id)
	}
	for _, f := range []struct{ label, v string }{
		{"Slogan", id.Slogan}, {"Brand story", id.Story}, {"Vision", id.Vision}, {"Mission", id.Mission},
		{"Values and culture", id.Culture}, {"Target audience", id.Audience}, {"Products and services", id.Offerings},
		{"Personality", id.Personality}, {"Tone of voice", id.Tone}, {"Language", personaLanguage(id.Language)},
		{"Communication style", id.Communication}, {"Behavior", id.Behavior},
	} {
		if v := strings.TrimSpace(f.v); v != "" {
			fmt.Fprintf(&b, "## %s\n\n%s\n\n", f.label, v)
		}
	}
	if len(id.Colors) > 0 {
		b.WriteString("## Colors\n\n")
		for _, c := range id.Colors {
			fmt.Fprintf(&b, "- %s %s %s\n", c.Name, c.Hex, c.Role)
		}
		b.WriteString("\n")
	}
	if id.Fonts.Heading != "" || id.Fonts.Body != "" {
		fmt.Fprintf(&b, "## Font\n\n- Heading: %s\n- Body: %s\n\n", id.Fonts.Heading, id.Fonts.Body)
	}
	for _, f := range []struct{ label, v string }{{"Sensory elements", id.Sensory}, {"Other design notes", id.DesignNotes}} {
		if v := strings.TrimSpace(f.v); v != "" {
			fmt.Fprintf(&b, "## %s\n\n%s\n\n", f.label, v)
		}
	}
	return b.String()
}

func copywritingMD(c store.Copywriting) string {
	sig := string(c.Signature)
	var v any
	if json.Unmarshal(c.Signature, &v) == nil {
		if pretty, err := json.MarshalIndent(v, "", "  "); err == nil {
			sig = string(pretty)
		}
	}
	return fmt.Sprintf("# %s\n\n## Signature\n\n```json\n%s\n```\n\n## Format\n\n%s\n", c.Name, sig, c.Format)
}

func visualMD(v store.VisualStyle) string {
	return fmt.Sprintf("# %s\n\n- Family: %s\n- Art style: %s\n\n## Summary\n\n%s\n\n## Style\n\n%s\n",
		v.Name, v.Family, v.ArtStyle, v.Summary, v.Style)
}

func slotsJSON(days []string, perDay int) ([]byte, error) {
	out := make([]slotJSON, 0, len(days))
	for _, d := range days {
		out = append(out, slotJSON{Date: d, Count: perDay})
	}
	return json.MarshalIndent(out, "", "  ")
}

func previousMD(titles []string) string {
	if len(titles) == 0 {
		return "(none yet)\n"
	}
	var b strings.Builder
	for _, t := range titles {
		b.WriteString("- " + t + "\n")
	}
	return b.String()
}

func planBrief(persona store.Persona, cw store.Copywriting, vs store.VisualStyle, start, end string, perDay int, direction string) string {
	dir := strings.TrimSpace(direction)
	if dir == "" {
		dir = "(none)"
	}
	return fmt.Sprintf("Build a content plan.\n\n- Persona: %s\n- Copywriting: %s\n- Visual style: %s\n- Range: %s to %s\n- Content per day: %d\n- Direction: %s\n\n"+
		"The files are in the `plan/` folder: `persona.md`, `copywriting.md`, `visual.md`, `slots.json` (slots per day) and `previous.md` (titles already used).\n",
		persona.Name, cw.Name, vs.Name, start, end, perDay, dir)
}

// personaLanguage is the Language section of persona.md. It is never empty:
// prompts tell a persona production to write in the language this section
// describes.
func personaLanguage(v string) string {
	if v = strings.TrimSpace(v); v != "" {
		return v
	}
	return "Not set. Infer the language from the rest of this persona; if it is unclear, use English."
}
