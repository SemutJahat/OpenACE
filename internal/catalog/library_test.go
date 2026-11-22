package catalog

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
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
	r.Goal = "diubah pemilik"
	r.Skills = nil
	if err := lib.SaveRole(ctx, r); err != nil {
		t.Fatal(err)
	}
	tm, _ := lib.Team(ctx, "riset-naskah")
	tm.Name = "Nama baru"
	if err := lib.SaveTeam(ctx, tm); err != nil {
		t.Fatal(err)
	}
	if err := lib.DeleteTeam(ctx, "riset-visual-narasi"); err != nil {
		t.Fatal(err)
	}
	if err := lib.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	r2, _ := lib.Role(ctx, "scriptwriter")
	if r2.Goal != "diubah pemilik" || len(r2.Skills) != 0 {
		t.Fatalf("seed menimpa peran: %+v", r2)
	}
	tm2, _ := lib.Team(ctx, "riset-naskah")
	if tm2.Name != "Nama baru" {
		t.Fatalf("seed menimpa team: %+v", tm2)
	}
	// A deleted builtin comes back only because its ID is absent again (never overwritten).
	if _, err := lib.Team(ctx, "riset-visual-narasi"); err != nil {
		t.Fatalf("team terhapus harus diisi ulang: %v", err)
	}
}

