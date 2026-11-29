# OpenACE Navigation Overhaul Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Remove OpenCode, Sessions and Productions; add hash routing, a Dashboard, a Quota page, Social accounts linked to Brands, and asset deletion; and split the Agents page into category menus.

**Architecture:** Six stacked PRs, each on its own branch cut from the previous one: `semutjahat/drop-opencode-sessions` → `semutjahat/nav-routing` → `semutjahat/dashboard` → `semutjahat/quota` → `semutjahat/social-accounts` → `semutjahat/delete-assets`. The web app gains a small hash router (`web/src/router.ts`) that replaces the window events in `nav.ts`. Backend changes stay in the existing packages: `internal/agbridge` and `internal/server/bridge.go` for quota, `internal/store` plus `internal/server/youtube_api.go` for social accounts, and `internal/store/assets.go` plus `internal/server/assets_api.go` for asset deletion.

**Tech Stack:** Go 1.x with `net/http` ServeMux and SQLite through `internal/store`; React, Vite, TypeScript and shadcn/ui; Vitest.

**Spec:** `docs/superpowers/specs/2026-11-28-openace-nav-overhaul-design.md`. Read it before starting. It holds the sidebar sketch, the Dashboard and Quota sketches, the social data model, and the builder-check rulings.

## Global Constraints

- UI copy is English. Replies to the owner are Indonesian.
- No new npm or Go dependencies. No routing library.
- Each new migration is appended at the end of `migrations` in `internal/store/store.go`.
- Secrets (refresh tokens) are sealed with `putSealed`/`openSealed`. They never appear in a response, an event or a log line.
- Changing a built-in `internal/skills/builtin/*/SKILL.md` requires adding the SHA-256 of the replaced text to `oldBuiltinSkills` in `internal/skills/upgrade.go`, and putting a copy of the replaced text in `internal/skills/testdata/`.
- Commits use English conventional commits and end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Never stage `.DS_Store`, `.claude/` or `web/tsconfig.tsbuildinfo`. After `npm run build`, run `git checkout web/dist/.gitkeep`.
- Do not touch branch `feat/linux-vps`. Commit, push and merge only when the owner asks.
- Each PR is done when all of these pass: `go vet ./...`, `go test ./...`, `cd web && npx tsc -b && npx vitest run`, plus a browser check at widths 375, 768 and 1280 through the `.claude/launch.json` preview (`openace` after `make` or `go build`, or `web-dev`), with no horizontal scroll at 375.
- Quota rows never show "Credits". They show the percent left and "Resets in …" only.
- Sidebar groups, in order: Overview (Dashboard) · Work (Gallery, Content Planner) · Brand (Personas) · Master Data (Copywriting, Visual) · Crew (Roles, Teams, Skills, Assets) · AI (Agents, Quota, Service keys) · Media (Image engines, Voice, Video tools) · Publish (Social accounts, Google Drive).
- Hashes: `#/dashboard #/gallery #/planner #/personas #/copywriting #/visual #/roles #/teams #/skills #/assets #/agents #/quota #/keys #/image-engines #/voice #/video-tools #/social #/drive #/board/<id>`.

## Review Focus

1. **Old or garbage hashes** (`#/sessions`, `#/productions`, `#/board/`, `#xyz`) land on the default page without crashing. Pinned in Task 3.
2. **Back from a Board opened by a direct link** (no in-app history) goes to the Dashboard, not out of the app. Pinned in Task 3.
3. **A saved profile with `agentId: "opencode"`** after removal: `GET /api/profiles` still lists it, the Agents page renders it as an unknown agent, and starting a task with it fails with the existing unknown-agent error, not a panic. Pinned in Task 1.
4. **Legacy YouTube migration runs twice, or the token exists while the channel settings are empty:** it stays idempotent with no duplicate account, and the account name falls back to "YouTube channel". Pinned in Task 13.
5. **All bridge accounts disabled:** `pick` returns `allOutError`, `Models()` is empty, and the Dashboard shows "0 ready" plus a disabled count instead of an error. Pinned in Tasks 9 and 7.

---

## PR 1 — Remove OpenCode and Sessions (branch `semutjahat/drop-opencode-sessions` from `main`)

### Task 1: Remove the OpenCode preset

**Files:**
- Modify: `internal/agent/presets.go` (delete the `opencode` preset, around lines 76–86)
- Modify: `internal/agent/launch_test.go:19,40,56`, `internal/agent/hooks_test.go:286-292`
- Modify: `web/src/setup.test.ts:57` (use `npm i -g @openai/codex` as the needs-node example)
- Modify: `README.md:3,193`, `internal/session/term_windows.go:268` (comment example becomes `codex.cmd`)
- Test: `internal/agent/launch_test.go`, `internal/server/server_test.go` (or the existing profiles test file)

**Interfaces:** Produces nothing new. `agent.Find("opencode")` returns `false`.

- [ ] **Step 1: Write failing tests.**
  - In `launch_test.go`, expect the preset ids to equal `[]string{"claude", "codex", "antigravity", "gemini-bridge"}`. Remove the opencode row and the opencode loop entry, and add `if _, ok := Find("opencode"); ok { t.Fatal("opencode preset still present") }`.
  - Delete `TestNoHooksForOpencode`.
  - Server test `TestProfileWithRemovedAgentStillListed`: insert a profile `{ID:"p-oc", Name:"Old", AgentID:"opencode"}` straight through the store, `GET /api/profiles`, and expect 200 with an entry whose `agentId == "opencode"`.
