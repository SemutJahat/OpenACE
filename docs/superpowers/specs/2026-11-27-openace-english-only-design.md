# OpenACE in English only

Date: 2026-11-27. Status: draft, reviewed by a builder check; awaiting the owner's approval.

## Intent

OpenACE is written in Indonesian today: the web UI, the server's error
messages, the `openace` CLI, the desktop app, the prompts agents get, the
built-in roles, teams, skills and visual styles, and the README. The owner
wants the product in English only. Indonesian is removed, not kept as a
second language: there is no language picker and no i18n layer.

The one exception is video content. A production's content language stays a
per-production choice. New productions default to English (`en`); the owner
can still set `id` (or any language code) to get Indonesian videos.

This replaces the first idea for this task (an i18n setup with English,
Indonesian and a "follow the OS" option). The owner chose English only.

## Goals

- Everything a person reads in OpenACE is English: web UI, toasts, API
  errors, CLI output and help, desktop dialogs and tray menu, log lines,
  README.
- Everything an agent reads from OpenACE is English: task prompts, Director
  and Reviewer prompts, built-in roles, teams, skills and visual styles.
- Existing installs move to the English built-ins on upgrade, the same way
  built-in roles and skills are upgraded today: an untouched built-in is
  replaced, an edited one is left alone.
- New productions default to content language `en`, and the prompt always
  names the content language, so `id` keeps producing Indonesian output.
- Work happens in a separate worktree on its own branches, in four PRs.

## Non-goals

- No i18n library, string catalog, language setting or picker.
- No translation of the owner's own data: production titles, briefs, chat
  history, task notes already stored, personas, copywriting and visual
  styles the owner made or edited, files in production folders.
- No change to historical design records: `docs/superpowers/specs/*` and
  `docs/superpowers/plans/*` dated before this doc, `spikes/`, and the
  research note `Code to video dan ffmpeg.md`. They record past decisions.
- No change to internal identifiers (see Constraints).

## Anti-goals

- Breaking existing data. A production that refers to team
  `analisis-visual`, a stored task in column `antre`, or a setting key must
  keep working after upgrade.
- Overwriting what the owner edited (roles, teams, skills, visual styles).
- A UI that still shows Indonesian somewhere common, such as a toast with a
  server error, an empty state, or a status badge.
- Inconsistent terms: the same Indonesian word translated two ways across
  screens, CLI and prompts.
- Worse agent output. Prompts and skills are instructions that steer video
  quality. A translation must keep every rule, number, command, path and
  output format exactly; it is a translation, not a rewrite.

## Constraints

- **Internal identifiers stay as they are.** Team IDs (`analisis-copywriting`,
  `analisis-visual`, and any other Indonesian ID), board column keys
  (`antre`, `dikerjakan`, `butuh_kamu`, `selesai`, `gagal`), status and
  outcome values, setting keys, JSON field names, file paths and globs
  (`design/style.md`, `renders/video.mp4`), CLI command and flag names,
  skill names, and asset kinds. Only the text shown for them changes. If a
  code comment explains such a key, it may say what the key means in English.
- Existing upgrade mechanisms are reused, not replaced:
  - roles: `oldBuiltinRoles` + `UpgradeBuiltinRoles` (`internal/catalog/library.go`);
  - teams: `UpgradeBuiltinTeams`;
  - skills: `oldBuiltinSkills` SHA-256 list (`internal/skills/upgrade.go`,
    test copies in `internal/skills/testdata/`);
  - visual styles: `mdseed.UpgradeVisual`.
  The current Indonesian version of every built-in becomes an "old version"
  entry, so an untouched install upgrades and an edited one does not.
