package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"openace/internal/store"
)

const (
	skillPlanning = "content-planning"
	planMaxFile   = 256 << 10
	planMaxTitle  = 150
	planMaxGoal   = 500
)

// titleGoalError checks a trimmed title and goal; "" means both are fine.
func titleGoalError(title, goal string) string {
	if c := utf8.RuneCountInString(title); c < 1 || c > planMaxTitle {
		return fmt.Sprintf("judul wajib 1 sampai %d karakter", planMaxTitle)
	}
	if c := utf8.RuneCountInString(goal); c < 1 || c > planMaxGoal {
		return fmt.Sprintf("goal wajib 1 sampai %d karakter", planMaxGoal)
	}
	return ""
}

func init() {
	agentTools["plan-save"] = (*Server).agentPlanSave
}

// agentPlanSave validates plan/plan.json strictly and replaces the items of
// the plan this production belongs to; nothing is saved unless all pass.
func (s *Server) agentPlanSave(w http.ResponseWriter, r *http.Request, b agentBody) {
	var in struct {
		File string `json:"file"`
	}
	if err := json.Unmarshal(b.Raw, &in); err != nil {
		s.agentDone(w, badInput{"JSON tidak valid"}, nil)
		return
	}
	_, p, err := s.agentToolTask(r.Context(), b, "plan-save", skillPlanning)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	raw, err := mdRead(p, in.File, planMaxFile)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	st := s.cfg.Store
	plan, err := st.GetPlanByProduction(r.Context(), p.ID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusConflict, errPlanJobGone)
		return
	} else if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	var file []struct {
		Date  string `json:"date"`
		Title string `json:"title"`
		Goal  string `json:"goal"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		s.agentDone(w, badInput{"file plan.json tidak valid: " + err.Error()}, nil)
		return
	}
	inRange := map[string]bool{}
	dates := make([]string, plan.Days)
	for i := range dates {
		dates[i] = addDays(plan.StartDate, i)
		inRange[dates[i]] = true
	}
	items := make([]store.PlanItem, len(file))
	perDate := map[string]int{}
	for i, f := range file {
		n := i + 1
		if !validDate(f.Date) {
			s.agentDone(w, badInput{fmt.Sprintf("item %d: tanggal %q harus berformat YYYY-MM-DD", n, f.Date)}, nil)
			return
		}
		if !inRange[f.Date] {
			s.agentDone(w, badInput{fmt.Sprintf("item %d: tanggal %s di luar rentang rencana", n, f.Date)}, nil)
			return
		}
		title, goal := strings.TrimSpace(f.Title), strings.TrimSpace(f.Goal)
		if msg := titleGoalError(title, goal); msg != "" {
			s.agentDone(w, badInput{fmt.Sprintf("item %d: %s", n, msg)}, nil)
			return
		}
		perDate[f.Date]++
		items[i] = store.PlanItem{Date: f.Date, Slot: perDate[f.Date], Title: title, Goal: goal,
			CopywritingID: plan.CopywritingID, VisualStyleID: plan.VisualStyleID}
	}
	for _, d := range dates {
		if perDate[d] != plan.PerDay {
			s.agentDone(w, badInput{fmt.Sprintf("tanggal %s harus berisi %d konten, ada %d", d, plan.PerDay, perDate[d])}, nil)
			return
		}
	}
	seen := map[string]bool{}
	for _, it := range items {
		k := normTitle(it.Title)
		if seen[k] {
			s.agentDone(w, badInput{fmt.Sprintf("judul ganda dalam rencana: %q", it.Title)}, nil)
			return
		}
		seen[k] = true
	}
	prev, err := st.PersonaPlanTitles(r.Context(), plan.PersonaID, plan.ID, 0)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	used := map[string]bool{}
	for _, t := range prev {
		used[normTitle(t)] = true
	}
	for _, it := range items {
		if used[normTitle(it.Title)] {
			s.agentDone(w, badInput{fmt.Sprintf("judul sudah pernah direncanakan untuk persona ini: %q", it.Title)}, nil)
			return
		}
	}
	if _, err := st.ReplacePlanItems(r.Context(), plan.ID, items); errors.Is(err, store.ErrPlanLocked) {
		writeError(w, http.StatusConflict, errPlanLocked)
		return
	} else if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusConflict, errPlanJobGone)
		return
	} else if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	s.publishPlan(plan.ID, false)
	s.agentDone(w, nil, map[string]int{"saved": len(items)})
}
