package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"openace/internal/catalog"
	"openace/internal/skills"
	"openace/internal/store"
)

const (
	errNoLibrary = "perpustakaan peran belum tersedia"
	errNoSkills  = "perpustakaan skill belum tersedia"
	// maxSkillBytes caps a SKILL.md written through the API.
	maxSkillBytes = 256 << 10
)

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/roles", s.listRoles)
		mux.HandleFunc("PUT /api/roles/{id}", s.putRole)
		mux.HandleFunc("DELETE /api/roles/{id}", s.deleteRole)
		mux.HandleFunc("GET /api/teams", s.listTeams)
		mux.HandleFunc("PUT /api/teams/{id}", s.putTeam)
		mux.HandleFunc("DELETE /api/teams/{id}", s.deleteTeam)
		mux.HandleFunc("GET /api/skills", s.listSkills)
		mux.HandleFunc("GET /api/skills/{name}", s.getSkill)
		mux.HandleFunc("PUT /api/skills/{name}", s.putSkill)
		mux.HandleFunc("POST /api/skills/import", s.importSkill)
		mux.HandleFunc("POST /api/skills/{name}/reset", s.resetSkill)
		mux.HandleFunc("DELETE /api/skills/{name}", s.deleteSkill)
	})
	agentTools["skill-show"] = (*Server).agentSkillShow
	agentTools["skill-path"] = (*Server).agentSkillPath
}

// SkillExists reports whether a skill is in l: the Library's skill check.
func SkillExists(l *skills.Library) func(string) bool {
	return func(name string) bool {
		_, _, err := l.Get(name)
		return err == nil
	}
}

// SkillInfo returns a skill's description from l: the Engine's SkillInfo.
func SkillInfo(l *skills.Library) func(string) (string, bool) {
	return func(name string) (string, bool) {
		sk, _, err := l.Get(name)
		if err != nil {
			return "", false
		}
		return sk.Description, true
	}
}

// roleName is the name of role id, or "" when there is no such role. It
// runs with the pipeline's lock held (through taskChanged), so it only
// reads the store.
func (s *Server) roleName(id string) string {
	if s.cfg.Library != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if r, err := s.cfg.Library.Role(ctx, id); err == nil {
			return r.Name
		}
		return ""
	}
	r, _ := catalog.FindRole(id)
	return r.Name
}

// libraryOr503 returns the Library, or writes 503 when there is none.
func (s *Server) libraryOr503(w http.ResponseWriter) *catalog.Library {
	if s.cfg.Library == nil {
		writeError(w, http.StatusServiceUnavailable, errNoLibrary)
	}
	return s.cfg.Library
}

// skillsOr503 returns the skill library, or writes 503 when there is none.
func (s *Server) skillsOr503(w http.ResponseWriter) *skills.Library {
	if s.cfg.Skills == nil {
		writeError(w, http.StatusServiceUnavailable, errNoSkills)
	}
	return s.cfg.Skills
}

// writeCatalogError answers a failed Library call.
func writeCatalogError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, catalog.ErrInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, catalog.ErrInUse):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, catalog.ErrNotFound):
		writeError(w, http.StatusNotFound, "tidak ditemukan")
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

// writeSkillError answers a failed skill library call.
func writeSkillError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, skills.ErrInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, skills.ErrExists), errors.Is(err, skills.ErrBuiltin):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, skills.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

type roleJSON struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Goal             string   `json:"goal"`
	Instructions     string   `json:"instructions"`
	Outputs          []string `json:"outputs"`
	Skills           []string `json:"skills"`
	DefaultProfileID string   `json:"defaultProfileId"`
	InUse            bool     `json:"inUse"`
	// UsesImages is output only: the role's instructions or one of its
	// skills runs `openace image`, so a team may pick its image engine.
	UsesImages bool `json:"usesImages"`
}