func TestSaveRoleValidates(t *testing.T) {
	lib, _ := newLib(t, func(n string) bool { return n == "ada" })
	ok := Role{ID: "pembuat-video", Name: "Pembuat", Skills: []string{"ada"}}
	if err := lib.SaveRole(ctx, ok); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]Role{
		"id kosong":          {Name: "x"},
		"id huruf besar":     {ID: "Besar", Name: "x"},
		"id angka depan":     {ID: "1abc", Name: "x"},
		"id terlalu panjang": {ID: "a123456789012345678901234567890123", Name: "x"},
		"nama kosong":        {ID: "abc", Name: "  "},
		"skill hilang":       {ID: "abc", Name: "x", Skills: []string{"tidak-ada"}},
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
		t.Fatalf("siklus: %v", err)
	}
	noRole := Team{ID: "tanpa-peran", Name: "S", Stages: []Stage{{ID: "a", Role: "tukang-sulap"}}}
	if err := lib.SaveTeam(ctx, noRole); !errors.Is(err, ErrInvalid) {
		t.Fatalf("peran tak ada: %v", err)
	}
	if err := lib.SaveTeam(ctx, Team{ID: "x", Name: "", Stages: nil}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nama kosong: %v", err)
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
	p, err := st.CreateProduction(ctx, store.Production{Title: "P", TemplateID: "riset-naskah", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	made, err := st.CreateTasks(ctx, []store.Task{{ProductionID: p.ID, StageID: "research", RoleID: "researcher", Status: "queued"}})
	task := made[0]
	if err != nil {
		t.Fatal(err)
	}
	tm, _ := lib.Team(ctx, "riset-naskah")
	tm.Stages = []Stage{{ID: "baru", Role: "reviewer"}}
	if err := lib.SaveTeam(ctx, tm); err != nil {
		t.Fatal(err)
	}
	if err := lib.DeleteTeam(ctx, "riset-naskah"); err != nil {
		t.Fatal(err)
	}
	gp, err := st.GetProduction(ctx, p.ID)
	if err != nil || gp.TemplateID != "riset-naskah" {
		t.Fatalf("produksi berubah: %+v %v", gp, err)
	}
	tasks, err := st.ListTasks(ctx, p.ID)
	if err != nil || len(tasks) != 1 || tasks[0].ID != task.ID || tasks[0].StageID != "research" || tasks[0].RoleID != "researcher" {
		t.Fatalf("tugas berubah: %+v %v", tasks, err)
	}
}

// plan3Composer is the built-in Composer as Plan 3 seeded it.
func plan3Composer(t *testing.T) Role {
	t.Helper()
	for _, r := range oldBuiltinRoles {
		if r.ID == "composer" {
			return r
		}
	}
	t.Fatal("oldBuiltinRoles tanpa composer")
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
	for _, tm := range Teams[:2] {
		if err := lib.putTeam(ctx, tm); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUpgradeBuiltinComposer(t *testing.T) {
	old := plan3Composer(t)
	if slices.Contains(old.Skills, "remotion-composition") {
		t.Fatal("versi lama tidak boleh punya remotion-composition")
	}
	cur, _ := FindRole("composer")

	lib, _ := newLib(t, nil)
	plan3DB(t, lib, old)
	if err := lib.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"explainer-pendek", "cerita-pendek", "carousel"} {
		if _, err := lib.Team(ctx, id); err != nil {
			t.Errorf("team %s tidak ditambahkan: %v", id, err)
		}
	}
	if r, _ := lib.Role(ctx, "composer"); !reflect.DeepEqual(r, old) {
		t.Fatalf("Seed tidak boleh menimpa: %+v", r)
	}
	if err := lib.UpgradeBuiltinRoles(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := lib.Role(ctx, "composer")
	if err != nil || !reflect.DeepEqual(got, cur) {
		t.Fatalf("composer tidak diperbarui: %+v %v", got, err)
	}
	// Idempotent; other roles stay as they were.
	if err := lib.UpgradeBuiltinRoles(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := lib.Role(ctx, "composer"); !reflect.DeepEqual(got, cur) {
		t.Fatalf("upgrade kedua mengubah: %+v", got)
	}
	if r, _ := lib.Role(ctx, "researcher"); !reflect.DeepEqual(r, Roles[0]) {
		t.Fatalf("researcher berubah: %+v", r)
	}

	// Any owner edit keeps the stored Composer.
	edits := map[string]func(*Role){
		"goal":      func(r *Role) { r.Goal = "diubah pemilik" },
		"skills":    func(r *Role) { r.Skills = []string{"platform-specs", "visual-style"} },
		"outputs":   func(r *Role) { r.Outputs = []string{"renders/final.mp4"} },
		"nama":      func(r *Role) { r.Name = "Penyusun" },
		"instruksi": func(r *Role) { r.Instructions += " Tambahan." },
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
			t.Errorf("%s: editan pemilik tertimpa: %+v", name, got)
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
		t.Fatalf("profil: %+v", got)
	}

	// A deleted Composer is not brought back by the upgrade.
	lib3, _ := newLib(t, nil)
	if err := lib3.UpgradeBuiltinRoles(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := lib3.Role(ctx, "composer"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("upgrade tidak boleh membuat peran: %v", err)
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
			t.Fatalf("%d: peran %s tidak ada", i, old.ID)
		}
		if sameRole(old, cur) {
			t.Fatalf("%d: versi lama %s sama dengan versi sekarang", i, old.ID)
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
			t.Errorf("%d: %s tidak diperbarui: %+v", i, old.ID, got)
		}
	}
	if !ids["designer"] || !ids["composer"] || !ids["cloner"] || !ids["publisher"] {
		t.Fatalf("versi lama Designer, Composer, Cloner, dan Publisher harus terdaftar: %v", ids)
	}
	lib, _ := newLib(t, nil)
	edited, _ := FindRole("designer")
	for _, old := range oldBuiltinRoles {
		if old.ID == "designer" {
			edited = old
		}
	}
	edited.Instructions += " Tambahan pemilik."
	if err := lib.putRole(ctx, edited); err != nil {
		t.Fatal(err)
	}
	if err := lib.UpgradeBuiltinRoles(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := lib.Role(ctx, "designer"); !reflect.DeepEqual(got, edited) {
		t.Fatalf("editan Designer tertimpa: %+v", got)
	}
}

func TestUpgradeBuiltinCloner(t *testing.T) {
	var old Role
	for _, o := range oldBuiltinRoles {
		if o.ID == "cloner" {
			old = o
		}
	}
	if old.ID == "" {
		t.Fatal("oldBuiltinRoles tanpa cloner")
	}
	cur, _ := FindRole("cloner")
	lib, _ := newLib(t, nil)
	if err := lib.putRole(ctx, old); err != nil {
		t.Fatal(err)
	}
	if err := lib.UpgradeBuiltinRoles(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := lib.Role(ctx, "cloner"); !reflect.DeepEqual(got, cur) {
		t.Fatalf("cloner tidak diperbarui: %+v", got)
	}
	libP, _ := newLib(t, nil)
	wp := old
	wp.DefaultProfileID = "p1"
	if err := libP.putRole(ctx, wp); err != nil {
		t.Fatal(err)
	}
	if err := libP.UpgradeBuiltinRoles(ctx); err != nil {
		t.Fatal(err)
	}
	want := cur
	want.DefaultProfileID = "p1"
	if got, _ := libP.Role(ctx, "cloner"); !reflect.DeepEqual(got, want) {
		t.Fatalf("profil: %+v", got)
	}
	libE, _ := newLib(t, nil)
	ed := old
	ed.Instructions += " Tambahan."
	if err := libE.putRole(ctx, ed); err != nil {
		t.Fatal(err)
	}
	if err := libE.UpgradeBuiltinRoles(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := libE.Role(ctx, "cloner"); !reflect.DeepEqual(got, ed) {
		t.Fatalf("editan tertimpa: %+v", got)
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
	if len(oldBuiltinTeams) != 11 {
		t.Fatalf("oldBuiltinTeams %d", len(oldBuiltinTeams))
	}
	for _, old := range oldBuiltinTeams {
		cur, ok := findTeam(old.ID)
		if !ok || reflect.DeepEqual(old.Stages, cur.Stages) {
			t.Fatalf("%s: versi lama tidak beda dari sekarang", old.ID)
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
	old := oldBuiltinTeams[0]
	for name, edit := range map[string]func(*Team){
		"nama": func(tm *Team) { tm.Name += " saya" },
		"tipe": func(tm *Team) { tm.ContentType = "carousel" },
		"tahap": func(tm *Team) {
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
			t.Errorf("%s: editan tertimpa: %+v", name, got)
		}
	}
	// A deleted team stays deleted; a team already current is untouched.
	lib, _ := newLib(t, nil)
	if err := lib.UpgradeBuiltinTeams(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Team(ctx, old.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("team terhapus muncul lagi: %v", err)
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
		t.Errorf("team yang sudah terbaru berubah: %+v", got)
	}
}

func TestOldReviewerUpgraded(t *testing.T) {
	ids := map[string]bool{}
	for _, old := range oldBuiltinRoles {
		ids[old.ID] = true
	}
	if !ids["reviewer"] || !ids["director"] {
		t.Fatalf("versi lama Reviewer dan Director harus terdaftar: %v", ids)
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
				t.Errorf("%s tidak diperbarui: %+v", id, got)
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

// A team stored before c09480c (no design outputs; cerita-pendek's compose
// after narration only) is upgraded too.
func TestUpgradeBuiltinTeamsFromFirstRenderTeams(t *testing.T) {
	lib, _ := newLib(t, nil)
	first := Team{ID: "cerita-pendek", Name: "Cerita Pendek", ContentType: "video", Builtin: true, Stages: []Stage{
		{ID: "script", Role: "scriptwriter"},
		{ID: "design", Role: "designer", After: []string{"script"}},
		{ID: "narration", Role: "narrator", After: []string{"design"}},
		{ID: "compose", Role: "composer", After: []string{"narration"}},
	}, Roles: map[string]string{"narrator": "p3"}}
	if err := lib.putTeam(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := lib.UpgradeBuiltinTeams(ctx); err != nil {
		t.Fatal(err)
	}
	cur, _ := findTeam("cerita-pendek")
	got := storedTeam(t, lib, "cerita-pendek")
	if !sameTeam(got, cur) || got.Roles["narrator"] != "p3" {
		t.Fatalf("%+v", got)
	}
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
