package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"openace/internal/store"
	"openace/internal/tools/tts"
)

func init() {
	agentTools["tts"] = (*Server).agentTTS
	agentTools["tts-voices"] = (*Server).agentTTSVoices
}

const (
	// ttsMaxChars is the most text one tts call may read aloud.
	ttsMaxChars = 5000
	// ttsMaxFile bounds how much of the input file is read.
	ttsMaxFile = 1 << 20
	// ttsDefaultModel is used while the tts.model setting is empty.
	ttsDefaultModel = "eleven_multilingual_v2"

	errNoVoice  = "voice belum dipilih (isi --voice atau pilih suara default di halaman Agent)"
	errTextLong = "teks narasi lebih dari 5.000 karakter"
)

// ttsTimeout is how long one ElevenLabs call may take (a var for tests).
var ttsTimeout = 120 * time.Second

func (s *Server) ttsClient() *tts.Client {
	return &tts.Client{BaseURL: s.cfg.TTSBaseURL}
}

// agentTTS serves `openace tts`: it reads the narration text from in, has
// ElevenLabs read it, and writes the MP3 to out and, when asked, the word
// alignment to alignment. Everything is checked before ElevenLabs is
// called, so a refused call writes nothing.
func (s *Server) agentTTS(w http.ResponseWriter, r *http.Request, b agentBody) {
	ctx := r.Context()
	var req struct {
		In        string `json:"in"`
		Out       string `json:"out"`
		Voice     string `json:"voice"`
		Alignment string `json:"alignment"`
	}
	if err := json.Unmarshal(b.Raw, &req); err != nil {
		s.agentDone(w, badInput{"JSON tidak valid"}, nil)
		return
	}
	t, p, err := s.agentToolTask(ctx, b, "tts", "narration-tts")
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	res, err := s.runTTS(ctx, t, p, req.In, req.Out, strings.TrimSpace(req.Voice), req.Alignment)
	s.agentDone(w, err, res)
}

type ttsResult struct {
	Out       string  `json:"out"`
	Alignment string  `json:"alignment"`
	Seconds   float64 `json:"seconds"`
}

func (s *Server) runTTS(ctx context.Context, t store.Task, p store.Production, in, out, voice, align string) (any, error) {
	if strings.TrimSpace(in) == "" || strings.TrimSpace(out) == "" {
		return nil, badInput{"--in dan --out wajib diisi"}
	}
	inAbs, err := inputFile(p, in)
	if err != nil {
		return nil, err
	}
	text, err := readNarration(inAbs)
	if err != nil {
		return nil, err
	}
	// Check the outputs without creating anything yet.
	outAbs, err := checkOutput(p, out)
	if err != nil {
		return nil, err
	}
	if outAbs == inAbs {
		return nil, badInput{"--out tidak boleh sama dengan --in"}
	}
	if align != "" {
		alignAbs, err := checkOutput(p, align)
		if err != nil {
			return nil, err
		}
		if alignAbs == outAbs || alignAbs == inAbs {
			return nil, badInput{"--alignment harus file lain dari --in dan --out"}
		}
	}
	if voice == "" {
		if voice, err = s.cfg.Store.GetSetting(ctx, "tts.voice"); err != nil {
			return nil, err
		}
		if voice = strings.TrimSpace(voice); voice == "" {
			return nil, badInput{errNoVoice}
		}
	}
	model, err := s.cfg.Store.GetSetting(ctx, "tts.model")
	if err != nil {
		return nil, err
	}
	if model = strings.TrimSpace(model); model == "" {
		model = ttsDefaultModel
	}
	key, err := s.elevenKey(ctx)
	if err != nil {
		return nil, err
	}

	// Valid: now the folders may be created.
	outAbs, outRel, err := outputFile(p, out)
	if err != nil {
		return nil, err
	}
	var alignAbs, alignRel string
	if align != "" {
		if alignAbs, alignRel, err = outputFile(p, align); err != nil {
			return nil, err
		}
	}

	tctx, cancel := context.WithTimeout(ctx, ttsTimeout)
	audio, al, err := s.ttsClient().Speak(tctx, key, voice, model, text)
	cancel()
	if err != nil {
		return nil, ttsError(tctx, err)
	}

	files := []pendingFile{{abs: outAbs, data: audio}}
	if align != "" {
		data, err := json.MarshalIndent(struct {
			Words      []tts.Word    `json:"words"`
			Characters tts.Alignment `json:"characters"`
		}{tts.Words(al), al}, "", "  ")
		if err != nil {
			return nil, err
		}
		files = append(files, pendingFile{abs: alignAbs, data: append(data, '\n')})
	}
	if err := writeAllAtomic(files); err != nil {
		return nil, err
	}
	if _, err := s.recordArtifact(ctx, t, outRel, "audio", "tool:tts"); err != nil {
		return nil, err
	}
	if align != "" {
		if _, err := s.recordArtifact(ctx, t, alignRel, "alignment", "tool:tts"); err != nil {
			return nil, err
		}
	}
	res := ttsResult{Out: outRel, Alignment: alignRel}
	if n := len(al.End); n > 0 {
		res.Seconds = al.End[n-1]
	}
	return res, nil
}

