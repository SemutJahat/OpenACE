# Content Planner Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A Content Planner agent job fills a month calendar with a title and goal per slot for one brand persona, and the owner can edit, re-style, and delete the planned items.

**Architecture:**
- New SQLite tables `content_plans` and `plan_items`, with store CRUD.
- `POST /api/plans` writes the plan row and starts a one-task production of kind `plan`, run by the built-in role and team `content-planner`.
- The agent saves its result through `openace plan save`. The calendar reads and edits items through `/api/plan-items`.
- Plan status is derived on every read from the item count and the job's task.
- A new web page draws the Monday-first month grid with shadcn parts.

**Tech Stack:** Go 1.27 (net/http, SQLite store, pipeline engine), React + TypeScript + shadcn/ui, vitest.

**Spec:** `docs/superpowers/specs/2026-11-24-openace-content-planner-design.md`

## Global Constraints

- No new Go or npm dependencies. Radix Icons only. Use the existing shadcn components in `web/src/components/ui/`.
- UI copy and server error messages are in Indonesian.
- Agents never see provider keys. They read and write only inside the job folder.
- `plan save` follows the skill rule of `copywriting save`/`visual save`. A caller without skill `content-planning` gets 403.
- Dates are stored as calendar text `YYYY-MM-DD` with no time zone. A date is valid only if `time.Parse("2006-01-02", s)` succeeds and re-formatting gives back the same string, so `2026-11-5` is invalid.
- "Today" for validation is the server's local date, from the overridable `var planToday = func() string { return time.Now().Format("2006-01-02") }`. The calendar's today marker uses the browser's local date.
- Limits:
  - `days` 1–31, `perDay` 1–5;
  - `generateMode` is `now` or `before`, and `generateDaysBefore` is 1–30 for `before` and is stored as 0 for `now`;
  - `direction` ≤ 2000 runes;
  - `title` 1–150 runes and `goal` 1–500 runes, counted after `strings.TrimSpace`;
  - `plan.json` ≤ 256 KiB;
  - `previous.md` holds ≤ 200 titles;
  - a `GET /api/plan-items` range spans ≤ 62 days.
- Item statuses are `direncanakan`, `diproduksi` and `selesai`. Part A only ever writes `direncanakan`.
- Plan status is derived and never stored:
  - `siap` when the plan has items;
  - `menyusun` when it has no items and its job has an active task (`backlog`, `queued`, `running`, `needs_you`), or the job production is `active` with no tasks yet;
  - `gagal` otherwise, which covers a stopped or done task, a failed production, and a missing production.
  - `rebuilding` is true when the plan has items and an active task.
- Titles are compared normalized: `strings.Join(strings.Fields(strings.ToLower(s)), " ")`.
- Planner constants are separate from Master Data and never enter `catalog.MasterTeam`/`MasterRole`:
  - `catalog.PlannerTeam = "content-planner"`;
  - `catalog.PlannerRole = "content-planner"`;
  - `catalog.PlanKind = "plan"`;
  - skill `content-planning`.
- Every plan or item change publishes `s.events.publish("plan", map[string]any{"id": <planID>, "deleted": <bool>})`.
- Never stage `.DS_Store`, `.claude/`, `.superpowers/`, `web/tsconfig.tsbuildinfo`. After a web build, run `git checkout web/dist/.gitkeep`.
- Commit messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus

- **startDate boundary.** A `startDate` equal to today must be accepted, and yesterday rejected. An off-by-one here blocks same-day planning (Task 3 test).
- **Non-canonical dates.** The agent may write dates like `2026-11-5` or `2026-11-05T00:00:00Z` in `plan.json`. They must be rejected with a clear message, not silently matched to a slot or stored (Task 4 test).
- **Duplicate titles that differ only in case or spaces.** Within one file, or against another plan of the same persona, these count as duplicates. The same title under a different persona is allowed (Task 4 tests).
- **Deleted references.** After a persona or copywriting is deleted, the calendar listing must still answer 200, marking the reference missing with an empty name, not 500 or dropping the item (Task 5 test).
- **Deleting a plan whose job is still queued.** The queued task must stop, rather than the delete failing because `Engine.Stop` only accepts running and needs_you tasks (Task 5 engine test).

---

### Task 1: Store: plans and items

**Files:**
- Modify: `internal/store/store.go` (append one migration to `migrations`)
- Create: `internal/store/plans.go`
- Test: `internal/store/plans_test.go`

