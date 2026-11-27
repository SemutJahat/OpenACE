package catalog

import (
	"fmt"
	"path"
	"strings"
)

// Stage is one step of a team flow. Outputs, when not empty, replace the
// role's outputs for this stage (glob patterns relative to the production folder).
type Stage struct {
	ID      string   `json:"id"`
	Role    string   `json:"role"`
	After   []string `json:"after"`
	Outputs []string `json:"outputs,omitempty"`
}

// Team is a flow of stages forming a DAG. Roles maps role ID to a default
// profile ID (may be empty); ImageEngines maps role ID to an image engine ID.
type Team struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	ContentType  string            `json:"contentType"`
	Stages       []Stage           `json:"stages"`
	Roles        map[string]string `json:"roles"`
	ImageEngines map[string]string `json:"imageEngines"`
	Builtin      bool              `json:"builtin"`
}

// Teams lists the built-in teams. Team IDs match the Plan 2 template IDs.
// Before a Composer, the design stage must also leave the images it uses:
// one per storyboard scene for a video, the slide copy and images for a
// carousel.
var Teams = []Team{
	{ID: "carousel", Name: "Carousel", ContentType: "carousel", Builtin: true, Stages: []Stage{
		{ID: "research", Role: "researcher"},
		{ID: "script", Role: "scriptwriter", After: []string{"research"}},
		{ID: "design", Role: "designer", After: []string{"script"}, Outputs: []string{"design/style.md", "design/carousel.md", "design/*.png"}},
		{ID: "compose", Role: "composer", After: []string{"design"}, Outputs: []string{"slides/*.png"}},
		{ID: "review", Role: "reviewer", After: []string{"compose"}},
		{ID: "publish", Role: "publisher", After: []string{"review"}},
	}},
	{ID: TitleVideoTeam, Name: "Title to Video", ContentType: "video", Builtin: true, Stages: []Stage{
		{ID: "research", Role: "researcher"},
		{ID: "narration-script", Role: "narration-writer", After: []string{"research"}},
		{ID: "voice", Role: "narrator", After: []string{"narration-script"}},
		{ID: "storyboard", Role: "storyboarder", After: []string{"voice", "narration-script"}},
		{ID: "animate", Role: "animator", After: []string{"storyboard", "voice", "narration-script"}},
		{ID: "review", Role: "reviewer", After: []string{"animate"}},
		{ID: "publish", Role: "publisher", After: []string{"review"}},
	}},
	{ID: "analisis-copywriting", Name: "Copywriting Analysis", ContentType: AnalysisContentType, Builtin: true, Stages: []Stage{
		{ID: "analyze", Role: "copy-analyst"},
	}},
	{ID: "analisis-visual", Name: "Visual Analysis", ContentType: AnalysisContentType, Builtin: true, Stages: []Stage{
		{ID: "analyze", Role: "visual-analyst"},
	}},
	{ID: PlannerTeam, Name: "Content Planner", ContentType: AnalysisContentType, Builtin: true, Stages: []Stage{
		{ID: "plan", Role: PlannerRole},
	}},
}

// AnalysisContentType is the content type of the Master Data analysis teams;
// they never make content productions.
const AnalysisContentType = "analisis"

// TitleVideoTeam is the built-in team that makes a video from a title.
const TitleVideoTeam = "judul-ke-video"

// The Content Planner team, role and production kind. They are separate from
// Master Data and never enter MasterTeam/MasterRole.
const (
	PlannerTeam = "content-planner"
	PlannerRole = "content-planner"
	PlanKind    = "plan"
)

// MasterTeam and MasterRole map a master data kind to the team and role
// that analyse it.
var (
	MasterTeam = map[string]string{"copywriting": "analisis-copywriting", "visual": "analisis-visual"}
	MasterRole = map[string]string{"copywriting": "copy-analyst", "visual": "visual-analyst"}
)