- [ ] **Step 2: Run** `go test ./internal/agent/ ./internal/server/ -run 'Preset|Launch|Profile'`. Expect a FAIL on the preset list.
- [ ] **Step 3: Implement.** Delete the preset, fix the comment, change the README intro to "(Claude Code, Codex, Antigravity CLI)", and drop the "OpenCode preset exists but is untested" line. Update `setup.test.ts`.
- [ ] **Step 4: Run** `go test ./internal/agent/ ./internal/server/ && cd web && npx vitest run src/setup.test.ts`, then `grep -rni opencode README.md internal web/src`. Expect PASS, and grep finds nothing.
- [ ] **Step 5: Commit** `refactor: remove the OpenCode agent preset`.

### Task 2: Remove the Sessions page

**Files:**
- Delete: `web/src/pages/Sessions.tsx`
- Modify: `web/src/App.tsx` (`Page` union, `NAV` System group, `VIEWS`, the `DesktopIcon` import), `web/src/pages/Agents.tsx:110` (the description becomes "CLI agents that profiles can use.")

**Interfaces:** `/api/sessions*` and `web/src/api.ts` session functions stay. Setup and Board terminals use them.

- [ ] **Step 1: Implement** the removals.
- [ ] **Step 2: Run** `cd web && npx tsc -b && npx vitest run`, then `go test ./...`. Expect PASS.
- [ ] **Step 3: Browser check** at 375, 768 and 1280: Sessions is gone from the sidebar, the rail and the drawer.
- [ ] **Step 4: Commit** `refactor(web): remove the Sessions page`.

---

## PR 2 — Hash routing, new sidebar, split Agents (branch `semutjahat/nav-routing` from PR 1)

### Task 3: Hash router

**Files:**
- Create: `web/src/router.ts`, `web/src/router.test.ts`
- Modify: `web/src/nav.ts` (remove `openProduction`, `takePendingProduction`, `OPEN_PRODUCTION_EVENT`, `OPEN_AGENTS_EVENT` and `openAgents`; `openNewProduction` navigates to `DEFAULT_PAGE` and keeps its pending flag), `web/src/nav.test.ts`
- Modify: `web/src/components/planner/ItemSheet.tsx:166` (`navigate({ page: "board", id })`)

**Interfaces — Produces:**
```ts
export const PAGES = ["productions", "gallery", "planner", "personas", "copywriting", "visual", "roles", "teams",
  "skills", "assets", "agents", "quota", "keys", "image-engines", "voice", "video-tools", "social", "drive"] as const
export type Page = (typeof PAGES)[number]
export type Route = { page: Page } | { page: "board"; id: string }
export const DEFAULT_PAGE: Page            // "productions" in PR 2; Task 8 makes it "dashboard"
export function parseHash(hash: string): Route
export function routeHash(r: Route): string // "#/quota", "#/board/<encodeURIComponent(id)>"
export function navigate(r: Route): void    // sets location.hash; bumps an in-app depth counter
export function goBack(fallback?: Route): void // history.back() when depth > 0, else navigate(fallback ?? { page: DEFAULT_PAGE })
export function useRoute(): Route           // re-renders on hashchange
```

- [ ] **Step 1: Write failing tests** in `router.test.ts`:
  - `parseHash("")`, `parseHash("#")`, `parseHash("#/")` → `{ page: DEFAULT_PAGE }`.
  - `parseHash("#/quota")` → `{ page: "quota" }`.
  - `parseHash("#/board/abc%2F1")` → `{ page: "board", id: "abc/1" }`.
  - `parseHash("#/board/")`, `"#/sessions"` and `"#xyz"` → `{ page: DEFAULT_PAGE }`.
  - Round trip: `parseHash(routeHash(r))` equals `r` for every page and for a board id.
  - `goBack()` with depth 0 sets `location.hash` to `routeHash({ page: DEFAULT_PAGE })`. After `navigate({ page: "voice" })`, `goBack()` calls `history.back` (spy).
- [ ] **Step 2: Run** `cd web && npx vitest run src/router.test.ts`. Expect FAIL (module missing).
- [ ] **Step 3: Implement** `router.ts`. Use `useSyncExternalStore` over `hashchange` for `useRoute`.
- [ ] **Step 4: Run** the same command. Expect PASS. Then update `nav.test.ts` for the removed helpers and run `npx vitest run`.
- [ ] **Step 5: Commit** `feat(web): hash routing`.

### Task 4: New sidebar and split Agents pages

**Files:**
- Create: `web/src/navItems.ts` and `web/src/navItems.test.ts` (holding `NAV`, moved out of `App.tsx`)
- Create: `web/src/pages/ServiceKeys.tsx`, `ImageEnginesPage.tsx`, `VoicePage.tsx`, `VideoTools.tsx`, `Social.tsx`, `Drive.tsx`, `Quota.tsx`, `BoardRoute.tsx`
- Modify: `web/src/App.tsx`, `web/src/pages/Agents.tsx`, `web/src/pages/Productions.tsx`, `web/src/pages/Gallery.tsx`

