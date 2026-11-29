package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"openace/internal/catalog"
	"openace/internal/pipeline"
	"openace/internal/store"
	"openace/internal/tools/fetch"
)

// platforms are the publishing targets a production may name.
var platforms = map[string]bool{"youtube-shorts": true, "instagram": true, "facebook": true, "tiktok": true}

// columns are the kanban columns, each counted in taskCounts.
var columns = []string{"backlog", "antre", "dikerjakan", "butuh_kamu", "review", "selesai", "gagal"}

type productionJSON struct {
	ID           string            `json:"id"`
	Kind         string            `json:"kind"`
	Title        string            `json:"title"`
	Brief        string            `json:"brief"`
	TemplateID   string            `json:"templateId"` // the team's ID
	ImageEngine  string            `json:"imageEngine"`
	Language     string            `json:"language"`
	Platforms    []string          `json:"platforms"`
	SourceURLs   []string          `json:"sourceUrls"`
	SourceVideos []string          `json:"sourceVideos"`
	Roles        map[string]string `json:"roles"`
	Status       string            `json:"status"`
	CreatedAt    time.Time         `json:"createdAt"`
	TaskCounts   map[string]int    `json:"taskCounts"`
	Persona      *masterRef        `json:"persona"`
	Copywriting  *masterRef        `json:"copywriting"`
	VisualStyle  *masterRef        `json:"visualStyle"`
	DoneAt       *time.Time        `json:"doneAt,omitempty"` // when the last task ended, once the production is done
}

// masterRef names a master-data entry a production was made with.
type masterRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const masterGone = "(deleted)"

// masterNames maps master-data IDs to names, read once per request.
type masterNames struct{ personas, cws, vss map[string]string }

func (s *Server) loadMasterNames(ctx context.Context) (*masterNames, error) {
	st := s.cfg.Store
	m := &masterNames{personas: map[string]string{}, cws: map[string]string{}, vss: map[string]string{}}
	ps, err := st.ListPersonas(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		m.personas[p.ID] = p.Name
	}
	cs, err := st.ListCopywritings(ctx, "")
	if err != nil {
		return nil, err
	}
	for _, c := range cs {
		m.cws[c.ID] = c.Name
	}
	vs, err := st.ListVisualStyles(ctx, "", "")
	if err != nil {
		return nil, err
	}
	for _, v := range vs {
		m.vss[v.ID] = v.Name
	}
	return m, nil
}

func masterRefOf(names map[string]string, id string) *masterRef {
	if id == "" {
		return nil
	}
	n, ok := names[id]
	if !ok {
		n = masterGone
	}
	return &masterRef{ID: id, Name: n}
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

	RetryNote        string `json:"retryNote"`
	ReviewRounds     int    `json:"reviewRounds"`
	AwaitingApproval bool   `json:"awaitingApproval"`
	PendingReview    string `json:"pendingReview"`
	// WaitUntil is when a waiting_quota task's Google quota comes back.
	WaitUntil *time.Time `json:"waitUntil,omitempty"`
}

type artifactJSON struct {
	Path      string              `json:"path"`
	Kind      string              `json:"kind"`
	Version   int                 `json:"version"`
	Origin    string              `json:"origin"`
	TaskID    string              `json:"taskId"`
	CreatedAt time.Time           `json:"createdAt"`
	Source    *artifactSourceJSON `json:"source"`
}

// artifactSourceJSON is where an artifact's content came from: a fetched
// link, its creator and when it was fetched.
type artifactSourceJSON struct {
	URL       string `json:"url"`
	Creator   string `json:"creator"`
	FetchedAt string `json:"fetchedAt"`
}

func toArtifactJSON(a store.Artifact) artifactJSON {
	j := artifactJSON{Path: a.Path, Kind: a.Kind, Version: a.Version, Origin: a.Origin, TaskID: a.TaskID, CreatedAt: a.CreatedAt}
	if a.Source.URL != "" {
		j.Source = &artifactSourceJSON{URL: a.Source.URL, Creator: a.Source.Creator, FetchedAt: a.Source.FetchedAt}
	}
	return j
}

// maxSourceURLs is how many reference links a production may have.
const maxSourceURLs = 5

