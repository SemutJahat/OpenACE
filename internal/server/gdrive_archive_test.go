package server

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openace/internal/gdrive"
	"openace/internal/store"
)

var (
	driveVideo = strings.Repeat("video-bytes-", 50)
	drivePNG   = strings.Repeat("png-", 30)
)

var driveMedia = []string{
	"renders/video.mp4", "renders/contact.png",
	"export/youtube-shorts/video.mp4", "export/instagram/video.mp4", "export/facebook/video.mp4", "export/tiktok/video.mp4",
}

var driveText = []string{"export/youtube-shorts/title.txt", "export/youtube-shorts/files.json", "export/instagram/caption.txt"}

// driveProduction stores a production with the given status whose folder
// holds a render, a contact sheet, four identical packaged videos and a few
// text files.
func driveProduction(t *testing.T, e *testEnv, status string) (store.Production, string) {
	t.Helper()
	files := map[string]string{
		"renders/video.mp4":                driveVideo,
		"renders/contact.png":              drivePNG,
		"export/youtube-shorts/title.txt":  "Title",
		"export/youtube-shorts/files.json": testManifest,
		"export/instagram/caption.txt":     "caption #a",
	}
	for _, p := range []string{"youtube-shorts", "instagram", "facebook", "tiktok"} {
		files["export/"+p+"/video.mp4"] = driveVideo
	}
	id, dir := exportProduction(t, e, "Drive Test / One", files)
	ctx := context.Background()
	if status != "done" {
		if err := e.st.SetProductionStatus(ctx, id, status); err != nil {
			t.Fatal(err)
		}
	}
	p, err := e.st.GetProduction(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return p, dir
}

// driveArchiveEnv is a connected Drive with the "OpenACE" folder chosen.
func driveArchiveEnv(t *testing.T) (*testEnv, *fakeDrive, string) {
	t.Helper()
	f := newFakeDrive(t)
	e := driveEnv(t, f)
	e.seedDriveToken(t)
	return e, f, e.setDriveFolder(t)
}

type driveArchiveResp struct {
	ProductionID string     `json:"productionId"`
	State        string     `json:"state"`
	FolderURL    string     `json:"folderUrl"`
	Error        string     `json:"error"`
	BytesFreed   int64      `json:"bytesFreed"`
	BytesSent    int64      `json:"bytesSent"`
	BytesTotal   int64      `json:"bytesTotal"`
	Active       bool       `json:"active"`
	Archived     bool       `json:"archived"`
	FinishedAt   *time.Time `json:"finishedAt"`
}

func (e *testEnv) archiveStatus(t *testing.T, id string) driveArchiveResp {
	t.Helper()
	code, b := e.do(t, "GET", "/api/productions/"+id+"/gdrive", nil)
	if code != 200 {
		t.Fatalf("archive status %d %s", code, b)
	}
	var out driveArchiveResp
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// startArchive POSTs the manual archive and expects a 202.
func (e *testEnv) startArchive(t *testing.T, id string) driveArchiveResp {
	t.Helper()
	code, b := e.do(t, "POST", "/api/productions/"+id+"/gdrive", nil)
	if code != 202 {
		t.Fatalf("start archive %d %s", code, b)
	}
	var out driveArchiveResp
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// waitArchive waits for the run of id to end and returns its status.
func (e *testEnv) waitArchive(t *testing.T, id string) driveArchiveResp {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		s := e.archiveStatus(t, id)
		if !s.Active && (s.State == "done" || s.State == "failed") {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("archive stuck: %+v", s)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

type driveJSONFile struct {
	State      string `json:"state"`
	FolderID   string `json:"folderId"`
	FolderURL  string `json:"folderUrl"`
	Error      string `json:"error"`
	Attempts   int    `json:"attempts"`
	BytesFreed int64  `json:"bytesFreed"`
	Files      []struct {
		Rel     string `json:"rel"`
		Size    int64  `json:"size"`
		MD5     string `json:"md5"`
		DriveID string `json:"driveId"`
	} `json:"files"`
	Subfolders map[string]string `json:"subfolders"`
}

func readDriveJSON(t *testing.T, dir string) driveJSONFile {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "drive.json"))
	if err != nil {
		t.Fatal(err)
	}
	var out driveJSONFile
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	return out
}

func exists(dir, rel string) bool {
	_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel)))
	return err == nil
}

