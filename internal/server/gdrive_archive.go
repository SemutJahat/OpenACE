package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"openace/internal/export"
	"openace/internal/gdrive"
	"openace/internal/store"
)

const (
	errGDNotDone       = "The production is not finished"
	errGDYouTubeActive = "A YouTube upload of this production is running"
	errGDChanged       = "The production changed while uploading"
	errGDFileChanged   = "A file changed after upload and was kept: "
	errGDInterrupted   = "Server stopped while uploading"
	errGDQuota         = "Google Drive storage is full"
	errGDBusy          = "This production is already uploading to Google Drive"
	errGDNoDir         = "The production has no folder"
	errGDDisconnected  = "Google Drive was disconnected during the upload"

	driveStateFile = "drive.json"
	driveStateTemp = "drive.json.tmp"
	maxDriveState  = 4 << 20 // bytes of drive.json read
)

// driveNow is the clock of the archive runs; every recorded time comes from
// it (tests fake it).
var driveNow = time.Now

// driveEventEvery is the least time between two progress gdriveArchive
// events of one run.
var driveEventEvery = 500 * time.Millisecond

// driveBeforeDelete, when set by a test, runs between the verification and
// the deletion of an archive run.
var driveBeforeDelete func()

// driveSaveState writes drive.json (tests replace it to make it fail).
var driveSaveState = writeDriveState

// driveRefused is a reason an archive cannot run now; its text is shown as
// is.
type driveRefused string

func (e driveRefused) Error() string { return string(e) }

// errDriveBusy means an archive run for the production is already active.
var errDriveBusy = driveRefused(errGDBusy)

// errDriveClosing means the server is closing and starts no run.
var errDriveClosing = errors.New(errClosing)

// driveRunError is a failed run: msg is the scrubbed text recorded in
// drive.json, err the cause (so errors.Is still finds gdrive.ErrRevoked).
type driveRunError struct {
	msg string
	err error
}

func (e *driveRunError) Error() string { return e.msg }
func (e *driveRunError) Unwrap() error { return e.err }

// driveFileJSON is one local file of the archive and the Drive file holding
// its content. DrivePath is where that Drive file sits in the production's
// Drive folder ("video.mp4", "renders/contact.png").
type driveFileJSON struct {
	Rel       string `json:"rel"`
	Size      int64  `json:"size"`
	MD5       string `json:"md5"`
	DriveID   string `json:"driveId"`
	DrivePath string `json:"drivePath"`
}

// driveState is <production>/drive.json. It lets a run resume or repeat
// without uploading the same content again; it is never trusted for
// deletion, which always asks Drive again.
type driveState struct {
	State     string          `json:"state"` // uploading, done or failed
	FolderID  string          `json:"folderId"`
	FolderURL string          `json:"folderUrl"`
	Files     []driveFileJSON `json:"files"`
	// Subfolders maps a placement Dir (a platform or "renders") to its
	// Drive folder inside the production's folder.
	Subfolders map[string]string `json:"subfolders"`
	Error      string            `json:"error"`
	Attempts   int               `json:"attempts"`
	NextTry    time.Time         `json:"nextTry,omitzero"`
	StartedAt  time.Time         `json:"startedAt,omitzero"`
	FinishedAt time.Time         `json:"finishedAt,omitzero"`
	BytesFreed int64             `json:"bytesFreed"`
}

// driveArchiveJSON is GET /api/productions/{id}/gdrive and the
// gdriveArchive event.
type driveArchiveJSON struct {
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

// readDriveState reads dir's drive.json; false when there is none.
func readDriveState(dir string) (driveState, bool, error) {
	var st driveState
	if dir == "" {
		return st, false, nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, false, nil
		}
		return st, false, err
	}
	defer root.Close()
	f, _, err := openRegular(root, driveStateFile)
	if errors.Is(err, os.ErrNotExist) {
		return st, false, nil
	}
	if err != nil {
		return st, false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxDriveState))
	if err != nil {
		return st, false, err
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return driveState{}, false, err
	}
	return st, true, nil
}

