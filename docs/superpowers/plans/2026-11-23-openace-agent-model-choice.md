# Agent Model Choice Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Pick an agent profile's model from the list the CLI reports, and edit existing profiles.

**Architecture:**
- `internal/agent` learns how to list each preset's models: run the CLI's list command, or use fixed hints.
- The server exposes that list and a profile update route.
- The Agents page uses one profile form for create and edit, with a model dropdown.

**Tech Stack:** Go 1.27 (net/http, os/exec, SQLite store), React + TypeScript + shadcn/ui, vitest.

**Spec:** `docs/superpowers/specs/2026-11-23-openace-agent-model-choice-design.md`

## Global Constraints

- No new Go or npm dependencies. Radix Icons only. Use the existing shadcn components in `web/src/components/ui/`.
- UI copy and server error messages are in Indonesian.
- Agents never see provider keys. Listing models runs the CLI directly and involves no agent session.
- `GET /api/agents/{id}/models` returns `{models: [{id, label}], source: "cli"|"preset"|"none", error?: string}`:
  - an unknown agent gives 404;
  - a CLI that fails, is missing, or times out gives 200 with `models: []` plus `error`.
- The CLI list command times out after 30 seconds.
- Model list commands and hints:
  - Antigravity runs `{"agy", "models"}`;
  - OpenCode runs `{"opencode", "models"}`;
  - Claude Code uses the hints `fable`, `opus`, `sonnet`, `haiku`;
  - Codex has neither.
- Parsing:
  - read stdout only;
  - each line splits into an id (the text before the first tab) and a label (the rest, trimmed; an empty label means the id);
  - skip blank lines, ids containing whitespace, and repeated ids.
- `PUT /api/profiles/{id}` takes `{name, model, effort, extraArgs}`:
  - `agentId` in the body is ignored;
  - a blank name becomes the preset name;
  - an unknown id gives 404, and success gives 200 with the profile.
- Profile changes apply to sessions started afterwards.
- Never stage `.DS_Store`, `.claude/`, `.superpowers/`, `web/tsconfig.tsbuildinfo`. After a web build, run `git checkout web/dist/.gitkeep`.
- Commit messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus

- `agy models` prints `Fetching available models...` before the list. That line must not become a model (Task 1 parser test).
- A CLI that hangs must time out instead of hanging the request (Task 1 test, with a shortened timeout).
- A CLI writing noise to stderr must not leak into the list (Task 1 test).
- A profile whose saved model is missing from the CLI list must still show that model as selected, not silently switch to Default (Task 3 helper test).
- A whitespace-only name on edit must become the preset name, not an empty name (Task 2 test).

---

### Task 1: List models per agent preset

**Files:**
- Modify: `internal/agent/presets.go`
- Create: `internal/agent/models.go`
- Test: `internal/agent/models_test.go`

**Interfaces:**
- Produces:
  - `type Model struct{ ID, Label string }`
  - `func ParseModels(out string) []Model`
  - `func ListModels(ctx context.Context, p Preset) (models []Model, source string, err error)`
    - `source` is `"cli"`, `"preset"` or `"none"`.
    - When `err != nil`, `source` is still `"cli"` and `models` is empty.
  - `var modelListTimeout = 30 * time.Second`
  - `Preset` gains `ModelList []string` and `ModelHints []string`.

