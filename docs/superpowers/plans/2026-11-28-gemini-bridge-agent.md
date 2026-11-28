# Gemini Bridge Agent Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A new agent, Gemini (bridge), where Codex runs the turn and a copy of gemini-stealth-bridge (gsb) inside the OpenACE server answers as the model across several Google accounts, with accounts managed on the Agents page and tasks that wait and resume by themselves when every account is out of quota.

**Architecture:** gsb's packages are copied into `internal/gembridge/...` and wrapped by a small `gembridge.Bridge` type that the server starts, mounts at `/bridge/v1/` behind a per-start key, and queries directly for accounts, models and quota. A new agent preset launches Codex with fixed flags pointing at that path. The pipeline engine gets a `waiting_quota` status driven by a `QuotaWait` callback.

**Tech Stack:** Go 1.27 (server, pipeline, store on modernc sqlite), gsb's libraries (bogdanfinn/tls-client, fhttp, utls, quic-go-utls), React + TypeScript + vitest (web).

**Spec:** `docs/superpowers/specs/2026-11-28-gemini-bridge-agent-design.md`

## Global Constraints

- Branch: `semutjahat/gemini-bridge`, cut from `main` once PR #22 and PR #26 are merged; if they are not merged yet, cut it from `semutjahat/multi-account-keys`. Never rebase or force-push a branch under Auto-fix; merge the base instead.
- The gsb libraries are allowed (owner's decision, 2026-11-28). Nothing gsb needs only for dropped parts is added: no `golang.org/x/crypto`, no second sqlite. Adding them runs `go mod tidy`, which downloads modules; that download is covered by the owner's decision.
- gsb upstream: `https://github.com/azrinaldi/gemini-stealth-bridge`, v0.4.5, commit `075da54`. MIT `LICENSE` kept next to the copy.
- New migrations go only at the end of `migrations` in `internal/store/store.go`.
- Cookies, cookie headers and the bridge key never reach the UI, events, logs, prompts, error messages, the agent's session folder, or any API response. The agent gets the bridge key only as the env var `OPENACE_BRIDGE_KEY`.
- New user-facing text is in English.
- Tests and manual runs use `OPENACE_HOME=$(mktemp -d /tmp/oa.XXXX)` and a temporary `CODEX_HOME`; never the owner's `~/.openace` or `~/.codex`. The owner signs in to Google themselves; never type credentials.
- Done means `go vet ./...`, `go test ./...`, `cd web && npx tsc -b`, `cd web && npx vitest run` pass, and the UI is checked in the browser.
- Commits: English, conventional style, ending with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. Never stage `.DS_Store`, `.claude/`, `web/tsconfig.tsbuildinfo`. After `npm run build`, `git checkout web/dist/.gitkeep`.

## Review Focus

1. The owner closes the sign-in window or presses Cancel: no account row, no file in `gemini-bridge/`, no staging folder left, the browser process ends (test in Task 7).
2. The owner adds a Google account that is already added: it becomes "sign in again" for that account, no duplicate row, label kept (test in Task 7).
3. OpenACE restarts while a task is `waiting_quota`: it is still waiting after start and resumes at its time (test in Task 9).
4. The last Google account is deleted while a bridge task is queued: the task goes to "needs you" with "Add a Google account on the Agents page first.", never waits forever (test in Task 9).
5. The desktop app falls back to a random port: the provider `base_url` and the image engine use the real listener address (test in Task 7).

---

### Task 1: Copy gsb into `internal/gembridge`

**Files:**
- Create: `internal/gembridge/{config,cookies,gemini,prompt,server,toolbridge,transport}/` (copied), `internal/gembridge/LICENSE`, `internal/gembridge/UPSTREAM.md`
- Modify: `go.mod`, `go.sum`

**Interfaces:**
- Produces: packages `openace/internal/gembridge/{config,cookies,gemini,prompt,server,toolbridge,transport}` with gsb's exported API unchanged, except: no `cookies.ReadChromeCookies` / `FindChromeCookieDB` / `ReadBrowserCookies` (dropped), no `/v1/videos/generations`, `/mcp`, `/ui`, `/v1/admin/*` routes in `server.ServeHTTP`.

- [ ] **Step 1:** Create the branch per Global Constraints. Copy `internal/{config,cookies,gemini,prompt,server,toolbridge,transport}` from upstream commit `075da54` (with their `_test.go` files and `testdata/`). Rewrite imports `github.com/azrinaldi/gemini-stealth-bridge/internal/` → `openace/internal/gembridge/`.
- [ ] **Step 2:** Drop: `cookies/chrome_sqlite.go` and tests that only cover it; the `/v1/videos/generations`, `/mcp`, `/ui` and `/v1/admin/*` cases in `server.ServeHTTP` (keep the admin Go functions; Task 5 uses them); the env reads of `BRIDGE_DUMP_REQUEST` and `BRIDGE_DISABLE_IPV6` in `transport/client.go` (treat both as off). Delete code only where it is self-contained; leave shared helpers.
- [ ] **Step 3:** Write `UPSTREAM.md`: URL, version, commit, "Dropped" list, "Local changes" list (start with steps 1-2; every later task that edits copied code appends a line). Copy upstream `LICENSE` unchanged.
- [ ] **Step 4:** Run `go mod tidy`, then `go vet ./internal/gembridge/... && go test ./internal/gembridge/...`.
  Expected: PASS. Tests that need the network or a browser skip as upstream does; if one fails only because a dropped file is gone, delete that test and note it in `UPSTREAM.md`.
- [ ] **Step 5:** Confirm `go.mod` has no `golang.org/x/crypto` and one `modernc.org/sqlite` line. Run `go test ./...`. Expected: PASS.
- [ ] **Step 6:** Commit `feat(gembridge): copy gemini-stealth-bridge v0.4.5`.

### Task 2: Two early findings

**Files:**
- Test: `internal/gembridge/server/unlisted_model_test.go`

**Interfaces:**
- Consumes: Task 1 packages.
- Produces: two ledger lines (`Finding: unlisted model ...`, `Finding: Codex on 429 ...`) that Tasks 4 and 9 act on.

- [ ] **Step 1: Write the test** `TestUnlistedModelRefused`: an account whose `Models` lists only `gemini-4-neon`, upstream faked with the helpers the copied server tests already use; POST `/v1/responses` with `model: "gemini-4-carbon"`.
  Assert: status is 4xx (404 or 429), the body names the model, the fake upstream got no generate request.
- [ ] **Step 2:** Run `go test ./internal/gembridge/server -run TestUnlistedModelRefused -v`. If it passes, ledger `Finding: unlisted model refused by MatchesModel; the carbon failure came from elsewhere`, and keep the test. If it fails, ledger what answered, and Task 4 turns on `RejectLabelMismatch` and extends the test to pass.
- [ ] **Step 3: Codex on 429 (manual, no Google account):** in the scratchpad, run a throwaway HTTP server that answers every POST with 429, `retry-after: 3600` and an OpenAI-style error body. Run a temporary OpenACE (`openace serve` with temp homes) with a Codex profile whose extra args point a `model_providers` entry at that server, start a one-stage production, watch the task for 3 minutes.
  Ledger `Finding: Codex on 429: <task went needs_you after the 30 s grace | session stayed working>`. Delete the throwaway server and temp homes.
- [ ] **Step 4:** Commit `test(gembridge): unlisted model is refused`.

### Task 3: Seal account files and the session cache

**Files:**
- Create: `internal/gembridge/cookies/seal.go`
- Modify: `internal/gembridge/cookies/jar.go` (`SaveCredentialFile`, `LoadAccountFile`), `internal/gembridge/server/cache.go`
- Test: `internal/gembridge/cookies/seal_test.go`, `internal/gembridge/server/cache_seal_test.go`

**Interfaces:**
- Produces:
  - `type Sealer interface { Seal([]byte) ([]byte, error); Open([]byte) ([]byte, error) }` (`*secrets.Box` satisfies it).
  - `func SetSealer(s Sealer)` — package-level, set once before any file is read; nil means plain files (upstream behaviour, used by copied tests).
  - Sealed files start with the 8 bytes `OASEAL1\n` followed by the sealed bytes.

- [ ] **Step 1: Write the tests:** `TestCredentialFileSealedOnDisk` (with a test sealer set, save a credential whose cookie header contains `SAPISID=abc123`; raw file bytes start with `OASEAL1\n` and do not contain `abc123`; `LoadAccountFile` returns the same header), `TestCredentialFileRejectsPlainWhenSealed` (a plain JSON file is refused with an error naming the file, not loaded), `TestSessionCacheSealed` (same two checks for `session-cache.json`).
- [ ] **Step 2:** Run `go test ./internal/gembridge/cookies ./internal/gembridge/server -run 'Sealed|RejectsPlain' -v`. Expected: FAIL (`SetSealer` undefined).
- [ ] **Step 3:** Implement `seal.go` and route the three writers/readers through it. Writes stay atomic (temp file + rename) and mode 0600. Append to `UPSTREAM.md`.
- [ ] **Step 4:** Run `go test ./internal/gembridge/...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(gembridge): seal account files and session cache`.

### Task 4: The `Bridge` type: start, key, handler

**Files:**
- Create: `internal/gembridge/bridge.go`
- Test: `internal/gembridge/bridge_test.go`

**Interfaces:**
- Consumes: `cookies.SetSealer` (Task 3); `server.New(config.Config)`, `(*server.Server).ServeHTTP`, `StartBackgroundWorkers` (Task 1).
- Produces:
  - `type Options struct { Home string; Sealer cookies.Sealer; Order []string }` — `Home` is `<OPENACE_HOME>/gemini-bridge`.
  - `func Start(ctx context.Context, o Options) (*Bridge, error)` — creates `Home` (0700), sets the sealer, builds the config in code (never from `BRIDGE_*` env): `RejectDowngrade: true`, account strategy `fill-first`, `AccountPriority: o.Order`, `MaxRPMPerAccount: 24`, `LogRequests: false`, home = `o.Home`; starts background workers until `Close`.
  - `func (b *Bridge) Key() string` — 32 random bytes hex, made in `Start`, never logged.
  - `func (b *Bridge) Handler() http.Handler` — serves `/bridge/v1/...` by stripping `/bridge` and calling gsb; any other path 404; missing or wrong `Authorization: Bearer <key>` → 401 with body `{"error":{"message":"missing or invalid bridge key"}}`.
  - `func (b *Bridge) Close() error`.

- [ ] **Step 1: Write the tests:** `TestHandlerNeedsKey` (no header → 401; `Bearer wrong` → 401; `Bearer `+Key → 200 on `GET /bridge/v1/models`), `TestHandlerOnlyBridgePaths` (`GET /v1/models` with the key → 404), `TestStartIgnoresBridgeEnv` (`t.Setenv("BRIDGE_ACCOUNT_STRATEGY","rotate")` and `BRIDGE_REJECT_DOWNGRADE=0`; the started config still has `fill-first` and `RejectDowngrade == true`), `TestKeyNotInLog` (capture `log` output during Start and one request; it does not contain `Key()`).
- [ ] **Step 2:** Run `go test ./internal/gembridge -run 'Handler|Start|Key' -v`. Expected: FAIL (`Start` undefined).
- [ ] **Step 3:** Implement. If Task 2's finding said the unlisted model was served, set `RejectLabelMismatch: true` here and make `TestUnlistedModelRefused` pass.
- [ ] **Step 4:** Run `go test ./internal/gembridge/...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(gembridge): Bridge with key-guarded handler`.

### Task 5: Accounts, models and quota from the `Bridge`

**Files:**
- Create: `internal/gembridge/accounts.go`
- Test: `internal/gembridge/accounts_test.go`

**Interfaces:**
- Consumes: `Bridge` (Task 4); gsb's `handleAdminImportAccount` logic, delete, move and unquarantine in `server/admin.go`, `RunIsolatedBrowserLogin` in `cookies/isolated_login.go`, `runImportCookie`'s parsing (`cookies.ParseImportPayload`, `ExtractSAPISID`).
- Produces:
  - `type Quota struct { Label string; Remaining, Total int; ResetAt time.Time }`
  - `type Account struct { ID, Email, Status, Reason string; Models []string; Quota []Quota; LastUsed *time.Time }` — `Status` is one of `ready`, `resting`, `needs_sign_in`, `blocked`. No cookie field exists.
  - `type Model struct { ID, Label string }`
  - `func (b *Bridge) Accounts() []Account` — in `Order`, unknown ids last.
  - `func (b *Bridge) Models() []Model` — union over accounts whose status is not `blocked` or `needs_sign_in` (resting counts), sorted by id.
  - `func (b *Bridge) WaitUntil(model string) (time.Time, bool)` — true when at least one non-blocked, signed-in account lists `model` and every such account is resting for it; returns the earliest reset among them.
  - `func (b *Bridge) Login(ctx context.Context) (cookieHeader string, err error)` — `RunIsolatedBrowserLogin` with a 5-minute limit; `ErrNoBrowser` when no Chrome-family browser is found.
  - `func (b *Bridge) Import(ctx context.Context, cookieHeader string) (Account, error)` — the upstream import flow as a function: staging, probe with one retry, id from the email, swap in, reload. Same email as an existing account replaces that account's cookies. Errors: `ErrNoSession` ("no Google session in that sign-in"), probe failure wrapped.
  - `func (b *Bridge) Delete(id string) error`, `func (b *Bridge) SetOrder(ids []string)`, `func (b *Bridge) Refresh(ctx context.Context) error` (live quota for all accounts).
  - Errors are plain text without cookie content.

- [ ] **Step 1: Write the tests** (fake upstream as in the copied server tests, a test sealer): `TestAccountsHaveNoCookies` (import a header containing `SAPISID=secret-value`; `json.Marshal(b.Accounts())` does not contain `secret-value`), `TestImportSameEmailReplaces` (import twice for one email → one account, file replaced), `TestImportCancelledLeavesNothing` (cancel ctx during probe → no account, `Home` has no new files or staging dirs), `TestModelsCountsResting` (two accounts, one resting with `gemini-4-neon` → `neon` listed; a blocked account's only model not listed), `TestWaitUntilEarliestReset` (both neon accounts resting until 10:52 and 11:30 → `10:52, true`; one ready → `false`; model nobody lists → `false`), `TestAccountsFollowOrder`, `TestDeleteRemovesFile`.
- [ ] **Step 2:** Run `go test ./internal/gembridge -run 'Accounts|Import|Models|WaitUntil|Delete' -v`. Expected: FAIL.
- [ ] **Step 3:** Implement by moving the upstream admin logic into functions the HTTP handlers and `Bridge` share; append to `UPSTREAM.md`.
- [ ] **Step 4:** Run `go test ./internal/gembridge/...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(gembridge): accounts, models and quota as Go functions`.

### Task 6: Store: bridge account labels and task wait time

**Files:**
- Modify: `internal/store/store.go` (two migrations at the end), `internal/store/tasks.go`
- Create: `internal/store/bridge_accounts.go`
- Test: `internal/store/bridge_accounts_test.go`, `internal/store/tasks_test.go` (or the existing tasks test file)

**Interfaces:**
- Produces:
  - Migration: `CREATE TABLE bridge_accounts (id TEXT PRIMARY KEY, label TEXT NOT NULL, position INTEGER NOT NULL);`
  - Migration: `ALTER TABLE tasks ADD COLUMN wait_until TEXT;`
  - `type BridgeAccount struct { ID, Label string; Position int }`
  - `func (s *Store) ListBridgeAccounts(ctx) ([]BridgeAccount, error)` (by position)
  - `func (s *Store) AddBridgeAccount(ctx, id, label string) error` (appends; existing id keeps its row and label)
  - `func (s *Store) RenameBridgeAccount(ctx, id, label string) error` (`ErrNotFound`)
  - `func (s *Store) ReorderBridgeAccounts(ctx, ids []string) error` (ids must be exactly the stored set, else `ErrBadInput`-style error)
  - `func (s *Store) DeleteBridgeAccount(ctx, id string) error`
  - `store.Task` gains `WaitUntil *time.Time`, read and written with the other columns.

- [ ] **Step 1: Write the tests:** add/list order, add existing id keeps label, rename, reorder with a wrong set fails, delete; a task saved with `WaitUntil` reads back equal, nil stays nil.
- [ ] **Step 2:** Run `go test ./internal/store -run 'BridgeAccount|WaitUntil' -v`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run `go test ./internal/store/...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(store): bridge account labels and task wait time`.

### Task 7: Server: start the bridge and the accounts API

**Files:**
- Modify: `internal/server/server.go` (Config, routes, `SetAddr`), `internal/app/serve.go`
- Create: `internal/server/bridge.go`
- Test: `internal/server/bridge_test.go`

**Interfaces:**
- Consumes: Task 4-5 `Bridge` API; Task 6 store functions.
- Produces:
  - `type Bridge interface { Handler() http.Handler; Key() string; Accounts() []gembridge.Account; Models() []gembridge.Model; WaitUntil(model string) (time.Time, bool); Login(ctx context.Context) (string, error); Import(ctx context.Context, cookieHeader string) (gembridge.Account, error); Delete(id string) error; SetOrder(ids []string); Refresh(ctx context.Context) error }` in package server; `Config.Bridge Bridge` (nil = no bridge; routes answer 503 "The Gemini bridge is not running.").
  - `func (s *Server) SetAddr(addr string)` and `func (s *Server) bridgeBase() string` → `"http://" + addr + "/bridge"`.
  - Routes (JSON camelCase):
    - `GET /api/bridge/accounts` → `[{id,label,email,status,reason,models,quota:[{label,remaining,total,resetAt}],lastUsedAt}]`
    - `POST /api/bridge/accounts` `{label}` → runs `Login` then `Import` in the request (client abort cancels); 201 with the account. Label 1-60 chars after trim, else 400 "Give the account a label.". A known email keeps its label, gets 200.
    - `POST /api/bridge/accounts/{id}/signin` → same flow; a different email → 409 "That window signed in as another Google account (<email>)." and nothing replaced.
    - `PATCH /api/bridge/accounts/{id}` `{label}`; `PUT /api/bridge/accounts/order` `{ids}`; `DELETE /api/bridge/accounts/{id}` (204; `Bridge.Delete` removes the file, then the store row goes); `POST /api/bridge/accounts/refresh` (204).
    - `GET /api/bridge/accounts` lists the bridge's accounts with labels from the store; an account the bridge has but the store lacks (e.g. added before a crash) is added to the store with its email as label.
    - `ErrNoBrowser` → 400 "Install Google Chrome, Chromium, Brave or Edge to add an account."; login timeout → 400 "Sign-in timed out after 5 minutes."
  - Every label/order change calls `Bridge.SetOrder` with store order.
  - `serve.go`: after `server.New`, `gembridge.Start(ctx, Options{Home: <home>/gemini-bridge, Sealer: box, Order: <store order>})`, mount `Handler()` at `/bridge/` on the HTTP mux, call `srv.SetAddr(httpLn.Addr().String())` after listening, `Close` on shutdown. A start failure logs and leaves `Config.Bridge` nil.

- [ ] **Step 1: Write the tests** with a fake `Bridge`: `TestBridgeAccountsNoCookies` (fake Import receives a header containing `SAPISID=zzz`; no response body or event contains `zzz`), `TestBridgeAddCancelled` (client cancels the POST → fake Import never called, store has no row — Review Focus 1), `TestBridgeAddKnownEmail` (second add of the same email → 200, one store row, first label kept — Review Focus 2), `TestBridgeSigninOtherEmail` (409, nothing replaced), `TestBridgeOrderPushed` (PUT order → fake `SetOrder` got it), `TestBridgeBaseUsesListener` (`SetAddr("127.0.0.1:51234")` → `bridgeBase()` is `http://127.0.0.1:51234/bridge` — Review Focus 5), `TestBridgeNilIs503`.
- [ ] **Step 2:** Run `go test ./internal/server -run Bridge -v`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run `go test ./internal/server/... ./internal/app/...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(server): run the Gemini bridge and manage Google accounts`.

### Task 8: The Gemini (bridge) agent preset

**Files:**
- Modify: `internal/agent/presets.go`, `internal/agent/hooks.go` (`hookArgsFor`, `HooksFor`), `internal/server/api.go` (`launchFor`, `listAgents`, `agentModels`), `internal/server/bridge.go`
- Create: `internal/agent/bridge.go`
- Test: `internal/agent/bridge_test.go`, `internal/server/bridge_test.go`

**Interfaces:**
- Consumes: `Server.bridgeBase()`, `Config.Bridge` (Task 7).
- Produces:
  - Preset `{ID: "gemini-bridge", Name: "Gemini (bridge)", Command: "codex", SkipPermissions: codex's, ModelFlag: codex's, no EffortFlag, Install/InstallWindows/Homepage: codex's}`, after `antigravity` in `Presets`.
  - `func agent.BridgeArgs(baseURL string) []string` returning exactly:
    `--disable multi_agent --disable goals -c web_search="disabled" -c model_context_window=1000000 -c model_provider="openace-bridge" -c model_providers.openace-bridge={name="OpenACE bridge",base_url="<baseURL>/v1",env_key="OPENACE_BRIDGE_KEY",wire_api="responses"}`
  - `const agent.BridgeKeyEnv = "OPENACE_BRIDGE_KEY"`.
  - `hookArgsFor` / `HooksFor` treat `gemini-bridge` as `codex`.
  - `launchFor` for `gemini-bridge`, checked before `LaunchOverride`: no bridge → "The Gemini bridge is not running."; no accounts → "Add a Google account on the Agents page first."; empty model → "Pick a model for this profile."; model not in `Bridge.Models()` → "No Google account can use <model>. Pick another model or add an account that has it.". Then extra args = `BridgeArgs(bridgeBase())` + profile extra args, env gets `OPENACE_BRIDGE_KEY=<key>`, `TrustCodexHooks("")` as for codex.
  - `listAgents`: `agentInfo` gains `Note string json:"note,omitempty"`; for `gemini-bridge` it is "Add a Google account to use this agent." when there are none.
  - `agentModels` for `gemini-bridge` returns `Bridge.Models()` with `source: "bridge"`.

- [ ] **Step 1: Write the tests:** `TestBridgeArgs` (exact slice for base `http://127.0.0.1:7878/bridge`), `TestGeminiBridgeHooksLikeCodex` (on darwin, `BuildLaunch` for the preset contains the same hook args as codex), server `TestLaunchForBridgeErrors` (the four messages above, in order of precedence), `TestLaunchForBridgeArgv` (argv contains `base_url="http://<addr>/bridge/v1"`, env contains `OPENACE_BRIDGE_KEY=<fake key>`, the key does not appear in argv), `TestAgentModelsBridge`, `TestListAgentsBridgeNote`.
- [ ] **Step 2:** Run `go test ./internal/agent ./internal/server -run 'Bridge' -v`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run `go test ./internal/agent/... ./internal/server/...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(agent): Gemini (bridge) preset runs Codex on the embedded bridge`.

### Task 9: Waiting for quota

**Files:**
- Modify: `internal/pipeline/engine.go`, `internal/pipeline/column.go`, `internal/server/pipeline.go` (wire `QuotaWait`), `internal/server/productions.go` (`taskJSON.WaitUntil`)
- Test: `internal/pipeline/quota_test.go`, `internal/server/bridge_test.go`

**Interfaces:**
- Consumes: `Bridge.WaitUntil` (Task 7), `store.Task.WaitUntil` (Task 6), Task 2's Codex finding.
- Produces:
  - `const StatusWaitingQuota = "waiting_quota"`, label "Waiting for quota", `Column` → `"antre"`.
  - `Engine.QuotaWait func(t store.Task) (until time.Time, ok bool)` (nil = never waits). The server sets it: the task's profile is `gemini-bridge` → `Bridge.WaitUntil(profile.Model)`; otherwise false.
  - Note text `noteQuotaWait = "waiting for Google quota"`; event text `"Waiting for Google quota until <RFC3339>"`.
  - Resume note (exact): `Your previous turn was cut off because every Google account ran out of quota. Continue from the files already written in this production folder; do not start over.`
  - `taskJSON` gains `waitUntil` (`*time.Time`, omitted when nil).
- Behaviour:
  - `start`: before `launch`, `QuotaWait` ok → status `waiting_quota`, `WaitUntil = until`, no session, not counted as running.
  - `Tick`, turn ended without report (the existing 30-second path): `QuotaWait` ok → stop the session without grace, status `waiting_quota`, `WaitUntil = until`, instead of `needs_you`.
  - `Tick`: each `waiting_quota` task with `now >= WaitUntil + 1 minute` → if it never got a session this attempt, back to `queued` with `WaitUntil` cleared; else retried with the resume note and its profile unchanged, through the same path `RetryWithNote` uses (`revise`, then `schedule`). `Tick` already holds the engine mutex, so it must not call the public `RetryWithNote`.
  - `Tick`, turn ended without report, `QuotaWait` false, bridge profile, and every Google account is `needs_sign_in` or `blocked`: the `needs_you` note becomes `noteTurnDone + "; Google accounts: <first account's reason>"`. The server supplies this through a second callback, `Engine.QuotaNote func(t store.Task) string` (nil or "" = nothing added).
  - `RetryWithNote`, `Stop` and `Cancel` accept `waiting_quota`; each clears `WaitUntil`.
  - `Recover` leaves `waiting_quota` tasks as they are.
  - If Task 2 found the session stays "working" on a 429: `Tick` also treats a running bridge task as turn-ended when `QuotaWait` is ok and its session has produced no output for 2 minutes. Otherwise skip this.

- [ ] **Step 1: Write the tests** (engine rig with fake clock and a settable `QuotaWait`): `TestQuotaWaitBeforeStart` (no `StartTask` call, status `waiting_quota`, a second queued task still starts), `TestQuotaWaitAfterTurn` (turn ends, 31 s later `Tick` → `waiting_quota`, session stopped, not `needs_you`), `TestQuotaWaitResumesNeverStarted` (→ `queued` then `running`, attempt unchanged), `TestQuotaWaitResumesWithNote` (→ attempt+1, retry note equals the resume note), `TestQuotaWaitNotBeforeTime` (at `WaitUntil` + 59 s still waiting), `TestQuotaWaitSurvivesRecover` (new engine on the same store, `Recover`, then `Tick` at the time resumes it — Review Focus 3), `TestRetryAndStopFromWaiting`, `TestColumnWaitingQuota`, `TestQuotaNoteOnNeedsYou` (`QuotaNote` returns "Needs sign-in" → note ends with `; Google accounts: Needs sign-in`); server `TestBridgeTaskNoAccountsNeedsYou` (fake bridge with no accounts: `WaitUntil` false, start fails with "Add a Google account on the Agents page first." → `needs_you` — Review Focus 4), `TestTaskJSONWaitUntil`.
- [ ] **Step 2:** Run `go test ./internal/pipeline ./internal/server -run 'QuotaWait|WaitingQuota|NoAccountsNeedsYou|WaitUntil' -v`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run `go test ./...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(pipeline): tasks wait for Google quota and resume by themselves`.

### Task 10: Web: Google accounts, the agent, waiting tasks

**Files:**
- Modify: `web/src/api.ts`, `web/src/pages/Agents.tsx`, `web/src/components/ProfileForm.tsx`, `web/src/board.ts` / `web/src/boardView.ts` / `web/src/statusMeta.ts` (task status `waiting_quota`), `web/src/components/TaskPanel.tsx`
- Create: `web/src/components/BridgeAccounts.tsx`, `web/src/bridgeAccounts.ts`
- Test: `web/src/bridgeAccounts.test.ts`, `web/src/boardView.test.ts`

**Interfaces:**
- Consumes: Task 7 routes, Task 8 `note` and models, Task 9 `waitUntil`.
- Produces:
  - `api.ts`: `type BridgeQuota = {label: string; remaining: number; total: number; resetAt: string}`, `type BridgeAccount = {id; label; email; status: "ready"|"resting"|"needs_sign_in"|"blocked"; reason: string; models: string[]; quota: BridgeQuota[]; lastUsedAt?: string}`, `listBridgeAccounts()`, `addBridgeAccount(label, signal)`, `signInBridgeAccount(id, signal)`, `renameBridgeAccount(id, label)`, `reorderBridgeAccounts(ids)`, `deleteBridgeAccount(id)`, `refreshBridgeAccounts()`; `Task.waitUntil?: string`.
  - `bridgeAccounts.ts`: `statusLine(a: BridgeAccount, fmt: (iso: string) => string): string` → `"Ready"`, `"Resting until <fmt(earliest resetAt of an empty window)> (<label> used up)"`, `"Needs sign-in (<reason>)"`, `"Blocked (<reason>)"`; `quotaLine(q: BridgeQuota, fmt): string` → `"<label> <remaining>/<total>, resets <fmt(resetAt)>"`.
  - `boardView.ts`: `waitLine(t: Task, fmt): string | null` → `"Waiting for Google quota, resumes at <fmt(waitUntil)>"` for `waiting_quota`, else null.
- UI (follow `ServiceKeys.tsx` patterns, `fmtClock` for times):
  - `BridgeAccounts` sits under the Gemini (bridge) agent on the Agents page: list in order with number, label, email, status line, quota lines, models; buttons Move up/down, Rename, Sign in again, Delete (`ConfirmDialog`, "The account's sign-in is removed from OpenACE."); an Add account form (label + button). While a sign-in runs: "Waiting for sign-in in the browser window…" and a Cancel button that aborts the request. Refresh button; auto-refresh every 60 s while mounted.
  - Agent card shows `note` when set.
  - `ProfileForm`: for `gemini-bridge`, model is required (no Default choice), effort is hidden.
  - Board card and task panel show `waitLine`; Retry now and Stop stay available for `waiting_quota`.

- [ ] **Step 1: Write the tests:** `statusLine` for all four statuses (resting picks the earliest reset of the window with `remaining == 0`), `quotaLine`, `waitLine` for `waiting_quota` and for `running` (null).
- [ ] **Step 2:** Run `cd web && npx vitest run src/bridgeAccounts.test.ts src/boardView.test.ts`. Expected: FAIL.
- [ ] **Step 3:** Implement helpers, api functions and components.
- [ ] **Step 4:** Run `cd web && npx tsc -b && npx vitest run`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(web): Google accounts and waiting tasks for the Gemini bridge`.

### Task 11: The Gemini Bridge image engine uses the embedded bridge

**Files:**
- Modify: `internal/server/tools_image.go` (`imageEngine`), `internal/tools/image/engine.go` (`Builtins`)
- Test: `internal/server/tools_image_test.go`, `internal/tools/image/image_test.go` (`TestBuiltins`)

**Interfaces:**
- Consumes: `Server.bridgeBase()`, `Bridge.Key()` (Task 7).
- Produces:
  - `Builtins()`'s `gemini-bridge` row has `BaseURL: ""`.
  - `imageEngine`: engine id `gemini-bridge` with stored base `""` or `"http://127.0.0.1:20133"` → `image.OpenAI{BaseURL: s.bridgeBase(), Key: bridge key}`; no bridge → `toolFailed{"The Gemini bridge is not running."}`. Any other stored base keeps today's behaviour (no key unless api.openai.com).

- [ ] **Step 1: Write the tests:** `TestBridgeImageEngineUsesEmbedded` (fake upstream at `bridgeBase`: request path `/bridge/v1/images/generations`, header `Authorization: Bearer <key>`), `TestBridgeImageEngineEditedBase` (stored base `http://127.0.0.1:9999` → request goes there with no Authorization header), update `TestBuiltins` for `BaseURL == ""`.
- [ ] **Step 2:** Run `go test ./internal/server ./internal/tools/image -run 'BridgeImage|Builtins' -v`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run `go test ./...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(image): Gemini Bridge engine uses the embedded bridge`.

### Task 12: Docs and the real-account check

**Files:**
- Modify: `README.md` (credit gsb under MIT, the new agent, the Google accounts section), `internal/gembridge/UPSTREAM.md`
- Possibly modify: `internal/gembridge/gemini/media_download.go` or `internal/gembridge/server/media.go` (image download fix)

**Interfaces:**
- Consumes: everything above.

- [ ] **Step 1:** Write the README section (what the agent is, that Codex must be installed, that accounts are added by signing in on this computer, that quota pauses resume by themselves, the gsb credit with link and licence).
- [ ] **Step 2:** Build (`npm run build` in `web`, then `go build -o <scratchpad>/openace ./cmd/openace`; `git checkout web/dist/.gitkeep`). Start it with temp `OPENACE_HOME` and `CODEX_HOME`. Open the Agents page in the browser pane.
- [ ] **Step 3:** Ask the owner to add their Google account through **Add account** (they sign in themselves). Check: the row shows email, status Ready, quota lines, models; `<home>/gemini-bridge/*.json` starts with `OASEAL1`; `GET /api/bridge/accounts` has no cookie text.
- [ ] **Step 4:** Create a Gemini (bridge) profile with a model the account lists, a Carousel team using it for every role, run one production. Expected: every stage done; slides rendered.
- [ ] **Step 5:** Ask for a model the account does not list (the owner said carbon is not on theirs) with a profile and confirm the start error from Task 8.
- [ ] **Step 6:** Image download: run `openace image` through the `gemini-bridge` engine. If it fails with the spike's 502, find the cause in the copied download code, write a regression test with a fake upstream that reproduces it, fix, note it in `UPSTREAM.md`. If the cause is upstream-side and not fixable here, make the engine's error read "The Gemini bridge made the image but could not download it." (with a test) and note it.
- [ ] **Step 7:** Stop the server, delete the temp homes (they hold the owner's cookies) and the built binary.
- [ ] **Step 8:** Run `go vet ./... && go test ./... && cd web && npx tsc -b && npx vitest run`. Expected: PASS.
- [ ] **Step 9:** Commit `docs: Gemini bridge agent and gsb credit` (plus `fix(gembridge): ...` if step 6 changed code).