// writeDriveState replaces dir's drive.json atomically: a temporary file in
// the same folder, then a rename, both through an os.Root on dir.
func writeDriveState(dir string, st driveState) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	_ = root.Remove(driveStateTemp) // a leftover of a crash
	f, err := root.OpenFile(driveStateTemp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	if serr := f.Sync(); err == nil {
		err = serr
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = root.Rename(driveStateTemp, driveStateFile)
	}
	if err != nil {
		_ = root.Remove(driveStateTemp)
	}
	return err
}

// hasLocalMedia reports whether the production folder dir still holds media
// an archive run would delete. It only lists folders, without reading the
// files, so status requests stay cheap.
func hasLocalMedia(dir string) bool {
	if dir == "" {
		return false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false
	}
	defer root.Close()
	realDir := func(rel string) bool {
		fi, err := root.Lstat(rel)
		return err == nil && fi.IsDir()
	}
	has := func(rel, folder string) bool {
		sub, err := root.OpenRoot(rel)
		if err != nil {
			return false
		}
		defer sub.Close()
		d, err := sub.Open(".")
		if err != nil {
			return false
		}
		entries, err := d.ReadDir(-1)
		d.Close()
		if err != nil {
			return false
		}
		for _, e := range entries {
			if e.Type().IsRegular() && gdrive.IsMedia(folder, e.Name()) {
				return true
			}
		}
		return false
	}
	if realDir("renders") && has("renders", "renders") {
		return true
	}
	if !realDir("export") {
		return false
	}
	for _, p := range export.Platforms {
		rel := "export/" + p
		if realDir(rel) && has(rel, p) {
			return true
		}
	}
	return false
}

// deletableRel reports whether rel is a file directly in renders/ or in
// export/<platform>/: the only places an archive run deletes from.
func deletableRel(rel string) bool {
	dir, name := path.Split(rel)
	if name == "" || strings.Contains(name, "\\") {
		return false
	}
	dir = strings.TrimSuffix(dir, "/")
	if dir == "renders" {
		return true
	}
	p, ok := strings.CutPrefix(dir, "export/")
	return ok && slices.Contains(export.Platforms, p)
}

// claimDrive marks p's run active; false when one already is.
func (s *Server) claimDrive(id string) (*driveProgress, bool) {
	s.gdrive.mu.Lock()
	defer s.gdrive.mu.Unlock()
	if s.gdrive.active == nil {
		s.gdrive.active = map[string]*driveProgress{}
	}
	if _, busy := s.gdrive.active[id]; busy {
		return nil, false
	}
	pr := &driveProgress{}
	s.gdrive.active[id] = pr
	return pr, true
}

func (s *Server) releaseDrive(id string) {
	s.gdrive.mu.Lock()
	defer s.gdrive.mu.Unlock()
	delete(s.gdrive.active, id)
}

// archiveJSON is p's archive status: st plus the live progress.
func (s *Server) archiveJSON(p store.Production, st driveState) driveArchiveJSON {
	out := driveArchiveJSON{ProductionID: p.ID, State: st.State, FolderURL: st.FolderURL, Error: st.Error, BytesFreed: st.BytesFreed}
	if !st.FinishedAt.IsZero() {
		t := st.FinishedAt
		out.FinishedAt = &t
	}
	s.gdrive.mu.Lock()
	if pr, ok := s.gdrive.active[p.ID]; ok {
		out.Active, out.BytesSent, out.BytesTotal = true, pr.sent, pr.total
	}
	s.gdrive.mu.Unlock()
	if out.State == "uploading" && !out.Active {
		// The server was killed mid-run: nothing will finish it.
		out.State, out.Error = "failed", errGDInterrupted
	}
	out.Archived = st.State == "done" && !hasLocalMedia(p.Dir)
	return out
}

// youtubeActive reports whether a YouTube upload of the production is queued
// or uploading: it reads the packaged video.
func (s *Server) youtubeActive(ctx context.Context, id string) (bool, error) {
	list, err := s.cfg.Store.ListYouTubeUploads(ctx, id)
	if err != nil {
		return false, err
	}
	for _, u := range list {
		if u.Status == "queued" || u.Status == "uploading" {
			return true, nil
		}
	}
	return false, nil
}

