package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"openace/internal/catalog"
	"openace/internal/pipeline"
	"openace/internal/store"
)

// platforms are the publishing targets a production may name.
var platforms = map[string]bool{"youtube-shorts": true, "instagram": true, "facebook": true, "tiktok": true}

// columns are the kanban columns, each counted in taskCounts.
var columns = []string{"backlog", "antre", "dikerjakan", "butuh_kamu", "review", "selesai", "gagal"}

type stageJSON struct {
	ID    string   `json:"id"`
	Role  string   `json:"role"`
	After []string `json:"after"`
}

type templateJSON struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	ContentType string      `json:"contentType"`
	Stages      []stageJSON `json:"stages"`
}

type roleJSON struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Goal    string   `json:"goal"`
	Outputs []string `json:"outputs"`
}

type productionJSON struct {
	ID         string            `json:"id"`
	Title      string            `json:"title"`
	Brief      string            `json:"brief"`
	TemplateID string            `json:"templateId"`
	Language   string            `json:"language"`
	Platforms  []string          `json:"platforms"`
	Roles      map[string]string `json:"roles"`
	Status     string            `json:"status"`
	CreatedAt  time.Time         `json:"createdAt"`
	TaskCounts map[string]int    `json:"taskCounts"`
}

type taskJSON struct {
	ID           string     `json:"id"`
	ProductionID string     `json:"productionId"`
	StageID      string     `json:"stageId"`
	RoleID       string     `json:"roleId"`
	RoleName     string     `json:"roleName"`
	Status       string     `json:"status"`
	Column       string     `json:"column"`
	ProfileID    string     `json:"profileId"`
	SessionID    string     `json:"sessionId"`
	SessionState string     `json:"sessionState"`
	Attempt      int        `json:"attempt"`
	Outcome      string     `json:"outcome"`
	Note         string     `json:"note"`
	Question     string     `json:"question"`
	DependsOn    []string   `json:"dependsOn"`
	StartedAt    *time.Time `json:"startedAt"`
	EndedAt      *time.Time `json:"endedAt"`
	CreatedAt    time.Time  `json:"createdAt"`
}

type artifactJSON struct {
	Path      string    `json:"path"`
	Kind      string    `json:"kind"`
	Version   int       `json:"version"`
	Origin    string    `json:"origin"`
	TaskID    string    `json:"taskId"`
	CreatedAt time.Time `json:"createdAt"`
}

type taskEventJSON struct {
	Kind string    `json:"kind"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func (s *Server) taskJSON(t store.Task) taskJSON {
	state, _ := s.sessionState(t.SessionID)
	role, _ := catalog.FindRole(t.RoleID)
	return taskJSON{
		ID: t.ID, ProductionID: t.ProductionID, StageID: t.StageID, RoleID: t.RoleID, RoleName: role.Name,
		Status: t.Status, Column: pipeline.Column(t, state), ProfileID: t.ProfileID, SessionID: t.SessionID,
		SessionState: state, Attempt: t.Attempt, Outcome: t.Outcome, Note: t.Note, Question: t.Question,
		DependsOn: orEmpty(t.DependsOn), StartedAt: t.StartedAt, EndedAt: t.EndedAt, CreatedAt: t.CreatedAt,
	}
}

func (s *Server) tasksJSON(ts []store.Task) []taskJSON {
	out := make([]taskJSON, 0, len(ts))
	for _, t := range ts {
		out = append(out, s.taskJSON(t))
	}
	return out
}

// productionJSON is p with its tasks counted per column.
func (s *Server) productionJSON(ctx context.Context, p store.Production) (productionJSON, error) {
	tasks, err := s.cfg.Store.ListTasks(ctx, p.ID)
	if err != nil {
		return productionJSON{}, err
	}
	return s.productionWithTasks(p, tasks), nil
}

func (s *Server) productionWithTasks(p store.Production, tasks []store.Task) productionJSON {
	counts := make(map[string]int, len(columns))
	for _, c := range columns {
		counts[c] = 0
	}
	for _, t := range tasks {
		state, _ := s.sessionState(t.SessionID)
		counts[pipeline.Column(t, state)]++
	}
	roles := p.Roles
	if roles == nil {
		roles = map[string]string{}
	}
	return productionJSON{
		ID: p.ID, Title: p.Title, Brief: p.Brief, TemplateID: p.TemplateID, Language: p.Language,
		Platforms: orEmpty(p.Platforms), Roles: roles, Status: p.Status, CreatedAt: p.CreatedAt, TaskCounts: counts,
	}
}

func (s *Server) listTemplates(w http.ResponseWriter, r *http.Request) {
	out := make([]templateJSON, 0, len(catalog.Templates))
	for _, t := range catalog.Templates {
		stages := make([]stageJSON, 0, len(t.Stages))
		for _, st := range t.Stages {
			stages = append(stages, stageJSON{ID: st.ID, Role: st.Role, After: orEmpty(st.After)})
		}
		out = append(out, templateJSON{ID: t.ID, Name: t.Name, ContentType: t.ContentType, Stages: stages})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) listRoles(w http.ResponseWriter, r *http.Request) {
	out := make([]roleJSON, 0, len(catalog.Roles))
	for _, ro := range catalog.Roles {
		out = append(out, roleJSON{ID: ro.ID, Name: ro.Name, Goal: ro.Goal, Outputs: orEmpty(ro.Outputs)})
	}
	writeJSON(w, http.StatusOK, out)
}

// pipelineOr503 returns the pipeline, or writes 503 when there is none.
func (s *Server) pipelineOr503(w http.ResponseWriter) *pipeline.Engine {
	if s.cfg.Pipeline == nil {
		writeError(w, http.StatusServiceUnavailable, "produksi tidak tersedia")
	}
	return s.cfg.Pipeline
}

func (s *Server) listProductions(w http.ResponseWriter, r *http.Request) {
	ps, err := s.cfg.Store.ListProductions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]productionJSON, 0, len(ps))
	for _, p := range ps {
		pj, err := s.productionJSON(r.Context(), p)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out = append(out, pj)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createProduction(w http.ResponseWriter, r *http.Request) {
	e := s.pipelineOr503(w)
	if e == nil {
		return
	}
	var req struct {
		Title      string            `json:"title"`
		Brief      string            `json:"brief"`
		TemplateID string            `json:"templateId"`
		Language   string            `json:"language"`
		Platforms  []string          `json:"platforms"`
		Roles      map[string]string `json:"roles"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		writeError(w, http.StatusBadRequest, "judul wajib diisi")
		return
	}
	tpl, ok := catalog.FindTemplate(req.TemplateID)
	if !ok {
		writeError(w, http.StatusBadRequest, "template tidak dikenal: "+req.TemplateID)
		return
	}
	var plats []string
	seen := map[string]bool{}
	for _, p := range req.Platforms {
		if !platforms[p] {
			writeError(w, http.StatusBadRequest, "platform tidak dikenal: "+p)
			return
		}
		if !seen[p] {
			seen[p] = true
			plats = append(plats, p)
		}
	}
	// Only the template's roles are kept, each with a profile that exists.
	roles := map[string]string{}
	for _, st := range tpl.Stages {
		if _, done := roles[st.Role]; done {
			continue
		}
		id := strings.TrimSpace(req.Roles[st.Role])
		if id == "" {
			writeError(w, http.StatusBadRequest, "peran "+st.Role+" belum punya profil")
			return
		}
		if _, err := s.cfg.Store.GetProfile(r.Context(), id); errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, "profil untuk peran "+st.Role+" tidak ditemukan")
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		roles[st.Role] = id
	}
	lang := strings.TrimSpace(req.Language)
	if lang == "" {
		lang = "id"
	}
	root, err := productionsRoot()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "folder produksi: "+err.Error())
		return
	}
	p, tasks, err := e.NewProduction(r.Context(), pipeline.NewProduction{
		Title: title, Brief: req.Brief, TemplateID: tpl.ID, Language: lang,
		Platforms: plats, Roles: roles, Root: root,
	})
	defer s.flushProductions()
	if err != nil && p.ID == "" {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// A scheduling error after the production exists is not the request's
	// fault: the production is there, its tasks show what happened.
	if p2, err := s.cfg.Store.GetProduction(r.Context(), p.ID); err == nil {
		p = p2
	}
	if ts, err := s.cfg.Store.ListTasks(r.Context(), p.ID); err == nil {
		tasks = ts
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"production": s.productionWithTasks(p, tasks),
		"tasks":      s.tasksJSON(tasks),
	})
}

