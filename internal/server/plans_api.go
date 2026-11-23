package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"openace/internal/catalog"
	"openace/internal/pipeline"
	"openace/internal/store"
)

const (
	planModeNow    = "now"
	planModeBefore = "before"
	planStatusBusy = "menyusun"
	planStatusDone = "siap"
	planStatusFail = "gagal"
)

// planToday is the server's local date; tests replace it.
var planToday = func() string { return time.Now().Format("2006-01-02") }

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("POST /api/plans", s.createPlan)
		mux.HandleFunc("GET /api/plans", s.listPlans)
	})
}

type planJSON struct {
	ID                 string    `json:"id"`
	PersonaID          string    `json:"personaId"`
	PersonaName        string    `json:"personaName"`
	PersonaMissing     bool      `json:"personaMissing"`
	CopywritingID      string    `json:"copywritingId"`
	CopywritingName    string    `json:"copywritingName"`
	CopywritingMissing bool      `json:"copywritingMissing"`
	VisualStyleID      string    `json:"visualStyleId"`
	VisualStyleName    string    `json:"visualStyleName"`
	VisualStyleMissing bool      `json:"visualStyleMissing"`
	StartDate          string    `json:"startDate"`
	EndDate            string    `json:"endDate"`
	Days               int       `json:"days"`
	PerDay             int       `json:"perDay"`
	GenerateMode       string    `json:"generateMode"`
	GenerateDaysBefore int       `json:"generateDaysBefore"`
	Direction          string    `json:"direction"`
	JobID              string    `json:"jobId"`
	Status             string    `json:"status"`
	Rebuilding         bool      `json:"rebuilding"`
	ItemCount          int       `json:"itemCount"`
	CreatedAt          time.Time `json:"createdAt"`
}

// planStatus derives a plan's status from its items and its job. prod is nil
// when the production is missing.
func planStatus(itemCount int, prod *store.Production, tasks []store.Task) (status string, rebuilding bool) {
	active := false
	for _, t := range tasks {
		switch t.Status {
		case pipeline.StatusBacklog, pipeline.StatusQueued, pipeline.StatusRunning, pipeline.StatusNeedsYou:
			active = true
		}
	}
	if itemCount > 0 {
		return planStatusDone, active
	}
	if active || (prod != nil && prod.Status == pipeline.ProductionActive && len(tasks) == 0) {
		return planStatusBusy, false
	}
	return planStatusFail, false
}

// validDate reports whether s is a canonical YYYY-MM-DD date.
func validDate(s string) bool {
	d, err := time.Parse("2006-01-02", s)
	return err == nil && d.Format("2006-01-02") == s
}