**Interfaces:**
- Produces:
  ```go
  const (PlanItemPlanned = "direncanakan"; PlanItemProducing = "diproduksi"; PlanItemDone = "selesai")
  var ErrPlanLocked = fmt.Errorf("%w: konten sudah di-generate", ErrConflict)
  type ContentPlan struct {
      ID, PersonaID, CopywritingID, VisualStyleID, StartDate string
      Days, PerDay int
      GenerateMode string
      GenerateDaysBefore int
      Direction, ProductionID string
      CreatedAt, UpdatedAt time.Time
  }
  type PlanItem struct {
      ID, PlanID, Date string
      Slot int
      Title, Goal, CopywritingID, VisualStyleID, Status, ProductionID string
      CreatedAt, UpdatedAt time.Time
  }
  func (s *Store) CreatePlan(ctx context.Context, p ContentPlan) (ContentPlan, error)        // new ID and times
  func (s *Store) GetPlan(ctx context.Context, id string) (ContentPlan, error)               // ErrNotFound
  func (s *Store) GetPlanByProduction(ctx context.Context, productionID string) (ContentPlan, error)
  func (s *Store) ListPlans(ctx context.Context) ([]ContentPlan, error)                      // newest first
  func (s *Store) PlanItemCounts(ctx context.Context) (map[string]int, error)                // plan ID -> item count
  func (s *Store) ListPlanItems(ctx context.Context, planID string) ([]PlanItem, error)      // by date, slot
  func (s *Store) PlanItemsInRange(ctx context.Context, from, to, personaID string) ([]PlanItem, error)
  func (s *Store) PersonaPlanTitles(ctx context.Context, personaID, excludePlanID string, limit int) ([]string, error)
  func (s *Store) ReplacePlanItems(ctx context.Context, planID string, items []PlanItem) ([]PlanItem, error)
  func (s *Store) GetPlanItem(ctx context.Context, id string) (PlanItem, error)
  func (s *Store) UpdatePlanItem(ctx context.Context, it PlanItem) (PlanItem, error)
  func (s *Store) SetPlanItemStatus(ctx context.Context, id, status, productionID string) error // for B/C and tests
  func (s *Store) DeletePlanItem(ctx context.Context, id string) error
  func (s *Store) DeletePlan(ctx context.Context, id string) error
  ```
- Method rules:
  - `PlanItemsInRange` covers `from ≤ date ≤ to`. An empty `personaID` means all personas. Order: date, then the plan's `created_at`, then slot.
  - `PersonaPlanTitles` returns the titles of items of the persona's plans, excluding `excludePlanID`, newest item first. `limit ≤ 0` means no limit.
  - `ReplacePlanItems` runs in one transaction:
    - it fails with `ErrPlanLocked` if any existing item of the plan is not `direncanakan`;
    - otherwise it deletes the plan's items and inserts the new ones with new IDs and status `direncanakan`;
    - it returns the inserted items.
  - `UpdatePlanItem` writes `title, goal, copywriting_id, visual_style_id`. It gives `ErrPlanLocked` when the stored status is not `direncanakan`, and `ErrNotFound` for an unknown ID.
  - `DeletePlanItem` gives `ErrPlanLocked` when the stored status is not `direncanakan`.
  - `DeletePlan` runs in one transaction. It gives `ErrPlanLocked` if any item is not `direncanakan`, and otherwise deletes the items and then the plan.
- Migration: tables `content_plans` and `plan_items` with the columns in the spec's Data section, plus indexes `plan_items(plan_id)`, `plan_items(date)` and `content_plans(production_id)`.

- [ ] **Step 1: Write the failing tests** in `internal/store/plans_test.go`:
  - `TestPlanCreateAndItems`:
    - Create a plan with `ProductionID: "job1"`.
    - `ReplacePlanItems` with items, in this order: (`2026-11-26` slot 1), (`2026-11-25` slot 2), (`2026-11-25` slot 1).
    - `ListPlanItems` returns them ordered 25/1, 25/2, 26/1, all with status `direncanakan`.
    - `GetPlanByProduction("job1")` returns the plan. `GetPlan("nope")` gives `ErrNotFound`.
    - `PlanItemCounts()[plan.ID] == 3`.
  - `TestPlanLocked`:
    - `SetPlanItemStatus(item, "diproduksi", "p9")`.
    - Each of these gives `errors.Is(err, ErrPlanLocked)` and `errors.Is(err, ErrConflict)`: `ReplacePlanItems`, `UpdatePlanItem` (on that item), `DeletePlanItem` (on that item) and `DeletePlan`.
    - `ListPlanItems` still returns the original items.
  - `TestPlanItemsInRangeOrder`:
    - Plan A (persona P1) is created before plan B (persona P2). Both have items on `2026-11-25` in slots 2 and 1.
    - `PlanItemsInRange("2026-11-25","2026-11-25","")` returns A/1, A/2, B/1, B/2.
    - With `"P2"` it returns only B's items.
    - A range `2026-11-26`–`2026-11-30` returns nothing.
  - `TestPersonaPlanTitles`:
    - Persona P1 has plans X (older items) and Y (newer items). Persona P2 has plan Z.
    - `PersonaPlanTitles(P1, X.ID, 0)` returns only Y's titles, newest first.
    - `PersonaPlanTitles(P1, "", 1)` returns one title.
    - Z's titles never appear.
  - `TestDeletePlan`: `DeletePlan` removes the plan and its items. `GetPlan` gives `ErrNotFound`, and `ListPlanItems` is empty.

