# Generate otomatis terjadwal Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every planned calendar item becomes a Judul ke Video production by itself when its generate time comes. The owner keeps the final approval.

**Architecture:**
- A server goroutine ticks every minute. On each tick it derives which items are due from the plan and item rows; no schedule is stored.
- It checks known blockers per scope: global, plan, item.
- It respects a concurrency limit, then starts items through the same path as the manual **Buat video**.
- The API exposes each item's schedule state. The planner UI shows it and adds the per-plan switch, the profiles, and the limit.

**Tech Stack:** Go 1.27 (net/http, SQLite through internal/store), React + TypeScript + shadcn/ui, vitest.

**Spec:** `docs/superpowers/specs/2026-11-25-openace-jadwal-otomatis-design.md`

## Global Constraints

- No new Go or npm dependencies. UI text and server error messages are in Indonesian.
- Times use the server's local clock. `planToday()` (internal/server/plans_api.go:28) is "today" and tests replace it.
- Mode `now`: an item is due as soon as it exists. Mode `before`: the due date is the item date minus `generate_days_before`, and the item is due when `planToday() >= dueDate`. A due date already in the past is due at once.
- Existing plans get `auto_enabled = 0` from the migration. New plans default to `autoEnabled = true`.
- Setting `schedule.parallel` is an integer 1–5, default 1. A missing or invalid stored value counts as 1.
- **Running count:** productions linked to a plan item (`plan_items.status = 'diproduksi'`) that have a task `queued` or `running`. Productions that are only waiting on the owner, or failed, do not count. Productions not linked to an item do not count.
- **Queue order:** item `date`, then plan `created_at`, then `slot`.
- The scheduler only picks items with status `direncanakan`. An item whose production failed or was deleted stays `diproduksi` and is never re-produced by the scheduler.
- **Global blocker texts:** the existing team-missing text `team judul-ke-video tidak ada; jalankan ulang OpenACE untuk memulihkannya`, and `errTitleVideoKey`. The banner reads `Jadwal otomatis tertahan: <alasan>`. When a tick fails with an internal error it reads `Jadwal otomatis galat: <pesan>`.
- Plan and item blocker texts are the existing `startTitleVideo` messages (`errNoPersona`, `errTitleVideoVoice`, `errTitleVideoGemKey`, a `tts.InputError` message, `peran <role> belum punya profil`, `profil untuk peran <role> tidak ditemukan`, `errNoCopywriting`, `errNoVisualStyle`).
- `scheduleState` values: `off`, `scheduled`, `waiting`, `error`, or `""` for items that are not `direncanakan`.
- Restore `web/dist/.gitkeep` after any web build (`git checkout web/dist/.gitkeep`). Never stage `.DS_Store`, `.claude/`, `.superpowers/`, `web/tsconfig.tsbuildinfo`, or `.gitignore`.
- Commits end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus

1. A 30-item `now` plan with an empty ElevenLabs key must start nothing and must leave no `schedule_error` on any item. When the key is added, the next tick starts the first item.
2. An owner who presses **Buat video** on an item in the same moment the scheduler picks it must get exactly one production.
3. A production waiting on the owner (final approval) must not hold the queue at limit 1.
4. A plan created before this feature must never start by itself, even with mode `now` and all items due.
5. A plan whose stored profile was deleted shows the plan blocker on every item. Re-choosing the profile through PATCH lets it run.

---

## File map

| File | Task | Responsibility |
|---|---|---|
| `internal/store/store.go`, `internal/store/plans.go`, `internal/store/plans_test.go` | 1 | migration and schedule columns, queries |
| `internal/server/titlevideo.go`, `internal/server/schedule_blocks.go` (new), `internal/server/schedule_blocks_test.go` (new) | 2 | blocker checks shared with `startTitleVideo` |
| `internal/server/schedule.go` (new), `internal/server/schedule_test.go` (new), `internal/server/pipeline.go`, `internal/server/plans_api.go` | 3 | due/state helpers, tick, loop, shared item start |
| `internal/server/plans_api.go`, `internal/server/schedule_api_test.go` (new) | 4 | API fields and endpoints |
| `web/src/api.ts`, `web/src/schedule.ts` (new) + test, `web/src/components/planner/*`, `web/src/pages/ContentPlanner.tsx`, `README.md` | 5 | UI and docs |

