# English UI (PR 1 of 4) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every visible string in the web UI (`web/src`, `web/index.html`) is English; no Indonesian is left in `web/src`.

**Architecture:** A pure translation pass, no i18n layer. Task 1 adds one tiny shared helper (English plurals) and runs alone. Tasks 2–5 then run in parallel, one subagent each, over disjoint file groups, each updating the tests of its own files. While they run, `npx tsc -b` may fail on the `formatDateLong` rename (Task 2 renames, Tasks 3–5 update their callers); each task runs only Vitest, and Task 6 runs the type check once all are done. Task 6 is the lead's review and verification of the whole diff.

**Tech Stack:** React 19, TypeScript, Vite, Vitest, shadcn/Radix components.

**Spec:** `docs/superpowers/specs/2026-11-27-openace-english-only-design.md` (section "PR 1" and "Glossary"). Executors read both.

PR 2 (server, CLI, desktop), PR 3 (agent-facing text, content language) and PR 4 (README) get their own plans after this PR merges.

## Global Constraints

- English only, US spelling, sentence case for buttons, labels, titles and badges ("Needs you", "Save changes").
- The owner is "you" in UI copy.
- Use the spec's Glossary for every term it lists. A term not in it: pick the plain English word and list it in your report.
- Translate meaning, not word for word; keep it short and plain. No new jargon.
- Never change identifiers: object keys, union literal types (`"antre"`, `"butuh_kamu"`, …), API paths, JSON field names, CSS classes, test IDs, event names, `localStorage` keys, file paths and globs. Only the text shown for them changes. Code function names may be renamed only where this plan says so.
- Keep every interpolation, number, URL, command and product name (Remotion, Gemini, Claude Code, Codex, Git Bash, ElevenLabs…) exactly.
- Translate Indonesian code comments in files you touch.
- Do not touch `Productions.tsx`'s default `language` value `"id"`: changing it is PR 3. Its label "Bahasa" does become "Content language".
- Server error text that reaches toasts stays Indonesian until PR 2. A UI prefix around it ("Gagal menyimpan: ${msg}") is translated ("Couldn't save: ${msg}").
- Subagents do not commit and do not run `npm run build`. The lead commits only when the owner asks; commit message in English, conventional commits, ending `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`; never stage `.DS_Store`, `.claude/`, `web/tsconfig.tsbuildinfo`; after `npm run build`, run `git checkout web/dist/.gitkeep`.
- Each subagent edits only the files listed in its task.

## Review Focus

1. **Counts with nouns.** Indonesian has no plural ("3 tugas", "1 tugas"); English needs "1 task" / "3 tasks". Every count shown next to a noun uses `plural()` from Task 1. Task 1's tests pin the helper; Task 6's review checks call sites.
2. **Logic that compares visible text.** Translating a string that code also compares against (or uses as a key) breaks behavior. Before translating a literal, check it is not used in a comparison, `switch`, map key or test ID. No such comparison exists today (checked: only `e.key === "Enter"`), so any found is a reason to stop and report.
3. **Dates.** Month and day names and `toLocaleDateString` locales become English (`en-US`); Task 2's `calendar.test.ts` and `schedule.test.ts` pin the formats.
4. **Hidden text.** `aria-label`, `title`, `placeholder`, `alt`, `sr-only` spans (`Tutup` in `components/ui/dialog.tsx` and `sheet.tsx`) and `console` messages are easy to miss. Task 6's leftover search covers them.
5. **Long English labels.** A translation longer than the original can wrap or truncate in the sidebar, badges and buttons. Task 6's browser pass checks every page at desktop width and at 375 px.

---

### Task 1: English plural helper

**Files:**
- Create: `web/src/lib/plural.ts`
- Test: `web/src/lib/plural.test.ts`

**Interfaces:**
- Produces: `export function plural(n: number, one: string, other?: string): string` returns `"<n> <word>"`; `other` defaults to `one + "s"`. Tasks 2–5 import it from `@/lib/plural`.

- [ ] **Step 1: Write the failing test**

