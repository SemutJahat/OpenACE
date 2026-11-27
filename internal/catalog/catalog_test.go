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
		t.Fatal("title-to-video is missing")
	}
}

func TestValidateRejectsCycle(t *testing.T) {
	tpl := Team{ID: "x", Stages: []Stage{
		{ID: "a", Role: "researcher", After: []string{"b"}},
		{ID: "b", Role: "scriptwriter", After: []string{"a"}},
	}}
	if err := tpl.Validate(roleOK); err == nil {
		t.Fatal("a cycle must be rejected")
	}
}

func TestValidateRejectsSelfLoop(t *testing.T) {
	tpl := Team{ID: "x", Stages: []Stage{{ID: "a", Role: "researcher", After: []string{"a"}}}}
	if err := tpl.Validate(roleOK); err == nil {
		t.Fatal("a self-loop must be rejected")
	}
}

func TestValidateRejectsUnknownRole(t *testing.T) {
	tpl := Team{ID: "x", Stages: []Stage{{ID: "a", Role: "tukang-sulap"}}}
	if err := tpl.Validate(roleOK); err == nil {
		t.Fatal("an unknown role must be rejected")
	}
}

func TestValidateRejectsMissingAfterAndDuplicate(t *testing.T) {
	if err := (Team{Stages: []Stage{{ID: "a", Role: "researcher", After: []string{"z"}}}}).Validate(roleOK); err == nil {
		t.Error("a missing After must be rejected")
	}
	if err := (Team{Stages: []Stage{{ID: "a", Role: "researcher"}, {ID: "a", Role: "researcher"}}}).Validate(roleOK); err == nil {
		t.Error("a duplicate ID must be rejected")
	}
}

func TestRolesHaveOutputs(t *testing.T) {
	if len(Roles) != 14 {
		t.Fatalf("want 14 roles, got %d", len(Roles))
	}
	for _, r := range Roles {
		if r.ID != "director" && len(r.Outputs) == 0 {
			t.Errorf("role %s has no outputs", r.ID)
		}
		if r.Instructions == "" || r.Goal == "" || r.Name == "" {
			t.Errorf("role %s is incomplete", r.ID)
		}
	}
	if r, ok := FindRole("director"); !ok || len(r.Outputs) != 0 {
		t.Error("director must exist without outputs")
	}
}

func TestTaskPromptMentionsReportAndOutputs(t *testing.T) {
	role, _ := FindRole("scriptwriter")
	p := store.Production{Title: "Judul X", Brief: "Brief Y", Language: "id"}
	out := TaskPrompt(PromptInput{Role: role, Production: p, Inputs: []string{"research/research.md"}, Note: "fix the hook"})
	wants := []string{
		`openace report --outcome done`, `openace artifact put`, `openace ask`,
		"script/script.md", "script/storyboard.json", "research/research.md",
		"Judul X", "Brief Y", "fix the hook", "partly", "refused",
	}
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("prompt missing %q", w)
		}
	}
	en := TaskPrompt(PromptInput{Role: role, Production: store.Production{Language: "en"}})
	if !strings.Contains(en, `in the language with code "en"`) || !strings.Contains(en, "brief.md") {
		t.Error("language line / brief.md")
	}
	for _, w := range []string{"<brief>", "</brief>", "ask", "wait", "blocked", "nothing", "artifact put", "real matching file"} {
		if !strings.Contains(out, w) {
			t.Errorf("prompt missing %q", w)
		}
	}
}

func TestProductionInstructionsMentionsTaskShow(t *testing.T) {
	s := ProductionInstructions(store.Production{Title: "T"})
	for _, w := range []string{"wait", "blocked", "real matching file"} {
		if !strings.Contains(s, w) {
			t.Errorf("instructions missing %q", w)
		}
	}
	if !strings.Contains(s, `openace task show`) || !strings.Contains(s, "report") {
		t.Error("instructions missing")
	}
}