---

### Task 1: Store — schedule columns and queries

**Files:**
- Modify: `internal/store/store.go` (append migration 14), `internal/store/plans.go`
- Test: `internal/store/plans_test.go`

**Interfaces:**
- Produces:
  - `ContentPlan.AutoEnabled bool` and `ContentPlan.Roles map[string]string`. Never nil after a read: a stored empty value reads as an empty map.
  - `PlanItem.ScheduleError string`.
  - `CreatePlan` stores `AutoEnabled` and `Roles`.
  - `(*Store) UpdatePlanSchedule(ctx, id string, autoEnabled bool, roles map[string]string) (ContentPlan, error)` returns ErrNotFound for an unknown id.
  - `(*Store) SetItemScheduleError(ctx, itemID, msg string) error` writes only when status is `direncanakan`. Otherwise it returns ErrConflict (ErrNotFound for an unknown id). An empty msg clears the error.
  - `(*Store) ScheduledItems(ctx) ([]PlanItem, error)` returns items with status `direncanakan`, an empty `schedule_error`, and a plan with `auto_enabled = 1`, in queue order.
  - `(*Store) ActiveLinkedProductions(ctx) (int, error)` counts distinct productions per the Global Constraints.

- [ ] **Step 1: Failing tests** in `plans_test.go`:
  - `TestPlanScheduleColumns`: a plan created with `AutoEnabled: true, Roles: {"researcher":"p1"}` reads back equal. A plan created with zero values reads `AutoEnabled == false` and `Roles` as a non-nil empty map. `UpdatePlanSchedule` changes both, and an unknown id gives ErrNotFound.
  - `TestMigrationDisablesOldPlans`: open a database at migration 13 with a plan row, reopen it with the current migrations, and check that the plan has `AutoEnabled == false` and empty `Roles`. Follow the pattern in `upgrade_test.go`.
  - `TestSetItemScheduleError`: on a `direncanakan` item, set then clear. On a `diproduksi` item it gives ErrConflict.
  - `TestScheduledItemsOrder`: two plans. Plan A was created first and plan B second, both with items on 2026-12-02. Plan B also has an item on 2026-12-01. The expected order is B(12-01), A(12-02, slot 1), A(12-02, slot 2), B(12-02). Excluded: items of an `auto_enabled = 0` plan, a `diproduksi` item, and an item with `schedule_error`.
  - `TestActiveLinkedProductions`: production P1 is linked and has a `running` task, so it counts. P2 is linked and has only `needs_you` and `backlog` tasks, so it does not. P3 has a `queued` task but no item link, so it does not. Expected: 1.
- [ ] **Step 2: Run** `go test ./internal/store/`. Expect FAIL.
- [ ] **Step 3: Implement.** Migration 14:
  - `ALTER TABLE content_plans ADD COLUMN auto_enabled INTEGER NOT NULL DEFAULT 0`;
  - `ALTER TABLE content_plans ADD COLUMN roles TEXT NOT NULL DEFAULT '{}'`;
  - `ALTER TABLE plan_items ADD COLUMN schedule_error TEXT NOT NULL DEFAULT ''`.

  Then extend `planCols`, `itemCols` and the scans. Roles is stored as JSON.
- [ ] **Step 4: Run** `go test -race ./internal/store/`. Expect PASS. Then run `go test ./...`, because the server reads these structs.
- [ ] **Step 5: Commit** `feat: store the schedule switch, profiles and errors of plans`.

---

### Task 2: Blocker checks shared with `startTitleVideo`

**Files:**
- Modify: `internal/server/titlevideo.go`
- Create: `internal/server/schedule_blocks.go`, `internal/server/schedule_blocks_test.go`