func assertAllKept(t *testing.T, dir string) {
	t.Helper()
	for _, rel := range append(slices.Clone(driveMedia), driveText...) {
		if !exists(dir, rel) {
			t.Fatalf("%s was deleted", rel)
		}
	}
}

// setDriveBeforeDelete installs the test hook for the test's duration.
func setDriveBeforeDelete(t *testing.T, fn func()) {
	driveBeforeDelete = fn
	t.Cleanup(func() { driveBeforeDelete = nil })
}

func TestArchiveFlow(t *testing.T) {
	e, f, folder := driveArchiveEnv(t)
	logs := captureLog(t)
	p, dir := driveProduction(t, e, "done")
	if s := e.archiveStatus(t, p.ID); s.State != "" || s.Archived || s.Active {
		t.Fatalf("before %+v", s)
	}
	ch, cancel := e.srv.events.subscribe()
	defer cancel()

	if s := e.startArchive(t, p.ID); s.ProductionID != p.ID || !s.Active {
		t.Fatalf("start %+v", s)
	}
	if !waitEvent(ch, "gdriveArchive", func(d json.RawMessage) bool {
		var ev driveArchiveResp
		return json.Unmarshal(d, &ev) == nil && ev.ProductionID == p.ID && ev.Archived
	}) {
		t.Fatalf("no archived event; status %+v", e.archiveStatus(t, p.ID))
	}
	s := e.waitArchive(t, p.ID)
	wantFreed := int64(5*len(driveVideo) + len(drivePNG))
	if s.State != "done" || !s.Archived || s.Error != "" || s.BytesFreed != wantFreed || s.FinishedAt == nil || s.FolderURL == "" {
		t.Fatalf("final %+v", s)
	}

	// Drive: one production folder in the chosen folder.
	prods := f.folders(folder)
	if len(prods) != 1 || prods[0].Name != gdrive.FolderName(p.CreatedAt, p.Title, p.ID) {
		t.Fatalf("production folders %+v", prods)
	}
	pf := prods[0].ID
	if s.FolderURL != "https://drive.example/"+pf {
		t.Fatalf("folder url %q", s.FolderURL)
	}
	if v := f.find("video.mp4", "*"); len(v) != 1 || v[0].Parent != pf || string(v[0].Data) != driveVideo {
		t.Fatalf("video.mp4 on drive %+v", v)
	}
	sub := map[string]string{}
	for _, fo := range f.folders(pf) {
		sub[fo.Name] = fo.ID
	}
	for _, want := range [][2]string{{"renders", "contact.png"}, {"youtube-shorts", "title.txt"}, {"youtube-shorts", "files.json"}, {"instagram", "caption.txt"}} {
		got := f.find(want[1], sub[want[0]])
		if sub[want[0]] == "" || len(got) != 1 {
			t.Fatalf("%s/%s on drive: %+v (folders %v)", want[0], want[1], got, sub)
		}
	}
	if len(sub) != 3 {
		t.Fatalf("subfolders %v", sub)
	}

	// Local: the media is gone, the text stays.
	for _, rel := range driveMedia {
		if exists(dir, rel) {
			t.Fatalf("%s kept", rel)
		}
	}
	for _, rel := range driveText {
		if !exists(dir, rel) {
			t.Fatalf("%s deleted", rel)
		}
	}
	dj := readDriveJSON(t, dir)
	if dj.State != "done" || dj.BytesFreed != wantFreed || dj.FolderID != pf || dj.Attempts != 0 || len(dj.Subfolders) != 3 {
		t.Fatalf("drive.json %+v", dj)
	}
	for _, fe := range dj.Files {
		if fe.DriveID == "" || fe.MD5 == "" {
			t.Fatalf("drive.json file %+v", fe)
		}
	}
	if l := logs.String(); strings.Contains(l, testRefresh) || strings.Contains(l, testAccess) || strings.Contains(l, testClientSecret) {
		t.Fatalf("log leaks: %s", l)
	}
}

func TestArchiveMD5MismatchKeepsAll(t *testing.T) {
	e, f, _ := driveArchiveEnv(t)
	f.mu.Lock()
	f.badMD5["contact.png"] = true
	f.mu.Unlock()
	p, dir := driveProduction(t, e, "done")
	e.startArchive(t, p.ID)
	s := e.waitArchive(t, p.ID)
	if s.State != "failed" || s.Archived || !strings.Contains(s.Error, "renders/contact.png") || s.BytesFreed != 0 {
		t.Fatalf("final %+v", s)
	}
	assertAllKept(t, dir)
	if dj := readDriveJSON(t, dir); dj.State != "failed" || dj.Attempts != 1 {
		t.Fatalf("drive.json %+v", dj)
	}
}

