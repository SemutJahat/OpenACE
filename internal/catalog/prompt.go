package catalog

import (
	"fmt"
	"strings"

	"openace/internal/store"
)

// SkillRef is a skill of the task's role as the prompt lists it.
type SkillRef struct {
	Name        string
	Description string // may be empty
}

// PromptInput is everything TaskPrompt needs.
type PromptInput struct {
	Role       Role
	Production store.Production
	Inputs     []string   // required outputs from earlier stages
	Outputs    []string   // the stage's required outputs; empty means the role's
	Skills     []SkillRef // the role's skills that exist in the library
	Note       string     // retry note (owner, Director or Reviewer), may be empty
}

const skillCommands = "`\"$OPENACE_BIN\" skill show <nama>` (isi SKILL.md) dan `\"$OPENACE_BIN\" skill path <nama>` (folder skill, untuk file pendukungnya)"

const longTools = "`\"$OPENACE_BIN\" image` bisa makan waktu sampai 10 menit, `\"$OPENACE_BIN\" tts` sampai 2 menit, `\"$OPENACE_BIN\" fetch` sampai 15 menit, `\"$OPENACE_BIN\" transcribe` sampai 7 menit, `\"$OPENACE_BIN\" frames` pada video panjang bisa beberapa menit, dan `\"$OPENACE_BIN\" render` beberapa menit. " +
	"Jalankan semuanya dengan batas waktu perintah yang panjang (mis. timeout Bash 1020000 ms). " +
	"Kalau perintahnya terpotong, cek dulu `\"$OPENACE_BIN\" artifact list` atau apakah file output sudah ada sebelum mengulang.\n"

const outcomes = "done, partly, nothing, blocked, refused, failed"

const askRules = "Kalau kamu butuh jawaban pemilik untuk lanjut, jalankan `\"$OPENACE_BIN\" ask \"<pertanyaan>\"`, lalu tunggu; jawabannya akan diketik ke sesi ini, lalu lanjutkan dan tetap lapor di akhir. " +
	"Kalau input tidak ada atau tugas mustahil, report blocked dengan note. Kalau tugas melanggar aturan atau tidak pantas, report refused. " +
	"Kalau baru sebagian selesai, report partly. Kalau tidak ada yang bisa dikerjakan, report nothing. Kalau terjadi error yang tak bisa dipulihkan, report failed.\n"

func langLine(p store.Production) string {
	if p.Language == "" || p.Language == "id" {
		return ""
	}
	return fmt.Sprintf("Tulis semua keluaranmu dalam bahasa dengan kode %q.\n\n", p.Language)
}

// usesLongTools reports whether a role with skills may run tts, image, render, fetch or transcribe.
func usesLongTools(skills []string) bool {
	for _, k := range skills {
		switch k {
		case "character-sheet", "visual-style", "carousel-design", "narration-tts", "remotion-composition", "content-blueprint", "copywriting-format", "visual-style-analysis", "review-rubric", "export-package", "motion-animation":
			return true
		}
	}
	return false
}

// writePlatforms states the target platforms, when the production has any.
func writePlatforms(b *strings.Builder, p store.Production) {
	if len(p.Platforms) > 0 {
		fmt.Fprintf(b, "Platform tujuan: %s\n", strings.Join(p.Platforms, ", "))
	}
}

