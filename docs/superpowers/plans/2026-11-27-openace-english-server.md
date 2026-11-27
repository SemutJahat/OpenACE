# English server, CLI and desktop messages (PR 2 of 4) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every message the Go code can show a person (API errors, task notes and notices, CLI output and usage, log lines, desktop dialogs and tray menu) is English.

**Architecture:** A translation pass over Go packages, no new layer. Tasks 1–4 run in parallel, one subagent each, over disjoint files, each updating the tests of its own files. Task 5 is the lead's integration (cross-package test assertions, the web side of two server strings), review and verification.

**Tech Stack:** Go (net/http server, `openace` CLI, MyGo desktop app), React/Vitest for two web touch points.

**Spec:** `docs/superpowers/specs/2026-11-27-openace-english-only-design.md` (sections "PR 2", "Constraints", "Glossary"). Executors read both. PR 1 (`docs/superpowers/plans/2026-11-27-openace-english-ui.md`) is merged; the web UI is English.

## Global Constraints

- English, US spelling. Keep each message's existing casing style: a Go error that starts lowercase stays lowercase (`"profile not found"`), a sentence shown as-is (notes, dialogs, notices) keeps its capital. No trailing period on Go errors unless the original had one.
- Use the spec's Glossary. Name pages by their UI titles: "Agents page", "Personas page" (PR 1 renamed them). A term not in the Glossary: pick the plain English word and list it in your report.
- Translate meaning, keep every format verb (`%s`, `%d`, `%w`, `%q`), number, unit, path, URL, flag, command and product name exactly. Do not reorder `%` verbs without reordering their arguments.
- Never change identifiers: JSON fields, setting keys, column keys, status values, team/role/stage IDs, file names, CLI command and flag names, env vars, socket action names.
- Error identity must not change: sentinel errors stay the same variables, `errors.Is`/`%w` wrapping stays, `strings.TrimPrefix(err.Error(), X.Error()+": ")`-style code keeps working because both sides change together.
- Out of scope here (PR 3): `internal/catalog/prompt.go`, `roles.go`, `teams.go`, built-in skills, `internal/render/template/**` (including `scripts/render.mjs`), image-engine seed prompts in `internal/tools/image/engine.go` seeds, and the agent-session markers `[OpenACE] ` / `[Pemilik] ` plus `prefixMasks` and the "skipped notices" line in `internal/server/director.go` (the Director prompt explains those markers, so they change with it).
- Translate Indonesian comments and test failure messages (`t.Fatalf`, `t.Errorf`) in files you touch.
- Subagents do not commit, do not dispatch subagents, edit only their listed files. The lead commits only when the owner asks; English conventional commit ending `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`; never stage `.DS_Store`, `.claude/`, `web/tsconfig.tsbuildinfo`.

### Strings the web client already mirrors (exact text)

| Go location | English text (verbatim) |
|---|---|
| `internal/tools/fetch/url.go` `ErrBadURL` | `links must be from YouTube, TikTok, or Instagram` |
| `internal/server/productions.go` source-URL limit | `at most %d reference links` |
| `internal/server/uploads_api.go` `errNotVideo` | `the file must be an MP4, MOV, or WebM video` |
| `internal/server/uploads_api.go` `errVideoTooBig` | `the video is larger than 500 MiB` |
| `internal/server/uploads_api.go` video limit | `at most %d reference videos` |
| `internal/server/credentials_api.go` `noCredentialError` | `the %s key is not set on the Agents page` |

Every message that today says "halaman Agent" says "Agents page" (the Content Planner shows a button when a schedule block mentions it; Task 5 changes that match).

## Review Focus