func TestArchiveFileChangedBeforeDelete(t *testing.T) {
	e, _, _ := driveArchiveEnv(t)
	p, dir := driveProduction(t, e, "done")
	setDriveBeforeDelete(t, func() {
		if err := os.WriteFile(filepath.Join(dir, "renders", "video.mp4"), []byte("re-rendered"), 0o644); err != nil {
			t.Error(err)
		}
	})
	e.startArchive(t, p.ID)
	s := e.waitArchive(t, p.ID)
	if s.State != "failed" || s.Error != "A file changed after upload and was kept: renders/video.mp4" {
		t.Fatalf("final %+v", s)
	}
	if !exists(dir, "renders/video.mp4") {
		t.Fatal("changed file deleted")
	}
	for _, rel := range driveMedia[1:] {
		if exists(dir, rel) {
			t.Fatalf("%s kept", rel)
		}
	}
	if want := int64(4*len(driveVideo) + len(drivePNG)); s.BytesFreed != want {
		t.Fatalf("freed %d, want %d", s.BytesFreed, want)
	}
}

func TestArchiveRefusals(t *testing.T) {
	f := newFakeDrive(t)
	e := driveEnv(t, f)
	e.seedDriveToken(t)
	ctx := context.Background()

	done, _ := driveProduction(t, e, "done")
	if code, b := e.do(t, "POST", "/api/productions/"+done.ID+"/gdrive", nil); code != 409 || !strings.Contains(string(b), "Create a Drive folder on the Google Drive page") {
		t.Fatalf("no folder: %d %s", code, b)
	}
	e.setDriveFolder(t)

	active, _ := driveProduction(t, e, "active")
	if code, b := e.do(t, "POST", "/api/productions/"+active.ID+"/gdrive", nil); code != 409 || !strings.Contains(string(b), "The production is not finished") {
		t.Fatalf("active: %d %s", code, b)
	}
	if code, _ := e.do(t, "POST", "/api/productions/nope/gdrive", nil); code != 404 {
		t.Fatalf("unknown production %d", code)
	}

	yt, _ := driveProduction(t, e, "done")
	if _, err := e.st.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: yt.ID, Privacy: "private"}); err != nil {
		t.Fatal(err)
	}
	if code, b := e.do(t, "POST", "/api/productions/"+yt.ID+"/gdrive", nil); code != 409 || !strings.Contains(string(b), "A YouTube upload of this production is running") {
		t.Fatalf("youtube: %d %s", code, b)
	}

	// A second POST while a run is active.
	f.mu.Lock()
	f.block = make(chan struct{})
	block := f.block
	f.mu.Unlock()
	e.startArchive(t, done.ID)
	select {
	case <-f.putStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("upload never started")
	}
	if s := e.archiveStatus(t, done.ID); !s.Active || s.State != "uploading" || s.BytesTotal == 0 {
		t.Fatalf("while running %+v", s)
	}
	if code, b := e.do(t, "POST", "/api/productions/"+done.ID+"/gdrive", nil); code != 409 {
		t.Fatalf("second run: %d %s", code, b)
	}
	f.mu.Lock()
	close(block)
	f.block = nil
	f.mu.Unlock()
	if s := e.waitArchive(t, done.ID); s.State != "done" {
		t.Fatalf("final %+v", s)
	}
}

func TestArchiveFolderTrashed(t *testing.T) {
	e, f, folder := driveArchiveEnv(t)
	f.trash(folder)
	before := f.countFolders()
	p, dir := driveProduction(t, e, "done")
	e.startArchive(t, p.ID)
	s := e.waitArchive(t, p.ID)
	if s.State != "failed" || s.Error != "The Drive folder is gone or in the trash; create a folder on the Google Drive page" {
		t.Fatalf("final %+v", s)
	}
	if n := f.countFolders(); n != before {
		t.Fatalf("folders %d, want %d", n, before)
	}
	assertAllKept(t, dir)
}