**Interfaces:**
- Consumes: Task 1 types.
- Produces (an error means internal failure; an empty msg means no blocker):
  - `(*Server) resolveTitleVideoVoice(ctx, persona store.Persona) (voice string, msg string, err error)`. This is the voice block of `startTitleVideo` moved out unchanged: persona voice, else `tts.voice`; `ParseVoiceRef`; the Gemini key when the provider is Gemini.
  - `(*Server) resolveTitleVideoRoles(ctx, tpl catalog.Team, roles map[string]string) (map[string]string, string, error)`. This is the roles loop moved out unchanged: request, then team, then role default, then the profile existence check.
  - `(*Server) scheduleGlobalBlock(ctx) (string, error)`: the team-missing text, then `errTitleVideoKey`.
  - `(*Server) schedulePlanBlock(ctx, p store.ContentPlan) (string, error)`: `errNoPersona`, then the voice message, then the roles message from `p.Roles`. It assumes the team exists (it returns "" if not, since that is the global blocker).
  - `(*Server) scheduleItemBlock(ctx, it store.PlanItem) (string, error)`: `errNoCopywriting`, then `errNoVisualStyle`.

- [ ] **Step 1: Failing tests** in `schedule_blocks_test.go`, using the `tvEnv`/`tvSeed` helpers from `titlevideo_test.go`:
  - `TestScheduleGlobalBlock`: no ElevenLabs key gives `errTitleVideoKey`. With the key, "". With the key but the team deleted, the team text.
  - `TestSchedulePlanBlock`:
    - a deleted persona gives `errNoPersona`;
    - a persona without voice and an empty `tts.voice` give `errTitleVideoVoice`;
    - a `gemini:Kore` voice without a Gemini key gives `errTitleVideoGemKey`;
    - roles `{"researcher":"nope"}` give `profil untuk peran researcher tidak ditemukan`;
    - empty roles fall back to team and default profiles, giving "" when those exist.
  - `TestScheduleItemBlock`: a deleted copywriting gives `errNoCopywriting`, a deleted visual style gives `errNoVisualStyle`, otherwise "".
- [ ] **Step 2: Run** `go test ./internal/server/ -run ScheduleGlobal\|SchedulePlan\|ScheduleItem`. Expect FAIL.
- [ ] **Step 3: Implement.** `startTitleVideo` calls the two resolve helpers at the same points, so its checks keep their order, messages and codes. All `TestTitleVideo*` tests must pass unchanged.
- [ ] **Step 4: Run** `go test -race ./internal/server/`. Expect PASS.
- [ ] **Step 5: Commit** `refactor: share the title-video checks with the schedule blockers`.

---

### Task 3: Scheduler — due, state, tick and loop

**Files:**
- Create: `internal/server/schedule.go`, `internal/server/schedule_test.go`
- Modify: `internal/server/plans_api.go` (move the start logic out of `producePlanItem`), `internal/server/pipeline.go` (start the loop)

**Interfaces:**
- Consumes: Tasks 1–2.
- Produces:
  - `func scheduleDue(p store.ContentPlan, it store.PlanItem, today string) (due bool, dueDate string)`. Mode `now` returns `(true, "")`. Mode `before` returns `dueDate = addDays(it.Date, -p.GenerateDaysBefore)` and `due = today >= dueDate`.
  - `func itemScheduleState(p store.ContentPlan, it store.PlanItem, today, planBlock, itemBlock string) (state, errMsg, dueDate string)`. The precedence:
    1. status not `direncanakan` gives `""`;
    2. `!p.AutoEnabled` gives `off`;
    3. itemBlock, then planBlock, then `it.ScheduleError` give `error` with that message;
    4. otherwise `waiting` if due, else `scheduled`.

    `dueDate` comes from `scheduleDue`, whatever the state.
  - `(*Server) startPlanItem(ctx, it store.PlanItem, plan store.ContentPlan, roles map[string]string) (store.Production, []store.Task, int, string)` is the body of `producePlanItem` from the status pre-check through `startTitleVideo`, including the reproduce/race logic. It returns `409 errPlanItemProduced` on a lost race. `producePlanItem` keeps its request parsing and response and calls it.
  - `func scheduleParallel(v string) int` parses the setting (1–5, else 1).
  - `(*Server) scheduleTick(ctx) error`.
  - `(*Server) scheduleBanner() string`, safe for concurrent use.
  - `var scheduleEvery = time.Minute`.
  - `Server.testBeforeScheduleStart func(store.PlanItem)`: a test hook, nil in production, called just before `startPlanItem` for each item the tick starts.
