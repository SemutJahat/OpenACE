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
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/tts/voices", s.ttsVoices)
	})
}

const (
	// ttsMaxChars is the most text one tts call may read aloud.
	ttsMaxChars = 5000
	// ttsMaxFile bounds how much of the input file is read.
	ttsMaxFile = 1 << 20
	// ttsDefaultModel is used while the tts.model setting is empty.
	ttsDefaultModel = "eleven_multilingual_v2"

	errNoVoice   = "no voice chosen (set --voice or choose a default voice on the Agents page)"
	errTextLong  = "the narration text is longer than 5,000 characters"
	errTTSOutExt = "--out must end in .mp3 or .wav"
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
		s.agentDone(w, badInput{"invalid JSON"}, nil)
		return
	}
	t, p, err := s.agentToolTask(ctx, b, "tts", "narration-tts")
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	dctx, cancel := s.detachedToolContext(r)
	defer cancel()
	res, err := s.runTTS(dctx, t, p, req.In, req.Out, strings.TrimSpace(req.Voice), req.Alignment)
	s.agentDone(w, err, res)
}

type ttsResult struct {
	Out       string  `json:"out"`
	Alignment string  `json:"alignment"`
	Seconds   float64 `json:"seconds"`
}

func (s *Server) runTTS(ctx context.Context, t store.Task, p store.Production, in, out, voice, align string) (any, error) {
	if strings.TrimSpace(in) == "" || strings.TrimSpace(out) == "" {
		return nil, badInput{"--in and --out are required"}
	}
	if ext := strings.ToLower(filepath.Ext(out)); ext != ".mp3" && ext != ".wav" {
		return nil, badInput{errTTSOutExt}
	}
	inAbs, err := inputFile(p, in)
	if err != nil {
		return nil, err
	}
	// The voice (and with it the provider) decides the audio format, so it
	// is looked at before the output; an empty one is refused further down,
	// where it always was.
	if voice == "" {
		if voice, err = s.cfg.Store.GetSetting(ctx, "tts.voice"); err != nil {
			return nil, err
		}
		voice = strings.TrimSpace(voice)
	}
	ref, err := tts.ParseVoiceRef(voice)
	if err != nil {
		return nil, ttsInputError(err)
	}
	if ref.Provider == tts.ProviderGemini {
		return s.runTTSGemini(ctx, t, p, in, out, inAbs, ref, align)
	}
	out = swapExt(out, ".mp3")
	text, err := readNarration(inAbs)
	if err != nil {
		return nil, err
	}
	// Check the outputs without creating anything yet.
	outAbs, alignAbs, err := checkTTSOutputs(p, out, align, inAbs)
	if err != nil {
		return nil, err
	}
	if voice == "" {
		return nil, badInput{errNoVoice}
	}
	voice = ref.Voice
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

	tctx, cancel := context.WithTimeout(ctx, ttsTimeout)
	audio, al, err := s.ttsClient().Speak(tctx, key, voice, model, text)
	cancel()
	if err != nil {
		return nil, ttsError(tctx, err)
	}

	var alignJSON []byte
	if align != "" {
		data, err := json.MarshalIndent(struct {
			Words      []tts.Word    `json:"words"`
			Characters tts.Alignment `json:"characters"`
		}{tts.Words(al), al}, "", "  ")
		if err != nil {
			return nil, err
		}
		alignJSON = append(data, '\n')
	}
	outRel, alignRel, err := s.writeTTSOutputs(ctx, t, p, out, outAbs, align, alignAbs, audio, alignJSON)
	if err != nil {
		return nil, err
	}
	res := ttsResult{Out: outRel, Alignment: alignRel}
	if n := len(al.End); n > 0 {
		res.Seconds = al.End[n-1]
	}
	return res, nil
}

// ttsVoiceEntry is one voice a picker can offer.
type ttsVoiceEntry struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Labels   map[string]string `json:"labels"`
	Provider string            `json:"provider"`
}