func TestArchiveProductionReactivated(t *testing.T) {
	e, _, _ := driveArchiveEnv(t)
	p, dir := driveProduction(t, e, "done")
	setDriveBeforeDelete(t, func() {
		if err := e.st.SetProductionStatus(context.Background(), p.ID, "active"); err != nil {
			t.Error(err)
		}
	})
	e.startArchive(t, p.ID)
	s := e.waitArchive(t, p.ID)
	if s.State != "failed" || s.Error != "The production changed while uploading" || s.BytesFreed != 0 {
		t.Fatalf("final %+v", s)
	}
	assertAllKept(t, dir)
}

func TestArchiveYouTubeStartedBeforeDelete(t *testing.T) {
	e, _, _ := driveArchiveEnv(t)
	p, dir := driveProduction(t, e, "done")
	setDriveBeforeDelete(t, func() {
		if _, err := e.st.CreateYouTubeUpload(context.Background(), store.YouTubeUpload{ProductionID: p.ID, Privacy: "private"}); err != nil {
			t.Error(err)
		}
	})
	e.startArchive(t, p.ID)
	s := e.waitArchive(t, p.ID)
	if s.State != "failed" || s.Error != "The production changed while uploading" {
		t.Fatalf("final %+v", s)
	}
	assertAllKept(t, dir)
}

func TestArchiveReplacesChangedFile(t *testing.T) {
	e, f, folder := driveArchiveEnv(t)
	p, dir := driveProduction(t, e, "done")
	e.startArchive(t, p.ID)
	if s := e.waitArchive(t, p.ID); s.State != "done" {
		t.Fatalf("first %+v", s)
	}
	first := readDriveJSON(t, dir)
	v := f.find("video.mp4", "*")
	if len(v) != 1 {
		t.Fatalf("video after first run %+v", v)
	}
	videoID := v[0].ID

	// The production is re-run: new media.
	newVideo := strings.Repeat("second-take-", 40)
	for _, rel := range []string{"renders/video.mp4", "export/youtube-shorts/video.mp4", "export/instagram/video.mp4", "export/facebook/video.mp4", "export/tiktok/video.mp4"} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), []byte(newVideo), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if s := e.archiveStatus(t, p.ID); s.Archived {
		t.Fatalf("archived with media on disk %+v", s)
	}
	e.startArchive(t, p.ID)
	s := e.waitArchive(t, p.ID)
	// bytesFreed adds up across runs.
	if s.State != "done" || !s.Archived || s.BytesFreed != first.BytesFreed+int64(5*len(newVideo)) {
		t.Fatalf("second %+v", s)
	}
	if prods := f.folders(folder); len(prods) != 1 || prods[0].ID != first.FolderID {
		t.Fatalf("production folders %+v (first %s)", prods, first.FolderID)
	}
	v = f.find("video.mp4", "*")
	if len(v) != 1 || v[0].ID != videoID || string(v[0].Data) != newVideo {
		t.Fatalf("video after second run %+v", v)
	}
	f.mu.Lock()
	patched := slices.Clone(f.patched)
	f.mu.Unlock()
	if !slices.Equal(patched, []string{videoID}) {
		t.Fatalf("patched %v", patched)
	}
}

