package catalog

import (
	"strings"
	"testing"

	"openace/internal/store"
)

func roleOK(id string) bool { _, ok := FindRole(id); return ok }

func TestAllTeamsValid(t *testing.T) {
	for _, tpl := range Teams {
		if err := tpl.Validate(roleOK); err != nil {
			t.Errorf("template %s: %v", tpl.ID, err)
		}
	}
	if len(Teams) == 0 || Teams[0].ID != "riset-naskah" {
		t.Fatal("riset-naskah tidak ada")
	}
}

func TestValidateRejectsCycle(t *testing.T) {
	tpl := Team{ID: "x", Stages: []Stage{
		{ID: "a", Role: "researcher", After: []string{"b"}},
		{ID: "b", Role: "scriptwriter", After: []string{"a"}},
	}}
	if err := tpl.Validate(roleOK); err == nil {
		t.Fatal("siklus harus ditolak")
	}
}

func TestValidateRejectsSelfLoop(t *testing.T) {
	tpl := Team{ID: "x", Stages: []Stage{{ID: "a", Role: "researcher", After: []string{"a"}}}}
	if err := tpl.Validate(roleOK); err == nil {
		t.Fatal("self-loop harus ditolak")
	}
}

func TestValidateRejectsUnknownRole(t *testing.T) {
	tpl := Team{ID: "x", Stages: []Stage{{ID: "a", Role: "tukang-sulap"}}}
	if err := tpl.Validate(roleOK); err == nil {
		t.Fatal("role tidak dikenal harus ditolak")
	}
}

func TestValidateRejectsMissingAfterAndDuplicate(t *testing.T) {
	if err := (Team{Stages: []Stage{{ID: "a", Role: "researcher", After: []string{"z"}}}}).Validate(roleOK); err == nil {
		t.Error("After tak ada harus ditolak")
	}
	if err := (Team{Stages: []Stage{{ID: "a", Role: "researcher"}, {ID: "a", Role: "researcher"}}}).Validate(roleOK); err == nil {
		t.Error("ID ganda harus ditolak")
	}
}

func TestRolesHaveOutputs(t *testing.T) {
	if len(Roles) != 9 {
		t.Fatalf("want 9 roles, got %d", len(Roles))
	}
	for _, r := range Roles {
		if r.ID != "director" && len(r.Outputs) == 0 {
			t.Errorf("role %s tanpa output", r.ID)
		}
		if r.Instructions == "" || r.Goal == "" || r.Name == "" {
			t.Errorf("role %s belum lengkap", r.ID)
		}
	}
	if r, ok := FindRole("director"); !ok || len(r.Outputs) != 0 {
		t.Error("director harus ada tanpa output")
	}
}

func TestTaskPromptMentionsReportAndOutputs(t *testing.T) {
	role, _ := FindRole("scriptwriter")
	p := store.Production{Title: "Judul X", Brief: "Brief Y", Language: "id"}
	out := TaskPrompt(PromptInput{Role: role, Production: p, Inputs: []string{"research/research.md"}, Note: "perbaiki hook"})
	wants := []string{
		`"$OPENACE_BIN" report --outcome done`, `"$OPENACE_BIN" artifact put`, `"$OPENACE_BIN" ask`,
		"script/script.md", "script/storyboard.json", "research/research.md",
		"Judul X", "Brief Y", "perbaiki hook", "partly", "refused",
	}
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("prompt kurang %q", w)
		}
	}
	en := TaskPrompt(PromptInput{Role: role, Production: store.Production{Language: "en"}})
	if !strings.Contains(en, `bahasa dengan kode "en"`) || !strings.Contains(en, "brief.md") {
		t.Error("bahasa lain / brief.md")
	}
	for _, w := range []string{"<brief>", "</brief>", "ask", "tunggu", "blocked", "nothing", "artifact put", "file nyata"} {
		if !strings.Contains(out, w) {
			t.Errorf("prompt kurang %q", w)
		}
	}
}

func TestProductionInstructionsMentionsTaskShow(t *testing.T) {
	s := ProductionInstructions(store.Production{Title: "T"})
	for _, w := range []string{"tunggu", "blocked", "file nyata"} {
		if !strings.Contains(s, w) {
			t.Errorf("instruksi kurang %q", w)
		}
	}
	if !strings.Contains(s, `"$OPENACE_BIN" task show`) || !strings.Contains(s, "report") {
		t.Error("instruksi kurang")
	}
}

func TestPromptsWarnAboutLongTools(t *testing.T) {
	for name, s := range map[string]string{
		"instruksi": ProductionInstructions(store.Production{Title: "T"}),
		"prompt":    TaskPrompt(PromptInput{Role: Role{Name: "Designer", Skills: []string{"visual-style"}}}),
	} {
		for _, w := range []string{"10 menit", "2 menit", "600000", `"$OPENACE_BIN" artifact list`} {
			if !strings.Contains(s, w) {
				t.Errorf("%s kurang %q", name, w)
			}
		}
	}
	if strings.Contains(TaskPrompt(PromptInput{Role: Role{Name: "Reviewer", Skills: []string{"review-rubric"}}}), "10 menit") {
		t.Error("peran tanpa alat panjang tidak perlu peringatan")
	}
}
