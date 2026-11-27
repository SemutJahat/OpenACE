package server

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openace/internal/store"
)

// driveClock is a fake driveNow for the test's duration. Install it before
// the env, so the clock is restored only after Close stopped the worker.
type driveClock struct {
	mu  sync.Mutex
	now time.Time
}

func setDriveClock(t *testing.T, at time.Time) *driveClock {
	t.Helper()
	c := &driveClock{now: at}
	old := driveNow
	driveNow = c.Now
	t.Cleanup(func() { driveNow = old })
	return c
}

func (c *driveClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *driveClock) Set(at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = at
}

// setDriveSweepEvery sets the worker's period; call before the env.
func setDriveSweepEvery(t *testing.T, d time.Duration) {
	t.Helper()
	old := driveSweepEvery
	driveSweepEvery = d
	t.Cleanup(func() { driveSweepEvery = old })
}

// setDriveSwept installs the after-each-worker-sweep hook; call before the
// env.
func setDriveSwept(t *testing.T, fn func()) {
	t.Helper()
	driveSwept = fn
	t.Cleanup(func() { driveSwept = nil })
}

// sweepEnv is driveArchiveEnv once the worker's first sweep (made with
// automatic uploads off) is over; with the default period no other worker
// sweep comes during the test, so the test's own sweeps are the only ones.
func sweepEnv(t *testing.T) (*testEnv, *fakeDrive, string) {
	t.Helper()
	swept := make(chan struct{}, 1)
	setDriveSwept(t, func() {
		select {
		case swept <- struct{}{}:
		default:
		}
	})
	e, f, folder := driveArchiveEnv(t)
	select {
	case <-swept:
	case <-time.After(5 * time.Second):
		t.Fatal("the worker never swept")
	}
	return e, f, folder
}

func (e *testEnv) setDriveAuto(t *testing.T, on bool) {
	t.Helper()
	if code, b := e.do(t, "PUT", "/api/gdrive/auto", map[string]bool{"enabled": on}); code != 200 {
		t.Fatalf("auto %v: %d %s", on, code, b)
	}
}

func driveStateOf(t *testing.T, dir string) (driveState, bool) {
	t.Helper()
	st, ok, err := readDriveState(dir)
	if err != nil {
		t.Fatal(err)
	}
	return st, ok
}

func assertNoArchive(t *testing.T, dir string) {
	t.Helper()
	if _, ok := driveStateOf(t, dir); ok {
		t.Fatal("drive.json written")
	}
	assertAllKept(t, dir)
}

func assertMediaGone(t *testing.T, dir string) {
	t.Helper()
	for _, rel := range driveMedia {
		if exists(dir, rel) {
			t.Fatalf("%s kept", rel)
		}
	}
}

// The productions done when the toggle went on are never archived by the
// worker; one finishing afterwards is, by the worker's own loop.
func TestSweepSkipsOldProductions(t *testing.T) {
	setDriveSweepEvery(t, 20*time.Millisecond)
	e, _, _ := driveArchiveEnv(t)
	_, old1 := driveProduction(t, e, "done")
	_, old2 := driveProduction(t, e, "done")
	p3, dir3 := driveProduction(t, e, "active")
	e.setDriveAuto(t, true)
	time.Sleep(60 * time.Millisecond) // a few sweeps: p3 is not done yet
	assertNoArchive(t, dir3)
	if err := e.st.SetProductionStatus(context.Background(), p3.ID, "done"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if st, ok := driveStateOf(t, dir3); ok && st.State == "done" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("p3 never archived")
		}
		time.Sleep(20 * time.Millisecond)
	}
	assertMediaGone(t, dir3)
	time.Sleep(100 * time.Millisecond) // more sweeps
	assertNoArchive(t, old1)
	assertNoArchive(t, old2)
}

