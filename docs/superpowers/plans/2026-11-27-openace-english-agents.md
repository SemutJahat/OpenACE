# OpenACE English-only, PR 3: what agents read, and the content language

Spec: `docs/superpowers/specs/2026-11-27-openace-english-only-design.md` (section "PR 3" and the Glossary are binding).
Branch: `feat/english-agents`, stacked on `feat/english-server` (PR 2).

**Goal:** every prompt, built-in role, team name, built-in skill, render-template text and image-engine seed is English; content language follows the persona when there is one, otherwise the production's code (default `en`); stored untouched Indonesian built-ins upgrade to English, edited ones stay.

## Fixed decisions (all tasks)

- Terms not in the Glossary, fixed here: role names "Narration Writer" (was Penulis Narasi), "Copywriting Analyst" (Analis Copywriting), "Visual Analyst" (Analis Visual); team names "Title to Video" (Judul ke Video), "Copywriting Analysis" (Analisis Copywriting), "Visual Analysis" (Analisis Visual). IDs unchanged.
- In prompts and skills the owner is "the owner"; the agent is addressed as "you".
- `openace copywriting|visual check` prints `new` (was `baru`) for a video not yet analyzed; the `copywriting-format` and `visual-style-analysis` skills compare against `new`. The server JSON status values `baru`/`sudah` stay (internal).
- Agent-session markers become `[OpenACE] ` and `[Owner] `; `prefixMasks` masks `[Owner]`→`(Owner)` and `[OpenACE]`→`(OpenACE)`, and also keeps masking the old `[Pemilik]`→`(Pemilik)` so a worker note cannot pass for an owner line in a session started before the upgrade. Skipped-notices line: `[OpenACE] (%d older notices skipped)`.
- `langLine(p)` (internal/catalog/prompt.go) always returns a line:
  - persona production (`p.PersonaID != ""` or `p.Kind == PlanKind`):
    `Write the content (narration, script, captions, slide text, post text and titles) in the language the persona's Language field describes (the `## Language` section of `brief/persona.md`, or `plan/persona.md` for a content plan). Write everything meant for the owner (say messages, ask questions, report notes) in English.`
  - otherwise, code = `p.Language`, or `id` when empty (productions from before this change):
    `Write the content (narration, script, captions, slide text, post text and titles) in the language with code "<code>". Write everything meant for the owner (say messages, ask questions, report notes) in English.`
  followed by a blank line. `persona.md` always has a `## Language` section; an empty field reads "Not set. Infer the language from the rest of this persona; if it is unclear, use English."
- Stored content language: plain productions default `en` when the API field is empty; title-to-video and plan-item productions (persona) store `""`; the Content Planner plan production stores `""`; master-data jobs store `en`. The TTS alignment language (`tools_tts_gemini.go`) comes from a helper: persona production → `""` (Scribe auto-detects), else `p.Language`, else `id`.
- Production form (`web/src/pages/Productions.tsx`): content language defaults to `en`; the field is hidden for title-to-video (the persona decides) with a one-line hint "The persona's language is used."
- Render template: the sources card title comes from the motion data field `sourcesTitle` (optional string, default `Sources`); the `motion-animation` skill tells the agent to set `sourcesTitle` in the content language. Template logs, comments, validation errors and `data/carousel.json` placeholders become English.
- Image engines: `CodexTemplate` becomes English; the current Indonesian template joins the upgrade path (stored command equal to either old template → current). Built-in engine row `gemini-bridge` named exactly `Gemini Bridge (lokal)` is renamed `Gemini Bridge (local)` on start; any other name stays.
- Upgrades: current Indonesian roles join `oldBuiltinRoles`; current Indonesian teams join `oldBuiltinTeams`; SHA-256 of each current Indonesian SKILL.md joins `oldBuiltinSkills` (lead).

## Tasks (parallel, disjoint files)

Common rules: `.superpowers/sdd/2026-11-27-openace-english-server/common-brief.md` "Global Constraints" (except that PR 3 items are now in scope for the task that owns them). Translate faithfully: keep every command, flag, path, JSON key, number, limit and rule. Translate comments and test failure messages in touched files. No commits, no subagents, only your files. Report to `.superpowers/sdd/2026-11-27-openace-english-agents/task-N-report.md`.

1. **Prompts and content language** — `internal/catalog/prompt.go`, `internal/catalog/catalog_test.go`, `internal/server/director.go` (+ its tests), `internal/agentcli/agentcli.go` check output (+ `agentcli_test.go`), `internal/server/{titlevideo.go,productions.go,plans_api.go,masterdata_jobs.go,tools_tts_gemini.go}` language handling (+ tests asserting language), `internal/pipeline/engine_test.go` prompt assertions, `web/src/pages/Productions.tsx`.
2. **Roles and teams** — `internal/catalog/roles.go`, `internal/catalog/teams.go` (names only), `internal/catalog/library_test.go` (upgrade tests: untouched Indonesian role/team upgrades to English; edited one stays).
3. **Skills A** — SKILL.md of carousel-design, character-sheet, content-blueprint, content-planning, copywriting-format, export-package, motion-animation, narration-tts, platform-specs, remotion-composition.
4. **Skills B** — SKILL.md of research-sources, review-rubric, script-short-explainer, script-short-story, storyboard-format, storyboard-timing, title-narration, visual-style-analysis, visual-style.
5. **Render template and image engines** — `internal/render/template/**`, `internal/tools/image/engine.go` (+ tests), the store method for the engine rename (+ test) and its call where `UpgradeBuiltins` runs; check `internal/mdseed` for leftover Indonesian (report only).

## Lead

- `internal/skills/upgrade.go` hashes (precomputed before translation), skills tests/testdata.
- Integration: full `go vet ./...`, `GOOS=windows go vet ./...`, `go test ./...`, `cd web && npx tsc -b && npx vitest run`; fix cross-package test breakage.
- Leftover-Indonesian search over the PR scope; opus review; fix wave; browser check of the production form and a built-in role/skill page.
