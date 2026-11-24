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
		return tts.Script{}, badInput{"teks narasi kosong"}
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
		return badInput{"narration.json tidak sama dengan narration.txt (baris " + strconv.Itoa(n) + ")"}
	}
	return nil
}

// runTTSGemini is `openace tts` with a Gemini voice: the script is read
// aloud by Gemini into a WAV, and Scribe's word timings (laid onto the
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
	outAbs, err := checkOutput(p, out)
	if err != nil {
		return nil, err
	}
	if outAbs == inAbs {
		return nil, badInput{"--out tidak boleh sama dengan --in"}
	}
	var alignAbs string
	if align != "" {
		if alignAbs, err = checkOutput(p, align); err != nil {
			return nil, err
		}
		if alignAbs == outAbs || alignAbs == inAbs {
			return nil, badInput{"--alignment harus file lain dari --in dan --out"}
		}
	}
	// Gemini speaks; Scribe (an ElevenLabs key) times the words.
	gemKey, err := s.Credential(ctx, "gemini")
	if errors.Is(err, ErrNoCredential) {
		return nil, badInput{err.Error()}
	}
	if err != nil {
		return nil, err
	}
	scribeKey, err := s.elevenKey(ctx)
	if err != nil {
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
		sttModel = sttDefaultModel
	}
	lang := strings.TrimSpace(p.Language)
	if lang == "" {
		lang = "id"
	}

	tctx, cancel := context.WithTimeout(ctx, ttsTimeout)
	defer cancel()
	gc := tts.GeminiClient{BaseURL: s.cfg.GeminiBaseURL}
	wav, err := gc.Speak(tctx, gemKey, model, ref.Voice, sc)
	if err != nil {
		return nil, geminiError(tctx, err)
	}
	seconds, err := tts.WAVDuration(wav)
	if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return nil, toolFailed{"Gemini mengembalikan audio yang tidak valid"}
	}

	var scribed, words []tts.Word
	if align != "" {
		heard, err := s.scribeWAV(tctx, scribeKey, sttModel, lang, wav)
		if err != nil {
			return nil, err
		}
		scribed = make([]tts.Word, len(heard))
		for i, w := range heard {
			scribed[i] = tts.Word{Text: w.Text, Start: w.Start, End: w.End}
		}
		var script []string
		for _, l := range sc.Spoken() {
			script = append(script, strings.Fields(l)...)
		}
		words = tts.MatchWords(script, scribed, seconds)
	}

	if err := s.toolStillCurrent(ctx, t); err != nil {
		return nil, err
	}
	outRel, err := sameOutput(p, out, outAbs)
	if err != nil {
		return nil, err
	}
	var alignRel string
	if align != "" {
		if alignRel, err = sameOutput(p, align, alignAbs); err != nil {
			return nil, err
		}
	}
	files := []pendingFile{{abs: outAbs, data: wav}}
	if align != "" {
		data, err := json.MarshalIndent(struct {
			Words      []tts.Word `json:"words"`
			Characters struct {
				Source string     `json:"source"`
				Words  []tts.Word `json:"words"`
			} `json:"characters"`
		}{Words: words, Characters: struct {
			Source string     `json:"source"`
			Words  []tts.Word `json:"words"`
		}{"scribe", scribed}}, "", "  ")
		if err != nil {
			return nil, err
		}
		files = append(files, pendingFile{abs: alignAbs, data: append(data, '\n')})
	}
	if err := writeAllAtomic(files); err != nil {
		return nil, err
	}
	if err := s.toolStillCurrent(ctx, t); err != nil {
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
	return ttsResult{Out: outRel, Alignment: alignRel, Seconds: seconds}, nil
}

// scribeWAV has Scribe transcribe wav (through a temporary file outside the
// production, removed afterwards) and returns the words heard. Words with a
// time that is not a finite number count as a Scribe failure.
func (s *Server) scribeWAV(ctx context.Context, key, model, lang string, wav []byte) ([]stt.Word, error) {
	dir, err := os.MkdirTemp("", "openace-tts-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "narration.wav")
	if err := os.WriteFile(file, wav, 0o600); err != nil {
		return nil, err
	}
	res, err := s.sttClient().Transcribe(ctx, key, model, lang, file)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, errToolTimeout
		}
		return nil, toolFailed{err.Error()}
	}
	for _, w := range res.Words {
		if math.IsNaN(w.Start) || math.IsInf(w.Start, 0) || math.IsNaN(w.End) || math.IsInf(w.End, 0) {
			return nil, toolFailed{"transkripsi gagal: waktu kata tidak valid"}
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
		return toolFailed{"Gemini tidak bisa dihubungi: " + msg}
	}
	if !strings.HasPrefix(msg, "Gemini") {
		msg = "Gemini: " + msg
	}
	return toolFailed{msg}
}