func (s *Server) getProduction(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, err := s.cfg.Store.GetProduction(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "produksi tidak ditemukan")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	tasks, err := s.cfg.Store.ListTasks(ctx, p.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	arts, err := s.cfg.Store.ListArtifacts(ctx, p.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	aj := make([]artifactJSON, 0, len(arts))
	for _, a := range arts {
		aj = append(aj, artifactJSON{Path: a.Path, Kind: a.Kind, Version: a.Version, Origin: a.Origin, TaskID: a.TaskID, CreatedAt: a.CreatedAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"production": s.productionWithTasks(p, tasks),
		"tasks":      s.tasksJSON(tasks),
		"artifacts":  aj,
	})
}

func (s *Server) getTask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := s.cfg.Store.GetTask(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "tugas tidak ditemukan")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	evs, err := s.cfg.Store.ListTaskEvents(ctx, t.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	ej := make([]taskEventJSON, 0, len(evs))
	for _, ev := range evs {
		ej = append(ej, taskEventJSON{Kind: ev.Kind, Text: ev.Text, At: ev.At})
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": s.taskJSON(t), "events": ej})
}

// writeTaskError answers a failed task action on the HTTP API.
func writeTaskError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "tugas tidak ditemukan")
	case errors.Is(err, pipeline.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, pipeline.ErrBadOutcome), errors.Is(err, pipeline.ErrBadInput):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

// readOptionalJSON is readJSON for a body that may be empty.
func readOptionalJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "body terlalu besar")
		} else {
			writeError(w, http.StatusBadRequest, "body tidak terbaca")
		}
		return false
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return true
	}
	if err := json.Unmarshal(b, v); err != nil {
		writeError(w, http.StatusBadRequest, "JSON tidak valid: "+err.Error())
		return false
	}
	return true
}

func (s *Server) retryTask(w http.ResponseWriter, r *http.Request) {
	e := s.pipelineOr503(w)
	if e == nil {
		return
	}
	var req struct {
		ProfileID string `json:"profileId"`
	}
	if !readOptionalJSON(w, r, &req) {
		return
	}
	profile := strings.TrimSpace(req.ProfileID)
	if profile != "" {
		if _, err := s.cfg.Store.GetProfile(r.Context(), profile); errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, "profil tidak ditemukan")
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	err := e.Retry(r.Context(), r.PathValue("id"), profile)
	s.flushProductions()
	if err != nil {
		writeTaskError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) stopTask(w http.ResponseWriter, r *http.Request) {
	e := s.pipelineOr503(w)
	if e == nil {
		return
	}
	err := e.Stop(r.Context(), r.PathValue("id"))
	s.flushProductions()
	if err != nil {
		writeTaskError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) answerTask(w http.ResponseWriter, r *http.Request) {
	e := s.pipelineOr503(w)
	if e == nil {
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	err := e.Answer(r.Context(), r.PathValue("id"), req.Text)
	s.flushProductions()
	if err != nil {
		writeTaskError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