- [ ] **Step 2: Run** `go test ./internal/store/ -run 'Plan'`. Expect a build failure: the types and methods are undefined.

- [ ] **Step 3: Implement** the migration and `plans.go`. Follow the scan/`formatTime` patterns in `personas.go`.

- [ ] **Step 4: Run** `go vet ./internal/store/ && go test -race ./internal/store/`. Expect PASS, including `upgrade_test.go`.

- [ ] **Step 5: Commit** `feat(store): content plans and plan items`.

### Task 2: Planner role, team, skill and production kind

**Files:**
- Modify:
  - `internal/catalog/roles.go`: append role `content-planner` to `Roles`;
  - `internal/catalog/teams.go`: append team `content-planner` to `Teams`, plus the planner constants;
  - `internal/catalog/prompt.go`: around line 170, for kind `plan` add the line `- Hasil rencana ditulis di plan/.`;
  - `internal/pipeline/engine.go`:
    - `writeProductionFolder` also creates `plan/` when `p.Kind == catalog.PlanKind`;
    - update the `Kind` field comment;
  - `internal/server/productions.go`: `listProductions` accepts `plan`.
- Create: `internal/skills/builtin/content-planning/SKILL.md`
- Test: `internal/catalog/catalog_test.go`, `internal/skills/skills_test.go`, `internal/server/productions_test.go`

**Interfaces:**
- Produces:
  - `catalog.PlannerTeam`, `catalog.PlannerRole` and `catalog.PlanKind`, with the values in Global Constraints.
  - The role:
    - `{ID: "content-planner", Name: "Content Planner"}`;
    - Goal `Menyusun rencana konten beberapa hari ke depan: judul dan goal per slot, sesuai persona brand.`;
    - Instructions `Ikuti skill content-planning langkah demi langkah. Simpan hasilnya dengan "$OPENACE_BIN" plan save --file plan/plan.json.`;
    - Outputs `["plan/plan.json"]` and Skills `["content-planning"]`.
  - The team: `{ID: "content-planner", Name: "Content Planner", ContentType: AnalysisContentType, Builtin: true}` with one stage `{ID: "plan", Role: "content-planner"}`.
  - `GET /api/productions?kind=plan` gives 200.
- Skill `content-planning`:
  - Frontmatter `name: content-planning`. The description is in Indonesian and starts with `Pakai saat`.
  - The body is in Indonesian, in the style of `copywriting-format/SKILL.md`, and gives the spec's 7 steps.
  - Step 6 says exactly how to call it: `"$OPENACE_BIN" plan save --file plan/plan.json`.
  - It shows the file shape `[{"date": "YYYY-MM-DD", "title": "...", "goal": "..."}]`.
  - It says the server checks strictly, so the agent fixes the file and calls again until it passes.
  - It says to write in the persona's language.
  - Step 7 reports through `report`.
- `Library.Seed` inserts missing IDs, so existing databases get the role and team on the next start. Nothing else is needed.

- [ ] **Step 1: Write the failing tests:**
  - `TestPlannerCatalog` (catalog):
    - `FindRole(PlannerRole)` has Skills `[content-planning]` and Outputs `[plan/plan.json]`.
    - The team `PlannerTeam` is in `Teams` with `ContentType == AnalysisContentType` and one stage `plan`, and passes `Validate(nil)`.
    - `MasterTeam` has no value `PlannerTeam`.
  - In skills tests: built-in `content-planning` is listed, its frontmatter passes `validate`, and its body contains `plan save --file plan/plan.json`.
  - `TestListProductionsPlanKind` (server):
    - `GET /api/productions?kind=plan` gives 200 `[]`.
    - `kind=bogus` still gives 400.

- [ ] **Step 2: Run** `go test ./internal/catalog/ ./internal/skills/ ./internal/server/ -run 'Planner|content-planning|PlanKind|Builtin'`. Expect FAIL.

- [ ] **Step 3: Implement** the files above.

- [ ] **Step 4: Run** `go vet ./... && go test ./internal/catalog/ ./internal/skills/ ./internal/pipeline/ ./internal/server/`. Expect PASS. Built-in count assertions in existing tests may need their expected numbers raised.

- [ ] **Step 5: Commit** `feat(catalog): content planner role, team and skill`.

### Task 3: Create and list plans

**Files:**
- Create:
  - `internal/server/plans_api.go`: routes registered through `apiRoutes` in `init`, plus the handlers and `planStatus`;
  - `internal/server/plans_files.go`: the job file builders.
- Modify: `internal/server/masterdata_jobs.go`. Extract its profile choice into the shared helper below, with no behavior change.
- Test: `internal/server/plans_api_test.go`, `internal/server/plans_status_test.go`