func TestSweepOffDoesNothing(t *testing.T) {
	e, f, folder := sweepEnv(t)
	ctx := context.Background()
	e.setDriveAuto(t, true)
	_, dir := driveProduction(t, e, "done") // done after the toggle: eligible
	quiet := func(what string) {
		t.Helper()
		before := f.requestCount()
		e.srv.sweepDrive(ctx)
		if n := f.requestCount() - before; n != 0 {
			t.Fatalf("%s: %d Drive requests", what, n)
		}
		assertNoArchive(t, dir)
	}

	_ = e.st.PutSetting(ctx, "gdrive.auto", "")
	quiet("auto off")
	_ = e.st.PutSetting(ctx, "gdrive.auto", "1")

	_ = e.st.PutSetting(ctx, "gdrive.folderId", "")
	quiet("no folder")
	_ = e.st.PutSetting(ctx, "gdrive.folderId", folder)

	if code, b := e.do(t, "POST", "/api/gdrive/disconnect", nil); code != 204 {
		t.Fatalf("disconnect %d %s", code, b)
	}
	quiet("not connected")

	// Everything else was in place: connected again, it is archived.
	e.seedDriveToken(t)
	e.srv.sweepDrive(ctx)
	if st, _ := driveStateOf(t, dir); st.State != "done" {
		t.Fatalf("after reconnect: %+v", st)
	}
	assertMediaGone(t, dir)
}

func TestSweepBackoff(t *testing.T) {
	t0 := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	clock := setDriveClock(t, t0)
	e, f, _ := sweepEnv(t)
	ctx := context.Background()
	e.setDriveAuto(t, true)
	_, dir := driveProduction(t, e, "done")
	f.mu.Lock()
	f.quota = true
	f.mu.Unlock()

	expect := func(what string, attempts int, next time.Time) {
		t.Helper()
		st, _ := driveStateOf(t, dir)
		if st.State != "failed" || st.Attempts != attempts || !st.NextTry.Equal(next) {
			t.Fatalf("%s: state %q attempts %d nextTry %v, want failed %d %v", what, st.State, st.Attempts, st.NextTry, attempts, next)
		}
		assertAllKept(t, dir)
	}

	e.srv.sweepDrive(ctx)
	expect("first failure", 1, t0.Add(30*time.Minute))

	clock.Set(t0.Add(10 * time.Minute))
	before := f.requestCount()
	e.srv.sweepDrive(ctx)
	if n := f.requestCount() - before; n != 0 {
		t.Fatalf("waiting: %d Drive requests", n)
	}
	expect("waiting", 1, t0.Add(30*time.Minute))

	t1 := t0.Add(31 * time.Minute)
	clock.Set(t1)
	e.srv.sweepDrive(ctx)
	expect("second failure", 2, t1.Add(2*time.Hour))

	t2 := t1.Add(2*time.Hour + time.Minute)
	clock.Set(t2)
	e.srv.sweepDrive(ctx)
	expect("third failure", 3, t2.Add(12*time.Hour))

	t3 := t2.Add(12*time.Hour + time.Minute)
	clock.Set(t3)
	e.srv.sweepDrive(ctx)
	expect("fourth failure", 4, t3.Add(12*time.Hour)) // the last delay repeats

	f.mu.Lock()
	f.quota = false
	f.mu.Unlock()
	clock.Set(t3.Add(13 * time.Hour))
	e.srv.sweepDrive(ctx)
	st, _ := driveStateOf(t, dir)
	if st.State != "done" || st.Attempts != 0 || !st.NextTry.IsZero() {
		t.Fatalf("after recovery %+v", st)
	}
	assertMediaGone(t, dir)
}

