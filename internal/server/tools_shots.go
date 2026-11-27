package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"openace/internal/store"
	"openace/internal/visual"
)

// shotsTimeout bounds the whole shots action, counted from before waiting
// for a slot; a var so tests can shorten it.
var shotsTimeout = 900 * time.Second

const (
	shotsMinThreshold = 0.05
	shotsMaxThreshold = 0.9

	errShotsThreshold = "threshold must be 0.05 to 0.9"
)

func init() {
	agentTools["shots"] = (*Server).agentShots
}

type shotsRequest struct {
	In        string  `json:"in"`
	Threshold float64 `json:"threshold"`
}

type agentShotsResult struct {
	Dir      string   `json:"dir"`
	Count    int      `json:"count"`
	Overview []string `json:"overview"`
	File     string   `json:"file"`
}

// agentShots serves `openace shots`: a video in the production cut into
// shots, with key frames and an overview, for the reference breakdown.
func (s *Server) agentShots(w http.ResponseWriter, r *http.Request, b agentBody) {
	var in shotsRequest
	if err := json.Unmarshal(b.Raw, &in); err != nil {
		s.agentDone(w, badInput{"invalid JSON"}, nil)
		return
	}
	t, p, err := s.agentToolTask(r.Context(), b, "shots", skillVisual)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	dctx, cancel := s.detachedToolContext(r)
	defer cancel()
	res, err := s.runShots(dctx, t, p, in)
	s.agentDone(w, err, res)
}

func (s *Server) runShots(ctx context.Context, t store.Task, p store.Production, in shotsRequest) (any, error) {
	th := in.Threshold
	if th == 0 {
		th = visual.DefaultThreshold
	}
	if th < shotsMinThreshold || th > shotsMaxThreshold {
		return nil, badInput{errShotsThreshold}
	}
	abs, err := inputFile(p, in.In)
	if err != nil {
		return nil, err
	}
	clean := filepath.Clean(in.In)
	if !framesExts[strings.ToLower(strings.TrimPrefix(filepath.Ext(clean), "."))] {
		return nil, badInput{errFramesExt}
	}
	name := filepath.Base(filepath.Dir(clean))
	if name == "." || name == string(filepath.Separator) {
		return nil, badInput{errFramesDir}
	}
	ffDir := ""
	if s.cfg.Fetch != nil {
		ffDir, _ = s.cfg.Fetch.FFmpegDir()
	}
	if ffDir == "" {
		return nil, badInput{errFramesNoFF}
	}
	lctx, cancel := context.WithTimeout(ctx, shotsTimeout)
	defer cancel()
	lctx, stop := s.cancelWhenStale(lctx, t)
	defer stop()
	release, err := s.acquireFetchSlot(lctx)
	if err != nil {
		return nil, s.fetchErr(ctx, t, err)
	}
	defer release()
	res, err := s.shotsInto(ctx, lctx, t, p, abs, filepath.ToSlash(clean), ffDir, name, th)
	if err != nil {
		return nil, s.fetchErr(ctx, t, ffmpegErr(err))
	}
	return res, nil
}

// shotsInto cuts the video in a temporary folder under lctx, then replaces
// analysis/shots/<name> with it under ctx.
func (s *Server) shotsInto(ctx, lctx context.Context, t store.Task, p store.Production, abs, rel, ffDir, name string, th float64) (any, error) {
	prog := &fetchProgress{s: s, task: t.ID, tool: "shots"}
	defer prog.end()
	prog.start("shots")

	parent := filepath.Join("analysis", "shots")
	if err := mkdirInProduction(p, parent); err != nil {
		return nil, err
	}
	tmpRel, tmpAbs, err := transcribeTemp(p, parent)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpAbs)

	res, err := visual.Run(lctx, ffDir, abs, tmpAbs, th)
	if err != nil {
		return nil, err
	}
	res.Video = rel
	if err := visual.WriteJSON(tmpAbs, res); err != nil {
		return nil, err
	}
	prog.done()

	if err := s.toolStillCurrent(ctx, t); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dst := filepath.Join(parent, name)
	// The old shots move aside first, so a failed rename loses nothing.
	old := dst + ".old"
	if err := root.RemoveAll(old); err != nil {
		return nil, err
	}
	hadOld := true
	if err := root.Rename(dst, old); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, badInput{"the old shots folder could not be replaced: " + filepath.ToSlash(dst)}
		}
		hadOld = false
	}
	if err := root.Rename(tmpRel, dst); err != nil {
		if hadOld {
			_ = root.Rename(old, dst)
		}
		return nil, err
	}
	if hadOld {
		_ = root.RemoveAll(old)
	}
	d := filepath.ToSlash(dst)
	overview := make([]string, len(res.Overview))
	for i, o := range res.Overview {
		overview[i] = d + "/" + o
	}
	return agentShotsResult{Dir: d, Count: len(res.Shots), Overview: overview, File: d + "/shots.json"}, nil
}
