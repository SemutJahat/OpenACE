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
		mux.HandleFunc("DELETE /api/plans/{id}", s.deletePlan)
		mux.HandleFunc("GET /api/plan-items", s.listPlanItems)
		mux.HandleFunc("PATCH /api/plan-items/{id}", s.patchPlanItem)
		mux.HandleFunc("DELETE /api/plan-items/{id}", s.deletePlanItem)
		mux.HandleFunc("POST /api/plan-items/{id}/produce", s.producePlanItem)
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
	job, err := s.productionWithTasks(ctx, p, tasks)
	if err != nil {
		fail(err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"plan": pj, "job": job})
	s.publishPlan(plan.ID, false)
}

const (
	errPlanItemGone   = "konten tidak ditemukan"
	errPlanItemLocked = "konten ini sudah di-generate"
	errPlanGone       = "rencana tidak ditemukan"
	errPlanJobGone    = "rencana untuk job ini sudah dihapus"
	errPlanLocked     = "ada konten rencana ini yang sudah di-generate"
	planMaxSpanDays   = 62
)

type planItemJSON struct {
	ID                 string `json:"id"`
	PlanID             string `json:"planId"`
	JobID              string `json:"jobId"`
	Date               string `json:"date"`
	Slot               int    `json:"slot"`
	Title              string `json:"title"`
	Goal               string `json:"goal"`
	PersonaID          string `json:"personaId"`
	PersonaName        string `json:"personaName"`
	PersonaMissing     bool   `json:"personaMissing"`
	CopywritingID      string `json:"copywritingId"`
	CopywritingName    string `json:"copywritingName"`
	CopywritingMissing bool   `json:"copywritingMissing"`
	VisualStyleID      string `json:"visualStyleId"`
	VisualStyleName    string `json:"visualStyleName"`
	VisualStyleMissing bool   `json:"visualStyleMissing"`
	Status             string `json:"status"`
	ProductionID       string `json:"productionId"`
	// ProductionStatus is "" without a link, the linked production's status,
	// or "missing" when that production is gone.
	ProductionStatus string `json:"productionStatus"`
	// CanReproduce is true when the item may be produced again.
	CanReproduce bool `json:"canReproduce"`
}

// prodView is what the item routes need to know about productions: each
// one's status and whether it has failed or still-moving tasks. Read with two
// queries per request.
type prodView struct {
	status         map[string]string
	failed, moving map[string]bool
}

func (s *Server) prodView(ctx context.Context) (*prodView, error) {
	ps, err := s.cfg.Store.ListProductions(ctx)
	if err != nil {
		return nil, err
	}
	v := &prodView{status: make(map[string]string, len(ps)), failed: map[string]bool{}, moving: map[string]bool{}}
	for _, p := range ps {
		v.status[p.ID] = p.Status
	}
	ts, err := s.cfg.Store.ListTasksByStatus(ctx, pipeline.StatusFailed, pipeline.StatusRunning, pipeline.StatusNeedsYou)
	if err != nil {
		return nil, err
	}
	for _, t := range ts {
		if t.Status == pipeline.StatusFailed {
			v.failed[t.ProductionID] = true
		} else {
			v.moving[t.ProductionID] = true
		}
	}
	return v, nil
}

// productionStatus is the productionStatus of an item: "" without a link, the
// linked production's status, or "missing" when it is gone.
func (v *prodView) productionStatus(it store.PlanItem) string {
	if it.ProductionID == "" {
		return ""
	}
	if st, ok := v.status[it.ProductionID]; ok {
		return st
	}
	return "missing"
}

// canReproduce reports whether a diproduksi item may be produced again: its
// production failed, is gone, or is active with a failed task and nothing
// running or waiting for the owner (queued tasks behind a failure never start).
func (v *prodView) canReproduce(it store.PlanItem) bool {
	if it.Status != store.PlanItemProducing {
		return false
	}
	switch st := v.productionStatus(it); st {
	case "", "missing", pipeline.ProductionFailed:
		return true
	case pipeline.ProductionActive:
		return v.failed[it.ProductionID] && !v.moving[it.ProductionID]
	}
	return false
}

// itemLookup holds the names an item's references resolve to, read once per
// request.
type itemLookup struct {
	plans              map[string]store.ContentPlan
	personas, cws, vss map[string]string
	prods              *prodView
}

