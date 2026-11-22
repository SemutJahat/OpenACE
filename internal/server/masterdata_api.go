package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"openace/internal/masterdata"
	"openace/internal/store"
)

const (
	errNoCopywriting   = "copywriting tidak ditemukan"
	errNoVisualStyle   = "gaya visual tidak ditemukan"
	errMasterNameBad   = "nama harus 1 sampai 120 karakter"
	masterNameMax      = 120
	masterEmptySigJSON = "{}"
)

// frameNameRe is a stored frame file name such as 01.jpg.
var frameNameRe = regexp.MustCompile(`^\d{2}\.jpe?g$`)

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/copywritings", s.listCopywritings)
		mux.HandleFunc("GET /api/copywritings/{id}", s.getCopywriting)
		mux.HandleFunc("PUT /api/copywritings/{id}", s.putCopywriting)
		mux.HandleFunc("DELETE /api/copywritings/{id}", s.deleteCopywriting)
		mux.HandleFunc("GET /api/visual-styles", s.listVisualStyles)
		mux.HandleFunc("GET /api/visual-styles/{id}", s.getVisualStyle)
		mux.HandleFunc("PUT /api/visual-styles/{id}", s.putVisualStyle)
		mux.HandleFunc("DELETE /api/visual-styles/{id}", s.deleteVisualStyle)
		mux.HandleFunc("GET /api/visual-styles/{id}/frames/{name}", s.getVisualFrame)
		mux.HandleFunc("GET /api/visual-taxonomy", s.visualTaxonomy)
	})
}

type sourceJSON struct {
	Key      string `json:"key"`
	URL      string `json:"url"`
	Platform string `json:"platform"`
	Creator  string `json:"creator"`
	Title    string `json:"title"`
}

func sourceOut(s store.SourceInfo) sourceJSON {
	return sourceJSON{Key: s.Key, URL: s.URL, Platform: s.Platform, Creator: s.Creator, Title: s.Title}
}

func sigOut(b json.RawMessage) json.RawMessage {
	if len(b) == 0 {
		return json.RawMessage(masterEmptySigJSON)
	}
	return b
}

type copywritingJSON struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Language         string          `json:"language"`
	Source           sourceJSON      `json:"source"`
	Signature        json.RawMessage `json:"signature"`
	Format           string          `json:"format"`
	Transcript       string          `json:"transcript"`
	ProductionID     string          `json:"productionId"`
	ProductionExists bool            `json:"productionExists"`
	CreatedAt        time.Time       `json:"createdAt"`
	UpdatedAt        time.Time       `json:"updatedAt"`
}

func copywritingOut(c store.Copywriting, full bool) copywritingJSON {
	o := copywritingJSON{ID: c.ID, Name: c.Name, Language: c.Language, Source: sourceOut(c.Source),
		Signature: sigOut(c.Signature), ProductionID: c.ProductionID, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
	if full {
		o.Format, o.Transcript = c.Format, c.Transcript
	}
	return o
}

type visualStyleJSON struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Summary          string          `json:"summary"`
	Family           string          `json:"family"`
	ArtStyle         string          `json:"artStyle"`
	Signature        json.RawMessage `json:"signature"`
	Style            string          `json:"style"`
	Frames           []string        `json:"frames"`
	Sources          []sourceJSON    `json:"sources"`
	ProductionID     string          `json:"productionId"`
	ProductionExists bool            `json:"productionExists"`
	CreatedAt        time.Time       `json:"createdAt"`
	UpdatedAt        time.Time       `json:"updatedAt"`
}

func visualStyleOut(v store.VisualStyle, full bool) visualStyleJSON {
	o := visualStyleJSON{ID: v.ID, Name: v.Name, Summary: v.Summary, Family: v.Family, ArtStyle: v.ArtStyle,
		Signature: sigOut(v.Signature), Frames: v.Frames, Sources: make([]sourceJSON, 0, len(v.Sources)),
		ProductionID: v.ProductionID, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
	if o.Frames == nil {
		o.Frames = []string{}
	}
	for _, s := range v.Sources {
		o.Sources = append(o.Sources, sourceOut(s))
	}
	if full {
		o.Style = v.Style
	}
	return o
}

// productionExists reports whether production id is still in the store.
func (s *Server) productionExists(r *http.Request, id string) bool {
	if id == "" {
		return false
	}
	_, err := s.cfg.Store.GetProduction(r.Context(), id)
	return err == nil
}

// masterName trims and checks an entry name; ok is false for a bad one.
func masterName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	n := utf8.RuneCountInString(name)
	return name, n >= 1 && n <= masterNameMax
}

// writeMasterError answers a failed store call on a library entry.
func writeMasterError(w http.ResponseWriter, err error, notFound string) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, notFound)
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