// Two shared contents with the same file name are laid out as video.mp4 and
// video-2.mp4, and which one gets which name depends on the files still on
// disk. A later run must never replace the Drive file of another content: it
// may be the only copy left of files already deleted.
func TestArchiveKeepsOtherSharedFile(t *testing.T) {
	for _, firstCopy := range []string{"kept", "trashed"} {
		t.Run(firstCopy, func(t *testing.T) {
			e, f, _ := driveArchiveEnv(t)
			videoB := strings.Repeat("feed-cut-", 40)
			videoA := strings.Repeat("vertical-cut-", 40)
			groupB := []string{"export/facebook/video.mp4", "export/instagram/video.mp4"}
			groupA := []string{"export/tiktok/video.mp4", "export/youtube-shorts/video.mp4", "renders/video.mp4"}
			files := map[string]string{}
			for _, rel := range groupB {
				files[rel] = videoB
			}
			for _, rel := range groupA {
				files[rel] = videoA
			}
			id, dir := exportProduction(t, e, "Two Cuts", files)
			e.startArchive(t, id)
			if s := e.waitArchive(t, id); s.State != "done" {
				t.Fatalf("first %+v", s)
			}
			b, a := f.find("video.mp4", "*"), f.find("video-2.mp4", "*")
			if len(b) != 1 || string(b[0].Data) != videoB || len(a) != 1 || string(a[0].Data) != videoA {
				t.Fatalf("after the first run: video.mp4 %+v, video-2.mp4 %+v", b, a)
			}
			idB, idA := b[0].ID, a[0].ID

			// As if two of group A's deletions had failed: those files are
			// still on disk, so the next run sees A as the only shared
			// content and names it video.mp4.
			for _, rel := range groupA[:2] {
				if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), []byte(videoA), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if firstCopy == "trashed" {
				f.trash(idA)
			}
			f.mu.Lock()
			started := f.started
			f.mu.Unlock()
			e.startArchive(t, id)
			if s := e.waitArchive(t, id); s.State != "done" || !s.Archived {
				t.Fatalf("second %+v", s)
			}

			// B's Drive file still holds B.
			f.mu.Lock()
			patched := slices.Clone(f.patched)
			dataB := string(f.files[idB].Data)
			uploads := f.started - started
			f.mu.Unlock()
			if len(patched) != 0 || dataB != videoB {
				t.Fatalf("B's Drive file changed: patched %v, holds %q", patched, dataB[:20])
			}
			if v := f.find("video.mp4", "*"); len(v) != 1 || v[0].ID != idB {
				t.Fatalf("video.mp4 on drive %+v", v)
			}
			// A's own Drive copy is reused while it is there; otherwise A is
			// uploaded as a new file under a name no recorded file uses
			// (video-2.mp4 is still recorded for renders/video.mp4).
			wantUploads := 0
			if firstCopy == "trashed" {
				wantUploads = 1
				if v := f.find("video-3.mp4", "*"); len(v) != 1 || string(v[0].Data) != videoA {
					t.Fatalf("video-3.mp4 on drive %+v", v)
				}
			}
			if uploads != wantUploads {
				t.Fatalf("%d uploads, want %d", uploads, wantUploads)
			}

			// drive.json still says where B's files went, and A's files point
			// at a Drive file holding A.
			dj := readDriveJSON(t, dir)
			seen := map[string]string{}
			for _, fe := range dj.Files {
				seen[fe.Rel] = fe.DriveID
			}
			for _, rel := range groupB {
				if seen[rel] != idB {
					t.Fatalf("%s recorded at %q, want %s: %+v", rel, seen[rel], idB, dj.Files)
				}
			}
			for _, rel := range groupA {
				f.mu.Lock()
				df, ok := f.files[seen[rel]]
				held := ok && !df.Trashed && string(df.Data) == videoA
				f.mu.Unlock()
				if rel != "renders/video.mp4" && !held {
					t.Fatalf("%s recorded at %q, which does not hold A: %+v", rel, seen[rel], dj.Files)
				}
			}
			for _, rel := range groupA[:2] {
				if exists(dir, rel) {
					t.Fatalf("%s kept", rel)
				}
			}
		})
	}
}

// A shared Drive file is replaced only when every file recorded at it has the
// new content: when only some are re-made, the others' deleted copies stay.
func TestArchivePartialRemakeKeepsSharedFile(t *testing.T) {
	e, f, _ := driveArchiveEnv(t)
	p, dir := driveProduction(t, e, "done")
	e.startArchive(t, p.ID)
	if s := e.waitArchive(t, p.ID); s.State != "done" {
		t.Fatalf("first %+v", s)
	}
	v := f.find("video.mp4", "*")
	if len(v) != 1 {
		t.Fatalf("video after first run %+v", v)
	}
	videoID := v[0].ID
	newVideo := strings.Repeat("feed-only-", 40)
	for _, rel := range []string{"export/instagram/video.mp4", "export/facebook/video.mp4"} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), []byte(newVideo), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e.startArchive(t, p.ID)
	if s := e.waitArchive(t, p.ID); s.State != "done" || !s.Archived {
		t.Fatalf("second %+v", s)
	}
	f.mu.Lock()
	patched := slices.Clone(f.patched)
	old := string(f.files[videoID].Data)
	f.mu.Unlock()
	if len(patched) != 0 || old != driveVideo {
		t.Fatalf("shared video replaced: patched %v", patched)
	}
	if v := f.find("video-2.mp4", "*"); len(v) != 1 || string(v[0].Data) != newVideo {
		t.Fatalf("video-2.mp4 on drive %+v", v)
	}
}