- `scheduleTick`, in order:
  1. Run `scheduleGlobalBlock`. If there is a blocker, set the banner to `Jadwal otomatis tertahan: <msg>` and return nil.
  2. Compute free slots from `schedule.parallel` minus `ActiveLinkedProductions`. If none, clear the banner and return.
  3. Go through `ScheduledItems`, caching the plan block per plan. Skip items that are not due or that have a blocker.
  4. Start each remaining item with `startPlanItem(ctx, it, plan, plan.Roles)`:
     - code 0: one slot fewer, then `publishPlan` and `flushProductions`;
     - 409: skip;
     - 400: `SetItemScheduleError`, then `publishPlan`;
     - 503: stop the tick and return nil without touching the banner;
     - any other code: return an error carrying the message.
  5. On success, clear the banner.
- The loop runs in its own goroutine, started by `StartPipeline` next to the pipeline loop. It ticks once at start, then every `scheduleEvery`. A tick error is logged and sets the banner to `Jadwal otomatis galat: <err>`. The goroutine ends with the same ctx and stop as the pipeline loop.

- [ ] **Step 1: Failing tests** in `schedule_test.go`. For `scheduleDue` and `itemScheduleState`, use table tests with today fixed (`planToday` replaced):
  - `now` gives `waiting` and an empty dueDate;
  - `before` 3 days with item 2026-12-10 gives dueDate `2026-12-07`: `scheduled` on 12-06, `waiting` on 12-07, and `waiting` on 12-20 (overdue);
  - `off` beats every blocker;
  - item blocker beats plan blocker, which beats `ScheduleError`;
  - a `diproduksi` item gives `""`.

  Tick tests, using the `tvEnv` rig with an ElevenLabs key, a voice, and a fake starter:
  - `TestScheduleTickStartsInOrder`: limit 2 with three due items. One tick starts the first two in queue order; each is linked and `diproduksi`. The next tick starts nothing while both still have running tasks.
  - `TestScheduleTickWaitingOwnerFreesSlot`: limit 1, item 1 started. Its production has tasks only in `needs_you`/`backlog`, so the next tick starts item 2.
  - `TestScheduleTickGlobalBlock`: remove the ElevenLabs key and keep three due items. The tick starts nothing, sets no `schedule_error`, and the banner reads `Jadwal otomatis tertahan: kunci ElevenLabs belum diisi; isi di halaman Agent`. After adding the key, the next tick starts one item and clears the banner.
  - `TestScheduleTickPlanAndItemBlocks`: a plan with a deleted profile in `roles` starts none of its items, and the other plan's item starts. An item with a deleted copywriting is skipped and the next item starts. Neither gets `schedule_error`. After `UpdatePlanSchedule` stores a valid profile for that plan, the next tick starts its first item.
  - `TestScheduleTickStoresOtherRejection`: the hook `s.testBeforeScheduleStart` deletes item 1's visual style, so `startTitleVideo` returns 400 `errNoVisualStyle` after the block check passed. Item 1 gets that `schedule_error`, and the same tick starts item 2.
  - `TestScheduleTickSkipsOffAndOldPlans`: an `auto_enabled = 0` plan with due `now` items starts nothing.
  - `TestScheduleTickRaceWithManual`: the hook `s.testBeforeScheduleStart` links the item through `producePlanItem`. The tick skips it, and exactly one production exists for the item.
  - `TestScheduleTickNeverRestartsDeletedProduction`: delete an item's scheduled production. The item stays `diproduksi` and the next tick does not start it.
  - `TestScheduleTickBeforeMode`: `before` 2 days with an item due tomorrow is not started. After advancing `planToday` by one day, it is started.