**Interfaces:**
- Consumes: Task 1's store API, Task 2's constants.
- Produces:
  - `func (s *Server) jobProfile(ctx context.Context, tpl catalog.Team, roleID, requested string) (profileID string, code int, msg string)`:
    - order: requested, then the role's `DefaultProfileID`, then `tpl.Roles[roleID]`;
    - no profile gives `400 errPickProfile`, and an unknown profile gives `400 errNoProfile`;
    - success gives code 0.
    - `startMasterJob` uses it too.
  - `func planStatus(itemCount int, prod *store.Production, tasks []store.Task) (status string, rebuilding bool)`. `prod` is nil when the production is missing. The rules are in Global Constraints.
  - `func (s *Server) publishPlan(id string, deleted bool)`
  - `planJSON`, which Task 5 and the web use:
    ```
    {id, personaId, personaName, personaMissing, copywritingId, copywritingName, copywritingMissing,
     visualStyleId, visualStyleName, visualStyleMissing, startDate, endDate, days, perDay,
     generateMode, generateDaysBefore, direction, jobId, status, rebuilding, itemCount, createdAt}
    ```
    `endDate` is `startDate + days − 1`. A missing reference has an empty name and `…Missing: true`.
  - Routes:
    - `POST /api/plans`, which returns 201 `{"plan": planJSON, "job": productionJSON}`;
    - `GET /api/plans`, which returns `[planJSON]` newest first, always an array.
- Validation messages for `POST /api/plans` (400):
  - `persona tidak ditemukan`;
  - `errNoCopywriting`, `errNoVisualStyle`;
  - `tanggal mulai harus berformat YYYY-MM-DD`;
  - `tanggal mulai tidak boleh sebelum hari ini`;
  - `jumlah hari harus 1 sampai 31`;
  - `konten per hari harus 1 sampai 5`;
  - `waktu generate harus now atau before`;
  - `jumlah hari sebelum harus 1 sampai 30`;
  - `arahan tambahan maksimal 2000 karakter`;
  - the profile errors from `jobProfile`.
  - A missing planner team gives 409 `team content-planner tidak ada; jalankan ulang OpenACE untuk memulihkannya`.
- The job: `e.NewProduction` with:
  - Kind `plan`, Language `id`, TeamID `PlannerTeam`, and Roles `{PlannerRole: profile}`;
  - Title `Rencana konten: <persona name>, <startDate>–<endDate>`;
  - Brief: markdown listing the inputs (persona, copywriting, visual, range, per day, direction) and pointing to the files under `plan/`;
  - `Prepare`:
    - writes `plan/persona.md`, `plan/copywriting.md`, `plan/visual.md`, `plan/slots.json` and `plan/previous.md`;
    - then calls `CreatePlan` with `ProductionID: p.ID`.
  - Then `publishPlan(plan.ID, false)` and `flushProductions()`.
- Job file contents:
  - `persona.md`: name, description, and every non-empty `masterdata.PersonaIdentity` field as `## <Indonesian label>`.
  - `copywriting.md`: name, signature as pretty JSON, and format.
  - `visual.md`: name, family, art style, summary and style.
  - `slots.json`: `[{"date":"…","count":perDay}]` for each day.
  - `previous.md`: `PersonaPlanTitles(persona, "", 200)`, one `- <title>` per line, or `(belum ada)` when there are none.

- [ ] **Step 1: Write the failing tests:**
  - `TestPlanStatus` (pure, table):
    - 2 items with a `running` task gives `siap` and rebuilding true.
    - 2 items with a `done` task gives `siap` and rebuilding false.
    - 0 items with a `queued`, `running`, `needs_you` or `backlog` task gives `menyusun`.
    - 0 items with a `failed` or `done` task gives `gagal`.
    - 0 items with a nil production gives `gagal`.
    - 0 items, production `active` and no tasks gives `menyusun`.
    - 0 items, production `failed` and no tasks gives `gagal`.
  - `TestCreatePlanValidation`:
    - Stub `planToday` to `2026-11-24` and restore it with `t.Cleanup`.
    - Each bad body gives 400 with its message: an unknown persona, copywriting or visual style; `startDate` values `2026-11-5` and `2026-11-23`; `days` 0 and 32; `perDay` 0 and 6; `generateMode` `later`; `before` with 0 or 31; a 2001-rune `direction`.
    - No production is created in any of these cases.
  - `TestCreatePlanStartToday`: `startDate` `2026-11-24` (equal to the stub) gives 201.
  - `TestCreatePlanStartsJob`:
    - Seed persona P1 (Audience `pekerja kantoran`) with an existing plan whose item title is `Judul Lama`, persona P2 with an item `Judul Lain`, one copywriting and one visual style.
    - POST with `days: 3`, `perDay: 2` and `generateMode: "now"`.
    - The response is 201 with `plan.status == "menyusun"`, `plan.endDate == start+2`, `plan.generateDaysBefore == 0`, and `job.kind == "plan"`.
    - In the job folder:
      - `plan/slots.json` decodes to 3 entries, each with count 2;
      - `plan/persona.md` contains `pekerja kantoran`;
      - `plan/previous.md` contains `Judul Lama` and not `Judul Lain`.
    - `GET /api/productions?kind=plan` lists the job, and `GET /api/productions` does not.
    - `GET /api/plans` lists the plan with `jobId` equal to the job ID.
  - `TestPlanFailedWithoutItems`:
    - Stop the job's running task via `POST /api/tasks/{id}/stop`.
    - `GET /api/plans` then shows `status: "gagal"`.
  - The existing `masterdata_jobs_test.go` profile tests still pass unchanged.

