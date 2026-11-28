# Antigravity bridge: several Google accounts as the brain behind Codex

Date: 2026-11-28. Status: written under the owner's /goal (build until a
sign-in or live test is needed). It replaces the gsb backend of
`2026-11-28-gemini-bridge-agent-design.md`. Everything in that design that is
not about gsb stays and is reused: accounts on the Agents page, waiting for
quota, the agent preset and the image engine wiring.

## Why

The owner's problem is unchanged. Productions often hit the subscription
limit in the middle, mostly on agy. The owner wants this handled fully
automatically with their several Google accounts.

The gsb build (tasks 1–12A of the old plan) worked for text, but live testing
showed two problems:

- gsb's image download is broken. Google answers 403 on the final redirect
  hop (`lh3…/rd-gg-dl`), and no cookie or host change fixed it.
- gsb drives Gemini **web** with browser cookies. That is a different quota
  pocket from Antigravity, and gsb emulates tool calls in prompt text.

The owner looked at Cartethyia, which talks to Google's **Antigravity / Cloud
Code** backend (`v1internal`). It uses Google OAuth, native function calling,
inline image bytes and per-account quota. The owner's decisions, in order:

1. Drop gsb and adopt Cartethyia's approach.
2. Keep the "different hands and brain" split. **Codex CLI stays the hands**,
   and the **brain becomes Antigravity** (Cloud Code OAuth) with several
   Google accounts and automatic failover.
3. For images, `gemini-4-neon` may be used. It is the default and can be
   changed.

## Goals

- From Codex's side, the bridge agent keeps working as today. Codex talks to
  `/bridge/v1/` with the per-start key; only the brain behind it changes.
- The Agents page's **Google accounts** section adds an account by Google
  OAuth sign-in in the owner's normal browser. It shows each account's status,
  quota windows and reset times. It supports Sign in again, rename, reorder and
  delete.
- Inside a turn, the bridge moves to the next account by itself when one runs
  out of quota or is rate limited. The owner sees nothing unless every account
  is out.
- When every account that can serve the model is out, the task waits and
  resumes by itself. This uses the existing `waiting_quota` path, unchanged.
- The Agents page only offers models that at least one account can use, as
  Antigravity reports them (`fetchAvailableModels`). That includes the Claude
  and GPT models the accounts have.
- The built-in **Gemini Bridge** image engine generates images through the
  same accounts, with the bytes returned inline. The default model is
  `gemini-4-neon`; it is changed in the engine's Model field.
- `internal/gembridge` (gsb, about 54k lines) and its roughly 15 dependencies
  leave the repository.

## Non-goals

- Several logins for Claude Code or Codex.
- Changing the Antigravity CLI (agy) agent, its keychain login, or the
  Antigravity desktop app.
- Running Cartethyia, Bun or any Node service.
- Video generation, web search through the bridge, and
  `/v1/chat/completions` (Codex only uses `/v1/responses`).
- Adding accounts on a machine without a browser, such as the later VPS
  project. The paste-the-address fallback below keeps that door open.
- A reasoning-effort setting on the agent. The models' default tiers are used.

## Anti-goals (a failure even if it works)

- A refresh token, access token or bridge key, or any part of one, reaching
  the UI, events, logs, prompts, error messages, the agent's environment or
  its session folder. The one exception: the bridge key goes into the agent's
  environment, because that is how Codex authenticates.
- Tokens stored in plain text on disk.
- The bridge reachable from anything but this computer, or without its key.
- A turn that silently runs on a different model than the profile names. The
  bridge sends exactly the model asked for, after the fixed logical-to-wire
  tier mapping, and fails clearly when no account has it.
- **Any code copied from Cartethyia.** Cartethyia is GPL-3.0 and OpenACE is
  MIT. It is used only as a reference for protocol facts (URLs, field names,
  values, behaviour); the Go is our own.
- Changes to the owner's `~/.codex`, `~/.gemini` or keychain.
- Breaking the existing Codex, Claude Code or Antigravity CLI agents.

## Constraints

- No new Go or npm dependencies. OAuth, PKCE, SSE and JSON use the standard
  library. Removing gsb drops its dependencies (`go mod tidy`).
- New migrations, if any, are appended at the end of `migrations` in
  `internal/store/store.go`. This design needs none.