// driveConn is what a run needs from the settings: the owner's client, the
// refresh token and the chosen folder.
type driveConn struct {
	app      gdrive.App
	refresh  string
	folderID string
}

// driveCheck returns the connection when p may be archived now, a
// driveRefused saying why not, or a store error.
func (s *Server) driveCheck(ctx context.Context, p store.Production) (driveConn, error) {
	var c driveConn
	if p.Status != "done" {
		return c, driveRefused(errGDNotDone)
	}
	if p.Dir == "" {
		return c, driveRefused(errGDNoDir)
	}
	busy, err := s.youtubeActive(ctx, p.ID)
	if err != nil {
		return c, err
	}
	if busy {
		return c, driveRefused(errGDYouTubeActive)
	}
	app, refresh, clientSet, connected, err := s.driveConnection(ctx)
	switch {
	case err != nil:
		return c, err
	case !clientSet:
		return c, driveRefused(errGDNoClient)
	case !connected:
		return c, driveRefused(errGDNotConnected)
	}
	folder, err := s.cfg.Store.GetSetting(ctx, gdFolderIDKey)
	if err != nil {
		return c, err
	}
	if folder == "" {
		return c, driveRefused(errGDNoFolder)
	}
	return driveConn{app: app, refresh: refresh, folderID: folder}, nil
}

func (s *Server) getDriveArchive(w http.ResponseWriter, r *http.Request) {
	if !s.needDrive(w) {
		return
	}
	p, ok := s.productionForExport(w, r)
	if !ok {
		return
	}
	st, _, err := readDriveState(p.Dir)
	if err != nil {
		log.Printf("openace: read drive.json of %s: %v", p.ID, err)
		st = driveState{}
	}
	writeJSON(w, http.StatusOK, s.archiveJSON(p, st))
}

// postDriveArchive starts archiving the production in the background: 202
// with its status.
func (s *Server) postDriveArchive(w http.ResponseWriter, r *http.Request) {
	if !s.needDrive(w) {
		return
	}
	p, ok := s.productionForExport(w, r)
	if !ok {
		return
	}
	var refused driveRefused
	if _, err := s.driveCheck(r.Context(), p); errors.As(err, &refused) {
		writeError(w, http.StatusConflict, string(refused))
		return
	} else if err != nil {
		log.Printf("openace: check the Drive archive of %s: %v", p.ID, err)
		writeError(w, http.StatusInternalServerError, "Could not check the production")
		return
	}
	out, err := s.startArchive(p)
	switch {
	case errors.Is(err, errDriveBusy):
		writeError(w, http.StatusConflict, errGDBusy)
		return
	case errors.Is(err, errDriveClosing):
		writeError(w, http.StatusServiceUnavailable, errClosing)
		return
	case err != nil:
		log.Printf("openace: start the Drive archive of %s: %v", p.ID, err)
		writeError(w, http.StatusInternalServerError, "Could not start the upload")
		return
	}
	writeJSON(w, http.StatusAccepted, out)
}

// startArchive registers a proc, marks p active and runs archiveProduction's
// run in a goroutine under s.ctx; Close cancels and waits for it.
func (s *Server) startArchive(p store.Production) (driveArchiveJSON, error) {
	s.setupMu.Lock()
	started := s.beginProcLocked()
	s.setupMu.Unlock()
	if !started {
		return driveArchiveJSON{}, errDriveClosing
	}
	pr, ok := s.claimDrive(p.ID)
	if !ok {
		s.procs.Done()
		return driveArchiveJSON{}, errDriveBusy
	}
	st, _, err := readDriveState(p.Dir)
	if err != nil {
		st = driveState{}
	}
	out := s.archiveJSON(p, st)
	out.State, out.Error = "uploading", ""
	go func() {
		defer s.procs.Done()
		defer s.releaseDrive(p.ID)
		_ = s.runArchive(s.ctx, p, pr)
	}()
	return out, nil
}

// archiveProduction runs one archive of p: refuse, collect, lay out, upload,
// verify, delete the local media and record the result in drive.json. It
// returns errDriveBusy when a run for p is active, otherwise the run's
// failure (a *driveRunError) or nil.
func (s *Server) archiveProduction(ctx context.Context, p store.Production) error {
	pr, ok := s.claimDrive(p.ID)
	if !ok {
		return errDriveBusy
	}
	defer s.releaseDrive(p.ID)
	return s.runArchive(ctx, p, pr)
}

