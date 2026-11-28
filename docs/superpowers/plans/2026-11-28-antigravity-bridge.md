# Antigravity Bridge Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the embedded gsb bridge (`internal/gembridge`) with a new embedded bridge, `internal/agbridge`. Codex stays the hands; the brain becomes Google's Antigravity / Cloud Code backend, with several OAuth Google accounts and automatic failover.

**Architecture:** `internal/agbridge` serves `/bridge/v1/responses` and `/bridge/v1/images/generations` behind the per-start key. It translates Codex's Responses API to `v1internal:streamGenerateContent` with native function calls, and keeps a pool of sealed OAuth accounts with per-(account, model) cooldowns and quota readings. The server's `Bridge` interface keeps its shape, except that the cookie sign-in methods become OAuth sign-in methods. The pipeline, agent preset and image engine wiring are reused.

**Tech Stack:** Go 1.x standard library (net/http, crypto, encoding/json), SQLite store (unchanged), React + TypeScript + vitest (web).

**Spec:** `docs/superpowers/specs/2026-11-28-antigravity-bridge-design.md`

**Protocol facts:** these two files are in this plan's git-ignored workspace, `.superpowers/sdd/2026-11-28-antigravity-bridge/`. Every implementer reads the sections their task names.
- `antigravity-protocol.md`: Cloud Code facts from Cartethyia.
- `responses-front.md`: what Codex sends and needs.

## Global Constraints