// A drive.json left "uploading" by a killed server is resumed at once,
// whatever its nextTry, without sending again what Drive already holds.
func TestSweepResumesInterrupted(t *testing.T) {
	t0 := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	setDriveClock(t, t0)
	e, f, folder := sweepEnv(t)
	e.setDriveAuto(t, true)
	p, dir := driveProduction(t, e, "done")

	f.mu.Lock()
	pf := f.addLocked("2026-11-27 Drive Test - One", []string{folder}, true, nil)
	vid := f.addLocked("video.mp4", []string{pf.ID}, false, []byte(driveVideo))
	started := f.started
	f.mu.Unlock()
	sum := md5.Sum([]byte(driveVideo))
	st := driveState{State: "uploading", FolderID: pf.ID, Attempts: 1, NextTry: t0.Add(12 * time.Hour), StartedAt: t0.Add(-time.Hour)}
	for _, rel := range driveMedia {
		if rel != "renders/contact.png" {
			st.Files = append(st.Files, driveFileJSON{Rel: rel, Size: int64(len(driveVideo)), MD5: hex.EncodeToString(sum[:]), DriveID: vid.ID, DrivePath: "video.mp4"})
		}
	}
	if err := writeDriveState(dir, st); err != nil {
		t.Fatal(err)
	}

	e.srv.sweepDrive(context.Background())
	got, _ := driveStateOf(t, dir)
	if got.State != "done" || got.FolderID != pf.ID {
		t.Fatalf("drive.json %+v", got)
	}
	f.mu.Lock()
	sent := f.started - started
	f.mu.Unlock()
	// contact.png, title.txt, files.json and caption.txt; not the video.
	if sent != 4 {
		t.Fatalf("%d upload sessions, want 4", sent)
	}
	if v := f.find("video.mp4", "*"); len(v) != 1 || v[0].ID != vid.ID {
		t.Fatalf("videos on Drive %+v", v)
	}
	assertMediaGone(t, dir)
	if s := e.archiveStatus(t, p.ID); !s.Archived {
		t.Fatalf("status %+v", s)
	}
}