// agentTTSVoices serves `openace tts voices`: the voices the stored key can
// use. Any role may list them.
func (s *Server) agentTTSVoices(w http.ResponseWriter, r *http.Request, b agentBody) {
	ctx := r.Context()
	if _, err := s.agentTask(ctx, b, false); err != nil {
		s.agentDone(w, err, nil)
		return
	}
	key, err := s.elevenKey(ctx)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	tctx, cancel := context.WithTimeout(ctx, ttsTimeout)
	defer cancel()
	vs, err := s.ttsClient().Voices(tctx, key)
	if err != nil {
		s.agentDone(w, ttsError(tctx, err), nil)
		return
	}
	s.agentDone(w, nil, vs)
}

// elevenKey is the stored ElevenLabs key; a missing one is the agent's 400.
func (s *Server) elevenKey(ctx context.Context) (string, error) {
	key, err := s.Credential(ctx, "elevenlabs")
	if errors.Is(err, ErrNoCredential) {
		return "", badInput{err.Error()}
	}
	return key, err
}

// ttsError maps a failed ElevenLabs call: past its deadline is a timeout,
// anything else the provider's failure. No message carries the key.
func ttsError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errToolTimeout
	}
	var api *tts.APIError
	if errors.As(err, &api) {
		return toolFailed{api.Error()}
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return toolFailed{"ElevenLabs tidak bisa dihubungi: " + ue.Err.Error()}
	}
	return toolFailed{err.Error()}
}

// readNarration reads the text of file abs, trimmed: not empty and at most
// ttsMaxChars characters.
func readNarration(abs string) (string, error) {
	f, err := os.Open(abs)
	if err != nil {
		return "", badInput{errFileAbsent}
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, ttsMaxFile+1))
	if err != nil {
		return "", err
	}
	if len(data) > ttsMaxFile {
		return "", badInput{errTextLong}
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return "", badInput{"teks narasi kosong"}
	}
	if utf8.RuneCountInString(text) > ttsMaxChars {
		return "", badInput{errTextLong}
	}
	return text, nil
}

// checkOutput resolves rel inside p for writing without creating anything:
// an existing path there must be a regular file.
func checkOutput(p store.Production, rel string) (string, error) {
	abs, err := store.SafeJoin(p.Dir, rel)
	if err != nil {
		return "", badInput{err.Error()}
	}
	if fi, err := os.Lstat(abs); err == nil && !fi.Mode().IsRegular() {
		return "", badInput{"path output bukan file biasa: " + rel}
	}
	return abs, nil
}

type pendingFile struct {
	abs  string
	data []byte
}

// writeAllAtomic writes every file to a temporary file in its own folder,
// then renames them all into place, so a reader never sees half a file and
// a failed write leaves the old files as they were.
func writeAllAtomic(files []pendingFile) error {
	temps := make([]string, 0, len(files))
	defer func() {
		for _, t := range temps {
			os.Remove(t)
		}
	}()
	for _, f := range files {
		tmp, err := os.CreateTemp(filepath.Dir(f.abs), ".openace-tts-*")
		if err != nil {
			return err
		}
		temps = append(temps, tmp.Name())
		_, err = tmp.Write(f.data)
		if err == nil {
			err = tmp.Chmod(0o644)
		}
		if cerr := tmp.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	for i, f := range files {
		if err := os.Rename(temps[i], f.abs); err != nil {
			return err
		}
	}
	return nil
}