- Repo conventions: commit messages in English (conventional commits) ending
  with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`; never stage
  `.DS_Store`, `.claude/`, `web/tsconfig.tsbuildinfo`; after `npm run build`,
  run `git checkout web/dist/.gitkeep`. Commit only when the owner asks.
- Every PR passes `npx vitest run`, `npx tsc -b`, `go test ./...` and
  `go vet ./...`, and UI changes are checked in the browser (`web-dev` or
  `openace` preview from `.claude/launch.json`).

## Approaches

- **A. Glossary first, then translate in parallel per folder (chosen).** One
  fixed glossary of terms. Each PR is split across several subagents, each
  owning a disjoint set of files. The lead reviews the whole diff for
  consistent terms and kept meaning, then runs tests and the browser check.
  Fastest for thousands of strings and 19 skills; style drift is held down by
  the glossary and the review.
- **B. Same glossary, one person translates file by file.** Most uniform
  voice, many times slower.
- **C. Move all text into an English string catalog to prepare for more
  languages later.** Rejected: the owner asked to remove Indonesian, so the
  extra layer has no user.

The owner picked A.

## The four PRs, in order

Each PR branches from the latest `main` after the previous one merges, so
they do not conflict. `main` is mixed-language between PRs; the owner should
not release until all four are merged (the builder's recommendation, not a
rule).

### PR 1: Web UI (`web/src`)

- Every visible string: page and component text, labels, placeholders,
  buttons, tooltips, dialogs, empty states, toasts written in the UI, the
  label maps in `labels.ts`, `board.ts`, `statusMeta.ts`, `boardView.ts`,
  `setup.ts`, `prereqs.ts` and the other helpers, `aria-label`s and `title`s,
  date and number formatting (switch any `id-ID` locale to `en-US`).
- `index.html` `lang` attribute becomes `en` if it says `id`.
- Tests that assert on visible text are updated to the English text.
- Indonesian code comments in `web/src` are translated while the file is
  open (comments are not user-facing, but leaving them makes "removed"
  untrue).
- Server error text shown in toasts stays Indonesian until PR 2; that is
  expected.

### PR 2: Server, CLI and desktop messages

- `writeError` messages in `internal/server`, errors returned by
  `internal/tools/*`, `internal/render`, `internal/store`, `internal/export`,
  `internal/session`, `internal/agentcli`, `internal/hookcli`,
  `internal/desktop`, `internal/app` and the other packages, where they can
  reach a person (API response, CLI output, log line, desktop dialog).
- `openace` CLI help, usage and output (`cmd/openace` and the code it calls).
  Agents read this output, so keep it short and literal.
- Desktop app (`cmd/openace-app`): dialogs, buttons, tray menu.
- Server-made notes stored on tasks from now on (for example "required
  artifact missing: <glob>") are English; notes already stored stay as they
  are.
- If any UI code matches on server error text, update both sides together.
- Go tests that assert on these messages are updated. Test failure messages
  (`t.Fatalf("...")`) in files touched are translated too.

### PR 3: What agents read, and the content language

- `internal/catalog/prompt.go` and every other prompt builder (Director,
  Reviewer, planner, master-data jobs, title-to-video): translated.
- Built-in roles (`internal/catalog/roles.go`): names, goals, instructions.
  The current Indonesian versions are added to `oldBuiltinRoles`.
- Built-in teams (`internal/catalog/teams.go`): display names only; IDs stay.
  Old versions added for `UpgradeBuiltinTeams`.
- 19 built-in skills (`internal/skills/builtin/*/SKILL.md`): translated
  faithfully, commands, paths, numbers and formats unchanged. SHA-256 of each
  current version added to `oldBuiltinSkills`, test data updated.
- Built-in visual styles (`internal/mdseed`): translated, with the upgrade
  path `UpgradeVisual` uses.
- Content language (the owner decided: **the persona's language wins**):
  - A production with a persona attached (Content Planner plans, auto
    schedule, title-to-video, and any other persona-driven flow) writes its
    content in the language the persona's **Language** field describes.
    `langLine` says so ("write the content in the language the persona
    describes") instead of naming a code, and the `content-planning` and
    `title-narration` skills keep their "write in the persona's language"
    rule. The hard-coded `Language: "id"` in these flows
    (`plans_api.go`, schedule, `titlevideo.go`) no longer drives anything;
    the builder may store `en` there or leave the field empty, as long as
    the persona rule is what the prompt states.
  - A production without a persona uses its own content language. The
    production form defaults to `en` (`web/src/pages/Productions.tsx`) and
    the API default when the field is empty is `en`. `langLine` always
    names the code, including `id`.
  - Master-data jobs (copywriting and visual analysis of reference videos)
    produce material the owner reads, so their output is English
    (`masterdata_jobs.go` stops setting `id`).
  - Productions created before this change keep their language: a stored
    production without a persona and with an empty or `id` language is
    read as `id`, so a retry after upgrade still writes Indonesian.
- **Owner-facing vs content (builder's call, from review).** The content
  language covers content only: narration, script, captions, slide text,
  post text and titles. What the agent says to the owner (Director `say`
  messages, `openace ask` questions, report notes) is always English. The
  new `langLine` wording says this explicitly, and its tests check both.
- **Text burned into media (builder's call).** Text the render template
  draws into a video, such as the "Sumber" sources card in
  `internal/render/template/src/components/SourcesCard.tsx`, follows the
  content language: the template reads the label from the video data the
  agent writes (default "Sources" when absent), and the skill that writes
  that data tells the agent to fill it in the content language. Template
  log and placeholder text (`data/carousel.json`) becomes English. The
  template change re-triggers the template install through `templateHash`;
  that is expected.
- **Other built-ins (builder's call).** Image-engine seeds in
  `internal/tools/image/engine.go` (the Codex CLI command template is an
  agent prompt) are translated, and their current versions are added to
  the existing `UpgradeBuiltins` / `ReplaceImageEngineCommand` path. The
  built-in engine name "Gemini Bridge (lokal)" is renamed to "Gemini Bridge
  (local)" only where the stored row still has the old built-in name.
- **Visual styles need no translation.** `internal/mdseed/mg-styles-15`
  is already English; PR 3 only checks for leftover Indonesian there and
  adds no upgrade path unless it finds some.
- **Example persona** (`web/src/persona.ts`) becomes an English example
  ("Casual English…"), not a literal translation of an Indonesian voice.
- Tests for prompts, upgrades and seeds updated; add a test that an
  untouched Indonesian built-in role, skill and team upgrades to English and
  an edited one does not.

### PR 4: README and living docs

- `README.md` in English.
- Any other non-historical doc meant for readers today. Historical specs and
  plans stay.
- A short note in the README (or a contributing section) that UI text,
  messages and prompts are written in English, so new work does not bring
  Indonesian back. The enowx-rag project memory gets the same note, since
  old plans there say "UI text and errors in Indonesian".

## Glossary

Terms are fixed across UI, CLI, errors and prompts. Sentence case for
buttons and labels ("Needs you", not "Needs You"). US English. The owner is
addressed as "you" in the UI and called "the owner" in prompts.

| Indonesian | English |
|---|---|
| Produksi | Production |
| Galeri | Gallery |
| Content Planner, Rencana | Content Planner, Plan |
| Persona | Persona |
| Master Data | Master Data |
| Gaya visual | Visual style |
| Kru | Crew |
| Peran | Role |
| Team | Team |
| Skill | Skill |
| Aset | Asset |
| Agent | Agent |
| Sesi | Session |
| Tugas | Task |
| Profil | Profile |
| Kunci (API) | Key (API key) |
| Mesin gambar | Image engine |
| Suara | Voice |
| Pemilik | Owner |
| Sutradara / Director | Director |
| Reviewer | Reviewer |
| Brief | Brief |
| Naskah | Script |
| Narasi | Narration |
| Adegan | Scene |
| Artefak | Artifact |
| Laporan | Report |
| Paket unggah | Upload package |
| Jadwal otomatis | Auto schedule |
| Persiapan / Penyiapan (setup) | Setup |
| Backlog / Antre / Dikerjakan / Butuh kamu / Review / Selesai / Gagal | Backlog / Queued / In progress / Needs you / Review / Done / Failed |
| Berjalan (production) | Running |
| Draf / Aktif / Diarsipkan | Draft / Active / Archived |
| Sebagian / Tidak ada hasil / Terhambat / Ditolak | Partly done / No result / Blocked / Refused |
| Revisi | Revision |
| Setujui | Approve |
| Ulangi | Retry |
| Simpan / Batal / Hapus / Tambah | Save / Cancel / Delete / Add |
| Unggah / Unduh / Ekspor | Upload / Download / Export |
| Pratinjau | Preview |
| Arsipkan | Archive |
| Pengaturan | Settings |
| Bahasa (production field) | Content language |
| Karakter / Lokasi / Objek / Gaya / Logo / Audio | Character / Location / Object / Style / Logo / Audio |
| Unggahan / Buatan peran / Dari luar | Uploaded / Made by a role / External |

Terms not in the table: the subagent picks the plain English word and lists
it in its report; the lead adds it to the table so later PRs use it.

## How each PR is run

1. The lead splits the PR's files into disjoint groups (by folder) and hands
   each group to a subagent with this doc, the glossary, and the rules above.
2. Subagents translate and update tests for their files only, and report
   new terms and anything they were unsure of.
3. The lead reviews the whole diff: glossary use, no identifier changed, no
   rule or number lost in prompts and skills, and a search for leftover
   Indonesian (common words such as `belum`, `gagal`, `tidak`, `sedang`,
   `silakan`, `pilih`, `simpan`, `hapus`, `kamu`, `yang`) over the PR's
   scope.
4. Tests, vet, type check, and for PR 1 and 3 a browser pass over every
   page.
5. PR opened; commit only when the owner asks.

## Left to the builder

- Exact English wording outside the glossary, within the style above.
- How to split files between subagents.
- Whether a leftover-Indonesian search becomes a committed test or stays a
  review step.
