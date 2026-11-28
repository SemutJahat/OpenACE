package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"openace/internal/pipeline"
	"openace/internal/store"
)

// scheduleEvery is how often the scheduler looks for items that are due.
var scheduleEvery = time.Minute

const (
	scheduleBannerBlocked = "Auto schedule blocked: "
	scheduleBannerFailed  = "Auto schedule error: "
)

// scheduleDue reports whether the item is due today. Mode now has no due
// date; a due date in the past is due at once.
func scheduleDue(p store.ContentPlan, it store.PlanItem, today string) (due bool, dueDate string) {
	if p.GenerateMode != planModeBefore {
		return true, ""
	}
	dueDate = addDays(it.Date, -p.GenerateDaysBefore)
	return today >= dueDate, dueDate
}

// itemScheduleState is the schedule state of an item: "" when it is not
// planned, else off, error, waiting or scheduled.
func itemScheduleState(p store.ContentPlan, it store.PlanItem, today, planBlock, itemBlock string) (state, errMsg, dueDate string) {
	due, dueDate := scheduleDue(p, it, today)
	if it.Status != store.PlanItemPlanned {
		return "", "", dueDate
	}
	switch {
	case !p.AutoEnabled:
		return "off", "", dueDate
	case itemBlock != "":
		return "error", itemBlock, dueDate
	case planBlock != "":
		return "error", planBlock, dueDate
	case it.ScheduleError != "":
		return "error", it.ScheduleError, dueDate
	case due:
		return "waiting", "", dueDate
	}
	return "scheduled", "", dueDate
}

// scheduleParallel parses schedule.parallel: 1 to 5, else 1.
func scheduleParallel(v string) int {
	if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 5 {
		return n
	}
	return 1
}

func (s *Server) setScheduleBanner(v string) {
	s.scheduleMu.Lock()
	s.scheduleText = v
	s.scheduleMu.Unlock()
}

// scheduleBanner is the current schedule notice, "" when there is none.
func (s *Server) scheduleBanner() string {
	s.scheduleMu.Lock()
	defer s.scheduleMu.Unlock()
	return s.scheduleText
}

// planJobActive reports whether the plan's planner job still has a task
// that is backlog, queued, running, waiting on the owner or waiting for
// Google quota (the rule of
// planStatus), i.e. the plan is being rebuilt.
func (s *Server) planJobActive(ctx context.Context, p store.ContentPlan) (bool, error) {
	if p.ProductionID == "" {
		return false, nil
	}
	tasks, err := s.cfg.Store.ListTasks(ctx, p.ProductionID)
	if err != nil {
		return false, err
	}
	for _, t := range tasks {
		switch t.Status {
		case pipeline.StatusBacklog, pipeline.StatusQueued, pipeline.StatusRunning, pipeline.StatusNeedsYou, pipeline.StatusWaitingQuota:
			return true, nil
		}
	}
	return false, nil
}

// scheduleTick starts the due items, in queue order, while there is a free
// slot. It holds no lock across a start: a start racing the manual button is
// settled by the store's conditional link.
func (s *Server) scheduleTick(ctx context.Context) error {
	st := s.cfg.Store
	if msg, err := s.scheduleGlobalBlock(ctx); err != nil {
		return err
	} else if msg != "" {
		s.setScheduleBanner(scheduleBannerBlocked + msg)
		return nil
	}
	v, err := st.GetSetting(ctx, "schedule.parallel")
	if err != nil {
		return err
	}
	active, err := st.ActiveLinkedProductions(ctx)
	if err != nil {
		return err
	}
	free := scheduleParallel(v) - active
	if free <= 0 {
		s.setScheduleBanner("")
		return nil
	}
	items, err := st.ScheduledItems(ctx)
	if err != nil {
		return err
	}
	today := planToday()
	plans := map[string]store.ContentPlan{}
	planBlocks := map[string]string{}
	skip := map[string]bool{}
	for _, it := range items {
		if free <= 0 {
			break
		}
		plan, ok := plans[it.PlanID]
		if !ok {
			if plan, err = st.GetPlan(ctx, it.PlanID); err != nil {
				if errors.Is(err, store.ErrNotFound) {
					// deleted mid-tick: skip its items
					skip[it.PlanID] = true
					plans[it.PlanID] = store.ContentPlan{}
					continue
				}
				return err
			}
			plans[it.PlanID] = plan
			if planBlocks[it.PlanID], err = s.schedulePlanBlock(ctx, plan); err != nil {
				return err
			}
			if skip[it.PlanID], err = s.planJobActive(ctx, plan); err != nil {
				return err
			}
		}
		if skip[it.PlanID] {
			continue
		}
		if due, _ := scheduleDue(plan, it, today); !due || planBlocks[it.PlanID] != "" {
			continue
		}
		if msg, err := s.scheduleItemBlock(ctx, it); err != nil {
			return err
		} else if msg != "" {
			continue
		}
		if s.testBeforeScheduleStart != nil {
			s.testBeforeScheduleStart(it)
		}
		_, _, code, msg := s.startPlanItem(ctx, it, plan, plan.Roles)
		switch code {
		case 0:
			free--
			s.publishPlan(it.PlanID, false)
			s.flushProductions()
		case http.StatusConflict:
		case http.StatusBadRequest:
			if err := st.SetItemScheduleError(ctx, it.ID, msg); err != nil {
				return err
			}
			s.publishPlan(it.PlanID, false)
		case http.StatusServiceUnavailable:
			log.Printf("openace: auto schedule: engine not ready: %s", msg)
			return nil
		default:
			// An item deleted between the pick and the start is a skip.
			if _, gerr := st.GetPlanItem(ctx, it.ID); errors.Is(gerr, store.ErrNotFound) {
				continue
			}
			return fmt.Errorf("%s", msg)
		}
	}
	s.setScheduleBanner("")
	return nil
}

// runSchedule ticks at once, then every scheduleEvery, until ctx ends.
func (s *Server) runSchedule(ctx context.Context) {
	tick := func() {
		if err := s.scheduleTick(ctx); err != nil && ctx.Err() == nil {
			log.Printf("openace: auto schedule: %v", err)
			s.setScheduleBanner(scheduleBannerFailed + err.Error())
		}
	}
	tick()
	t := time.NewTicker(scheduleEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			tick()
		}
	}
}