**Interfaces:**
- Consumes: Task 3 `Page`, `Route`, `useRoute`, `navigate` and `goBack`.
- Produces: `export const NAV: { group: string; items: { id: Page; label: string; icon: StatusIcon }[] }[]` in `navItems.ts`, and `BoardRoute({ id }: { id: string })`, which loads profiles and renders `<Board productionId={id} profiles={…} onBack={() => goBack()} />`.

- [ ] **Step 1: Write failing tests** in `navItems.test.ts`:
  - `NAV.map(g => g.group)` equals `["Work","Brand","Master Data","Crew","AI","Media","Publish"]`. PR 2 keeps "Productions" first in Work and adds no Overview yet; Task 8 adds `"Overview"`.
  - Every `Page` in `PAGES` appears exactly once across `NAV`.
  - AI is `["agents","quota","keys"]`, Media is `["image-engines","voice","video-tools"]`, and Publish is `["social","drive"]`.
- [ ] **Step 2: Run** `npx vitest run src/navItems.test.ts`. Expect FAIL.
- [ ] **Step 3: Implement.**
  - Each new page is a `PageHeader` around the existing component:
    - Service keys → `Credentials`
    - Image engines → `ImageEngines`
    - Voice → `Voice`
    - Video tools → `RemotionSetup` then `ClonerPrereqs`
    - Social accounts → `YouTubeSettings` (replaced in Task 14)
    - Google Drive → `GoogleDriveSettings`
    - Quota → `BridgeAccounts` (replaced in Task 11)
  - `Agents.tsx` loses its Tabs. It keeps the installed agents, Profiles, New profile and "Run setup again". The `gemini-bridge` card shows a "Manage accounts and quota" button (`navigate({ page: "quota" })`) instead of `<BridgeAccounts>`.
  - `App.tsx` renders from `useRoute()`, with `aria-current` taken from the route. The "board" route highlights nothing.
  - `useSetup` reloads on route change.
  - Productions and Gallery drop their local `open` state and call `navigate({ page: "board", id })`.
  - Any component that started polling while mounted under `forceMount` must start polling on mount and stop on unmount.
- [ ] **Step 4: Run** `npx tsc -b && npx vitest run`. Expect PASS.
- [ ] **Step 5: Browser check** at 375, 768 and 1280:
  - Every menu opens its page.
  - Refresh keeps the page.
  - Back works.
  - `#/board/<id>` opens the Board and Back returns to the previous page.
  - No horizontal scroll at 375.
- [ ] **Step 6: Commit** `feat(web): split the Agents page into category menus`.

### Task 5: Point "Agents page" copy at the new menus

**Files:**
- Modify (strings only):
  - `internal/render/setup.go:21` → "Video tools page"
  - `internal/server/accounts.go:169,171`, `credentials_api.go:28`, `titlevideo.go:23` → "Service keys page"
  - `tools_frames.go:29`, `tools_fetch.go:41` → "Video tools page"
  - `youtube_api.go:37,38,465,471` → "Social accounts page"
  - `bridge.go:571,587` → "Quota page"
  - `titlevideo.go:24`, `tools_tts.go:31` → "Voice page"
  - `gdrive_api.go:38-43,372,378` → "Google Drive page"
- Modify: `web/src/components/DriveArchive.tsx:83` and `ExportPanel.tsx:258`. Each becomes a link button (`navigate({ page: "drive" | "social" })`) labelled "Connect Google Drive" or "Connect YouTube".
- Modify: `internal/skills/builtin/{copywriting-format,visual-style-analysis,content-blueprint}/SKILL.md` ("on the Video tools page"), `internal/skills/upgrade.go`, and `internal/skills/testdata/` (a copy of each replaced text)
- Modify: every test asserting an old string (find with `grep -rn "Agents page" internal web/src`)

- [ ] **Step 1: Write the failing test** in `internal/skills/skills_test.go`, following the existing upgrade pattern. An installed copy equal to each replaced SKILL.md is rewritten to the new embedded text, and an edited copy is kept.
- [ ] **Step 2: Run** `go test ./internal/skills/`. Expect FAIL.
- [ ] **Step 3: Implement** the string changes, the SKILL.md edits, the hashes (`shasum -a 256` of the old file) and the testdata copies.
- [ ] **Step 4: Run** `go test ./... && cd web && npx vitest run`, then `grep -rn "Agents page" internal web/src --include='*.go' --include='*.ts*' --include='*.md'`. Expect PASS, and only code comments may remain.
- [ ] **Step 5: Commit** `refactor: point setup hints at the new menus`.

---

## PR 3 — Dashboard, remove Productions (branch `semutjahat/dashboard` from PR 2)

### Task 6: Server: `doneAt` and recent uploads

**Files:**
- Modify: `internal/server/productions.go` (`productionJSON` gains `DoneAt *time.Time \`json:"doneAt,omitempty"\``, filled in `productionWithNames`)
- Create: `internal/server/uploads_recent.go`, `internal/server/uploads_recent_test.go`
- Modify: `internal/server/productions_test.go`