1. **Stored notes from before the upgrade.** `sessionEndNoted` (`internal/pipeline/engine.go`) matches suffixes of notes already in the database. After translation it must still recognize the old Indonesian suffixes (`sesi berakhir`, `sesi hilang saat server mati`) as well as the new ones, or tasks that were waiting at upgrade get a duplicate "session ended" note. Task 3 pins this with a test.
2. **Messages assembled from parts.** Notes joined with `addNote` ("; "), `labelText` ("label: note"), wrapped errors (`"%w: ..."`), and CLI lines built from server fields must still read as one English sentence. Review checks a few rendered examples per task.
3. **Cross-package assertions.** A test in one package may assert a message produced in another (server tests asserting pipeline or tool errors). Each task fixes its own packages' tests; Task 5 runs the full suite and fixes the rest.
4. **Agent-readable CLI output.** Agents parse `openace` output. Translate wording only; keep line shapes, separators (` · `), JSON output and exit codes.
5. **Two-sided strings.** The mirrored strings above and the "Agents page" match must be byte-identical on both sides, or the client and server show different text for the same error and the planner button disappears.

---

### Tasks 1–4: shared steps

- [ ] **Step A: Update test expectations first** in the task's test files to the English text. Run the task's packages (`go test ./<pkg>/...`). Expected: the changed assertions FAIL.
- [ ] **Step B: Translate the task's files** under the Global Constraints.
- [ ] **Step C: Run** `go vet ./<pkgs>` and `go test ./<pkgs>`. Expected: PASS, except assertions in test files the task does not own (list them in the report).
- [ ] **Step D: Leftover search over the task's files:**
  ```bash
  grep -nwiE "belum|gagal|tidak|sedang|silakan|pilih|simpan|hapus|kamu|yang|untuk|dengan|dari|atau|harus|wajib|bukan|sudah|bisa|tugas|peran|produksi|pemakaian|kunci|dikenal|kosong|terlalu|ditemukan|dipakai|lagi|halaman|pasang|sambungkan|catatan|pemilik" <files>
  ```
  Expected: only identifiers and the out-of-scope items named in Global Constraints.
- [ ] **Step E: Report** to the given file: files changed, new terms, anything unsure, assertions in other packages that will need updating.

### Task 1: Server API, part one

**Files:** `internal/server/` `agentsock.go`, `api.go`, `assets_api.go`, `catalog_api.go`, `credentials_api.go`, `director.go` (except the markers named in Global Constraints), `export_api.go`, `files.go`, `masterdata_api.go`, `masterdata_jobs.go`, `personas_api.go`, `pipeline.go`, `plans_api.go`, `plans_files.go`, `prereqs_api.go`, `productions.go`.
**Tests:** `agentsock_test.go`, `assets_test.go`, `busy_test.go`, `catalog_api_test.go`, `credentials_test.go`, `director_test.go`, `export_api_test.go`, `masterdata_api_test.go`, `masterdata_jobs_test.go`, `persona_voice_test.go`, `personas_api_test.go`, `plans_api_test.go`, `plans_status_test.go`, `prereqs_api_test.go`, `productions_test.go`, `revision_api_test.go`.
**Pinned:** `noCredentialError` and the source-URL limit from the table. Director retry header `"Catatan dari Director:\n"` → `"Note from the Director:\n"`. The plan production title `"Rencana konten: %s, %s–%s"` → `"Content plan: %s, %s–%s"`.

### Task 2: Server API, part two, and agent tool endpoints

**Files:** `internal/server/` `render_api.go`, `schedule.go`, `schedule_blocks.go`, `server.go`, `setup_api.go`, `term.go`, `titlevideo.go`, `uploads_api.go`, `youtube_api.go`, `tools.go`, `tools_asset.go`, `tools_export.go`, `tools_fetch.go`, `tools_frames.go`, `tools_image.go`, `tools_masterdata.go`, `tools_plan.go`, `tools_render.go`, `tools_transcribe.go`, `tools_tts.go`, `tools_tts_gemini.go`.
**Tests:** `schedule_api_test.go`, `schedule_blocks_test.go`, `schedule_test.go`, `server_test.go`, `setup_api_test.go`, `titlevideo_test.go`, `trust_test.go`, `uploads_api_test.go`, `youtube_api_test.go`, every `tools_*_test.go`.
**Pinned:** the three `uploads_api.go` strings from the table. `"UI belum di-build"` → `"UI not built"`.

### Task 3: Engine, agent CLI, export, library and skills errors

