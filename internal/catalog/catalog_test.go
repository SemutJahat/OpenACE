package catalog

import (
	"os"
	"reflect"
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
	if _, ok := findTeam(TitleVideoTeam); !ok {
		t.Fatal("judul-ke-video tidak ada")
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
	if len(Roles) != 14 {
		t.Fatalf("want 14 roles, got %d", len(Roles))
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
		`openace report --outcome done`, `openace artifact put`, `openace ask`,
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
	if !strings.Contains(s, `openace task show`) || !strings.Contains(s, "report") {
		t.Error("instruksi kurang")
	}
}

func TestPromptsWarnAboutLongTools(t *testing.T) {
	for name, s := range map[string]string{
		"instruksi": ProductionInstructions(store.Production{Title: "T"}),
		"prompt":    TaskPrompt(PromptInput{Role: Role{Name: "Designer", Skills: []string{"visual-style"}}}),
	} {
		for _, w := range []string{"10 menit", "2 menit", "1020000", `openace artifact list`} {
			if !strings.Contains(s, w) {
				t.Errorf("%s kurang %q", name, w)
			}
		}
	}
	if strings.Contains(TaskPrompt(PromptInput{Role: Role{Name: "Penulis", Skills: []string{"script-short-story"}}}), "10 menit") {
		t.Error("peran tanpa alat panjang tidak perlu peringatan")
	}
}

func TestBuiltinTeamsValid(t *testing.T) {
	want := map[string]struct {
		name, content string
		stages        []Stage
	}{
		TitleVideoTeam:         {"Judul ke Video", "video", nil},
		"analisis-copywriting": {"Analisis Copywriting", "analisis", []Stage{{ID: "analyze", Role: "copy-analyst"}}},
		"analisis-visual":      {"Analisis Visual", "analisis", []Stage{{ID: "analyze", Role: "visual-analyst"}}},
		"content-planner":      {"Content Planner", "analisis", []Stage{{ID: "plan", Role: "content-planner"}}},
		"carousel": {"Carousel", "carousel", []Stage{
			{ID: "research", Role: "researcher"},
			{ID: "script", Role: "scriptwriter", After: []string{"research"}},
			{ID: "design", Role: "designer", After: []string{"script"}, Outputs: []string{"design/style.md", "design/carousel.md", "design/*.png"}},
			{ID: "compose", Role: "composer", After: []string{"design"}, Outputs: []string{"slides/*.png"}},
			{ID: "review", Role: "reviewer", After: []string{"compose"}},
			{ID: "publish", Role: "publisher", After: []string{"review"}},
		}},
	}
	if len(Teams) != len(want) {
		t.Fatalf("want %d teams, got %d", len(want), len(Teams))
	}
	for _, tm := range Teams {
		w, ok := want[tm.ID]
		if !ok {
			t.Errorf("team tak terduga %s", tm.ID)
			continue
		}
		if err := tm.Validate(roleOK); err != nil {
			t.Errorf("%s: %v", tm.ID, err)
		}
		if !tm.Builtin || tm.Name != w.name || tm.ContentType != w.content {
			t.Errorf("%s: %+v", tm.ID, tm)
		}
		if w.stages != nil && !reflect.DeepEqual(tm.Stages, w.stages) {
			t.Errorf("%s: stages %+v", tm.ID, tm.Stages)
		}
	}
}

func TestValidateRejectsBadStageOutputs(t *testing.T) {
	for _, outs := range [][]string{{""}, {"  "}, {"/etc/passwd"}, {"../luar.png"}, {"slides/../../x.png"}, {"slides/.."}, {"slides/*.png", ""}, {"slides/[.png"}, {" slides/*.png"}, {"slides/*.png "}} {
		tm := Team{Stages: []Stage{{ID: "a", Role: "composer", Outputs: outs}}}
		if err := tm.Validate(roleOK); err == nil {
			t.Errorf("outputs %q harus ditolak", outs)
		}
	}
	ok := Team{Stages: []Stage{{ID: "a", Role: "composer", Outputs: []string{"slides/*.png", "renders/a..b.mp4"}}}}
	if err := ok.Validate(roleOK); err != nil {
		t.Fatal(err)
	}
}

func TestComposerUsesRemotion(t *testing.T) {
	r, ok := FindRole("composer")
	if !ok {
		t.Fatal("composer tidak ada")
	}
	if !reflect.DeepEqual(r.Skills, []string{"remotion-composition", "platform-specs"}) || !reflect.DeepEqual(r.Outputs, []string{"renders/*.mp4"}) {
		t.Fatalf("%+v", r)
	}
	for _, w := range []string{"remotion/src/data/video.json", `openace render video`, `openace render frames`, "renders/video.mp4"} {
		if !strings.Contains(r.Instructions, w) {
			t.Errorf("instruksi kurang %q", w)
		}
	}
}

func TestTaskPromptUsesStageOutputs(t *testing.T) {
	role, _ := FindRole("composer")
	out := TaskPrompt(PromptInput{Role: role, Outputs: []string{"slides/*.png"}})
	if !strings.Contains(out, "- slides/*.png") || strings.Contains(out, "- renders/*.mp4") {
		t.Fatalf("output tahap tidak dipakai:\n%s", out)
	}
	if !strings.Contains(TaskPrompt(PromptInput{Role: role}), "- renders/*.mp4") {
		t.Fatal("tanpa output tahap harus memakai output peran")
	}
}

func TestPromptsWarnAboutLongRender(t *testing.T) {
	role, _ := FindRole("composer")
	for name, s := range map[string]string{
		"instruksi": ProductionInstructions(store.Production{Title: "T"}),
		"prompt":    TaskPrompt(PromptInput{Role: role}),
	} {
		for _, w := range []string{`openace render`, "beberapa menit", "1020000", `openace artifact list`} {
			if !strings.Contains(s, w) {
				t.Errorf("%s kurang %q", name, w)
			}
		}
	}
}

// TestDesignerAndComposerHandoff: the Designer makes the scene images a
// Composer needs, named in storyboard order, and the Composer builds a
// carousel from the Designer's design/carousel.md.
func TestDesignerAndComposerHandoff(t *testing.T) {
	designer, _ := FindRole("designer")
	p := TaskPrompt(PromptInput{Role: designer, Outputs: []string{"design/style.md", "design/*.png"}})
	for _, w := range []string{"- design/*.png", `openace image`, "1080x1920", "tanpa teks", "design/s1.png", "design/s2.png", "urutan adegan", "design/carousel.md"} {
		if !strings.Contains(p, w) {
			t.Errorf("prompt Designer kurang %q", w)
		}
	}
	composer, _ := FindRole("composer")
	for _, w := range []string{"design/carousel.md", "SlideSquare", "1:1", "design/style.md"} {
		if !strings.Contains(composer.Instructions, w) {
			t.Errorf("instruksi Composer kurang %q", w)
		}
	}
}

func TestPromptShowsSourceURLs(t *testing.T) {
	p := store.Production{Title: "T", Brief: "b",
		SourceURLs:   []string{"https://youtu.be/abc", "https://www.tiktok.com/@a/video/1"},
		SourceVideos: []string{"source/lokal-iklan/video.mp4"}}
	for name, s := range map[string]string{
		"prompt":    TaskPrompt(PromptInput{Role: Role{Name: "Cloner"}, Production: p}),
		"instruksi": ProductionInstructions(p),
	} {
		for _, w := range []string{"Tautan referensi:", "- https://youtu.be/abc", "- https://www.tiktok.com/@a/video/1",
			"Video referensi (unggahan pemilik):", "- source/lokal-iklan/video.mp4"} {
			if !strings.Contains(s, w) {
				t.Errorf("%s kurang %q", name, w)
			}
		}
	}
	for name, s := range map[string]string{
		"prompt":    TaskPrompt(PromptInput{Role: Role{Name: "X"}, Production: store.Production{Title: "T"}}),
		"instruksi": ProductionInstructions(store.Production{Title: "T"}),
	} {
		if strings.Contains(s, "Tautan referensi:") || strings.Contains(s, "Video referensi") {
			t.Errorf("%s: tanpa sumber tidak boleh ada bagian referensi", name)
		}
	}
}

func TestBlueprintPromptMentionsLongFetch(t *testing.T) {
	s := TaskPrompt(PromptInput{Role: Role{Name: "X", Skills: []string{"content-blueprint"}}})
	for _, w := range []string{"fetch", "15 menit", "transcribe", "7 menit", "1020000"} {
		if !strings.Contains(s, w) {
			t.Errorf("prompt kurang %q", w)
		}
	}
	for _, w := range []string{"fetch", "15 menit", "7 menit"} {
		if !strings.Contains(ProductionInstructions(store.Production{}), w) {
			t.Errorf("instruksi kurang %q", w)
		}
	}
}

func TestUsesLongToolsMotion(t *testing.T) {
	if !usesLongTools([]string{"motion-animation"}) {
		t.Fatal("motion-animation harus memakai alat panjang")
	}
}

func TestBuiltinTeamsReviewThenPublish(t *testing.T) {
	n := 0
	for _, tm := range Teams {
		var rev *Stage
		for i := range tm.Stages {
			if tm.Stages[i].Role == "reviewer" {
				rev = &tm.Stages[i]
			}
		}
		switch tm.ID {
		case "carousel", TitleVideoTeam:
			n++
			prev := "compose"
			if tm.ID == TitleVideoTeam {
				prev = "animate"
			}
			if rev == nil || rev.ID != "review" || !reflect.DeepEqual(rev.After, []string{prev}) {
				t.Errorf("%s: tahap review %+v", tm.ID, rev)
			}
			if last := tm.Stages[len(tm.Stages)-1]; last.ID != "publish" || last.Role != "publisher" || !reflect.DeepEqual(last.After, []string{"review"}) {
				t.Errorf("%s: tahap terakhir %+v", tm.ID, last)
			}
		default:
			if rev != nil {
				t.Errorf("%s tidak boleh punya reviewer", tm.ID)
			}
		}
		if err := tm.Validate(roleOK); err != nil {
			t.Errorf("%s: %v", tm.ID, err)
		}
	}
	if n != 2 {
		t.Fatalf("%d team dengan review", n)
	}
	for _, o := range oldBuiltinTeams {
		for _, s := range o.Stages {
			if s.Role == "publisher" {
				t.Errorf("%s lama punya publisher", o.ID)
			}
		}
	}
}

func TestPublisherRole(t *testing.T) {
	r, ok := FindRole("publisher")
	if !ok {
		t.Fatal("peran publisher tidak ada")
	}
	if !reflect.DeepEqual(r.Skills, []string{"export-package", "platform-specs"}) || !reflect.DeepEqual(r.Outputs, []string{"export/*/files.json"}) {
		t.Errorf("publisher %+v", r)
	}
	for _, w := range []string{"export-package", "post.json", `openace export pack --platform`, "mengunggah", "youtube-shorts, instagram, facebook, dan tiktok untuk video", "instagram, facebook, dan tiktok untuk carousel"} {
		if !strings.Contains(r.Instructions, w) {
			t.Errorf("instruksi publisher kurang %q", w)
		}
	}
	if !usesLongTools(r.Skills) {
		t.Error("publisher harus memakai alat panjang")
	}
	b, err := os.ReadFile("../skills/builtin/export-package/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"youtube-shorts", "instagram", "facebook", "tiktok", `"title"`, `"hashtags"`, "2200", "5000", "post.json tidak sah", "export pack --platform", "--video", "--slides", "--alignment", "paket youtube-shorts butuh video", "slide-01.png", "subtitles.srt", "Platform tujuan:", "paket: youtube-shorts, instagram"} {
		if !strings.Contains(string(b), w) {
			t.Errorf("skill export-package kurang %q", w)
		}
	}
}

func TestReviewRubricMentionsFormat(t *testing.T) {
	b, err := os.ReadFile("../skills/builtin/review-rubric/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`"decision"`, "lolos", "revisi", "isi", "visual", "teknis", "render probe", "render frames", "review.json"} {
		if !strings.Contains(string(b), w) {
			t.Errorf("skill kurang %q", w)
		}
	}
}

func TestPromptRetryNoteHeading(t *testing.T) {
	out := TaskPrompt(PromptInput{Role: Role{Name: "X"}, Note: "Catatan dari Director:\nubah hook"})
	if !strings.Contains(out, "## Catatan untuk percobaan ini\nCatatan dari Director:\nubah hook") {
		t.Errorf("judul catatan: %s", out)
	}
	if strings.Contains(out, "dari pemilik\n") || strings.Contains(out, "## Catatan ulang") {
		t.Error("judul lama masih ada")
	}
	if strings.Contains(TaskPrompt(PromptInput{Role: Role{Name: "X"}}), "Catatan untuk percobaan") {
		t.Error("tanpa note tidak ada bagian catatan")
	}
}

func TestReviewerPromptHasLongTools(t *testing.T) {
	r, _ := FindRole("reviewer")
	out := TaskPrompt(PromptInput{Role: r})
	for _, w := range []string{"10 menit", "1020000"} {
		if !strings.Contains(out, w) {
			t.Errorf("prompt reviewer kurang %q", w)
		}
	}
	for _, w := range []string{"review-rubric", `openace render probe --in`, `openace render frames --in`, "review.json", "assets/", "design/"} {
		if !strings.Contains(r.Instructions+out, w) {
			t.Errorf("reviewer kurang %q", w)
		}
	}
	if !reflect.DeepEqual(r.Skills, []string{"review-rubric", "platform-specs"}) || !reflect.DeepEqual(r.Outputs, []string{"review.json"}) {
		t.Errorf("reviewer %+v", r)
	}
}

func TestDirectorPrompt(t *testing.T) {
	r, _ := FindRole("director")
	out := DirectorPrompt(DirectorInput{
		Role:       r,
		Production: store.Production{Title: "Judul X", Brief: "Brief Y", SourceURLs: []string{"https://contoh.id/v"}},
		Stages: []StageInfo{
			{ID: "research", Role: "researcher", RoleName: "Researcher"},
			{ID: "script", Role: "scriptwriter", RoleName: "Scriptwriter", After: []string{"research"}},
			{ID: "compose", Role: "composer", RoleName: "Composer", After: []string{"design", "narration"}},
		},
	})
	for _, w := range []string{
		"Director", r.Goal, r.Instructions, "Judul X", "<brief>\nBrief Y\n</brief>", "https://contoh.id/v",
		"- research (Researcher)\n", "- script (Scriptwriter) setelah research\n", "- compose (Composer) setelah design, narration\n",
		"[OpenACE]", "[Pemilik]",
		`openace say`, `openace director status`, `openace director retry <tahap> --note`, `openace director answer <tahap>`,
		"pemilik tidak membaca terminal", "jangan memanggil `report`",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("prompt Director kurang %q", w)
		}
	}
}

func TestPlatformsInPrompts(t *testing.T) {
	role := Role{Name: "Publisher"}
	p := store.Production{Title: "T", Platforms: []string{"youtube-shorts", "instagram"}}
	if !strings.Contains(TaskPrompt(PromptInput{Role: role, Production: p}), "Platform tujuan: youtube-shorts, instagram\n") {
		t.Error("TaskPrompt tanpa platform")
	}
	if !strings.Contains(ProductionInstructions(p), "Platform tujuan: youtube-shorts, instagram\n") {
		t.Error("ProductionInstructions tanpa platform")
	}
	p.Platforms = nil
	if strings.Contains(TaskPrompt(PromptInput{Role: role, Production: p}), "Platform tujuan") || strings.Contains(ProductionInstructions(p), "Platform tujuan") {
		t.Error("platform kosong tidak boleh muncul")
	}
}

func TestBuiltinAnalysisTeams(t *testing.T) {
	for id, skill := range map[string]string{"copy-analyst": "copywriting-format", "visual-analyst": "visual-style-analysis"} {
		r, ok := FindRole(id)
		if !ok || !reflect.DeepEqual(r.Skills, []string{skill}) || !reflect.DeepEqual(r.Outputs, []string{"analysis/report.md"}) {
			t.Errorf("%s: %+v", id, r)
		}
	}
	for kind, teamID := range MasterTeam {
		var tm *Team
		for i := range Teams {
			if Teams[i].ID == teamID {
				tm = &Teams[i]
			}
		}
		if tm == nil || tm.ContentType != "analisis" || !tm.Builtin || len(tm.Stages) != 1 ||
			tm.Stages[0].ID != "analyze" || tm.Stages[0].Role != MasterRole[kind] {
			t.Errorf("%s: %+v", kind, tm)
		}
	}
}

func TestPlannerCatalog(t *testing.T) {
	r, ok := FindRole(PlannerRole)
	if !ok || !reflect.DeepEqual(r.Skills, []string{"content-planning"}) || !reflect.DeepEqual(r.Outputs, []string{"plan/plan.json"}) {
		t.Fatalf("%+v", r)
	}
	var tm *Team
	for i := range Teams {
		if Teams[i].ID == PlannerTeam {
			tm = &Teams[i]
		}
	}
	if tm == nil || tm.ContentType != AnalysisContentType || len(tm.Stages) != 1 || tm.Stages[0].ID != "plan" || tm.Stages[0].Role != PlannerRole {
		t.Fatalf("%+v", tm)
	}
	if err := tm.Validate(nil); err != nil {
		t.Fatal(err)
	}
	for _, v := range MasterTeam {
		if v == PlannerTeam {
			t.Error("MasterTeam memuat planner")
		}
	}
	for _, v := range MasterRole {
		if v == PlannerRole {
			t.Error("MasterRole memuat planner")
		}
	}
	if PlanKind != "plan" {
		t.Error(PlanKind)
	}
}

// TestNoOpenaceBinInBuiltinPrompts: built-in prompts name the shell-neutral
// `openace` command, never the shell-specific "$OPENACE_BIN".
func TestNoOpenaceBinInBuiltinPrompts(t *testing.T) {
	check := func(name, s string) {
		t.Helper()
		if strings.Contains(s, "$OPENACE_BIN") {
			t.Errorf("%s memuat $OPENACE_BIN", name)
		}
		if !strings.Contains(s, "openace ") {
			t.Errorf("%s tidak memuat \"openace \"", name)
		}
	}
	check("skillCommands", skillCommands)
	check("longTools", longTools)
	check("askRules", askRules)
	for _, r := range Roles {
		if strings.Contains(r.Instructions, "$OPENACE_BIN") {
			t.Errorf("peran %s memuat $OPENACE_BIN", r.ID)
		}
		p := store.Production{Title: "T", Brief: "B", Language: "id"}
		check("TaskPrompt "+r.ID, TaskPrompt(PromptInput{Role: r, Production: p}))
		check("DirectorPrompt "+r.ID, DirectorPrompt(DirectorInput{Role: r, Production: p}))
	}
}

// TestEditedRoleKeepsOpenaceBin: a stored role that is an old version plus an
// owner edit stays untouched by the upgrade.
func TestEditedRoleKeepsOpenaceBin(t *testing.T) {
	n := 0
	for _, old := range oldBuiltinRoles {
		if !strings.Contains(old.Instructions, "$OPENACE_BIN") {
			continue
		}
		n++
		lib, _ := newLib(t, nil)
		edited := old
		edited.Instructions += " Tambahan pemilik."
		if err := lib.putRole(ctx, edited); err != nil {
			t.Fatal(err)
		}
		if err := lib.UpgradeBuiltinRoles(ctx); err != nil {
			t.Fatal(err)
		}
		got, err := lib.Role(ctx, old.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Instructions != edited.Instructions {
			t.Errorf("%s: editan pemilik tertimpa", old.ID)
		}
	}
	if n < 5 {
		t.Fatalf("hanya %d versi lama dengan $OPENACE_BIN", n)
	}
}
