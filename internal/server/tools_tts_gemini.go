package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"openace/internal/store"
	"openace/internal/tools/stt"
	"openace/internal/tools/tts"
)

const (
	// ttsGeminiDefaultModel is used while the tts.gemini.model setting is
	// empty.
	ttsGeminiDefaultModel = "gemini-3.8-flash-tts"
	// ttsSiblingText is the narration text a narration.json must agree with.
	ttsSiblingText = "narration.txt"
)

// readScript reads the narration of file abs as a Script: a .json file is
// the script itself, anything else is plain text, one line per line.
func readScript(abs string) (tts.Script, error) {
	data, err := readBounded(abs)
	if err != nil {
		return tts.Script{}, err
	}
	if strings.EqualFold(filepath.Ext(abs), ".json") {
		sc, err := tts.ParseScriptJSON(data)
		if err != nil {
			return tts.Script{}, ttsInputError(err)
		}
		return sc, nil
	}
	sc := tts.ScriptFromText(string(data))
	if len(sc.Lines) == 0 {
		return tts.Script{}, badInput{"the narration text is empty"}
	}
	return sc, nil
}

// readBounded reads file abs, refusing one longer than ttsMaxFile.
func readBounded(abs string) ([]byte, error) {
	f, err := os.Open(abs)
	if err != nil {
		return nil, badInput{errFileAbsent}
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, ttsMaxFile+1))
	if err != nil {
		return nil, err
	}
	if len(data) > ttsMaxFile {
		return nil, badInput{errTextLong}
	}
	return data, nil
}

// checkSiblingText compares a narration.json with the narration.txt beside
// it, when there is one. A line made only of tags is spoken as nothing and
// has no line in the text, so it is left out of the comparison.
func checkSiblingText(inAbs string, sc tts.Script) error {
	if !strings.EqualFold(filepath.Ext(inAbs), ".json") {
		return nil
	}
	sib := filepath.Join(filepath.Dir(inAbs), ttsSiblingText)
	if fi, err := os.Lstat(sib); err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	txt, err := readBounded(sib)
	if err != nil {
		return err
	}
	spoken := tts.Script{Style: sc.Style}
	for _, l := range sc.Lines {
		if tts.SpokenText(l.Text) != "" {
			spoken.Lines = append(spoken.Lines, l)
		}
	}
	if n, ok := tts.MatchesText(spoken, string(txt)); !ok {
		return badInput{"narration.json does not match narration.txt (line " + strconv.Itoa(n) + ")"}
	}
	return nil
}