func (s *Server) itemLookup(ctx context.Context) (*itemLookup, error) {
	st := s.cfg.Store
	l := &itemLookup{plans: map[string]store.ContentPlan{}, personas: map[string]string{}, cws: map[string]string{}, vss: map[string]string{}}
	plans, err := st.ListPlans(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range plans {
		l.plans[p.ID] = p
	}
	if l.prods, err = s.prodView(ctx); err != nil {
		return nil, err
	}
	ps, err := st.ListPersonas(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		l.personas[p.ID] = p.Name
	}
	cs, err := st.ListCopywritings(ctx, "")
	if err != nil {
		return nil, err
	}
	for _, c := range cs {
		l.cws[c.ID] = c.Name
	}
	vs, err := st.ListVisualStyles(ctx, "", "")
	if err != nil {
		return nil, err
	}
	for _, v := range vs {
		l.vss[v.ID] = v.Name
	}
	return l, nil
}

func (l *itemLookup) out(it store.PlanItem) planItemJSON {
	p := l.plans[it.PlanID]
	j := planItemJSON{ID: it.ID, PlanID: it.PlanID, JobID: p.ProductionID, Date: it.Date, Slot: it.Slot, Title: it.Title, Goal: it.Goal,
		PersonaID: p.PersonaID, CopywritingID: it.CopywritingID, VisualStyleID: it.VisualStyleID, Status: it.Status, ProductionID: it.ProductionID,
		ProductionStatus: l.prods.productionStatus(it), CanReproduce: l.prods.canReproduce(it)}
	var ok bool
	j.PersonaName, ok = l.personas[p.PersonaID]
	j.PersonaMissing = !ok
	j.CopywritingName, ok = l.cws[it.CopywritingID]
	j.CopywritingMissing = !ok
	j.VisualStyleName, ok = l.vss[it.VisualStyleID]
	j.VisualStyleMissing = !ok
	return j
}

func (s *Server) listPlanItems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to := q.Get("from"), q.Get("to")
	if !validDate(from) || !validDate(to) {
		writeError(w, http.StatusBadRequest, "from dan to harus berformat YYYY-MM-DD")
		return
	}
	if from > to || addDays(from, planMaxSpanDays-1) < to {
		writeError(w, http.StatusBadRequest, "rentang tanggal maksimal 62 hari")
		return
	}
	ctx := r.Context()
	items, err := s.cfg.Store.PlanItemsInRange(ctx, from, to, q.Get("personaId"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	l, err := s.itemLookup(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]planItemJSON, len(items))
	for i, it := range items {
		out[i] = l.out(it)
	}
	writeJSON(w, http.StatusOK, out)
}

// itemError answers a store error for a plan item.
func itemError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, errPlanItemGone)
	case errors.Is(err, store.ErrPlanLocked):
		writeError(w, http.StatusConflict, errPlanItemLocked)
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func (s *Server) patchPlanItem(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title         *string `json:"title"`
		Goal          *string `json:"goal"`
		CopywritingID *string `json:"copywritingId"`
		VisualStyleID *string `json:"visualStyleId"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	ctx := r.Context()
	st := s.cfg.Store
	it, err := st.GetPlanItem(ctx, r.PathValue("id"))
	if err != nil {
		itemError(w, err)
		return
	}
	if it.Status != store.PlanItemPlanned {
		itemError(w, store.ErrPlanLocked)
		return
	}
	changed := false
	if req.Title != nil {
		it.Title, changed = strings.TrimSpace(*req.Title), true
	}
	if req.Goal != nil {
		it.Goal, changed = strings.TrimSpace(*req.Goal), true
	}
	if msg := titleGoalError(it.Title, it.Goal); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if req.CopywritingID != nil {
		if _, err := st.GetCopywriting(ctx, *req.CopywritingID); errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, errNoCopywriting)
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		it.CopywritingID, changed = *req.CopywritingID, true
	}
	if req.VisualStyleID != nil {
		if _, err := st.GetVisualStyle(ctx, *req.VisualStyleID); errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, errNoVisualStyle)
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		it.VisualStyleID, changed = *req.VisualStyleID, true
	}
	if changed {
		if it, err = st.UpdatePlanItem(ctx, it); err != nil {
			itemError(w, err)
			return
		}
	}
	l, err := s.itemLookup(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, l.out(it))
	if changed {
		s.publishPlan(it.PlanID, false)
	}
}

const errPlanItemProduced = "item ini sudah diproduksi"

// startPlanItem turns an item into a Judul ke Video production: the body of
// the manual button and of the scheduler. A lost race against another start
// gives 409 errPlanItemProduced; code 0 means it started.
func (s *Server) startPlanItem(ctx context.Context, it store.PlanItem, plan store.ContentPlan, roles map[string]string) (store.Production, []store.Task, int, string) {
	st := s.cfg.Store
	if it.Status != store.PlanItemPlanned {
		pv, err := s.prodView(ctx)
		if err != nil {
			return store.Production{}, nil, http.StatusInternalServerError, err.Error()
		}
		if !pv.canReproduce(it) {
			return store.Production{}, nil, http.StatusConflict, errPlanItemProduced
		}
	}
	raced := false
	p, tasks, code, msg := s.startTitleVideo(ctx, titleVideoInput{
		Title: it.Title, Goal: it.Goal, Date: it.Date, Direction: plan.Direction, PersonaID: plan.PersonaID,
		CopywritingID: it.CopywritingID, VisualStyleID: it.VisualStyleID, Language: "id", Roles: roles,
		Prepare: func(ctx context.Context, p store.Production) error {
			var err error
			if it.Status == store.PlanItemPlanned {
				err = st.LinkPlanItemProduction(ctx, it.ID, p.ID)
			} else {
				// Re-check under the engine lock: the owner may have retried the
				// old production since the pre-check.
				if s.testBeforeReproduceCheck != nil {
					s.testBeforeReproduceCheck()
				}
				cur, gerr := st.GetPlanItem(ctx, it.ID)
				if gerr != nil {
					return gerr
				}
				pv, gerr := s.prodView(ctx)
				if gerr != nil {
					return gerr
				}
				if !pv.canReproduce(cur) {
					err = fmt.Errorf("%w: item sudah diproduksi", store.ErrConflict)
				} else {
					err = st.RelinkPlanItemProduction(ctx, it.ID, it.ProductionID, p.ID)
				}
			}
			raced = errors.Is(err, store.ErrConflict)
			return err
		},
	})
	if code != 0 {
		if raced {
			code, msg = http.StatusConflict, errPlanItemProduced
		}
		return store.Production{}, nil, code, msg
	}
	return p, tasks, 0, ""
}

// producePlanItem makes a video from a planned item. A plan has no director
// profile, so none is started.
func (s *Server) producePlanItem(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Roles map[string]string `json:"roles"`
	}
	if r.Body != nil && r.Body != http.NoBody && !readJSON(w, r, &req) {
		return
	}
	ctx := r.Context()
	st := s.cfg.Store
	it, err := st.GetPlanItem(ctx, r.PathValue("id"))
	if err != nil {
		itemError(w, err)
		return
	}
	plan, err := st.GetPlan(ctx, it.PlanID)
	if err != nil {
		itemError(w, err)
		return
	}
	p, tasks, code, msg := s.startPlanItem(ctx, it, plan, req.Roles)
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	it, err = st.GetPlanItem(ctx, it.ID)
	if err != nil {
		itemError(w, err)
		return
	}
	pj, err := s.productionWithTasks(ctx, p, tasks)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	l, err := s.itemLookup(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"production": pj, "tasks": s.tasksJSON(tasks), "item": l.out(it)})
	s.publishPlan(it.PlanID, false)
}

func (s *Server) deletePlanItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	it, err := s.cfg.Store.GetPlanItem(ctx, r.PathValue("id"))
	if err == nil {
		err = s.cfg.Store.DeletePlanItem(ctx, it.ID)
	}
	if err != nil {
		itemError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
	s.publishPlan(it.PlanID, false)
}

// deletePlan drops a plan and cancels its job's unfinished tasks. Locked items
// are checked first so nothing is stopped for a plan that cannot be deleted.
func (s *Server) deletePlan(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st := s.cfg.Store
	fail := func(err error) { writeError(w, http.StatusInternalServerError, err.Error()) }
	plan, err := st.GetPlan(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, errPlanGone)
		return
	} else if err != nil {
		fail(err)
		return
	}
	items, err := st.ListPlanItems(ctx, plan.ID)
	if err != nil {
		fail(err)
		return
	}
	pv, err := s.prodView(ctx)
	if err != nil {
		fail(err)
		return
	}
	for _, it := range items {
		if it.Status != store.PlanItemPlanned && !pv.canReproduce(it) {
			writeError(w, http.StatusConflict, errPlanLocked)
			return
		}
	}
	if e := s.cfg.Pipeline; e != nil && plan.ProductionID != "" {
		tasks, err := st.ListTasks(ctx, plan.ProductionID)
		if err != nil {
			fail(err)
			return
		}
		for _, t := range tasks {
			if err := e.Cancel(ctx, t.ID); err != nil {
				s.flushProductions()
				fail(err)
				return
			}
		}
		s.flushProductions()
	}
	if err := st.DeletePlan(ctx, plan.ID); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, errPlanGone)
		return
	} else if errors.Is(err, store.ErrPlanLocked) {
		writeError(w, http.StatusConflict, errPlanLocked)
		return
	} else if err != nil {
		fail(err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
	s.publishPlan(plan.ID, true)
}