// allTTSVoices lists the Gemini voices followed by the ElevenLabs voices the
// stored key can use. The second result says how ElevenLabs went: "ok",
// "nokey" or "failed" (its voices are then simply left out). An error is
// only a broken key store.
func (s *Server) allTTSVoices(ctx context.Context) ([]ttsVoiceEntry, string, error) {
	vs := make([]ttsVoiceEntry, 0, len(tts.GeminiVoices)+8)
	for _, g := range tts.GeminiVoices {
		vs = append(vs, ttsVoiceEntry{ID: "gemini:" + g.Name, Name: g.Name, Labels: map[string]string{"description": g.Description}, Provider: string(tts.ProviderGemini)})
	}
	key, err := s.elevenKey(ctx)
	if err != nil {
		var bad badInput
		if errors.As(err, &bad) {
			return vs, "nokey", nil
		}
		return nil, "", err
	}
	tctx, cancel := context.WithTimeout(ctx, ttsTimeout)
	defer cancel()
	el, err := s.ttsClient().Voices(tctx, key)
	if err != nil {
		return vs, "failed", nil
	}
	for _, v := range el {
		labels := v.Labels
		if labels == nil {
			labels = map[string]string{}
		}
		vs = append(vs, ttsVoiceEntry{ID: v.ID, Name: v.Name, Labels: labels, Provider: string(tts.ProviderElevenLabs)})
	}
	return vs, "ok", nil
}

// agentTTSVoices serves `openace tts voices`: the Gemini voices and the
// voices the stored ElevenLabs key can use. Any role may list them.
func (s *Server) agentTTSVoices(w http.ResponseWriter, r *http.Request, b agentBody) {
	ctx := r.Context()
	if _, err := s.agentTask(ctx, b, false); err != nil {
		s.agentDone(w, err, nil)
		return
	}
	vs, _, err := s.allTTSVoices(ctx)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	s.agentDone(w, nil, vs)
}

// ttsVoices serves GET /api/tts/voices: the voices for the voice pickers,
// with how ElevenLabs answered.
func (s *Server) ttsVoices(w http.ResponseWriter, r *http.Request) {
	vs, status, err := s.allTTSVoices(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"voices": vs, "elevenlabs": status})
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
		return toolFailed{"ElevenLabs could not be reached: " + ue.Err.Error()}
	}
	return toolFailed{err.Error()}
}

// readNarration reads the text of file abs (a .json script gives its spoken lines), trimmed: not empty and at most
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
	if strings.EqualFold(filepath.Ext(abs), ".json") {
		// A narration.json is not read aloud as it is: only its spoken lines.
		sc, err := tts.ParseScriptJSON(data)
		if err != nil {
			return "", ttsInputError(err)
		}
		if err := tts.CheckTags(sc); err != nil {
			return "", ttsInputError(err)
		}
		text = strings.TrimSpace(strings.Join(sc.Spoken(), "\n"))
	}
	if text == "" {
		return "", badInput{"the narration text is empty"}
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
		return "", badInput{"output path is not a regular file: " + rel}
	}
	return abs, nil
}

// sameOutput prepares rel in p for writing (creating its folder) and
// returns rel cleaned, refusing when it no longer resolves to want, the
// path checked before the provider call.
func sameOutput(p store.Production, rel, want string) (string, error) {
	abs, clean, err := outputFile(p, rel)
	if err != nil {
		return "", err
	}
	if abs != want {
		return "", badInput{"the output path changed while the tool was running: " + rel}
	}
	return clean, nil
}

type pendingFile struct {
	abs  string
	data []byte
}

