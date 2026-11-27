package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"openace/internal/masterdata"
	"openace/internal/store"
)

// Caps on what the master data actions read from the production.
const (
	mdMaxSignature  = 16 << 10
	mdMaxText       = 256 << 10
	mdMaxTranscript = 1 << 20
	mdMaxFrame      = 5 << 20
	mdMaxFrames     = 12
	mdMaxSources    = 10
	// mdMinVisualSources: a visual style is concluded from videos sharing one look.
	mdMinVisualSources = 2
	mdMaxName          = 120
	mdMaxArtStyle      = 80
	mdMaxSummary       = 1000

	errNoMasterData = "the master data library is not available yet"
)

const (
	skillCopywriting = "copywriting-format"
	skillVisual      = "visual-style-analysis"
)

func init() {
	agentTools["copywriting-check"] = (*Server).agentCopywritingCheck
	agentTools["copywriting-list"] = (*Server).agentCopywritingList
	agentTools["copywriting-save"] = (*Server).agentCopywritingSave
	agentTools["copywriting-skip"] = (*Server).agentCopywritingSkip
	agentTools["visual-check"] = (*Server).agentVisualCheck
	agentTools["visual-list"] = (*Server).agentVisualList
	agentTools["visual-save"] = (*Server).agentVisualSave
	agentTools["visual-skip"] = (*Server).agentVisualSkip
}

// mdDone answers a master data action: a clash with an existing entry or
// analysed video is 409 with its message, anything else as agentDone.
func (s *Server) mdDone(w http.ResponseWriter, err error, v any) {
	if err != nil && errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.agentDone(w, err, v)
}

// mdRead resolves rel inside production p and reads it, at most max bytes.
func mdRead(p store.Production, rel string, max int64) ([]byte, error) {
	abs, err := inputFile(p, rel)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, badInput{errFileAbsent + ": " + rel}
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, badInput{fmt.Sprintf("file %s is larger than %d KiB", rel, max>>10)}
	}
	return b, nil
}

// mdSource reads <folder>/meta.json of production p into a source.
func mdSource(p store.Production, folder string) (store.SourceInfo, error) {
	if strings.TrimSpace(folder) == "" {
		return store.SourceInfo{}, badInput{"source is required"}
	}
	b, err := mdRead(p, filepath.ToSlash(filepath.Join(folder, "meta.json")), 64<<10)
	if err != nil {
		return store.SourceInfo{}, err
	}
	key, src, err := masterdata.SourceKeyFromMeta(b)
	if err != nil {
		return store.SourceInfo{}, badInput{"meta.json in " + folder + " is not recognized: " + err.Error()}
	}
	return store.SourceInfo{Key: key, URL: src.URL, Platform: src.Platform, Creator: src.Creator, Title: src.Title}, nil
}

// mdSources resolves 1..10 source folders, dropping repeats of a key.
func mdSources(p store.Production, folders []string) ([]store.SourceInfo, error) {
	if len(folders) < 1 || len(folders) > mdMaxSources {
		return nil, badInput{fmt.Sprintf("sources must be 1 to %d folders", mdMaxSources)}
	}
	var out []store.SourceInfo
	seen := map[string]bool{}
	for _, f := range folders {
		si, err := mdSource(p, f)
		if err != nil {
			return nil, err
		}
		if !seen[si.Key] {
			seen[si.Key] = true
			out = append(out, si)
		}
	}
	return out, nil
}

func mdKeys(srcs []store.SourceInfo) []string {
	keys := make([]string, len(srcs))
	for i, s := range srcs {
		keys[i] = s.Key
	}
	return keys
}

// mdName checks an entry name: 1..max characters once trimmed.
func mdName(name string, max int) (string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > max {
		return "", badInput{fmt.Sprintf("name must be 1 to %d characters", max)}
	}
	return name, nil
}

// mdSignature reads the signature file rel into v (v a pointer) and returns
// v's canonical JSON; trailing data after the object is refused.
func mdSignature(p store.Production, rel string, v any) (json.RawMessage, error) {
	b, err := mdRead(p, rel, mdMaxSignature)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return nil, badInput{"signature is not valid JSON: " + err.Error()}
	}
	// The stored form is the validated struct re-marshalled, never the
	// file's bytes.
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