func TestArchiveResumeSkipsUploaded(t *testing.T) {
	e, f, _ := driveArchiveEnv(t)
	p, dir := driveProduction(t, e, "done")
	// A first run that fails at verification uploads everything.
	f.mu.Lock()
	f.badMD5["caption.txt"] = true
	f.mu.Unlock()
	e.startArchive(t, p.ID)
	if s := e.waitArchive(t, p.ID); s.State != "failed" {
		t.Fatalf("first %+v", s)
	}
	f.mu.Lock()
	f.badMD5 = map[string]bool{}
	started := f.started
	f.mu.Unlock()
	e.startArchive(t, p.ID)
	if s := e.waitArchive(t, p.ID); s.State != "done" {
		t.Fatalf("second %+v", s)
	}
	f.mu.Lock()
	again := f.started - started
	f.mu.Unlock()
	// Every Drive copy now checks out: nothing is sent again, and the files
	// are deleted only after this run read Drive's checksums.
	if again != 0 {
		t.Fatalf("%d uploads on resume", again)
	}
	for _, rel := range driveMedia {
		if exists(dir, rel) {
			t.Fatalf("%s kept", rel)
		}
	}
}

func TestArchiveInterruptedByClose(t *testing.T) {
	e, f, _ := driveArchiveEnv(t)
	f.mu.Lock()
	f.block = make(chan struct{})
	f.mu.Unlock()
	p, dir := driveProduction(t, e, "done")
	e.startArchive(t, p.ID)
	select {
	case <-f.putStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("upload never started")
	}
	e.srv.Close() // cancels the run and waits for it
	dj := readDriveJSON(t, dir)
	if dj.State != "failed" || dj.Error != "Server stopped while uploading" || dj.Attempts != 1 {
		t.Fatalf("drive.json %+v", dj)
	}
	assertAllKept(t, dir)
	// No new run starts once the server is closing.
	if code, b := e.do(t, "POST", "/api/productions/"+p.ID+"/gdrive", nil); code != 503 {
		t.Fatalf("after close: %d %s", code, b)
	}
}

func TestArchiveQuota(t *testing.T) {
	e, f, _ := driveArchiveEnv(t)
	f.mu.Lock()
	f.quota = true
	f.mu.Unlock()
	p, dir := driveProduction(t, e, "done")
	e.startArchive(t, p.ID)
	s := e.waitArchive(t, p.ID)
	if s.State != "failed" || s.Error != "Google Drive storage is full" {
		t.Fatalf("final %+v", s)
	}
	assertAllKept(t, dir)
}

func TestArchiveRevokedClearsToken(t *testing.T) {
	e, f, _ := driveArchiveEnv(t)
	f.mu.Lock()
	f.revoked = true
	f.mu.Unlock()
	p, dir := driveProduction(t, e, "done")
	ch, cancel := e.srv.events.subscribe()
	defer cancel()
	e.startArchive(t, p.ID)
	s := e.waitArchive(t, p.ID)
	if s.State != "failed" || s.Error != "Google Drive connection expired or was revoked; reconnect on the Google Drive page" {
		t.Fatalf("final %+v", s)
	}
	if _, _, err := e.st.GetCredential(context.Background(), "gdrive-token"); err != store.ErrNotFound {
		t.Fatalf("token kept: %v", err)
	}
	if !waitEvent(ch, "gdrive", func(d json.RawMessage) bool { return strings.Contains(string(d), `"connected":false`) }) {
		t.Fatal("no gdrive event")
	}
	assertAllKept(t, dir)
}

// Disconnecting during a run stops it with nothing deleted. That is the
// owner's choice, not a revoked token or a failed try: no attempt is counted
// and the next run need not wait.
func TestArchiveDisconnectedMidRun(t *testing.T) {
	e, f, _ := driveArchiveEnv(t)
	f.mu.Lock()
	f.block = make(chan struct{})
	f.honorRevoke = true
	f.mu.Unlock()
	p, dir := driveProduction(t, e, "done")
	e.startArchive(t, p.ID)
	select {
	case <-f.putStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("upload never started")
	}
	if code, b := e.do(t, "POST", "/api/gdrive/disconnect", nil); code != 204 {
		t.Fatalf("disconnect %d %s", code, b)
	}
	f.mu.Lock()
	close(f.block)
	f.mu.Unlock()
	s := e.waitArchive(t, p.ID)
	if s.State != "failed" || s.Error != "Google Drive was disconnected during the upload" || s.BytesFreed != 0 {
		t.Fatalf("final %+v", s)
	}
	st, ok := driveStateOf(t, dir)
	if !ok || st.Attempts != 0 || !st.NextTry.IsZero() || !driveDue(st) {
		t.Fatalf("drive.json %+v", st)
	}
	assertAllKept(t, dir)
}