// runTTSGemini is `openace tts` with a Gemini voice: the script is read
// aloud by Gemini into a WAV, and Gemini Transcribe's word timings (laid onto the
// script's own words) go to the alignment file. Everything is checked
// before a provider is called, so a refused call writes nothing.
func (s *Server) runTTSGemini(ctx context.Context, t store.Task, p store.Production, in, out, inAbs string, ref tts.VoiceRef, align string) (any, error) {
	sc, err := readScript(inAbs)
	if err != nil {
		return nil, err
	}
	if err := tts.CheckTags(sc); err != nil {
		return nil, ttsInputError(err)
	}
	if sc.SpokenLen() > ttsMaxChars {
		return nil, badInput{errTextLong}
	}
	if err := checkSiblingText(inAbs, sc); err != nil {
		return nil, err
	}
	out = swapExt(out, ".wav")
	outAbs, alignAbs, err := checkTTSOutputs(p, out, align, inAbs)
	if err != nil {
		return nil, err
	}
	// Gemini speaks, and Gemini Transcribe times the words, with one key.
	if _, err := s.Credential(ctx, "gemini"); errors.Is(err, ErrNoCredential) {
		return nil, badInput{err.Error()}
	} else if err != nil {
		return nil, err
	}
	model, err := s.cfg.Store.GetSetting(ctx, "tts.gemini.model")
	if err != nil {
		return nil, err
	}
	if model = strings.TrimSpace(model); model == "" {
		model = ttsGeminiDefaultModel
	}
	sttModel, err := s.cfg.Store.GetSetting(ctx, "stt.model")
	if err != nil {
		return nil, err
	}
	if sttModel = strings.TrimSpace(sttModel); sttModel == "" {
		sttModel = stt.DefaultModel
	}
	lang := contentLang(p)

	// Speaking and transcribing each get the whole limit.
	gctx, gcancel := context.WithTimeout(ctx, ttsTimeout)
	gc := tts.GeminiClient{BaseURL: s.cfg.GeminiBaseURL}
	var wav []byte
	err = s.WithAccount(gctx, "gemini", useTTS, func(key string) error {
		var err error
		wav, err = gc.Speak(gctx, key, model, ref.Voice, sc)
		return err
	})
	gcancel()
	if err != nil {
		return nil, geminiError(gctx, err)
	}
	seconds, err := tts.WAVDuration(wav)
	if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds <= 0 {
		return nil, toolFailed{"Gemini returned invalid audio"}
	}

	var heardWords, words []tts.Word
	if align != "" {
		// A task stopped meanwhile does not spend a transcription.
		if err := s.toolStillCurrent(ctx, t); err != nil {
			return nil, err
		}
		sctx, scancel := context.WithTimeout(ctx, ttsTimeout)
		heard, err := s.transcribeWAV(sctx, sttModel, lang, wav)
		scancel()
		if err != nil {
			return nil, err
		}
		heardWords = make([]tts.Word, len(heard))
		for i, w := range heard {
			heardWords[i] = tts.Word{Text: w.Text, Start: w.Start, End: w.End}
		}
		var script []string
		for _, l := range sc.Spoken() {
			script = append(script, strings.Fields(l)...)
		}
		words = tts.MatchWords(script, heardWords, seconds)
	}

	var alignJSON []byte
	if align != "" {
		type alignFile struct {
			Words      []tts.Word `json:"words"`
			Characters struct {
				Source string     `json:"source"`
				Words  []tts.Word `json:"words"`
			} `json:"characters"`
		}
		af := alignFile{Words: words}
		af.Characters.Source, af.Characters.Words = "gemini", heardWords
		data, err := json.MarshalIndent(af, "", "  ")
		if err != nil {
			return nil, err
		}
		alignJSON = append(data, '\n')
	}
	outRel, alignRel, err := s.writeTTSOutputs(ctx, t, p, out, outAbs, align, alignAbs, wav, alignJSON)
	if err != nil {
		return nil, err
	}
	return ttsResult{Out: outRel, Alignment: alignRel, Seconds: seconds}, nil
}

// transcribeWAV has Gemini Transcribe time the words of wav (through a
// temporary file outside the production, removed afterwards) and returns
// the words heard, trying the Gemini accounts in order. A WAV too large to send is sent at a lower sample rate.
// Words with a time that is not a finite number count as a failure.
func (s *Server) transcribeWAV(ctx context.Context, model, lang string, wav []byte) ([]stt.Word, error) {
	for len(wav) > stt.MaxInlineAudio {
		smaller, err := tts.HalveWAVRate(wav)
		if err != nil {
			return nil, toolFailed{"Gemini returned invalid audio"}
		}
		wav = smaller
	}
	dir, err := os.MkdirTemp("", "openace-tts-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "narration.wav")
	if err := os.WriteFile(file, wav, 0o600); err != nil {
		return nil, err
	}
	var res stt.Result
	err = s.WithAccount(ctx, "gemini", useSTT, func(key string) error {
		var err error
		res, err = s.sttClient().Transcribe(ctx, key, model, lang, file)
		return err
	})
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, errToolTimeout
		}
		return nil, toolFailed{err.Error()}
	}
	for _, w := range res.Words {
		if math.IsNaN(w.Start) || math.IsInf(w.Start, 0) || math.IsNaN(w.End) || math.IsInf(w.End, 0) {
			return nil, toolFailed{"transcription failed: invalid word timing"}
		}
	}
	return res.Words, nil
}

// geminiError maps a failed Gemini call: past its deadline is a timeout,
// anything else the provider's failure. No message carries the key.
func geminiError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errToolTimeout
	}
	var api *tts.APIError
	if errors.As(err, &api) {
		return toolFailed{api.Error()}
	}
	if errors.Is(err, tts.ErrNoAudio) {
		return toolFailed{err.Error()}
	}
	msg := err.Error()
	var ue *url.Error
	if errors.As(err, &ue) {
		msg = ue.Err.Error()
		return toolFailed{"Gemini could not be reached: " + msg}
	}
	if !strings.HasPrefix(msg, "Gemini") {
		msg = "Gemini: " + msg
	}
	return toolFailed{msg}
}

// contentLang is the language code for the alignment (STT) of a production's
// narration. A persona production returns "" so the model detects the language;
// any other production uses its language code, "id" when empty (productions
// from before the default changed).
func contentLang(p store.Production) string {
	if p.PersonaID != "" {
		return ""
	}
	if lang := strings.TrimSpace(p.Language); lang != "" {
		return lang
	}
	return "id"
}