// normTitle folds case and whitespace so titles compare loosely.
func normTitle(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

func addDays(date string, n int) string {
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return d.AddDate(0, 0, n).Format("2006-01-02")
}

// planOut builds a plan's JSON, resolving its references and its status.
func (s *Server) planOut(ctx context.Context, p store.ContentPlan, itemCount int) (planJSON, error) {
	st := s.cfg.Store
	out := planJSON{ID: p.ID, PersonaID: p.PersonaID, CopywritingID: p.CopywritingID, VisualStyleID: p.VisualStyleID,
		StartDate: p.StartDate, EndDate: addDays(p.StartDate, p.Days-1), Days: p.Days, PerDay: p.PerDay,
		GenerateMode: p.GenerateMode, GenerateDaysBefore: p.GenerateDaysBefore, Direction: p.Direction,
		JobID: p.ProductionID, ItemCount: itemCount, CreatedAt: p.CreatedAt}
	if pe, err := st.GetPersona(ctx, p.PersonaID); err == nil {
		out.PersonaName = pe.Name
	} else if errors.Is(err, store.ErrNotFound) {
		out.PersonaMissing = true
	} else {
		return out, err
	}
	if c, err := st.GetCopywriting(ctx, p.CopywritingID); err == nil {
		out.CopywritingName = c.Name
	} else if errors.Is(err, store.ErrNotFound) {
		out.CopywritingMissing = true
	} else {
		return out, err
	}
	if v, err := st.GetVisualStyle(ctx, p.VisualStyleID); err == nil {
		out.VisualStyleName = v.Name
	} else if errors.Is(err, store.ErrNotFound) {
		out.VisualStyleMissing = true
	} else {
		return out, err
	}
	var prod *store.Production
	var tasks []store.Task
	if p.ProductionID != "" {
		if pr, err := st.GetProduction(ctx, p.ProductionID); err == nil {
			prod = &pr
			if tasks, err = st.ListTasks(ctx, pr.ID); err != nil {
				return out, err
			}
		} else if !errors.Is(err, store.ErrNotFound) {
			return out, err
		}
	}
	out.Status, out.Rebuilding = planStatus(itemCount, prod, tasks)
	return out, nil
}

func (s *Server) publishPlan(id string, deleted bool) {
	s.events.publish("plan", map[string]any{"id": id, "deleted": deleted})
}

func (s *Server) listPlans(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	plans, err := s.cfg.Store.ListPlans(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	counts, err := s.cfg.Store.PlanItemCounts(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]planJSON, 0, len(plans))
	for _, p := range plans {
		pj, err := s.planOut(ctx, p, counts[p.ID])
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out = append(out, pj)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createPlan(w http.ResponseWriter, r *http.Request) {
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
		PersonaID          string `json:"personaId"`
		CopywritingID      string `json:"copywritingId"`
		VisualStyleID      string `json:"visualStyleId"`
		StartDate          string `json:"startDate"`
		Days               int    `json:"days"`
		PerDay             int    `json:"perDay"`
		GenerateMode       string `json:"generateMode"`
		GenerateDaysBefore int    `json:"generateDaysBefore"`
		Direction          string `json:"direction"`
		ProfileID          string `json:"profileId"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	ctx := r.Context()
	st := s.cfg.Store
	bad := func(msg string) { writeError(w, http.StatusBadRequest, msg) }
	fail := func(err error) { writeError(w, http.StatusInternalServerError, err.Error()) }

	persona, err := st.GetPersona(ctx, req.PersonaID)
	if errors.Is(err, store.ErrNotFound) {
		bad(errNoPersona)
		return
	} else if err != nil {
		fail(err)
		return
	}
	cw, err := st.GetCopywriting(ctx, req.CopywritingID)
	if errors.Is(err, store.ErrNotFound) {
		bad(errNoCopywriting)
		return
	} else if err != nil {
		fail(err)
		return
	}
	vs, err := st.GetVisualStyle(ctx, req.VisualStyleID)
	if errors.Is(err, store.ErrNotFound) {
		bad(errNoVisualStyle)
		return
	} else if err != nil {
		fail(err)
		return
	}

	if !validDate(req.StartDate) {
		bad("tanggal mulai harus berformat YYYY-MM-DD")
		return
	}
	if req.StartDate < planToday() {
		bad("tanggal mulai tidak boleh sebelum hari ini")
		return
	}
	switch {
	case req.Days < 1 || req.Days > 31:
		bad("jumlah hari harus 1 sampai 31")
		return
	case req.PerDay < 1 || req.PerDay > 5:
		bad("konten per hari harus 1 sampai 5")
		return
	}
	switch req.GenerateMode {
	case planModeNow:
		req.GenerateDaysBefore = 0
	case planModeBefore:
		if req.GenerateDaysBefore < 1 || req.GenerateDaysBefore > 30 {
			bad("jumlah hari sebelum harus 1 sampai 30")
			return
		}
	default:
		bad("waktu generate harus now atau before")
		return
	}
	if utf8.RuneCountInString(req.Direction) > 2000 {
		bad("arahan tambahan maksimal 2000 karakter")
		return
	}

	tpl, err := lib.Team(ctx, catalog.PlannerTeam)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusConflict, "team "+catalog.PlannerTeam+" tidak ada; jalankan ulang OpenACE untuk memulihkannya")
		return
	} else if err != nil {
		fail(err)
		return
	}
	profile, code, msg := s.jobProfile(ctx, tpl, catalog.PlannerRole, req.ProfileID)
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	root, err := productionsRoot()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "folder produksi: "+err.Error())
		return
	}

	direction := strings.TrimSpace(req.Direction)
	end := addDays(req.StartDate, req.Days-1)
	days := make([]string, req.Days)
	for i := range days {
		days[i] = addDays(req.StartDate, i)
	}
	var plan store.ContentPlan
	in := pipeline.NewProduction{
		Kind: catalog.PlanKind, Language: "id", TeamID: tpl.ID, Roles: map[string]string{catalog.PlannerRole: profile}, Root: root,
		Title: fmt.Sprintf("Rencana konten: %s, %s–%s", persona.Name, req.StartDate, end),
		Brief: planBrief(persona, cw, vs, req.StartDate, end, req.PerDay, direction),
		Prepare: func(ctx context.Context, p store.Production) error {
			titles, err := st.PersonaPlanTitles(ctx, persona.ID, "", 200)
			if err != nil {
				return err
			}
			slots, err := slotsJSON(days, req.PerDay)
			if err != nil {
				return err
			}
			dir := filepath.Join(p.Dir, "plan")
			for name, content := range map[string][]byte{
				"persona.md": []byte(personaMD(persona)), "copywriting.md": []byte(copywritingMD(cw)),
				"visual.md": []byte(visualMD(vs)), "slots.json": slots, "previous.md": []byte(previousMD(titles)),
			} {
				if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
					return err
				}
			}
			plan, err = st.CreatePlan(ctx, store.ContentPlan{PersonaID: persona.ID, CopywritingID: cw.ID,
				VisualStyleID: vs.ID, StartDate: req.StartDate, Days: req.Days, PerDay: req.PerDay,
				GenerateMode: req.GenerateMode, GenerateDaysBefore: req.GenerateDaysBefore,
				Direction: direction, ProductionID: p.ID})
			return err
		},
	}
	p, tasks, err := e.NewProduction(ctx, in)
	defer s.flushProductions()
	if err != nil && p.ID == "" {
		writeJobErr(w, err)
		return
	}
	// A scheduling error after the production exists is not the request's
	// fault: its tasks show what happened.
	if p2, err := st.GetProduction(ctx, p.ID); err == nil {
		p = p2
	}
	if ts, err := st.ListTasks(ctx, p.ID); err == nil {
		tasks = ts
	}
	pj, err := s.planOut(ctx, plan, 0)
	if err != nil {
		fail(err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"plan": pj, "job": s.productionWithTasks(p, tasks)})
	s.publishPlan(plan.ID, false)
}