func (s *Server) listCopywritings(w http.ResponseWriter, r *http.Request) {
	list, err := s.cfg.Store.ListCopywritings(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]copywritingJSON, 0, len(list))
	for _, c := range list {
		out = append(out, copywritingOut(c, false))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getCopywriting(w http.ResponseWriter, r *http.Request) {
	c, err := s.cfg.Store.GetCopywriting(r.Context(), r.PathValue("id"))
	if err != nil {
		writeMasterError(w, err, errNoCopywriting)
		return
	}
	o := copywritingOut(c, true)
	o.ProductionExists = s.productionExists(r, c.ProductionID)
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) putCopywriting(w http.ResponseWriter, r *http.Request) {
	var req struct{ Name, Format string }
	if !readJSON(w, r, &req) {
		return
	}
	name, ok := masterName(req.Name)
	if !ok {
		writeError(w, http.StatusBadRequest, errMasterNameBad)
		return
	}
	c, err := s.cfg.Store.UpdateCopywriting(r.Context(), r.PathValue("id"), name, req.Format)
	if err != nil {
		writeMasterError(w, err, errNoCopywriting)
		return
	}
	s.events.publish("copywriting", map[string]any{"id": c.ID, "deleted": false})
	o := copywritingOut(c, true)
	o.ProductionExists = s.productionExists(r, c.ProductionID)
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) deleteCopywriting(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.cfg.Store.DeleteCopywriting(r.Context(), id); err != nil {
		writeMasterError(w, err, errNoCopywriting)
		return
	}
	s.events.publish("copywriting", map[string]any{"id": id, "deleted": true})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listVisualStyles(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := s.cfg.Store.ListVisualStyles(r.Context(), q.Get("q"), q.Get("family"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]visualStyleJSON, 0, len(list))
	for _, v := range list {
		out = append(out, visualStyleOut(v, false))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getVisualStyle(w http.ResponseWriter, r *http.Request) {
	v, err := s.cfg.Store.GetVisualStyle(r.Context(), r.PathValue("id"))
	if err != nil {
		writeMasterError(w, err, errNoVisualStyle)
		return
	}
	o := visualStyleOut(v, true)
	o.ProductionExists = s.productionExists(r, v.ProductionID)
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) putVisualStyle(w http.ResponseWriter, r *http.Request) {
	var req struct{ Name, Summary, Style string }
	if !readJSON(w, r, &req) {
		return
	}
	name, ok := masterName(req.Name)
	if !ok {
		writeError(w, http.StatusBadRequest, errMasterNameBad)
		return
	}
	// The same cap as the agent's visual save.
	if utf8.RuneCountInString(req.Summary) > mdMaxSummary {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("summary paling banyak %d karakter", mdMaxSummary))
		return
	}
	v, err := s.cfg.Store.UpdateVisualStyle(r.Context(), r.PathValue("id"), name, req.Summary, req.Style)
	if err != nil {
		writeMasterError(w, err, errNoVisualStyle)
		return
	}
	s.events.publish("visualStyle", map[string]any{"id": v.ID, "deleted": false})
	o := visualStyleOut(v, true)
	o.ProductionExists = s.productionExists(r, v.ProductionID)
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) deleteVisualStyle(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.cfg.Store.DeleteVisualStyle(r.Context(), id); err != nil {
		writeMasterError(w, err, errNoVisualStyle)
		return
	}
	// ids are generated hex, but never join one that could climb out.
	if root := s.cfg.MasterDataRoot; root != "" && id != "" && filepath.Base(id) == id && id != "." && id != ".." {
		_ = os.RemoveAll(filepath.Join(root, "visual", id))
	}
	s.events.publish("visualStyle", map[string]any{"id": id, "deleted": true})
	w.WriteHeader(http.StatusNoContent)
}

// getVisualFrame serves one stored frame of a style.
func (s *Server) getVisualFrame(w http.ResponseWriter, r *http.Request) {
	root := s.cfg.MasterDataRoot
	if root == "" {
		writeError(w, http.StatusServiceUnavailable, errNoMasterData)
		return
	}
	name := r.PathValue("name")
	v, err := s.cfg.Store.GetVisualStyle(r.Context(), r.PathValue("id"))
	if err != nil || !frameNameRe.MatchString(name) || !containsString(v.Frames, name) {
		writeError(w, http.StatusNotFound, "frame tidak ditemukan")
		return
	}
	f, err := os.Open(filepath.Join(root, "visual", v.ID, name))
	if err != nil {
		writeError(w, http.StatusNotFound, "frame tidak ditemukan")
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "frame tidak ditemukan")
		return
	}
	// Agents wrote these bytes: never sniff them or run them as a page.
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	http.ServeContent(w, r, name, fi.ModTime(), f)
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (s *Server) visualTaxonomy(w http.ResponseWriter, r *http.Request) {
	type family struct {
		Name      string   `json:"name"`
		ArtStyles []string `json:"artStyles"`
	}
	out := make([]family, 0, len(masterdata.Families))
	for _, f := range masterdata.Families {
		styles := masterdata.ArtStyles[f]
		if styles == nil {
			styles = []string{}
		}
		out = append(out, family{Name: f, ArtStyles: styles})
	}
	writeJSON(w, http.StatusOK, map[string]any{"families": out})
}