type mdCheckRequest struct {
	Source string `json:"source"`
}

type mdCheckResult struct {
	Key       string `json:"key"`
	Status    string `json:"status"`
	Result    string `json:"result"`
	EntryID   string `json:"entryId"`
	EntryName string `json:"entryName"`
}

func (s *Server) mdCheck(w http.ResponseWriter, r *http.Request, b agentBody, tool, skill, kind string) {
	var in mdCheckRequest
	if err := json.Unmarshal(b.Raw, &in); err != nil {
		s.agentDone(w, badInput{"invalid JSON"}, nil)
		return
	}
	_, p, err := s.agentToolTask(r.Context(), b, tool, skill)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	src, err := mdSource(p, in.Source)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	seen, ok, err := s.cfg.Store.LookupSeen(r.Context(), kind, src.Key)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	res := mdCheckResult{Key: src.Key, Status: "baru"}
	if ok {
		res = mdCheckResult{Key: src.Key, Status: "sudah", Result: seen.Result, EntryID: seen.EntryID, EntryName: seen.EntryName}
	}
	s.agentDone(w, nil, res)
}

type mdSkipRequest struct {
	Sources []string `json:"sources"`
	SameAs  string   `json:"sameAs"`
}

func (s *Server) mdSkip(w http.ResponseWriter, r *http.Request, b agentBody, tool, skill, kind, event string,
	name func(id string) (string, error)) {
	var in mdSkipRequest
	if err := json.Unmarshal(b.Raw, &in); err != nil {
		s.agentDone(w, badInput{"invalid JSON"}, nil)
		return
	}
	_, p, err := s.agentToolTask(r.Context(), b, tool, skill)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	srcs, err := mdSources(p, in.Sources)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	entry, err := name(in.SameAs)
	if errors.Is(err, store.ErrNotFound) {
		s.agentDone(w, badInput{"entry " + in.SameAs + " does not exist"}, nil)
		return
	}
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	if err := s.cfg.Store.RecordSeen(r.Context(), kind, mdKeys(srcs), "same", in.SameAs); err != nil {
		s.agentDone(w, err, nil)
		return
	}
	s.events.publish(event, map[string]string{"id": in.SameAs})
	s.agentDone(w, nil, map[string]string{"name": entry})
}

type mdListItem struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Signature json.RawMessage `json:"signature"`
	Family    string          `json:"family,omitempty"`
	ArtStyle  string          `json:"artStyle,omitempty"`
}

type mdSaved struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// --- copywriting ---

func (s *Server) agentCopywritingCheck(w http.ResponseWriter, r *http.Request, b agentBody) {
	s.mdCheck(w, r, b, "copywriting-check", skillCopywriting, "copywriting")
}

func (s *Server) agentVisualCheck(w http.ResponseWriter, r *http.Request, b agentBody) {
	s.mdCheck(w, r, b, "visual-check", skillVisual, "visual")
}

func (s *Server) agentCopywritingSkip(w http.ResponseWriter, r *http.Request, b agentBody) {
	s.mdSkip(w, r, b, "copywriting-skip", skillCopywriting, "copywriting", "copywriting", func(id string) (string, error) {
		c, err := s.cfg.Store.GetCopywriting(r.Context(), id)
		return c.Name, err
	})
}

func (s *Server) agentVisualSkip(w http.ResponseWriter, r *http.Request, b agentBody) {
	s.mdSkip(w, r, b, "visual-skip", skillVisual, "visual", "visualStyle", func(id string) (string, error) {
		v, err := s.cfg.Store.GetVisualStyle(r.Context(), id)
		return v.Name, err
	})
}

func (s *Server) agentCopywritingList(w http.ResponseWriter, r *http.Request, b agentBody) {
	if _, _, err := s.agentToolTask(r.Context(), b, "copywriting-list", skillCopywriting); err != nil {
		s.agentDone(w, err, nil)
		return
	}
	list, err := s.cfg.Store.ListCopywritings(r.Context(), "")
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	out := make([]mdListItem, 0, len(list))
	for _, c := range list {
		out = append(out, mdListItem{ID: c.ID, Name: c.Name, Signature: c.Signature})
	}
	s.agentDone(w, nil, out)
}

