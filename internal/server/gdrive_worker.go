package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"time"

	"openace/internal/store"
)

// driveSweepEvery is the period of the automatic Drive worker. It is read
// once, when the server starts.
var driveSweepEvery = 2 * time.Minute

// driveRetryDelays are the waits after the first, second and later failed
// runs of a production (the last value repeats).
var driveRetryDelays = []time.Duration{30 * time.Minute, 2 * time.Hour, 12 * time.Hour}

// driveSwept, when set by a test, runs after each sweep of the worker.
var driveSwept func()

// startDriveWorker starts the automatic Drive uploads: a sweep now and every
// driveSweepEvery until the server closes. The loop is registered with
// procs, so Close waits for the archive run in flight to record its end. A
// no-op without a Drive client.
func (s *Server) startDriveWorker() {
	if s.cfg.Drive == nil {
		return
	}
	s.setupMu.Lock()
	started := s.beginProcLocked()
	s.setupMu.Unlock()
	if !started {
		return
	}
	every := driveSweepEvery
	go func() {
		defer s.procs.Done()
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			s.sweepDrive(s.ctx)
			if driveSwept != nil {
				driveSwept()
			}
			select {
			case <-s.ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// driveAuto is what a sweep needs from the settings.
type driveAuto struct {
	skip   []string
	folder string
}

// driveAutoReady reports whether automatic uploads may run now: the toggle
// is on with a readable gdrive.autoSkip, Drive is connected, and a folder is
// set that no run found gone. The toggle and the list are read under the
// lock setDriveAuto holds, so a toggle that is on is never seen without its
// list. An unreadable or missing list stops automatic uploads (logged):
// reading it as empty would archive every finished production.
func (s *Server) driveAutoReady(ctx context.Context) (driveAuto, bool, error) {
	var a driveAuto
	s.gdrive.mu.Lock()
	auto, err := s.cfg.Store.GetSetting(ctx, gdAutoKey)
	var raw string
	if err == nil && auto == "1" {
		raw, err = s.cfg.Store.GetSetting(ctx, gdAutoSkipKey)
	}
	s.gdrive.mu.Unlock()
	if err != nil || auto != "1" {
		return a, false, err
	}
	if json.Unmarshal([]byte(raw), &a.skip) != nil || a.skip == nil {
		return a, false, errors.New(gdAutoSkipKey + " is unreadable; automatic uploads are stopped until the toggle is turned off and on again")
	}
	_, _, _, connected, err := s.driveConnection(ctx)
	if err != nil || !connected {
		return a, false, err
	}
	if a.folder, err = s.cfg.Store.GetSetting(ctx, gdFolderIDKey); err != nil || a.folder == "" {
		return a, false, err
	}
	s.gdrive.mu.Lock()
	paused := s.gdrive.goneFolder == a.folder
	if !paused {
		s.gdrive.goneFolder = "" // another folder was set
	}
	s.gdrive.mu.Unlock()
	if paused {
		return a, false, nil // until another folder is set
	}
	return a, true, nil
}

// driveNoBackoff reports whether a failure recorded with msg is no reason
// to wait before the next try: the server stopped, the connection was
// revoked or disconnected (the worker idles until reconnected) or the chosen
// folder is gone (the worker pauses until another one is set).
func driveNoBackoff(msg string) bool {
	return msg == errGDInterrupted || msg == errGDRevoked || msg == errGDDisconnected || msg == errGDFolderGone
}

// driveDue reports whether a production with drive.json st may be tried
// now: not waiting out a failed run. A state left "uploading" (the server
// was killed mid-run; an active run is caught by claimDrive) is due at once.
// A failure the worker did not schedule (a manual run: nextTry unset or
// older than the run) waits its delay from the run's end.
func driveDue(st driveState) bool {
	if st.State != "failed" || driveNoBackoff(st.Error) {
		return true
	}
	next := st.NextTry
	if next.Before(st.FinishedAt) {
		next = st.FinishedAt.Add(driveRetryDelay(st.Attempts))
	}
	return !driveNow().Before(next)
}

// driveRetryDelay is the wait after the attempts-th failed run in a row.
func driveRetryDelay(attempts int) time.Duration {
	i := min(max(attempts-1, 0), len(driveRetryDelays)-1)
	return driveRetryDelays[i]
}

// driveEligible reports whether the worker should archive p: done, not in
// the skip list, still holding media, not waiting out a failure and with no
// YouTube upload queued or running (that would only be refused). The cheap
// checks come first; an unreadable drive.json does not stop it (the run
// starts over).
func (s *Server) driveEligible(ctx context.Context, p store.Production, skip []string) bool {
	if p.Status != "done" || p.Dir == "" || slices.Contains(skip, p.ID) || !hasLocalMedia(p.Dir) {
		return false
	}
	if st, _, err := readDriveState(p.Dir); err == nil && !driveDue(st) {
		return false
	}
	busy, err := s.youtubeActive(ctx, p.ID)
	return err == nil && !busy
}

// sweepDrive archives, one at a time, the productions eligible for an
// automatic upload. It does nothing unless gdrive.auto is on, Drive is
// connected and a usable folder is set, and it checks that again before
// each run (the owner may turn it off; a revoked token clears the
// connection; a gone folder pauses it).
func (s *Server) sweepDrive(ctx context.Context) {
	if s.cfg.Drive == nil || s.cfg.Secrets == nil {
		return
	}
	ready := func() (driveAuto, bool) {
		a, ok, err := s.driveAutoReady(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("openace: automatic Drive uploads: %v", err)
		}
		return a, ok
	}
	a, ok := ready()
	if !ok {
		return
	}
	list, err := s.cfg.Store.ListProductions(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("openace: automatic Drive uploads: list productions: %v", err)
		}
		return
	}
	for _, p := range list {
		if ctx.Err() != nil {
			return
		}
		if !s.driveEligible(ctx, p, a.skip) {
			continue
		}
		if a, ok = ready(); !ok {
			return
		}
		s.sweepArchive(ctx, p.ID, a)
	}
}

// sweepArchive runs one automatic archive of production id, unless a run
// for it is active or it stopped being eligible, and schedules the next try
// after a recorded failure. A refusal (nothing recorded), a run stopped by
// Close and a failure that is no reason to wait leave the schedule alone; a
// gone folder pauses the worker.
func (s *Server) sweepArchive(ctx context.Context, id string, a driveAuto) {
	pr, ok := s.claimDrive(id)
	if !ok {
		return
	}
	defer s.releaseDrive(id)
	// Read everything again under the claim: the listing may be stale, and
	// a manual run may have just ended.
	p, err := s.cfg.Store.GetProduction(ctx, id)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) && ctx.Err() == nil {
			log.Printf("openace: automatic Drive uploads: read production %s: %v", id, err)
		}
		return
	}
	if p.Status != "done" || p.Dir == "" || slices.Contains(a.skip, p.ID) {
		return
	}
	before, _, err := readDriveState(p.Dir)
	if err != nil {
		before = driveState{}
	}
	if !hasLocalMedia(p.Dir) || !driveDue(before) {
		return
	}
	if err := s.runArchive(ctx, p, pr); err == nil || ctx.Err() != nil {
		return
	}
	after, ok, err := readDriveState(p.Dir)
	if err != nil || !ok || after.State != "failed" || after.Attempts <= before.Attempts {
		return // refused at step 1, or the outcome could not be recorded
	}
	if after.Error == errGDFolderGone {
		s.gdrive.mu.Lock()
		s.gdrive.goneFolder = a.folder
		s.gdrive.mu.Unlock()
	}
	if driveNoBackoff(after.Error) {
		return
	}
	end := after.FinishedAt
	if end.IsZero() {
		end = driveNow()
	}
	after.NextTry = end.Add(driveRetryDelay(after.Attempts))
	if err := driveSaveState(p.Dir, after); err != nil {
		log.Printf("openace: write drive.json of %s: %v", p.ID, err)
	}
}