**Licensing and secrets**
- **Never copy code from Cartethyia** (GPL-3.0). The notes hold facts only; write original Go.
- gsb (`internal/gembridge`, MIT) may be read, and small pieces adapted, until Task 8 deletes it. An adapted piece gets a comment crediting "gemini-stealth-bridge (MIT)".
- The OAuth client secret (notes §1) must never appear as one literal in any committed file, docs included, because GitHub secret scanning blocks it. In code, build it at init from at least two string pieces. Tests use fake values only.
- Tokens: refresh tokens, access tokens and the bridge key never appear in any HTTP response body (other than Google's own), event, log line, error string or file outside the sealed account files. Every error a bridge method returns, and every log line, carries fixed text.

**Dependencies and storage**
- No new Go or npm dependencies.
- No new migrations. The `bridge_accounts (id, label, position)` table is reused as is.
- Tests never touch the network. Fake Google with `httptest`, and point the bridge at the fakes through unexported fields of `Options` set from in-package tests.
- Manual checks use `OPENACE_HOME=$(mktemp -d /tmp/oa.XXXX)` and `CODEX_HOME=$(mktemp -d /tmp/cx.XXXX)`, never `~/.openace` or `~/.codex`.

**Text and naming**
- User-facing text is in English.
- The agent preset id stays `gemini-bridge`; its display name becomes `Antigravity (bridge)`.
- The image engine id stays `gemini-bridge`; its built-in name becomes `Antigravity bridge (local)`.
- Bridge home: `<OPENACE_HOME>/antigravity-bridge/`. Account files: `accounts/<id>.json`, mode 0600, sealed. The folder is created with mode 0700.
- Account id: the first 16 hex characters of `sha256(strings.ToLower(strings.TrimSpace(email)))`.

**OAuth (notes §1)**
- Authorize URL `https://accounts.google.com/o/oauth2/v2/auth`; token URL `https://oauth2.googleapis.com/token`; userinfo `https://www.googleapis.com/oauth2/v1/userinfo?alt=json`.
- Redirect exactly `http://127.0.0.1:51121/oauth-callback`. Six scopes, including `https://www.googleapis.com/auth/aicode`.
- Authorize params: `access_type=offline`, `prompt=consent`, `code_challenge_method=S256`.
- Refresh 5 minutes before expiry. Missing `expires_in` means 3600 s.
- Sign-in limit: 5 minutes. One sign-in at a time.

**Cloud Code (notes §2–§14)**
- Hosts: production `https://daily-cloudcode-pa.googleapis.com`, sandbox `https://daily-cloudcode-pa.sandbox.googleapis.com`. A 429 or 5xx is retried once on sandbox; auth and other 4xx are not.
- User-Agent: `antigravity/hub/<version> (aidev_client; os_type=<darwin|linux|windows>; arch=<arm64|amd64>; cl=963137146)`. The version is pinned at `2.32.1`. It is upgraded from the auto-updater manifest (notes §4) at start and every 24 h, only to a newer semver. A failure keeps the current value.
- Quota calls also send `x-client-name: antigravity` and `x-client-version: <version>`.
- Client metadata: `{"ideName":"antigravity","ideType":"ANTIGRAVITY","ideVersion":"<version>"}`.

**Limits and timeouts**
- At most 8 upstream attempts per request. Backoff between account switches: full jitter, base 100 ms, cap 2 s.
- Empty-stream replay: at most 2 per host.
- SSE event cap: 4 MiB for text, 32 MiB for images.
- Model and quota refresh: every 30 minutes, and on `Refresh`.

**Responses errors**
- Before the stream starts: HTTP status plus `{"error":{"type","code","message"}}`.
- "All accounts out": 429 with `type` and `code` = `usage_limit_reached` and `resets_at` (unix seconds), and **no** `Retry-After`.
- After the stream started: `response.failed` with `response.error.code` set to `insufficient_quota` (all out), `rate_limit_exceeded`, `context_length_exceeded` or `server_error`.
- Never a bare top-level `error` SSE event.

**Images**
- Default image model when the request's `model` is empty: `gemini-4-neon`.

**Done**
- `go vet ./...`, `go test ./...`, `cd web && npx tsc -b` and `cd web && npx vitest run` all pass.
- Commits are conventional, in English, and end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Never stage `.DS_Store`, `.claude/`, `web/tsconfig.tsbuildinfo`, `.superpowers/` or `web/dist/*`.

## Review Focus

1. **Upstream fails after text was already streamed to Codex.** The response must end with `response.failed`. It must never switch accounts silently and send the text twice. Owner: Task 6, test `TestResponsesFailsAfterFirstByte`.
2. **Every account excluded, with different reset times.** `WaitUntil` returns the earliest, and the 429 body's `resets_at` is the same instant. Owners: Task 4 `TestWaitUntilEarliestReset` and Task 6 `TestResponsesAllOut429`.
3. **Two requests arrive at once on an access token that is about to expire.** Exactly one refresh call reaches Google. Owner: Task 4, `TestAccessTokenSingleRefresh`.
4. **Codex history with odd tool traffic** gives valid Gemini contents. Cases: array outputs with images, outputs that are not JSON, a call with no output (an interrupted turn: give it the response `{"content":"(no output)"}`), and empty messages. Owner: Task 5, `TestTranslateOddHistory`.
5. **Port 51121 already in use**, for example by agy's own login. `StartLogin` still succeeds with `Listening:false`, and the pasted address completes the sign-in. Owner: Task 3, `TestLoginPortBusyPaste`.

---

### Task 1: Package skeleton, sealed account files, model table

**Files:**
- Create: `internal/agbridge/bridge.go`, `internal/agbridge/store.go`, `internal/agbridge/models.go`
- Test: `internal/agbridge/bridge_test.go`, `internal/agbridge/store_test.go`, `internal/agbridge/models_test.go`

**Interfaces:**
- Produces:
  - `type Sealer interface { Seal([]byte) ([]byte, error); Open([]byte) ([]byte, error) }`. `*secrets.Box` satisfies it.
  - `type Options struct { Home string; Sealer Sealer; Order []string; /* unexported test hooks added by later tasks */ }`
  - `func Start(ctx context.Context, o Options) (*Bridge, error)`, `(*Bridge) Close()`, `(*Bridge) Key() string`, `(*Bridge) Handler() http.Handler`
  - Status constants: `StatusReady = "ready"`, `StatusResting = "resting"`, `StatusNeedsSignIn = "needs_sign_in"`, `StatusBlocked = "blocked"`.
  - `type Quota struct{ Label string; Remaining, Total int; ResetAt time.Time }`
  - `type Account struct{ ID, Email, Status, Reason string; Models []string; Quota []Quota; LastUsed *time.Time }`
  - `type Model struct{ ID, Label string; ContextWindow int }`
  - `var ErrUnknownAccount = errors.New("unknown account")`
  - `accountID(email string) string`
  - `type accountFile struct{ Email, RefreshToken, Project, Tier string; Created time.Time }` (JSON field names are free)
  - `(*Bridge) saveAccount(f accountFile) (id string, err error)`, `(*Bridge) loadAccounts() (map[string]accountFile, error)`, `(*Bridge) removeAccountFile(id string) error`
  - In `models.go`:
    - `wireModel(logical string) string`, `logicalModel(wire string) string`
    - `type family int` with `familyGemini`, `familyClaude` (Claude and GPT share one pool); `modelFamily(id string) family`
    - `isClaude(id) bool`, `geminiThreePlus(id) bool`, `imageOnly(id) bool`
    - `outputCap(wire string) int` (0 = unknown), `modelEnum(wire string) string`, `thinkingBudget(logical string) int`
  - `Handler()` routes `POST /bridge/v1/responses` → `b.handleResponses`, and `POST /bridge/v1/images/generations` → `b.handleImages`. In this task both are stubs answering 501 `{"error":{"type":"server_error","code":"not_implemented","message":"not implemented"}}`. Every other path answers 404.

- [ ] **Step 1: Write the failing tests**
  - `TestHandlerNeedsKey`: no `Authorization` → 401 with body `{"error":{"message":"missing or invalid bridge key"}}`. A wrong key → 401. The right key on `POST /bridge/v1/responses` → 501. A path outside `/bridge/v1/` → 404.
  - `TestKeyIsRandomPerStart`: two `Start` calls give different 64-hex keys.
  - `TestStartCreatesHome`: `Home` is created with mode 0700, and `accounts/` exists.
  - `TestAccountFileSealedRoundTrip`: with a fake sealer that prefixes `SEALED:`:
    - `saveAccount` writes `accounts/<accountID(email)>.json` with mode 0600;
    - the raw file bytes do not contain the refresh token;
    - `loadAccounts` returns the same fields.
  - `TestUnsealedFileRefused`: a plain JSON file in `accounts/`, with a sealer set, is skipped, not loaded.
  - `TestAccountIDStable`: `accountID(" A@x.com ") == accountID("a@x.com")`, and the result is 16 hex characters.
  - `TestWireModelMapping`:
    - `wireModel("gemini-4-neon") == "gemini-4-neon-high"`
    - `wireModel("gemini-4-carbon") == "gemini-4-carbon-medium"`
    - `wireModel("claude-opus-4-6") == "claude-opus-4-6-thinking"`
    - `wireModel("gemini-3.1-pro") == "gemini-pro-agent"`
    - `wireModel("gemini-4-neon-low") == "gemini-4-neon-low"`
    - `logicalModel("gemini-4-neon-high") == "gemini-4-neon"`
    - `logicalModel("gemini-pro-agent") == "gemini-3.1-pro"`
    - The full default-tier table is notes §11.
  - `TestModelFamily`:
    - `gemini-`, `gemini_` and `tab_` ids are Gemini; `claude-*` and `gpt-oss-120b` are Claude.
    - `geminiThreePlus("gemini-3-flash")` is true; `geminiThreePlus("gemini-2.5-flash")` is false; `geminiThreePlus("gemini-4-neon")` is true.
    - `imageOnly("gemini-3.1-flash-image")` is true.
  - `TestThinkingBudget`: `-low` 1000, `-medium` 4000, `-high` 10000, no suffix 10000, an id containing `3.1-pro` 10001; `gpt-oss-120b` gives 0 (no thinking).
  - `TestOutputCap`:
    - `outputCap("claude-sonnet-4-6") == 64000`
    - `outputCap("gemini-4-neon-high") == 262144`
    - `outputCap("gpt-oss-120b-medium") == 32768`
    - an unknown id gives 0.

- [ ] **Step 2: Run them and watch them fail.** Run `go test ./internal/agbridge/`. Expected: FAIL (the package does not exist).
- [ ] **Step 3: Implement** `bridge.go`, `store.go` and `models.go` to the Interfaces above. Write files to a temp name, then rename. Key: 32 bytes from `crypto/rand`, hex. Compare the key with `crypto/subtle.ConstantTimeCompare`.
- [ ] **Step 4: Run the tests.** Run `go test ./internal/agbridge/ && go vet ./internal/agbridge/`. Expected: PASS.
- [ ] **Step 5: Commit** with the message `feat(agbridge): package skeleton, sealed account files and model table`.

### Task 2: Cloud Code client, SSE reader, error classification

**Files:**
- Create: `internal/agbridge/cloudcode.go`, `internal/agbridge/sse.go`, `internal/agbridge/errors.go`
- Test: `internal/agbridge/cloudcode_test.go`, `internal/agbridge/sse_test.go`, `internal/agbridge/errors_test.go`

**Interfaces:**
- Consumes: Task 1 `Options`, `modelFamily`.
- Produces:
  - `type cloudClient struct{ hc *http.Client; base, sandbox string; manifestURL string; pollEvery time.Duration; /* version state */ }`. Built in `Start` from `Options`. The test hook fields on `Options` are `cloudBase`, `cloudSandbox`, `manifestURL`, `httpClient` and `pollEvery`.
  - `(*cloudClient) userAgent() string`, `(*cloudClient) version() string`, `(*cloudClient) refreshVersion(ctx)`.
  - `(*cloudClient) discoverProject(ctx, token string) (project, tier string, err error)`. This is the full algorithm in notes §2: `loadCodeAssist`, the re-call rule, the eligibility check, `onboardUser` with polling (poll `GET {base}/v1internal/<name>`), and a 30 s deadline.
  - `type remoteModel struct{ ID, Label string; ContextWindow, MaxOutput int; Internal bool; Quota []windowQuota }`
  - `type windowQuota struct{ Label string; Remaining float64 /* 0..1, -1 unknown */; ResetAt time.Time }`
  - `(*cloudClient) fetchModels(ctx, token, project string) ([]remoteModel, error)`. Wire ids keep their tiers here; the deny-list (`chat_20706`, `chat_23310`, `gemini-2.5-pro`) and `isInternal` entries are dropped.
  - `type quotaGroup struct{ Family family; Windows []windowQuota }`
  - `(*cloudClient) quotaSummary(ctx, token, project string) ([]quotaGroup, error)`. It reads notes §13 and labels each window `"<Gemini|Claude & GPT> · <5h|daily|weekly>"`.
  - `(*cloudClient) stream(ctx, token string, body []byte, accept string) (*http.Response, error)`.
    - It posts to `{base}/v1internal:streamGenerateContent?alt=sse`.
    - On a 429 or 5xx it retries once on the sandbox host.
    - On a non-2xx it returns `*upstreamError`.
  - `type chunk struct{ Parts []part; FinishReason string; Usage *usage; ResponseID string; Err *upstreamError }`
  - `type part struct{ Text string; Thought bool; Signature string; Call *functionCall; Inline *inlineData }`
  - `type functionCall struct{ ID, Name string; Args map[string]any }`; `type inlineData struct{ Mime, Data string }`
  - `type usage struct{ Prompt, Candidates, Thoughts, Cached, Total int }`
  - `readChunks(r io.Reader, maxEvent int, fn func(chunk) error) error`. It unwraps `response`, stops on `[DONE]`, turns an in-stream `error` object into `chunk.Err`, and returns an error on malformed JSON.
  - `type upstreamError struct{ Status int; Code, Reason, Message, ValidationURL, Model string; Reset time.Duration }`, which implements `error`. `Error()` returns `"cloud code: <status> <code>"` only, never the body.
  - `type errClass int`: `classQuota, classRateLimit, classBareLimit, classCapacity, classTransient, classLicense, classAuth, classVerify, classInvalid, classContextLength, classOther`
  - `classify(err error) (errClass, time.Duration)`. This follows the rules in notes §12 and the spec's cooldown table:
    - The reset is the maximum of every stated delay (`quotaResetDelay`, `quotaResetTimeStamp`, `RetryInfo.retryDelay`, the message prose, `retry-after*` headers), capped at 24 h.
    - A 429 with no usable delay (under 30 s, or none) gives `classBareLimit`.
    - A 429 with reason `QUOTA_EXHAUSTED`, or quota wording, gives `classQuota`; otherwise `classRateLimit`.
    - "valid license" gives `classLicense`. `VALIDATION_REQUIRED` gives `classVerify`. A 401, or an `UNAUTHENTICATED` 403 that has no other wording, gives `classAuth`.
    - Capacity wording, 503 or 529 gives `classCapacity`. Other 5xx, and net timeouts, give `classTransient`.
    - A 400 mentioning token count or context length gives `classContextLength`. Any other 400 gives `classInvalid`.

- [ ] **Step 1: Write the failing tests**
  - `TestUserAgentFormat`: matches `^antigravity/hub/2\.32\.1 \(aidev_client; os_type=(darwin|linux|windows); arch=(arm64|amd64); cl=963137146\)$` before any refresh.
  - `TestRefreshVersionNewerOnly`: the fake manifest says `version: 2.40.0` → the version becomes 2.40.0. A manifest saying `version: 2.10.0`, or a 500, leaves it unchanged.
  - `TestDiscoverProjectExisting`:
    - `loadCodeAssist` returns `{"cloudaicompanionProject":{"id":"p-1"},"currentTier":{"id":"free-tier"},"allowedTiers":[{"id":"free-tier"}]}`. The result is `p-1`.
    - The request headers carry Bearer and the UA.
    - The body has `metadata.ideType == "ANTIGRAVITY"`.
  - `TestDiscoverProjectOnboards`: no `currentTier` → `onboardUser` with `tierId:"free-tier"` → `{done:false,name:"operations/x"}` → `GET /v1internal/operations/x` → `{done:true}` → `loadCodeAssist` again gives the project.
  - `TestDiscoverProjectIneligible`: `ineligibleTiers:[{tierId:"free-tier",reasonMessage:"Not available in your country"}]`. The error text contains that message.
  - `TestFetchModelsParses`:
    - The models object is keyed by wire id, with `displayName`, `maxTokens`, `maxOutputTokens`, `isInternal`, and `quotaInfo{remainingFraction,resetTime}`.
    - The deny-list and internal entries are dropped.
    - A `resetTime` with no `remainingFraction` gives `Remaining == 0`.
  - `TestQuotaSummaryParses`:
    - Two groups ("Gemini models", "Claude and GPT models") with buckets `5h`/`weekly` give families Gemini and Claude, labels `Gemini · 5h` and `Claude & GPT · weekly`, the remaining fraction, and the reset time.
    - The `x-client-name: antigravity` header is checked.
  - `TestStreamFailsOverToSandbox`: the production fake answers 429 and the sandbox fake answers 200 → the response comes from the sandbox. A 400 on production → no sandbox call, `*upstreamError` with Status 400.
  - `TestReadChunksWrapped`:
    - The stream holds 3 events: `{"response":{candidates:[{content:{parts:[{text:"Hel"}]}}]}}`; then `{"response":{...parts:[{text:"lo"},{functionCall:{name:"exec",args:{"a":1}}}],finishReason:"STOP"}],usageMetadata:{promptTokenCount:5,candidatesTokenCount:3,thoughtsTokenCount:2,totalTokenCount:10}}}`; then `data: [DONE]`.
    - This gives the text in order, one call with args `{"a":1}`, finish `STOP`, and usage `{5,3,2,0,10}`.
  - `TestReadChunksBareAndErrorFrame`: a bare (unwrapped) candidates object parses. A `{"error":{"code":429,...}}` frame gives `chunk.Err.Status == 429`. A malformed line returns an error.
  - `TestReadChunksSignatureAndInline`: a thought part with `thoughtSignature`, a `functionCall` part with a sibling `thoughtSignature`, and an `inlineData` part all come through.
  - `TestClassify` (table-driven):
    - The captured body in notes §12 (QUOTA_EXHAUSTED, 165h…) gives `classQuota` with a 24 h reset (capped).
    - `RESOURCE_EXHAUSTED` "Resource has been exhausted (e.g. check quota)." with no details gives `classBareLimit` and 0.
    - A 429 with `RetryInfo.retryDelay:"45s"` and no quota wording gives `classRateLimit` and 45 s.
    - A 403 `VALIDATION_REQUIRED` with `validation_url` gives `classVerify`, with `ValidationURL` set.
    - A 403 "You do not have a valid license" gives `classLicense`.
    - A 401 gives `classAuth`. A 503 gives `classCapacity`. A 500 gives `classTransient`.
    - A 400 "input token count exceeds" gives `classContextLength`. A 400 "invalid argument" gives `classInvalid`.
  - `TestUpstreamErrorTextHasNoBody`: an error built from a body containing `secret-token-xyz` → `Error()` does not contain it.
- [ ] **Step 2: Run them and watch them fail.** Run `go test ./internal/agbridge/ -run 'UserAgent|RefreshVersion|Discover|FetchModels|QuotaSummary|Stream|ReadChunks|Classify|UpstreamError'`. Expected: FAIL.
- [ ] **Step 3: Implement** `cloudcode.go`, `sse.go` and `errors.go`. Use a `bufio.Reader`, and fail on an event longer than `maxEvent`. Durations are parsed from Go duration strings and from `"<n>s"`.
- [ ] **Step 4: Run the tests.** Run `go test ./internal/agbridge/ && go vet ./internal/agbridge/`. Expected: PASS.
- [ ] **Step 5: Commit** with the message `feat(agbridge): Cloud Code client, SSE reader and error classes`.

### Task 3: Google OAuth and the sign-in flow

**Files:**
- Create: `internal/agbridge/oauth.go`, `internal/agbridge/login.go`
- Test: `internal/agbridge/oauth_test.go`, `internal/agbridge/login_test.go`

**Interfaces:**
- Consumes:
  - Task 1: `saveAccount`, `accountID`, `ErrUnknownAccount`, `Account`.
  - Task 2: `discoverProject`.
- Produces:
  - Test hooks on `Options`: `authURL`, `tokenURL`, `userinfoURL`, `callbackAddr` (default `127.0.0.1:51121`), `openBrowser func(string) error` (by default `open` on darwin, `xdg-open` on linux, `rundll32 url.dll,FileProtocolHandler` on windows, run with `exec.Command(...).Start()`) and `loginTimeout`.
  - `type tokens struct{ Access, Refresh string; Expiry time.Time }`
  - `(*Bridge) exchangeCode(ctx, code, verifier string) (tokens, error)`, `(*Bridge) refreshTokens(ctx, refresh string) (tokens, error)` (returns `errNeedsSignIn` when Google's error text matches `invalid_grant|invalid_token|unauthorized_client|revoked|refresh_token.*expired`), `(*Bridge) userEmail(ctx, access string) (string, error)`.
  - `type LoginStart struct{ ID, AuthURL string; Listening bool }`
  - `(*Bridge) StartLogin(ctx context.Context, accountID string) (LoginStart, error)`. `accountID` is empty for a new account, or the id for Sign in again.
  - `(*Bridge) SubmitLoginCode(loginID, pasted string) error`. `pasted` is the landing URL, or a bare code.
  - `(*Bridge) WaitLogin(ctx context.Context, loginID string) (Account, error)`
  - `(*Bridge) CancelLogin(loginID string) error`
  - Errors: `ErrLoginBusy`, `ErrUnknownLogin`, `ErrLoginTimeout`, `ErrLoginCancelled`, `ErrStateMismatch`, `ErrLoginRejected` (Google refused the code or denied consent).
  - `type OtherAccountError struct{ Email string }`. `Error()` is `"signed in as another Google account: <email>"`. It is returned by `WaitLogin` on a Sign in again when the email differs.
  - Extension point for Task 4: `WaitLogin` calls `b.addSignedIn(ctx, f accountFile, access tokens) (Account, error)`. In this task it saves the file and returns `Account{ID, Email, Status: StatusReady}`.

Behaviour:
- `StartLogin`:
  - Makes the PKCE verifier (32 random bytes, base64url without padding), the S256 challenge, and a 16-byte random state.
  - Builds the authorize URL with every param in Global Constraints.
  - Tries to listen on `callbackAddr`. If that fails, it sets `Listening:false` and carries on.
  - Calls `openBrowser` (an error there is ignored), starts the timeout, and returns.
- The listener answers only `GET /oauth-callback`:
  - Checks `state`, then takes the `code`, or `error=access_denied`.
  - Answers a small HTML page: "Signed in. You can close this tab and return to OpenACE." or "Sign-in failed. Return to OpenACE and try again."
  - Then closes.
- `WaitLogin` finishes the flow once:
  1. exchange the code;
  2. read the email;
  3. on a Sign in again, check the email against the account's id;
  4. discover the project (a failure is kept in `accountFile.Tier = "setup_failed:<fixed reason>"`, not returned);
  5. `addSignedIn`.

  The listener is always closed at the end.
- A context cancel on `WaitLogin` cancels the login too.

- [ ] **Step 1: Write the failing tests** (fake token, userinfo and Cloud Code servers; `callbackAddr` `127.0.0.1:0` with the real port read back; `openBrowser` records the URL)
  - `TestAuthorizeURLParams`:
    - The URL has `client_id` (the Antigravity id), `redirect_uri=http://127.0.0.1:51121/oauth-callback`, all six scopes, `access_type=offline`, `prompt=consent`, `code_challenge_method=S256`, and a `code_challenge` equal to base64url(sha256(verifier)).
    - The redirect stays 51121 even when the test listener is on another port. Only the listen address is a hook.
  - `TestLoginCallbackHappyPath`:
    - `StartLogin("")`, then a GET to the callback with the right state and `code=c1`. `WaitLogin` returns an Account with the fake email.
    - The token request had `grant_type=authorization_code`, `code=c1`, the verifier and the client secret.
    - The account file exists. `openBrowser` got `AuthURL`.
  - `TestLoginStateMismatch`: a callback with the wrong state gets 400. `WaitLogin` keeps waiting, and a later right callback succeeds.
  - `TestLoginPortBusyPaste` (Review Focus 5): `callbackAddr` is a port already held by a test listener → `Listening == false`. `SubmitLoginCode(id, "http://127.0.0.1:51121/oauth-callback?state=<s>&code=c2")` → `WaitLogin` succeeds. A pasted bare `c3` also works. A pasted URL with the wrong state gives `ErrStateMismatch`.
  - `TestLoginBusy`: a second `StartLogin` while one waits gives `ErrLoginBusy`.
  - `TestLoginTimeoutAndCancel`: `loginTimeout` 50 ms → `ErrLoginTimeout`. `CancelLogin` → `ErrLoginCancelled`. Afterwards the port is free again (listening on it succeeds).
  - `TestSignInAgainOtherEmail`: `StartLogin(idOf("a@x"))` signed in as `b@x` gives `*OtherAccountError{Email:"b@x"}`, and no file is written for b.
  - `TestRefreshTokensRotation`: the response carries a new `refresh_token` → it is returned. Without one, the old one is kept. `expires_in` missing → expiry ≈ now + 3600 s. `{"error":"invalid_grant"}` → `errNeedsSignIn`.
  - `TestLoginErrorsHaveNoTokens`: the fake token server returns 400 with a body containing the code and the refresh token → the error text contains neither.
  - `TestClientSecretNotLiteral`: reads `oauth.go` source and asserts that the full secret string (rebuilt in the test from the same pieces) is not a substring of the file.
- [ ] **Step 2: Run them and watch them fail.** Run `go test ./internal/agbridge/ -run 'Authorize|Login|SignInAgain|RefreshTokens|ClientSecret'`. Expected: FAIL.
- [ ] **Step 3: Implement** `oauth.go` and `login.go`.
- [ ] **Step 4: Run the tests.** Run `go test ./internal/agbridge/ && go vet ./internal/agbridge/`. Expected: PASS.
- [ ] **Step 5: Commit** with the message `feat(agbridge): Google OAuth sign-in with callback and paste fallback`.

### Task 4: Account pool, rotation, quota and statuses

**Files:**
- Create: `internal/agbridge/pool.go`
- Modify: `internal/agbridge/bridge.go` (load accounts at `Start`, start the background refresh, `Close` stops it), `internal/agbridge/login.go` (`addSignedIn` goes through the pool)
- Test: `internal/agbridge/pool_test.go`

**Interfaces:**
- Consumes:
  - Task 1: the file store and model helpers.
  - Task 2: `fetchModels`, `quotaSummary`, `classify`, `errClass`.
  - Task 3: `refreshTokens`, `errNeedsSignIn`.
- Produces (the server and later tasks use these):
  - `(*Bridge) Accounts() []Account`, in `Options.Order`, then any others sorted by email.
  - `(*Bridge) Models() []Model`. This is the union of the logical ids of non-image models over signed-in, not-blocked accounts. The label is Google's `displayName` and `ContextWindow` comes from `maxTokens`; the largest wins when variants differ. Sorted by id.
  - `(*Bridge) WaitUntil(model string) (time.Time, bool)`
  - `(*Bridge) Delete(id string) error`, which returns `ErrUnknownAccount`.
  - `(*Bridge) SetOrder(ids []string)`
  - `(*Bridge) Refresh(ctx context.Context) error`
  - Internal, for Tasks 6 and 7:
    - `type lease struct{ id, token, project string }`
    - `(*Bridge) pick(ctx, model string, tried map[string]bool) (lease, error)`. With nothing usable it returns `*allOutError{Until time.Time}`.
    - `(*Bridge) report(l lease, model string, err error)`. `err == nil` marks a success and sets `LastUsed`.
  - `type allOutError struct{ Model string; Until time.Time }`. `Error()` gives fixed text with the model and the time.
  - The test hook `now func() time.Time` on `Options`.

Rules (spec §4):
- **Exclusion.** An account is excluded for a model when any of these holds:
  - a quota window of that model's family is at 0% (until its reset);
  - that model's own `quotaInfo` is at 0%;
  - an (account, model) cooldown is active.
- **Cooldowns, per (account, model)**, by error class:
  - `classQuota` or `classRateLimit` with a reset: until now + reset.
  - `classBareLimit`: re-read that account's quota, at most once a minute. If a pool is now at 0%, the quota rule applies; otherwise rest 2 minutes.
  - `classCapacity`: 2 minutes.
  - `classTransient`: the whole account, 30 s.
  - `classLicense`: until the next model refresh.
  - `classAuth`: status Needs sign-in.
  - `classVerify`: status Blocked, with the reason `"Google asks you to verify this account: <url>"`.
- **Status roll-up:**
  - Needs sign-in or Blocked wins.
  - Otherwise Resting, when every one of the account's models is excluded. The reason is `"Resting until <15:04>"` built from the earliest reset (the API returns the time; the UI formats it).
  - Otherwise Ready. If any pool is out, the reason is `"<Gemini|Claude & GPT> resting until <time>"`.
- **`setup_failed` in `Tier`:** status Blocked, reason `"Google could not set up this account for Antigravity."`
- **Access tokens:** kept in memory and refreshed when under 5 minutes are left. Concurrent callers share one refresh (`singleflight`-style, hand-rolled with a mutex and channel). On `errNeedsSignIn` the account becomes Needs sign-in.
- **Background loop:** every 30 minutes (and right after `Start`), refresh each signed-in account's models and quota. A failure keeps the old values. `Close` stops the loop.
- **`addSignedIn`:** saves the file, adds the account or replaces its state, fetches models and quota at once (best effort), and returns its `Account`.

- [ ] **Step 1: Write the failing tests** (fake Cloud Code and token servers, a fake clock)
  - `TestAccountsOrderAndNoSecrets`: two accounts, `Order` = [b, a] → `Accounts()` returns b, a. A `json.Marshal` of the result contains neither refresh token nor access token.
  - `TestModelsUnion`:
    - Account A has `gemini-4-neon-high` and `gemini-3.1-flash-image`; account B has `claude-sonnet-4-6`.
    - `Models()` gives `claude-sonnet-4-6` and `gemini-4-neon`, with no image model.
    - A blocked account's models are left out. A resting account's models are kept.
  - `TestPickFillFirstAndRotate`: order [a, b]. `pick` gives a. `report(a, m, quotaErr(reset 1h))`, then `pick` gives b. Image model `gemini-4-neon` cooled on a does not exclude a for `claude-sonnet-4-6`.
  - `TestBareLimitRereadsQuota`:
    - A bare 429 on a. The fake quota summary now shows the Gemini 5h window at 0% with reset +3h → a is excluded for Gemini models until +3h.
    - With the quota at 40% instead → excluded 2 minutes.
    - Two bare 429s within a minute → one quota call.
  - `TestTransientSetsAsideAccount`: a 500 on a → a is skipped for every model for 30 s, then usable again (fake clock).
  - `TestWaitUntilEarliestReset` (Review Focus 2): a out until +2h, b out until +40m → `WaitUntil(m) == (+40m, true)`. If an account that does not list the model is free, it is ignored. If one account that lists it is free → `(zero, false)`.
  - `TestPickAllOut`: every account excluded → `*allOutError` with `Until` = the earliest reset.
  - `TestStatuses`:
    - `invalid_grant` on refresh → `needs_sign_in`.
    - `classVerify` → `blocked` with the URL in the reason.
    - Every model excluded → `resting`.
    - Only the Claude pool out → `ready` with the reason `Claude & GPT resting until …`.
  - `TestAccessTokenSingleRefresh` (Review Focus 3): 10 goroutines `pick` at once on an account whose token expires in 1 minute → exactly 1 token request.
  - `TestDeleteAndSetOrder`: `Delete` removes the file and the account; an unknown id gives `ErrUnknownAccount`. `SetOrder` changes the pick order.
  - `TestStartLoadsAccounts`: two sealed files in `accounts/` → `Accounts()` has both after `Start`.
- [ ] **Step 2: Run them and watch them fail.** Run `go test ./internal/agbridge/ -run 'Accounts|Models|Pick|BareLimit|Transient|WaitUntil|Statuses|AccessToken|Delete|StartLoads'`. Expected: FAIL.
- [ ] **Step 3: Implement** `pool.go` and its wiring.
- [ ] **Step 4: Run the tests.** Run `go test -race ./internal/agbridge/ && go vet ./internal/agbridge/`. Expected: PASS.
- [ ] **Step 5: Commit** with the message `feat(agbridge): account pool with per-model cooldowns and quota`.

### Task 5: Request translation and tool schemas

**Files:**
- Create: `internal/agbridge/schema.go`, `internal/agbridge/translate.go`, `internal/agbridge/testdata/codex-request.json` (captured)
- Test: `internal/agbridge/schema_test.go`, `internal/agbridge/translate_test.go`

**Interfaces:**
- Consumes: Task 1 model helpers.
- Produces:
  - `type responsesRequest struct{ Model, Instructions, PromptCacheKey string; Input []json.RawMessage; Tools []json.RawMessage; Stream bool }`, parsed leniently.
  - `type toolMeta struct{ custom map[string]bool; namespace map[string]string }`
  - `type geminiRequest struct{ Contents []content; SystemInstruction *content; Tools []map[string]any; ToolConfig map[string]any }` with JSON tags matching Cloud Code (`contents`, `systemInstruction`, `tools`, `toolConfig`, omitempty).
  - `type content struct{ Role string; Parts []map[string]any }`
  - `translate(req responsesRequest, logical string) (geminiRequest, toolMeta, error)`
  - `cleanSchema(s map[string]any) map[string]any`: unwrap, flatten unions, then the Gemini key allowlist (notes §6–§7).
  - `encodeSignatures(thought string, calls map[string]string) string` and `decodeSignatures(s string) (thought string, calls map[string]string, ok bool)`, with the blob format `agb1:` + base64url(JSON).
  - `conversationKey(req responsesRequest) string`: `prompt_cache_key`, or else the sha256 of the first user text.

Behaviour (spec §5, notes `responses-front.md` §1, §3 and antigravity §6–§8, §16):
- **Roles and system text:**
  - `developer`/`system` messages and `instructions` are joined into `systemInstruction{role:"user", parts:[{text}]}`.
  - `user` gives `user`; `assistant` (`output_text`) gives `model`.
  - `input_image` data URLs give `inlineData`; http(s) URLs give `fileData{fileUri}`.
- **Calls and outputs:**
  - Consecutive `function_call`/`custom_tool_call` items become one `model` turn of `functionCall{name, args, id}` parts. A custom call's args are `{"input": <raw>}`.
  - The outputs become one `user` turn of `functionResponse{name, id, response}` parts in the same order, with the name from the call map.
  - A string output that is a JSON object is used as is. Any other string becomes `{"content": s}`. An array output gives its text as `content`, and its images as `inlineData` parts appended to the same user turn.
  - A call with no output gets `{"content":"(no output)"}`. An output with no call is dropped.
- **Signatures and thoughts:**
  - A `reasoning` item whose `encrypted_content` decodes gives a signed thought part (`{text:<summary text>, thought:true, thoughtSignature}`) at the start of the next model turn.
  - Its call signatures are put on the matching `functionCall` parts as sibling `thoughtSignature`.
  - For a Gemini 3+ model, the first unsigned `functionCall` part in each model turn gets `skip_thought_signature_validator`.
  - For a Claude model, unsigned thought parts are dropped and `toolConfig = {"functionCallingConfig":{"mode":"VALIDATED"}}`.
- **Tools:**
  - `function` gives a declaration `{name, description, parameters: cleanSchema(parameters)}`.
  - `custom` gives a declaration with `parameters {"type":"object","properties":{"input":{"type":"string"}},"required":["input"]}`. Its description is the tool's description plus `"\n\nInput format (" + format.syntax + "):\n" + format.definition`.
  - `namespace` gives its tools flattened, each recorded in `toolMeta.namespace`.
  - Any other tool type is skipped.
  - All declarations go in one `{"functionDeclarations":[...]}` entry.
- Every content has at least one part (`{text:""}`).

- [ ] **Step 1: Capture one real Codex request** (local only, no network).
  - Run a tiny Go or Python dump server on `127.0.0.1:<free port>`. It writes each `POST /v1/responses` body to the workspace and answers a minimal valid stream: `response.created`, an assistant `message` item with "ok", then `response.completed` with id and usage.
  - Run `CODEX_HOME=$(mktemp -d /tmp/cx.XXXX) OPENACE_BRIDGE_KEY=k codex exec --skip-git-repo-check <BridgeArgs pointed at http://127.0.0.1:<port>/bridge> -c model="gemini-4-neon" "say ok" </dev/null`. Use the exact arguments from `agent.BridgeArgs`; the server may serve `/bridge/v1/responses`.
  - Run a second turn with `codex exec resume --last "say ok again"` in the same `CODEX_HOME`, so the history replay is captured.
  - Save the first-turn body as `testdata/codex-request.json`.
  - Record in the report:
    - whether `apply_patch` arrives as `custom` with `format`;
    - the leading `developer` message;
    - whether a reasoning item with `encrypted_content`, if the dump server sent one in turn 1, comes back in turn 2. Make the dump server send a reasoning item with `encrypted_content:"agb1:test"` in turn 1.
  - Delete both temp homes afterwards. If `codex` is not on PATH, write a fixture from `responses-front.md` §1 instead, and say so in the report.
- [ ] **Step 2: Write the failing tests**
  - `TestCleanSchema`:
    - `{"type":["string","null"]}` gives `{"type":"string","nullable":true}`.
    - `{"anyOf":[{"type":"string"},{"type":"object","properties":{"a":{"type":"string"}}}]}` gives the object branch.
    - `additionalProperties`, `$schema`, `default`, `pattern` and `minLength` are removed.
    - `const:"x"` gives `enum:["x"]`.
    - `required` drops names that are not in `properties`.
    - An array without `items` gets `items:{}`.
    - A `{"parametersJsonSchema":{...}}` wrapper is unwrapped.
  - `TestTranslateCapturedRequest`:
    - The fixture translates without error.
    - The system instruction text starts with the fixture's developer text.
    - Each fixture `function` tool appears in `functionDeclarations`, and no declaration has a key outside the allowlist anywhere in its schema.
    - If the fixture has `apply_patch` as custom, its declaration has the single `input` parameter, and `toolMeta.custom["apply_patch"]` is true.
  - `TestTranslateToolRoundTrip`:
    - The input is: user "hi"; `function_call{call_id:"c1",name:"exec_command",arguments:"{\"cmd\":\"ls\"}"}`; `function_call_output{call_id:"c1",output:"a\nb"}`; `custom_tool_call{call_id:"c2",name:"apply_patch",input:"*** Begin Patch"}`; `custom_tool_call_output{call_id:"c2",output:"Done"}`.
    - The contents are: user; model [functionCall exec_command {cmd:ls} id c1]; user [functionResponse exec_command {content:"a\nb"} id c1]; model [functionCall apply_patch {input:"*** Begin Patch"}]; user [functionResponse apply_patch {content:"Done"}].
  - `TestTranslateSignatures`:
    - A reasoning item with `encrypted_content = encodeSignatures("T", {"c1":"S1"})` before the `c1` call gives a model turn starting with `{thought:true, thoughtSignature:"T"}`, and the `c1` part carries `thoughtSignature:"S1"`.
    - Without a blob, on `gemini-4-neon`, the first call gets `skip_thought_signature_validator` and the second call in the same turn gets none.
    - On `claude-sonnet-4-6`, there are no skip signatures, the unsigned thought is dropped, and `toolConfig.functionCallingConfig.mode == "VALIDATED"`.
  - `TestTranslateOddHistory` (Review Focus 4):
    - An array output with `input_text` and `input_image` data URL gives `content` text plus an `inlineData` part.
    - A non-JSON output gives `{"content":...}`.
    - A call with no output gets `(no output)`.
    - An output with no call is dropped.
    - An empty user message gets parts `[{text:""}]`.
    - An unknown item type is ignored.
  - `TestTranslateNamespace`: a `namespace` tool `mcp__x` with tool `q` gives the declaration `q`, and `toolMeta.namespace["q"] == "mcp__x"`.
  - `TestSignatureBlobRoundTrip`: encode then decode gives the same values. `decodeSignatures("garbage")` gives ok=false.
  - `TestConversationKey`: `prompt_cache_key` wins. Otherwise the same first user text gives the same key, and a different text gives a different key.
- [ ] **Step 3: Run them and watch them fail.** Run `go test ./internal/agbridge/ -run 'CleanSchema|Translate|SignatureBlob|ConversationKey'`. Expected: FAIL.
- [ ] **Step 4: Implement** `schema.go` and `translate.go`.
- [ ] **Step 5: Run the tests.** Run `go test ./internal/agbridge/ && go vet ./internal/agbridge/`. Expected: PASS.
- [ ] **Step 6: Commit** with the message `feat(agbridge): translate Codex Responses requests to Cloud Code`.

### Task 6: The `/v1/responses` handler

**Files:**
- Create: `internal/agbridge/responses.go`, `internal/agbridge/session.go`
- Modify: `internal/agbridge/bridge.go` (replace the stub)
- Test: `internal/agbridge/responses_test.go`

**Interfaces:**
- Consumes:
  - Task 2: `stream`, `readChunks`, `classify`.
  - Task 4: `pick`, `report`, `allOutError`.
  - Task 5: `translate`, `toolMeta`, `encodeSignatures`, `conversationKey`.
  - Task 1: model helpers.
- Produces:
  - `(*Bridge) handleResponses(w, r)`
  - `type sessionState struct{ agentID, trajectoryID, sessionID string; step int; lastResponseID string; used time.Time }`, kept per (conversation key, wire model) for 30 min idle, at most 256 entries.
  - `buildEnvelope(gr geminiRequest, logical, project string, st *sessionState) []byte`. It follows notes §4:
    - `requestId "agent/<agentUUID>/<ms>/<trajectoryUUID>/<step>"`;
    - labels (`trajectory_id`, `last_step_index`, `last_execution_id` after the first turn, `used_claude`, `used_claude_conservative`, and `model_enum` when known);
    - `sessionId` per the notes' algorithm, with a leading `-`;
    - `generationConfig.maxOutputTokens = outputCap(wire)` when known;
    - `thinkingConfig {includeThoughts:true, thinkingBudget}` when `thinkingBudget > 0`.
  - A test hook `inProgressEvery time.Duration` on `Options` (default 60 s).

Behaviour (spec §4–§5, notes `responses-front.md` §2, §4):
1. **Parse and look up.** Parse the body (32 MiB cap). An empty `input` gives 400 `invalid_request_error`. A model that is not in `Models()` gives 400 `model_not_found` with the message `"No Google account can use <model>."`.
2. **Attempt loop, before any byte** (up to 8 attempts):
   - `pick`, then the envelope, then `stream`.
   - Read the first chunk. An empty stream (no text, no call, no thought, no finish) is replayed up to 2 times.
   - On an error, `report` it. For the classes quota, rate limit, bare limit, capacity, transient, auth, verify and license, wait with backoff and try the next account. For context length or invalid, answer 400 with code `context_length_exceeded`/`invalid_request_error` at once.
   - `allOutError` gives the 429 `usage_limit_reached` body with `resets_at`.
   - Running out of attempts gives 502 `server_error`, message `"Google did not answer. Try again."`.
3. **Streaming:**
   - Headers: `text/event-stream`, `no-cache`. Send `response.created` and `response.in_progress` (response id `resp_<16hex>`, model = the request's model).
   - Then, for each chunk:
     - Thought text goes to a reasoning item (`rs_<12hex>`) with `reasoning_summary_part.added` and `reasoning_summary_text.delta`.
     - Answer text goes to a message item (`msg_<12hex>`) with `output_text.delta`. Opening a message closes an open reasoning item.
     - A `functionCall` closes the open items and emits a full `function_call` item (`fc_<12hex>`, `call_id` = the Google id or `call_<unique>`, `arguments` as a JSON string, `namespace` if known), or a `custom_tool_call` with `input` = `args.input`. Each is `output_item.added`, then `function_call_arguments.delta`/`custom_tool_call_input.delta`, then `output_item.done`.
   - Signatures seen (thought, and per call id) are collected. The reasoning item's `output_item.done` carries `encrypted_content = encodeSignatures(...)`. If calls are signed but no reasoning item exists, emit an empty-summary reasoning item before the first call to carry the blob.
4. **Ending:**
   - A finish reason gives `response.completed` with `output` = every done item, and usage: `input_tokens = Prompt`, `output_tokens = Candidates + Thoughts`, `total_tokens`, `input_tokens_details.cached_tokens = Cached`, `output_tokens_details.reasoning_tokens = Thoughts`.
   - `MAX_TOKENS` gives `response.incomplete` with `incomplete_details.reason:"max_output_tokens"`.
   - `report(nil)` on success.
5. **Failure after the first byte:**
   - `report` the error, then send `response.failed` with the mapped code. There is no retry and no account switch.
   - A stream ending with no finish reason gives `response.failed` `server_error`, message `"Google ended the answer early."`.
6. While waiting for upstream bytes, send `response.in_progress` every `inProgressEvery`.
7. Every event is `event: <type>\ndata: <json>\n\n`, with `type` and an increasing `sequence_number`, flushed.
8. `sessionState.lastResponseID` is updated from `responseId`, and `step` is incremented per request.

- [ ] **Step 1: Write the failing tests** (a fake Cloud Code returning scripted SSE; the pool seeded with fake accounts; a helper that parses the SSE output into a list of `{type, data}`)
  - `TestResponsesTextStream`:
    - Upstream sends 2 text chunks and STOP.
    - The events in order are: `response.created`, `response.in_progress`, `response.output_item.added` (message), `response.output_text.delta` ×2, `response.output_item.done` (message with the full text), `response.completed`.
    - `completed.response.id` is non-empty and `usage.total_tokens` is right.
  - `TestResponsesEnvelope`: the captured upstream body has `model == wireModel(logical)`, `requestType == "agent"`, `userAgent == "antigravity"`, `project` from the account, `request.labels.used_claude == "false"`, a `request.sessionId` starting with `-`, `generationConfig.thinkingConfig.includeThoughts == true`, and the UA header.
  - `TestResponsesFunctionAndCustomCalls`: upstream sends `functionCall exec_command{cmd:"ls"}` and `functionCall apply_patch{input:"*** Begin Patch"}` with STOP, and the request declared `apply_patch` as custom. The output has a `function_call` item with `arguments == "{\"cmd\":\"ls\"}"` and a `custom_tool_call` item with `input == "*** Begin Patch"`, each with a non-empty `call_id`. The ids are unique across both.
  - `TestResponsesReasoningCarriesSignatures`: upstream sends a thought part with signature `T`, then a functionCall with signature `S1`. The reasoning item's done `encrypted_content` decodes to `("T", {<call_id>:"S1"})`.
  - `TestResponsesRotatesBeforeFirstByte`: account a answers 429 QUOTA_EXHAUSTED with a reset, and b answers text. The client gets a normal stream, and a is excluded afterwards.
  - `TestResponsesFailsAfterFirstByte` (Review Focus 1):
    - Upstream on a sends one text chunk, then an error frame `{"error":{"code":503}}`.
    - The client gets the delta, then `response.failed` with `error.code == "server_error"`. There is no second `response.created`, and b was never called.
  - `TestResponsesAllOut429` (Review Focus 2):
    - Both accounts are excluded, with resets +40m and +2h.
    - The response is HTTP 429, with no `Retry-After` header.
    - The body has `error.type == "usage_limit_reached"`, `error.code == "usage_limit_reached"`, and `error.resets_at` = the unix time of +40m.
  - `TestResponsesUnknownModel400`: a model not in `Models()` gives 400 `model_not_found`.
  - `TestResponsesContextTooLong`: upstream 400 "input token count exceeds" gives HTTP 400 with `error.code == "context_length_exceeded"`, and no other account is tried.
  - `TestResponsesEmptyStreamReplayed`: the first upstream answer is an empty 200 stream, the second has text. The client gets the text, and upstream was called twice on the same account.
  - `TestResponsesNoFinishFails`: the upstream stream ends after text with no finishReason, giving `response.failed`.
  - `TestResponsesKeepAlive`: `inProgressEvery` 20 ms, and upstream delays 100 ms before its first chunk. At least 2 extra `response.in_progress` events arrive before the first delta.
  - `TestResponsesNoSecretsInStream`: the whole SSE output contains neither the access token nor the refresh token.
- [ ] **Step 2: Run them and watch them fail.** Run `go test ./internal/agbridge/ -run Responses`. Expected: FAIL.
- [ ] **Step 3: Implement** `responses.go` and `session.go`.
- [ ] **Step 4: Run the tests.** Run `go test -race ./internal/agbridge/ && go vet ./internal/agbridge/`. Expected: PASS.
- [ ] **Step 5: Commit** with the message `feat(agbridge): stream Codex Responses from Cloud Code with failover`.

### Task 7: The `/v1/images/generations` handler

**Files:**
- Create: `internal/agbridge/images.go`
- Modify: `internal/agbridge/bridge.go` (replace the stub)
- Test: `internal/agbridge/images_test.go`

**Interfaces:**
- Consumes:
  - Task 2: `stream`, `readChunks` (32 MiB).
  - Task 4: `pick`, `report`.
  - `image.AspectRatio` from `internal/tools/image`.
- Produces: `(*Bridge) handleImages(w, r)`, `const DefaultImageModel = "gemini-4-neon"`.

Behaviour (spec §6, notes §14):
- **Body:** `prompt` is required (400 `invalid_request_error` `"prompt is required"`); also `model`, `size`, `aspect_ratio`, `n` (default 1, max 4).
- **Envelope:**
  - `{model: wireModel(model), project, requestType:"agent", userAgent:"antigravity", requestId:"agent-<ms>-<9 chars of a random uuid>"}`.
  - `request.contents` is one user text. `request.systemInstruction` holds one text, `"You are an image generator. Create one high-quality image that matches the user's description."`.
  - `request.generationConfig {responseModalities:["IMAGE"], candidateCount:n, imageConfig:{aspectRatio}}`. `aspectRatio` is `aspect_ratio` if set, else `image.AspectRatio(size)` when `size` is set, else omitted.
  - `request.safetySettings`: the five categories in notes §14, at `BLOCK_ONLY_HIGH`.
- **Rotation:** as in Task 6 before the first byte (images are not streamed to the client).
- **Answer:** 200 `{"created":<unix>,"model":<logical>,"data":[{"b64_json":...,"mime_type":...}, ...]}`, one entry per `inlineData` part.
- **Zero images:** 502 with code `no_image` and the message `"<model> returned no image. Set the Gemini Bridge engine's model to gemini-3.1-flash-image and try again."`. When the model already is `gemini-3.1-flash-image`, the message is `"<model> returned no image. Try again or change the prompt."`.
- **All out:** 429 as in Task 6.

- [ ] **Step 1: Write the failing tests**
  - `TestImagesDefaultModelAndShape`:
    - Request `{prompt:"cat", size:"1080x1920"}`.
    - The upstream body has `model == "gemini-4-neon-high"`, `generationConfig.responseModalities == ["IMAGE"]`, `imageConfig.aspectRatio == "9:16"`, `candidateCount == 1`, and 5 safety settings. There are no `tools`, `labels` or `sessionId`.
    - The answer is `data[0].b64_json` equal to the fake's base64 bytes, and `model == "gemini-4-neon"`.
  - `TestImagesExplicitModelAndRatio`: `model:"gemini-3.1-flash-image"` and `aspect_ratio:"4:5"` give the wire model `gemini-3.1-flash-image` and `aspectRatio == "4:5"`. No size and no aspect ratio give no `imageConfig`.
  - `TestImagesNoImage502`: upstream text only, with STOP, gives 502 with code `no_image`, and the message names `gemini-4-neon` and `gemini-3.1-flash-image`.
  - `TestImagesMissingPrompt400`.
  - `TestImagesRotates`: a 429 with a reset on a, then b answers an image. The result is 200.
- [ ] **Step 2: Run them and watch them fail.** Run `go test ./internal/agbridge/ -run Images`. Expected: FAIL.
- [ ] **Step 3: Implement** `images.go`.
- [ ] **Step 4: Run the tests.** Run `go test ./internal/agbridge/ && go vet ./internal/agbridge/`. Expected: PASS.
- [ ] **Step 5: Commit** with the message `feat(agbridge): image generation through Cloud Code`.

### Task 8: Server and app integration, gsb removal

**Files:**
- Modify:
  - `internal/server/bridge.go`: the interface, the routes, the error texts, `bridgeLaunch`.
  - `internal/server/bridge_test.go`: the `fakeBridge` and the tests of the changed routes.
  - `internal/server/pipeline.go`, `internal/server/api.go`, `internal/server/tools_image.go`: imports and texts.
  - `internal/app/serve.go` and `internal/app/serve_test.go`: start `agbridge`.
  - `internal/agent/bridge.go` and `internal/agent/bridge_test.go`: the context window argument.
  - `internal/agent/presets.go`: the display name.
  - `internal/tools/image/engine.go` and `internal/tools/image/image_test.go`: the built-in name and its upgrade.
  - `README.md`, `go.mod`, `go.sum`.
- Delete: `internal/gembridge/` (all of it).

**Interfaces:**
- Consumes: the whole `agbridge` public surface (Tasks 1, 3 and 4).
- Produces:
  - The `server.Bridge` interface:
    ```go
    type Bridge interface {
        Handler() http.Handler
        Key() string
        Accounts() []agbridge.Account
        Models() []agbridge.Model
        WaitUntil(model string) (time.Time, bool)
        StartLogin(ctx context.Context, accountID string) (agbridge.LoginStart, error)
        SubmitLoginCode(loginID, pasted string) error
        WaitLogin(ctx context.Context, loginID string) (agbridge.Account, error)
        CancelLogin(loginID string) error
        Delete(id string) error
        SetOrder(ids []string)
        Refresh(ctx context.Context) error
    }
    ```
  - Routes. `POST /api/bridge/accounts` and `POST /api/bridge/accounts/{id}/signin` are removed; the others stay unchanged.
    - `POST /api/bridge/logins`, body `{"label"?: string, "account"?: id}`.
      - It returns 201 `{"id","authUrl","listening"}`.
      - A new account without a label gets 400 `errBridgeLabel`; an unknown account gets 404; a busy login gets 409 `"Another sign-in is already waiting."`.
      - The server keeps label and account per login id in memory.
    - `POST /api/bridge/logins/{id}/wait`. It blocks, and returns the account item:
      - 201 for a new id: the store row is added with the label, through `context.WithoutCancel`, as today;
      - 200 for an existing or re-signed account: the label is kept.
      - Errors: unknown login 404; timeout 408 `"Sign-in timed out after 5 minutes."`; cancelled 409 `"Sign-in was cancelled."`; rejected 502 `"Google did not accept that sign-in. Try again."`; other account 409 `"You signed in as <email>. Sign in with the account you are replacing."`.
    - `POST /api/bridge/logins/{id}/code`, body `{"url": string}`. It returns 204. A state mismatch gets 400 `"That address is from another sign-in. Use the newest one."`; an unknown login gets 404.
    - `DELETE /api/bridge/logins/{id}`: 204, or 404.
  - Other texts:
    - `errBridgeOff = "The Antigravity bridge is not running."`
    - `bridgeLaunch` uses `agent.BridgeArgs(base, ctx)`. `ctx` is the chosen model's `ContextWindow` from `Models()`, or 1000000 when it is 0.
  - `func BridgeArgs(baseURL string, contextWindow int) []string` replaces `model_context_window=1000000` with the given number.
  - Preset `gemini-bridge` gets `Name: "Antigravity (bridge)"`, with comments updated.
  - `Builtins()` names the engine `"Antigravity bridge (local)"`. `UpgradeBuiltins` renames a row still named exactly `"Gemini Bridge (lokal)"` or `"Gemini Bridge (local)"` to it.
  - `app.Start` builds the bridge with `agbridge.Start(ctx, agbridge.Options{Home: filepath.Join(home.Dir(), "antigravity-bridge"), Sealer: box, Order: order})`, with the log line `"openace: Antigravity bridge not started: …"`.

- [ ] **Step 1: Update the tests first**
  - In `bridge_test.go`, switch the fake to the new interface and replace the cookie tests:
    - `TestBridgeLoginStartAndWait`: start with label "Work", then wait. The result is 201 with the item, the store row is labelled "Work", and the body has no secret fields.
    - `TestBridgeLoginSignInAgain`: `account` set and the fake returns the same id. The result is 200, the label is unchanged.
    - `TestBridgeLoginErrors` (table): each agbridge error gives the status and message listed above. The `*OtherAccountError` message includes the email.
    - `TestBridgeLoginCodeAndCancel`.
    - `TestBridgeOldRoutesGone`: `POST /api/bridge/accounts` gives 405, not 201.
    - Keep and adapt `TestBridgeAccountsNoCookies` (rename it to `TestBridgeAccountsNoSecrets`), the order, delete, list, mount, 503, launch, models, note, quota-wait and quota-note tests.
  - `TestLaunchForBridgeArgv`: `-c model_context_window=250000` for a fake model with that window, and 1000000 for a window of 0.
  - `internal/agent/bridge_test.go`: `TestBridgeArgs` with the new parameter.
  - `image_test.go`:
    - the builtin name;
    - `TestUpgradeBuiltinsRenamesBridge`: both old names become the new one, and a custom name is left alone.
  - `serve_test.go` `TestStartServesBridge`:
    - `<home>/antigravity-bridge` exists;
    - `GET /bridge/v1/models` without a key gives 401;
    - `POST /bridge/v1/responses` without a key gives 401;
    - `GET /api/bridge/accounts` gives 200 `[]`.
- [ ] **Step 2: Run them and watch them fail.** Run `go test ./internal/server/ ./internal/app/ ./internal/agent/ ./internal/tools/image/`. Expected: FAIL (compile errors or assertions).
- [ ] **Step 3: Implement.**
  - Write the interface, routes, texts, `BridgeArgs`, preset name, image engine name and app wiring.
  - Delete `internal/gembridge/`.
  - Run `go mod tidy`. Expected: `bogdanfinn/*`, `google/uuid` and the other gsb-only modules disappear, and nothing is added.
  - Rewrite the README's bridge section. Name the section "Antigravity (bridge) agent" and cover:
    - Codex as the hands, and Google accounts through the Antigravity sign-in;
    - the same quota as Antigravity on those accounts;
    - the sign-in steps and the paste fallback;
    - port 51121;
    - statuses, fill-first order, and "Waiting for quota";
    - the sealed storage in `<OPENACE_HOME>/antigravity-bridge/`;
    - that the old `<OPENACE_HOME>/gemini-bridge/` folder can be deleted;
    - the image engine default `gemini-4-neon`.
  - Remove the gsb credit line, and update the image engine table row.
- [ ] **Step 4: Run the tests.** Run `go vet ./... && go test ./...`. Expected: PASS. `grep -rn gembridge --include=*.go .` gives nothing.
- [ ] **Step 5: Commit** with the message `feat: run the Antigravity bridge in place of gsb`. Stage the deletions with `git add -A internal/gembridge`.

### Task 9: Agents page sign-in flow

**Files:**
- Modify: `web/src/api.ts`, `web/src/components/BridgeAccounts.tsx`, `web/src/bridgeAccounts.ts`, `web/src/pages/Agents.tsx`
- Test: `web/src/bridgeAccounts.test.ts`

**Interfaces:**
- Consumes: the Task 8 routes.
- Produces in `api.ts`. `addBridgeAccount` and `signInBridgeAccount` are removed.
  - `interface BridgeLogin { id: string; authUrl: string; listening: boolean }`
  - `startBridgeLogin(opts: { label?: string; account?: string }): Promise<BridgeLogin>`
  - `waitBridgeLogin(id: string, signal?: AbortSignal): Promise<BridgeAccount>`
  - `submitBridgeLoginCode(id: string, url: string): Promise<void>`
  - `cancelBridgeLogin(id: string): Promise<void>`
- Produces in `bridgeAccounts.ts`: `loginHint(listening: boolean): string`. With `true` it gives `"Finish signing in in your browser. This page updates by itself."`. With `false` it gives `"Port 51121 is busy, so OpenACE cannot catch the sign-in by itself. After you sign in, copy the address of the page you land on and paste it below."`.
- `BridgeAccounts` gets the prop `onChange?: () => void`. It is called after an account is added, signed in again or deleted. `Agents.tsx` passes a function that reloads the agents list, so the badge updates.

UI behaviour (spec §2, §8):
- **Add account** (label required) calls `startBridgeLogin`, then shows the waiting panel:
  - the text "Waiting for sign-in in your browser…";
  - the `loginHint`;
  - a link "Open the sign-in page" (`href=authUrl`, `target="_blank"`, `rel="noreferrer"`);
  - an input "Paste the address you landed on" with a "Use" button (`submitBridgeLoginCode`);
  - "Cancel" (`cancelBridgeLogin` and abort).
- Meanwhile `waitBridgeLogin` runs. Success closes the panel, refreshes the list and calls `onChange`. An error shows the server's message, unless it was aborted.
- **Sign in again** does the same with `{account: id}`.
- Remove the old "Sign-in happens in a browser window." copy and its "browser window" strings.

- [ ] **Step 1: Write the failing tests.** In `bridgeAccounts.test.ts`, `describe("loginHint")`: the `true` and `false` texts, exactly as above.
- [ ] **Step 2: Run them and watch them fail.** Run `cd web && npx vitest run src/bridgeAccounts.test.ts`. Expected: FAIL.
- [ ] **Step 3: Implement** the API functions, the helper, the component flow and the Agents wiring.
- [ ] **Step 4: Run the checks.** Run `cd web && npx tsc -b && npx vitest run`. Expected: PASS. `grep -rn "browser window\|addBridgeAccount\|signInBridgeAccount" web/src` gives nothing.
- [ ] **Step 5: Commit** with the message `feat(web): Google OAuth sign-in on the Agents page`.
