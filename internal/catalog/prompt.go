package catalog

import (
	"fmt"
	"strings"

	"openace/internal/store"
)

// PromptInput is everything TaskPrompt needs.
type PromptInput struct {
	Role       Role
	Production store.Production
	Inputs     []string // required outputs from earlier stages
	Note       string   // owner's retry note, may be empty
}

const outcomes = "done, partly, nothing, blocked, refused, failed"

func langLine(p store.Production) string {
	if p.Language == "" || p.Language == "id" {
		return ""
	}
	return fmt.Sprintf("Tulis semua keluaranmu dalam bahasa dengan kode %q.\n\n", p.Language)
}

// TaskPrompt builds the first prompt of a task session.
func TaskPrompt(in PromptInput) string {
	var b strings.Builder
	p := in.Production
	fmt.Fprintf(&b, "Kamu berperan sebagai %s dalam produksi konten ini.\nTujuanmu: %s\n\n", in.Role.Name, in.Role.Goal)
	b.WriteString(langLine(p))
	fmt.Fprintf(&b, "## Instruksi peran\n%s\n\n", in.Role.Instructions)
	b.WriteString("## Produksi\n")
	if p.Title != "" {
		fmt.Fprintf(&b, "Judul: %s\n", p.Title)
	}
	if strings.TrimSpace(p.Brief) != "" {
		fmt.Fprintf(&b, "Brief:\n%s\n", p.Brief)
	} else {
		b.WriteString("Baca brief lengkap di brief.md.\n")
	}
	b.WriteString("\n## File input\n")
	if len(in.Inputs) == 0 {
		b.WriteString("(tidak ada)\n")
	}
	for _, f := range in.Inputs {
		fmt.Fprintf(&b, "- %s\n", f)
	}
	b.WriteString("\n## Output wajib\n")
	if len(in.Role.Outputs) == 0 {
		b.WriteString("(tidak ada)\n")
	}
	for _, o := range in.Role.Outputs {
		fmt.Fprintf(&b, "- %s\n", o)
	}
	if strings.TrimSpace(in.Note) != "" {
		fmt.Fprintf(&b, "\n## Catatan ulang dari pemilik\n%s\n", in.Note)
	}
	b.WriteString("\n## Aturan lapor\n")
	b.WriteString("Semua path relatif ke folder ini. Setelah menulis setiap file output, daftarkan:\n")
	b.WriteString("  \"$OPENACE_BIN\" artifact put <path>\n")
	b.WriteString("Setelah semua output wajib ada, lapor selesai:\n")
	b.WriteString("  \"$OPENACE_BIN\" report --outcome done --note \"<ringkasan>\"\n")
	b.WriteString("Kalau perlu bertanya kepada pemilik:\n")
	b.WriteString("  \"$OPENACE_BIN\" ask \"<pertanyaan>\"\n")
	fmt.Fprintf(&b, "Outcome yang sah untuk report: %s.\n", outcomes)
	b.WriteString("Kamu wajib melapor sebelum berhenti, apa pun hasilnya.\n")
	return b.String()
}

// ProductionInstructions is the content of CLAUDE.md / AGENTS.md in a production folder.
func ProductionInstructions(p store.Production) string {
	var b strings.Builder
	title := p.Title
	if title == "" {
		title = "produksi ini"
	}
	fmt.Fprintf(&b, "# Aturan produksi: %s\n\n", title)
	b.WriteString(langLine(p))
	b.WriteString("Folder ini adalah satu produksi konten OpenACE. Beberapa tugas bisa berjalan bersamaan di sini.\n\n")
	b.WriteString("## Aturan umum\n")
	b.WriteString("- Kerja hanya di dalam folder ini. Jangan membaca atau menulis di luarnya.\n")
	b.WriteString("- Tulis output ke subfolder yang benar: assets/, source/, research/, script/, design/, audio/, remotion/, renders/, export/.\n")
	b.WriteString("- Jangan mengubah file milik tugas lain kecuali tugasmu memintanya.\n")
	b.WriteString("- Selalu lapor lewat `\"$OPENACE_BIN\" report --outcome <outcome> --note \"<ringkasan>\"` sebelum berhenti.\n")
	fmt.Fprintf(&b, "- Outcome yang sah: %s.\n", outcomes)
	b.WriteString("- Daftarkan file hasil dengan `\"$OPENACE_BIN\" artifact put <path>`, dan bertanya dengan `\"$OPENACE_BIN\" ask \"<pertanyaan>\"`.\n\n")
	b.WriteString("## Membaca ulang tugas\n")
	b.WriteString("Jalankan `\"$OPENACE_BIN\" task show` untuk melihat peran, input, output wajib, dan catatan tugasmu. Brief lengkap ada di brief.md.\n")
	return b.String()
}