- [ ] **Step 2: Run** `go test ./internal/server/ -run 'PlanStatus|CreatePlan|PlanFailed'`. Expect FAIL.

- [ ] **Step 3: Implement** the files above.

- [ ] **Step 4: Run** `go vet ./... && go test -race ./internal/server/`. Expect PASS.

- [ ] **Step 5: Commit** `feat(server): start content planner jobs and list plans`.

### Task 4: `openace plan save`

**Files:**
- Create: `internal/server/tools_plan.go`, which registers `agentTools["plan-save"]` in `init`.
- Modify:
  - `internal/agentcli/agentcli.go`: add `case "plan": return parsePlan(args, stderr)`;
  - `cmd/openace/main.go`: add `"plan"` to the agent command list at line 77 and to the usage string.
- Test: `internal/server/tools_plan_test.go`, `internal/agentcli/agentcli_test.go`

**Interfaces:**
- Consumes:
  - `agentToolTask(ctx, b, "plan-save", "content-planning")`;
  - `mdRead(p, rel, 256<<10)`;
  - Task 1's `GetPlanByProduction`, `PersonaPlanTitles` and `ReplacePlanItems`;
  - Task 3's `publishPlan`.
- Produces:
  - Agent action `plan-save` with body `{file}`, returning 200 `{"saved": N}`.
  - CLI `openace plan save --file <rel>`:
    - it builds `request{"plan-save", {"file": rel}, …}` and prints `tersimpan: N konten`;
    - a missing `--file`, a non-relative path (checked through `relPath`), or an unknown subcommand gives a usage error;
    - the usage line is `pemakaian: openace plan save --file plan/plan.json`.
- Checks, in order. Every failure is 400 (`badInput`) and saves nothing:
  1. The JSON must be valid: `file plan.json tidak valid: <err>`.
  2. Each item, by 1-based index:
     - the date must be canonical: `item %d: tanggal %q harus berformat YYYY-MM-DD`;
     - the date must fall inside the plan: `item %d: tanggal %s di luar rentang rencana`;
     - the title must be 1–150 runes: `item %d: judul wajib 1 sampai 150 karakter`;
     - the goal must be 1–500 runes: `item %d: goal wajib 1 sampai 500 karakter`.
  3. Each date must hold exactly `perDay` items: `tanggal %s harus berisi %d konten, ada %d`. Dates are checked in order, and a date with zero items also fails.
  4. No duplicate titles within the file: `judul ganda dalam rencana: %q`.
  5. No title already used by another plan of the same persona (`PersonaPlanTitles(persona, plan.ID, 0)`): `judul sudah pernah direncanakan untuk persona ini: %q`.
- Titles and goals are trimmed before storing. Slots number 1.. per date, in file order.
- 409 cases:
  - the production has no plan: `rencana untuk job ini sudah dihapus`;
  - `ReplacePlanItems` gives `ErrPlanLocked`: `ada konten rencana ini yang sudah di-generate`.
- Success: `publishPlan(plan.ID, false)`.