```ts
import { describe, expect, it } from "vitest"
import { plural } from "./plural"

describe("plural", () => {
  it("uses the singular for exactly one", () => expect(plural(1, "task")).toBe("1 task"))
  it("adds s by default", () => {
    expect(plural(0, "task")).toBe("0 tasks")
    expect(plural(3, "task")).toBe("3 tasks")
  })
  it("takes an irregular plural", () => expect(plural(2, "story", "stories")).toBe("2 stories"))
})
```

- [ ] **Step 2: Run it and see it fail**

Run: `cd web && npx vitest run src/lib/plural.test.ts`
Expected: FAIL, cannot resolve `./plural`.

- [ ] **Step 3: Implement `plural` in `web/src/lib/plural.ts`**

- [ ] **Step 4: Run it and see it pass**

Run: `cd web && npx vitest run src/lib/plural.test.ts`
Expected: 3 passed.

### Tasks 2–5: shared steps

Each of Tasks 2–5 runs these steps over its own file list, in parallel with the others.

- [ ] **Step A: Update test expectations first.** In the task's test files, change every expected Indonesian string to its English translation (and the exact formats the task pins). Run `cd web && npx vitest run <the task's test files>`. Expected: the changed assertions FAIL.
- [ ] **Step B: Translate the task's files** under the Global Constraints. Use `plural()` for every count next to a noun.
- [ ] **Step C: Run the task's tests.** `cd web && npx vitest run <the task's test files>`. Expected: all pass.
- [ ] **Step D: Leftover search over the task's files.** Run the command in Task 6 Step 2 with the task's file list in place of `src index.html`. Expected: no output except lines listed in the report as false positives (an English word that matches, a product name).
- [ ] **Step E: Report** the files changed, new terms not in the Glossary with the English chosen, anything unsure, and any visible-text comparison found (Review Focus 2).

### Task 2: Shared helpers, labels and base components

**Files (modify):**
- `web/index.html` (`lang="id"` → `lang="en"`)
- `web/src/api.ts`, `assets.ts`, `board.ts`, `boardView.ts`, `calendar.ts`, `exportView.ts`, `flow.ts`, `ids.ts`, `itemSheetNotes.ts`, `labels.ts`, `masterdata.ts`, `modelChoices.ts`, `nav.ts`, `persona.ts`, `prereqs.ts`, `productionsHelpers.ts`, `review.ts`, `rolePrefill.ts`, `roleProfile.ts`, `schedule.ts`, `setup.ts`, `sheetGuards.ts`, `statusMeta.ts`, `teamEditor.ts`, `useAssetThumbs.ts`, `useEvents.ts`, `voices.ts`, `main.tsx`
- `web/src/components/ui/*.tsx` (`sr-only` "Tutup" → "Close", any other text)
- `web/src/components/app/*.tsx`
- Tests: every `web/src/*.test.ts` and `web/src/components/app/*.test.ts`

**Interfaces:**
- Consumes: `plural` (Task 1).
- Produces: in `calendar.ts`, `formatDateID` is renamed `formatDateLong(date: string): string`. Task 2 does not edit its callers: Tasks 3–5 rename the call sites in their own files, so the type check passes once all four tasks are done. `MONTH_NAMES`, `DAY_NAMES` keep their names and shapes with English values.

**Pinned values:**
- `formatDateLong("2026-11-24")` → `"Tuesday, November 24, 2026"`; `formatDateLong("2027-01-01")` → `"Friday, January 1, 2027"`.
- `DAY_NAMES` → `["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"]` (still Monday first).
- `schedule.ts` short date → `"Nov 24, 2026"`; lines: `Scheduled Nov 24, 2026` / `Scheduled`, `Waiting for its turn`, `Auto schedule is off`, `Couldn't schedule: <error>`.
- Board columns: Backlog, Queued, In progress, Needs you, Review, Done, Failed. Card status (`boardView.ts`): Not started, Waiting for its turn, Working, Reviewing, Done, Failed, Waiting for your revision decision.
- `persona.ts` example persona: an English example brand, written fresh (spec: "Casual English…"), not a literal translation. Field labels and hints translated.

### Task 3: Productions, board and review

