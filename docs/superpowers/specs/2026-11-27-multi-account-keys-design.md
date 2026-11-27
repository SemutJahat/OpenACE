# Multiple accounts per service key (Gemini, OpenAI)

Date: 2026-11-27. Status: draft for the owner's approval.

Builds on project **C** (branch `semutjahat/multi-accounts-7e937d`), which
replaced ElevenLabs with Gemini (voices and `gemini-3.5-transcribe`) and
deleted the `elevenlabs` key. Only `gemini` and `openai` remain.

## Why

The owner hits per-account limits (rate limits and quotas) while producing
content. With several accounts per service, OpenACE can keep producing after
one account runs out: the limits add up.

This is project **A** of two. Project **B** (several logins for the agent
CLIs Claude Code, Codex and Antigravity/agy, each in its own config folder)
is a separate design that comes after A ships. Nothing here touches agent
profiles or agent logins.

## Goals

- Store several labelled keys (accounts) per provider: `gemini` and
  `openai`. Add, delete, relabel, replace a key, reorder.
- Every server-side API call picks the first usable account in order. When
  the provider answers that this account hit its limit, the server marks it
  as resting and retries the same call at once with the next account. The
  agent never sees the switch, only the final result.
- The Service keys tab shows each account's status: ready, resting (and
  until when, and why), or refused (key rejected).
- An existing single key becomes the first account, labelled `Default`,
  automatically. No key is lost.

## Non-goals

- Agent CLI accounts (project B).
- Round-robin load spreading. Ordered failover first; round-robin could be
  added later on the same table if per-minute limits turn out to be the
  real bottleneck.
- Choosing an account per production or per persona.
- Tracking usage or cost per account.
- The YouTube OAuth client and token, which also live in the `credentials`
  table: they stay exactly as they are.

## Anti-goals (a failure even if it works)

- A key value, or any part of it, reaching the UI, events, logs, prompts or
  error messages. The UI gets labels and status only, as today.
- A key lost during migration.
- Failing over on errors that are not about the account (a bad prompt, a
  500, a timeout): that would burn every account's quota on a request that
  can never succeed.
- Breaking `Server.Credential(ctx, provider)`: the sibling session
  `rea-visual` calls it.

## Constraints

- One new migration appended at the end of `migrations` in
  `internal/store/store.go`; existing migrations untouched.
- No new dependencies. New user-facing text in English.
- Rebase on `main` after project C merges.
- Gemini limits are per Google Cloud project, not per key: extra Gemini keys
  only add capacity if they come from different projects/accounts. The UI
  says so in one line of help text.

## Approaches considered

1. **Ordered failover with a resting period** *(chosen by the owner)*. Use
   the first account until it hits a limit, rest it, retry with the next.
   Predictable: backup accounts keep their quota, cost stays on one account
   as long as possible. Per-minute load is not spread.
2. **Round-robin.** Each call takes the next account, with failover as a
   fallback. Spreads per-minute limits, but drains every account at once,
   blurs cost, and a broken key fails a share of calls before failover.
3. **One active account, switched by hand.** Simplest, but adds no capacity
   without the owner stepping in, which defeats the goal.

## Design

### Storage

New table, added by the new migration:

```
credential_accounts (
  id TEXT PRIMARY KEY,
  provider TEXT NOT NULL,
  label TEXT NOT NULL,
  value BLOB NOT NULL,        -- sealed with Secrets, as today
  position INTEGER NOT NULL,  -- failover order, 0 first
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
)
index on (provider, position)
```

The same migration copies each `credentials` row whose provider is
`gemini` or `openai` into `credential_accounts` (label
`Default`, position 0, id from `lower(hex(randomblob(8)))`, both times from
the old `updated_at`) and then deletes those two rows from `credentials`,
in one transaction. The old table keeps the YouTube rows. The sealed bytes
are copied as is: no decryption needed.

