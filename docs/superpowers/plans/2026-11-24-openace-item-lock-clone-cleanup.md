# Item kalender tidak terkunci + buang produksi Clone & Reproduce — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** An item whose video production failed can be produced again, and a plan is no longer stuck because of it. Old Clone & Reproduce productions are removed so the Cloner role can be deleted.

**Architecture:**
- **Item lock.** The produce route accepts an item that is `diproduksi` when its linked production is `failed` or missing. It first releases the link with a conditional UPDATE, then runs the normal flow. The item JSON carries the linked production's status, so the UI can show "Buat video ulang". Plan delete ignores items whose production failed or is missing.
- **Clone cleanup.** A one-time startup step deletes productions of template `clone-reproduce` (DB rows and their folders under the productions root). After that, `RetireBuiltins` drops `cloner` unless a stored team uses it.

**Tech Stack:** Go 1.27 (store, server, catalog, cmd), React + TypeScript (web).

**Spec:** follow-up to docs/superpowers/specs/2026-11-24-openace-judul-ke-video-design.md (owner decisions on 2026-11-24: "ya kerjakan terkait item kalender yang bisa terkunci"; "Produksi Clone & Reproduce lama dibuang saja agar cloner bisa dihapus").

## Global Constraints

- UI copy and server error messages are in Indonesian.
- No new Go or npm dependencies.
- `go vet ./...` and `go test -race ./...` pass before each Go commit. For web changes, also run `cd web && npx vitest run && npx tsc -b && npm run build`, then `git checkout web/dist/.gitkeep`.
- Commit messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. Stage files by name. Never stage `.DS_Store`, `.claude/`, `.superpowers/`, `web/tsconfig.tsbuildinfo`.
- Deleting folders: only paths that resolve inside `<home>/productions/` and are not symlinks. Anything else is skipped and logged.

## Review Focus

1. An item linked to an `active` or `done` production stays locked: 409 `item ini sudah diproduksi`.
2. Two concurrent re-produce presses on one failed item produce at most one new linked production.
3. Retrying the old failed production after the item was re-produced does not touch the item.
4. The clone cleanup runs only for template `clone-reproduce`. It touches no other production, and a second run does nothing.
5. `cloner` stays when a custom (non-built-in) team still uses it.

---

### Task 1: Re-produce an item whose production failed

**Files:**
- Modify:
  - `internal/store/plans.go`;
  - `internal/server/plans_api.go`;
  - the plan-item JSON builder;
  - `web/src/api.ts`;
  - `web/src/components/planner/ItemSheet.tsx`.
- Test: `internal/store/plans_test.go`, `internal/server/titlevideo_test.go` (or `plans_api_test.go`).

**Interfaces:**
- `func (s *Store) ReleasePlanItem(ctx context.Context, itemID, productionID string) error`:
  - sets status `direncanakan` and `production_id = ''`;
  - only when the item is `diproduksi` and linked to `productionID`;
  - returns `ErrConflict` otherwise and `ErrNotFound` for an unknown item.
- Plan-item JSON gains `productionStatus`, one of:
  - `""` when there is no link;
  - the linked production's status (`active`, `done`, `failed`, …);
  - `"missing"` when the linked production row is gone.
  The status is loaded with one query per request, not one per item.
- `POST /api/plan-items/{id}/produce`:
  - `direncanakan`: unchanged;
  - `diproduksi` with linked production `failed` or missing: `ReleasePlanItem`, then the normal flow. A conflict gives 409 `item ini sudah diproduksi`;
  - any other status: 409 `item ini sudah diproduksi`.
- Plan delete: items that are `diproduksi` with a failed or missing production no longer block deletion. Other lock rules are unchanged.
- Web `ItemSheet`:
  - when `status === "diproduksi"` and `productionStatus` is `failed` or `missing`, show a button `Buat video ulang` that opens the same `ProduceDialog`;
  - show a muted line `Produksi sebelumnya gagal.`;
  - keep `Lihat produksi` while the production exists.
- [ ] **Step 1: Failing tests.**
  - Store:
    - release succeeds for a linked `diproduksi` item;
    - release gives a conflict for a wrong production ID or a `selesai` item;
    - release gives not-found for an unknown item.
  - Server:
    - with a failed production, re-produce gives 201, a new production, and the item linked to the new ID;
    - with an active production, 409;
    - with a done production, 409;
    - with the linked production row deleted, re-produce works;
    - a plan with only a failed-production item can be deleted;
    - `productionStatus` appears in the plan JSON.
- [ ] **Step 2: Implement.**
- [ ] **Step 3: Verify** per Global Constraints.
- [ ] **Step 4: Commit** `feat: produce a plan item again after its production failed`.

### Task 2: Remove old Clone & Reproduce productions and the Cloner role

**Files:**
- Modify:
  - `internal/store` (a new delete method);
  - `internal/catalog/library.go` (`RetireBuiltins`);
  - `cmd/openace/main.go` (call order and folder removal);
  - tests in the same packages.
- Remove or adapt tests that keep `cloner` because of old tasks (`TestRetireKeepsClonerWithTasks`, `TestRetryClonerTaskAfterRetire`).

**Interfaces:**
- `func (s *Store) DeleteProductionsByTemplate(ctx context.Context, templateID string) ([]string, error)`:
  - in one transaction, deletes every production with that `template_id`, plus all rows that reference them (tasks, task events and sessions of those tasks, artifacts, image_log, chat_messages, production_assets, youtube_uploads; check every table that has a `production_id` or `task_id` column);
  - returns the deleted productions' `dir` values.
- Startup (main.go), before `RetireBuiltins`:
  - call it for `clone-reproduce`;
  - remove each returned dir only when it resolves inside `<home>/productions/` and is not a symlink;
  - log what was removed.
- `RetireBuiltins` deletes `cloner` unless a stored team uses it (`RoleInUse`). The `RoleHasTasks` keep-rule goes; remove `RoleHasTasks` if nothing else uses it.
- README: remove the line saying Cloner is kept while old tasks use it.
- [ ] **Step 1: Failing tests.**
  - The store delete removes only clone-reproduce productions and their dependent rows. Another production and its rows survive, and a second call returns nothing.
  - `RetireBuiltins` deletes `cloner` once no team uses it, and keeps it while a custom team uses it.
- [ ] **Step 2: Implement.**
- [ ] **Step 3: Verify** per Global Constraints.
- [ ] **Step 4: Commit** `feat: remove old Clone & Reproduce productions and the Cloner role`.