- [ ] **Step 1: Write the failing tests** in `internal/agent/models_test.go`:
  - `TestParseModels`:
    - Input: `"Fetching available models...\ngemini-4-neon-high\tGemini 4 Neon (High)\n\nclaude-opus-5-5-low\tClaude Opus 5.5 (Low)\nbare-id\ngemini-4-neon-high\tdup\n"`.
    - Expect exactly `[{gemini-4-neon-high, Gemini 4 Neon (High)}, {claude-opus-5-5-low, Claude Opus 5.5 (Low)}, {bare-id, bare-id}]`.
  - `TestListModelsCLI`:
    - Write a fake `agy` script into a temp dir and set `PATH` to that dir. The script prints `gemini-4-neon-high\tGemini 4 Neon (High)` to stdout and `warn: x\ty` to stderr.
    - Use `Find("antigravity")`, then `ListModels`.
    - Expect source `cli`, a nil error, and one model with id `gemini-4-neon-high`.
  - `TestListModelsCLIFails`: the fake `agy` prints `boom` to stderr and runs `exit 3`. Expect source `cli`, empty models, and a non-nil error whose message contains `daftar model`.
  - `TestListModelsTimeout`: set `modelListTimeout = 100 * time.Millisecond` and restore it with `t.Cleanup`. The fake `agy` runs `sleep 5`. Expect an error within 2 s and empty models.
  - `TestListModelsMissing`: set `PATH` to `""`. `antigravity` gives an error containing `agy tidak ditemukan di PATH`.
  - `TestListModelsHintsAndNone`:
    - `claude` gives source `preset` with ids `[fable opus sonnet haiku]` and each label equal to its id.
    - `codex` gives source `none`, empty models, and a nil error.

- [ ] **Step 2: Run** `go test ./internal/agent/ -run 'ParseModels|ListModels'`. Expect a build failure: `ParseModels`/`ListModels` undefined.

- [ ] **Step 3: Implement**
  - Add the preset fields and their values, per the constraints.
  - Write `models.go`:
    - `exec.LookPath(p.ModelList[0])`. If it is not found, return the error `"<cmd> tidak ditemukan di PATH"`, the same wording as `Detect`.
    - Run `exec.CommandContext` with `modelListTimeout`, and read `Output()` for stdout only.
    - On timeout (`ctx.Err() == context.DeadlineExceeded`), return `"daftar model tidak keluar dalam 30 detik"`, with the number taken from the timeout. Any other failure returns `"gagal mengambil daftar model: <err>"`.
    - Set `cmd.WaitDelay`, so a child process that keeps stdout open cannot hang `Output()` after the kill.

- [ ] **Step 4: Run** `go test -race ./internal/agent/`. Expect PASS.

- [ ] **Step 5: Commit** `feat(agent): list models per preset`.

### Task 2: Models route and profile update