- [ ] **Step 2: Run** `go test ./internal/server/ -run Schedule`. Expect FAIL.
- [ ] **Step 3: Implement** as specified. Use one mutex-guarded string for the banner.
- [ ] **Step 4: Run** `go test -race ./internal/server/`. Expect PASS, including every `producePlanItem` test.
- [ ] **Step 5: Commit** `feat: start planned items by schedule`.

---

### Task 4: API — plan schedule fields and endpoints

**Files:**
- Modify: `internal/server/plans_api.go`
- Create: `internal/server/schedule_api_test.go`

**Interfaces:**
- Consumes: Tasks 1–3.
- Produces:
  - `POST /api/plans` accepts `autoEnabled` (`*bool`, default true) and `roles` (`map[string]string`). Roles validation is shared with PATCH:
    - a key that is not a role of the `judul-ke-video` team gives 400 `peran <role> tidak ada di team judul-ke-video`;
    - an empty value is dropped;
    - an unknown profile gives 400 `profil untuk peran <role> tidak ditemukan`.
  - `PATCH /api/plans/{id}` with `{autoEnabled?: bool, roles?: map}`: 404 for an unknown plan. Returns the plan JSON and publishes `plan`.
  - `POST /api/plan-items/{id}/retry-schedule` clears `schedule_error`: 409 `konten ini sudah di-generate` when the item is not `direncanakan`, 404 when unknown. Returns the item JSON and publishes `plan`.
  - Plan JSON gains `autoEnabled`, `roles`, `scheduleBlock` (from `schedulePlanBlock`, "" when off).
  - Item JSON gains `scheduleState`, `scheduleError`, `dueDate`, from `itemScheduleState` with blocks computed once per request per plan. It also gains `scheduleErrorStored` (bool): true only when the `error` state comes from the stored `schedule_error`, not from a live blocker. The web shows **Coba lagi** only then.
  - `GET /api/settings/schedule` returns `{parallel, block}` (block from `scheduleBanner`). `PUT` with `{parallel}`: values outside 1–5 give 400 `produksi terjadwal bersamaan harus 1 sampai 5`; it stores `schedule.parallel`.
  - `producePlanItem` merges profiles as plan `roles` first, then request roles override non-empty values, then `startTitleVideo` falls back to team and defaults.

- [ ] **Step 1: Failing tests** in `schedule_api_test.go`:
  - `TestCreatePlanScheduleFields`: the default gives `autoEnabled: true` and `roles: {}`. Explicit false with roles round-trips. A bad role key gives 400, and so does an unknown profile.
  - `TestPatchPlanSchedule`: toggles and replaces roles, validates the same way, and an unknown id gives 404.
  - `TestRetrySchedule`: clears the error and returns the item with `scheduleState` no longer `error`. A `diproduksi` item gives 409.
  - `TestPlanItemScheduleJSON`: items show `off`, `scheduled` with `dueDate`, `waiting`, and `error` with the copywriting-deleted message and `scheduleErrorStored: false`. An item with a stored `schedule_error` shows `error` with `scheduleErrorStored: true`. The plan shows `scheduleBlock` for a deleted profile.
  - `TestScheduleSettings`: GET defaults to `{parallel:1, block:""}`. PUT 3 then GET gives 3. PUT 0 or 6 gives 400.
  - `TestProduceUsesPlanRoles`: a plan has roles `{"animator": <profile B>}`, and Buat video is called with no roles. The production's animator task uses profile B.