**Interfaces — Produces:**
- `doneAt` is the latest `Task.EndedAt` when the production status is `done`. It is absent otherwise.
- `GET /api/uploads/recent?limit=N` (default 8, max 30) → `[]recentUploadJSON`. Each item is `{productionId, title, at, youtube *ytUploadJSON, drive *driveArchiveJSON}`.
  - Consider the 30 newest productions of kind `content`.
  - Take each production's latest YouTube upload (`ListYouTubeUploads`, newest) and its `drive.json` state through `readDriveState`/`archiveJSON`.
  - Keep productions that have either one. `at` is the newer of upload `UpdatedAt` and drive `FinishedAt`/`StartedAt`. Sort by `at` descending and cut to `limit`.
  - When YouTube or Drive is not configured, that field stays null. The endpoint never 503s.

- [ ] **Step 1: Write failing tests.**
  - `TestProductionDoneAt`: a done production whose tasks ended at T1 < T2 → `doneAt == T2`. A running production → no `doneAt`.
  - `TestRecentUploads`: two productions, one with a done YouTube upload, one with `drive.json` state `done`, and a third with neither → two items, newest first, the third absent. `limit=1` → one item. Missing Drive config → `drive` null, status 200.
- [ ] **Step 2: Run** `go test ./internal/server/ -run 'DoneAt|RecentUploads'`. Expect FAIL.
- [ ] **Step 3: Implement.** Register the route in `uploads_recent.go` through `apiRoutes`.
- [ ] **Step 4: Run** the same command. Expect PASS.
- [ ] **Step 5: Commit** `feat(server): production doneAt and recent uploads`.

### Task 7: Dashboard helpers

**Files:**
- Create: `web/src/dashboard.ts`, `web/src/dashboard.test.ts`
- Modify: `web/src/api.ts` (`ProductionInfo.doneAt?: string`; `listRecentUploads(limit?)` returning `RecentUpload[]`)

**Interfaces — Produces:**
```ts
export interface DashboardCounts { needsYou: number; running: number; doneWeek: number; scheduled: number }
export function dashboardCounts(ps: ProductionInfo[], items: PlanItem[], now: Date): DashboardCounts
export function pickProductions(ps: ProductionInfo[], n: number): ProductionInfo[]
export function bridgeSummary(as: BridgeAccount[]): { ready: number; resting: number; attention: number; disabled: number }
export function lowestQuota(as: BridgeAccount[]): { accountId: string; label: string; quota: string; remaining: number } | null
export function upcomingItems(items: PlanItem[], today: string): PlanItem[] // planned, today..today+6, by date then slot
```
Rules:
- `needsYou` is the sum of `needsYouCount(taskCounts)`.
- `running` counts productions whose status is not `done`, `failed` or `stopped`. Read the exact status names from `statusMeta.ts`.
- `doneWeek` counts `doneAt` within the 7 days before `now`.
- `scheduled` is `upcomingItems(...).length`.
- `pickProductions` puts active productions first (newest first), then the rest by `createdAt` descending.
- `bridgeSummary` counts: `ready`, `resting`, `needs_sign_in` or `blocked` → `attention`, and `disabled` (Task 10 adds `status: "disabled"`; count it now).
- `lowestQuota` ignores disabled accounts.

- [ ] **Step 1: Write failing tests** with fixed `now = new Date("2026-11-28T12:00:00Z")`:
  - `doneAt` 2026-11-22T13:00Z counts and 2026-11-21T11:00Z does not.
  - Two active plus three done productions with `n=4` → the two active ones first.
  - `bridgeSummary` over `[ready, resting, needs_sign_in, disabled]` → `{1,1,1,1}`. All disabled → `{0,0,0,n}`, and `lowestQuota` is null.
  - `upcomingItems` with today `2026-11-28` keeps 11-28…12-04 and drops 12-05 and non-planned items.
- [ ] **Step 2: Run** `npx vitest run src/dashboard.test.ts`. Expect FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the same command. Expect PASS.
- [ ] **Step 5: Commit** `feat(web): dashboard helpers`.

### Task 8: Dashboard page; remove Productions

**Files:**
- Create: `web/src/pages/Dashboard.tsx`, `web/src/components/NewProductionDialog.tsx` (the `NewProduction` form plus its dialog, moved from `Productions.tsx`)
- Delete: `web/src/pages/Productions.tsx`
- Modify: `web/src/router.ts` (`DEFAULT_PAGE = "dashboard"`, `PAGES` swaps `"productions"` for `"dashboard"`), `router.test.ts`, `navItems.ts`/`.test.ts` (Overview group first, Productions gone), `App.tsx` (the needs-you `content` badge moves to `dashboard`), `nav.ts` (`openNewProduction` targets the dashboard)

**Interfaces:**
- Consumes: Task 7 helpers, `listRecentUploads`, `listBridgeAccounts`, `listAgents`, `listAssets`, `listPlanItems(from, to)` and `takePendingNewProduction`.
- Produces: `NewProductionDialog({ open, onOpenChange, onCreated }: { open: boolean; onOpenChange: (o: boolean) => void; onCreated: (id: string) => void })`, which loads its own teams, profiles, roles, engines and assets when opened.

- [ ] **Step 1: Update tests.**
  - `router.test.ts`: default is `dashboard`, and `#/productions` falls back to dashboard.
  - `navItems.test.ts`: groups start with `"Overview"` and Overview is `["dashboard"]`.