// writeAllAtomic writes every file to a temporary file in its own folder,
// then renames them all into place, so a reader never sees half a file.
// When a rename fails, the files already put in place get their previous
// content back (or are removed if they did not exist), so a failed write
// leaves every target as it was.
func writeAllAtomic(files []pendingFile) error {
	var temps []string
	defer func() {
		for _, t := range temps {
			os.Remove(t)
		}
	}()
	tempFile := func(dir string, data []byte) (string, error) {
		tmp, err := os.CreateTemp(dir, ".openace-tts-*")
		if err != nil {
			return "", err
		}
		temps = append(temps, tmp.Name())
		_, err = tmp.Write(data)
		if err == nil {
			err = tmp.Chmod(0o644)
		}
		if cerr := tmp.Close(); err == nil {
			err = cerr
		}
		return tmp.Name(), err
	}
	// New content, and a copy of each existing target to restore from.
	news := make([]string, len(files))
	backups := make([]string, len(files))
	for i, f := range files {
		name, err := tempFile(filepath.Dir(f.abs), f.data)
		if err != nil {
			return err
		}
		news[i] = name
		if fi, err := os.Lstat(f.abs); err == nil && fi.Mode().IsRegular() {
			old, err := os.ReadFile(f.abs)
			if err != nil {
				return err
			}
			if backups[i], err = tempFile(filepath.Dir(f.abs), old); err != nil {
				return err
			}
		}
	}
	for i, f := range files {
		if err := os.Rename(news[i], f.abs); err != nil {
			for j := i - 1; j >= 0; j-- {
				if backups[j] != "" {
					_ = os.Rename(backups[j], files[j].abs)
				} else {
					_ = os.Remove(files[j].abs)
				}
			}
			return err
		}
	}
	return nil
}

// swapExt gives rel the extension ext (".mp3" or ".wav"), whatever it ended
// in.
func swapExt(rel, ext string) string {
	if strings.EqualFold(filepath.Ext(rel), ext) {
		return rel
	}
	return strings.TrimSuffix(rel, filepath.Ext(rel)) + ext
}

// ttsInputError turns a tts package input error into the agent's 400.
func ttsInputError(err error) error {
	var ie tts.InputError
	if errors.As(err, &ie) {
		return badInput{ie.Msg}
	}
	return err
}

// checkTTSOutputs resolves --out and --alignment (align may be "") inside p
// without creating anything, refusing an output that is --in or a clash
// between the two.
func checkTTSOutputs(p store.Production, out, align, inAbs string) (outAbs, alignAbs string, err error) {
	if outAbs, err = checkOutput(p, out); err != nil {
		return "", "", err
	}
	if outAbs == inAbs {
		return "", "", badInput{"--out must not be the same as --in"}
	}
	if align != "" {
		if alignAbs, err = checkOutput(p, align); err != nil {
			return "", "", err
		}
		if alignAbs == outAbs || alignAbs == inAbs {
			return "", "", badInput{"--alignment must be a different file from --in and --out"}
		}
	}
	return outAbs, alignAbs, nil
}

// writeTTSOutputs is the step after the provider answered: the task must
// still be current, the folders are created and the outputs resolved again
// (a path that now leads elsewhere, say a folder swapped for a symlink
// meanwhile, is refused), the files are written together, and the audio
// (and alignment, when align is not "") is recorded. alignJSON is the
// alignment file's content.
func (s *Server) writeTTSOutputs(ctx context.Context, t store.Task, p store.Production, out, outAbs, align, alignAbs string, audio, alignJSON []byte) (outRel, alignRel string, err error) {
	if err := s.toolStillCurrent(ctx, t); err != nil {
		return "", "", err
	}
	if outRel, err = sameOutput(p, out, outAbs); err != nil {
		return "", "", err
	}
	if align != "" {
		if alignRel, err = sameOutput(p, align, alignAbs); err != nil {
			return "", "", err
		}
	}
	files := []pendingFile{{abs: outAbs, data: audio}}
	if align != "" {
		files = append(files, pendingFile{abs: alignAbs, data: alignJSON})
	}
	if err := writeAllAtomic(files); err != nil {
		return "", "", err
	}
	if err := s.toolStillCurrent(ctx, t); err != nil {
		return "", "", err
	}
	if _, err := s.recordArtifact(ctx, t, outRel, "audio", "tool:tts"); err != nil {
		return "", "", err
	}
	if align != "" {
		if _, err := s.recordArtifact(ctx, t, alignRel, "alignment", "tool:tts"); err != nil {
			return "", "", err
		}
	}
	return outRel, alignRel, nil
}
