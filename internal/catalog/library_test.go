package catalog

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"openace/internal/store"
)

var ctx = context.Background()

func newLib(t *testing.T, skillExists func(string) bool) (*Library, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return NewLibrary(st, skillExists), st
}

func TestSeedInsertsBuiltinsOnce(t *testing.T) {
	lib, _ := newLib(t, nil)
	if err := lib.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	roles, err := lib.Roles(ctx)
	if err != nil || len(roles) != len(Roles) {
		t.Fatalf("roles %d %v", len(roles), err)
	}
	teams, err := lib.Teams(ctx)
	if err != nil || len(teams) != len(Teams) {
		t.Fatalf("teams %d %v", len(teams), err)
	}
	r, err := lib.Role(ctx, "scriptwriter")
	if err != nil || len(r.Skills) != 4 {
		t.Fatalf("scriptwriter %+v %v", r, err)
	}
	r.Goal = "changed by the owner"
	r.Skills = nil
	if err := lib.SaveRole(ctx, r); err != nil {
		t.Fatal(err)
	}
	tm, _ := lib.Team(ctx, "carousel")
	tm.Name = "New name"
	if err := lib.SaveTeam(ctx, tm); err != nil {
		t.Fatal(err)
	}
	if err := lib.DeleteTeam(ctx, TitleVideoTeam); err != nil {
		t.Fatal(err)
	}
	if err := lib.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	r2, _ := lib.Role(ctx, "scriptwriter")
	if r2.Goal != "changed by the owner" || len(r2.Skills) != 0 {
		t.Fatalf("seed overwrote the role: %+v", r2)
	}
	tm2, _ := lib.Team(ctx, "carousel")
	if tm2.Name != "New name" {
		t.Fatalf("seed overwrote the team: %+v", tm2)
	}
	// A deleted builtin comes back only because its ID is absent again (never overwritten).
	if _, err := lib.Team(ctx, TitleVideoTeam); err != nil {
		t.Fatalf("deleted team must be recreated: %v", err)
	}
}

func TestSaveRoleValidates(t *testing.T) {
	lib, _ := newLib(t, func(n string) bool { return n == "exists" })
	ok := Role{ID: "video-maker", Name: "Maker", Skills: []string{"exists"}}
	if err := lib.SaveRole(ctx, ok); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]Role{
		"empty id":             {Name: "x"},
		"uppercase id":         {ID: "Besar", Name: "x"},
		"id starts with digit": {ID: "1abc", Name: "x"},
		"id too long":          {ID: "a123456789012345678901234567890123", Name: "x"},
		"empty name":           {ID: "abc", Name: "  "},
		"missing skill":        {ID: "abc", Name: "x", Skills: []string{"not-there"}},
	} {
		if err := lib.SaveRole(ctx, r); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", name, err)
		}
	}
	// nil callback accepts any skill
	lib2, _ := newLib(t, nil)
	if err := lib2.SaveRole(ctx, Role{ID: "abc", Name: "x", Skills: []string{"apa-saja"}}); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteRoleInUse(t *testing.T) {
	lib, _ := newLib(t, nil)
	if err := lib.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	if err := lib.DeleteRole(ctx, "researcher"); !errors.Is(err, ErrInUse) {
		t.Fatalf("want ErrInUse, got %v", err)
	}
	if err := lib.DeleteRole(ctx, "director"); err != nil {
		t.Fatal(err)
	}
	if err := lib.DeleteRole(ctx, "director"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if _, err := lib.Role(ctx, "director"); !errors.Is(err, ErrNotFound) || !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestTeamValidate(t *testing.T) {
	lib, _ := newLib(t, nil)
	if err := lib.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	cyc := Team{ID: "siklus", Name: "S", Stages: []Stage{
		{ID: "a", Role: "researcher", After: []string{"b"}},
		{ID: "b", Role: "scriptwriter", After: []string{"a"}},
	}}
	if err := lib.SaveTeam(ctx, cyc); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cycle: %v", err)
	}
	noRole := Team{ID: "no-role", Name: "S", Stages: []Stage{{ID: "a", Role: "magician"}}}
	if err := lib.SaveTeam(ctx, noRole); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown role: %v", err)
	}
	if err := lib.SaveTeam(ctx, Team{ID: "x", Name: "", Stages: nil}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty name: %v", err)
	}
	good := Team{ID: "baru", Name: "Baru", ContentType: "video", Stages: []Stage{{ID: "a", Role: "researcher"}}}
	if err := lib.SaveTeam(ctx, good); err != nil {
		t.Fatal(err)
	}
	got, err := lib.Team(ctx, "baru")
	if err != nil || got.Builtin || len(got.Stages) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	// built-in teams validate against the static roles
	for _, tm := range Teams {
		if err := tm.Validate(roleOK); err != nil {
			t.Errorf("%s: %v", tm.ID, err)
		}
	}
}

