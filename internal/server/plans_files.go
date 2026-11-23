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
		{"Slogan", id.Slogan}, {"Cerita", id.Story}, {"Visi", id.Vision}, {"Misi", id.Mission},
		{"Budaya", id.Culture}, {"Audiens", id.Audience}, {"Penawaran", id.Offerings},
		{"Kepribadian", id.Personality}, {"Nada", id.Tone}, {"Bahasa", id.Language},
		{"Komunikasi", id.Communication}, {"Perilaku", id.Behavior},
	} {
		if v := strings.TrimSpace(f.v); v != "" {
			fmt.Fprintf(&b, "## %s\n\n%s\n\n", f.label, v)
		}
	}
	if len(id.Colors) > 0 {
		b.WriteString("## Warna\n\n")
		for _, c := range id.Colors {
			fmt.Fprintf(&b, "- %s %s %s\n", c.Name, c.Hex, c.Role)
		}
		b.WriteString("\n")
	}
	if id.Fonts.Heading != "" || id.Fonts.Body != "" {
		fmt.Fprintf(&b, "## Font\n\n- Judul: %s\n- Isi: %s\n\n", id.Fonts.Heading, id.Fonts.Body)
	}
	for _, f := range []struct{ label, v string }{{"Indra", id.Sensory}, {"Catatan desain", id.DesignNotes}} {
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
	return fmt.Sprintf("# %s\n\n- Keluarga: %s\n- Gaya seni: %s\n\n## Ringkasan\n\n%s\n\n## Gaya\n\n%s\n",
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
		return "(belum ada)\n"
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
		dir = "(tidak ada)"
	}
	return fmt.Sprintf("Susun rencana konten.\n\n- Persona: %s\n- Copywriting: %s\n- Gaya visual: %s\n- Rentang: %s sampai %s\n- Konten per hari: %d\n- Arahan tambahan: %s\n\n"+
		"Berkas ada di folder `plan/`: `persona.md`, `copywriting.md`, `visual.md`, `slots.json` (slot per hari) dan `previous.md` (judul yang sudah dipakai).\n",
		persona.Name, cw.Name, vs.Name, start, end, perDay, dir)
}