func (s *Server) roleJSON(ctx context.Context, r catalog.Role) (roleJSON, error) {
	in, err := s.cfg.Store.RoleInUse(ctx, r.ID)
	return roleJSON{ID: r.ID, Name: r.Name, Goal: r.Goal, Instructions: r.Instructions, Outputs: orEmpty(r.Outputs),
		Skills: orEmpty(r.Skills), DefaultProfileID: r.DefaultProfileID, InUse: in, UsesImages: s.roleUsesImages(r)}, err
}

// runsImageTool reports whether text tells an agent to run the image tool.
func runsImageTool(text string) bool {
	return strings.Contains(text, `$OPENACE_BIN" image`) || strings.Contains(text, "openace image")
}

// roleUsesImages reports whether the role's instructions or any of its
// skills (as stored now, so owner edits count) run the image tool. A skill
// that cannot be read counts as not using images.
func (s *Server) roleUsesImages(r catalog.Role) bool {
	if runsImageTool(r.Instructions) {
		return true
	}
	if s.cfg.Skills == nil {
		return false
	}
	for _, name := range r.Skills {
		if _, content, err := s.cfg.Skills.Get(name); err == nil && runsImageTool(content) {
			return true
		}
	}
	return false
}

func (s *Server) listRoles(w http.ResponseWriter, r *http.Request) {
	lib := s.libraryOr503(w)
	if lib == nil {
		return
	}
	roles, err := lib.Roles(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]roleJSON, 0, len(roles))
	for _, ro := range roles {
		rj, err := s.roleJSON(r.Context(), ro)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out = append(out, rj)
	}
	writeJSON(w, http.StatusOK, out)
}

// putRole creates or replaces the role named in the path.
func (s *Server) putRole(w http.ResponseWriter, r *http.Request) {
	lib := s.libraryOr503(w)
	if lib == nil {
		return
	}
	var req roleJSON
	if !readJSON(w, r, &req) {
		return
	}
	ro := catalog.Role{ID: r.PathValue("id"), Name: strings.TrimSpace(req.Name), Goal: req.Goal, Instructions: req.Instructions,
		Outputs: req.Outputs, Skills: req.Skills, DefaultProfileID: strings.TrimSpace(req.DefaultProfileID)}
	if err := lib.SaveRole(r.Context(), ro); err != nil {
		writeCatalogError(w, err)
		return
	}
	saved, err := lib.Role(r.Context(), ro.ID)
	if err != nil {
		writeCatalogError(w, err)
		return
	}
	rj, err := s.roleJSON(r.Context(), saved)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rj)
}

func (s *Server) deleteRole(w http.ResponseWriter, r *http.Request) {
	lib := s.libraryOr503(w)
	if lib == nil {
		return
	}
	if err := lib.DeleteRole(r.Context(), r.PathValue("id")); err != nil {
		writeCatalogError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type stageJSON struct {
	ID      string   `json:"id"`
	Role    string   `json:"role"`
	After   []string `json:"after"`
	Outputs []string `json:"outputs,omitempty"`
}

type teamJSON struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	ContentType  string            `json:"contentType"`
	Stages       []stageJSON       `json:"stages"`
	Roles        map[string]string `json:"roles"`
	ImageEngines map[string]string `json:"imageEngines"`
	Builtin      bool              `json:"builtin"`
}

func orEmptyMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

func newTeamJSON(t catalog.Team) teamJSON {
	stages := make([]stageJSON, 0, len(t.Stages))
	for _, st := range t.Stages {
		stages = append(stages, stageJSON{ID: st.ID, Role: st.Role, After: orEmpty(st.After), Outputs: st.Outputs})
	}
	return teamJSON{ID: t.ID, Name: t.Name, ContentType: t.ContentType, Stages: stages,
		Roles: orEmptyMap(t.Roles), ImageEngines: orEmptyMap(t.ImageEngines), Builtin: t.Builtin}
}

func (s *Server) listTeams(w http.ResponseWriter, r *http.Request) {
	lib := s.libraryOr503(w)
	if lib == nil {
		return
	}
	teams, err := lib.Teams(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]teamJSON, 0, len(teams))
	for _, t := range teams {
		out = append(out, newTeamJSON(t))
	}
	writeJSON(w, http.StatusOK, out)
}