func (s *Server) agentVisualList(w http.ResponseWriter, r *http.Request, b agentBody) {
	if _, _, err := s.agentToolTask(r.Context(), b, "visual-list", skillVisual); err != nil {
		s.agentDone(w, err, nil)
		return
	}
	list, err := s.cfg.Store.ListVisualStyles(r.Context(), "", "")
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	out := make([]mdListItem, 0, len(list))
	for _, v := range list {
		out = append(out, mdListItem{ID: v.ID, Name: v.Name, Signature: v.Signature, Family: v.Family, ArtStyle: v.ArtStyle})
	}
	s.agentDone(w, nil, out)
}

type copywritingSaveRequest struct {
	Source     string `json:"source"`
	Name       string `json:"name"`
	Language   string `json:"language"`
	Signature  string `json:"signature"`
	Format     string `json:"format"`
	Transcript string `json:"transcript"`
}

func (s *Server) agentCopywritingSave(w http.ResponseWriter, r *http.Request, b agentBody) {
	var in copywritingSaveRequest
	if err := json.Unmarshal(b.Raw, &in); err != nil {
		s.agentDone(w, badInput{"invalid JSON"}, nil)
		return
	}
	_, p, err := s.agentToolTask(r.Context(), b, "copywriting-save", skillCopywriting)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	res, err := s.saveCopywriting(r, p, in)
	s.mdDone(w, err, res)
}

func (s *Server) saveCopywriting(r *http.Request, p store.Production, in copywritingSaveRequest) (any, error) {
	name, err := mdName(in.Name, mdMaxName)
	if err != nil {
		return nil, err
	}
	lang := strings.TrimSpace(in.Language)
	if !langRe.MatchString(lang) {
		return nil, badInput{"language is not a valid language code"}
	}
	src, err := mdSource(p, in.Source)
	if err != nil {
		return nil, err
	}
	var sig masterdata.CopySignature
	if _, err := mdSignature(p, in.Signature, &sig); err != nil {
		return nil, err
	}
	if err := sig.Validate(); err != nil {
		return nil, badInput{"signature: " + err.Error()}
	}
	// Blank structure items are dropped from the stored signature too.
	sig = sig.Compact()
	raw, err := json.Marshal(sig)
	if err != nil {
		return nil, err
	}
	format, err := mdRead(p, in.Format, mdMaxText)
	if err != nil {
		return nil, err
	}
	transcript, err := mdRead(p, in.Transcript, mdMaxTranscript)
	if err != nil {
		return nil, err
	}
	c, err := s.cfg.Store.CreateCopywriting(r.Context(), store.Copywriting{
		Name: name, Language: lang, Source: src, Signature: raw, SigKey: masterdata.CopyKey(sig),
		Format: string(format), Transcript: string(transcript), ProductionID: p.ID,
	})
	if err != nil {
		return nil, err
	}
	s.events.publish("copywriting", map[string]string{"id": c.ID})
	return mdSaved{ID: c.ID, Name: c.Name}, nil
}

// --- visual ---

type visualSaveRequest struct {
	Name      string   `json:"name"`
	Summary   string   `json:"summary"`
	Family    string   `json:"family"`
	ArtStyle  string   `json:"artStyle"`
	Signature string   `json:"signature"`
	Style     string   `json:"style"`
	Sources   []string `json:"sources"`
	Frames    []string `json:"frames"`
}

func (s *Server) agentVisualSave(w http.ResponseWriter, r *http.Request, b agentBody) {
	var in visualSaveRequest
	if err := json.Unmarshal(b.Raw, &in); err != nil {
		s.agentDone(w, badInput{"invalid JSON"}, nil)
		return
	}
	_, p, err := s.agentToolTask(r.Context(), b, "visual-save", skillVisual)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	if s.cfg.MasterDataRoot == "" {
		writeError(w, http.StatusServiceUnavailable, errNoMasterData)
		return
	}
	res, err := s.saveVisual(r, p, in)
	s.mdDone(w, err, res)
}