- [ ] **Step 1: Write the failing tests.**
  - Server tests (`tools_plan_test.go`):
    - Get a task with `e.roleTask(t, "content-planner")`.
    - Create its plan directly with `Store.CreatePlan{ProductionID: it.pid, StartDate: "2026-11-25", Days: 2, PerDay: 2, PersonaID: P1, ...}`.
    - Write `plan/plan.json` with `writeProdFile`.
    - Tests:
      - `TestPlanSaveAccepts`:
        - 4 valid items give 200 `{"saved":4}`.
        - `ListPlanItems` shows slots 1 and 2 per date in file order, with trimmed titles.
      - `TestPlanSaveRejects` (table; each case gives 400 with its message substring, and `ListPlanItems` stays empty):
        - one date with 3 items and the other with 1;
        - date `2026-11-27`;
        - date `2026-11-5`;
        - date `2026-11-25T00:00:00Z`;
        - titles `Kopi Pagi` and `  kopi   PAGI ` in one file;
        - a title equal (normalized) to an item of another P1 plan;
        - a 151-rune title;
        - an empty goal;
        - `not json`.
      - `TestPlanSaveOtherPersonaSameTitle`: a title used by a P2 plan is accepted.
      - `TestPlanResaveReplaces`:
        - Save, then change an item through `Store.UpdatePlanItem`.
        - Save a new file that reuses one old title of this same plan. It gives 200.
        - `ListPlanItems` equals the new file only.
      - `TestPlanResaveLocked`: after `SetPlanItemStatus(…, "diproduksi", "x")`, a save gives 409 `ada konten rencana ini yang sudah di-generate`.
      - `TestPlanSaveForbidden`: with `e.roleTask(t, "researcher")`, the call gives 403.
      - `TestPlanSaveAfterDelete`: after `Store.DeletePlan`, a save gives 409 `rencana untuk job ini sudah dihapus`.
  - `TestParsePlan` (agentcli):
    - `plan save --file plan/plan.json` gives action `plan-save` with body `{"file":"plan/plan.json"}`.
    - Each of these fails: `plan save`, `plan save --file /etc/x`, `plan foo`, and `plan`.

- [ ] **Step 2: Run** `go test ./internal/server/ ./internal/agentcli/ -run 'PlanSave|PlanResave|ParsePlan'`. Expect FAIL.

- [ ] **Step 3: Implement** the files above.

- [ ] **Step 4: Run** `go vet ./... && go test -race ./internal/server/ ./internal/agentcli/ ./cmd/...`. Expect PASS.

- [ ] **Step 5: Commit** `feat: openace plan save`.

### Task 5: Calendar API and plan deletion

**Files:**
- Modify:
  - `internal/server/plans_api.go`: add the routes below;
  - `internal/pipeline/engine.go`: add `Cancel` next to `Stop`.
- Test:
  - `internal/server/plans_api_test.go`;
  - `internal/pipeline/` (next to the existing Stop tests): `TestCancel`.

**Interfaces:**
- Consumes: Tasks 1 and 3.
- Produces:
  - `func (e *Engine) Cancel(ctx context.Context, taskID string) error`:
    - a `running` or `needs_you` task behaves exactly like `Stop`;
    - a `queued` or `backlog` task becomes `failed` with note `noteStopped` and `EndedAt` now, is saved through `e.save`, and the schedule runs;
    - a `done` or `failed` task is left unchanged and returns nil.
  - `planItemJSON`:
    ```
    {id, planId, jobId, date, slot, title, goal, personaId, personaName, personaMissing,
     copywritingId, copywritingName, copywritingMissing, visualStyleId, visualStyleName,
     visualStyleMissing, status, productionId}
    ```
  - Routes:
    - `GET /api/plan-items?from&to&personaId`:
      - returns `[planItemJSON]`, always an array, in store order;
      - a missing or non-canonical `from`/`to` gives 400 `from dan to harus berformat YYYY-MM-DD`;
      - `from > to` or a span over 62 days gives 400 `rentang tanggal maksimal 62 hari`.
    - `PATCH /api/plan-items/{id}` with body `{title?, goal?, copywritingId?, visualStyleId?}`:
      - returns 200 `planItemJSON`;
      - an unknown ID gives 404 `konten tidak ditemukan`;
      - a locked item gives 409 `konten ini sudah di-generate`;
      - a bad title or goal gives 400 with the Task 4 wording without the `item %d:` prefix;
      - an unknown copywriting or visual style gives 400 `errNoCopywriting` or `errNoVisualStyle`.
    - `DELETE /api/plan-items/{id}`: 204, 404 or 409, with the same messages.
    - `DELETE /api/plans/{id}`:
      - an unknown plan gives 404 `rencana tidak ditemukan`;
      - if any item is locked: 409 `ada konten rencana ini yang sudah di-generate`, checked before stopping anything;
      - otherwise it calls `e.Cancel` on every non-terminal task of the job, then `Store.DeletePlan`, and returns 204;
      - the job production is kept.
  - Each successful change calls `publishPlan`. Deletes pass `deleted: true` for a deleted plan.
  - Names are looked up from one `ListPersonas`, `ListCopywritings(ctx,"")` and `ListVisualStyles(ctx,"","")` per request, into maps.