- [ ] **Step 2: Run** `go test ./internal/server/ -run 'PlanSchedule|RetrySchedule|ScheduleJSON|ScheduleSettings|ProduceUsesPlanRoles'`. Expect FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test -race ./... && go vet ./...`. Expect PASS.
- [ ] **Step 5: Commit** `feat: plan schedule switch, profiles and status through the API`.

---

### Task 5: Web and README

**Files:**
- Modify: `web/src/api.ts`, `web/src/components/planner/NewPlanDialog.tsx`, `PlansSheet.tsx`, `ItemSheet.tsx`, `ProduceDialog.tsx`, `web/src/pages/ContentPlanner.tsx`, `README.md` (Content Planner section)
- Create: `web/src/schedule.ts`, `web/src/schedule.test.ts`

**Interfaces:**
- Consumes: Task 4 JSON.
- Produces:
  - **api.ts:**
    - `Plan` gains `autoEnabled: boolean; roles: Record<string,string>; scheduleBlock: string`;
    - `PlanItem` gains `scheduleState: "" | "off" | "scheduled" | "waiting" | "error"; scheduleError: string; dueDate: string`;
    - `NewPlan` gains `autoEnabled: boolean; roles: Record<string,string>`;
    - `updatePlanSchedule(id, patch: {autoEnabled?: boolean; roles?: Record<string,string>})`, `retrySchedule(itemId)`, `getScheduleSettings(): {parallel:number; block:string}` and `saveScheduleSettings(parallel:number)`.
  - **schedule.ts:** `scheduleLine(item: PlanItem): { tone: "muted" | "warn" | "error"; text: string } | null`. The texts are exact:
    - `scheduled` gives `Dijadwalkan <tanggal>`, with the date formatted as `12 Des 2026` (Indonesian month short names Jan Feb Mar Apr Mei Jun Jul Agu Sep Okt Nov Des);
    - `waiting` gives `Menunggu giliran`;
    - `off` gives `Jadwal otomatis mati`;
    - `error` gives `Gagal dijadwalkan: <scheduleError>`;
    - `""` gives null.

- [ ] **Step 1: Failing test** `schedule.test.ts` covering the five `scheduleLine` cases above. Include `dueDate "2026-12-07"` giving `Dijadwalkan 7 Des 2026`.
- [ ] **Step 2: Run** `cd web && npx vitest run src/schedule`. Expect FAIL.
- [ ] **Step 3: Implement.**
  - **NewPlanDialog:** a `Jadwal otomatis` checkbox (default on), and one profile Select per role of the `judul-ke-video` team, prefilled with `rolePrefill` the way ProduceDialog does. Send `autoEnabled` and `roles`.
  - **Calendar card** (in ContentPlanner or its card component): a small Radix icon per `scheduleState`. Use `ClockIcon` for scheduled, `TimerIcon` for waiting, and `ExclamationTriangleIcon` in the destructive color for error. Add a `title` attribute with `scheduleLine(...).text`.
  - **ItemSheet:** the `scheduleLine` text under the status. For `error`, show an Alert. It carries a **Coba lagi** button calling `retrySchedule` only when `scheduleErrorStored` is true. A live blocker is fixed at its cause, and the schedule resumes by itself.
  - **ProduceDialog:** prefill from `plan.roles` first, then `rolePrefill`.
  - **PlansSheet:**
    - a Switch per plan;
    - turning it on with empty `roles` opens a small dialog with the same role Selects before calling `updatePlanSchedule({autoEnabled:true, roles})`;
    - a red line with `scheduleBlock` when set;
    - at the top, `Produksi terjadwal bersamaan` as a number Input 1–5, saved on change.
  - **ContentPlanner page:** a destructive Alert above the calendar showing `block` from `getScheduleSettings()` when non-empty, with a link to the Agent page when it mentions `halaman Agent`. Refresh it on each `plan` event and every 60 s.
  - **README:** add three short paragraphs to the Content Planner section:
    - generate time and the queue;
    - the switch and profiles, and that old plans are off;
    - blockers versus Coba lagi, and that the final approval stays.
- [ ] **Step 4: Run** `cd web && npx vitest run && npx tsc --noEmit -p . && npm run build`, then `git checkout web/dist/.gitkeep`. Expect all to pass.
- [ ] **Step 5: Commit** `feat: show and control the content schedule in the planner`.
