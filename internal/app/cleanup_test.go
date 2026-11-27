package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
		t.Skip("symlinks unavailable:", err)
	}
	// A symlink inside the root that points at another production's folder.
	keep := mkdir(t, filepath.Join(root, "keep"))
	keepSub := mkdir(t, filepath.Join(keep, "sub"))
	inLink := filepath.Join(root, "inlink")
	if err := os.Symlink(keep, inLink); err != nil {
		t.Fatal(err)
	}
	// A folder reached through a symlinked parent resolves outside the root.
	viaLink := mkdir(t, filepath.Join(target, "nested"))
	nested := mkdir(t, filepath.Join(root, "p2", "sub"))
	// Folders a surviving production still uses, as its dir or below it.
	shared := mkdir(t, filepath.Join(root, "shared"))
	parent := mkdir(t, filepath.Join(root, "parent", "child"))
	survivors := []string{shared, parent}
	skipped := []string{
		link, link + "/", link + "/.",
		inLink + "/", inLink + "/.", filepath.Join(inLink, "sub"),
		nested, outside, root, root + "/", root + "/.", filepath.Join(root, "..", "outside"),
		filepath.Join(link, "nested"), filepath.Join(root, "hilang"), "relatif",
		shared, shared + "/", filepath.Join(root, "parent"),
	}
	var log bytes.Buffer
	got := removeProductionDirs(root, append([]string{inside, ""}, skipped...), survivors, &log)

	if len(got) != 1 || filepath.Base(got[0]) != "p1" {
		t.Fatalf("removed %v, log %q", got, log.String())
	}
	if exists(inside) {
		t.Error("the production folder still exists")
	}
	for _, p := range []string{root, outside, target, link, inLink, keep, keepSub, viaLink, nested, shared, parent,
		filepath.Join(keep, "f.txt"), filepath.Join(target, "f.txt"), filepath.Join(outside, "f.txt")} {
		if !exists(p) {
			t.Errorf("%s ikut terhapus", p)
		}
	}
	// Every dir but the removed one and the empty one is logged as skipped.
	if n := strings.Count(log.String(), "skipped"); n != len(skipped) {
		t.Errorf("%d skipped, want %d: %q", n, len(skipped), log.String())
	}
}

// When the root itself is reached through a symlink, folders inside it
// still count as inside.
func TestRemoveProductionDirsSymlinkedRoot(t *testing.T) {
	base := t.TempDir()
	real := mkdir(t, filepath.Join(base, "real"))
	root := filepath.Join(base, "productions")
	if err := os.Symlink(real, root); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	p := mkdir(t, filepath.Join(real, "p1"))
	var log bytes.Buffer
	got := removeProductionDirs(root, []string{filepath.Join(root, "p1")}, nil, &log)
	if len(got) != 1 || exists(p) {
		t.Fatalf("removed %v, log %q", got, log.String())
	}
	if !exists(real) || !exists(root) {
		t.Fatal("root terhapus")
	}
}

func TestRemoveProductionDirsMissingRoot(t *testing.T) {
	base := t.TempDir()
	outside := mkdir(t, filepath.Join(base, "x"))
	var log bytes.Buffer
	if got := removeProductionDirs(filepath.Join(base, "productions"), []string{outside}, nil, &log); len(got) != 0 {
		t.Fatalf("removed %v", got)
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
			t.Errorf("production %s still exists", id)
		}
	}
	if exists(cloneDir) {
		t.Error("the clone folder still exists")
	}
	if !exists(outside) || !exists(keepDir) {
		t.Error("folder lain terhapus")
	}
	if _, err := st.GetProduction(ctx, keep.ID); err != nil {
		t.Errorf("another production was removed: %v", err)
	}
	if tasks, _ := st.ListTasks(ctx, keep.ID); len(tasks) != 1 {
		t.Errorf("tasks of another production: %v", tasks)
	}
	if !strings.Contains(log.String(), "Clone & Reproduce") {
		t.Errorf("log %q", log.String())
	}

	if v, _ := st.GetSetting(ctx, cleanupKey); v == "" {
		t.Fatal("the cleanup key is not set")
	}

	// The cleanup ran once: a later clone-reproduce production (a custom
	// team may reuse the id) survives the next start.
	laterDir := mkdir(t, filepath.Join(root, "later"))
	later, _ := st.CreateProduction(ctx, store.Production{Title: "l", TemplateID: "clone-reproduce", Dir: laterDir, Status: "active"})
	log.Reset()
	cleanupCloneProductions(ctx, st, root, &log)
	if log.Len() != 0 {
		t.Errorf("kedua kali: %q", log.String())
	}
	if _, err := st.GetProduction(ctx, later.ID); err != nil {
		t.Errorf("a new production was removed: %v", err)
	}
	if !exists(laterDir) || !exists(keepDir) {
		t.Error("folder lain terhapus")
	}
}