// driveRun is one archive run in progress. Only its goroutine touches it.
type driveRun struct {
	s       *Server
	ctx     context.Context
	p       store.Production
	pr      *driveProgress
	st      driveState
	dc      gdrive.Client
	conn    driveConn
	access  string   // the last access token
	tokens  []string // every access token, to scrub from errors
	checked map[string]string
	sent    int64
	lastPub time.Time
}

// runArchive does the run for p with pr claimed.
func (s *Server) runArchive(ctx context.Context, p store.Production, pr *driveProgress) error {
	st, _, err := readDriveState(p.Dir)
	if err != nil {
		log.Printf("openace: drive.json of %s is unreadable, starting over: %v", p.ID, err)
		st = driveState{}
	}
	// 1. Refuse. A refusal is not an attempt: drive.json is left as it was
	// (an archived production stays done), and only the unchanged status is
	// published so a waiting UI sees the run is over.
	conn, err := s.driveCheck(ctx, p)
	if err != nil {
		var refused driveRefused
		msg := errGDInterrupted
		switch {
		case errors.As(err, &refused):
			msg = string(refused)
		case ctx.Err() == nil:
			msg = "Could not check the production: " + err.Error()
		}
		out := s.archiveJSON(p, st)
		out.Active = false
		s.events.publish("gdriveArchive", out)
		return &driveRunError{msg: msg, err: err}
	}
	// bytesFreed is the total of every run, so a repeat run that deletes
	// nothing keeps the earlier figure.
	st.State, st.Error, st.StartedAt, st.FinishedAt = "uploading", "", driveNow(), time.Time{}
	r := &driveRun{s: s, ctx: ctx, p: p, pr: pr, st: st, conn: conn, checked: map[string]string{}}
	r.dc = *s.cfg.Drive
	if r.dc.Sleep == nil {
		// The retry pauses must not hold Close up.
		r.dc.Sleep = func(d time.Duration) {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-t.C:
			case <-ctx.Done():
			}
		}
	}
	return r.finish(r.do())
}

// tok returns the TokenFunc for one Drive call: the cached access token
// first, a fresh one whenever the call asks again (after a 401).
func (r *driveRun) tok() gdrive.TokenFunc {
	first := true
	return func(ctx context.Context) (string, error) {
		if first && r.access != "" {
			first = false
			return r.access, nil
		}
		first = false
		t, err := r.dc.Access(ctx, r.conn.app, r.conn.refresh)
		if err != nil {
			return "", err
		}
		r.access = t
		r.tokens = append(r.tokens, t)
		return t, nil
	}
}

// save writes drive.json. A failure is logged and returned; only the save
// right before the deletion must succeed (see do).
func (r *driveRun) save() error {
	err := driveSaveState(r.p.Dir, r.st)
	if err != nil {
		log.Printf("openace: write drive.json of %s: %v", r.p.ID, err)
	}
	return err
}

func (r *driveRun) publish(final bool) {
	out := r.s.archiveJSON(r.p, r.st)
	if final {
		out.Active = false
	}
	r.s.events.publish("gdriveArchive", out)
}

// progress records sent bytes of the whole run and publishes them at most
// every driveEventEvery.
func (r *driveRun) progress(sent, total int64) {
	r.s.gdrive.mu.Lock()
	r.pr.sent, r.pr.total = sent, total
	r.s.gdrive.mu.Unlock()
	if time.Since(r.lastPub) < driveEventEvery {
		return
	}
	r.lastPub = time.Now()
	r.publish(false)
}

func drivePath(pl gdrive.Placement) string {
	return placePath(pl.Dir, pl.Name)
}