// cleanSourceURLs checks a production's reference links: each from an
// accepted host, none repeated, at most maxSourceURLs. Spaces are trimmed
// and empty entries dropped.
func cleanSourceURLs(in []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, raw := range in {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		u, err := fetch.AllowedURL(raw)
		if err != nil {
			return nil, badInput{err.Error()}
		}
		if seen[u] {
			return nil, badInput{"duplicate reference link: " + u}
		}
		seen[u] = true
		out = append(out, u)
	}
	if len(out) > maxSourceURLs {
		return nil, badInput{fmt.Sprintf("at most %d reference links", maxSourceURLs)}
	}
	return out, nil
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
	return taskJSON{
		ID: t.ID, ProductionID: t.ProductionID, StageID: t.StageID, RoleID: t.RoleID, RoleName: s.roleName(t.RoleID),
		Status: t.Status, Column: pipeline.Column(t, state), ProfileID: t.ProfileID, SessionID: t.SessionID,
		SessionState: state, Attempt: t.Attempt, Outcome: t.Outcome, Note: t.Note, Question: t.Question,
		DependsOn: orEmpty(t.DependsOn), StartedAt: t.StartedAt, EndedAt: t.EndedAt, CreatedAt: t.CreatedAt,
		RetryNote: t.RetryNote, ReviewRounds: t.ReviewRounds, AwaitingApproval: t.AwaitingApproval,
		PendingReview: t.PendingReview, WaitUntil: t.WaitUntil,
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
	return s.productionWithTasks(ctx, p, tasks)
}

// productionWithTasks loads the master-data names itself, and only when the
// production uses any.
func (s *Server) productionWithTasks(ctx context.Context, p store.Production, tasks []store.Task) (productionJSON, error) {
	var md *masterNames
	if p.PersonaID != "" || p.CopywritingID != "" || p.VisualStyleID != "" {
		var err error
		if md, err = s.loadMasterNames(ctx); err != nil {
			return productionJSON{}, err
		}
	}
	return s.productionWithNames(p, tasks, md), nil
}

// productionWithNames builds the JSON with names from md, which may be nil
// when p uses no master data.
func (s *Server) productionWithNames(p store.Production, tasks []store.Task, md *masterNames) productionJSON {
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
	pj := productionJSON{
		ID: p.ID, Kind: p.Kind, Title: p.Title, Brief: p.Brief, TemplateID: p.TemplateID, ImageEngine: p.ImageEngine, Language: p.Language,
		Platforms: orEmpty(p.Platforms), SourceURLs: orEmpty(p.SourceURLs), SourceVideos: orEmpty(p.SourceVideos), Roles: roles, Status: p.Status, CreatedAt: p.CreatedAt, TaskCounts: counts,
	}
	if p.Status == "done" {
		for _, t := range tasks {
			if t.EndedAt != nil && (pj.DoneAt == nil || t.EndedAt.After(*pj.DoneAt)) {
				at := *t.EndedAt
				pj.DoneAt = &at
			}
		}
	}
	if md != nil {
		pj.Persona = masterRefOf(md.personas, p.PersonaID)
		pj.Copywriting = masterRefOf(md.cws, p.CopywritingID)
		pj.VisualStyle = masterRefOf(md.vss, p.VisualStyleID)
	}
	return pj
}

// pipelineOr503 returns the pipeline, or writes 503 when there is none.
func (s *Server) pipelineOr503(w http.ResponseWriter) *pipeline.Engine {
	if s.cfg.Pipeline == nil {
		writeError(w, http.StatusServiceUnavailable, "productions are not available")
	}
	return s.cfg.Pipeline
}

func (s *Server) listProductions(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if kind == "" {
		kind = "content"
	}
	switch kind {
	case "content", "copywriting", "visual", catalog.PlanKind:
	default:
		writeError(w, http.StatusBadRequest, "unknown production kind")
		return
	}
	ps, err := s.cfg.Store.ListProductions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	md, err := s.loadMasterNames(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]productionJSON, 0, len(ps))
	for _, p := range ps {
		if p.Kind != kind {
			continue
		}
		tasks, err := s.cfg.Store.ListTasks(r.Context(), p.ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out = append(out, s.productionWithNames(p, tasks, md))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createProduction(w http.ResponseWriter, r *http.Request) {
	e := s.pipelineOr503(w)
	if e == nil {
		return
	}
	lib := s.cfg.Library
	if lib == nil {
		writeError(w, http.StatusServiceUnavailable, errNoLibrary)
		return
	}
	var req struct {
		Title        string            `json:"title"`
		Brief        string            `json:"brief"`
		TeamID       string            `json:"teamId"`
		Language     string            `json:"language"`
		Platforms    []string          `json:"platforms"`
		Roles        map[string]string `json:"roles"`
		ImageEngine  string            `json:"imageEngine"`
		AssetIDs     []string          `json:"assetIds"`
		SourceURLs   []string          `json:"sourceUrls"`
		SourceVideos []string          `json:"sourceVideos"`
		// DirectorProfileID, when set, starts the production's Director.
		DirectorProfileID string `json:"directorProfileId"`
		// The judul-ke-video team's inputs.
		Goal          string `json:"goal"`
		PersonaID     string `json:"personaId"`
		CopywritingID string `json:"copywritingId"`
		VisualStyleID string `json:"visualStyleId"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		writeError(w, http.StatusBadRequest, "title is required")
		return
	}
	if strings.TrimSpace(req.TeamID) == catalog.TitleVideoTeam {
		// This team works from a title and master data: brief, source
		// links and videos are ignored; assets and the image engine are
		// checked and used as for every team.
		plats, err := cleanPlatforms(req.Platforms)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		p, tasks, code, msg := s.startTitleVideo(r.Context(), titleVideoInput{
			Title: title, Goal: req.Goal, PersonaID: req.PersonaID, CopywritingID: req.CopywritingID,
			VisualStyleID: req.VisualStyleID, Language: req.Language, ImageEngine: strings.TrimSpace(req.ImageEngine),
			AssetIDs: req.AssetIDs, DirectorProfileID: req.DirectorProfileID, Platforms: plats, Roles: req.Roles,
		})
		if code != 0 {
			writeError(w, code, msg)
			return
		}
		s.respondProductionCreated(w, r, p, tasks, req.DirectorProfileID)
		return
	}
	sourceURLs, err := cleanSourceURLs(req.SourceURLs)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Every upload token is checked before anything is written.
	tokens, err := cleanSourceVideoTokens(req.SourceVideos, maxSourceVideos)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	vids, err := s.loadUploads(tokens)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	tpl, err := lib.Team(r.Context(), req.TeamID)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusBadRequest, "unknown team: "+req.TeamID)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if tpl.ContentType == catalog.AnalysisContentType {
		writeError(w, http.StatusBadRequest, "analysis teams are only for Master Data")
		return
	}
	if len(tpl.Stages) == 0 {
		writeError(w, http.StatusBadRequest, "team "+tpl.ID+" has no stages yet")
		return
	}
	plats, err := cleanPlatforms(req.Platforms)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Only the team's roles are kept, each with a profile that exists: the
	// request's, else the team's default.
	roles := map[string]string{}
	for _, st := range tpl.Stages {
		if _, done := roles[st.Role]; done {
			continue
		}
		id := strings.TrimSpace(req.Roles[st.Role])
		if id == "" {
			id = strings.TrimSpace(tpl.Roles[st.Role])
		}
		if id == "" {
			writeError(w, http.StatusBadRequest, "role "+st.Role+" has no profile yet")
			return
		}
		if _, err := s.cfg.Store.GetProfile(r.Context(), id); errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, "profile for role "+st.Role+" not found")
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		roles[st.Role] = id
	}
	if code, msg := s.checkAssetsAndEngine(r.Context(), req.AssetIDs, req.ImageEngine); code != 0 {
		writeError(w, code, msg)
		return
	}
	lang := strings.TrimSpace(req.Language)
	if lang == "" {
		lang = "en"
	}
	root, err := productionsRoot()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "production folder: "+err.Error())
		return
	}
	in := pipeline.NewProduction{
		Title: title, Brief: req.Brief, TeamID: tpl.ID, Language: lang, ImageEngine: strings.TrimSpace(req.ImageEngine),
		Platforms: plats, SourceURLs: sourceURLs, SourceVideos: s.planSourceVideos(r.Context(), vids), Roles: roles, Root: root,
	}
	remotion, err := s.teamUsesRemotion(r.Context(), tpl)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if remotion && s.cfg.Render == nil {
		log.Printf("openace: team %s uses Remotion, but Remotion is not available; remotion/ is left empty", tpl.ID)
		remotion = false
	}
	ids := req.AssetIDs
	if len(ids) > 0 || remotion || len(vids) > 0 {
		in.Prepare = func(ctx context.Context, p store.Production) error {
			// The uploaded videos are in place before any task exists. A
			// failure moves them back, so their tokens can be used again.
			undo := func() {}
			if len(vids) > 0 {
				u, err := s.placeSourceVideos(ctx, p, vids)
				if err != nil {
					return err
				}
				undo = u
			}
			if len(ids) > 0 {
				if err := lockAssets(s, ctx, p, ids); err != nil {
					undo()
					return err
				}
			}
			// Not fatal (e.g. the template failed to install at start):
			// every render prepares the folder again and reports what
			// is wrong then.
			if remotion {
				if err := s.cfg.Render.PrepareProduction(p.Dir); err != nil {
					log.Printf("openace: remotion folder of production %s could not be prepared yet: %v", p.ID, err)
				}
			}
			dropUploads(vids)
			return nil
		}
	}
	p, tasks, err := e.NewProduction(r.Context(), in)
	defer s.flushProductions()
	if err != nil && p.ID == "" {
		var bad badInput
		if errors.As(err, &bad) || errors.Is(err, pipeline.ErrBadInput) {
			writeError(w, http.StatusBadRequest, err.Error())
		} else {
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	s.respondProductionCreated(w, r, p, tasks, req.DirectorProfileID)
}

// checkAssetsAndEngine runs before anything is created: assets need the
// asset library, every asset must exist and be active, and a named image
// engine must exist. It returns an HTTP code and message, or 0 when all is
// well.
func (s *Server) checkAssetsAndEngine(ctx context.Context, assetIDs []string, imageEngine string) (int, string) {
	if len(assetIDs) > 0 && lockAssets == nil {
		return http.StatusBadRequest, "asset library is not available"
	}
	for _, id := range assetIDs {
		if _, err := s.activeAsset(ctx, id); err != nil {
			var bad badInput
			if errors.As(err, &bad) {
				return http.StatusBadRequest, err.Error()
			}
			return http.StatusInternalServerError, err.Error()
		}
	}
	if eng := strings.TrimSpace(imageEngine); eng != "" {
		if _, err := s.cfg.Store.GetImageEngine(ctx, eng); errors.Is(err, store.ErrNotFound) {
			return http.StatusBadRequest, "unknown image engine: " + eng
		} else if err != nil {
			return http.StatusInternalServerError, err.Error()
		}
	}
	return 0, ""
}

// cleanPlatforms checks the platforms and drops repeats.
func cleanPlatforms(in []string) ([]string, error) {
	var plats []string
	seen := map[string]bool{}
	for _, p := range in {
		if !platforms[p] {
			return nil, errors.New("unknown platform: " + p)
		}
		if !seen[p] {
			seen[p] = true
			plats = append(plats, p)
		}
	}
	return plats, nil
}

// respondProductionCreated starts the Director when asked and answers 201.
func (s *Server) respondProductionCreated(w http.ResponseWriter, r *http.Request, p store.Production, tasks []store.Task, directorProfileID string) {
	// A Director that cannot start does not fail the production: its
	// chat says why.
	if id := strings.TrimSpace(directorProfileID); id != "" {
		if _, err := s.startDirector(r.Context(), p.ID, id); err != nil {
			msg := err.Error()
			if errors.Is(err, store.ErrNotFound) {
				msg = "production not found"
			}
			s.addChat(p.ID, "system", "Director failed to start: "+msg)
		}
	}
	// A scheduling error after the production exists is not the request's
	// fault: the production is there, its tasks show what happened.
	if p2, err := s.cfg.Store.GetProduction(r.Context(), p.ID); err == nil {
		p = p2
	}
	if ts, err := s.cfg.Store.ListTasks(r.Context(), p.ID); err == nil {
		tasks = ts
	}
	pj, err := s.productionWithTasks(r.Context(), p, tasks)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"production": pj,
		"tasks":      s.tasksJSON(tasks),
	})
}

func (s *Server) getProduction(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, err := s.cfg.Store.GetProduction(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "production not found")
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
		aj = append(aj, toArtifactJSON(a))
	}
	pj, err := s.productionWithTasks(ctx, p, tasks)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"production": pj,
		"tasks":      s.tasksJSON(tasks),
		"artifacts":  aj,
	})
}

func (s *Server) getTask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := s.cfg.Store.GetTask(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "task not found")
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
		writeError(w, http.StatusNotFound, "task not found")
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
			writeError(w, http.StatusRequestEntityTooLarge, "body is too large")
		} else {
			writeError(w, http.StatusBadRequest, "could not read the body")
		}
		return false
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return true
	}
	if err := json.Unmarshal(b, v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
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
		Note      string `json:"note"`
	}
	if !readOptionalJSON(w, r, &req) {
		return
	}
	note := strings.TrimSpace(req.Note)
	if len(note) > pipeline.MaxAnswerBytes {
		writeError(w, http.StatusBadRequest, "note is too long")
		return
	}
	if note != "" {
		note = "Note from the owner:\n" + note
	}
	profile := strings.TrimSpace(req.ProfileID)
	if profile != "" {
		if _, err := s.cfg.Store.GetProfile(r.Context(), profile); errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, "profile not found")
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	err := e.RetryWithNote(r.Context(), r.PathValue("id"), profile, note)
	s.flushProductions()
	if err != nil {
		writeTaskError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// approveTask is the owner accepting a needs_you task. A missing required
// output answers 409 with the engine's own text.
func (s *Server) approveTask(w http.ResponseWriter, r *http.Request) {
	e := s.pipelineOr503(w)
	if e == nil {
		return
	}
	id := r.PathValue("id")
	err := e.Approve(r.Context(), id)
	s.flushProductions()
	if err != nil {
		writeTaskError(w, err)
		return
	}
	t, err := s.cfg.Store.GetTask(r.Context(), id)
	if err != nil {
		writeTaskError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.taskJSON(t))
}

// revisionIssueJSON is one issue of a pending Reviewer revision.
type revisionIssueJSON struct {
	Role     string `json:"role"`
	RoleName string `json:"roleName"`
	Target   string `json:"target"`
	Problem  string `json:"problem"`
	Fix      string `json:"fix"`
}

// taskRevision answers what the pending revision of a review task would
// revise: 409 when nothing is pending.
func (s *Server) taskRevision(w http.ResponseWriter, r *http.Request) {
	e := s.pipelineOr503(w)
	if e == nil {
		return
	}
	round, issues, err := e.PendingRevision(r.Context(), r.PathValue("id"))
	if err != nil {
		writeTaskError(w, err)
		return
	}
	out := make([]revisionIssueJSON, 0, len(issues))
	for _, is := range issues {
		name := s.roleName(is.Role)
		if name == "" {
			name = is.Role
		}
		out = append(out, revisionIssueJSON{Role: is.Role, RoleName: name, Target: is.Target, Problem: is.Problem, Fix: is.Fix})
	}
	writeJSON(w, http.StatusOK, map[string]any{"round": round, "issues": out})
}

// reviseTask is the owner running the revision a review task waits on.
func (s *Server) reviseTask(w http.ResponseWriter, r *http.Request) {
	e := s.pipelineOr503(w)
	if e == nil {
		return
	}
	id := r.PathValue("id")
	err := e.RunRevision(r.Context(), id)
	s.flushProductions()
	if err != nil {
		writeTaskError(w, err)
		return
	}
	t, err := s.cfg.Store.GetTask(r.Context(), id)
	if err != nil {
		writeTaskError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.taskJSON(t))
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

// teamUsesRemotion reports whether a role of team tpl has the
// remotion-composition skill: its productions then get a remotion/ project.
func (s *Server) teamUsesRemotion(ctx context.Context, tpl catalog.Team) (bool, error) {
	for _, st := range tpl.Stages {
		skills, err := s.roleSkills(ctx, st.Role)
		if err != nil {
			return false, err
		}
		if slices.Contains(skills, "remotion-composition") {
			return true, nil
		}
	}
	return false, nil
}