func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// failingDelete is a store whose delete fails.
type failingDelete struct{ *store.Store }

func (failingDelete) DeleteProductionsByTemplate(context.Context, string) ([]string, error) {
	return nil, errors.New("disk penuh")
}

// A failed delete leaves the key unset, so the next start tries again.
func TestCleanupCloneProductionsRetriesAfterFailure(t *testing.T) {
	st := openStore(t)
	ctx := context.Background()
	root := mkdir(t, filepath.Join(t.TempDir(), "productions"))
	dir := mkdir(t, filepath.Join(root, "clone"))
	p, _ := st.CreateProduction(ctx, store.Production{Title: "c", TemplateID: "clone-reproduce", Dir: dir, Status: "failed"})
	var log bytes.Buffer
	cleanupCloneProductions(ctx, failingDelete{st}, root, &log)
	if !strings.Contains(log.String(), "disk penuh") {
		t.Errorf("log %q", log.String())
	}
	if v, _ := st.GetSetting(ctx, cleanupKey); v != "" {
		t.Fatalf("the key is set after a failure: %q", v)
	}
	if _, err := st.GetProduction(ctx, p.ID); err != nil || !exists(dir) {
		t.Fatalf("production or folder is gone: %v", err)
	}
	cleanupCloneProductions(ctx, st, root, &log)
	if _, err := st.GetProduction(ctx, p.ID); err == nil || exists(dir) {
		t.Fatal("the retry did not remove anything")
	}
	if v, _ := st.GetSetting(ctx, cleanupKey); v == "" {
		t.Fatal("the key is not set after success")
	}
}

// A custom team with id clone-reproduce blocks the cleanup; a built-in one
// (still stored before RetireBuiltins runs) does not.
func TestCleanupCloneProductionsCustomTeamBlocks(t *testing.T) {
	st := openStore(t)
	ctx := context.Background()
	root := mkdir(t, filepath.Join(t.TempDir(), "productions"))
	dir := mkdir(t, filepath.Join(root, "clone"))
	p, _ := st.CreateProduction(ctx, store.Production{Title: "c", TemplateID: "clone-reproduce", Dir: dir, Status: "done"})
	if err := st.PutTeam(ctx, store.Doc{ID: "clone-reproduce", Data: json.RawMessage(`{"id":"clone-reproduce","name":"Punyaku","builtin":false}`)}); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	cleanupCloneProductions(ctx, st, root, &log)
	if !strings.Contains(log.String(), "you have a team") {
		t.Errorf("log %q", log.String())
	}
	if _, err := st.GetProduction(ctx, p.ID); err != nil || !exists(dir) {
		t.Fatalf("a custom-team production was removed: %v", err)
	}
	if v, _ := st.GetSetting(ctx, cleanupKey); v != "" {
		t.Fatalf("the key is set: %q", v)
	}

	if err := st.PutTeam(ctx, store.Doc{ID: "clone-reproduce", Data: json.RawMessage(`{"id":"clone-reproduce","name":"Clone & Reproduce","builtin":true}`)}); err != nil {
		t.Fatal(err)
	}
	cleanupCloneProductions(ctx, st, root, &log)
	if _, err := st.GetProduction(ctx, p.ID); err == nil || exists(dir) {
		t.Fatal("a built-in team must not block")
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
		t.Fatal("the store error was not logged")
	}
}