func (s *Server) saveVisual(r *http.Request, p store.Production, in visualSaveRequest) (any, error) {
	if has, err := s.cfg.Store.HasVisualStyleForProduction(r.Context(), p.ID); err != nil {
		return nil, err
	} else if has {
		return nil, badInput{"this job has already saved a visual style"}
	}
	name, err := mdName(in.Name, mdMaxName)
	if err != nil {
		return nil, err
	}
	family, ok := masterdata.CanonicalFamily(in.Family)
	if !ok {
		return nil, badInput{"unknown family"}
	}
	art := strings.TrimSpace(in.ArtStyle)
	if n := utf8.RuneCountInString(art); n < 1 || n > mdMaxArtStyle {
		return nil, badInput{fmt.Sprintf("artStyle must be 1 to %d characters", mdMaxArtStyle)}
	}
	summary := strings.TrimSpace(in.Summary)
	if utf8.RuneCountInString(summary) > mdMaxSummary {
		return nil, badInput{fmt.Sprintf("summary must be at most %d characters", mdMaxSummary)}
	}
	srcs, err := mdSources(p, in.Sources)
	if err != nil {
		return nil, err
	}
	if len(srcs) < mdMinVisualSources {
		return nil, badInput{"a visual style needs at least 2 source videos with the same look"}
	}
	if len(in.Frames) < 1 || len(in.Frames) > mdMaxFrames {
		return nil, badInput{fmt.Sprintf("frames must be 1 to %d files", mdMaxFrames)}
	}
	var sig masterdata.VisualSignature
	raw, err := mdSignature(p, in.Signature, &sig)
	if err != nil {
		return nil, err
	}
	if err := sig.Validate(); err != nil {
		return nil, badInput{"signature: " + err.Error()}
	}
	style, err := mdRead(p, in.Style, mdMaxText)
	if err != nil {
		return nil, err
	}
	// Every frame is checked before anything is created.
	frames := make([]string, len(in.Frames))
	for i, rel := range in.Frames {
		if ext := strings.ToLower(filepath.Ext(rel)); ext != ".jpg" && ext != ".jpeg" {
			return nil, badInput{"frame must have the extension jpg or jpeg: " + rel}
		}
		abs, err := inputFile(p, rel)
		if err != nil {
			return nil, err
		}
		if fi, err := os.Stat(abs); err != nil || fi.Size() > mdMaxFrame {
			return nil, badInput{fmt.Sprintf("frame %s is larger than %d MiB", rel, mdMaxFrame>>20)}
		}
		frames[i] = fmt.Sprintf("%02d.jpg", i+1)
	}

	base := filepath.Join(s.cfg.MasterDataRoot, "visual")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(base, ".tmp-")
	if err != nil {
		return nil, err
	}
	for i, rel := range in.Frames {
		abs, err := inputFile(p, rel)
		if err == nil {
			err = copyFrame(abs, filepath.Join(tmp, frames[i]))
		}
		if err != nil {
			os.RemoveAll(tmp)
			return nil, err
		}
	}
	v, err := s.cfg.Store.CreateVisualStyle(r.Context(), store.VisualStyle{
		Name: name, Summary: summary, Family: family, ArtStyle: art, Signature: raw,
		SigKey: masterdata.VisualKey(family, art), Style: string(style), Frames: frames,
		ProductionID: p.ID, Sources: srcs,
	})
	if err != nil {
		os.RemoveAll(tmp)
		return nil, err
	}
	if err := os.Rename(tmp, filepath.Join(base, v.ID)); err != nil {
		os.RemoveAll(tmp)
		if derr := s.cfg.Store.DeleteVisualStyle(r.Context(), v.ID); derr != nil {
			return nil, errors.Join(err, derr)
		}
		return nil, err
	}
	s.events.publish("visualStyle", map[string]string{"id": v.ID})
	return mdSaved{ID: v.ID, Name: v.Name}, nil
}

// copyFrame copies the file at from to the new file to.
func copyFrame(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, io.LimitReader(src, mdMaxFrame+1)); err != nil {
		dst.Close()
		return err
	}
	return dst.Close()
}