**Files (modify):**
- `web/src/App.tsx` (nav groups: Work, Brand, Master Data, Crew, System; items per Glossary)
- `web/src/pages/Productions.tsx`, `Board.tsx`, `Gallery.tsx`
- `web/src/components/TaskPanel.tsx`, `DirectorPanel.tsx`, `ExportPanel.tsx`, `ReviewView.tsx`, `SourceVideoInput.tsx`, `ClonerPrereqs.tsx`, `Terminal.tsx`, `ProgressBar.tsx`
- `web/src/components/board/*`

**Interfaces:**
- Consumes: `plural` (Task 1); `formatDateLong` (Task 2): rename any `formatDateID` call in your files.
- Tests: none of these files has a test; Step A and C use `npx vitest run` (whole suite must stay green).

### Task 4: Planner, brand, master data and assets

**Files (modify):**
- `web/src/pages/ContentPlanner.tsx`, `Personas.tsx`, `Copywriting.tsx`, `Visual.tsx`, `Assets.tsx`
- `web/src/components/planner/*`, `components/persona/PersonaEditor.tsx`, `components/masterdata/*`, `components/libraryFields.tsx`

**Interfaces:**
- Consumes: `plural` (Task 1); `formatDateLong` (Task 2): rename any `formatDateID` call in your files.
- `Copywriting.tsx` `fmtDate`: locale `"id-ID"` → `"en-US"` (same options).
- Tests: none own; run the whole suite.

### Task 5: Crew, agents, sessions and setup

**Files (modify):**
- `web/src/pages/Roles.tsx`, `Teams.tsx`, `Skills.tsx`, `Agents.tsx`, `Sessions.tsx`, `Setup.tsx`
- `web/src/components/ToolSettings.tsx`, `YouTubeSettings.tsx`, `RemotionSetup.tsx`, `VoicePicker.tsx`, `ProfileForm.tsx`, `FlowEditor.tsx`, `SetupReminder.tsx`

**Interfaces:**
- Consumes: `plural` (Task 1); `formatDateLong` (Task 2): rename any `formatDateID` call in your files.
- Tests: none own; run the whole suite.

### Task 6: Lead review and verification

- [ ] **Step 1: Read the whole diff** (`git diff main -- web`). Check: Glossary terms used the same way everywhere; no identifier, key or literal type changed; every count next to a noun uses `plural()`; interpolations intact; Review Focus 2 reports resolved. Add new terms from the reports to the spec's Glossary.

- [ ] **Step 2: Leftover Indonesian search**

Run:
```bash
cd web && grep -rnwiE "belum|gagal|tidak|sedang|silakan|pilih|simpan|hapus|batal|kamu|yang|untuk|dengan|dari|atau|tambah|buka|tutup|ulangi|peran|produksi|tugas|sesi|aset|jadwal|rencana|pemilik|naskah|narasi|adegan|lalu|sudah|bisa|harus|akan|lagi|semua|baru" src index.html --include='*.ts' --include='*.tsx' --include='*.html'
```
Expected: no output, except lines that are server error text reaching a toast through a variable (none should be literals) or English false positives, each checked by eye.

- [ ] **Step 3: Type check and tests**

Run: `cd web && npx tsc -b && npx vitest run`
Expected: no type errors; all tests pass.

- [ ] **Step 4: Go checks still pass** (the UI is embedded)

Run: `go vet ./... && go test ./...` from the repo root.
Expected: ok for every package.

- [ ] **Step 5: Browser pass**

Start the `web-dev` preview (`.claude/launch.json`; it proxies `/api` to a running `openace serve` on :7878, so start the `openace` preview first if the API is needed). Visit every nav page, open one dialog and one sheet per page group, check `read_console_messages` for errors, and screenshot a few pages at desktop width and at 375 px (Review Focus 5). Expected: no Indonesian visible except text from the server or the owner's own data; no truncated labels.

- [ ] **Step 6: Build and prepare the PR**

Run: `cd web && npm run build && cd .. && git checkout web/dist/.gitkeep`
Expected: build succeeds. Then, only when the owner asks: commit (`feat(web): translate the UI to English`), push `feat/english-only`, open the PR against `main` with the spec linked and a note that server messages are PR 2.
