package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"openace/internal/masterdata"
	"openace/internal/store"
)

const (
	errNoPersona      = "persona not found"
	errPersonaName    = "name is required"
	errPersonaDescBig = "description must be at most 4000 characters"
	errLogoKind       = "the logo must be a PNG, JPEG, SVG, or WebP"
	errLogoBig        = "the logo is larger than 5 MB"
	errNoPersonaRoot  = "logo upload is not available on this server"
	personaDescMax    = 4000
	logoMaxBytes      = 5 << 20
)

// logoTypes maps an accepted logo extension to its content type.
var logoTypes = map[string]string{
	"png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg",
	"svg": "image/svg+xml", "webp": "image/webp",
}

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/personas", s.listPersonas)
		mux.HandleFunc("POST /api/personas", s.createPersona)
		mux.HandleFunc("GET /api/personas/{id}", s.getPersona)
		mux.HandleFunc("PUT /api/personas/{id}", s.putPersona)
		mux.HandleFunc("DELETE /api/personas/{id}", s.deletePersona)
		mux.HandleFunc("PUT /api/personas/{id}/logo", s.putPersonaLogo)
		mux.HandleFunc("GET /api/personas/{id}/logo", s.getPersonaLogo)
	})
}

type personaJSON struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Identity    json.RawMessage `json:"identity"`
	Logo        bool            `json:"logo"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

func personaOut(p store.Persona) personaJSON {
	id := p.Identity
	if len(id) == 0 {
		id = json.RawMessage("{}")
	}
	return personaJSON{ID: p.ID, Name: p.Name, Description: p.Description, Identity: id,
		Logo: p.Logo != "", CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
}

// personaBody reads and validates a create or update body; the returned
// persona carries the cleaned identity.
func personaBody(w http.ResponseWriter, r *http.Request) (store.Persona, bool) {
	var req struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Identity    json.RawMessage `json:"identity"`
	}
	if !readJSON(w, r, &req) {
		return store.Persona{}, false
	}
	name := strings.TrimSpace(req.Name)
	if n := utf8.RuneCountInString(name); n < 1 || n > masterNameMax {
		writeError(w, http.StatusBadRequest, errPersonaName)
		return store.Persona{}, false
	}
	if utf8.RuneCountInString(req.Description) > personaDescMax {
		writeError(w, http.StatusBadRequest, errPersonaDescBig)
		return store.Persona{}, false
	}
	var ident masterdata.PersonaIdentity
	if len(bytes.TrimSpace(req.Identity)) > 0 && !bytes.Equal(bytes.TrimSpace(req.Identity), []byte("null")) {
		if err := json.Unmarshal(req.Identity, &ident); err != nil {
			writeError(w, http.StatusBadRequest, "invalid identity: "+err.Error())
			return store.Persona{}, false
		}
	}
	if err := ident.Clean(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return store.Persona{}, false
	}
	b, err := json.Marshal(ident)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return store.Persona{}, false
	}
	return store.Persona{Name: name, Description: req.Description, Identity: b}, true
}

func (s *Server) listPersonas(w http.ResponseWriter, r *http.Request) {
	list, err := s.cfg.Store.ListPersonas(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]personaJSON, 0, len(list))
	for _, p := range list {
		out = append(out, personaOut(p))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createPersona(w http.ResponseWriter, r *http.Request) {
	in, ok := personaBody(w, r)
	if !ok {
		return
	}
	p, err := s.cfg.Store.CreatePersona(r.Context(), in)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.events.publish("persona", map[string]any{"id": p.ID, "deleted": false})
	writeJSON(w, http.StatusCreated, personaOut(p))
}

// getPersona answers one persona with its linked social accounts.
func (s *Server) getPersona(w http.ResponseWriter, r *http.Request) {
	p, err := s.cfg.Store.GetPersona(r.Context(), r.PathValue("id"))
	if err != nil {
		writeMasterError(w, err, errNoPersona)
		return
	}
	accts, err := s.socialAccountsOf(r.Context(), p.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, struct {
		personaJSON
		SocialAccounts []socialAccountJSON `json:"socialAccounts"`
	}{personaOut(p), accts})
}

func (s *Server) putPersona(w http.ResponseWriter, r *http.Request) {
	in, ok := personaBody(w, r)
	if !ok {
		return
	}
	in.ID = r.PathValue("id")
	p, err := s.cfg.Store.UpdatePersona(r.Context(), in)
	if err != nil {
		writeMasterError(w, err, errNoPersona)
		return
	}
	s.events.publish("persona", map[string]any{"id": p.ID, "deleted": false})
	writeJSON(w, http.StatusOK, personaOut(p))
}

// personaDir is the logo folder of persona id, "" when it must not be used.
func (s *Server) personaDir(id string) string {
	root := s.cfg.PersonasRoot
	if root == "" || id == "" || filepath.Base(id) != id || id == "." || id == ".." {
		return ""
	}
	return filepath.Join(root, id)
}

func (s *Server) deletePersona(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.cfg.Store.DeletePersona(r.Context(), id); err != nil {
		writeMasterError(w, err, errNoPersona)
		return
	}
	// ids are generated hex, but never join one that could climb out.
	if dir := s.personaDir(id); dir != "" {
		_ = os.RemoveAll(dir)
	}
	s.events.publish("persona", map[string]any{"id": id, "deleted": true})
	w.WriteHeader(http.StatusNoContent)
}

// logoMatches reports whether head (the start of the file) is a valid logo
// of extension ext.
func logoMatches(ext string, head []byte) bool {
	switch ext {
	case "png":
		return bytes.HasPrefix(head, []byte("\x89PNG"))
	case "jpg", "jpeg":
		return bytes.HasPrefix(head, []byte{0xFF, 0xD8, 0xFF})
	case "webp":
		return len(head) >= 12 && bytes.HasPrefix(head, []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP"))
	case "svg":
		t := bytes.TrimSpace(bytes.TrimPrefix(head, []byte("\xef\xbb\xbf")))
		low := bytes.ToLower(t)
		return (bytes.HasPrefix(low, []byte("<svg")) || bytes.HasPrefix(low, []byte("<?xml"))) && bytes.Contains(low, []byte("<svg"))
	}
	return false
}

func (s *Server) putPersonaLogo(w http.ResponseWriter, r *http.Request) {
	if s.cfg.PersonasRoot == "" {
		writeError(w, http.StatusServiceUnavailable, errNoPersonaRoot)
		return
	}
	id := r.PathValue("id")
	if _, err := s.cfg.Store.GetPersona(r.Context(), id); err != nil {
		writeMasterError(w, err, errNoPersona)
		return
	}
	dir := s.personaDir(id)
	if dir == "" {
		writeError(w, http.StatusNotFound, errNoPersona)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, logoMaxBytes+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "the body must be multipart with a file field")
		return
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, errNoFileField)
			return
		}
		if err != nil {
			uploadFail(w, logoReadErr(err))
			return
		}
		if part.FormName() != "file" {
			part.Close()
			continue
		}
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(partFileName(part)), "."))
		data, err := io.ReadAll(io.LimitReader(part, logoMaxBytes+1))
		part.Close()
		if err != nil {
			uploadFail(w, logoReadErr(err))
			return
		}
		if len(data) > logoMaxBytes {
			writeError(w, http.StatusRequestEntityTooLarge, errLogoBig)
			return
		}
		if logoTypes[ext] == "" || !logoMatches(ext, data) {
			writeError(w, http.StatusBadRequest, errLogoKind)
			return
		}
		name := "logo." + ext
		if err := writeLogo(dir, name, data); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := s.cfg.Store.SetPersonaLogo(r.Context(), id, name); err != nil {
			writeMasterError(w, err, errNoPersona)
			return
		}
		p, err := s.cfg.Store.GetPersona(r.Context(), id)
		if err != nil {
			writeMasterError(w, err, errNoPersona)
			return
		}
		s.events.publish("persona", map[string]any{"id": id, "deleted": false})
		writeJSON(w, http.StatusOK, personaOut(p))
		return
	}
}

func logoReadErr(err error) error {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return tooLarge{errLogoBig}
	}
	return badInput{"could not read the upload: " + err.Error()}
}

// writeLogo stores data as dir/name through a temp file and removes any
// other logo.* beside it.
func writeLogo(dir, name string, data []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "logo-*.part")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp.Name())
		return errors.Join(werr, cerr)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if e.Name() != name && strings.HasPrefix(e.Name(), "logo.") {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	return nil
}

func (s *Server) getPersonaLogo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if s.cfg.PersonasRoot == "" {
		writeError(w, http.StatusServiceUnavailable, errNoPersonaRoot)
		return
	}
	p, err := s.cfg.Store.GetPersona(r.Context(), r.PathValue("id"))
	if err != nil {
		writeMasterError(w, err, errNoPersona)
		return
	}
	ext := strings.TrimPrefix(filepath.Ext(p.Logo), ".")
	ct := logoTypes[ext]
	dir := s.personaDir(p.ID)
	if p.Logo == "" || ct == "" || dir == "" || p.Logo != filepath.Base(p.Logo) {
		writeError(w, http.StatusNotFound, "logo not found")
		return
	}
	f, err := os.Open(filepath.Join(dir, p.Logo))
	if err != nil {
		writeError(w, http.StatusNotFound, "logo not found")
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "logo not found")
		return
	}
	w.Header().Set("Content-Type", ct)
	if ext == "svg" {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	}
	http.ServeContent(w, r, p.Logo, fi.ModTime(), f)
}
