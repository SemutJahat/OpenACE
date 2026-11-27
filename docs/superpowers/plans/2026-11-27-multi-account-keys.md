# Multiple Accounts per Service Key Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Several labelled Gemini and OpenAI keys per provider, with ordered failover and per-use resting when a provider says an account hit its limit.

**Architecture:** Keys move from `credentials` to a new `credential_accounts` table (migration). A small in-memory pool in `internal/server` tracks rests per (account, use). `Server.WithAccount(ctx, provider, use, call)` runs a provider call with the first usable account and retries on an account fault. Provider error types report the fault through a tiny `internal/tools/apifault` package. The Service keys tab lists accounts and their status.

**Tech Stack:** Go (`net/http`, SQLite via the existing store, `httptest`), React + TypeScript (vitest).

**Spec:** `docs/superpowers/specs/2026-11-27-multi-account-keys-design.md`

## Global Constraints

- Branch `semutjahat/multi-account-keys`, stacked on project C (PR #22). Rebase on `main` after C merges.
- Providers: `gemini`, `openai` only. Uses: `image`, `tts`, `stt`.
- One new migration appended at the end of `migrations` in `internal/store/store.go`; existing migrations untouched.
- No new dependencies. New text in English.
- No key value, or any part of it, in the UI, events, logs, prompts or error messages.
- `Server.Credential(ctx, provider) (string, error)` keeps its signature (sibling `rea-visual` uses it).
- Failover happens only on account faults: rate limit, quota, refused key. Never on a 400 bad request, 5xx, timeout or network error.
- Rests: rate limit 1 minute; quota 1 hour; refused until the key is replaced, the account deleted, or a restart.
- Copy (exact):
  - one account resting: `the gemini account is resting after hitting its limit; it is free again in 42s`
  - several resting: `all 3 gemini accounts are resting after hitting their limit; the next is free in 42s`
  - one refused: `the gemini key was refused; replace it on the Agents page`
  - several refused: `every gemini key was refused; replace them on the Agents page`
  - label: `label must be 1 to 60 characters`, `an account with this label already exists`
  - `unknown account`, `the order must list every account exactly once`
  - Gemini help line: `Extra Gemini keys only add capacity if they come from different Google Cloud projects.`
- Wait format: under a minute `42s`; otherwise whole minutes rounded up, `3m`.
- Commit locally per task; push or PR only when the owner asks. Never stage `.claude/`, `web/tsconfig.tsbuildinfo`, `.DS_Store`.

## Review Focus

1. A single account that hits a 429: the agent still gets the provider's own error, as today. The "resting" copy appears only when a call starts with every account already resting.
2. A 403 from Gemini that names a daily quota is a quota rest, not "refused": the key keeps working tomorrow without being replaced.
3. Replacing a refused key (PATCH value, or PUT on the old route) makes the account usable at once.
4. The call's timeout covers every attempt together; a cancelled task stops failover.
5. Deleting or reordering accounts while a call runs never sends a deleted key and never panics.

---

### Task 1: Account faults from provider errors

**Files:**
- Create: `internal/tools/apifault/apifault.go`, `apifault_test.go`
- Modify: `internal/tools/stt/transcribe.go` (`APIError` gets a private scrubbed `detail`), `internal/tools/tts/errors.go` + `gemini.go` (`APIError` gets `Reason`, `detail`), `internal/tools/image/engine.go` (`apiError` returns a new `*APIError`)
- Test: the provider packages' existing test files.

**Interfaces — Produces:**
- `package apifault`: `type Kind string`; `const None Kind = ""; Rate Kind = "rate"; Quota Kind = "quota"; Refused Kind = "refused"`; `func Classify(status int, reason, message string) Kind`; `type Faulter interface{ AccountFault() Kind }`.
- Classify rules, in order:
  - reason `API_KEY_INVALID`, or a 400 whose message contains "api key not valid": Refused.
  - status 429 or 403 whose reason or message mentions a daily or billing quota (case-insensitive `perday`, `per day`, `per_day`, `insufficient_quota`, `exceeded your current quota`): Quota.
  - status 429: Rate.
  - status 401 or 403: Refused.
  - anything else: None.
- `stt.APIError`, `tts.APIError`, and new `image.APIError{Status int; Reason string}` implement `AccountFault()`. `image.APIError` unwraps to `ProviderError{msg}`, so `imageError` keeps working. Messages unchanged; `detail` (scrubbed of the key) is used only for classifying.

- [ ] **Step 1:** `TestClassify` (table over every rule above plus 400 plain, 500, 404 → None). In each provider package, one test: a 429 with a `PerDay` quota violation → `Quota`; a 429 plain → `Rate`; a 401 → `Refused`; a 500 → `None`; for image, `errors.As(err, &ProviderError{})` still true and the message is unchanged.
- [ ] **Step 2:** `go test ./internal/tools/...` → FAIL (missing package/methods).
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test ./internal/tools/...` → PASS.
- [ ] **Step 5:** Commit `feat(tools): provider errors report account faults`.

### Task 2: Accounts in the store, plus the migration

**Files:**
- Create: `internal/store/accounts.go`, `accounts_test.go`
- Modify: `internal/store/store.go` (migration), `internal/store/upgrade_test.go`

**Interfaces — Produces:**
- `type CredentialAccount struct{ ID, Provider, Label string; Position int; CreatedAt, UpdatedAt time.Time }` (never a value).
- `type AccountKey struct{ ID string; Sealed []byte }`.
- `ErrLabelTaken`, `ErrBadOrder` (sentinels).
- `ListAccounts(ctx, provider) ([]CredentialAccount, error)` in position order.
- `AccountKeys(ctx, provider) ([]AccountKey, error)` in position order.
- `CreateAccount(ctx, provider, label string, sealed []byte) (CredentialAccount, error)`: appended last; `ErrLabelTaken` (case-insensitive).
- `UpdateAccount(ctx, provider, id string, label *string, sealed []byte) error`: nil label / nil sealed leave that part; `ErrNotFound`, `ErrLabelTaken`.
- `DeleteAccount(ctx, provider, id) error`: `ErrNotFound`; positions renumbered 0..n-1.
- `ReorderAccounts(ctx, provider string, ids []string) error`: `ErrBadOrder` unless ids are exactly the provider's ids.
- `DeleteAccounts(ctx, provider) error`.
- `ReplaceFirstAccount(ctx, provider string, sealed []byte) (id string, err error)`: replaces the first account's value, or creates `Default` when there is none.
- Migration (appended last):
  ```sql
  CREATE TABLE credential_accounts (id TEXT PRIMARY KEY, provider TEXT NOT NULL, label TEXT NOT NULL,
    value BLOB NOT NULL, position INTEGER NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
  CREATE INDEX credential_accounts_provider ON credential_accounts(provider, position);
  INSERT INTO credential_accounts (id, provider, label, value, position, created_at, updated_at)
    SELECT lower(hex(randomblob(8))), provider, 'Default', value, 0, updated_at, updated_at
    FROM credentials WHERE provider IN ('gemini', 'openai');
  DELETE FROM credentials WHERE provider IN ('gemini', 'openai');
  ```

- [ ] **Step 1:** Tests: `TestAccountsCreateListOrder`, `TestAccountLabelUniqueIgnoringCase`, `TestUpdateAccountPartial`, `TestDeleteAccountRenumbers`, `TestReorderAccountsExactSet` (missing, extra, duplicate, other provider's id → `ErrBadOrder`), `TestReplaceFirstAccount` (creates `Default`, then replaces only the first). Migration `TestUpgradeMovesKeysToAccounts`: old `gemini`, `openai`, `youtube-token` rows → two `Default` accounts with byte-identical values and the old time; `youtube-token` stays in `credentials`. Bump the `user_version` check.
- [ ] **Step 2:** `go test ./internal/store/` → FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test ./internal/store/` → PASS.
- [ ] **Step 5:** Commit `feat(store): several accounts per service key`.

### Task 3: Account pool, `WithAccount`, `Credential`, and the API

**Files:**
- Create: `internal/server/accounts.go`, `accounts_test.go`, `accounts_api_test.go`
- Modify: `internal/server/credentials_api.go` (`Credential`, list/put/delete on accounts, new handlers), `internal/server/server.go` (pool field, routes), `internal/server/setup_api.go` (keys ready = a gemini account exists), tests that seed keys through `PutCredential`.

**Interfaces — Produces:**
- `const useImage, useTTS, useSTT = "image", "tts", "stt"`.
- `accountPool` with `now func() time.Time` (tests replace it), guarded by a mutex: rests per (account id, use) `{kind apifault.Kind; until time.Time /* zero for refused */; message string}`, and last used per account. `forget(id)` clears an account's rests.
- `func (s *Server) WithAccount(ctx context.Context, provider, use string, call func(key string) error) error`:
  - no accounts → `noCredentialError` (`errors.Is(err, ErrNoCredential)`).
  - skips accounts resting or refused for `use`; none usable before any call → the exact resting/refused copy as a plain error.
  - calls in order. Success: record last used and return nil. An `apifault.Faulter` with a kind other than None: rest that account for `use` with `err.Error()` as message, try the next. When no next account is usable, return that last fault error unchanged. Any other error, or `ctx` done: return it at once.
  - a key that cannot be opened is an error, not a fault.
- `Credential(ctx, provider)`: the first account with no rest for any use, else the first account; no accounts → `noCredentialError`.
- `GET /api/credentials`: per provider `{provider, set, updatedAt, accounts: [{id, label, position, updatedAt, lastUsedAt?, rests: [{use, kind, until?, message}]}]}`. Expired rests are not listed.
- `PUT /api/credentials/{provider}` → `ReplaceFirstAccount` and `forget` it. `DELETE /api/credentials/{provider}` → `DeleteAccounts`.
- `POST /api/credentials/{provider}/accounts {label, value}` → 201 with the account (no value). `PATCH .../accounts/{id} {label?, value?}` → 204; a value forgets the rests. `DELETE .../accounts/{id}` → 204 and forget. `PUT /api/credentials/{provider}/order {ids}` → 204.
- Every error uses the copy in Global Constraints; 503 without Secrets as today.

- [ ] **Step 1:** Tests in `accounts_test.go` with a fake call (no HTTP): failover on Rate (first rested ~1 minute, second used); Quota rests 1 hour (advance `now`); Refused is per use (refused for image, still tried for tts); no failover on a None error (one call, error returned); single account 429 returns the provider error itself; all resting → exact copy with `42s` / `3m` and no call; all refused → exact copy; `ctx` cancelled stops; `forget` clears; `Credential` skips a resting first account. API tests: add, duplicate label 400, bad label 400, relabel, replace clears a refused rest, reorder (bad set 400), delete, old PUT/DELETE compatibility, `GET` never contains any key and shows a rest with `until`; setup status ready with an account.
- [ ] **Step 2:** `go test ./internal/server/ -run 'Account|Credential|Setup'` → FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Same command → PASS; then `go test ./internal/server/` → PASS.
- [ ] **Step 5:** Commit `feat(server): account pool with ordered failover and resting`.

### Task 4: Provider calls go through `WithAccount`

**Files:**
- Modify: `internal/server/tools_image.go`, `tools_tts_gemini.go`, `tools_transcribe.go`, `tools_fetch.go`
- Test: `internal/server/accounts_failover_test.go` (new); existing tool tests stay green.

**Interfaces — Consumes:** Task 3 `WithAccount`, `useImage/useTTS/useSTT`. **Produces:**
- `imageEngine(ctx, e)` is split: `imageKeyProvider(e store.ImageEngine) string` ("gemini"; "openai" when `openAIKeyAllowed` for its base; else "") and `imageEngineWith(e, key) (image.Engine, time.Duration, error)`. Generation runs inside `WithAccount` when the provider is not "". OpenAI with no account calls with an empty key, as today. Gemini with no account stays a 400 checked before any output work.
- `runTTSGemini`: `Speak` inside `WithAccount(gctx, "gemini", useTTS, …)`; `transcribeWAV(ctx, model, lang, wav)` (no key) runs `Transcribe` inside `WithAccount(…, useSTT, …)`, mapping errors after.
- `transcribeFetched` and `transcribeInto` take no key; `Transcribe` runs inside `WithAccount(…, useSTT, …)`. The up-front "key not set" checks keep their copy.

- [ ] **Step 1:** Failover tests with a fake Gemini that answers by `x-goog-api-key` (key A → 429, key B → OK): image (`openace image` writes one file; A rests for `image`), Gemini TTS speak and its transcription (A refused for `tts` is still used for `stt`), `transcribe`, and fetch without captions. One test: key A → 400 bad request → no call with B, error returned.
- [ ] **Step 2:** `go test ./internal/server/ -run Failover` → FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go vet ./... && go test ./...` → PASS.
- [ ] **Step 5:** Commit `feat(server): image, voice and transcription fail over between accounts`.

### Task 5: Service keys tab lists accounts

**Files:**
- Create: `web/src/components/ServiceKeys.tsx`, `web/src/accounts.ts`, `web/src/accounts.test.ts`
- Modify: `web/src/api.ts` (types, `parseCredentials`, account calls), `web/src/api.test.ts`, `web/src/components/ToolSettings.tsx` (old `Credentials` replaced by a re-export from `ServiceKeys.tsx`)

**Interfaces — Produces:**
- `api.ts`: `CredentialRest {use: string; kind: "rate"|"quota"|"refused"; until: string; message: string}`, `CredentialAccount {id, label, position, updatedAt, lastUsedAt, rests}`, `CredentialStatus` gains `accounts: CredentialAccount[]`; `addAccount(provider, label, value)`, `updateAccount(provider, id, {label?, value?})`, `deleteAccount(provider, id)`, `reorderAccounts(provider, ids)`. `parseCredentials` keeps only known fields (never a value).
- `accounts.ts`: `restLine(r: CredentialRest, fmt: (iso: string) => string): string` → `Images: resting until 14:05 (rate limit)` / `Voice: resting until 15:00 (quota)` / `Speech-to-text: refused`; uses `image`→Images, `tts`→Voice, `stt`→Speech-to-text. `moveId(ids: string[], id: string, delta: -1|1): string[]` (no-op at the ends).
- UI: per provider, accounts in order with Ready or one line per rest (message below in muted text), Used time, up/down, Rename (inline input), Replace key (password input), Delete (ConfirmDialog, destructive). An add row: label + password key + `Add account`. The Gemini help line from Global Constraints. Values cleared from inputs after sending.

- [ ] **Step 1:** Tests: `parseCredentials` with accounts and rests drops a `value` anywhere; `restLine` cases; `moveId` cases.
- [ ] **Step 2:** `cd web && npx vitest run src/accounts.test.ts src/api.test.ts` → FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `cd web && npx tsc -b && npx vitest run` → PASS.
- [ ] **Step 5:** Commit `feat(web): several accounts per service key`.

### Task 6: Docs, notes, full verification and browser check

- [ ] **Step 1:** README Agents-page table: Service keys row says several labelled accounts per provider with failover; one paragraph on resting and the Gemini project caveat.
- [ ] **Step 2:** Note in the shared notes folder for `rea-visual`: `WithAccount` exists and how to use it.
- [ ] **Step 3:** `go vet ./... && go test ./...`; `cd web && npx tsc -b && npx vitest run`; `npm run build && git checkout web/dist/.gitkeep`.
- [ ] **Step 4:** Browser check with a temporary short `OPENACE_HOME`: add two Gemini accounts, rename, reorder, replace, delete with confirmation; the old Setup Keys step still saves a key (becomes the first account).
- [ ] **Step 5:** Commit `docs: several accounts per service key`.