Store functions (in `internal/store/credentials.go`): list accounts for a
provider in position order (without values for the listing; with the value
for the server's key lookup), create (appended at the end), update label
and/or value, delete, reorder (a full list of ids for the provider), delete
all for a provider. Labels are trimmed, 1 to 60 characters, and unique per
provider (case-insensitive).

### Failover

In `internal/server` a small account pool keeps, in memory and guarded by a
mutex, per account **and use**: resting-until time, why (rate limit, quota,
refused), the provider's (key-free) message, and last-used time. A restart
clears it. *(Builder's call, from the review:)* limits are not per account
but per model or endpoint (a Gemini key can have TTS quota left after its
image quota is gone), so a rest applies to one use: `image`, `tts` or
`stt`. An account resting
for `image` is still tried for `tts`.

The single entry point for calls is a helper of this shape (name is the
builder's call):

```go
func (s *Server) WithAccount(ctx context.Context, provider, use string,
    call func(key string) error) error
```

It is exported on purpose *(builder's call)*: the sibling session
`rea-visual` can switch its own provider calls to it and get failover. The
shared notes folder gets a short note saying so.

It loads the provider's accounts in order, skips resting ones, decrypts and
calls. Then:

- success: record last used, return.
- an account fault (below): rest the account, try the next one.
- any other error: return it unchanged, no failover.
- no account at all: today's "key not set" error (`ErrNoCredential`).
- every account resting or refused: a clear error naming the provider, the
  number of accounts, and when the next one is free, e.g.
  `all 3 gemini accounts are resting after hitting their limit; the next is free in 42s`.
  It does not wait and does not call the provider.

Failover happens per provider call, so a long TTS job or a batch of images
can move to the next account part-way through. The call's existing timeout
context covers all attempts together.

Account faults and resting periods (constants, the builder may tune):

| Answer | Kind | Rests for |
|---|---|---|
| 429 from any provider (rate limit, too many concurrent requests) | rate limit | 1 minute |
| Gemini 429/403 whose message or details say a daily quota (`PerDay`, "per day") is exhausted | quota | 1 hour |
| 401/403 key refused, Gemini 400 `API_KEY_INVALID` | refused (for that use) | until the key is replaced or the account deleted, or a restart |

To classify, the provider packages must expose the HTTP status and the
reason, which today are partly lost:
- `internal/tools/image`: `ProviderError` carries no status. Add one.
- `internal/tools/tts`: `APIError` has `Status`; add the Gemini reason.
- `internal/tools/stt`: already a typed `APIError{Status, Reason}` since
  project C.

A small interface implemented by these error types (for example a method
reporting refused / rate-limited / quota) keeps the server's classifier free
of per-package type switches. The exact shape is the builder's call.

Calls that go through the helper:
- image engine `gemini` and `openai` (OpenAI only when its key would be
  sent at all, see `openAIKeyAllowed`; a keyless local bridge is called
  directly, as today);
- Gemini TTS and Gemini Transcribe in `tts`, and Gemini Transcribe in
  `transcribe` and `fetch`. (The voice list is static since project C and
  calls no provider.)

Checks that only ask "is a key set?" (`schedule_blocks.go`,
`titlevideo.go`, the setup status) keep working: a key is set when the
provider has at least one account.

`Server.Credential(ctx, provider)` keeps its signature and returns the key
of the first account that is neither resting nor refused for any use (or
the first account if none is), so existing and sibling callers keep
working. Calls made with it get no failover.

### HTTP API

Kept, for the Setup page and compatibility:
- `GET /api/credentials` keeps `provider`, `set`, `updatedAt` (latest of the
  provider's accounts) and adds `accounts: [{id, label, position,
  updatedAt, lastUsedAt?, rests: [{use, kind: "rate"|"quota"|"refused",
  until?, message?}]}]`. An account with no rests is ready. Never a value or
  part of one.
- `PUT /api/credentials/{provider}` with `{value}`: replaces the first
  account's key, or creates a `Default` account if there is none.
- `DELETE /api/credentials/{provider}`: deletes all of the provider's
  accounts.

New:
- `POST /api/credentials/{provider}/accounts` `{label, value}`: appends.
- `PATCH /api/credentials/{provider}/accounts/{id}` `{label?, value?}`.
  A new value clears the account's resting/refused state.
- `DELETE /api/credentials/{provider}/accounts/{id}`.
- `PUT /api/credentials/{provider}/order` `{ids: [...]}`: must list exactly
  the provider's account ids.

Errors follow the existing style (400 for an unknown provider, an empty
value, a bad or duplicate label, unknown ids; 503 without Secrets).

### UI (Service keys tab, `ToolSettings.tsx` `Credentials`)

One section per provider, accounts listed in failover order:

```
Gemini                                     2 accounts
  1  Default        Ready        Used 14:02    [↑][↓] [Rename] [Replace key] [Delete]
  2  Project B      Resting until 14:05 · rate limit   [↑][↓] [Rename] [Replace key] [Delete]
  [ Label ______ ] [ Key ••••••••• ] [Add account]
  Extra Gemini keys only add capacity if they come from different Google Cloud projects.
```

- Status per account: Ready, or one line per rest, e.g. "Images: resting
  until 14:05 (quota)" or "Speech-to-text: refused", with the provider's
  message below.
- Delete asks for confirmation (it removes the stored key).
- Values are cleared from the inputs after sending, as today.
- The status refreshes when the tab is opened and after each action; no
  polling is required (the builder may add a light refresh while an account
  is resting).

`Setup.tsx` keeps using the compatible routes and needs no change. The Image
engines and Voice tabs need no change unless the builder finds a key-status
dependency.

## Tests (fake servers, `httptest`)

- Migration: a database with old `gemini`/`openai` rows and
  YouTube rows migrates to accounts labelled `Default` with the same sealed
  bytes; YouTube rows untouched; `Credential` still returns the same key.
- Failover per provider: the first key gets a 429 (or quota / refused), the
  second succeeds; the result is written once; the first is resting with
  the right reason; the next call skips it.
- No failover on a 400 bad request or a 500: one call, error returned.
- All accounts resting: clear error, no provider call.
- Gemini 429 with a per-day quota is a quota fault, a plain 429 a rate limit.
- API: add, relabel, replace, reorder, delete; listings never contain a key;
  `PUT/DELETE /api/credentials/{provider}` compatibility.
- Web: vitest for the new parsing in `api.ts` and the Credentials list.

## Left to the builder

Names of functions and types, the error-classification interface, exact
resting constants, the minor layout of the account rows (the `ui-compact`
session may restyle classes), and whether the Gemini daily-quota detection
reads the message, the `details`, or both.