- [ ] **Step 1: Write the failing tests:**
  - `TestCancel` (pipeline):
    - With `MaxParallel = 1`, start two productions so that the second task is `queued`.
    - `Cancel` on it makes it `failed` with note `dihentikan pemilik`.
    - `Cancel` on a `done` task returns nil and leaves it unchanged.
  - `TestPlanItemsRange`:
    - The bad queries give 400: no `to`; `from` `2026-11-5`; `from > to`; a 63-day span.
    - A month range returns the items with names filled in.
    - `personaId` filters the items.
  - `TestPlanItemsDeletedRefs`:
    - Delete the persona and the copywriting through their DELETE routes.
    - `GET /api/plan-items` gives 200 with the same items, `personaMissing: true`, `personaName: ""` and `copywritingMissing: true`.
  - `TestPatchPlanItem`:
    - The title and goal are trimmed and saved.
    - A title of `"   "` gives 400.
    - An unknown `copywritingId` gives 400.
    - Changing `visualStyleId` to another existing style gives 200.
    - After `SetPlanItemStatus(…,"diproduksi","x")`, a PATCH gives 409 `konten ini sudah di-generate`.
    - `PATCH /api/plan-items/nope` gives 404.
  - `TestDeletePlanItem`: 204 for a planned item, then 404, and 409 for a locked item.
  - `TestDeletePlanStopsJob`:
    - A freshly created plan has a running job task. DELETE gives 204.
    - The task is then `failed`, `GET /api/productions/{job}` still gives 200, and `GET /api/plans` is empty.
  - `TestDeletePlanLocked`: 409, and the plan, its items and its running task are untouched.

- [ ] **Step 2: Run** `go test ./internal/pipeline/ ./internal/server/ -run 'Cancel|PlanItems|PatchPlanItem|DeletePlan'`. Expect FAIL.

- [ ] **Step 3: Implement** the routes and `Cancel`.

- [ ] **Step 4: Run** `go vet ./... && go test -race ./...`. Expect PASS.

- [ ] **Step 5: Commit** `feat(server): calendar API and plan deletion`.

### Task 6: Content Planner page

**Files:**
- Modify:
  - `web/src/api.ts`: types and calls, and add `"plan"` to `EVENT_TYPES`;
  - `web/src/App.tsx`:
    - Page `planner`;
    - the NAV item in group Kerja after Galeri, labeled `Content Planner` with `CalendarIcon`;
    - the `VIEWS` entry;
    - `needsYou.planner = useNeedsYou("plan")`;
  - `web/src/components/masterdata/JobStrip.tsx`:
    - `kind` becomes `MasterKind | "plan"`;
    - add the optional props `focusId?: string` and `onFocusDone?: () => void`. A non-empty `focusId` calls `openJob(focusId)`, then `onFocusDone()`;
    - the section's `aria-label` becomes a `label` prop, defaulting to `Job analisis`;
  - `README.md`: a new section "Content Planner" covering the page, what the job reads, editing rules, and the `plan save` command.
- Create:
  - `web/src/calendar.ts` and `web/src/calendar.test.ts`;
  - `web/src/pages/ContentPlanner.tsx`;
  - `web/src/components/planner/NewPlanDialog.tsx`, `ItemSheet.tsx` and `PlansSheet.tsx`.

**Interfaces:**
- Consumes: the Task 3 and Task 5 JSON shapes and routes.
- Produces:
  - In `api.ts`:
    - `interface Plan` and `interface PlanItem`, mirroring `planJSON` and `planItemJSON`;
    - `type PlanStatus = "menyusun" | "siap" | "gagal"`;
    - `interface NewPlan { personaId: string; copywritingId: string; visualStyleId: string; startDate: string; days: number; perDay: number; generateMode: "now" | "before"; generateDaysBefore: number; direction: string; profileId: string }`;
    - `createPlan(p: NewPlan): Promise<{ plan: Plan; job: ProductionInfo }>`;
    - `listPlans(): Promise<Plan[]>`;
    - `listPlanItems(from: string, to: string, personaId?: string): Promise<PlanItem[]>`;
    - `updatePlanItem(id: string, patch: Partial<Pick<PlanItem, "title" | "goal" | "copywritingId" | "visualStyleId">>): Promise<PlanItem>`;
    - `deletePlanItem(id: string): Promise<void>`;
    - `deletePlan(id: string): Promise<void>`.
  - In `calendar.ts`, all pure and working on `YYYY-MM-DD` strings:
    - `monthGrid(year: number, month0: number): string[][]`: full Monday-first weeks covering the month;
    - `addDays(date: string, n: number): string`;
    - `todayISO(now?: Date): string`: local date;
    - `inMonth(date: string, year: number, month0: number): boolean`;
    - `groupByDate(items: PlanItem[]): Map<string, PlanItem[]>`: keeps input order;
    - `splitCards<T>(items: T[], max = 3): { shown: T[]; more: number }`;
    - `personaColor(id: string): string`: a stable pick from a fixed `PERSONA_COLORS` array of 8 Tailwind class strings that suit the dark theme;
    - `ribbonDays(plan: Plan, week: string[]): { from: number; to: number } | null`: the column span of a plan's range within one week, or null.