// putTeam creates or replaces the team named in the path. Whether a team is
// built in is kept from the store, never taken from the request.
func (s *Server) putTeam(w http.ResponseWriter, r *http.Request) {
	lib := s.libraryOr503(w)
	if lib == nil {
		return
	}
	var req teamJSON
	if !readJSON(w, r, &req) {
		return
	}
	if len(req.Stages) == 0 {
		writeError(w, http.StatusBadRequest, "team harus punya minimal satu tahap")
		return
	}
	ctx := r.Context()
	engines := map[string]string{}
	for role, id := range req.ImageEngines {
		if id = strings.TrimSpace(id); id == "" {
			continue
		}
		engines[role] = id
		if _, err := s.cfg.Store.GetImageEngine(ctx, id); errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, "mesin gambar untuk peran "+role+" tidak dikenal: "+id)
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	t := catalog.Team{ID: r.PathValue("id"), Name: strings.TrimSpace(req.Name), ContentType: strings.TrimSpace(req.ContentType),
		Roles: req.Roles, ImageEngines: engines}
	for _, st := range req.Stages {
		t.Stages = append(t.Stages, catalog.Stage{ID: strings.TrimSpace(st.ID), Role: strings.TrimSpace(st.Role), After: st.After, Outputs: st.Outputs})
	}
	old, err := lib.Team(ctx, t.ID)
	switch {
	case err == nil:
		t.Builtin = old.Builtin
	case !errors.Is(err, catalog.ErrNotFound):
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := lib.SaveTeam(ctx, t); err != nil {
		writeCatalogError(w, err)
		return
	}
	saved, err := lib.Team(ctx, t.ID)
	if err != nil {
		writeCatalogError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, newTeamJSON(saved))
}

func (s *Server) deleteTeam(w http.ResponseWriter, r *http.Request) {
	lib := s.libraryOr503(w)
	if lib == nil {
		return
	}
	ctx := r.Context()
	t, err := lib.Team(ctx, r.PathValue("id"))
	if err != nil {
		writeCatalogError(w, err)
		return
	}
	if t.Builtin {
		writeError(w, http.StatusConflict, "team bawaan tidak bisa dihapus")
		return
	}
	if err := lib.DeleteTeam(ctx, t.ID); err != nil {
		writeCatalogError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// skillJSON is a skill without its folder: the absolute path stays on the
// server side (only `openace skill path` hands it to agents).
type skillJSON struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Content     *string `json:"content,omitempty"`
	Builtin     bool    `json:"builtin"`
	Edited      bool    `json:"edited"`
}

func newSkillJSON(sk skills.Skill) skillJSON {
	return skillJSON{Name: sk.Name, Description: sk.Description, Builtin: sk.Builtin, Edited: sk.Edited}
}

func (s *Server) listSkills(w http.ResponseWriter, r *http.Request) {
	lib := s.skillsOr503(w)
	if lib == nil {
		return
	}
	list, err := lib.List()
	if err != nil {
		writeSkillError(w, err)
		return
	}
	out := make([]skillJSON, 0, len(list))
	for _, sk := range list {
		out = append(out, newSkillJSON(sk))
	}
	writeJSON(w, http.StatusOK, out)
}

// writeSkill answers with skill name, its content included.
func writeSkill(w http.ResponseWriter, lib *skills.Library, name string, code int) {
	sk, content, err := lib.Get(name)
	if err != nil {
		writeSkillError(w, err)
		return
	}
	j := newSkillJSON(sk)
	j.Content = &content
	writeJSON(w, code, j)
}

func (s *Server) getSkill(w http.ResponseWriter, r *http.Request) {
	lib := s.skillsOr503(w)
	if lib == nil {
		return
	}
	writeSkill(w, lib, r.PathValue("name"), http.StatusOK)
}

// putSkill writes SKILL.md of the skill named in the path, creating it.
func (s *Server) putSkill(w http.ResponseWriter, r *http.Request) {
	lib := s.skillsOr503(w)
	if lib == nil {
		return
	}
	var req struct {
		Content string `json:"content"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if len(req.Content) > maxSkillBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "isi skill terlalu besar (maks. 256 KiB)")
		return
	}
	name := r.PathValue("name")
	if err := lib.Put(name, req.Content); err != nil {
		writeSkillError(w, err)
		return
	}
	writeSkill(w, lib, name, http.StatusOK)
}

// importSkill copies a Claude-format skill folder on this machine into the
// library.
func (s *Server) importSkill(w http.ResponseWriter, r *http.Request) {
	lib := s.skillsOr503(w)
	if lib == nil {
		return
	}
	var req struct {
		Dir string `json:"dir"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	dir := strings.TrimSpace(req.Dir)
	if dir == "" || !filepath.IsAbs(dir) {
		writeError(w, http.StatusBadRequest, "folder skill harus path absolut")
		return
	}
	sk, err := lib.Import(filepath.Clean(dir))
	if err != nil {
		writeSkillError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, newSkillJSON(sk))
}

func (s *Server) resetSkill(w http.ResponseWriter, r *http.Request) {
	lib := s.skillsOr503(w)
	if lib == nil {
		return
	}
	name := r.PathValue("name")
	if err := lib.Reset(name); err != nil {
		writeSkillError(w, err)
		return
	}
	writeSkill(w, lib, name, http.StatusOK)
}

func (s *Server) deleteSkill(w http.ResponseWriter, r *http.Request) {
	lib := s.skillsOr503(w)
	if lib == nil {
		return
	}
	if err := lib.Delete(r.PathValue("name")); err != nil {
		writeSkillError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// agentSkill checks that the caller's task role has the skill named in the
// request (any task status, as long as it is the task's own session) and
// returns the skill library and that name.
func (s *Server) agentSkill(ctx context.Context, b agentBody) (*skills.Library, string, error) {
	t, err := s.agentTask(ctx, b, false)
	if err != nil {
		return nil, "", err
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(b.Raw, &req); err != nil {
		return nil, "", badInput{"JSON tidak valid"}
	}
	have, err := s.roleSkills(ctx, t.RoleID)
	if err != nil {
		return nil, "", err
	}
	if req.Name == "" || !slices.Contains(have, req.Name) {
		return nil, "", toolForbidden{"skill " + req.Name}
	}
	if s.cfg.Skills == nil {
		return nil, "", errors.New(errNoSkills)
	}
	return s.cfg.Skills, req.Name, nil
}

// skillLookupError turns a skill the role names but the library lacks into
// the agent's 400.
func skillLookupError(err error) error {
	if errors.Is(err, skills.ErrNotFound) || errors.Is(err, skills.ErrInvalid) {
		return badInput{err.Error()}
	}
	return err
}

func (s *Server) agentSkillShow(w http.ResponseWriter, r *http.Request, b agentBody) {
	lib, name, err := s.agentSkill(r.Context(), b)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	_, content, err := lib.Get(name)
	if err != nil {
		s.agentDone(w, skillLookupError(err), nil)
		return
	}
	s.agentDone(w, nil, map[string]string{"content": content})
}

func (s *Server) agentSkillPath(w http.ResponseWriter, r *http.Request, b agentBody) {
	lib, name, err := s.agentSkill(r.Context(), b)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	dir, err := lib.Path(name)
	if err != nil {
		s.agentDone(w, skillLookupError(err), nil)
		return
	}
	s.agentDone(w, nil, map[string]string{"path": dir})
}