// A production with a YouTube upload queued is skipped (no run, no event,
// no Drive call). A run refused at step 1 anyway is no failure: a failed
// drive.json keeps its attempts and nextTry.
func TestSweepRefusalIsNoFailure(t *testing.T) {
	t0 := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	setDriveClock(t, t0)
	e, f, _ := sweepEnv(t)
	ctx := context.Background()
	e.setDriveAuto(t, true)
	p, dir := driveProduction(t, e, "done")
	// An earlier failure whose wait is over.
	failed := driveState{State: "failed", Error: "Google Drive storage is full", Attempts: 2,
		FinishedAt: t0.Add(-3 * time.Hour), NextTry: t0.Add(-time.Hour)}
	if err := writeDriveState(dir, failed); err != nil {
		t.Fatal(err)
	}
	raw := func() string {
		b, err := os.ReadFile(filepath.Join(dir, "drive.json"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	want := raw()
	u, err := e.st.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: p.ID, Privacy: "private"})
	if err != nil {
		t.Fatal(err)
	}

	ch, cancel := e.srv.events.subscribe()
	defer cancel()
	before := f.requestCount()
	e.srv.sweepDrive(ctx)
	if n := f.requestCount() - before; n != 0 {
		t.Fatalf("%d Drive requests", n)
	}
	for drained := false; !drained; {
		select {
		case b := <-ch:
			if strings.Contains(string(b), `"gdriveArchive"`) {
				t.Fatalf("event %s", b)
			}
		default:
			drained = true
		}
	}
	if raw() != want {
		t.Fatalf("drive.json changed: %s", raw())
	}

	// The refusal itself, reached past the eligibility check.
	a, ok, err := e.srv.driveAutoReady(ctx)
	if !ok || err != nil {
		t.Fatalf("ready %v %v", ok, err)
	}
	e.srv.sweepArchive(ctx, p.ID, a)
	if raw() != want {
		t.Fatalf("drive.json changed by a refusal: %s", raw())
	}
	assertAllKept(t, dir)

	if _, err := e.st.UpdateYouTubeUpload(ctx, u.ID, func(x *store.YouTubeUpload) { x.Status = "done" }); err != nil {
		t.Fatal(err)
	}
	e.srv.sweepDrive(ctx)
	if st, _ := driveStateOf(t, dir); st.State != "done" || st.Attempts != 0 || !st.NextTry.IsZero() {
		t.Fatalf("drive.json %+v", st)
	}
}

// A trashed folder fails one run, then pauses automatic uploads (no Drive
// call) until another folder is set; the failed production then runs at
// once.
func TestSweepFolderGonePauses(t *testing.T) {
	t0 := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	setDriveClock(t, t0)
	e, f, folder := sweepEnv(t)
	ctx := context.Background()
	e.setDriveAuto(t, true)
	_, d1 := driveProduction(t, e, "done")
	_, d2 := driveProduction(t, e, "done")
	f.trash(folder)
	e.srv.sweepDrive(ctx)
	var failed []driveState
	for _, dir := range []string{d1, d2} {
		if st, ok := driveStateOf(t, dir); ok {
			failed = append(failed, st)
		}
		assertAllKept(t, dir)
	}
	if len(failed) != 1 || failed[0].State != "failed" || failed[0].Error != errGDFolderGone || !failed[0].NextTry.IsZero() {
		t.Fatalf("after the first sweep %+v", failed)
	}
	before := f.requestCount()
	e.srv.sweepDrive(ctx)
	e.srv.sweepDrive(ctx)
	if n := f.requestCount() - before; n != 0 {
		t.Fatalf("paused: %d Drive requests", n)
	}

	e.setDriveFolder(t) // same clock: no wait
	e.srv.sweepDrive(ctx)
	for _, dir := range []string{d1, d2} {
		if st, _ := driveStateOf(t, dir); st.State != "done" {
			t.Fatalf("%s after a new folder: %+v", dir, st)
		}
		assertMediaGone(t, dir)
	}
}

// An unreadable or missing gdrive.autoSkip while the toggle is on stops the
// sweep instead of reading as "skip nothing".
func TestSweepCorruptSkipList(t *testing.T) {
	e, f, _ := sweepEnv(t)
	ctx := context.Background()
	e.setDriveAuto(t, true)
	_, dir := driveProduction(t, e, "done")
	for _, v := range []string{"{bad", "", "null", `{"a":1}`} {
		_ = e.st.PutSetting(ctx, "gdrive.autoSkip", v)
		before := f.requestCount()
		e.srv.sweepDrive(ctx)
		if n := f.requestCount() - before; n != 0 {
			t.Fatalf("%q: %d Drive requests", v, n)
		}
		assertNoArchive(t, dir)
	}
	_ = e.st.PutSetting(ctx, "gdrive.autoSkip", "[]")
	e.srv.sweepDrive(ctx)
	if st, _ := driveStateOf(t, dir); st.State != "done" {
		t.Fatalf("with an empty list %+v", st)
	}
}

// A production set back to active after the sweep listed it is not run.
func TestSweepStaleListing(t *testing.T) {
	e, f, _ := sweepEnv(t)
	ctx := context.Background()
	e.setDriveAuto(t, true)
	p1, d1 := driveProduction(t, e, "done")
	p2, d2 := driveProduction(t, e, "done")
	f.mu.Lock()
	f.block = make(chan struct{})
	f.mu.Unlock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.srv.sweepDrive(ctx)
	}()
	select {
	case <-f.putStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("upload never started")
	}
	// The other production goes back to active while the first one runs.
	other, otherDir, runDir := p2, d2, d1
	if st, ok := driveStateOf(t, d2); ok && st.State == "uploading" {
		other, otherDir, runDir = p1, d1, d2
	}
	if err := e.st.SetProductionStatus(ctx, other.ID, "active"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	close(f.block)
	f.mu.Unlock()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("sweep stuck")
	}
	if st, _ := driveStateOf(t, runDir); st.State != "done" {
		t.Fatalf("running one %+v", st)
	}
	assertNoArchive(t, otherDir)
}

// A failed manual run waits its delay before the worker tries again.
func TestSweepManualFailureWaits(t *testing.T) {
	t0 := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	clock := setDriveClock(t, t0)
	e, f, _ := sweepEnv(t)
	ctx := context.Background()
	e.setDriveAuto(t, true)
	p, dir := driveProduction(t, e, "done")
	f.mu.Lock()
	f.quota = true
	f.mu.Unlock()
	e.startArchive(t, p.ID)
	if s := e.waitArchive(t, p.ID); s.State != "failed" {
		t.Fatalf("manual %+v", s)
	}
	if st, _ := driveStateOf(t, dir); st.Attempts != 1 || !st.NextTry.IsZero() {
		t.Fatalf("after the manual run %+v", st)
	}
	clock.Set(t0.Add(10 * time.Minute))
	before := f.requestCount()
	e.srv.sweepDrive(ctx)
	if n := f.requestCount() - before; n != 0 {
		t.Fatalf("waiting: %d Drive requests", n)
	}
	t1 := t0.Add(31 * time.Minute)
	clock.Set(t1)
	e.srv.sweepDrive(ctx)
	if st, _ := driveStateOf(t, dir); st.State != "failed" || st.Attempts != 2 || !st.NextTry.Equal(t1.Add(2*time.Hour)) {
		t.Fatalf("after the worker's try %+v", st)
	}
}