- [ ] **Step 2: Run** `npx vitest run`. Expect FAIL.
- [ ] **Step 3: Implement** the Dashboard following the spec sketch.
  - Four stat cards.
  - "Running & recent productions": up to 8 cards from `pickProductions`, styled like the old Productions cards; clicking navigates to the board. A "View all (n)" toggle expands the full list in place.
  - "System": agents installed or not; `bridgeSummary`; `lowestQuota` linking to Quota; assets active and draft counts linking to Assets.
  - "Upcoming schedule": an "Auto" badge when `scheduleState === "scheduled"`; links to Planner.
  - "Recent uploads": links to `youtu.be/<videoId>` and the Drive folder.
  - Debounced reloads (500 ms) on SSE `production`, `task`, `youtubeUpload`, `gdriveArchive` and `plan`.
  - Grid: one column at 375, two at 768 (`md:`), and the sketch layout at 1280 (`xl:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]`).
  - `onCreated` navigates to the board.
  - A pending new production (from Setup) opens the dialog after mount.
- [ ] **Step 4: Run** `npx tsc -b && npx vitest run && go test ./...`. Expect PASS.
- [ ] **Step 5: Browser check** at 375, 768 and 1280:
  - The Dashboard is the landing page.
  - "New production" creates a production and opens its Board.
  - "View all" lists older productions.
  - Setup's "Create your first production" opens the dialog.
- [ ] **Step 6: Commit** `feat(web): dashboard replaces the Productions page`.

---

## PR 4 — Quota (branch `semutjahat/quota` from PR 3)

### Task 9: agbridge: last refreshed, cooldowns, per-account refresh, disabled accounts

**Files:**
- Modify: `internal/agbridge/bridge.go` (`Account` gains `LastRefreshed *time.Time` and `Cooldowns []Cooldown`; new `StatusDisabled = "disabled"`; `Options.Disabled []string`; `Bridge.disabled map[string]bool`)
- Modify: `internal/agbridge/pool.go`
- Test: `internal/agbridge/pool_test.go`

**Interfaces — Produces:**
```go
type Cooldown struct { Model string; Until time.Time } // model id as requested, or "" for the whole account (aside)
func (b *Bridge) RefreshAccount(ctx context.Context, id string) error // unblock=true; ErrUnknownAccount; error when the read failed
func (b *Bridge) SetDisabled(ids []string)
```
Rules:
- `acct.refreshedAt` is set in `refreshAccount` when `merr == nil || qerr == nil`. `viewLocked` copies it to `LastRefreshed`.
- `Cooldowns` lists the `a.cool` entries with `until` after now, sorted by model, plus `aside` when it is in the future.
- A disabled id is skipped in `pick`, `Models` and `WaitUntil`. It is still refreshed by `refreshAll` and `RefreshAccount`. Its `viewLocked` status is `StatusDisabled` with reason `"Turned off"`, checked before the other states.
- The disabled set is bridge-level, keyed by id, so Sign in again (which replaces `acct`) keeps it.
- `Start` seeds it from `Options.Disabled`.

- [ ] **Step 1: Write failing tests:**
  - `TestRefreshAccountOnlyThatAccount`: two accounts; `RefreshAccount(ctx, a.id)` calls the model list for A only (`f.callsOf`). An unknown id returns `ErrUnknownAccount`.
  - `TestLastRefreshedSet`: before the first refresh it is nil; after a successful refresh it is non-nil and equals the fixture clock.
  - `TestDisabledSkipped`: with `SetDisabled([]string{a.id})`, a request is served by B. With both disabled, it fails with `*allOutError`, `Models()` is empty, and `Accounts()` shows `Status == "disabled"`.
  - `TestDisabledKeptAfterSignInAgain`: disable A, sign in again (`signInAgain` helper), and A is still disabled.
  - `TestCooldownsListed`: after a quota error on model M, `Accounts()[i].Cooldowns` holds `{M, until}`.
- [ ] **Step 2: Run** `go test ./internal/agbridge/ -run 'RefreshAccount|LastRefreshed|Disabled|Cooldowns'`. Expect FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./internal/agbridge/`. Expect PASS.
- [ ] **Step 5: Commit** `feat(agbridge): per-account refresh, last refreshed, turn accounts off`.

### Task 10: Store and server: enabled flag and routes

**Files:**
- Modify: `internal/store/store.go` (append `ALTER TABLE bridge_accounts ADD COLUMN enabled INTEGER NOT NULL DEFAULT 1;`), `internal/store/bridge_accounts.go` (`BridgeAccount.Enabled bool`; `SetBridgeAccountEnabled(ctx, id string, on bool) error`, which returns `ErrNotFound` for an unknown id)
- Modify: `internal/server/bridge.go` (the `Bridge` interface gains `RefreshAccount` and `SetDisabled`; `pushBridgeOrder` also pushes the disabled ids; `bridgeAccountItem` gains `enabled`, `lastRefreshedAt` and `cooldowns [{model, until}]`; `PATCH /api/bridge/accounts/{id}` accepts `{label?: string, enabled?: bool}` with at least one field, otherwise 400; new `POST /api/bridge/accounts/{id}/refresh` returns 204, 404 for an unknown id, and 502 `errBridgeRefresh` when the read fails)
- Modify: `internal/app/serve.go:startBridge` (pass `Disabled` from the store rows)
- Test: `internal/store/bridge_accounts_test.go`, `internal/server/bridge_test.go` (its fake bridge gains the two methods)

- [ ] **Step 1: Write failing tests.**
  - Store: a new row is `Enabled == true`; after `SetBridgeAccountEnabled(false)` it is `false`; an unknown id returns `ErrNotFound`.
  - Server:
    - PATCH `{enabled:false}` → 204, the fake's `SetDisabled` got `[id]`, and GET shows `"enabled": false`.
    - PATCH `{}` → 400.
    - POST `/refresh` on an unknown id → 404.
    - A fake whose `RefreshAccount` errors → 502.
    - The JSON never holds `refresh_token`.
- [ ] **Step 2: Run** `go test ./internal/store/ ./internal/server/ -run Bridge`. Expect FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...`. Expect PASS.
- [ ] **Step 5: Commit** `feat(server): bridge account switch and single refresh`.