// writeSources lists the reference links and uploaded reference videos.
func writeSources(b *strings.Builder, p store.Production) {
	if len(p.SourceURLs) > 0 {
		b.WriteString("Tautan referensi:\n")
		for _, u := range p.SourceURLs {
			fmt.Fprintf(b, "- %s\n", u)
		}
	}
	if len(p.SourceVideos) > 0 {
		b.WriteString("Video referensi (unggahan pemilik):\n")
		for _, v := range p.SourceVideos {
			fmt.Fprintf(b, "- %s\n", v)
		}
	}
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
		fmt.Fprintf(&b, "Brief (isi di antara tanda <brief> dan </brief>):\n<brief>\n%s\n</brief>\n", p.Brief)
	} else {
		b.WriteString("Baca brief lengkap di brief.md.\n")
	}
	writePlatforms(&b, p)
	writeSources(&b, p)
	b.WriteString("\n## File input\n")
	if len(in.Inputs) == 0 {
		b.WriteString("(tidak ada)\n")
	}
	for _, f := range in.Inputs {
		fmt.Fprintf(&b, "- %s\n", f)
	}
	b.WriteString("\n## Output wajib\n")
	outputs := in.Outputs
	if len(outputs) == 0 {
		outputs = in.Role.Outputs
	}
	if len(outputs) == 0 {
		b.WriteString("(tidak ada)\n")
	}
	for _, o := range outputs {
		fmt.Fprintf(&b, "- %s\n", o)
	}
	if len(in.Skills) > 0 {
		b.WriteString("\n## Skill peran\n")
		b.WriteString("Skill berisi panduan kerja untuk peranmu. Baca skill yang relevan sebelum mulai lewat " + skillCommands + ".\n")
		for _, sk := range in.Skills {
			if sk.Description != "" {
				fmt.Fprintf(&b, "- %s: %s\n", sk.Name, sk.Description)
			} else {
				fmt.Fprintf(&b, "- %s\n", sk.Name)
			}
		}
	}
	if strings.TrimSpace(in.Note) != "" {
		fmt.Fprintf(&b, "\n## Catatan untuk percobaan ini\n%s\n", in.Note)
	}
	b.WriteString("\n## Aturan lapor\n")
	b.WriteString("Semua path relatif ke folder ini. Setelah menulis setiap file output, daftarkan:\n")
	b.WriteString("  \"$OPENACE_BIN\" artifact put <path>\n")
	b.WriteString("Setelah semua output wajib ada, lapor selesai:\n")
	b.WriteString("  \"$OPENACE_BIN\" report --outcome done --note \"<ringkasan>\"\n")
	b.WriteString("Kalau perlu bertanya kepada pemilik:\n")
	b.WriteString("  \"$OPENACE_BIN\" ask \"<pertanyaan>\"\n")
	fmt.Fprintf(&b, "Outcome yang sah untuk report: %s.\n", outcomes)
	b.WriteString("Output berpola dengan `*` berarti tulis minimal satu file nyata yang cocok, lalu daftarkan tiap file dengan artifact put.\n")
	b.WriteString(askRules)
	if usesLongTools(in.Role.Skills) {
		b.WriteString(longTools)
	}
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
	writePlatforms(&b, p)
	b.WriteString("Folder ini adalah satu produksi konten OpenACE. Beberapa tugas bisa berjalan bersamaan di sini.\n\n")
	if len(p.SourceURLs) > 0 || len(p.SourceVideos) > 0 {
		writeSources(&b, p)
		b.WriteString("\n")
	}
	b.WriteString("## Aturan umum\n")
	b.WriteString("- Kerja hanya di dalam folder ini. Jangan membaca atau menulis di luarnya.\n")
	b.WriteString("- Tulis output ke subfolder yang benar: assets/, source/, research/, script/, design/, audio/, remotion/, renders/, export/.\n")
	b.WriteString("- Jangan mengubah file milik tugas lain kecuali tugasmu memintanya.\n")
	b.WriteString("- Selalu lapor lewat `\"$OPENACE_BIN\" report --outcome <outcome> --note \"<ringkasan>\"` sebelum berhenti.\n")
	fmt.Fprintf(&b, "- Outcome yang sah: %s.\n", outcomes)
	b.WriteString("- Daftarkan file hasil dengan `\"$OPENACE_BIN\" artifact put <path>`, dan bertanya dengan `\"$OPENACE_BIN\" ask \"<pertanyaan>\"`.\n")
	b.WriteString("- Baca skill peranmu dengan " + skillCommands + ".\n")
	b.WriteString("- Kalau butuh jawaban pemilik, pakai ask lalu tunggu jawabannya diketik ke sesi ini, lanjutkan, dan tetap lapor di akhir. Kalau tidak bisa lanjut, report blocked, refused, partly, nothing, atau failed sesuai keadaan.\n")
	if p.Kind == "copywriting" || p.Kind == "visual" {
		b.WriteString("- Hasil analisis ditulis di analysis/.\n")
	}
	if p.Kind == PlanKind {
		b.WriteString("- Hasil rencana ditulis di plan/.\n")
	}
	b.WriteString("- Output berpola dengan `*` berarti tulis minimal satu file nyata yang cocok dan daftarkan tiap file dengan artifact put.\n")
	b.WriteString("- " + longTools + "\n")
	b.WriteString("## Membaca ulang tugas\n")
	b.WriteString("Jalankan `\"$OPENACE_BIN\" task show` untuk melihat peran, input, output wajib, dan catatan tugasmu. Brief lengkap ada di brief.md.\n")
	return b.String()
}

// StageInfo is one stage of the production's flow as the Director prompt lists it.
type StageInfo struct {
	ID, Role, RoleName string
	After              []string
}

// DirectorInput is everything DirectorPrompt needs.
type DirectorInput struct {
	Role       Role
	Production store.Production
	Stages     []StageInfo
}

// DirectorPrompt builds the first prompt of a production's Director session.
func DirectorPrompt(in DirectorInput) string {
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
		fmt.Fprintf(&b, "Brief (isi di antara tanda <brief> dan </brief>):\n<brief>\n%s\n</brief>\n", p.Brief)
	} else {
		b.WriteString("Baca brief lengkap di brief.md.\n")
	}
	writeSources(&b, p)
	b.WriteString("\n## Alur tahap\n")
	for _, s := range in.Stages {
		fmt.Fprintf(&b, "- %s (%s)", s.ID, s.RoleName)
		if len(s.After) > 0 {
			fmt.Fprintf(&b, " setelah %s", strings.Join(s.After, ", "))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n## Cara kerja\n")
	b.WriteString("Pemberitahuan dari OpenACE (laporan pekerja, pertanyaan, tugas yang butuh perhatian, hasil review) datang ke sesi ini sebagai baris berawalan `[OpenACE] `. " +
		"Pesan dari pemilik datang sebagai baris berawalan `[Pemilik] `. Tunggu di sela pesan; kamu tidak perlu memantau terus-menerus.\n")
	b.WriteString("\n## Perintah\n")
	b.WriteString("- `\"$OPENACE_BIN\" say \"<pesan>\"`: kirim pesan ke pemilik.\n")
	b.WriteString("- `\"$OPENACE_BIN\" director status`: lihat status tiap tugas.\n")
	b.WriteString("- `\"$OPENACE_BIN\" director retry <tahap> --note \"<catatan>\"`: ulangi tugas tahap itu dengan catatan.\n")
	b.WriteString("- `\"$OPENACE_BIN\" director answer <tahap> \"<jawaban>\"`: jawab pertanyaan pekerja di tahap itu.\n")
	b.WriteString("\n## Aturan\n")
	b.WriteString("- Tulis jawaban ke pemilik hanya lewat `say`; pemilik tidak membaca terminal.\n")
	b.WriteString("- Jangan menulis file produksi dan jangan memanggil `report`; itu tugas para pekerja.\n")
	b.WriteString("- Pertanyaan pekerja boleh kamu jawab sendiri dengan `director answer`, atau serahkan ke pemilik lewat `say`.\n")
	b.WriteString("- Buka dengan satu `say` singkat bahwa kamu siap.\n")
	return b.String()
}