- Page behavior:
  - It follows the spec's Halaman section and sketch.
  - Header: month and year in Indonesian (`November 2026`), ‹ ›, `Hari ini`, the persona Select (`Semua persona` or each persona), and the buttons `Rencana` and `Rencana baru`.
  - Grid:
    - day names `Sen Sel Rab Kam Jum Sab Min`;
    - out-of-month cells are dimmed (`text-muted-foreground/50`), and today is marked;
    - up to 3 cards per cell, then a `+N lainnya` button that opens a Popover with the full day list;
    - a card shows a one-line truncated title, the persona color, and a status dot: `direncanakan` slate, `diproduksi` amber, `selesai` emerald;
    - items with a missing reference get a red ring.
  - Ribbons per week row:
    - `menyusun` gives `Sedang disusun…` with a `Lihat job` button that sets `JobStrip` `focusId`;
    - `gagal` gives a red ribbon `Penyusunan gagal` with `Lihat job` and `Hapus` (ConfirmDialog);
    - `rebuilding` gives a small `sedang disusun ulang` badge.
  - `<JobStrip kind="plan" label="Job Content Planner" />` sits above the grid.
  - Data loading:
    - `listPlanItems(grid first day, grid last day, persona)` and `listPlans()`;
    - reload, debounced 500 ms, on `plan`, `task` and `production` events, and on month or persona change.
  - `NewPlanDialog`:
    - fields: persona, copywriting and visual Selects, start date (`<Input type="date">` defaulting to today), days (default 7), per day (default 1), generate mode (two radio-like Buttons: `Saat itu juga` / `X hari sebelum tanggalnya` with a number Input defaulting to 1), direction Textarea, and the profile Select from `listProfiles()`;
    - an empty library disables its Select with the hints `Belum ada persona — buat di halaman Persona.`, `Belum ada copywriting — tambahkan di Master Data › Copywriting.` and `Belum ada gaya visual — tambahkan di Master Data › Visual.`;
    - on success, toast `Content Planner mulai menyusun rencana` and close;
    - on error, show the server message in a toast.
  - `ItemSheet`:
    - Input title and Textarea goal, saved with `Simpan`;
    - a read-only persona line, with `(dihapus)` when missing;
    - copywriting and visual Selects that save on change, disabled unless `direncanakan`, showing `(dihapus)` for a missing current value;
    - a status Badge and a `Lihat job` link;
    - `Hapus` with ConfirmDialog, disabled unless `direncanakan`.
  - `PlansSheet`: lists `listPlans()` newest first with persona, range, a status badge, `Lihat job`, and `Hapus` (ConfirmDialog). A 409 shows the server message.

- [ ] **Step 1: Write the failing test** `web/src/calendar.test.ts`:
  - `monthGrid(2026, 10)` (November 2026 starts on a Sunday):
    - 6 weeks;
    - `[0][0] === "2026-10-26"` and `[0][6] === "2026-11-01"`;
    - `[5][0] === "2026-11-30"` and `[5][6] === "2026-12-06"`.
  - `monthGrid(2027, 1)` (February 2027 starts on a Monday): 4 weeks, `[0][0] === "2027-02-01"` and `[3][6] === "2027-02-28"`.
  - `addDays("2026-12-31", 1) === "2027-01-01"` and `addDays("2026-03-01", -1) === "2026-02-28"`.
  - `todayISO(new Date(2026, 10, 24, 23, 59)) === "2026-11-24"`.
  - `splitCards([1,2,3,4,5])` gives `{shown:[1,2,3], more:2}`, and `splitCards([1])` gives `more: 0`.
  - `personaColor("abc") === personaColor("abc")`, and `PERSONA_COLORS.includes(personaColor("xyz"))`.
  - `ribbonDays` for a plan `2026-11-25`–`2026-11-27` and week `2026-11-23`…`29` gives `{from:2,to:4}`. A plan in the next week gives `null`.
  - `groupByDate` keeps the input order within a date.

- [ ] **Step 2: Run** `cd web && npx vitest run src/calendar.test.ts`. Expect FAIL (module missing).

- [ ] **Step 3: Implement** `calendar.ts`, the API additions, the components, the page, the App wiring, the JobStrip props and the README.

- [ ] **Step 4: Run** `cd web && npx vitest run && npx tsc -b && npm run build`, then `git checkout web/dist/.gitkeep`. Expect all to pass.

- [ ] **Step 5: Verify in the browser.**
  - Run a temporary server built from this branch, with `OPENACE_HOME` set to a short path such as `/Users/god/Script/OpenACE/.superpowers/v` (a long socket path fails with `bind: invalid argument`) and a free port (not 7878).
  - Create a persona, a copywriting and a visual style through the API, and a plan through the dialog.
  - Check:
    - the `Sedang disusun…` ribbon appears;
    - after inserting items through the store (or a real job), the cards render on the right dates;
    - `+N lainnya` works;
    - the item Sheet edits and saves;
    - the console has no errors.
  - Stop the temporary server and delete its home afterwards. Never touch the user's server on 7878.

- [ ] **Step 6: Commit** `feat(web): content planner calendar`.