**Files:**
- Modify: `internal/store/profiles.go`, `internal/server/api.go`, `internal/server/server.go` (routes next to the other profile routes)
- Test: `internal/server/server_test.go` (next to `TestAgentsAndProfiles`), plus a store test next to existing profile store tests if any (else in `internal/store`'s existing test file for profiles)

**Interfaces:**
- Consumes: `agent.ListModels`, `agent.Model` (Task 1).
- Produces:
  - `func (s *Store) UpdateProfile(ctx context.Context, p AgentProfile) (AgentProfile, error)`:
    - updates `name, model, effort, extra_args` by `p.ID`;
    - keeps `agent_id` and `created_at`;
    - returns the stored row, or `ErrNotFound`.
  - Routes:
    - `GET /api/agents/{id}/models`, which returns `{"models":[{"id","label"}],"source","error"?}` with `models` always an array, never null;
    - `PUT /api/profiles/{id}`.

- [ ] **Step 1: Write the failing tests:**
  - `TestUpdateProfile` (store):
    - create a profile, update it with a new name, model `gemini-4-neon-high`, effort `high` and args `["--x"]`;
    - `GetProfile` returns the new values with the same `AgentID` and `CreatedAt`;
    - updating id `nope` gives `ErrNotFound`.
  - `TestAgentModels` (server):
    - with `PATH` set to a temp dir holding a fake `agy` that prints `gemini-4-neon-high\tGemini 4 Neon (High)`, `GET /api/agents/antigravity/models` gives 200, `source:"cli"`, and the single model;
    - `claude` gives `source:"preset"` with 4 models;
    - `codex` gives `source:"none"` with `models` equal to `[]` (check the raw body contains `"models":[]`);
    - with `PATH` set to `""`, `antigravity` gives 200, empty models, and an `error` containing `agy tidak ditemukan`;
    - `nope` gives 404.
  - `TestUpdateProfileAPI` (server):
    - create a codex profile, then `PUT` `{name:"  ", agentId:"claude", model:"m1", effort:"high", extraArgs:["--a"]}`;
    - expect 200 with name `Codex`, agentId still `codex`, model `m1`;
    - `GET /api/profiles` shows the change;
    - `PUT /api/profiles/nope` gives 404.

- [ ] **Step 2: Run** `go test ./internal/store/ ./internal/server/ -run 'UpdateProfile|AgentModels'`. Expect FAIL (method or route missing).

- [ ] **Step 3: Implement**
  - Implement `UpdateProfile`.
  - Add `updateProfile`, reusing `createProfile`'s trimming and blank-name rule. Look up the existing profile first to know its preset.
  - Add `agentModels`.
  - Register both routes.

- [ ] **Step 4: Run** `go vet ./... && go test -race ./internal/store/ ./internal/server/ ./internal/agent/`. Expect PASS.

- [ ] **Step 5: Commit** `feat(server): agent model list and profile update`.

### Task 3: Agents page: model dropdown and edit

**Files:**
- Modify: `web/src/api.ts`, `web/src/pages/Agents.tsx`, `README.md` (section "Halaman Agent": profiles can be edited, Model is a dropdown from the CLI)
- Create: `web/src/components/ProfileForm.tsx`, `web/src/modelChoices.ts`
- Test: `web/src/modelChoices.test.ts`

**Interfaces:**
- Consumes: the routes from Task 2.
- Produces:
  - In `api.ts`:
    - `interface AgentModel { id: string; label: string }`
    - `interface AgentModels { models: AgentModel[]; source: "cli" | "preset" | "none"; error?: string }`
    - `listAgentModels(agentId: string): Promise<AgentModels>`
    - `updateProfile(id: string, p: Omit<NewProfile, "agentId">): Promise<Profile>`
  - In `modelChoices.ts`: `modelChoices(models: AgentModel[], current: string): AgentModel[]`. It returns the list unchanged when `current` is `""` or already listed. Otherwise it returns `[{id: current, label: current}, ...models]`.
  - Select sentinel values: `DEFAULT_MODEL = "__default__"`, `OTHER_MODEL = "__other__"`.

- [ ] **Step 1: Write the failing test** `web/src/modelChoices.test.ts`:
  - `current` `""` returns the list unchanged.
  - A listed `current` returns the list unchanged.
  - An unlisted `current` (`"my-model"`) is prepended with label `"my-model"`.

- [ ] **Step 2: Run** `cd web && npx vitest run src/modelChoices.test.ts`. Expect FAIL (module missing).

- [ ] **Step 3: Implement**
  - Add `modelChoices` and the `api.ts` additions.
  - `ProfileForm` props: `{ agents: AgentInfo[]; initial?: Profile; onSaved: () => void }`.
    - With `initial`, the agent select is disabled and saving calls `updateProfile`. Otherwise saving calls `createProfile`.
    - Model select order:
      1. "Default (bawaan CLI)";
      2. `modelChoices(...)` items shown as `label` (with the id muted when it differs);
      3. "Lainnya…", which reveals the existing text Input.
    - Load `listAgentModels` whenever the agent changes. Show "Memuat model…" while loading, and show `error` in small muted text under the select.
  - `Agents.tsx`:
    - The "Profil baru" card renders `<ProfileForm>`.
    - Each profile row gets an **Ubah** button (outline, sm) next to **Hapus**. It opens a `Dialog` titled "Ubah profil" containing `<ProfileForm initial={p}>`, which closes and reloads on save.
    - The success toasts are `Profil <name> disimpan.` and `Profil <name> diperbarui.`.
  - Update the README.

- [ ] **Step 4: Run** `cd web && npx vitest run && npx tsc -b && npm run build`, then `git checkout web/dist/.gitkeep`. Expect all to pass.

- [ ] **Step 5: Commit** `feat(web): model dropdown and profile edit`.