// oldBuiltinTeams are the built-in teams as they were before the publish
// stage was added (the four of Plan 6, with review), then before the review
// stage was added: the four as of c09480c/1e60bad, then three as first
// shipped in 45d3d53/f0340a4 (no design outputs), stored before any team
// upgrade existed. Only teams that still ship are listed; the retired ones
// are removed by RetireBuiltins. The Indonesian-named teams from before the
// English translation are listed too.
// UpgradeBuiltinTeams replaces a stored team equal to one of them with the
// current version.
var oldBuiltinTeams = []Team{
	// Before the English translation.
	{ID: "judul-ke-video", Name: "Judul ke Video", ContentType: "video", Builtin: true, Stages: []Stage{
		{ID: "research", Role: "researcher"},
		{ID: "narration-script", Role: "narration-writer", After: []string{"research"}},
		{ID: "voice", Role: "narrator", After: []string{"narration-script"}},
		{ID: "storyboard", Role: "storyboarder", After: []string{"voice", "narration-script"}},
		{ID: "animate", Role: "animator", After: []string{"storyboard", "voice", "narration-script"}},
		{ID: "review", Role: "reviewer", After: []string{"animate"}},
		{ID: "publish", Role: "publisher", After: []string{"review"}},
	}},
	{ID: "analisis-copywriting", Name: "Analisis Copywriting", ContentType: AnalysisContentType, Builtin: true, Stages: []Stage{
		{ID: "analyze", Role: "copy-analyst"},
	}},
	{ID: "analisis-visual", Name: "Analisis Visual", ContentType: AnalysisContentType, Builtin: true, Stages: []Stage{
		{ID: "analyze", Role: "visual-analyst"},
	}},
	{ID: "carousel", Name: "Carousel", ContentType: "carousel", Builtin: true, Stages: []Stage{
		{ID: "research", Role: "researcher"},
		{ID: "script", Role: "scriptwriter", After: []string{"research"}},
		{ID: "design", Role: "designer", After: []string{"script"}, Outputs: []string{"design/style.md", "design/carousel.md", "design/*.png"}},
		{ID: "compose", Role: "composer", After: []string{"design"}, Outputs: []string{"slides/*.png"}},
		{ID: "review", Role: "reviewer", After: []string{"compose"}},
	}},
	{ID: "carousel", Name: "Carousel", ContentType: "carousel", Builtin: true, Stages: []Stage{
		{ID: "research", Role: "researcher"},
		{ID: "script", Role: "scriptwriter", After: []string{"research"}},
		{ID: "design", Role: "designer", After: []string{"script"}, Outputs: []string{"design/style.md", "design/carousel.md", "design/*.png"}},
		{ID: "compose", Role: "composer", After: []string{"design"}, Outputs: []string{"slides/*.png"}},
	}},
	{ID: "carousel", Name: "Carousel", ContentType: "carousel", Builtin: true, Stages: []Stage{
		{ID: "research", Role: "researcher"},
		{ID: "script", Role: "scriptwriter", After: []string{"research"}},
		{ID: "design", Role: "designer", After: []string{"script"}},
		{ID: "compose", Role: "composer", After: []string{"design"}, Outputs: []string{"slides/*.png"}},
	}},
}

// validOutput accepts a non-empty, well-formed glob relative to the
// production folder without surrounding spaces or a ".." element.
func validOutput(pat string) bool {
	if pat == "" || pat != strings.TrimSpace(pat) || path.IsAbs(pat) || strings.HasPrefix(pat, "\\") {
		return false
	}
	if _, err := path.Match(pat, ""); err != nil {
		return false
	}
	for _, el := range strings.FieldsFunc(pat, func(r rune) bool { return r == '/' || r == '\\' }) {
		if el == ".." {
			return false
		}
	}
	return true
}

// Validate rejects unknown roles (checked through roleExists; nil accepts any),
// missing After targets, duplicate IDs, cycles, and stage outputs that are
// empty, malformed, padded with spaces, absolute or contain "..".
func (t Team) Validate(roleExists func(string) bool) error {
	seen := map[string]bool{}
	for _, s := range t.Stages {
		if s.ID == "" {
			return fmt.Errorf("stage without an ID")
		}
		if seen[s.ID] {
			return fmt.Errorf("duplicate stage ID: %s", s.ID)
		}
		seen[s.ID] = true
		if roleExists != nil && !roleExists(s.Role) {
			return fmt.Errorf("stage %s uses an unknown role: %s", s.ID, s.Role)
		}
		for _, o := range s.Outputs {
			if !validOutput(o) {
				return fmt.Errorf("stage %s has an invalid output pattern: %q (it must be a valid glob, relative to the production folder, with no leading or trailing spaces and no ..)", s.ID, o)
			}
		}
	}
	after := map[string][]string{}
	for _, s := range t.Stages {
		for _, a := range s.After {
			if !seen[a] {
				return fmt.Errorf("stage %s points to a stage that does not exist: %s", s.ID, a)
			}
		}
		after[s.ID] = s.After
	}
	const (
		visiting = 1
		done     = 2
	)
	state := map[string]int{}
	var visit func(id string) error
	visit = func(id string) error {
		switch state[id] {
		case visiting:
			return fmt.Errorf("cycle at stage %s", id)
		case done:
			return nil
		}
		state[id] = visiting
		for _, a := range after[id] {
			if err := visit(a); err != nil {
				return err
			}
		}
		state[id] = done
		return nil
	}
	for _, s := range t.Stages {
		if err := visit(s.ID); err != nil {
			return err
		}
	}
	return nil
}
