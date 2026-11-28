package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const (
	PlanItemPlanned   = "direncanakan"
	PlanItemProducing = "diproduksi"
	PlanItemDone      = "selesai"
)

// ErrPlanLocked is returned when a plan or item can no longer be changed
// because content was already generated from it.
var ErrPlanLocked = fmt.Errorf("%w: content has already been generated", ErrConflict)

// ContentPlan is a calendar plan for one persona. Dates are YYYY-MM-DD text.
type ContentPlan struct {
	ID, PersonaID, CopywritingID, VisualStyleID, StartDate string
	Days, PerDay                                           int
	GenerateMode                                           string
	GenerateDaysBefore                                     int
	Direction, ProductionID                                string
	AutoEnabled                                            bool
	Roles                                                  map[string]string
	CreatedAt, UpdatedAt                                   time.Time
}

// PlanItem is one calendar slot of a plan.
type PlanItem struct {
	ID, PlanID, Date                                                string
	Slot                                                            int
	Title, Goal, CopywritingID, VisualStyleID, Status, ProductionID string
	ScheduleError                                                   string
	CreatedAt, UpdatedAt                                            time.Time
}

const planCols = `id, persona_id, copywriting_id, visual_style_id, start_date, days, per_day, generate_mode, generate_days_before, direction, production_id, auto_enabled, roles, created_at, updated_at`

const itemCols = `id, plan_id, date, slot, title, goal, copywriting_id, visual_style_id, status, production_id, schedule_error, created_at, updated_at`

func parseTimes(created, updated string) (c, u time.Time, err error) {
	if c, err = parseTime(created); err != nil {
		return
	}
	u, err = parseTime(updated)
	return
}

func scanPlan(r scanner) (ContentPlan, error) {
	var p ContentPlan
	var created, updated, roles string
	var auto int
	if err := r.Scan(&p.ID, &p.PersonaID, &p.CopywritingID, &p.VisualStyleID, &p.StartDate, &p.Days, &p.PerDay,
		&p.GenerateMode, &p.GenerateDaysBefore, &p.Direction, &p.ProductionID, &auto, &roles, &created, &updated); err != nil {
		return ContentPlan{}, err
	}
	p.AutoEnabled = auto != 0
	if err := json.Unmarshal([]byte(roles), &p.Roles); err != nil {
		return ContentPlan{}, err
	}
	if p.Roles == nil {
		p.Roles = map[string]string{}
	}
	var err error
	p.CreatedAt, p.UpdatedAt, err = parseTimes(created, updated)
	return p, err
}

func scanPlanItem(r scanner) (PlanItem, error) {
	var it PlanItem
	var created, updated string
	if err := r.Scan(&it.ID, &it.PlanID, &it.Date, &it.Slot, &it.Title, &it.Goal, &it.CopywritingID,
		&it.VisualStyleID, &it.Status, &it.ProductionID, &it.ScheduleError, &created, &updated); err != nil {
		return PlanItem{}, err
	}
	var err error
	it.CreatedAt, it.UpdatedAt, err = parseTimes(created, updated)
	return it, err
}

