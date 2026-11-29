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
	"openace/internal/tools/fetch"
)

// framesTimeout bounds the whole frames action, counted from before
// waiting for a slot; a var so tests can shorten it.
var framesTimeout = 300 * time.Second

const (
	framesDefault = 8
	framesMax     = 24

	errFramesCount = "count must be 1 to 24"
	errFramesExt   = "the file must have the extension mp4, mov, or webm"
	errFramesDir   = "the video must be inside a folder"
	errFramesNoFF  = "ffmpeg is not installed; install it on the Video tools page"
)

var framesExts = map[string]bool{"mp4": true, "mov": true, "webm": true}

func init() {
	agentTools["frames"] = (*Server).agentFrames
}

type framesRequest struct {
	In    string `json:"in"`
	Count int    `json:"count"`
}

type agentFramesResult struct {
	Dir   string   `json:"dir"`
	Files []string `json:"files"`
}

// agentFrames serves `openace frames`: JPEG frames of a video in the
// production, for visual style analysis.
func (s *Server) agentFrames(w http.ResponseWriter, r *http.Request, b agentBody) {
	var in framesRequest
	if err := json.Unmarshal(b.Raw, &in); err != nil {
		s.agentDone(w, badInput{"invalid JSON"}, nil)
		return
	}
	t, p, err := s.agentToolTask(r.Context(), b, "frames", skillVisual)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	dctx, cancel := s.detachedToolContext(r)
	defer cancel()
	res, err := s.runFrames(dctx, t, p, in)
	s.agentDone(w, err, res)
}

func (s *Server) runFrames(ctx context.Context, t store.Task, p store.Production, in framesRequest) (any, error) {
	count := in.Count
	if count == 0 {
		count = framesDefault
	}
	if count < 1 || count > framesMax {
		return nil, badInput{errFramesCount}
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
	lctx, cancel := context.WithTimeout(ctx, framesTimeout)
	defer cancel()
	lctx, stop := s.cancelWhenStale(lctx, t)
	defer stop()
	release, err := s.acquireFetchSlot(lctx)
	if err != nil {
		return nil, s.fetchErr(ctx, t, err)
	}
	defer release()
	res, err := s.framesInto(ctx, lctx, t, p, abs, ffDir, name, count)
	if err != nil {
		return nil, s.fetchErr(ctx, t, ffmpegErr(err))
	}
	return res, nil
}

// framesInto makes the frames in a temporary folder under lctx, then
// replaces analysis/frames/<name> with it under ctx.
func (s *Server) framesInto(ctx, lctx context.Context, t store.Task, p store.Production, abs, ffDir, name string, count int) (any, error) {
	prog := &fetchProgress{s: s, task: t.ID, tool: "frames"}
	defer prog.end()
	prog.start("frames")

	sec, err := fetch.Probe(lctx, ffDir, abs)
	if err != nil {
		return nil, err
	}
	parent := filepath.Join("analysis", "frames")
	if err := mkdirInProduction(p, parent); err != nil {
		return nil, err
	}
	tmpRel, tmpAbs, err := transcribeTemp(p, parent)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpAbs)

	at := make([]float64, count)
	for i := range at {
		at[i] = (float64(i) + 0.5) * sec / float64(count)
	}
	if _, err := fetch.FramesAt(lctx, ffDir, abs, tmpAbs, at, 1); err != nil {
		return nil, err
	}
	if extra := min(count, framesMax-count); extra > 0 {
		if _, err := fetch.SceneFrames(lctx, ffDir, abs, tmpAbs, extra, count+1); err != nil {
			return nil, err
		}
	}
	ents, err := os.ReadDir(tmpAbs)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range ents {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".jpg") {
			names = append(names, e.Name())
		}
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
	// The old frames move aside first, so a failed rename loses nothing.
	old := dst + ".lama" // swap folder; name kept from before the English pass
	if err := root.RemoveAll(old); err != nil {
		return nil, err
	}
	hadOld := true
	if err := root.Rename(dst, old); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, badInput{"the old frames folder could not be replaced: " + filepath.ToSlash(dst)}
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
	files := make([]string, len(names))
	for i, n := range names {
		files[i] = filepath.ToSlash(filepath.Join(dst, n))
	}
	return agentFramesResult{Dir: filepath.ToSlash(dst), Files: files}, nil
}

// mkdirInProduction makes dir (and its parents) in p through an os.Root, so
// no symlink leads it outside the production.
func mkdirInProduction(p store.Production, dir string) error {
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(dir, 0o755); err != nil {
		return badInput{"the output folder could not be created: " + filepath.ToSlash(dir)}
	}
	return nil
}
