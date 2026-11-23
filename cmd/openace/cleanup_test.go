package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openace/internal/store"
)

func mkdir(t *testing.T, p string) string {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

func TestRemoveProductionDirs(t *testing.T) {
	base := t.TempDir()
	root := mkdir(t, filepath.Join(base, "productions"))
	inside := mkdir(t, filepath.Join(root, "p1"))
	outside := mkdir(t, filepath.Join(base, "outside"))
	target := mkdir(t, filepath.Join(base, "target"))
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	// A folder reached through a symlinked parent resolves outside the root.
	viaLink := mkdir(t, filepath.Join(target, "nested"))
	dotdot := filepath.Join(root, "..", "outside")
	var log bytes.Buffer
	got := removeProductionDirs(root, []string{inside, link, outside, root, root + "/", dotdot,
		filepath.Join(link, "nested"), filepath.Join(root, "hilang"), "", "relatif"}, &log)

	if len(got) != 1 || filepath.Base(got[0]) != "p1" {
		t.Fatalf("dihapus %v", got)
	}
	if exists(inside) {
		t.Error("folder produksi masih ada")
	}
	for _, p := range []string{root, outside, target, link, viaLink, filepath.Join(target, "f.txt"), filepath.Join(outside, "f.txt")} {
		if !exists(p) {
			t.Errorf("%s ikut terhapus", p)
		}
	}
	// Every dir but the removed one and the empty one is logged as skipped.
	if n := strings.Count(log.String(), "dilewati"); n != 8 {
		t.Errorf("%d dilewati, mau 8: %q", n, log.String())
	}
}

// When the root itself is reached through a symlink, folders inside it
// still count as inside.
func TestRemoveProductionDirsSymlinkedRoot(t *testing.T) {
	base := t.TempDir()
	real := mkdir(t, filepath.Join(base, "real"))
	root := filepath.Join(base, "productions")
	if err := os.Symlink(real, root); err != nil {
		t.Fatal(err)
	}
	p := mkdir(t, filepath.Join(real, "p1"))
	var log bytes.Buffer
	got := removeProductionDirs(root, []string{filepath.Join(root, "p1")}, &log)
	if len(got) != 1 || exists(p) {
		t.Fatalf("dihapus %v, log %q", got, log.String())
	}
	if !exists(real) || !exists(root) {
		t.Fatal("root terhapus")
	}
}

func TestRemoveProductionDirsMissingRoot(t *testing.T) {
	base := t.TempDir()
	outside := mkdir(t, filepath.Join(base, "x"))
	var log bytes.Buffer
	if got := removeProductionDirs(filepath.Join(base, "productions"), []string{outside}, &log); len(got) != 0 {
		t.Fatalf("dihapus %v", got)
	}
	if !exists(outside) || log.Len() == 0 {
		t.Fatalf("log %q", log.String())
	}
}

func TestCleanupCloneProductions(t *testing.T) {
	base := t.TempDir()
	st, err := store.Open(filepath.Join(base, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	root := mkdir(t, filepath.Join(base, "productions"))
	cloneDir := mkdir(t, filepath.Join(root, "clone"))
	keepDir := mkdir(t, filepath.Join(root, "keep"))
	outside := mkdir(t, filepath.Join(base, "outside"))
	clone, _ := st.CreateProduction(ctx, store.Production{Title: "c", TemplateID: "clone-reproduce", Dir: cloneDir, Status: "failed"})
	stray, _ := st.CreateProduction(ctx, store.Production{Title: "s", TemplateID: "clone-reproduce", Dir: outside, Status: "done"})
	keep, _ := st.CreateProduction(ctx, store.Production{Title: "k", TemplateID: "judul-ke-video", Dir: keepDir, Status: "active"})
	if _, err := st.CreateTasks(ctx, []store.Task{{ProductionID: keep.ID, StageID: "a", RoleID: "researcher", Status: "done"}}); err != nil {
		t.Fatal(err)
	}

	var log bytes.Buffer
	cleanupCloneProductions(ctx, st, root, &log)
	for _, id := range []string{clone.ID, stray.ID} {
		if _, err := st.GetProduction(ctx, id); err == nil {
			t.Errorf("produksi %s masih ada", id)
		}
	}
	if exists(cloneDir) {
		t.Error("folder clone masih ada")
	}
	if !exists(outside) || !exists(keepDir) {
		t.Error("folder lain terhapus")
	}
	if _, err := st.GetProduction(ctx, keep.ID); err != nil {
		t.Errorf("produksi lain terhapus: %v", err)
	}
	if tasks, _ := st.ListTasks(ctx, keep.ID); len(tasks) != 1 {
		t.Errorf("tugas produksi lain: %v", tasks)
	}
	if !strings.Contains(log.String(), "Clone & Reproduce") {
		t.Errorf("log %q", log.String())
	}

	// A second start does nothing and logs nothing.
	log.Reset()
	cleanupCloneProductions(ctx, st, root, &log)
	if log.Len() != 0 {
		t.Errorf("kedua kali: %q", log.String())
	}
	if !exists(keepDir) {
		t.Error("folder lain terhapus")
	}
}

// A store error is logged, not fatal.
func TestCleanupCloneProductionsStoreError(t *testing.T) {
	base := t.TempDir()
	st, err := store.Open(filepath.Join(base, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	var log bytes.Buffer
	cleanupCloneProductions(context.Background(), st, filepath.Join(base, "productions"), &log)
	if log.Len() == 0 {
		t.Fatal("galat store tidak dicatat")
	}
}
