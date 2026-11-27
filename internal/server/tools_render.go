package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openace/internal/pipeline"
	"openace/internal/render"
	"openace/internal/store"
)

// Time limits per render action, counted from before waiting for the
// render slot; vars so tests can shorten them.
var (
	renderVideoTimeout  = 900 * time.Second
	renderStillTimeout  = 120 * time.Second
	renderFramesTimeout = 180 * time.Second
	// renderWatchEvery is how often a running render checks that its task
	// was not stopped or retried meanwhile.
	renderWatchEvery = time.Second
	// renderProgressEvery is the least time between two taskProgress
	// events of one render.
	renderProgressEvery = 500 * time.Millisecond
)

const (
	maxRenderProps    = 64 << 10
	defaultFrameCount = 6
	maxFrameCount     = 12
	// framesScale is the size frames of a composition are rendered at.
	framesScale = 0.25
)

var compositionRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

func init() {
	agentTools["render-video"] = (*Server).agentRenderVideo
	agentTools["render-still"] = (*Server).agentRenderStill
	agentTools["render-frames"] = (*Server).agentRenderFrames
	agentTools["render-probe"] = (*Server).agentRenderProbe
}

// probeTimeout bounds one ffprobe run of render-probe.
var probeTimeout = 30 * time.Second

// notReadyErr is Remotion missing, answered as a conflict (409).
type notReadyErr struct{}

func (notReadyErr) Error() string { return render.ErrNotReady.Error() }
func (notReadyErr) Unwrap() error { return pipeline.ErrConflict }