**Files:** `internal/pipeline/*.go`, `internal/agentcli/agentcli.go`, `internal/export/*.go`, `internal/catalog/library.go` (errors only), `internal/skills/skills.go`, `internal/skills/upgrade.go` (comments only).
**Tests:** `internal/pipeline/*_test.go`, `internal/agentcli/agentcli_test.go`, `internal/export/export_test.go`, `internal/catalog/library_test.go` (only assertions on `library.go` errors; leave role/prompt data assertions to PR 3), `internal/skills/skills_test.go`.
**Pinned:**
- Engine notes: `required artifact missing: `, `turn ended without a report`, `session ended without a report`, `session ended`, `stopped by the owner`, `session lost when the server stopped`, `couldn't start the session: `, `review.json is invalid: `, `waiting for the owner's final approval`, `Reviewer asked for a revision, waiting for the owner's decision`, `approved by the owner`.
- `outcomeLabels`: Done, Partly done, No result, Blocked, Refused, Failed. `statusLabels`: Backlog, Queued, In progress, Needs you, Done, Failed (same as the UI board).
- `sessionEndNoted(note string) bool` returns true for a note ending in `session ended`, `session lost when the server stopped`, `sesi berakhir` or `sesi hilang saat server mati`. Test:

```go
func TestSessionEndNotedLegacy(t *testing.T) {
	for _, n := range []string{"session ended", "x; session lost when the server stopped", "sesi berakhir", "x; sesi hilang saat server mati"} {
		if !sessionEndNoted(n) {
			t.Errorf("sessionEndNoted(%q) = false", n)
		}
	}
	if sessionEndNoted("turn ended without a report") {
		t.Error("an unrelated note counts as session ended")
	}
}
```
- CLI: usage lines start `usage: openace ...`; `director status` line shape unchanged.

### Task 4: Tools, render runner, app, store and platform

**Files:** every non-test `.go` file with Indonesian text under `internal/tools/**` (except the image-engine seed prompt and seed names in `internal/tools/image/engine.go`: leave the seed data, translate errors and logs), `internal/render/*.go` (not `internal/render/template/**`), `internal/app/*.go`, `internal/store/*.go`, `internal/masterdata/*.go`, `internal/assets/*.go`, `internal/desktop/*.go`, `internal/session/*.go`, `internal/loginpath/*.go`, `internal/agent/*.go`, `internal/secrets/*.go`, `cmd/openace-app/*.go`.
**Tests:** the `_test.go` files in those packages.
**Pinned:** `ErrBadURL` from the table. `render.ErrNotReady` → ``Remotion is not set up; press "Set up Remotion" on the Agents page`` (match the button label in `web/src/components/RemotionSetup.tsx`; read it). Desktop tray: `Open OpenACE`, `Quit`; quit dialog buttons `Quit`, `Cancel`; retry dialog buttons `Try again`, `Quit`.

### Task 5: Lead integration, review and verification

- [ ] **Step 1: Web side.** In `web/src/pages/ContentPlanner.tsx`, change `block.includes("halaman Agent")` to `block.includes("Agents page")`. Check `web/src/api.ts` mirror strings equal the table byte for byte.
- [ ] **Step 2: Full Go suite.** `go vet ./... && go test ./...`. Fix cross-package assertions the reports listed. Expected: ok everywhere.
- [ ] **Step 3: Web checks.** `cd web && npx tsc -b && npx vitest run`. Expected: clean.
- [ ] **Step 4: Leftover search** over all non-test Go files outside the PR 3 scope with the Step D word list. Expected: identifiers and PR 3 items only.
- [ ] **Step 5: Review the diff** (whole-branch reviewer on the most capable model): meaning kept, format verbs and arguments intact, terms consistent with the UI, CLI line shapes unchanged, Review Focus items.
- [ ] **Step 6: Browser and binary check.** `make build`, run the binary on a free port with a scratch data folder (`OPENACE_HOME` or the flag `serve` takes; check `openace serve -h`), trigger a few errors from the UI (an invalid source link, a missing-key action) and read the toasts. Expected: English, and the Content Planner "Open the Agents page" button still appears for a block that mentions the Agents page (unit-check the match if no such block is reachable).
- [ ] **Step 7: PR** only when the owner asks: commit `feat: translate server, CLI and desktop messages to English`, push `feat/english-server`, open the PR against `main`.