func TestPromptsWarnAboutLongTools(t *testing.T) {
	for name, s := range map[string]string{
		"instructions": ProductionInstructions(store.Production{Title: "T"}),
		"prompt":       TaskPrompt(PromptInput{Role: Role{Name: "Designer", Skills: []string{"visual-style"}}}),
	} {
		for _, w := range []string{"10 minutes", "2 minutes", "1020000", `openace artifact list`} {
			if !strings.Contains(s, w) {
				t.Errorf("%s missing %q", name, w)
			}
		}
	}
	if strings.Contains(TaskPrompt(PromptInput{Role: Role{Name: "Penulis", Skills: []string{"script-short-story"}}}), "10 minutes") {
		t.Error("a role without long tools needs no warning")
	}
}

func TestBuiltinTeamsValid(t *testing.T) {
	want := map[string]struct {
		name, content string
		stages        []Stage
	}{
		TitleVideoTeam:         {"Title to Video", "video", nil},
		"analisis-copywriting": {"Copywriting Analysis", "analisis", []Stage{{ID: "analyze", Role: "copy-analyst"}}},
		"analisis-visual":      {"Visual Analysis", "analisis", []Stage{{ID: "analyze", Role: "visual-analyst"}}},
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
			t.Errorf("unexpected team %s", tm.ID)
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
			t.Errorf("outputs %q must be rejected", outs)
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
		t.Fatal("composer is missing")
	}
	if !reflect.DeepEqual(r.Skills, []string{"remotion-composition", "platform-specs"}) || !reflect.DeepEqual(r.Outputs, []string{"renders/*.mp4"}) {
		t.Fatalf("%+v", r)
	}
	for _, w := range []string{"remotion/src/data/video.json", `openace render video`, `openace render frames`, "renders/video.mp4"} {
		if !strings.Contains(r.Instructions, w) {
			t.Errorf("instructions missing %q", w)
		}
	}
}

func TestTaskPromptUsesStageOutputs(t *testing.T) {
	role, _ := FindRole("composer")
	out := TaskPrompt(PromptInput{Role: role, Outputs: []string{"slides/*.png"}})
	if !strings.Contains(out, "- slides/*.png") || strings.Contains(out, "- renders/*.mp4") {
		t.Fatalf("the stage outputs were not used:\n%s", out)
	}
	if !strings.Contains(TaskPrompt(PromptInput{Role: role}), "- renders/*.mp4") {
		t.Fatal("without stage outputs the role outputs must be used")
	}
}