// If drive.json cannot be written right before the deletion, nothing is
// deleted: the Drive IDs would otherwise be lost with the local copies.
func TestArchiveSaveFailureKeepsAll(t *testing.T) {
	e, _, _ := driveArchiveEnv(t)
	p, dir := driveProduction(t, e, "done")
	var broken atomic.Bool
	driveSaveState = func(dir string, st driveState) error {
		if broken.Load() {
			return errors.New("disk full")
		}
		return writeDriveState(dir, st)
	}
	t.Cleanup(func() { driveSaveState = writeDriveState })
	setDriveBeforeDelete(t, func() { broken.Store(true) })
	ch, cancel := e.srv.events.subscribe()
	defer cancel()
	e.startArchive(t, p.ID)
	var final driveArchiveResp
	if !waitEvent(ch, "gdriveArchive", func(d json.RawMessage) bool {
		return json.Unmarshal(d, &final) == nil && final.ProductionID == p.ID && !final.Active && final.State == "failed"
	}) {
		t.Fatal("no failed event")
	}
	if !strings.Contains(final.Error, "Could not write drive.json, so nothing was deleted") || final.BytesFreed != 0 {
		t.Fatalf("final %+v", final)
	}
	e.waitArchive(t, p.ID)
	assertAllKept(t, dir)
}

// A drive.json left "uploading" by a killed server reads as an interrupted
// run.
func TestArchiveCrashShowsInterrupted(t *testing.T) {
	e, _, _ := driveArchiveEnv(t)
	p, dir := driveProduction(t, e, "done")
	if err := writeDriveState(dir, driveState{State: "uploading", FolderID: "x", Attempts: 0}); err != nil {
		t.Fatal(err)
	}
	s := e.archiveStatus(t, p.ID)
	if s.State != "failed" || s.Error != "Server stopped while uploading" || s.Active || s.Archived {
		t.Fatalf("status %+v", s)
	}
	// A run started on it finishes normally.
	e.startArchive(t, p.ID)
	if s := e.waitArchive(t, p.ID); s.State != "done" || !s.Archived {
		t.Fatalf("final %+v", s)
	}
}

// A run refused at step 1 leaves drive.json alone: an archived production
// stays done and no attempt is counted.
func TestArchiveRefusedKeepsDone(t *testing.T) {
	e, _, _ := driveArchiveEnv(t)
	p, dir := driveProduction(t, e, "done")
	e.startArchive(t, p.ID)
	if s := e.waitArchive(t, p.ID); s.State != "done" {
		t.Fatalf("first %+v", s)
	}
	before, err := os.ReadFile(filepath.Join(dir, "drive.json"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := e.st.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: p.ID, Privacy: "private"}); err != nil {
		t.Fatal(err)
	}
	err = e.srv.archiveProduction(ctx, p)
	var refused driveRefused
	if err == nil || err.Error() != "A YouTube upload of this production is running" || !errors.As(err, &refused) {
		t.Fatalf("archive: %v", err)
	}
	after, err := os.ReadFile(filepath.Join(dir, "drive.json"))
	if err != nil || string(after) != string(before) {
		t.Fatalf("drive.json changed: %v\n%s", err, after)
	}
	if s := e.archiveStatus(t, p.ID); s.State != "done" || !s.Archived {
		t.Fatalf("status %+v", s)
	}
}

// Archiving an archived production again deletes nothing and keeps the
// bytes freed earlier.
func TestArchiveRepeatKeepsBytesFreed(t *testing.T) {
	e, _, _ := driveArchiveEnv(t)
	p, dir := driveProduction(t, e, "done")
	e.startArchive(t, p.ID)
	first := e.waitArchive(t, p.ID)
	want := int64(5*len(driveVideo) + len(drivePNG))
	if first.State != "done" || first.BytesFreed != want {
		t.Fatalf("first %+v", first)
	}
	e.startArchive(t, p.ID)
	s := e.waitArchive(t, p.ID)
	if s.State != "done" || !s.Archived || s.BytesFreed != want {
		t.Fatalf("second %+v", s)
	}
	if dj := readDriveJSON(t, dir); dj.BytesFreed != want {
		t.Fatalf("drive.json %+v", dj)
	}
}
