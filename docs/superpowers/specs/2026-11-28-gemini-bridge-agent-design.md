# Gemini bridge agent: several Google accounts behind one agent

Date: 2026-11-28. Status: draft for the owner's approval.

This is project **B** of the multi-account work. Project **C** (Gemini
replaces ElevenLabs, PR #22) and project **A** (several Gemini/OpenAI keys
with failover, PR #26) come first. This design adds nothing to those keys.

## Why

The owner's words: productions often hit the subscription limit in the
middle ("sering kena limit langganan di tengah produksi"), and it is mostly
**agy** (Antigravity CLI). The owner wants it handled **fully automatically**.

The owner has several Google accounts. Those accounts are what Antigravity
normally uses. The owner wants them handled by **gemini-stealth-bridge (gsb)**
through its OpenAI-compatible API, and wants gsb **inside OpenACE**, not as a
separate program running on its own. Claude Code and Codex do not need
several logins and stay as they are.

agy cannot use gsb: agy 1.5.18 has no base-URL setting and only talks to
Google's own endpoints. So a new agent takes agy's seat: the **Codex CLI is
the hands** (shell, file edits, the `openace` commands) and **gsb is the
brain** (the model). Codex's own OpenAI login and quota are not used by this
agent.

### What the spike showed (2026-11-27/28)

Run in a temporary OpenACE home with the owner's spare Google account:

- Codex through gsb needs three Codex features off, or gsb rejects the
  request ("each tool must declare function.name"): `multi_agent`, `goals`
  and the `web_search` tool.
- The model must be one the account supports. With `gemini-4-carbon` (not on
  that account) the agent claimed it wrote files that did not exist and said
  it had no shell: 1 of 3 turns worked. With `gemini-4-neon`, a full
  **Carousel** production (Researcher, Scriptwriter, Designer with
  `openace image`, Composer with a Remotion render, Reviewer, Publisher)
  finished **every stage on the first attempt**, about 18 minutes.
- One full carousel used about **1070 of the 2400** units of the account's
  5-hour window (~45%) and about 1090 of the 48384 weekly pool. One account
  covers about two carousels per 5 hours, so several accounts matter.
- gsb's image generation made the image upstream but failed to download it
  (HTTP 502, no `b64_json`). OpenACE's `gemini-bridge` image engine also
  sends no key, while gsb requires one.

## Goals

- A new agent, **Gemini (bridge)**, usable in any role like the other agents:
  Codex runs the turn and the embedded bridge answers as the model.
- The bridge code lives in OpenACE and runs inside the OpenACE server
  process. No separate gsb install, port or login step outside OpenACE.
- The Agents page has a **Google accounts** section: add an account (sign in
  in a browser window OpenACE opens), see each account's status, quota and
  reset times, sign in again, rename, reorder, delete.
- Inside a turn, the bridge moves to the next account by itself when one
  runs out. The agent and the owner see nothing unless every account is out.
- When every account is out, the task waits and **resumes by itself** when
  the earliest quota resets. No click needed.
- The Agents page only offers models that at least one account supports.

## Non-goals

- Several logins for Claude Code or Codex (the owner said they are not
  needed).
- Changing or removing the **Antigravity CLI** agent, or touching the
  Antigravity desktop app or its login.
- Importing accounts from an existing standalone gsb or from the owner's
  daily Chrome profile. Accounts are added by signing in through OpenACE.
- gsb's own web UI, desktop UI, remote login helper, MCP endpoint, Docker
  files and command-line tool.
- Video generation through the bridge.
- Adding accounts on a machine without a browser, such as the parked Linux
  VPS plan (owner's decision: Mac first, VPS later). The account-import
  function stays separate from the browser login, so a way to add accounts
  there can come with the VPS project.
- Switching a role to a different agent profile when limits hit (the other
  approach below).

## Anti-goals (a failure even if it works)

- Cookies or any part of them reaching the UI, events, logs, prompts, error
  messages, the agent's environment or its session folder.
- Cookies stored in plain text on disk.
- The bridge reachable from anything but this computer, or without its key.
- A turn that silently runs on a different model than the one the profile
  names (the carbon failure). The bridge must refuse a substituted model,
  never pass it off.
- Changes to the owner's `~/.codex/config.toml` beyond what OpenACE already
  writes (its hook trust entries).
- Breaking the existing Codex, Claude Code or Antigravity agents.

## Constraints

- **Dependency exception (owner's decision):** the gsb code is copied in, with
  its libraries (bogdanfinn/tls-client, fhttp, utls, quic-go-utls and their
  indirect ones, about 20). This overrides "no new dependencies" for this
  project only. Anything gsb needs only for parts we drop is not added.
- gsb is MIT licensed: its `LICENSE` text and copyright stay with the copied
  code, and the README credits it.
- Upstream fixes are ported by hand. The copy records the upstream commit it
  came from (v0.4.5, `075da54`) and every local change.
- New migrations, if any, are appended at the end of `migrations` in
  `internal/store/store.go`.
- New user-facing text in English.
- Tests and manual checks run with a temporary `OPENACE_HOME` and a
  temporary `CODEX_HOME`, never the owner's `~/.openace` or `~/.codex`.
- Done means `go vet ./...`, `go test ./...`, `npx tsc -b` and
  `npx vitest run` pass, and the UI is checked in the browser.

## Approaches

1. **Copy the gsb code into OpenACE (picked by the owner).** One program,
   accounts managed from the Agents page, OpenACE reads quota and account
   state directly. Costs: about 27,000 lines of Go plus tests and ~20 new
   libraries come in, and upstream fixes must be ported by hand.
2. **Ship or download the gsb binary and run it as a child process.** Less
   code in the repo and upstream updates are a version bump. But OpenACE
   would manage a second program, its port and its admin key, and talk to
   it over HTTP. The owner wanted gsb not to run "on its own", and chose 1.
3. **No gsb: switch a role to a backup agent profile when its agent hits a
   limit** (for example agy, then Claude Code, then Codex). Uses only
   official tools. But it does not use the owner's several Google accounts,
   which is what the owner asked for. Before the neon spike it looked like
   the safer path. After the spike showed the bridge path can run a full
   production, the owner chose to write this design.

## Design

### 1. The copied bridge

- The gsb packages go under `internal/gembridge/`, keeping their split:
  `config`, `cookies`, `gemini`, `prompt`, `server`, `toolbridge`,
  `transport`. Import paths are rewritten. Logic changes are kept to what
  this design needs, so later upstream diffs stay readable.
- `internal/gembridge/UPSTREAM.md` holds the upstream URL, version and
  commit, the list of dropped parts, and the list of local changes. The MIT
  `LICENSE` sits next to it.
- Dropped: `cmd/gsb`, `webui`, the desktop UI and remote login helper, the
  `--import-chrome` path and the browser cookie-database readers
  (`internal/cookies/chrome_sqlite.go`, the only user of
  `golang.org/x/crypto` and `modernc.org/sqlite`, so neither is added), the
  admin web control plane's HTTP layer, the MCP endpoint, video generation.
- **Not dropped, turned into Go functions:** the account logic that upstream
  keeps in the parts above. Adding an account (staging folder, probe with
  one retry, id from the email, swapping the file in, reloading), deleting,
  reordering and unquarantining live in `handleAdminImportAccount` and its
  neighbours in `internal/server/admin.go`. The browser login hands its
  cookie header to the `--import-cookie` code (`runImportCookie` in
  `cmd/gsb/main.go`). OpenACE calls these as functions. The import function
  takes a cookie header and does not depend on the browser login, so the
  VPS project can reuse it.
- Two settings read the environment directly and are cut:
  `BRIDGE_DUMP_REQUEST` (writes request dumps to disk,
  `transport/client.go`) and `BRIDGE_DISABLE_IPV6`.
- Kept: `/v1/chat/completions`, `/v1/responses`, `/v1/models`,
  `/v1/images/generations`, account rotation, cookie rotation, quarantine,
  the downgrade check, quota reading, and the isolated-browser login
  (`cookies.RunIsolatedBrowserLogin`, which drives a disposable Chrome-family
  profile over its debugging port).
- gsb's own tests come along and must pass under `go test ./...`. Tests that
  need the network or a real browser are skipped unless an environment
  variable turns them on, as upstream does.

### 2. Running inside OpenACE

- The OpenACE server builds one bridge at start, from its settings (below),
  and stops it on shutdown. With no accounts it still runs and answers that
  no account is set up.
- The bridge is served on OpenACE's own listener under the path prefix
  **`/bridge/v1/`**, mapped to gsb's `/v1/` routes. No second port. *(My
  call: avoids clashing with a standalone gsb on port 20133 and keeps the
  bridge behind OpenACE's loopback-only listener.)*
- Every bridge request needs `Authorization: Bearer <bridge key>`. The key is
  random, made at each server start, kept only in memory, and never logged.
  A request without it gets 401.
- gsb's admin routes and account routes are not exposed over HTTP. OpenACE
  calls the bridge's Go functions directly for accounts, quota and login.
- Settings are fixed in code, not read from `BRIDGE_*` environment
  variables, so the owner's shell cannot change them by accident:
  - downgrade check on (`RejectDowngrade`, already upstream's default), so a
    substituted model is refused with a 429 instead of answered. The spike's
    carbon run had it on and nothing was logged as substituted, so what
    actually answered for carbon is unknown. The plan starts with a task that
    finds out (by asking for a model the account does not list, against a
    fake upstream and once against the real one with the owner's account).
    Whether `RejectLabelMismatch` must also be on follows from that. The
    guard before a turn starts (section 4) stays either way;
  - account strategy **fill-first, in the owner's order**: OpenACE passes
    the owner's order as gsb's `AccountPriority`, which `accountRanks`
    sorts by first. gsb still prefers a non-busy account, an account with a
    session-cache hit for the conversation, and sets aside an account that
    just failed for 60 seconds, so "first until it runs out" holds roughly,
    not exactly. That is fine (*my call*);
  - per-account rate limit at gsb's default (24 requests per minute);
  - request logging off.
- Bridge data lives in `<OPENACE_HOME>/gemini-bridge/`: one file per account
  and gsb's session cache, mode 0600.
- gsb has no label (the account id is made from the email). OpenACE keeps
  each account's label and position in a new table `bridge_accounts (id,
  label, position)`, one migration appended at the end of `migrations`.
  Cookies never go in the database.

### 3. Cookies encrypted at rest

- Account files and the session cache are sealed with OpenACE's existing
  `secrets.Box` (`internal/secrets`, the key in `<home>/secret.key`). The
  change sits in gsb's save and load functions (`SaveCredentialFile`,
  `LoadAccountFile`, the session cache writer), so the rest of gsb is
  unchanged.
- The account list the API returns carries only: id, label, Google email,
  status, the reason for that status, available models, quota windows
  (label, remaining, total, reset time), last used. Never cookies, tokens or
  headers.
- Showing the email is fine: it is the owner's own account shown locally,
  and it is how they tell accounts apart.

### 4. The new agent preset

- Preset `gemini-bridge`, name **Gemini (bridge)**, command `codex`, placed
  after Antigravity CLI in the Agents list.
- It launches Codex like the Codex preset (`--dangerously-bypass-approvals-
  and-sandbox`, model through `-c model="%s"`, OpenACE's Codex hooks and
  `TrustCodexHooks`), plus fixed arguments:
  - `--disable multi_agent --disable goals -c web_search="disabled"`;
  - `-c model_provider="openace-bridge"` and
    `-c model_providers.openace-bridge={name="OpenACE bridge",
    base_url="http://<OpenACE address>/bridge/v1", env_key=
    "OPENACE_BRIDGE_KEY", wire_api="responses"}`;
  - `-c model_context_window=1000000`.
- The launch environment gets `OPENACE_BRIDGE_KEY`. Codex's own login is not
  needed and not used.
- No effort setting (gsb does not support reasoning effort).
- Hook arguments and readiness switch on the preset id `"codex"`
  (`hookArgsFor`, `HooksFor` in `internal/agent/hooks.go`); the new id is
  added there too. Codex hooks stay off on Windows, as for Codex.
- Models come from the bridge: the union of models that every signed-in,
  not-blocked account supports, **resting or not** (*my call: otherwise the
  list empties and tasks fail whenever quota is out, which breaks "fully
  automatic"*), with gsb's labels. Starting a turn on a model no such
  account supports fails at once with a clear message ("No Google account
  can use gemini-4-carbon. Pick another model or add an account that has
  it.").
- The preset shows as not ready until Codex is on PATH **and** at least one
  Google account is added, each with its own hint.

### 5. Google accounts on the Agents page

A section under the Gemini (bridge) agent, sketched:

```
Google accounts                                   [Add account]
 1  Work        work@…     Ready      5h 1171/2400  resets 05:52   [↑][↓][Rename][Sign in again][Delete]
                                      Week 46919/48384 · models: neon, hydrogen
 2  Spare       spare@…    Resting until 10:52 (5h window used up)
 3  Old         old@…      Needs sign-in (Google ended the session)
```

- **Add account:** the owner types a label, OpenACE opens an isolated
  Chrome-family browser window on this computer, the owner signs in, the
  window closes, and the account appears. 5-minute timeout; the page shows
  "Waiting for sign-in…" with a Cancel button. Without Chrome, Chromium,
  Brave or Edge installed, the error says so.
- **Sign in again** runs the same flow for an existing account and replaces
  its cookies.
- Statuses: Ready; Resting until <time> (and why: 5h window or weekly pool);
  Needs sign-in (cookies rejected); Blocked (gsb quarantine, with its
  reason).
- Quota refreshes when the page opens, every 60 seconds while it is open,
  and on a Refresh button.
- Reorder, rename and delete work as in project A's Service keys card.
  Delete asks for confirmation and removes the account file.

### 6. When every account is out

- Inside a turn gsb already moves to the next account. Only when no account
  can serve the model does the bridge answer 429, and the Codex turn ends
  without a report.
- When a task on a Gemini (bridge) profile ends that way and the bridge says
  every account that supports the model is resting, the task does not go to
  "needs you". It goes to **Waiting for quota**, shown on the board as
  "Waiting for Google quota, resumes at 10:52".
- At the earliest reset time plus one minute, OpenACE retries the task by
  itself with a note telling the agent the turn was cut off by a quota pause
  and to continue from the files already written.
- A task that is about to start on a Gemini (bridge) profile while every
  account that supports its model is resting does not start a Codex session
  at all: it goes straight to Waiting for quota (*my call: no session that
  can only fail, and it does not hold a parallel-task slot*).
- The resume uses the existing `Engine.RetryWithNote`, whose accepted
  statuses gain the waiting one.
- The owner can still Retry now, switch the task to another profile, or
  stop it. Waiting tasks survive an OpenACE restart.
- Only pipeline tasks wait and resume. A Director or a manual session on a
  bridge profile just shows the bridge's error when quota runs out (*my
  call: Directors have no retry path, and this keeps the scope to
  productions*).
- To try first in the build: whether Codex fires its Stop hook or notify on
  a turn that failed with a 429, and how it treats an hours-long
  `retry-after`. If it does not end the turn, OpenACE must notice the
  bridge's "all accounts out" itself, or the session stays "working".
- Any other failure (bad model, sign-in needed on every account, a
  non-quota error) goes to "needs you" as today, with the bridge's reason in
  the note.

### 7. The Gemini Bridge image engine

- The builtin `gemini-bridge` image engine points at the embedded bridge
  with the bridge key, instead of `http://127.0.0.1:20133` without one.
  The address is worked out at call time (the desktop app falls back to a
  random port when 7878 is taken), not saved in the engine row.
  `image.OpenAI` adds `/v1/images/generations` to its base, so the base is
  `…/bridge`. The key goes only to the embedded bridge, as
  `openAIKeyAllowed` sends the OpenAI key only to api.openai.com. An engine
  row the owner edited keeps their base URL.
- The download failure from the spike is investigated and fixed in the
  copied code. If it cannot be fixed, the engine reports the bridge's error
  and the owner keeps using the Gemini API engine.

## What is left to the builder

- Exactly which gsb files the dropped parts cover, and whether
  `golang.org/x/crypto` and `modernc.org/sqlite` are still needed by gsb
  after the drop (OpenACE already has sqlite).
- How the server learns its own address for the provider `base_url`
  (including the desktop app's listener).
- How "Waiting for quota" is stored (task status, column, and how the timer
  is restored after a restart), following the pipeline's existing patterns.
- The exact bridge error that tells "every account is out" apart from other
  429s (gsb error codes such as `model_substitution` versus quota).
- UI layout details beyond the sketch, following the existing Agents page
  and Service keys card.