type probeResult struct {
	Seconds    float64 `json:"seconds"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	FPS        float64 `json:"fps"`
	VideoCodec string  `json:"videoCodec"`
	AudioCodec string  `json:"audioCodec"`
	HasAudio   bool    `json:"hasAudio"`
}

// agentRenderProbe reports duration, size, fps and codecs of a media file in
// the production, for the Reviewer's technical check.
func (s *Server) agentRenderProbe(w http.ResponseWriter, r *http.Request, b agentBody) {
	var in renderRequest
	if err := json.Unmarshal(b.Raw, &in); err != nil {
		s.agentDone(w, badInput{"invalid JSON"}, nil)
		return
	}
	_, p, err := s.agentToolTask(r.Context(), b, "render", "review-rubric", "remotion-composition")
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	if strings.TrimSpace(in.In) == "" {
		s.agentDone(w, badInput{"in is required"}, nil)
		return
	}
	abs, err := inputFile(p, strings.TrimSpace(in.In))
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	m := s.cfg.Render
	if m == nil || m.Ready() != nil {
		s.agentDone(w, notReadyErr{}, nil)
		return
	}
	dctx, cancel := s.detachedToolContext(r)
	defer cancel()
	dctx, cancelT := context.WithTimeout(dctx, probeTimeout)
	defer cancelT()
	pr, err := m.Probe(dctx, abs)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			s.agentDone(w, err, nil)
		} else {
			s.agentDone(w, badInput{"the media file could not be read"}, nil)
		}
		return
	}
	s.agentDone(w, nil, probeResult{Seconds: pr.Seconds, Width: pr.Width, Height: pr.Height, FPS: pr.FPS,
		VideoCodec: pr.VideoCodec, AudioCodec: pr.AudioCodec, HasAudio: pr.AudioCodec != ""})
}

// renderRequest is the body of `openace render ...`, beside the session fields.
type renderRequest struct {
	Composition string          `json:"composition"`
	Out         string          `json:"out"`
	Props       json.RawMessage `json:"props"`
	Frame       *int            `json:"frame"`
	In          string          `json:"in"`
	At          []float64       `json:"at"`
	Count       *int            `json:"count"`
}

// agentRender is the shared front of the render actions: it decodes the
// body, checks the role, and runs do on a context free of the request's
// cancel.
func (s *Server) agentRender(w http.ResponseWriter, r *http.Request, b agentBody, anyOf []string,
	do func(s *Server, ctx context.Context, t store.Task, p store.Production, in renderRequest) (any, error)) {
	var in renderRequest
	if err := json.Unmarshal(b.Raw, &in); err != nil {
		s.agentDone(w, badInput{"invalid JSON"}, nil)
		return
	}
	t, p, err := s.agentToolTask(r.Context(), b, "render", anyOf...)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	dctx, cancel := s.detachedToolContext(r)
	defer cancel()
	res, err := do(s, dctx, t, p, in)
	s.agentDone(w, err, res)
}

func (s *Server) agentRenderVideo(w http.ResponseWriter, r *http.Request, b agentBody) {
	s.agentRender(w, r, b, []string{"remotion-composition"}, (*Server).renderVideo)
}

func (s *Server) agentRenderStill(w http.ResponseWriter, r *http.Request, b agentBody) {
	s.agentRender(w, r, b, []string{"remotion-composition"}, (*Server).renderStill)
}

func (s *Server) agentRenderFrames(w http.ResponseWriter, r *http.Request, b agentBody) {
	s.agentRender(w, r, b, []string{"remotion-composition", "review-rubric"}, (*Server).renderFrames)
}

type videoResult struct {
	Out     string  `json:"out"`
	Seconds float64 `json:"seconds"`
	Width   int     `json:"width"`
	Height  int     `json:"height"`
	FPS     float64 `json:"fps"`
}

func (s *Server) renderVideo(ctx context.Context, t store.Task, p store.Production, in renderRequest) (any, error) {
	comp, err := renderComposition(in.Composition, "Main")
	if err != nil {
		return nil, err
	}
	outAbs, outRel, err := renderOut(p, in.Out, "renders/video.mp4", ".mp4")
	if err != nil {
		return nil, err
	}
	props, err := renderProps(in.Props)
	if err != nil {
		return nil, err
	}
	var res videoResult
	err = s.withRender(ctx, t, p, renderVideoTimeout, func(rctx context.Context, m *render.Manager, tmp string, prog *renderProgress) error {
		if err := prepareRender(m, p); err != nil {
			return err
		}
		file := filepath.Join(tmp, "video.mp4")
		if _, err := m.Run(rctx, p.Dir, render.Request{Mode: "video", Composition: comp, Out: file, InputProps: props, TmpDir: tmp, GPU: s.renderGPU(ctx)}, prog.report); err != nil {
			return err
		}
		probe, err := m.Probe(rctx, file)
		if err != nil {
			return engineErr(err)
		}
		clean, err := s.placeRender(ctx, t, p, file, outRel, outAbs, "video")
		if err != nil {
			return err
		}
		res = videoResult{Out: clean, Seconds: probe.Seconds, Width: probe.Width, Height: probe.Height, FPS: probe.FPS}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

type stillResult struct {
	Out    string `json:"out"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func (s *Server) renderStill(ctx context.Context, t store.Task, p store.Production, in renderRequest) (any, error) {
	if strings.TrimSpace(in.Composition) == "" {
		return nil, badInput{"composition is required"}
	}
	comp, err := renderComposition(in.Composition, "")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Out) == "" {
		return nil, badInput{"out is required"}
	}
	outAbs, outRel, err := renderOut(p, in.Out, "", ".png")
	if err != nil {
		return nil, err
	}
	frame := 0
	if in.Frame != nil {
		frame = *in.Frame
	}
	if frame < 0 {
		return nil, badInput{"frame must not be negative"}
	}
	props, err := renderProps(in.Props)
	if err != nil {
		return nil, err
	}
	var res stillResult
	err = s.withRender(ctx, t, p, renderStillTimeout, func(rctx context.Context, m *render.Manager, tmp string, prog *renderProgress) error {
		if err := prepareRender(m, p); err != nil {
			return err
		}
		file := filepath.Join(tmp, "still.png")
		r, err := m.Run(rctx, p.Dir, render.Request{Mode: "still", Composition: comp, Out: file, Frame: frame, InputProps: props, TmpDir: tmp, GPU: s.renderGPU(ctx)}, prog.report)
		if err != nil {
			return err
		}
		clean, err := s.placeRender(ctx, t, p, file, outRel, outAbs, "image")
		if err != nil {
			return err
		}
		res = stillResult{Out: clean, Width: r.Width, Height: r.Height}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

type framesResult struct {
	Out string    `json:"out"`
	At  []float64 `json:"at"`
}

// renderFrames makes a contact sheet: frames of an MP4 in the production
// (in), or of a composition rendered small. Without at, count frames are
// spread evenly over the duration, each in the middle of its share.
func (s *Server) renderFrames(ctx context.Context, t store.Task, p store.Production, in renderRequest) (any, error) {
	inRel := strings.TrimSpace(in.In)
	if inRel != "" && strings.TrimSpace(in.Composition) != "" {
		return nil, badInput{"in and composition cannot be used together"}
	}
	if len(in.At) > 0 && in.Count != nil {
		return nil, badInput{"at and count cannot be used together"}
	}
	count := defaultFrameCount
	if in.Count != nil {
		count = *in.Count
	}
	if len(in.At) > 0 {
		count = len(in.At)
	}
	if count < 1 || count > maxFrameCount {
		return nil, badInput{"the number of frames must be 1 to 12"}
	}
	for _, a := range in.At {
		if a < 0 || math.IsNaN(a) || math.IsInf(a, 0) {
			return nil, badInput{"at must be a non-negative number of seconds"}
		}
	}
	var inAbs, comp string
	var err error
	if inRel != "" {
		if strings.ToLower(filepath.Ext(inRel)) != ".mp4" {
			return nil, badInput{"in must be an .mp4 file"}
		}
		if inAbs, err = inputFile(p, inRel); err != nil {
			return nil, err
		}
	} else if comp, err = renderComposition(in.Composition, "Main"); err != nil {
		return nil, err
	}
	outAbs, outRel, err := renderOut(p, in.Out, "renders/contact.png", ".png")
	if err != nil {
		return nil, err
	}
	var res framesResult
	err = s.withRender(ctx, t, p, renderFramesTimeout, func(rctx context.Context, m *render.Manager, tmp string, prog *renderProgress) error {
		var pngs []string
		var at []float64
		var err error
		if inAbs != "" {
			pngs, at, err = videoFrames(rctx, m, inAbs, in.At, count, tmp)
		} else {
			pngs, at, err = compositionFrames(rctx, m, p, comp, in.At, count, tmp, prog, s.renderGPU(ctx))
		}
		if err != nil {
			return err
		}
		sheet, err := render.ContactSheet(pngs, int(math.Ceil(math.Sqrt(float64(len(pngs))))))
		if err != nil {
			return toolFailed{"contact sheet failed: " + err.Error()}
		}
		if err := s.toolStillCurrent(ctx, t); err != nil {
			return err
		}
		if err := writeImageOut(p, outRel, outAbs, sheet); err != nil {
			return err
		}
		if err := s.toolStillCurrent(ctx, t); err != nil {
			return err
		}
		clean := filepath.ToSlash(filepath.Clean(outRel))
		if _, err := s.recordArtifact(ctx, t, clean, "image", "tool:render"); err != nil {
			return err
		}
		res = framesResult{Out: clean, At: at}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// videoFrames takes frames of the MP4 at abs at the given seconds, or count
// of them spread over its duration.
func videoFrames(ctx context.Context, m *render.Manager, abs string, at []float64, count int, tmp string) ([]string, []float64, error) {
	probe, err := m.Probe(ctx, abs)
	if err != nil {
		return nil, nil, engineErr(err)
	}
	dur := probe.Seconds
	if dur <= 0 {
		return nil, nil, toolFailed{"the video duration is unreadable"}
	}
	if len(at) == 0 {
		at = make([]float64, count)
		for i := range at {
			at[i] = math.Round(dur*float64(2*i+1)/float64(2*count)*1000) / 1000
		}
	}
	for _, a := range at {
		if a >= dur {
			return nil, nil, badInput{fmt.Sprintf("second %s is past the video's duration (%s seconds)", fmtSec(a), fmtSec(dur))}
		}
	}
	pngs, err := m.VideoFrames(ctx, abs, at, filepath.Join(tmp, "frames"))
	if err != nil {
		return nil, nil, engineErr(err)
	}
	return pngs, at, nil
}

// compositionFrames renders frames of comp at framesScale. Frame numbers
// need the composition's fps and length, which only a render reports: a
// first render of frame 0 learns them, a second renders the frames asked
// for (skipped when that is frame 0 alone).
func compositionFrames(ctx context.Context, m *render.Manager, p store.Production, comp string, at []float64, count int, tmp string, prog *renderProgress, gpu bool) ([]string, []float64, error) {
	if err := prepareRender(m, p); err != nil {
		return nil, nil, err
	}
	first := filepath.Join(tmp, "first")
	if err := os.Mkdir(first, 0o755); err != nil {
		return nil, nil, err
	}
	r, err := m.Run(ctx, p.Dir, render.Request{Mode: "stills", Composition: comp, OutDir: first, Frames: []int{0}, Scale: framesScale, TmpDir: tmp, GPU: gpu}, prog.report)
	if err != nil {
		return nil, nil, err
	}
	if r.FPS <= 0 || r.DurationInFrames <= 0 || len(r.Files) != 1 {
		return nil, nil, toolFailed{"the render did not report the composition's fps and duration"}
	}
	fps, total := float64(r.FPS), r.DurationInFrames
	frames := make([]int, count)
	for i := range frames {
		if len(at) > 0 {
			frames[i] = int(math.Round(at[i] * fps))
			if frames[i] >= total {
				return nil, nil, badInput{fmt.Sprintf("second %s is past the composition's duration (%s seconds)", fmtSec(at[i]), fmtSec(float64(total)/fps))}
			}
		} else {
			frames[i] = total * (2*i + 1) / (2 * count)
		}
	}
	secs := make([]float64, count)
	for i, f := range frames {
		secs[i] = math.Round(float64(f)/fps*1000) / 1000
	}
	if slices.Equal(frames, []int{0}) {
		return r.Files, secs, nil
	}
	all := filepath.Join(tmp, "frames")
	if err := os.Mkdir(all, 0o755); err != nil {
		return nil, nil, err
	}
	r, err = m.Run(ctx, p.Dir, render.Request{Mode: "stills", Composition: comp, OutDir: all, Frames: frames, Scale: framesScale, TmpDir: tmp, GPU: gpu}, prog.report)
	if err != nil {
		return nil, nil, err
	}
	if len(r.Files) != len(frames) {
		return nil, nil, toolFailed{"the render did not produce all the frames"}
	}
	return r.Files, secs, nil
}

func fmtSec(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// withRender runs fn holding the server's one render slot, under limit
// counted from now (waiting for the slot included), with a temporary folder
// inside the production that is removed afterwards. A task stopped or
// retried meanwhile cancels fn; its error then becomes that conflict.
func (s *Server) withRender(ctx context.Context, t store.Task, p store.Production, limit time.Duration,
	fn func(rctx context.Context, m *render.Manager, tmp string, prog *renderProgress) error) error {
	m := s.cfg.Render
	if m == nil {
		return badInput{render.ErrNotReady.Error()}
	}
	// Queued or running, a render keeps setup from reinstalling the
	// node_modules under it; a setup running keeps renders out.
	s.setupMu.Lock()
	if s.setupRunning {
		s.setupMu.Unlock()
		return badInput{errRenderDuringSetup}
	}
	if s.nodeInstalling {
		s.setupMu.Unlock()
		return badInput{errRenderDuringNode}
	}
	if !s.beginProcLocked() {
		s.setupMu.Unlock()
		return toolFailed{errClosing}
	}
	s.renderBusy++
	s.setupMu.Unlock()
	defer func() {
		s.setupMu.Lock()
		s.renderBusy--
		s.setupMu.Unlock()
		s.procs.Done()
	}()
	if err := m.Ready(); err != nil {
		return badInput{err.Error()}
	}
	rctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	rctx, stop := s.cancelWhenStale(rctx, t)
	defer stop()
	select {
	case s.renderSlot <- struct{}{}:
	case <-rctx.Done():
		return s.renderErr(ctx, t, rctx.Err())
	}
	defer func() { <-s.renderSlot }()
	if err := m.Ready(); err != nil {
		return badInput{err.Error()}
	}
	tmp, err := os.MkdirTemp(p.Dir, ".openace-render-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	prog := &renderProgress{s: s, task: t.ID}
	defer prog.finish()
	if err := fn(rctx, m, tmp, prog); err != nil {
		return s.renderErr(ctx, t, err)
	}
	return nil
}

// cancelWhenStale is ctx, cancelled once t's task is no longer the same
// running attempt, so a stopped task frees the render slot at once.
func (s *Server) cancelWhenStale(ctx context.Context, t store.Task) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	every := renderWatchEvery
	go func() {
		tick := time.NewTicker(every)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if errors.Is(s.toolStillCurrent(ctx, t), pipeline.ErrConflict) {
					cancel()
					return
				}
			}
		}
	}()
	return ctx, cancel
}

// renderErr maps an error of the render path for agentDone: a cancelled or
// timed-out render is the task's conflict when it was stopped, else a
// timeout; a failed render is the tool's failure.
func (s *Server) renderErr(ctx context.Context, t store.Task, err error) error {
	var re render.RenderError
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		if cerr := s.toolStillCurrent(ctx, t); cerr != nil {
			return cerr
		}
		return errToolTimeout
	case errors.As(err, &re):
		return toolFailed{re.Msg}
	case errors.Is(err, render.ErrNoNode):
		return badInput{err.Error()}
	}
	return err
}

// engineErr maps a failed ffprobe, ffmpeg or contact sheet: context errors
// pass through to renderErr, anything else is the tool's failure.
func engineErr(err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return err
	}
	return toolFailed{err.Error()}
}

// prepareRender makes sure the production's remotion project exists (never
// overwriting the Composer's edits) and copies its media into public.
func prepareRender(m *render.Manager, p store.Production) error {
	if err := m.PrepareProduction(p.Dir); err != nil {
		return badInput{"the production's remotion folder could not be prepared: " + err.Error()}
	}
	if err := render.SyncPublic(p.Dir); err != nil {
		return badInput{"media could not be copied to remotion/public: " + err.Error()}
	}
	return nil
}

// placeRender moves the rendered file into place at rel once the task is
// still current, then registers it as an artifact. Every step goes through
// an os.Root on the production, so no symlink leads outside it.
func (s *Server) placeRender(ctx context.Context, t store.Task, p store.Production, file, rel, outAbs, kind string) (string, error) {
	if err := s.toolStillCurrent(ctx, t); err != nil {
		return "", err
	}
	if again, err := store.SafeJoin(p.Dir, rel); err != nil || again != outAbs {
		return "", errOutputMoved
	}
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	clean := filepath.Clean(rel)
	if err := root.MkdirAll(filepath.Dir(clean), 0o755); err != nil {
		return "", errOutputMoved
	}
	if fi, err := root.Lstat(clean); err == nil && !fi.Mode().IsRegular() {
		return "", errOutputMoved
	}
	src, err := filepath.Rel(p.Dir, file)
	if err != nil {
		return "", err
	}
	if err := root.Rename(src, clean); err != nil {
		return "", err
	}
	if err := s.toolStillCurrent(ctx, t); err != nil {
		return "", err
	}
	slash := filepath.ToSlash(clean)
	if _, err := s.recordArtifact(ctx, t, slash, kind, "tool:render"); err != nil {
		return "", err
	}
	return slash, nil
}

// renderComposition checks a composition ID; "" becomes def.
func renderComposition(id, def string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		id = def
	}
	if !compositionRe.MatchString(id) {
		return "", badInput{"composition must be letters, digits, or hyphens (max 64 characters)"}
	}
	return id, nil
}

// renderOut checks rel ("" becomes def) as an output inside p with
// extension ext, creating nothing: its absolute path and rel cleaned.
func renderOut(p store.Production, rel, def, ext string) (string, string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		rel = def
	}
	if slices.Contains(strings.Split(filepath.ToSlash(rel), "/"), "..") {
		return "", "", badInput{"path leaves the production folder"}
	}
	if strings.ToLower(filepath.Ext(rel)) != ext {
		return "", "", badInput{"out must end in " + ext}
	}
	abs, _, err := outputPath(p, rel)
	if err != nil {
		return "", "", err
	}
	return abs, filepath.Clean(rel), nil
}

// renderProps checks props: absent, or a JSON object of at most 64 KiB.
func renderProps(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	if len(raw) > maxRenderProps {
		return nil, badInput{"props are too large (max 64 KiB)"}
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, badInput{"props must be a JSON object"}
	}
	return raw, nil
}

// taskProgressJSON is a taskProgress event: a tool's progress on a task's
// card. It is never stored.
type taskProgressJSON struct {
	TaskID  string `json:"taskId"`
	Tool    string `json:"tool"`
	Stage   string `json:"stage"`
	Percent int    `json:"percent"`
}

// renderProgress publishes one render's progress, at most once per
// renderProgressEvery and below 100 until finish, whose 100 tells the card
// the render is over.
type renderProgress struct {
	s     *Server
	task  string
	mu    sync.Mutex
	last  time.Time
	stage string
}

func (p *renderProgress) report(pr render.Progress) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stage = pr.Stage
	if !p.last.IsZero() && time.Since(p.last) < renderProgressEvery {
		return
	}
	p.last = time.Now()
	p.s.events.publish("taskProgress", taskProgressJSON{TaskID: p.task, Tool: "render", Stage: pr.Stage, Percent: min(pr.Percent, 99)})
}

func (p *renderProgress) finish() {
	p.mu.Lock()
	defer p.mu.Unlock()
	stage := p.stage
	if stage == "" {
		stage = "rendering"
	}
	p.s.events.publish("taskProgress", taskProgressJSON{TaskID: p.task, Tool: "render", Stage: stage, Percent: 100})
}
