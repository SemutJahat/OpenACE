package catalog

import (
	"context"
	"errors"
	"path/filepath"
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