// A revoked token is no reason to back off: the worker idles until
// reconnected, then runs the production at once.
func TestSweepRevokedNoBackoff(t *testing.T) {
	t0 := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	setDriveClock(t, t0)
	e, f, _ := sweepEnv(t)
	ctx := context.Background()
	e.setDriveAuto(t, true)
	_, dir := driveProduction(t, e, "done")
	f.mu.Lock()
	f.revoked = true
	f.mu.Unlock()
	e.srv.sweepDrive(ctx)
	st, _ := driveStateOf(t, dir)
	if st.State != "failed" || st.Error != errGDRevoked || !st.NextTry.IsZero() {
		t.Fatalf("drive.json %+v", st)
	}
	if s, _ := e.driveStatus(t); s.Connected {
		t.Fatal("still connected")
	}
	before := f.requestCount()
	e.srv.sweepDrive(ctx)
	if n := f.requestCount() - before; n != 0 {
		t.Fatalf("disconnected: %d Drive requests", n)
	}
	f.mu.Lock()
	f.revoked = false
	f.mu.Unlock()
	e.seedDriveToken(t)
	e.srv.sweepDrive(ctx) // same clock: no wait
	if st, _ := driveStateOf(t, dir); st.State != "done" {
		t.Fatalf("after reconnect %+v", st)
	}
	assertMediaGone(t, dir)
}

// One sweep archives every eligible production, one after the other.
func TestSweepRunsAll(t *testing.T) {
	e, _, _ := sweepEnv(t)
	e.setDriveAuto(t, true)
	var dirs []string
	for range 3 {
		_, dir := driveProduction(t, e, "done")
		dirs = append(dirs, dir)
	}
	e.srv.sweepDrive(context.Background())
	for _, dir := range dirs {
		if st, _ := driveStateOf(t, dir); st.State != "done" {
			t.Fatalf("%s: %+v", dir, st)
		}
		assertMediaGone(t, dir)
	}
}

func TestWorkerStopsOnClose(t *testing.T) {
	setDriveSweepEvery(t, 5*time.Millisecond)
	var sweeps atomic.Int32
	setDriveSwept(t, func() { sweeps.Add(1) })
	e, _, _ := driveArchiveEnv(t)
	deadline := time.Now().Add(5 * time.Second)
	for sweeps.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatal("the worker is not sweeping")
		}
		time.Sleep(5 * time.Millisecond)
	}
	start := time.Now()
	e.srv.Close()
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("Close took %v", d)
	}
	n := sweeps.Load()
	time.Sleep(50 * time.Millisecond)
	if sweeps.Load() != n {
		t.Fatal("the worker swept after Close")
	}
}

func TestWorkerOffWithoutDrive(t *testing.T) {
	setDriveSweepEvery(t, 5*time.Millisecond)
	var sweeps atomic.Int32
	setDriveSwept(t, func() { sweeps.Add(1) })
	driveEnv(t, nil)
	time.Sleep(50 * time.Millisecond)
	if n := sweeps.Load(); n != 0 {
		t.Fatalf("%d sweeps without Drive", n)
	}
}

// Close during an automatic run waits for it to record its end, and that
// end is no failure to wait out: the next start resumes at once.
func TestWorkerCloseMidRun(t *testing.T) {
	setDriveSweepEvery(t, 10*time.Millisecond)
	e, f, _ := driveArchiveEnv(t)
	f.mu.Lock()
	f.block = make(chan struct{})
	f.mu.Unlock()
	e.setDriveAuto(t, true)
	_, dir := driveProduction(t, e, "done")
	select {
	case <-f.putStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("upload never started")
	}
	e.srv.Close()
	st, _ := driveStateOf(t, dir)
	if st.State != "failed" || st.Error != "Server stopped while uploading" || !st.NextTry.IsZero() {
		t.Fatalf("drive.json %+v", st)
	}
	assertAllKept(t, dir)
}