### Task 11: Quota page

**Files:**
- Create: `web/src/quota.ts`, `web/src/quota.test.ts`, `web/src/components/quota/QuotaAccountCard.tsx`
- Modify: `web/src/pages/Quota.tsx`, `web/src/api.ts` (`BridgeAccount.status` adds `"disabled"`; new fields `enabled`, `lastRefreshedAt?`, `cooldowns`; `setBridgeAccountEnabled(id, on)`; `refreshBridgeAccount(id)`)
- Delete: `web/src/components/BridgeAccounts.tsx` once its add-account sign-in flow, rename and order controls live on the Quota page (move them, keeping `bridgeAccounts.ts` helpers and tests)

**Interfaces — Produces:**
```ts
export function resetsIn(resetAt: string | undefined, now: Date): string // "4d 14h 10m", "2h 5m", "45m", "under 1m", "" when unknown or past
export function quotaTone(remaining: number): "good" | "warn" | "low" // >=50, 15–49, <15
```

- [ ] **Step 1: Write failing tests:**
  - `resetsIn("2026-12-03T02:10:00Z", new Date("2026-11-28T12:00:00Z"))` → `"4d 14h 10m"`.
  - 45 minutes ahead → `"45m"`.
  - 30 s ahead → `"under 1m"`.
  - Past or undefined → `""`.
  - `quotaTone(50)` → `"good"`, `quotaTone(49)` → `"warn"`, `quotaTone(14)` → `"low"`.
- [ ] **Step 2: Run** `npx vitest run src/quota.test.ts`. Expect FAIL.
- [ ] **Step 3: Implement** the card per the spec sketch.
  - Header: icon, label, an "Antigravity" badge, the status badge when not ready, email, and "Last refreshed: <locale date-time>" or "Not refreshed yet".
  - Actions: Activity (a Popover or Dialog listing models, last used and cooldowns with `resetsIn`), refresh (spinner; error toast), delete (`ConfirmDialog`, destructive), and a `Switch` for enabled.
  - QUOTA WINDOWS rows: label, `Progress` coloured by `quotaTone`, `{remaining}%`, and `Resets in …`. There is no Credits line.
  - Accounts with `needs_sign_in` keep "Sign in again".
  - The page re-renders every 60 s for the countdowns and reloads on the existing bridge event, or polls every 60 s if there is none.
  - At 375 the actions wrap under the header.
- [ ] **Step 4: Run** `npx tsc -b && npx vitest run`. Expect PASS.
- [ ] **Step 5: Browser check** at 375, 768 and 1280 with at least one real or seeded account: the toggle off then on, a single refresh, and delete with confirm.
- [ ] **Step 6: Commit** `feat(web): Quota page for Antigravity accounts`.

---

## PR 5 — Social accounts (branch `semutjahat/social-accounts` from PR 4)

### Task 12: Store: social accounts

**Files:**
- Create: `internal/store/social.go`, `internal/store/social_test.go`
- Modify: `internal/store/store.go` (append one migration with `CREATE TABLE social_accounts (id TEXT PRIMARY KEY, platform TEXT NOT NULL, name TEXT NOT NULL, handle TEXT NOT NULL DEFAULT '', url TEXT NOT NULL DEFAULT '', persona_id TEXT NOT NULL DEFAULT '', external_id TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL); CREATE INDEX social_accounts_persona ON social_accounts(persona_id); ALTER TABLE youtube_uploads ADD COLUMN account_id TEXT NOT NULL DEFAULT '';`), `internal/store/youtube.go` (`YouTubeUpload.AccountID`), `internal/store/personas.go` (`DeletePersona` also runs `UPDATE social_accounts SET persona_id='' WHERE persona_id=?` in the same transaction)

**Interfaces — Produces:**
```go
type SocialAccount struct {
	ID, Platform, Name, Handle, URL, PersonaID, ExternalID string
	CreatedAt, UpdatedAt time.Time
}
var SocialPlatforms = []string{"youtube", "instagram", "facebook", "tiktok"}
func (s *Store) CreateSocialAccount(ctx context.Context, a SocialAccount) (SocialAccount, error) // new id; rejects an unknown platform
func (s *Store) ListSocialAccounts(ctx context.Context) ([]SocialAccount, error)               // by platform order, then name
func (s *Store) GetSocialAccount(ctx context.Context, id string) (SocialAccount, error)        // ErrNotFound
func (s *Store) FindSocialAccountByExternal(ctx context.Context, platform, externalID string) (SocialAccount, error) // ErrNotFound
func (s *Store) UpdateSocialAccount(ctx context.Context, a SocialAccount) (SocialAccount, error) // name, handle, url, persona_id
func (s *Store) DeleteSocialAccount(ctx context.Context, id string) error // ErrNotFound
```