func collectPlanItems(rows *sql.Rows) ([]PlanItem, error) {
	defer rows.Close()
	var out []PlanItem
	for rows.Next() {
		it, err := scanPlanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *Store) CreatePlan(ctx context.Context, p ContentPlan) (ContentPlan, error) {
	p.ID = newID()
	p.CreatedAt = time.Now().UTC()
	p.UpdatedAt = p.CreatedAt
	if p.Roles == nil {
		p.Roles = map[string]string{}
	}
	roles, err := json.Marshal(p.Roles)
	if err != nil {
		return ContentPlan{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO content_plans (`+planCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.ID, p.PersonaID, p.CopywritingID, p.VisualStyleID, p.StartDate, p.Days, p.PerDay, p.GenerateMode,
		p.GenerateDaysBefore, p.Direction, p.ProductionID, boolInt(p.AutoEnabled), string(roles),
		formatTime(p.CreatedAt), formatTime(p.UpdatedAt))
	if err != nil {
		return ContentPlan{}, err
	}
	return p, nil
}

func (s *Store) GetPlan(ctx context.Context, id string) (ContentPlan, error) {
	p, err := scanPlan(s.db.QueryRowContext(ctx, `SELECT `+planCols+` FROM content_plans WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ContentPlan{}, ErrNotFound
	}
	return p, err
}

func (s *Store) GetPlanByProduction(ctx context.Context, productionID string) (ContentPlan, error) {
	p, err := scanPlan(s.db.QueryRowContext(ctx,
		`SELECT `+planCols+` FROM content_plans WHERE production_id=? ORDER BY created_at DESC, rowid DESC LIMIT 1`, productionID))
	if errors.Is(err, sql.ErrNoRows) {
		return ContentPlan{}, ErrNotFound
	}
	return p, err
}

// ListPlans returns every plan, newest first.
func (s *Store) ListPlans(ctx context.Context) ([]ContentPlan, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+planCols+` FROM content_plans ORDER BY created_at DESC, rowid DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ContentPlan
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PlanItemCounts maps plan ID to its number of items.
func (s *Store) PlanItemCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT plan_id, COUNT(*) FROM plan_items GROUP BY plan_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

func (s *Store) ListPlanItems(ctx context.Context, planID string) ([]PlanItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+itemCols+` FROM plan_items WHERE plan_id=? ORDER BY date, slot, rowid`, planID)
	if err != nil {
		return nil, err
	}
	return collectPlanItems(rows)
}

// PlanItemsInRange returns items with from <= date <= to; empty personaID means all personas.
// Order: date, plan created_at, slot.
func (s *Store) PlanItemsInRange(ctx context.Context, from, to, personaID string) ([]PlanItem, error) {
	q := `SELECT ` + prefixCols("i.", itemCols) + ` FROM plan_items i JOIN content_plans p ON p.id=i.plan_id WHERE i.date>=? AND i.date<=?`
	args := []any{from, to}
	if personaID != "" {
		q += ` AND p.persona_id=?`
		args = append(args, personaID)
	}
	q += ` ORDER BY i.date, p.created_at, p.rowid, i.slot, i.rowid`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return collectPlanItems(rows)
}

func prefixCols(prefix, cols string) string {
	out := ""
	start := 0
	for i := 0; i <= len(cols); i++ {
		if i == len(cols) || cols[i] == ',' {
			c := cols[start:i]
			for len(c) > 0 && c[0] == ' ' {
				c = c[1:]
			}
			if out != "" {
				out += ", "
			}
			out += prefix + c
			start = i + 1
		}
	}
	return out
}

// PersonaPlanTitles returns item titles of the persona's plans (excluding
// excludePlanID), newest item first. limit <= 0 means no limit.
func (s *Store) PersonaPlanTitles(ctx context.Context, personaID, excludePlanID string, limit int) ([]string, error) {
	q := `SELECT i.title FROM plan_items i JOIN content_plans p ON p.id=i.plan_id WHERE p.persona_id=? AND p.id<>? ORDER BY i.created_at DESC, i.rowid DESC`
	args := []any{personaID, excludePlanID}
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// planLocked reports whether any item of the plan is past "direncanakan".
func planLocked(ctx context.Context, tx *sql.Tx, planID string) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM plan_items WHERE plan_id=? AND status<>?`, planID, PlanItemPlanned).Scan(&n)
	return n > 0, err
}

// ReplacePlanItems swaps all items of a plan for items (new IDs, status
// direncanakan) in one transaction. ErrNotFound if the plan is gone, ErrPlanLocked if any item already moved on.
func (s *Store) ReplacePlanItems(ctx context.Context, planID string, items []PlanItem) ([]PlanItem, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM content_plans WHERE id=?`, planID).Scan(&exists); err != nil {
		return nil, err
	} else if exists == 0 {
		return nil, ErrNotFound
	}
	if locked, err := planLocked(ctx, tx, planID); err != nil {
		return nil, err
	} else if locked {
		return nil, ErrPlanLocked
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM plan_items WHERE plan_id=?`, planID); err != nil {
		return nil, err
	}
	out := make([]PlanItem, 0, len(items))
	for _, it := range items {
		it.ID = newID()
		it.PlanID = planID
		it.Status = PlanItemPlanned
		it.ProductionID = ""
		it.CreatedAt = time.Now().UTC()
		it.UpdatedAt = it.CreatedAt
		if _, err := tx.ExecContext(ctx, `INSERT INTO plan_items (`+itemCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			it.ID, it.PlanID, it.Date, it.Slot, it.Title, it.Goal, it.CopywritingID, it.VisualStyleID,
			it.Status, it.ProductionID, "", formatTime(it.CreatedAt), formatTime(it.UpdatedAt)); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) GetPlanItem(ctx context.Context, id string) (PlanItem, error) {
	it, err := scanPlanItem(s.db.QueryRowContext(ctx, `SELECT `+itemCols+` FROM plan_items WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return PlanItem{}, ErrNotFound
	}
	return it, err
}

// UpdatePlanItem writes title, goal, copywriting_id and visual_style_id of an
// item that is still direncanakan.
func (s *Store) UpdatePlanItem(ctx context.Context, it PlanItem) (PlanItem, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE plan_items SET title=?, goal=?, copywriting_id=?, visual_style_id=?, updated_at=? WHERE id=? AND status=?`,
		it.Title, it.Goal, it.CopywritingID, it.VisualStyleID, formatTime(time.Now()), it.ID, PlanItemPlanned)
	if err != nil {
		return PlanItem{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.GetPlanItem(ctx, it.ID); err != nil {
			return PlanItem{}, err
		}
		return PlanItem{}, ErrPlanLocked
	}
	return s.GetPlanItem(ctx, it.ID)
}

// LinkPlanItemProduction links a direncanakan item to the production made
// from it and marks it diproduksi. ErrNotFound for an unknown item, an error
// wrapping ErrConflict when the item is not direncanakan.
func (s *Store) LinkPlanItemProduction(ctx context.Context, itemID, productionID string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE plan_items SET status=?, production_id=?, updated_at=? WHERE id=? AND status=?`,
		PlanItemProducing, productionID, formatTime(time.Now()), itemID, PlanItemPlanned)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.GetPlanItem(ctx, itemID); err != nil {
			return err
		}
		return fmt.Errorf("%w: item has already been produced", ErrConflict)
	}
	return nil
}

// RelinkPlanItemProduction points a diproduksi item at a new production, only
// while it is still linked to oldProductionID. ErrNotFound for an unknown item,
// an error wrapping ErrConflict otherwise.
func (s *Store) RelinkPlanItemProduction(ctx context.Context, itemID, oldProductionID, newProductionID string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE plan_items SET production_id=?, updated_at=? WHERE id=? AND status=? AND production_id=?`,
		newProductionID, formatTime(time.Now()), itemID, PlanItemProducing, oldProductionID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.GetPlanItem(ctx, itemID); err != nil {
			return err
		}
		return fmt.Errorf("%w: item has already been produced", ErrConflict)
	}
	return nil
}

func (s *Store) SetPlanItemStatus(ctx context.Context, id, status, productionID string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE plan_items SET status=?, production_id=?, updated_at=? WHERE id=?`,
		status, productionID, formatTime(time.Now()), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeletePlanItem(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM plan_items WHERE id=? AND status=?`, id, PlanItemPlanned)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.GetPlanItem(ctx, id); err != nil {
			return err
		}
		return ErrPlanLocked
	}
	return nil
}

// DeletePlan removes a plan and its items; ErrPlanLocked if any item moved past direncanakan.
func (s *Store) DeletePlan(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// An item that can be produced again (its production failed, is gone, or is
	// active with a failed task and nothing running) does not hold the plan.
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM plan_items i WHERE plan_id=? AND status<>? AND NOT (status=? AND (
		COALESCE((SELECT p.status FROM productions p WHERE p.id=i.production_id), 'failed')='failed' OR (
		(SELECT p.status FROM productions p WHERE p.id=i.production_id)='active'
		AND EXISTS (SELECT 1 FROM tasks t WHERE t.production_id=i.production_id AND t.status='failed')
		AND NOT EXISTS (SELECT 1 FROM tasks t WHERE t.production_id=i.production_id AND t.status IN ('running','needs_you','waiting_quota')))))`,
		id, PlanItemPlanned, PlanItemProducing).Scan(&n); err != nil {
		return err
	} else if n > 0 {
		return ErrPlanLocked
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM plan_items WHERE plan_id=?`, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM content_plans WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// UpdatePlanSchedule sets the auto switch and role profiles of a plan.
// ErrNotFound for an unknown plan.
func (s *Store) UpdatePlanSchedule(ctx context.Context, id string, autoEnabled bool, roles map[string]string) (ContentPlan, error) {
	if roles == nil {
		roles = map[string]string{}
	}
	b, err := json.Marshal(roles)
	if err != nil {
		return ContentPlan{}, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE content_plans SET auto_enabled=?, roles=?, updated_at=? WHERE id=?`,
		boolInt(autoEnabled), string(b), formatTime(time.Now()), id)
	if err != nil {
		return ContentPlan{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ContentPlan{}, ErrNotFound
	}
	return s.GetPlan(ctx, id)
}

// SetItemScheduleError records (or, with an empty msg, clears) why the
// scheduler cannot produce an item. Only direncanakan items take it: ErrNotFound
// for an unknown item, an error wrapping ErrConflict otherwise.
func (s *Store) SetItemScheduleError(ctx context.Context, itemID, msg string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE plan_items SET schedule_error=?, updated_at=? WHERE id=? AND status=?`,
		msg, formatTime(time.Now()), itemID, PlanItemPlanned)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.GetPlanItem(ctx, itemID); err != nil {
			return err
		}
		return fmt.Errorf("%w: item has already been produced", ErrConflict)
	}
	return nil
}

// ScheduledItems returns direncanakan items without a schedule error whose
// plan has auto on, in queue order: date, plan created_at, slot.
func (s *Store) ScheduledItems(ctx context.Context) ([]PlanItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+prefixCols("i.", itemCols)+` FROM plan_items i JOIN content_plans p ON p.id=i.plan_id
		WHERE i.status=? AND i.schedule_error='' AND p.auto_enabled=1
		ORDER BY i.date, p.created_at, p.rowid, i.slot, i.rowid`, PlanItemPlanned)
	if err != nil {
		return nil, err
	}
	return collectPlanItems(rows)
}

// ActiveLinkedProductions counts distinct productions linked to a diproduksi
// plan item that have a queued or running task.
func (s *Store) ActiveLinkedProductions(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT i.production_id) FROM plan_items i
		JOIN tasks t ON t.production_id=i.production_id
		WHERE i.status=? AND t.status IN ('queued','running')`, PlanItemProducing).Scan(&n)
	return n, err
}