func TestPromptsWarnAboutLongRender(t *testing.T) {
	role, _ := FindRole("composer")
	for name, s := range map[string]string{
		"instructions": ProductionInstructions(store.Production{Title: "T"}),
		"prompt":       TaskPrompt(PromptInput{Role: role}),
	} {
		for _, w := range []string{`openace render`, "several minutes", "1020000", `openace artifact list`} {
			if !strings.Contains(s, w) {
				t.Errorf("%s missing %q", name, w)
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
	for _, w := range []string{"- design/*.png", `openace image`, "1080x1920", "no text inside the image", "design/s1.png", "design/s2.png", "in the order of the storyboard scenes", "design/carousel.md"} {
		if !strings.Contains(p, w) {
			t.Errorf("prompt Designer missing %q", w)
		}
	}
	composer, _ := FindRole("composer")
	for _, w := range []string{"design/carousel.md", "SlideSquare", "1:1", "design/style.md"} {
		if !strings.Contains(composer.Instructions, w) {
			t.Errorf("Composer instructions missing %q", w)
		}
	}
}

func TestPromptShowsSourceURLs(t *testing.T) {
	p := store.Production{Title: "T", Brief: "b",
		SourceURLs:   []string{"https://youtu.be/abc", "https://www.tiktok.com/@a/video/1"},
		SourceVideos: []string{"source/lokal-iklan/video.mp4"}}
	for name, s := range map[string]string{
		"prompt":       TaskPrompt(PromptInput{Role: Role{Name: "Cloner"}, Production: p}),
		"instructions": ProductionInstructions(p),
	} {
		for _, w := range []string{"Reference links:", "- https://youtu.be/abc", "- https://www.tiktok.com/@a/video/1",
			"Reference videos (uploaded by the owner):", "- source/lokal-iklan/video.mp4"} {
			if !strings.Contains(s, w) {
				t.Errorf("%s missing %q", name, w)
			}
		}
	}
	for name, s := range map[string]string{
		"prompt":       TaskPrompt(PromptInput{Role: Role{Name: "X"}, Production: store.Production{Title: "T"}}),
		"instructions": ProductionInstructions(store.Production{Title: "T"}),
	} {
		if strings.Contains(s, "Reference links:") || strings.Contains(s, "Reference videos") {
			t.Errorf("%s: without sources there must be no references section", name)
		}
	}
}

func TestBlueprintPromptMentionsLongFetch(t *testing.T) {
	s := TaskPrompt(PromptInput{Role: Role{Name: "X", Skills: []string{"content-blueprint"}}})
	for _, w := range []string{"fetch", "15 minutes", "transcribe", "7 minutes", "1020000"} {
		if !strings.Contains(s, w) {
			t.Errorf("prompt missing %q", w)
		}
	}
	for _, w := range []string{"fetch", "15 minutes", "7 minutes"} {
		if !strings.Contains(ProductionInstructions(store.Production{}), w) {
			t.Errorf("instructions missing %q", w)
		}
	}
}

func TestUsesLongToolsMotion(t *testing.T) {
	if !usesLongTools([]string{"motion-animation"}) {
		t.Fatal("motion-animation must use the long tools")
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
				t.Errorf("%s: review stage %+v", tm.ID, rev)
			}
			if last := tm.Stages[len(tm.Stages)-1]; last.ID != "publish" || last.Role != "publisher" || !reflect.DeepEqual(last.After, []string{"review"}) {
				t.Errorf("%s: last stage %+v", tm.ID, last)
			}
		default:
			if rev != nil {
				t.Errorf("%s must not have a reviewer", tm.ID)
			}
		}
		if err := tm.Validate(roleOK); err != nil {
			t.Errorf("%s: %v", tm.ID, err)
		}
	}
	if n != 2 {
		t.Fatalf("%d teams with a review", n)
	}
	// An old version with a publish stage is only the Indonesian name of a
	// current team: same stages, other name.
	for _, o := range oldBuiltinTeams {
		for _, s := range o.Stages {
			if s.Role != "publisher" {
				continue
			}
			cur, ok := findTeam(o.ID)
			if !ok || cur.Name == o.Name || !reflect.DeepEqual(cur.Stages, o.Stages) {
				t.Errorf("old %s has a publisher but is not a renamed current team", o.ID)
			}
		}
	}
}

func TestPublisherRole(t *testing.T) {
	r, ok := FindRole("publisher")
	if !ok {
		t.Fatal("the publisher role is missing")
	}
	if !reflect.DeepEqual(r.Skills, []string{"export-package", "platform-specs"}) || !reflect.DeepEqual(r.Outputs, []string{"export/*/files.json"}) {
		t.Errorf("publisher %+v", r)
	}
	for _, w := range []string{"export-package", "post.json", `openace export pack --platform`, "upload", "youtube-shorts, instagram, facebook, and tiktok for a video", "instagram, facebook, and tiktok for a carousel"} {
		if !strings.Contains(r.Instructions, w) {
			t.Errorf("publisher instructions missing %q", w)
		}
	}
	if !usesLongTools(r.Skills) {
		t.Error("publisher must use the long tools")
	}
	b, err := os.ReadFile("../skills/builtin/export-package/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"youtube-shorts", "instagram", "facebook", "tiktok", `"title"`, `"hashtags"`, "2200", "5000", "post.json is invalid", "export pack --platform", "--video", "--slides", "--alignment", "the youtube-shorts package needs a video", "slide-01.png", "subtitles.srt", "Target platforms:", "package: youtube-shorts, instagram"} {
		if !strings.Contains(string(b), w) {
			t.Errorf("skill export-package missing %q", w)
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
			t.Errorf("skill missing %q", w)
		}
	}
}

func TestPromptRetryNoteHeading(t *testing.T) {
	out := TaskPrompt(PromptInput{Role: Role{Name: "X"}, Note: "Note from the Director:\nchange the hook"})
	if !strings.Contains(out, "## Note for this attempt\nNote from the Director:\nchange the hook") {
		t.Errorf("note heading: %s", out)
	}
	if strings.Contains(out, "from the owner\n") || strings.Contains(out, "## Retry note") {
		t.Error("the old heading is still there")
	}
	if strings.Contains(TaskPrompt(PromptInput{Role: Role{Name: "X"}}), "Note for this attempt") {
		t.Error("without a note there is no note section")
	}
}

func TestReviewerPromptHasLongTools(t *testing.T) {
	r, _ := FindRole("reviewer")
	out := TaskPrompt(PromptInput{Role: r})
	for _, w := range []string{"10 minutes", "1020000"} {
		if !strings.Contains(out, w) {
			t.Errorf("prompt reviewer missing %q", w)
		}
	}
	for _, w := range []string{"review-rubric", `openace render probe --in`, `openace render frames --in`, "review.json", "assets/", "design/"} {
		if !strings.Contains(r.Instructions+out, w) {
			t.Errorf("reviewer missing %q", w)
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
		"- research (Researcher)\n", "- script (Scriptwriter) after research\n", "- compose (Composer) after design, narration\n",
		"[OpenACE] ", "[Owner] ",
		`openace say`, `openace director status`, `openace director retry <stage> --note`, `openace director answer <stage>`,
		"the owner does not read the terminal", "do not call `report`",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("prompt Director missing %q", w)
		}
	}
}

func TestPlatformsInPrompts(t *testing.T) {
	role := Role{Name: "Publisher"}
	p := store.Production{Title: "T", Platforms: []string{"youtube-shorts", "instagram"}}
	if !strings.Contains(TaskPrompt(PromptInput{Role: role, Production: p}), "Target platforms: youtube-shorts, instagram\n") {
		t.Error("TaskPrompt lacks the platforms")
	}
	if !strings.Contains(ProductionInstructions(p), "Target platforms: youtube-shorts, instagram\n") {
		t.Error("ProductionInstructions lacks the platforms")
	}
	p.Platforms = nil
	if strings.Contains(TaskPrompt(PromptInput{Role: role, Production: p}), "Target platforms") || strings.Contains(ProductionInstructions(p), "Target platforms") {
		t.Error("an empty platform list must not show")
	}
}

func TestBuiltinAnalysisTeams(t *testing.T) {
	for id, skills := range map[string][]string{"copy-analyst": {"copywriting-format"}, "visual-analyst": {"visual-style-analysis", "reference-breakdown"}} {
		r, ok := FindRole(id)
		if !ok || !reflect.DeepEqual(r.Skills, skills) || !reflect.DeepEqual(r.Outputs, []string{"analysis/report.md"}) {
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
			t.Error("MasterTeam contains the planner")
		}
	}
	for _, v := range MasterRole {
		if v == PlannerRole {
			t.Error("MasterRole contains the planner")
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
			t.Errorf("%s contains $OPENACE_BIN", name)
		}
		if !strings.Contains(s, "openace ") {
			t.Errorf("%s does not contain \"openace \"", name)
		}
	}
	check("skillCommands", skillCommands)
	check("longTools", longTools)
	check("askRules", askRules)
	for _, r := range Roles {
		if strings.Contains(r.Instructions, "$OPENACE_BIN") {
			t.Errorf("role %s contains $OPENACE_BIN", r.ID)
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
		edited.Instructions += " Owner addition."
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
			t.Errorf("%s: the owner edit was overwritten", old.ID)
		}
	}
	if n < 5 {
		t.Fatalf("only %d old versions with $OPENACE_BIN", n)
	}
}

// TestLangLine: the content language follows the persona when there is one
// (or for a plan), else the production's code, with "id" for an empty code
// (productions from before the English default); owner-facing text is
// always English.
func TestLangLine(t *testing.T) {
	const owner = "Write everything meant for the owner (say messages, ask questions, report notes) in English."
	cases := []struct {
		name string
		p    store.Production
		want string
	}{
		{"en", store.Production{Language: "en"}, `in the language with code "en"`},
		{"id", store.Production{Language: "id"}, `in the language with code "id"`},
		{"empty", store.Production{}, `in the language with code "id"`},
		{"persona", store.Production{Language: "en", PersonaID: "p1"}, "the persona's Language field describes"},
		{"plan", store.Production{Kind: PlanKind}, "`plan/persona.md`"},
	}
	for _, c := range cases {
		got := langLine(c.p)
		if !strings.Contains(got, c.want) || !strings.Contains(got, owner) {
			t.Errorf("%s: %q", c.name, got)
		}
		if c.p.PersonaID != "" && strings.Contains(got, "with code") {
			t.Errorf("%s: a persona production must not name a code: %q", c.name, got)
		}
	}
}
