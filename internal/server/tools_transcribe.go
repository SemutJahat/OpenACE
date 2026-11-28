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
	"strings"
	"time"

	"openace/internal/store"
	"openace/internal/tools/fetch"
	"openace/internal/tools/stt"
)

// transcribeTimeout bounds the whole transcribe action, counted from
// before waiting for a slot; a var so tests can shorten it.
var transcribeTimeout = 420 * time.Second

const (
	errTranscribeExt     = "the file must have the extension mp4, mov, webm, mp3, wav, or m4a"
	errTranscribeTooLong = "the video is longer than 20 minutes"
	errTranscribeNoKey   = "the Gemini key is not set for transcription"
)

// transcribeExts are the files transcribe accepts, lowercase without the dot.
var transcribeExts = map[string]bool{"mp4": true, "mov": true, "webm": true, "mp3": true, "wav": true, "m4a": true}

func init() {
	agentTools["transcribe"] = (*Server).agentTranscribe
}

// transcribeRequest is the body of `openace transcribe`, beside the session
// fields.
type transcribeRequest struct {
	File string `json:"file"`
	Lang string `json:"lang"`
}

type transcribeResult struct {
	Dir      string   `json:"dir"`
	Language string   `json:"language"`
	Files    []string `json:"files"`
}

// agentTranscribe serves `openace transcribe`: a video or audio file in the
// production transcribed by Gemini Transcribe into transcript.json and
// transcript.txt beside it.
func (s *Server) agentTranscribe(w http.ResponseWriter, r *http.Request, b agentBody) {
	var in transcribeRequest
	if err := json.Unmarshal(b.Raw, &in); err != nil {
		s.agentDone(w, badInput{"invalid JSON"}, nil)
		return
	}
	t, p, err := s.agentToolTask(r.Context(), b, "transcribe", "content-blueprint", "copywriting-format", "visual-style-analysis")
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	dctx, cancel := s.detachedToolContext(r)
	defer cancel()
	res, err := s.runTranscribe(dctx, t, p, in)
	s.agentDone(w, err, res)
}

func (s *Server) runTranscribe(ctx context.Context, t store.Task, p store.Production, in transcribeRequest) (any, error) {
	// The path is resolved inside the production, symlinks included.
	abs, err := inputFile(p, in.File)
	if err != nil {
		return nil, err
	}
	clean := filepath.Clean(in.File)
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(clean), "."))
	if !transcribeExts[ext] {
		return nil, badInput{errTranscribeExt}
	}
	// Only an explicit --lang reaches the model; otherwise it detects the
	// language.
	lang, err := askedLang(in.Lang)
	if err != nil {
		return nil, err
	}
	// ffprobe (for the length limit) is needed even for an MP3.
	ffDir := ""
	if s.cfg.Fetch != nil {
		ffDir, _ = s.cfg.Fetch.FFmpegDir()
	}
	if ffDir == "" {
		return nil, badInput{fetch.ErrNoFFmpeg.Error()}
	}
	if _, err := s.Credential(ctx, "gemini"); errors.Is(err, ErrNoCredential) {
		return nil, badInput{errTranscribeNoKey}
	} else if err != nil {
		return nil, err
	}
	model, err := s.cfg.Store.GetSetting(ctx, "stt.model")
	if err != nil {
		return nil, err
	}
	if model = strings.TrimSpace(model); model == "" {
		model = stt.DefaultModel
	}
	// The whole action's limit starts now, before the queue.
	lctx, cancel := context.WithTimeout(ctx, transcribeTimeout)
	defer cancel()
	lctx, stop := s.cancelWhenStale(lctx, t)
	defer stop()
	release, err := s.acquireFetchSlot(lctx)
	if err != nil {
		return nil, s.fetchErr(ctx, t, err)
	}
	defer release()
	res, err := s.transcribeInto(ctx, lctx, t, p, transcribeJob{abs: abs, rel: clean, ext: ext, ffDir: ffDir, model: model, lang: lang})
	if err != nil {
		return nil, s.fetchErr(ctx, t, ffmpegErr(err))
	}
	return res, nil
}

// transcribeJob is one checked transcribe call: the file (absolute and
// relative to the production), its extension, the ffmpeg folder, and the
// Gemini model and language ("" to detect it).
type transcribeJob struct {
	abs, rel, ext, ffDir string
	model, lang          string
}