// placePath is the drivePath of the file name in the placement Dir dir.
func placePath(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

// driveCandidate is a Drive file recorded in drive.json and its drivePath.
type driveCandidate struct{ id, path string }

// candidates returns the recorded Drive files that may hold pl's content,
// each once: first those recorded for one of pl's files with pl's MD5, then
// those recorded at pl's place.
func (st *driveState) candidates(pl gdrive.Placement) []driveCandidate {
	var out []driveCandidate
	add := func(f driveFileJSON) {
		if f.DriveID == "" || slices.ContainsFunc(out, func(c driveCandidate) bool { return c.id == f.DriveID }) {
			return
		}
		out = append(out, driveCandidate{id: f.DriveID, path: f.DrivePath})
	}
	for _, f := range st.Files {
		if f.MD5 == pl.MD5 && slices.Contains(pl.Rels, f.Rel) {
			add(f)
		}
	}
	p := drivePath(pl)
	for _, f := range st.Files {
		if f.DrivePath == p {
			add(f)
		}
	}
	return out
}

// onlyFor reports whether every file recorded at Drive file id is one of
// rels: replacing its content then loses no other file's copy.
func (st *driveState) onlyFor(id string, rels []string) bool {
	for _, f := range st.Files {
		if f.DriveID == id && !slices.Contains(rels, f.Rel) {
			return false
		}
	}
	return true
}

// freeName is the name of a new Drive file for pl: pl.Name, or a suffixed
// one (video-2.mp4) when drive.json records other files at that place, so
// one place never names two Drive files.
func (st *driveState) freeName(pl gdrive.Placement) string {
	taken := func(name string) bool {
		p := placePath(pl.Dir, name)
		return slices.ContainsFunc(st.Files, func(f driveFileJSON) bool {
			return f.DrivePath == p && !slices.Contains(pl.Rels, f.Rel)
		})
	}
	ext := path.Ext(pl.Name)
	stem := strings.TrimSuffix(pl.Name, ext)
	name := pl.Name
	for i := 2; taken(name); i++ {
		name = stem + "-" + strconv.Itoa(i) + ext
	}
	return name
}

// record notes that Drive file id, at drivePath p, holds pl's content. The
// records of other files stay, even at the same place.
func (st *driveState) record(pl gdrive.Placement, id, p string) {
	st.Files = slices.DeleteFunc(st.Files, func(f driveFileJSON) bool {
		return slices.Contains(pl.Rels, f.Rel)
	})
	for _, rel := range pl.Rels {
		st.Files = append(st.Files, driveFileJSON{Rel: rel, Size: pl.Size, MD5: pl.MD5, DriveID: id, DrivePath: p})
	}
}

// gone reports whether a GetFile answer means the file is no longer usable.
func gone(f gdrive.File, err error) bool {
	return errors.Is(err, gdrive.ErrNotFound) || (err == nil && f.Trashed)
}

// do is the run itself (spec steps 1 to 6); finish records the outcome.
func (r *driveRun) do() error {
	ctx, s, dir := r.ctx, r.s, r.p.Dir
	// 1. Refused in runArchive; record the start.
	conn := r.conn
	r.save()
	r.publish(false)

	// 2. Collect.
	files, err := gdrive.Collect(dir, export.Platforms)
	if err != nil {
		return err
	}
	byRel := map[string]gdrive.LocalFile{}
	for _, f := range files {
		byRel[f.Rel] = f
	}

	// The chosen folder must still be there; it is never recreated here.
	chosen, err := r.dc.GetFile(ctx, r.tok(), conn.folderID)
	if gone(chosen, err) {
		return driveRefused(errGDFolderGone)
	}
	if err != nil {
		return err
	}

	// 3. Lay out: the production's folder, reused when it is still there.
	if err := r.productionFolder(); err != nil {
		return err
	}
	plan := gdrive.Layout(files)
	var total int64
	for _, pl := range plan {
		total += pl.Size
	}
	r.progress(0, total)

	// 4. Upload what Drive does not hold yet.
	ids := make([]string, len(plan))
	for i, pl := range plan {
		id, err := r.place(pl, total)
		if err != nil {
			return err
		}
		ids[i] = id
		r.sent += pl.Size
		r.progress(r.sent, total)
		r.save()
	}

	// 5. Verify every file with Drive's own answer, read now.
	for i, pl := range plan {
		f, err := r.dc.GetFile(ctx, r.tok(), ids[i])
		if err != nil && !errors.Is(err, gdrive.ErrNotFound) {
			return err
		}
		if err != nil || f.Trashed || f.Size != pl.Size || f.MD5 != pl.MD5 {
			return &driveRunError{msg: "Google Drive does not hold the same content as " + strings.Join(pl.Rels, ", ") + "; nothing was deleted"}
		}
	}

	// 6. Delete the local media, after checking the production again.
	if driveBeforeDelete != nil {
		driveBeforeDelete()
	}
	now, err := s.cfg.Store.GetProduction(ctx, r.p.ID)
	if errors.Is(err, store.ErrNotFound) {
		return driveRefused(errGDChanged)
	}
	if err != nil {
		return err
	}
	if now.Status != "done" || now.Dir != dir {
		return driveRefused(errGDChanged)
	}
	if busy, err := s.youtubeActive(ctx, r.p.ID); err != nil {
		return err
	} else if busy {
		return driveRefused(errGDChanged)
	}
	// The Drive folder and file IDs must be on disk before any local copy
	// goes: without them nothing would tell where the files went.
	if err := r.save(); err != nil {
		return &driveRunError{msg: "Could not write drive.json, so nothing was deleted: " + err.Error(), err: err}
	}
	return r.deleteMedia(plan, byRel)
}

// productionFolder makes sure st.FolderID is the production's Drive folder:
// the recorded one when it is still there, else a new one in the chosen
// folder (forgetting the files recorded in the old one).
func (r *driveRun) productionFolder() error {
	if r.st.FolderID != "" {
		f, err := r.dc.GetFile(r.ctx, r.tok(), r.st.FolderID)
		if err == nil && !f.Trashed {
			if f.Link != "" {
				r.st.FolderURL = f.Link
			}
			return nil
		}
		if !gone(f, err) {
			return err
		}
	}
	f, err := r.dc.CreateFolder(r.ctx, r.tok(), gdrive.FolderName(r.p.CreatedAt, r.p.Title, r.p.ID), r.conn.folderID)
	if err != nil {
		return err
	}
	r.st.FolderID, r.st.FolderURL = f.ID, f.Link
	if r.st.FolderURL == "" {
		r.st.FolderURL = gdFolderURLPrefix + f.ID
	}
	r.st.Files, r.st.Subfolders = nil, nil
	r.save()
	return nil
}

// parent returns the Drive folder for a placement Dir, creating the
// subfolder when it is missing.
func (r *driveRun) parent(dir string) (string, error) {
	if dir == "" {
		return r.st.FolderID, nil
	}
	if id, ok := r.checked[dir]; ok {
		return id, nil
	}
	if id := r.st.Subfolders[dir]; id != "" {
		f, err := r.dc.GetFile(r.ctx, r.tok(), id)
		if err == nil && !f.Trashed {
			r.checked[dir] = id
			return id, nil
		}
		if !gone(f, err) {
			return "", err
		}
	}
	f, err := r.dc.CreateFolder(r.ctx, r.tok(), dir, r.st.FolderID)
	if err != nil {
		return "", err
	}
	if r.st.Subfolders == nil {
		r.st.Subfolders = map[string]string{}
	}
	r.st.Subfolders[dir] = f.ID
	r.checked[dir] = f.ID
	r.save()
	return f.ID, nil
}

// place puts pl's content on Drive and returns the file's ID. A recorded
// Drive file that already holds this content is kept. The file recorded at
// the same place has its content replaced only when it is recorded for none
// but pl's files (a newer version of the same files); otherwise it may be
// the only copy of other files, so the content goes to a new file.
func (r *driveRun) place(pl gdrive.Placement, total int64) (string, error) {
	parent, err := r.parent(pl.Dir)
	if err != nil {
		return "", err
	}
	p := drivePath(pl)
	replace := ""
	for _, c := range r.st.candidates(pl) {
		f, err := r.dc.GetFile(r.ctx, r.tok(), c.id)
		switch {
		case gone(f, err):
			// Not usable: try the next one, else upload anew.
		case err != nil:
			return "", err
		case f.Size == pl.Size && f.MD5 == pl.MD5:
			r.st.record(pl, c.id, c.path)
			return c.id, nil
		case replace == "" && c.path == p && r.st.onlyFor(c.id, pl.Rels):
			replace = c.id
		}
	}
	name := pl.Name
	if replace == "" {
		name = r.st.freeName(pl)
	}
	src := filepath.Join(r.p.Dir, filepath.FromSlash(pl.Rels[0]))
	base := r.sent
	f, err := r.dc.Upload(r.ctx, r.tok(), src, name, parent, replace, func(sent, _ int64) {
		r.progress(base+sent, total)
	})
	if err != nil {
		return "", err
	}
	r.st.record(pl, f.ID, placePath(pl.Dir, name))
	return f.ID, nil
}

// deleteMedia deletes the local media files of the verified plan. Each file
// is read again right before its deletion and kept unless it is still the
// regular file with the verified size and MD5.
func (r *driveRun) deleteMedia(plan []gdrive.Placement, byRel map[string]gdrive.LocalFile) error {
	root, err := os.OpenRoot(r.p.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var kept, failed []string
	for _, pl := range plan {
		for _, rel := range pl.Rels {
			if lf, ok := byRel[rel]; !ok || !lf.Media || !deletableRel(rel) {
				continue
			}
			size, sum, err := gdrive.FileMD5(root, rel)
			if errors.Is(err, os.ErrNotExist) {
				continue // already gone
			}
			if err != nil || size != pl.Size || sum != pl.MD5 {
				kept = append(kept, rel)
				continue
			}
			if err := root.Remove(rel); err != nil {
				log.Printf("openace: delete %s of %s: %v", rel, r.p.ID, err)
				failed = append(failed, rel)
				continue
			}
			r.st.BytesFreed += size
		}
	}
	if len(kept) > 0 {
		return &driveRunError{msg: errGDFileChanged + strings.Join(kept, ", ")}
	}
	if len(failed) > 0 {
		return &driveRunError{msg: "These files could not be deleted and were kept: " + strings.Join(failed, ", ")}
	}
	return nil
}

// driveDisconnected reports whether the stored Drive token is no longer
// refresh: none is stored (Disconnect) or another one is (a reconnect). An
// unreadable token gives false.
func (s *Server) driveDisconnected(ctx context.Context, refresh string) bool {
	var tok gdTokenJSON
	ok, err := s.openSealed(ctx, gdTokenProvider, &tok)
	return err == nil && (!ok || tok.RefreshToken != refresh)
}

// message is the text recorded for a failed run, never holding a secret.
func (r *driveRun) message(err error) string {
	var re *driveRunError
	var refused driveRefused
	switch {
	case errors.Is(err, gdrive.ErrRevoked):
		ctx, cancel := storeCtx()
		defer cancel()
		if r.s.driveDisconnected(ctx, r.conn.refresh) {
			// The owner disconnected (or reconnected) during the run: the
			// token it used is gone on purpose.
			return errGDDisconnected
		}
		r.s.clearDriveTokenIf(ctx, r.conn.refresh)
		r.s.publishDriveStatus(ctx)
		return errGDRevoked
	case errors.Is(err, gdrive.ErrQuota):
		return errGDQuota
	case r.ctx.Err() != nil:
		return errGDInterrupted
	case errors.As(err, &re):
		return re.msg
	case errors.As(err, &refused):
		return string(refused)
	}
	return scrub(err.Error(), append(r.tokens, r.access, r.conn.refresh, r.conn.app.ClientSecret)...)
}

// finish records the outcome of do in drive.json and publishes it.
func (r *driveRun) finish(err error) error {
	r.st.FinishedAt = driveNow()
	if err == nil {
		r.st.State, r.st.Error, r.st.Attempts, r.st.NextTry = "done", "", 0, time.Time{}
	} else {
		msg := r.message(err)
		r.st.State, r.st.Error = "failed", msg
		if msg != errGDDisconnected {
			r.st.Attempts++ // a disconnect is the owner's choice, not a failed try
		}
		log.Printf("openace: Google Drive archive of %s failed: %s", r.p.ID, msg)
		err = &driveRunError{msg: msg, err: err}
	}
	r.save()
	r.publish(true)
	return err
}