func TestTeamEditDoesNotTouchProductions(t *testing.T) {
	lib, st := newLib(t, nil)
	if err := lib.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	p, err := st.CreateProduction(ctx, store.Production{Title: "P", TemplateID: "carousel", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	made, err := st.CreateTasks(ctx, []store.Task{{ProductionID: p.ID, StageID: "research", RoleID: "researcher", Status: "queued"}})
	task := made[0]
	if err != nil {
		t.Fatal(err)
	}
	tm, _ := lib.Team(ctx, "carousel")
	tm.Stages = []Stage{{ID: "baru", Role: "reviewer"}}
	if err := lib.SaveTeam(ctx, tm); err != nil {
		t.Fatal(err)
	}
	if err := lib.DeleteTeam(ctx, "carousel"); err != nil {
		t.Fatal(err)
	}
	gp, err := st.GetProduction(ctx, p.ID)
	if err != nil || gp.TemplateID != "carousel" {
		t.Fatalf("production changed: %+v %v", gp, err)
	}
	tasks, err := st.ListTasks(ctx, p.ID)
	if err != nil || len(tasks) != 1 || tasks[0].ID != task.ID || tasks[0].StageID != "research" || tasks[0].RoleID != "researcher" {
		t.Fatalf("tasks changed: %+v %v", tasks, err)
	}
}

// plan3Composer is the built-in Composer as Plan 3 seeded it.
func plan3Composer(t *testing.T) Role {
	t.Helper()
	for _, r := range oldBuiltinRoles {
		if r.ID == "composer" && !slices.Contains(r.Skills, "remotion-composition") {
			return r
		}
	}
	t.Fatal("oldBuiltinRoles has no Plan 3 composer")
	return Role{}
}

// plan3DB stores roles and teams as a Plan 3 installation had them.
func plan3DB(t *testing.T, lib *Library, composer Role) {
	t.Helper()
	for _, r := range Roles {
		if r.ID == "composer" {
			r = composer
		}
		if err := lib.putRole(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	for _, tm := range Teams[:1] {
		if err := lib.putTeam(ctx, tm); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUpgradeBuiltinComposer(t *testing.T) {
	old := plan3Composer(t)
	if slices.Contains(old.Skills, "remotion-composition") {
		t.Fatal("the old version must not have remotion-composition")
	}
	cur, _ := FindRole("composer")

	lib, _ := newLib(t, nil)
	plan3DB(t, lib, old)
	if err := lib.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{TitleVideoTeam, "analisis-visual"} {
		if _, err := lib.Team(ctx, id); err != nil {
			t.Errorf("team %s was not added: %v", id, err)
		}
	}
	if r, _ := lib.Role(ctx, "composer"); !reflect.DeepEqual(r, old) {
		t.Fatalf("Seed must not overwrite: %+v", r)
	}
	if err := lib.UpgradeBuiltinRoles(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := lib.Role(ctx, "composer")
	if err != nil || !reflect.DeepEqual(got, cur) {
		t.Fatalf("composer was not upgraded: %+v %v", got, err)
	}
	// Idempotent; other roles stay as they were.
	if err := lib.UpgradeBuiltinRoles(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := lib.Role(ctx, "composer"); !reflect.DeepEqual(got, cur) {
		t.Fatalf("second upgrade changed it: %+v", got)
	}
	if r, _ := lib.Role(ctx, "researcher"); !reflect.DeepEqual(r, Roles[0]) {
		t.Fatalf("researcher changed: %+v", r)
	}

	// Any owner edit keeps the stored Composer.
	edits := map[string]func(*Role){
		"goal":         func(r *Role) { r.Goal = "changed by the owner" },
		"skills":       func(r *Role) { r.Skills = []string{"platform-specs", "visual-style"} },
		"outputs":      func(r *Role) { r.Outputs = []string{"renders/final.mp4"} },
		"name":         func(r *Role) { r.Name = "Arranger" },
		"instructions": func(r *Role) { r.Instructions += " Addition." },
	}
	for name, edit := range edits {
		lib, _ := newLib(t, nil)
		edited := old
		edited.Skills = slices.Clone(old.Skills)
		edited.Outputs = slices.Clone(old.Outputs)
		edit(&edited)
		plan3DB(t, lib, edited)
		if err := lib.UpgradeBuiltinRoles(ctx); err != nil {
			t.Fatal(err)
		}
		got, _ := lib.Role(ctx, "composer")
		if !reflect.DeepEqual(got, edited) {
			t.Errorf("%s: the owner's edit was overwritten: %+v", name, got)
		}
	}

	// A default profile alone is not an edit: the upgrade keeps it.
	libP, _ := newLib(t, nil)
	withProfile := old
	withProfile.DefaultProfileID = "p1"
	plan3DB(t, libP, withProfile)
	if err := libP.UpgradeBuiltinRoles(ctx); err != nil {
		t.Fatal(err)
	}
	wantP := cur
	wantP.DefaultProfileID = "p1"
	if got, _ := libP.Role(ctx, "composer"); !reflect.DeepEqual(got, wantP) {
		t.Fatalf("profile: %+v", got)
	}

	// A deleted Composer is not brought back by the upgrade.
	lib3, _ := newLib(t, nil)
	if err := lib3.UpgradeBuiltinRoles(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := lib3.Role(ctx, "composer"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("upgrade must not create a role: %v", err)
	}
}

// TestUpgradeEveryOldBuiltinRole: each stored old version (Plan 3 and Plan 4
// draft Composers, the Designer before scene images) becomes the current
// version, keeping its default profile; an edited Designer stays.
func TestUpgradeEveryOldBuiltinRole(t *testing.T) {
	ids := map[string]bool{}
	for i, old := range oldBuiltinRoles {
		ids[old.ID] = true
		cur, ok := FindRole(old.ID)
		if !ok {
			t.Fatalf("%d: role %s does not exist", i, old.ID)
		}
		if sameRole(old, cur) {
			t.Fatalf("%d: old version of %s equals the current version", i, old.ID)
		}
		lib, _ := newLib(t, nil)
		stored := old
		stored.DefaultProfileID = "p1"
		if err := lib.putRole(ctx, stored); err != nil {
			t.Fatal(err)
		}
		if err := lib.UpgradeBuiltinRoles(ctx); err != nil {
			t.Fatal(err)
		}
		want := cur
		want.DefaultProfileID = "p1"
		if want.Skills == nil {
			want.Skills = []string{}
		}
		if want.Outputs == nil {
			want.Outputs = []string{}
		}
		if got, _ := lib.Role(ctx, old.ID); !reflect.DeepEqual(got, want) {
			t.Errorf("%d: %s was not upgraded: %+v", i, old.ID, got)
		}
	}
	if !ids["designer"] || !ids["composer"] || !ids["publisher"] {
		t.Fatalf("old versions of Designer, Composer, and Publisher must be listed: %v", ids)
	}
	lib, _ := newLib(t, nil)
	edited, _ := FindRole("designer")
	for _, old := range oldBuiltinRoles {
		if old.ID == "designer" {
			edited = old
		}
	}
	edited.Instructions += " Owner addition."
	if err := lib.putRole(ctx, edited); err != nil {
		t.Fatal(err)
	}
	if err := lib.UpgradeBuiltinRoles(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := lib.Role(ctx, "designer"); !reflect.DeepEqual(got, edited) {
		t.Fatalf("the Designer edit was overwritten: %+v", got)
	}
}

func storedTeam(t *testing.T, lib *Library, id string) Team {
	t.Helper()
	tm, err := lib.Team(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

func TestUpgradeBuiltinTeamsKeepsRolesAndEngines(t *testing.T) {
	if len(oldBuiltinTeams) != 6 {
		t.Fatalf("oldBuiltinTeams %d", len(oldBuiltinTeams))
	}
	for _, old := range oldBuiltinTeams {
		cur, ok := findTeam(old.ID)
		if !ok || sameTeam(old, cur) {
			t.Fatalf("%s: the old version does not differ from the current one", old.ID)
		}
		lib, _ := newLib(t, nil)
		stored := old
		stored.Roles = map[string]string{"designer": "p9"}
		stored.ImageEngines = map[string]string{"designer": "e1"}
		if err := lib.putTeam(ctx, stored); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			if err := lib.UpgradeBuiltinTeams(ctx); err != nil {
				t.Fatal(err)
			}
			got := storedTeam(t, lib, old.ID)
			if !sameTeam(got, cur) || got.Roles["designer"] != "p9" || got.ImageEngines["designer"] != "e1" || !got.Builtin {
				t.Errorf("%s: %+v", old.ID, got)
			}
		}
	}
}

func TestUpgradeBuiltinTeamsSkipsEdited(t *testing.T) {
	var old Team
	for _, o := range oldBuiltinTeams {
		if o.ID == "carousel" {
			old = o
			break
		}
	}
	for name, edit := range map[string]func(*Team){
		"name": func(tm *Team) { tm.Name += " mine" },
		"type": func(tm *Team) { tm.ContentType = "video" },
		"stage": func(tm *Team) {
			tm.Stages = append(slices.Clone(tm.Stages), Stage{ID: "x", Role: "publisher", After: []string{"compose"}})
		},
	} {
		lib, _ := newLib(t, nil)
		stored := old
		edit(&stored)
		if err := lib.putTeam(ctx, stored); err != nil {
			t.Fatal(err)
		}
		if err := lib.UpgradeBuiltinTeams(ctx); err != nil {
			t.Fatal(err)
		}
		if got := storedTeam(t, lib, old.ID); !sameTeam(got, stored) {
			t.Errorf("%s: the edit was overwritten: %+v", name, got)
		}
	}
	// A deleted team stays deleted; a team already current is untouched.
	lib, _ := newLib(t, nil)
	if err := lib.UpgradeBuiltinTeams(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Team(ctx, old.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted team came back: %v", err)
	}
	cur, _ := findTeam(old.ID)
	cur.Roles = map[string]string{"designer": "p9"}
	cur.ImageEngines = map[string]string{"designer": "e1"}
	if err := lib.putTeam(ctx, cur); err != nil {
		t.Fatal(err)
	}
	if err := lib.UpgradeBuiltinTeams(ctx); err != nil {
		t.Fatal(err)
	}
	if got := storedTeam(t, lib, old.ID); !sameTeam(got, cur) || got.Roles["designer"] != "p9" || got.ImageEngines["designer"] != "e1" {
		t.Errorf("a team that was already current changed: %+v", got)
	}
}

func TestOldReviewerUpgraded(t *testing.T) {
	ids := map[string]bool{}
	for _, old := range oldBuiltinRoles {
		ids[old.ID] = true
	}
	if !ids["reviewer"] || !ids["director"] {
		t.Fatalf("old versions of Reviewer and Director must be listed: %v", ids)
	}
	for _, id := range []string{"reviewer", "director"} {
		for _, old := range oldBuiltinRoles {
			if old.ID != id {
				continue
			}
			lib, _ := newLib(t, nil)
			stored := old
			stored.DefaultProfileID = "p1"
			if err := lib.putRole(ctx, stored); err != nil {
				t.Fatal(err)
			}
			if err := lib.UpgradeBuiltinRoles(ctx); err != nil {
				t.Fatal(err)
			}
			cur, _ := FindRole(id)
			cur.DefaultProfileID = "p1"
			if cur.Skills == nil {
				cur.Skills = []string{}
			}
			if cur.Outputs == nil {
				cur.Outputs = []string{}
			}
			if got, _ := lib.Role(ctx, id); !reflect.DeepEqual(got, cur) {
				t.Errorf("%s was not upgraded: %+v", id, got)
			}
		}
	}
}

func findTeam(id string) (Team, bool) {
	for _, tm := range Teams {
		if tm.ID == id {
			return tm, true
		}
	}
	return Team{}, false
}

func TestSeedRecreatesDeletedAnalysisTeam(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib := NewLibrary(st, nil)
	if err := lib.Seed(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteTeam(context.Background(), "analisis-visual"); err != nil {
		t.Fatal(err)
	}
	if err := lib.Seed(context.Background()); err != nil {
		t.Fatal(err)
	}
	if tm, err := lib.Team(context.Background(), "analisis-visual"); err != nil || tm.ContentType != "analisis" {
		t.Fatalf("%v %+v", err, tm)
	}
}

func retiredStored(t *testing.T, lib *Library) {
	t.Helper()
	for _, id := range retiredTeams {
		tm := Team{ID: id, Name: id, ContentType: "video", Builtin: true, Stages: []Stage{{ID: "a", Role: "researcher"}}}
		if id == "explainer-pendek" {
			tm.Name = "Edited by the owner"
		}
		if err := lib.putTeam(ctx, tm); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRetireBuiltins(t *testing.T) {
	lib, _ := newLib(t, nil)
	retiredStored(t, lib)
	if err := lib.putTeam(ctx, Team{ID: "my-team", Name: "Punyaku", ContentType: "video", Stages: []Stage{{ID: "a", Role: "researcher"}}}); err != nil {
		t.Fatal(err)
	}
	if err := lib.putRole(ctx, Role{ID: "cloner", Name: "Cloner", Goal: "g", Instructions: "i"}); err != nil {
		t.Fatal(err)
	}
	if err := lib.RetireBuiltins(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range retiredTeams {
		if _, err := lib.Team(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s still exists: %v", id, err)
		}
	}
	if _, err := lib.Team(ctx, "my-team"); err != nil {
		t.Errorf("my-team is missing: %v", err)
	}
	if _, err := lib.Role(ctx, "cloner"); !errors.Is(err, ErrNotFound) {
		t.Errorf("cloner still exists: %v", err)
	}
	if err := lib.RetireBuiltins(ctx); err != nil {
		t.Fatalf("second time: %v", err)
	}
	if err := lib.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range retiredTeams {
		if _, err := lib.Team(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s kembali setelah Seed: %v", id, err)
		}
	}
}

func TestRetireKeepsCustomTeamWithRetiredID(t *testing.T) {
	lib, _ := newLib(t, nil)
	if err := lib.putTeam(ctx, Team{ID: "cerita-pendek", Name: "Punyaku", ContentType: "video", Stages: []Stage{{ID: "a", Role: "researcher"}}}); err != nil {
		t.Fatal(err)
	}
	if err := lib.RetireBuiltins(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Team(ctx, "cerita-pendek"); err != nil {
		t.Fatalf("custom team was deleted: %v", err)
	}
}

func TestRetireKeepsClonerInUse(t *testing.T) {
	lib, _ := newLib(t, nil)
	if err := lib.putRole(ctx, Role{ID: "cloner", Name: "Cloner", Goal: "g", Instructions: "i"}); err != nil {
		t.Fatal(err)
	}
	if err := lib.putTeam(ctx, Team{ID: "mine", Name: "Mine", ContentType: "video", Stages: []Stage{{ID: "clone", Role: "cloner"}}}); err != nil {
		t.Fatal(err)
	}
	if err := lib.RetireBuiltins(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Role(ctx, "cloner"); err != nil {
		t.Fatalf("cloner is in use but was deleted: %v", err)
	}
}

func TestTitleVideoTeam(t *testing.T) {
	tm, ok := findTeam(TitleVideoTeam)
	if !ok || tm.Name != "Title to Video" || tm.ContentType != "video" || !tm.Builtin {
		t.Fatalf("%+v", tm)
	}
	want := []Stage{
		{ID: "research", Role: "researcher"},
		{ID: "narration-script", Role: "narration-writer", After: []string{"research"}},
		{ID: "voice", Role: "narrator", After: []string{"narration-script"}},
		{ID: "storyboard", Role: "storyboarder", After: []string{"voice", "narration-script"}},
		{ID: "animate", Role: "animator", After: []string{"storyboard", "voice", "narration-script"}},
		{ID: "review", Role: "reviewer", After: []string{"animate"}},
		{ID: "publish", Role: "publisher", After: []string{"review"}},
	}
	if !reflect.DeepEqual(tm.Stages, want) {
		t.Fatalf("stages: %+v", tm.Stages)
	}
	if err := tm.Validate(roleOK); err != nil {
		t.Fatal(err)
	}
	roles := map[string]struct{ outputs, skills []string }{
		"narrator":         {[]string{"audio/alignment.json"}, []string{"narration-tts"}},
		"narration-writer": {[]string{"script/narration.txt", "script/sources.json"}, []string{"title-narration"}},
		"storyboarder":     {[]string{"script/storyboard.json"}, []string{"storyboard-timing", "storyboard-format", "shot-pattern"}},
		"animator":         {[]string{"renders/video.mp4"}, []string{"motion-animation", "remotion-composition", "platform-specs", "shot-pattern-animation"}},
	}
	for id, w := range roles {
		r, ok := FindRole(id)
		if !ok || !reflect.DeepEqual(r.Outputs, w.outputs) || !reflect.DeepEqual(r.Skills, w.skills) {
			t.Errorf("%s: %+v", id, r)
		}
	}
}

// Old cloner tasks no longer keep the role: the Clone & Reproduce
// productions are deleted at startup before RetireBuiltins runs.
func TestRetireDeletesClonerWithOldTasks(t *testing.T) {
	lib, st := newLib(t, nil)
	if err := lib.putRole(ctx, Role{ID: "cloner", Name: "Cloner", Goal: "g", Instructions: "i"}); err != nil {
		t.Fatal(err)
	}
	p, err := st.CreateProduction(ctx, store.Production{Title: "P", TemplateID: "lain", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTasks(ctx, []store.Task{{ProductionID: p.ID, StageID: "clone", RoleID: "cloner", Status: "done"}}); err != nil {
		t.Fatal(err)
	}
	if err := lib.putTeam(ctx, Team{ID: "mine", Name: "Mine", ContentType: "video", Stages: []Stage{{ID: "clone", Role: "cloner"}}}); err != nil {
		t.Fatal(err)
	}
	if err := lib.RetireBuiltins(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Role(ctx, "cloner"); err != nil {
		t.Fatalf("cloner is used by a custom team but was deleted: %v", err)
	}
	// Once the custom team is gone, the next start deletes the role.
	if err := lib.DeleteTeam(ctx, "mine"); err != nil {
		t.Fatal(err)
	}
	if err := lib.RetireBuiltins(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Role(ctx, "cloner"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cloner without a team must be deleted: %v", err)
	}
}

// The Reviewer never judges duration.
func TestReviewerIgnoresDuration(t *testing.T) {
	r, ok := FindRole("reviewer")
	if !ok {
		t.Fatal("reviewer does not exist")
	}
	if strings.Contains(r.Instructions, "and duration") {
		t.Fatal(r.Instructions)
	}
}

func TestNarratorIgnoresDuration(t *testing.T) {
	r, ok := FindRole("narrator")
	if !ok {
		t.Fatal("narrator does not exist")
	}
	if strings.Contains(r.Instructions, "matches the storyboard") {
		t.Fatal(r.Instructions)
	}
	if !strings.Contains(r.Instructions, "the duration is not limited") {
		t.Fatal(r.Instructions)
	}
}

func oldRole(t *testing.T, id string) Role {
	t.Helper()
	for _, r := range oldBuiltinRoles {
		if r.ID == id && r.Name == "Penulis Narasi" {
			return r
		}
	}
	t.Fatalf("no Indonesian %s in oldBuiltinRoles", id)
	return Role{}
}

// A stored untouched Indonesian role becomes the English current version and
// keeps its default profile; an edited one stays.
func TestUpgradeIndonesianRoleToEnglish(t *testing.T) {
	old := oldRole(t, "narration-writer")
	cur, _ := FindRole("narration-writer")
	if cur.Name != "Narration Writer" {
		t.Fatalf("current name %q", cur.Name)
	}
	lib, _ := newLib(t, nil)
	stored := old
	stored.DefaultProfileID = "p1"
	if err := lib.putRole(ctx, stored); err != nil {
		t.Fatal(err)
	}
	if err := lib.UpgradeBuiltinRoles(ctx); err != nil {
		t.Fatal(err)
	}
	got, _ := lib.Role(ctx, "narration-writer")
	if !sameRole(got, cur) || got.DefaultProfileID != "p1" {
		t.Fatalf("not upgraded: %+v", got)
	}

	lib, _ = newLib(t, nil)
	edited := old
	edited.Instructions += " Owner addition."
	if err := lib.putRole(ctx, edited); err != nil {
		t.Fatal(err)
	}
	if err := lib.UpgradeBuiltinRoles(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := lib.Role(ctx, "narration-writer"); !sameRole(got, edited) {
		t.Fatalf("edited role was overwritten: %+v", got)
	}
}

// An untouched Indonesian-named team becomes the English one, keeping its
// roles and image engines; an edited one stays.
func TestUpgradeIndonesianTeamToEnglish(t *testing.T) {
	var old Team
	for _, o := range oldBuiltinTeams {
		if o.ID == TitleVideoTeam {
			old = o
		}
	}
	if old.Name != "Judul ke Video" {
		t.Fatalf("no Indonesian title-video team: %+v", old)
	}
	cur, _ := findTeam(TitleVideoTeam)
	lib, _ := newLib(t, nil)
	stored := old
	stored.Roles = map[string]string{"designer": "p9"}
	stored.ImageEngines = map[string]string{"designer": "e1"}
	if err := lib.putTeam(ctx, stored); err != nil {
		t.Fatal(err)
	}
	if err := lib.UpgradeBuiltinTeams(ctx); err != nil {
		t.Fatal(err)
	}
	got := storedTeam(t, lib, TitleVideoTeam)
	if got.Name != "Title to Video" || !sameTeam(got, cur) || got.Roles["designer"] != "p9" || got.ImageEngines["designer"] != "e1" {
		t.Fatalf("not upgraded: %+v", got)
	}

	lib, _ = newLib(t, nil)
	edited := old
	edited.Name = "Judul ke Video saya"
	if err := lib.putTeam(ctx, edited); err != nil {
		t.Fatal(err)
	}
	if err := lib.UpgradeBuiltinTeams(ctx); err != nil {
		t.Fatal(err)
	}
	if got := storedTeam(t, lib, TitleVideoTeam); got.Name != edited.Name {
		t.Fatalf("edited team was overwritten: %+v", got)
	}
}