- New user-facing text is in English.
- Tests and manual checks use a temporary `OPENACE_HOME` and `CODEX_HOME`,
  never the owner's real ones. No test touches the network: Google is faked
  with `httptest` servers.
- Done means `go vet ./...`, `go test ./...`, `npx tsc -b` and
  `npx vitest run` pass, and the UI is checked in the browser.
- The owner signs in to Google themselves. The agent never types credentials.

## Approaches

1. **A: our own slim Go bridge against Cloud Code (chosen).** A new package
   translates Codex's Responses API to `v1internal:streamGenerateContent`,
   with native function calls and streaming. It keeps a pool of OAuth
   accounts with per-account and per-model cooldowns, and serves images as
   inline bytes. Everything outside gsb is reused. Cost: we write and own a
   protocol client (about 3–4k lines with tests) and must follow Google's
   changes ourselves.
2. **B: run Cartethyia as a child process.** This is the least protocol work.
   But it adds Bun/Node to OpenACE, a second program with its own port and
   admin state, and GPL code shipped next to an MIT app. Rejected: the owner
   wants the brain inside OpenACE, and the licence mix is a problem.
3. **C: let agy do the work and swap its login between accounts.** This uses
   the official CLI. But agy keeps its login in the macOS keychain, and the
   owner's real keychain is off limits. agy also has no base-URL or
   multi-account setting, and it cannot fail over mid-turn. The owner briefly
   leaned this way, then chose the hands/brain split.

## Design

### 1. Package `internal/agbridge`

A new package replaces `internal/gembridge`. It exposes the Go surface the
server already uses (`server.Bridge`), so the server, pipeline, agent preset,
image engine and UI change as little as possible. Its files, one job each:

| File | Job |
|---|---|
| `bridge.go` | `Start(ctx, Options)`, `Close`, `Key`, and `Handler`: strip `/bridge/v1/`, check the Bearer key in constant time, answer 401 otherwise |
| `oauth.go` | Authorize URL with PKCE, code exchange, refresh, userinfo email |
| `login.go` | One sign-in at a time: the callback listener on `127.0.0.1:51121`, the pasted-address fallback, the 5-minute limit, cancel |
| `store.go` | Sealed account files under `<home>/antigravity-bridge/accounts/<id>.json` |
| `cloudcode.go` | HTTP client for `v1internal`: hosts and failover, User-Agent, `loadCodeAssist`/`onboardUser`, `streamGenerateContent`, `fetchAvailableModels`, `retrieveUserQuotaSummary` |
| `sse.go` | SSE reader for Cloud Code streams (accepts chunks wrapped in `response` or bare) |
| `errors.go` | Turns a Google error into a class and a reset time |
| `pool.go` | Accounts, statuses, cooldowns, selection, `Accounts`, `Models`, `WaitUntil`, `Refresh` |
| `models.go` | Logical-to-wire id mapping, output caps, family (Gemini or Claude/GPT) |
| `schema.go` | Tool JSON-schema flattening and the Gemini key allowlist |
| `translate.go` | A Responses request to Gemini `contents`, `tools` and `systemInstruction` |
| `responses.go` | The `/v1/responses` handler: streams Gemini chunks back as Responses SSE events |
| `images.go` | `/v1/images/generations` |

The protocol facts (endpoints, envelope, headers, scopes, error shapes, quota
shapes, the model table) are recorded in the research notes. The plan copies
them into its Global Constraints, and the builder writes the code from those
facts.

### 2. Sign-in (Google OAuth, installed-app client)

- It uses the Antigravity installed-app OAuth client: the client id and its
  public secret, the six scopes including `…/auth/aicode`,
  `access_type=offline`, `prompt=consent` and PKCE S256. The redirect must be
  exactly `http://127.0.0.1:51121/oauth-callback`.