- [ ] **Step 1: Write failing tests:**
  - Create, list, update and delete round trip.
  - An unknown platform is rejected.
  - `FindSocialAccountByExternal("youtube", "UC1")`.
  - Deleting a persona clears `persona_id` but keeps the account.
  - A `YouTubeUpload` with `AccountID` round-trips.
  - The upgrade test (the existing `upgrade_test.go` pattern) applies the new migration to an older database.
- [ ] **Step 2: Run** `go test ./internal/store/ -run 'Social|Persona|YouTube|Upgrade'`. Expect FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./internal/store/`. Expect PASS.
- [ ] **Step 5: Commit** `feat(store): social accounts`.

### Task 13: Server: multi-channel YouTube and social API

**Files:**
- Create: `internal/server/social_api.go`, `internal/server/social_api_test.go`
- Modify: `internal/server/youtube_api.go`, `internal/server/youtube_api_test.go`, `internal/server/server.go` (call `s.migrateLegacyYouTube(ctx)` once at startup, after the store opens and secrets are available), `internal/server/personas_api.go` (`GET /api/personas/{id}` response gains `socialAccounts`)

**Interfaces — Produces:**
- The token credential provider per account is `"youtube-token:" + accountID`, holding the same `ytTokenJSON`.
- `func (s *Server) migrateLegacyYouTube(ctx context.Context) error`:
  - If credential `youtube-token` exists and no youtube social account exists, create one with `{platform:"youtube", name: setting youtube.channel or "YouTube channel", externalID: setting youtube.channelId}`, copy the token to the per-account key, then delete `youtube-token` and the two settings.
  - If an account with that channel already exists, only remove the legacy keys.
- `func pickYouTubeAccount(accts []socialAccountJSON, personaID, requested string) (string, error)`:
  - A `requested` account must be YouTube and connected. Otherwise return `errYTAccountUnusable` (409 "Reconnect this channel on the Social accounts page" or "unknown channel").
  - With nothing requested, use the single connected YouTube account of `personaID`.
  - Otherwise return `errYTChooseChannel` (409 "Choose a YouTube channel for this upload").
- Routes:
  - `GET /api/social-accounts` → `[{id, platform, name, handle, url, personaId, personaName, externalId, connected}]`. `connected` applies to YouTube only and means a token is present.
  - `POST /api/social-accounts` with `{platform: instagram|facebook|tiktok, name, handle, url, personaId}` → 201. Platform youtube → 400 "Connect YouTube channels with Connect channel". Empty name → 400. Unknown `personaId` → 400.
  - `PUT /api/social-accounts/{id}` with `{name, handle, url, personaId}`. Name is ignored for YouTube.
  - `DELETE /api/social-accounts/{id}` → 204. For YouTube, revoke (errors ignored) and delete the token.
  - `POST /api/social-accounts/youtube/connect` with optional `{accountId}` (reconnect) → `{authUrl}`. `oauthState` gains `accountID`.
  - `youtubeCallback`: after reading the channel, find it by external id.
    - With `st.accountID` set, it must match that account's channel. Otherwise the page says "That is a different channel; pick the channel <name>".
    - If the channel is found, update its name and token. If not, create the account.
  - Removed: `POST /api/youtube/connect` and `POST /api/youtube/disconnect`.
  - `GET /api/youtube` returns `{clientSet, clientId}` only.
  - `PUT` and `DELETE /api/youtube/client` delete every per-account token, keep the accounts, and make them show `connected:false`.
  - `POST /api/productions/{id}/youtube` body gains `accountId?`. It uses `pickYouTubeAccount` and stores `AccountID` on the upload. `ytUploadJSON` gains `accountId`.
  - `runUpload` on `ErrRevoked` deletes that account's token only (the existing compare-before-delete logic, keyed per account).
  - `publishYouTubeStatus` also publishes a `social` event with the account list.

- [ ] **Step 1: Write failing tests:**
  - `pickYouTubeAccount` table:
    - one connected brand account → it;
    - one connected plus one disconnected brand account → the connected one;
    - two connected → `errYTChooseChannel`;
    - none for the brand → `errYTChooseChannel`;
    - requested disconnected → `errYTAccountUnusable`;
    - requested instagram → `errYTAccountUnusable`.
  - `TestMigrateLegacyYouTube`:
    - with legacy token and settings, one account exists with the token readable at `youtube-token:<id>` and the legacy keys gone;
    - a second run changes nothing;
    - a legacy token with empty settings gives name "YouTube channel".
  - The connect and callback flow (adapt the existing `TestYouTubeConnectFlow`):
    - the first connect creates an account;
    - connecting the same channel again updates it, with no duplicate;
    - a reconnect with a mismatched channel is refused.
  - Upload: with two connected channels and no `accountId` → 409. With `accountId` → 202, and the stored upload has `AccountID`.
  - `ErrRevoked` clears that account's token only.
  - The social CRUD validation cases listed above.
  - The persona response includes linked accounts.
- [ ] **Step 2: Run** `go test ./internal/server/ -run 'YouTube|Social|Persona'`. Expect FAIL.
- [ ] **Step 3: Implement.** Adapt the existing YouTube tests that relied on the single connection.
- [ ] **Step 4: Run** `go test ./...`. Expect PASS.
- [ ] **Step 5: Commit** `feat(server): several YouTube channels and social accounts linked to brands`.

### Task 14: Social accounts page and channel picker

**Files:**
- Create: `web/src/social.ts`, `web/src/social.test.ts`, `web/src/components/social/SocialAccountCard.tsx`
- Modify: `web/src/pages/Social.tsx` (it replaces the `YouTubeSettings` wrapper; the OAuth client card moves in from `YouTubeSettings.tsx`, which is then deleted), `web/src/components/ExportPanel.tsx` (the upload dialog's channel picker), `web/src/components/persona/*` (a read-only "Social accounts" list linking to `#/social`), `web/src/api.ts` (`SocialAccount`, `listSocialAccounts`, `createSocialAccount`, `updateSocialAccount`, `deleteSocialAccount`, `connectYouTubeChannel(accountId?)`, `uploadYouTube(..., accountId?)`; remove `connectYouTube`/`disconnectYouTube` and update `api.test.ts`)

**Interfaces — Produces:**
```ts
export function defaultChannel(accts: SocialAccount[], personaId: string | undefined): string // mirrors pickYouTubeAccount's default: the single connected youtube account of the persona, else ""
export function groupByPlatform(accts: SocialAccount[]): Record<"youtube" | "instagram" | "facebook" | "tiktok", SocialAccount[]>
```

- [ ] **Step 1: Write failing tests** for `defaultChannel`, using the same cases as the Go table, and for `groupByPlatform`, where all four keys are always present.
- [ ] **Step 2: Run** `npx vitest run src/social.test.ts`. Expect FAIL.
- [ ] **Step 3: Implement.**
  - The page has a "YouTube app" card at the top, then one section per platform.
  - A card shows a platform icon (Radix has no brand icons; use a lettered tile), name, handle, a link, a Brand `Select` (with "No brand"), connection state for YouTube, and Reconnect and Delete (`ConfirmDialog`) actions.
  - Each section has a "Connect channel" or "Add account" button. Add account is a dialog form.
  - In the ExportPanel upload dialog, the channel `Select` is pre-filled with `defaultChannel`. Upload stays disabled until a connected channel is chosen. Disconnected channels show "(reconnect)" and are disabled.
- [ ] **Step 4: Run** `npx tsc -b && npx vitest run`. Expect PASS.
- [ ] **Step 5: Browser check** at 375, 768 and 1280: add an Instagram account linked to a brand; a brand's persona page lists it; the upload dialog shows the picker.
- [ ] **Step 6: Commit** `feat(web): Social accounts page and channel picker`.

---

## PR 6 — Delete assets (branch `semutjahat/delete-assets` from PR 5)

### Task 15: Store and server delete

**Files:**
- Modify: `internal/store/assets.go` (`func (s *Store) DeleteAsset(ctx context.Context, id string) error`, which reuses the three DELETE statements of `DeleteDraftsOf` in one transaction and returns `ErrNotFound` when no asset row was removed), `internal/server/assets_api.go` (`DELETE /api/assets/{id}`: under `assetMu`, call `Store.DeleteAsset`, then `Library.RemoveAll(id)` with the error logged and ignored → 204; unknown id → 404)
- Test: `internal/store/assets_test.go`, `internal/server/assets_test.go`

- [ ] **Step 1: Write failing tests.**
  - Store: delete an asset that has two versions and a production lock → the asset, its versions and the lock are gone. Deleting again → `ErrNotFound`.
  - Server: create an asset through the API, create a production that locks it, `DELETE` → 204. `GET /api/assets/{id}` → 404. The production's copied files under `assets/<id>/v1/` in its folder still exist. A second `DELETE` → 404.
- [ ] **Step 2: Run** `go test ./internal/store/ ./internal/server/ -run DeleteAsset`. Expect FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...`. Expect PASS.
- [ ] **Step 5: Commit** `feat(server): delete assets`.

### Task 16: Delete button with confirmation

**Files:**
- Modify: `web/src/api.ts` (`deleteAsset(id)`), `web/src/pages/Assets.tsx` (`AssetDetailView` gets a destructive "Delete" button next to Archive, then a `ConfirmDialog`; on success, close the sheet, toast "Asset deleted." and reload the list)

Copy:
- Title: `Delete "<name>"?`
- Description: "This removes the asset and all its versions from the library. It can't be undone."
- When `productions.length > 0`, add: "Used by N production(s); their copies stay intact."
- Confirm label: "Delete".

- [ ] **Step 1: Implement.**
- [ ] **Step 2: Run** `npx tsc -b && npx vitest run`. Expect PASS.
- [ ] **Step 3: Browser check** at 375, 768 and 1280: delete one used asset and one unused asset, and confirm the dialog copy and the list refresh.
- [ ] **Step 4: Commit** `feat(web): delete assets from the library`.