// transcribeInto runs the steps under lctx (the action's limit) and places
// the transcript beside the file under ctx.
func (s *Server) transcribeInto(ctx, lctx context.Context, t store.Task, p store.Production, j transcribeJob) (any, error) {
	prog := &fetchProgress{s: s, task: t.ID, tool: "transcribe"}
	defer prog.end()
	prog.start("transcribe")

	// A file without a recorded duration (a MediaRecorder WebM) is not
	// refused: its audio is extracted, capped just past the limit, and the
	// limit is held to the MP3's duration instead.
	sec, err := fetch.Probe(lctx, j.ffDir, j.abs)
	unknown := errors.Is(err, fetch.ErrNoDuration)
	if err != nil && !unknown {
		return nil, err
	}
	if !unknown && sec > fetchMaxSeconds {
		return nil, badInput{errTranscribeTooLong}
	}
	dir := filepath.Dir(j.rel)
	tmpRel, tmpAbs, err := transcribeTemp(p, dir)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpAbs)

	audio := j.abs
	if j.ext != "mp3" || unknown {
		audio = filepath.Join(tmpAbs, "audio.mp3")
		maxSec := 0
		if unknown {
			maxSec = fetchMaxSeconds + 1
		}
		if err := fetch.ExtractAudio(lctx, j.ffDir, j.abs, audio, maxSec); err != nil {
			return nil, err
		}
		if unknown {
			sec, err := fetch.Probe(lctx, j.ffDir, audio)
			if err != nil {
				return nil, err
			}
			if sec > fetchMaxSeconds {
				_ = os.Remove(audio)
				return nil, badInput{errTranscribeTooLong}
			}
		}
	}
	send, err := sttAudio(lctx, j.ffDir, audio, tmpAbs)
	if err != nil {
		return nil, err
	}
	// The key goes only to Gemini; its errors never carry it.
	var res stt.Result
	err = s.WithAccount(lctx, "gemini", useSTT, func(key string) error {
		var err error
		res, err = s.sttClient().Transcribe(lctx, key, j.model, j.lang, send)
		return err
	})
	if err != nil {
		if cerr := lctx.Err(); cerr != nil {
			return nil, cerr
		}
		return nil, toolFailed{err.Error()}
	}
	language := sttLanguage(res, j.lang)
	if err := fetch.WriteTranscript(tmpAbs, "stt", language, fetchSegments(stt.Segments(res.Words))); err != nil {
		return nil, err
	}
	prog.done()

	// A transcript of a fetched video stays "from outside": it takes the
	// video's source.
	src, err := s.cfg.Store.LatestArtifactSource(ctx, p.ID, filepath.ToSlash(j.rel))
	if err != nil {
		return nil, err
	}
	files := []fetchFile{{"transcript.json", "transcript"}, {"transcript.txt", "transcript"}}
	rels, err := s.placeFetched(ctx, t, p, tmpRel, dir, files, src, "tool:transcribe")
	if err != nil {
		return nil, err
	}
	return transcribeResult{Dir: filepath.ToSlash(dir), Language: language, Files: rels}, nil
}

// transcribeTemp makes <dir>/.transcribe-<random>/ in p through an os.Root,
// so no symlink leads it outside the production. It returns its path
// relative to p and absolute.
func transcribeTemp(p store.Production, dir string) (rel, abs string, err error) {
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return "", "", err
	}
	defer root.Close()
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", err
	}
	rel = filepath.Join(dir, ".transcribe-"+hex.EncodeToString(b[:]))
	if err := root.Mkdir(rel, 0o700); err != nil {
		return "", "", badInput{"the temporary folder could not be created: " + err.Error()}
	}
	abs, err = store.SafeJoin(p.Dir, rel)
	if err != nil {
		_ = root.Remove(rel)
		return "", "", badInput{err.Error()}
	}
	return rel, abs, nil
}

// ffmpegErr maps a failed ffmpeg or ffprobe run to the tool's failure
// (502, with its last stderr line); other errors pass through.
func ffmpegErr(err error) error {
	var te *fetch.ToolError
	if errors.As(err, &te) {
		return toolFailed{te.Error()}
	}
	return err
}
