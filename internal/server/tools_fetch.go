package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"openace/internal/store"
	"openace/internal/tools/fetch"
	"openace/internal/tools/stt"
)

// Time limits of a fetch; vars so tests can shorten them. fetchTimeout
// bounds the whole action, counted from before waiting for a slot; the
// others bound one step each.
var (
	fetchTimeout         = 900 * time.Second
	fetchMetaTimeout     = 60 * time.Second
	fetchCaptionsTimeout = 120 * time.Second
	fetchSTTTimeout      = 420 * time.Second
	fetchVideoTimeout    = 600 * time.Second
)

const (
	// fetchSlotCount is how many fetch (and transcribe) calls may run at
	// once server-wide.
	fetchSlotCount = 2
	// fetchMaxSeconds is the longest video whose video or audio is
	// downloaded.
	fetchMaxSeconds = 1200

	errNoYtDlp      = "yt-dlp is not installed; install it on the Video tools page"
	errFetchTooLong = "the video is longer than 20 minutes; fetch only meta and subtitles"
	errNoSTTKey     = "this video has no subtitles and the Gemini key is not set for transcription"
	errBadLang      = "invalid language code"
)

// langRe is the shape of a language code (id, en, pt-BR, zh-Hans).
var langRe = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8}){0,3}$`)

func init() {
	agentTools["fetch"] = (*Server).agentFetch
}

// fetchRequest is the body of `openace fetch`, beside the session fields.
type fetchRequest struct {
	URL        string `json:"url"`
	Meta       bool   `json:"meta"`
	Transcript bool   `json:"transcript"`
	Video      bool   `json:"video"`
	Lang       string `json:"lang"`
}

type fetchResult struct {
	Dir        string   `json:"dir"`
	Title      string   `json:"title"`
	Creator    string   `json:"creator"`
	Duration   float64  `json:"duration"`
	Transcript string   `json:"transcript"`
	Language   string   `json:"language"`
	Files      []string `json:"files"`
}

// fetchFile is a file a fetch made in its temporary folder.
type fetchFile struct{ name, kind string }

// agentFetch serves `openace fetch`: a reference video's metadata,
// transcript and video into source/<platform>-<id>/.
func (s *Server) agentFetch(w http.ResponseWriter, r *http.Request, b agentBody) {
	var in fetchRequest
	if err := json.Unmarshal(b.Raw, &in); err != nil {
		s.agentDone(w, badInput{"invalid JSON"}, nil)
		return
	}
	t, p, err := s.agentToolTask(r.Context(), b, "fetch", "content-blueprint", "copywriting-format", "visual-style-analysis")
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	dctx, cancel := s.detachedToolContext(r)
	defer cancel()
	res, err := s.runFetch(dctx, t, p, in)
	s.agentDone(w, err, res)
}

func (s *Server) runFetch(ctx context.Context, t store.Task, p store.Production, in fetchRequest) (any, error) {
	url, err := fetch.AllowedURL(in.URL)
	if err != nil {
		return nil, badInput{err.Error()}
	}
	if !in.Meta && !in.Transcript && !in.Video {
		in.Meta, in.Transcript, in.Video = true, true, true
	}
	lang, err := askedLang(in.Lang)
	if err != nil {
		return nil, err
	}
	tools := s.cfg.Fetch
	if tools == nil {
		return nil, badInput{errNoYtDlp}
	}
	// The whole action's limit starts now, before the queue.
	lctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	lctx, stop := s.cancelWhenStale(lctx, t)
	defer stop()
	bin, _, _ := tools.YtDlp(lctx)
	if bin == "" {
		return nil, badInput{errNoYtDlp}
	}
	ffDir, _ := tools.FFmpegDir()
	release, err := s.acquireFetchSlot(lctx)
	if err != nil {
		return nil, s.fetchErr(ctx, t, err)
	}
	defer release()
	res, err := s.fetchInto(ctx, lctx, t, p, url, lang, in, fetch.Runner{Bin: bin, FFmpegDir: ffDir})
	if err != nil {
		return nil, s.fetchErr(ctx, t, err)
	}
	return res, nil
}

// acquireFetchSlot waits, until ctx ends, for one of the fetchSlotCount
// slots shared by fetch and transcribe, and registers the call for Close
// to wait on. release gives both back.
func (s *Server) acquireFetchSlot(ctx context.Context) (release func(), err error) {
	s.setupMu.Lock()
	if !s.beginProcLocked() {
		s.setupMu.Unlock()
		return nil, toolFailed{errClosing}
	}
	s.setupMu.Unlock()
	select {
	case s.fetchSlots <- struct{}{}:
	case <-ctx.Done():
		s.procs.Done()
		return nil, ctx.Err()
	}
	return func() {
		<-s.fetchSlots
		s.procs.Done()
	}, nil
}

// fetchInto runs the steps under lctx (the action's limit) and places the
// files under ctx: metadata, then the transcript (captions, else speech to
// text), then the video. lang is the agent's --lang ("" when none: the
// video's own language is preferred and the model detects it). A refusal
// after the metadata is known (too long, no key, no ffmpeg, a failed
// caption download with no speech to text to fall back on) still keeps
// meta.json.
func (s *Server) fetchInto(ctx, lctx context.Context, t store.Task, p store.Production, url, lang string, in fetchRequest, run fetch.Runner) (any, error) {
	prog := &fetchProgress{s: s, task: t.ID}
	defer prog.end()

	prog.start("meta")
	mctx, mcancel := context.WithTimeout(lctx, fetchMetaTimeout)
	m, _, err := run.Meta(mctx, url)
	mcancel()
	if err != nil {
		return nil, runnerErr(err)
	}
	prog.done()

	tmpRel, tmpAbs, err := fetchTemp(p)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpAbs)

	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(tmpAbs, "meta.json"), append(b, '\n'), 0o644); err != nil {
		return nil, err
	}
	files := []fetchFile{{"meta.json", "meta"}}
	folder := fetch.FolderName(m)
	src := store.ArtifactSource{URL: m.WebpageURL, Creator: m.Creator, FetchedAt: m.FetchedAt}
	if src.URL == "" {
		src.URL = url
	}
	origin := "fetch:" + fetchPlatform(m.Platform)
	place := func() ([]string, error) {
		return s.placeFetched(ctx, t, p, tmpRel, filepath.Join("source", folder), files, src, origin)
	}
	// keepMeta answers a refusal once what was fetched so far is in place.
	keepMeta := func(cause error) (any, error) {
		if _, err := place(); err != nil {
			return nil, err
		}
		return nil, cause
	}

	tooLong := m.Duration > fetchMaxSeconds
	if in.Video && tooLong {
		return keepMeta(badInput{errFetchTooLong})
	}

	transcript, language := "none", ""
	if in.Transcript {
		var segs []fetch.Segment
		var audio bool
		// capErr is a caption download that failed: speech to text is
		// tried instead when it can run, else capErr is the answer.
		var capErr error
		if key, auto, ok := fetch.PickCaption(m, lang, productionLang(p.Language)); ok {
			prog.start("captions")
			cctx, ccancel := context.WithTimeout(lctx, fetchCaptionsTimeout)
			vtt, err := run.Captions(cctx, url, key, auto, tmpAbs)
			ccancel()
			switch {
			case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
				return nil, err
			case err != nil:
				capErr = runnerErr(err)
				prog.end()
			default:
				if segs, err = readVTT(vtt); err != nil {
					return nil, toolFailed{"the subtitles are unreadable: " + err.Error()}
				}
				transcript, language = "captions", strings.TrimSuffix(key, "-orig")
				if auto {
					transcript = "auto-captions"
				}
				prog.done()
			}
		}
		if transcript == "none" {
			// refuse is the answer when speech to text cannot run: the
			// caption error if there was one, else why.
			refuse := func(why error) (any, error) {
				if capErr != nil {
					return keepMeta(capErr)
				}
				return keepMeta(why)
			}
			if tooLong {
				return refuse(badInput{errFetchTooLong})
			}
			if _, err := s.Credential(ctx, "gemini"); errors.Is(err, ErrNoCredential) {
				return refuse(badInput{errNoSTTKey})
			} else if err != nil {
				return nil, err
			}
			if run.FFmpegDir == "" {
				return refuse(badInput{fetch.ErrNoFFmpeg.Error()})
			}
			model, err := s.cfg.Store.GetSetting(ctx, "stt.model")
			if err != nil {
				return nil, err
			}
			if model = strings.TrimSpace(model); model == "" {
				model = stt.DefaultModel
			}
			prog.start("transcribe")
			sctx, scancel := context.WithTimeout(lctx, fetchSTTTimeout)
			segs, language, err = s.transcribeFetched(sctx, run, url, tmpAbs, model, lang)
			scancel()
			if err != nil {
				return nil, err
			}
			transcript, audio = "stt", true
			prog.done()
		}
		if err := fetch.WriteTranscript(tmpAbs, transcript, language, segs); err != nil {
			return nil, err
		}
		files = append(files, fetchFile{"transcript.json", "transcript"}, fetchFile{"transcript.txt", "transcript"})
		if audio {
			files = append(files, fetchFile{"audio.mp3", "audio"})
		}
	}

	if in.Video {
		prog.start("download")
		vctx, vcancel := context.WithTimeout(lctx, fetchVideoTimeout)
		path, err := run.Video(vctx, url, tmpAbs, prog.percent)
		vcancel()
		if err != nil {
			return nil, runnerErr(err)
		}
		files = append(files, fetchFile{filepath.Base(path), "video"})
		prog.done()
	}

	rels, err := place()
	if err != nil {
		return nil, err
	}
	return fetchResult{Dir: "source/" + folder, Title: m.Title, Creator: m.Creator, Duration: m.Duration,
		Transcript: transcript, Language: language, Files: rels}, nil
}

// transcribeFetched downloads the audio and has Gemini Transcribe
// transcribe it, returning the segments and the language it reports (lang
// when it reports none). lang "" lets the model detect the language. The
// Gemini accounts are tried in order; a key goes only to Gemini and its
// errors never carry it.
func (s *Server) transcribeFetched(ctx context.Context, run fetch.Runner, url, dir, model, lang string) ([]fetch.Segment, string, error) {
	audio, err := run.Audio(ctx, url, dir)
	if err != nil {
		return nil, "", runnerErr(err)
	}
	send, err := sttAudio(ctx, run.FFmpegDir, audio, dir)
	if err != nil {
		return nil, "", runnerErr(err)
	}
	var res stt.Result
	err = s.WithAccount(ctx, "gemini", useSTT, func(key string) error {
		var err error
		res, err = s.sttClient().Transcribe(ctx, key, model, lang, send)
		return err
	})
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return nil, "", cerr
		}
		return nil, "", toolFailed{err.Error()}
	}
	return fetchSegments(stt.Segments(res.Words)), sttLanguage(res, lang), nil
}

// sttAudio is the file to send for transcription: audio itself, or, when it
// is too large to send, a smaller copy made by ffmpeg in tmpDir.
func sttAudio(ctx context.Context, ffmpegDir, audio, tmpDir string) (string, error) {
	fi, err := os.Stat(audio)
	if err != nil {
		return "", err
	}
	if fi.Size() <= stt.MaxInlineAudio {
		return audio, nil
	}
	small := filepath.Join(tmpDir, ".stt-audio.mp3")
	if err := fetch.CompactAudio(ctx, ffmpegDir, audio, small); err != nil {
		return "", err
	}
	return small, nil
}

// sttLanguage is the language the transcription reported, else the one asked for.
func sttLanguage(res stt.Result, asked string) string {
	if l := strings.TrimSpace(res.Language); l != "" {
		return l
	}
	return asked
}

// fetchSegments converts the transcription's segments into transcript segments.
func fetchSegments(in []stt.Segment) []fetch.Segment {
	out := make([]fetch.Segment, 0, len(in))
	for _, sg := range in {
		out = append(out, fetch.Segment{Start: sg.Start, End: sg.End, Text: sg.Text})
	}
	return out
}

func (s *Server) sttClient() *stt.Client {
	if s.cfg.STT != nil {
		return s.cfg.STT
	}
	return &stt.Client{BaseURL: s.cfg.GeminiBaseURL}
}

func readVTT(path string) ([]fetch.Segment, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return fetch.ParseVTT(f)
}

// fetchTemp makes source/.fetch-<random>/ in p through an os.Root, so no
// symlink leads it outside the production. It returns its path relative
// to p and absolute.
func fetchTemp(p store.Production) (rel, abs string, err error) {
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return "", "", err
	}
	defer root.Close()
	if err := root.MkdirAll("source", 0o755); err != nil {
		return "", "", badInput{"the source folder could not be created: " + err.Error()}
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", err
	}
	rel = filepath.Join("source", ".fetch-"+hex.EncodeToString(b[:]))
	if err := root.Mkdir(rel, 0o700); err != nil {
		return "", "", err
	}
	abs, err = store.SafeJoin(p.Dir, rel)
	if err != nil {
		_ = root.Remove(rel)
		return "", "", badInput{err.Error()}
	}
	return rel, abs, nil
}

// placeFetched moves files from the temporary folder tmpRel into the
// folder dst (relative to the production, e.g. source/<folder>), replacing
// what is there, once the task is still current, then registers each as an
// artifact with origin and src. Every step goes through an os.Root on the
// production. It returns the files' paths relative to the production.
func (s *Server) placeFetched(ctx context.Context, t store.Task, p store.Production, tmpRel, dst string, files []fetchFile, src store.ArtifactSource, origin string) ([]string, error) {
	if err := s.toolStillCurrent(ctx, t); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := root.MkdirAll(dst, 0o755); err != nil {
		return nil, badInput{"the output folder could not be created: " + filepath.ToSlash(dst)}
	}
	rels := make([]string, 0, len(files))
	for _, f := range files {
		to := filepath.Join(dst, f.name)
		if fi, err := root.Lstat(to); err == nil && !fi.Mode().IsRegular() {
			return nil, badInput{"output path is not a regular file: " + filepath.ToSlash(to)}
		}
		if err := root.Rename(filepath.Join(tmpRel, f.name), to); err != nil {
			return nil, err
		}
		rels = append(rels, filepath.ToSlash(to))
	}
	if err := s.toolStillCurrent(ctx, t); err != nil {
		return nil, err
	}
	for i, f := range files {
		if _, err := s.recordArtifactSource(ctx, t, rels[i], f.kind, origin, src); err != nil {
			return nil, err
		}
	}
	return rels, nil
}

// askedLang is the language the agent asked for with --lang, checked; ""
// when it asked for none, which leaves the choice to the video's own
// language (captions) or to the model's detection.
func askedLang(asked string) (string, error) {
	l := strings.TrimSpace(asked)
	if l != "" && !langRe.MatchString(l) {
		return "", badInput{errBadLang}
	}
	return l, nil
}

// productionLang is the production's language when it is a language code
// (a caption fallback after the video's own language), else "".
func productionLang(production string) string {
	if l := strings.TrimSpace(production); langRe.MatchString(l) {
		return l
	}
	return ""
}

// fetchPlatform is platform reduced to [a-z0-9] for an artifact origin.
func fetchPlatform(platform string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(platform) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "video"
	}
	return b.String()
}

// runnerErr maps an error of a yt-dlp step: context errors pass through
// to fetchErr; a failed yt-dlp run or a download that produced nothing is
// the tool's failure (502); a link, live stream or caption key the
// package refuses, or no ffmpeg, is the request's (400).
func runnerErr(err error) error {
	var ye *fetch.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return err
	case errors.As(err, &ye):
		return toolFailed{ye.Error()}
	case errors.Is(err, fetch.ErrNotSingleVideo), errors.Is(err, fetch.ErrLive), errors.Is(err, fetch.ErrBadCaptionKey), errors.Is(err, fetch.ErrNoFFmpeg):
		return badInput{err.Error()}
	}
	return toolFailed{err.Error()}
}

// fetchErr maps a cancelled or timed-out fetch: the task's conflict when
// it was stopped or retried meanwhile, else the tool's timeout.
func (s *Server) fetchErr(ctx context.Context, t store.Task, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		if cerr := s.toolStillCurrent(ctx, t); cerr != nil {
			return cerr
		}
		return errToolTimeout
	}
	return err
}

// fetchProgress publishes a fetch's progress on its task's card: each
// stage at 0 when it starts and 100 when it ends, and the download's
// percentages in between at most once per renderProgressEvery.
type fetchProgress struct {
	s    *Server
	task string
	// tool names the action on the card; "" is fetch.
	tool  string
	mu    sync.Mutex
	last  time.Time
	stage string
	open  bool
}

func (p *fetchProgress) publish(stage string, percent int) {
	tool := p.tool
	if tool == "" {
		tool = "fetch"
	}
	p.s.events.publish("taskProgress", taskProgressJSON{TaskID: p.task, Tool: tool, Stage: stage, Percent: percent})
}

func (p *fetchProgress) start(stage string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stage, p.open, p.last = stage, true, time.Now()
	p.publish(stage, 0)
}

func (p *fetchProgress) percent(n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.open || time.Since(p.last) < renderProgressEvery {
		return
	}
	p.last = time.Now()
	p.publish(p.stage, min(n, 99))
}

func (p *fetchProgress) done() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open {
		p.open = false
		p.publish(p.stage, 100)
	}
}

// end closes a stage a failure left open, so the card stops showing it.
func (p *fetchProgress) end() { p.done() }