- **Add account:** the owner types a label and clicks Add account.
  1. `POST /api/bridge/logins` starts a sign-in. The bridge makes the PKCE
     pair and the state, and starts a one-shot listener on
     `127.0.0.1:51121`. It opens the authorize URL in the system browser
     (`open` on macOS, `xdg-open` on Linux, `rundll32` on Windows) and answers
     `{id, authUrl}`.
  2. The UI shows "Waiting for sign-in in your browser…" with:
     - a link **Open the sign-in page** (the same `authUrl`, in case no window
       opened);
     - a field **Paste the address you landed on**, with a Use button;
     - Cancel.
  3. The UI then calls `POST /api/bridge/logins/{id}/wait`. It blocks until
     the callback arrives, the pasted address is submitted, 5 minutes pass, or
     the sign-in is cancelled.
  4. The bridge exchanges the code, reads the email (userinfo) and discovers
     or onboards the Cloud Code project. It seals and saves the account,
     fetches its models and quota, and answers the account item.
- Project discovery is best effort. If it fails, the account is saved with
  status Blocked and the reason; the sign-in itself does not fail.
- The browser page at the callback says "Signed in. You can close this tab and
  return to OpenACE.", or shows the error.
- **Paste fallback:** `POST /api/bridge/logins/{id}/code` with
  `{"url": "<landing address or bare code>"}`. It covers two cases:
  - port 51121 is busy (agy's own login uses the same port);
  - the browser is on another machine.

  The state in a pasted address must match.
- **Sign in again** on an account runs the same flow, started with
  `{"account": id}`. If a different email signs in, the answer is 409 with
  that email and nothing changes (as today's `ErrOtherAccount`).
- One sign-in runs at a time. Starting a second while one is waiting gets
  409. Cancel is `DELETE /api/bridge/logins/{id}`, which closes the listener.
- The old routes are removed with their cookie errors:
  `POST /api/bridge/accounts` (the blocking browser window) and
  `POST /api/bridge/accounts/{id}/signin`.

### 3. Storage

- Account id: the first 16 hex characters of sha256(lowercased email). It
  stays stable across sign-ins.
- Each account has one sealed file, `<home>/antigravity-bridge/accounts/<id>.json`,
  mode 0600, sealed with OpenACE's `secrets.Box`. It holds the email, refresh
  token, project id, tier and created time.
- Access tokens live only in memory and are refreshed 5 minutes before they
  expire.
- The existing `bridge_accounts (id, label, position)` table keeps labels and
  order, unchanged. No migration.
- The old `<home>/gemini-bridge/` folder, which holds gsb cookie files, is
  left alone. *(My call: deleting user files on upgrade is riskier than
  leaving them. The README says the folder can be removed.)*

### 4. Account pool and rotation

**Order.** Fill-first, in the owner's order. Each request goes to the first
account, in order, that is signed in, not excluded for this model and not
cooling down.

**Statuses** shown to the owner (the existing four, same strings):

- **Ready.**
- **Resting until <time>**, with the reason: none of the account's models
  can be used right now (each is excluded, below). The time is the earliest
  moment one comes back. *(My call: one rolled-up status per account.)*
- An account that is Ready but has some models or one pool resting says so in
  its reason, for example "Claude & GPT resting until 10:52". The quota lines
  show each window anyway.
- **Needs sign-in.** Refresh failed with `invalid_grant`, `invalid_token`,
  `unauthorized_client`, revoked or expired, or Google answered 401.
- **Blocked.** One of:
  - Google asks for verification (`VALIDATION_REQUIRED`); the reason shows
    Google's message and its link;
  - the account has no licence or is not eligible;
  - setup (project discovery) failed.

**Exclusions.** An account is excluded for a model when either is true:

- a **quota reading** says the pool that serves the model is used up: a
  window of its family (Gemini, or Claude & GPT) in
  `retrieveUserQuotaSummary` at 0%, or that model's own `quotaInfo` in
  `fetchAvailableModels` at 0% (or a reset time with no remaining fraction).
  The exclusion lasts until that window's reset;
- a **cooldown** for that (account, model) from a recent error, below.

Cooldowns are keyed by (account, model), never by family, so running out of
image quota does not stop text and the other way round, unless Google's own
quota reading says the whole family pool is empty. *(My call: Google's error
details name the model, and per-model quota exists.)*

**Cooldowns.** All are in memory. Quota windows are re-read from Google, so a
restart loses nothing important.

| Upstream result | Effect |
|---|---|
| Quota exhausted with a stated reset | That (account, model) is excluded until the reset: the maximum of all stated delays, capped at 24 h |
| Rate limit with a stated window of 30 s or more | That (account, model) is excluded for that window |
| 429 with no usable reset (the usual Gemini "Resource has been exhausted") | The bridge re-reads that account's quota (at most once a minute per account). If a pool is now at 0%, the quota-reading rule above applies. Otherwise that (account, model) rests **2 minutes**, and this request tries the next account. *(My call: a bare 429 can be a used-up window on free accounts; a short rest keeps the task in "waiting for quota" and resuming by itself instead of "needs you".)* |
| Model capacity, or 503 | That (account, model) is set aside for 2 minutes |
| Other 5xx, or a timeout | That account is set aside for 30 seconds |
| Licence gap for a model ("valid license") | That (account, model) is excluded until the next model refresh |
| Auth failure | Needs sign-in |
| Verification required | Blocked |

**One request.**

- Accounts are tried in order. On a rotating error, the bridge moves to the
  next account, as long as no bytes have reached Codex yet.
- Once a stream has started sending, an error ends the response with
  `response.failed`.
- Within one account, a 429 or 5xx is retried once on the sandbox host
  (`daily-cloudcode-pa.sandbox.googleapis.com`). An HTTP 200 with an empty
  stream is replayed up to 2 times.
- There are at most 8 upstream attempts per request.

**All out.** The turn must end, not sleep. Codex treats a 429 whose error
`type` is `usage_limit_reached` as final, and it sleeps until any
`Retry-After` it is given on other 429s. So:

- before the stream starts, the bridge answers HTTP 429 with
  `{"error":{"type":"usage_limit_reached","code":"usage_limit_reached",
  "message":"Every Google account that can use <model> is resting until
  <time>.","resets_at":<unix>}}` and **no** `Retry-After`;
- after the stream started, it sends `response.failed` with
  `error.code:"insufficient_quota"` and the same message.

The pipeline does not read this text: as today, it asks `WaitUntil(model)`
once the turn has ended.

Because every 429 now leads to an exclusion with a time, "every account is
out" always comes with a reset time, so `WaitUntil` holds and the task waits
and resumes by itself. Between attempts on different accounts the bridge
waits with backoff and jitter (base 100 ms, cap 2 s).

**Models.**

- Each account's models come from `fetchAvailableModels`, every 30 minutes
  and on Refresh.
- Wire tiers are collapsed to logical ids. Deny-listed and `isInternal`
  entries are dropped, and image-only models are kept out of the agent's list.
- `Models()` is the union over signed-in, not-blocked accounts, resting or
  not. Each entry has Google's display name as the label and the context
  window.

**Quota.**

- Each account's quota comes from `retrieveUserQuotaSummary`, which needs the
  `x-client-name`/`x-client-version` pair. It falls back to the per-model
  quota in `fetchAvailableModels`.
- Each window is shown as `{label, remaining, total:100, resetAt}`, for
  example "Gemini · 5h" or "Claude & GPT · weekly".

**`WaitUntil(model)`** returns true, with the earliest reset, when every
signed-in, not-blocked account that lists the model is excluded for it.

### 5. The Responses front (`/v1/responses`)

It covers only what Codex sends and needs, and is written fresh. Codex 0.171
always streams, sends `store:false` (so the whole history comes every turn),
`tool_choice:"auto"`, `include:["reasoning.encrypted_content"]` and
`prompt_cache_key`. Only `/v1/responses` is needed; Codex does not call
`/v1/models` for this provider, and OpenACE reads models through Go.

**Request in.** Unknown fields and unknown item or tool types are ignored.

- `model`, `input`, `tools`, `prompt_cache_key`. `instructions` is accepted
  but Codex sends its base instructions as the first `input` item, a
  `developer` message.
- `input` items: `message` (roles `user`, `assistant`, `developer`, `system`;
  content `input_text`, `input_image`, `output_text`), `function_call`
  (`arguments` is a JSON string, optional `namespace`), `function_call_output`
  and `custom_tool_call_output` (`output` is a string or an array of
  `input_text`/`input_image`), `custom_tool_call` (`input` is a raw string),
  `reasoning` (`summary`, `encrypted_content`).
- `tools`: flat `function` entries, `custom` freeform entries such as
  `apply_patch` (with a lark `format`), and `namespace` groups of function
  tools.

**Translation.**

- `developer`/`system` messages and `instructions` become
  `systemInstruction` (role `user`). `user` stays `user`; `assistant` becomes
  `model`.
- Consecutive `function_call`/`custom_tool_call` items become one `model`
  turn of `functionCall` parts; their outputs become one `user` turn of
  `functionResponse` parts in the same order, with the name looked up from
  the call id. An output that is not a JSON object is wrapped as
  `{"content": "<text>"}`; images in an output array become `inlineData`
  parts.
- A **custom tool** is declared as a function with one required string
  parameter `input`; its grammar goes into the description, since there is
  no grammar-constrained decoding. The model's call goes back to Codex as a
  `custom_tool_call` with that string.
- **Namespace** groups are flattened; a call to one of their tools goes back
  with its `namespace`.
- Tool schemas are flattened (unions reduced to their first object branch,
  type arrays to their first type), then reduced to Gemini's allowed keys.
- Every part list is non-empty (`[{"text":""}]` if needed).

**Thought signatures.**

- Each reasoning output item carries, in `encrypted_content`, an opaque blob
  the bridge made: the thought signature and the signatures of the function
  calls of that turn, keyed by call id. Codex echoes reasoning items back, so
  the bridge can replay signed thought parts and signed `functionCall` parts.
- When no signature is known (first turn, or Codex dropped it), for Gemini 3
  and later the first `functionCall` in each model turn gets
  `skip_thought_signature_validator`.
- On Claude routes, unsigned thought parts are dropped, and
  `toolConfig.functionCallingConfig.mode` is `VALIDATED`.
- Whether Codex echoes `encrypted_content` exactly is checked with a captured
  request (below).

**Envelope.**

```
{model, project, requestType:"agent", userAgent:"antigravity", requestId,
 request:{contents, systemInstruction, tools, toolConfig?,
          generationConfig{maxOutputTokens, thinkingConfig}, labels, sessionId}}
```

It is sent with the Antigravity User-Agent,
`antigravity/hub/<version> (aidev_client; os_type=<os>; arch=<arch>; cl=963137146)`.
Google checks only the version. The bridge pins `2.32.1` and, at start and
then once a day, reads the current version from Antigravity's auto-updater
manifest (the `version:` line), adopting it only if it is newer. A failure
keeps the pin. *(My call: a pinned version alone would break on the next
Antigravity release until OpenACE ships an update.)* Session state (trajectory, step
index, last response id) is kept per conversation for 30 minutes, keyed by
`prompt_cache_key`, or else the hash of the first user text.

**Stream out.** Codex builds its history only from
`response.output_item.done`, and stops reading at `response.completed`. The
bridge sends:

1. `response.created` and `response.in_progress`.
2. For each output item as it completes, in order: `output_item.added`, its
   deltas (`reasoning_summary_text.delta`, `output_text.delta`,
   `custom_tool_call_input.delta`), then `output_item.done`. Items are a
   `reasoning` summary, an assistant `message`, `function_call` (arguments as
   a JSON string) or `custom_tool_call`. Text streams as it arrives; each
   Cloud Code `functionCall` arrives whole. `output_index` is unique and
   increasing.
3. `response.completed` with `response.id` and usage: `input_tokens`,
   `output_tokens` (candidates plus thoughts), `total_tokens`,
   `input_tokens_details.cached_tokens`, `output_tokens_details.reasoning_tokens`.

Every event is `event: <type>` plus `data:` JSON carrying `type` and a
per-response `sequence_number`. Codex times out after 5 minutes without an
event, so during long thinking the bridge repeats `response.in_progress` every
60 seconds (SSE comment pings do not count).

Errors after the stream started end with `response.failed`
(`response.error.code`): `insufficient_quota` for "all out",
`rate_limit_exceeded` with "try again in N s" for a short limit,
`context_length_exceeded` when the prompt is too long, and a generic code for
anything else (Codex retries those up to 5 times). A stream that ends without
a finish reason also ends with `response.failed`. Before the stream, errors
are HTTP status + `{"error":{"type","code","message"}}`: 400
`context_length_exceeded` or `invalid_request_error`, 429 as above, 502 for
upstream failures. The bare top-level `error` event gsb sends is never used.

Call ids are made globally unique when Google gives none.

**Captured request.** Before the translator is finished, one real Codex
request is captured locally: Codex 0.171 with the bridge arguments, a
temporary `CODEX_HOME`, pointed at a local dump server, no network. It
confirms the tool list (whether `apply_patch` comes as `custom`), the leading
`developer` message, and whether `encrypted_content` comes back on the next
turn. The capture becomes a test fixture.

### 6. Images (`/v1/images/generations`)

**Request.** OpenAI shape: `prompt`, `size`, `n`, `model`,
`response_format`. An empty `model` means **`gemini-4-neon`**. The owner
changes it in the image engine's Model field, for example to
`gemini-3.1-flash-image`, the model Cartethyia uses.

**Upstream.** A stripped image envelope, with no tools, thinking, labels or
session. It is streamed with a 32 MiB event limit, and carries:

- `responseModalities: ["IMAGE"]` and `candidateCount: n`;
- `imageConfig.aspectRatio` from the size. OpenACE sends sizes such as
  `1080x1920` and `1080x1350`, so the size is reduced to the nearest ratio
  Gemini supports (1:1, 2:3, 3:2, 3:4, 4:3, 4:5, 5:4, 9:16, 16:9, 21:9). An
  `aspect_ratio` field, if sent, wins. *(My call: the OpenAI-only size table
  would make every production image square.)*
- the four harm categories, plus civic integrity, at `BLOCK_ONLY_HIGH`;
- a short image-generator system instruction.

**Answer.** `{created, data:[{b64_json}], model}`. Each `inlineData` part
becomes one image. There are no URLs, so there is no download step and no key
on a download.

**Zero images.** The answer is 502 with a clear message naming the model:
"gemini-4-neon returned no image. Set the Gemini Bridge engine's model to
gemini-3.1-flash-image and try again." There is no silent model fallback.
Whether neon returns images is part of the owner's live test.

Images use the same account pool and rotation as text, in the Gemini family.

### 7. Agent preset and launch

- The preset id stays `gemini-bridge`, because stored profiles, image engine
  rows and hooks already use it. Its display name becomes **Antigravity
  (bridge)**.
- The image engine keeps the id `gemini-bridge`. Its built-in name becomes
  "Antigravity bridge (local)" through `UpgradeBuiltins`.
- The Codex launch arguments are unchanged except `model_context_window`. The
  bridge passes the chosen model's context window from `Models()`, falling
  back to 1,000,000.
- Readiness, hooks, `waiting_quota` and `QuotaNote` are unchanged.

### 8. Agents page

- The Google accounts card keeps its list, statuses, quota lines, reorder,
  rename, delete and 60-second refresh. Its copy changes from "browser window"
  to the new sign-in steps above.
- A fix carried over from the gsb live test: after adding, signing in again
  or deleting an account, the agents list refreshes, including the "Needs a
  Google account" badge.

### 9. Removal of gsb

- Delete `internal/gembridge`, its `LICENSE` and `UPSTREAM.md`, the README
  credit, and the gsb-only dependencies.
- `app.Start` starts `agbridge` with `Home: <home>/antigravity-bridge`, the
  secrets box and the stored order.
- The server's `Bridge` interface swaps the cookie methods for the sign-in
  methods. Everything else stays.
- The README's bridge section is rewritten for Antigravity. It notes plainly
  that this uses the Antigravity client's sign-in, and the same quota as
  Antigravity on those accounts.

## What is left to the builder

- Exact Go types and file boundaries inside `agbridge`, following the table.
- How the system browser is opened on each OS, behind a function a test can
  replace.
- Exact Responses SSE event JSON, following what Codex accepts. The research
  notes and gsb's tested encoder are the reference. gsb is MIT, so small
  pieces may be adapted with credit until it is deleted.
- Exact quota labels.

## Owner's live test (where the build stops)

1. Add two Google accounts through the new sign-in.
2. Check that the Agents page shows status, quota and models, and that no
   token appears anywhere in the page, the network tab, the logs or `<home>`.
3. Run one short production on an Antigravity (bridge) profile with
   `gemini-4-neon`. Confirm tool calls (shell, apply_patch) work.
4. Generate an image with the Gemini Bridge engine on `gemini-4-neon`, and on
   `gemini-3.1-flash-image` if neon returns none.
5. Optional: exhaust or block one account and watch the next take over.
