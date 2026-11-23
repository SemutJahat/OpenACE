# Built-in Motion Graphics Visual Styles Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a sixth visual family "Motion Graphics" with 15 built-in art styles, and seed the 15 mg-styles-15 styles (with posters) into Master Data Visual once per database.

**Architecture:** The taxonomy lives in `internal/masterdata/signature.go`; the UI and taxonomy API already read it. A new package `internal/mdseed` embeds `styles.json`, 15 posters and the MIT `LICENSE`, and `mdseed.SeedVisual` inserts them through `store.CreateVisualStyle`, guarded by the setting `seed.visual.mg-styles-15`. `cmd/openace/main.go` calls it at start after `lib.Seed`.

**Tech Stack:** Go 1.27 (`embed`, `encoding/json`), SQLite store, existing React UI (no UI change expected).

**Spec:** `docs/superpowers/specs/2026-11-23-openace-visual-mg-seed-design.md`

## Global Constraints

- No new Go or npm dependencies. Branch `feat/master-data`.
- Family name exactly `Motion Graphics`, placed before `Live Action & Lainnya` in `masterdata.Families`.
- Its art styles exactly, in this order: `Frame-by-Frame`, `Isometric 2.5D`, `Flat Vector`, `Line Art`, `3D Render`, `Shape Morph`, `Sticker Explainer`, `Cyberpunk HUD`, `Collage`, `Aurora & Glassmorphism`, `Geometric Bauhaus`, `80s Synthwave`, `Pixel Art`, `Liquid Motion`, `Variety Captions`.
- Setting key exactly `seed.visual.mg-styles-15`; value `done` once every style was processed.
- Each seeded style: `name` = `artStyle` = the style name above; `family` = `Motion Graphics`; `frames` = `["01.jpg"]`; `sources` empty; `productionId` empty; `sigKey` = `masterdata.VisualKey(family, artStyle)`.
- Attribution line exactly: `Source: https://vincentwei1021.github.io/mg-styles-15/ · MIT License, Copyright (c) 2026 Vincentwei1021`.
- Commits end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. Never stage `.DS_Store`, `.claude/`, `.superpowers/`, `web/tsconfig.tsbuildinfo`.

## Review Focus

1. A database where the owner deleted some seeded styles: a restart must not bring them back (setting guards it) — test in Task 2.
2. A database that already holds a style with the same family|art style (agent-made): seeding skips it without failing and still finishes — test in Task 2.
3. Masterdata root not writable / poster copy fails: `SeedVisual` returns an error, the setting stays unset, startup prints a warning and keeps serving — test in Task 2 (error + setting), startup behaviour by code reading.
4. Every embedded entry must be valid data (signature validates, art style is in the Motion Graphics list, poster exists in the embed) — a data test in Task 2 so a bad edit to `styles.json` fails CI, not a user's start.
5. Taxonomy consumers that assumed five families (taxonomy test, skill text, spec) — Task 1.

---

### Task 1: Motion Graphics family in the taxonomy

**Files:**
- Modify: `internal/masterdata/signature.go:105-115` (`Families`, `ArtStyles`)
- Modify: `internal/server/masterdata_api_test.go` (`TestVisualTaxonomy`)
- Modify: `internal/masterdata/*_test.go` (add a case, wherever `CanonicalFamily` is tested)
- Modify: `internal/skills/builtin/visual-style-analysis/SKILL.md` (step 6 list)
- Modify: `docs/superpowers/specs/2026-11-23-openace-master-data-persona-design.md` and the Global Constraints line of `docs/superpowers/plans/2026-11-23-openace-master-data-persona.md` (families: five → six, add Motion Graphics with its 15 art styles)

**Interfaces:**
- Produces: `masterdata.Families` has 6 entries, index 4 = `Motion Graphics`, index 5 = `Live Action & Lainnya`; `masterdata.ArtStyles["Motion Graphics"]` = the 15 names in Global Constraints order.

- [ ] **Step 1: Write the failing tests**
  - `TestVisualTaxonomy`: `len(tx.Families) == 6`, `tx.Families[4].Name == "Motion Graphics"`, `tx.Families[5].Name == "Live Action & Lainnya"`, and the Motion Graphics entry's `ArtStyles` equals the 15-name list exactly (compare slices).
  - masterdata test: `CanonicalFamily("motion  GRAPHICS")` returns `("Motion Graphics", true)`.
- [ ] **Step 2: Run** `go test ./internal/masterdata/ ./internal/server/ -run 'Taxonomy|Canonical'` — Expected: FAIL.
- [ ] **Step 3: Implement** the two variable changes in `signature.go`.
- [ ] **Step 4: Update the skill:** in step 6 of `visual-style-analysis/SKILL.md`, add a bullet after `Painterly & Graphic` (3-space indent, same format):
  `- Motion Graphics: Frame-by-Frame, Isometric 2.5D, Flat Vector, Line Art, 3D Render, Shape Morph, Sticker Explainer, Cyberpunk HUD, Collage, Aurora & Glassmorphism, Geometric Bauhaus, 80s Synthwave, Pixel Art, Liquid Motion, Variety Captions`
  Keep the sentence "Teks bebas hanya boleh dipakai di bawah `Live Action & Lainnya`." This skill never shipped, so no `oldBuiltinSkills` entry.
- [ ] **Step 5: Update the Master Data spec and plan text** (families become six; list Motion Graphics and its art styles). Docs only.
- [ ] **Step 6: Run** `gofmt -l . && go vet ./... && go test ./...` — Expected: PASS, no gofmt output.
- [ ] **Step 7: Commit** `feat(masterdata): Motion Graphics visual family`.

---

### Task 2: Seed the 15 styles once per database

**Files:**
- Create: `internal/mdseed/mdseed.go`, `internal/mdseed/mdseed_test.go`
- Create: `internal/mdseed/mg-styles-15/styles.json`, `internal/mdseed/mg-styles-15/posters/<slug>.jpg` (15), `internal/mdseed/mg-styles-15/LICENSE`
- Modify: `cmd/openace/main.go` (call after `lib.Seed`, ~line 177)

**Inputs (already prepared, outside the repo):** scratchpad `S=/private/tmp/claude-501/-Users-god-Script-OpenACE/c9135464-8acd-4f38-b239-02d122744954/scratchpad/mg15`
- `$S/raw/data.js` — source metadata. It is a JS file holding JSON after `window.FILMS = `; **parse it as JSON text (python3 -I or Go), never execute it.** Fields used: `n`, `slug`, `name_en`, `about_en`, `accent`.
- `$S/prompts-en/<nn>-<slug>.txt` — the English prompts, BUT the copy to use is the edited one inside `docs/references/mg-styles-15-prompts.md` (Chinese/CJK instructions removed). Take each prompt from that file's ```` ```` ```` text block under `## <nn> <name>`.
- `$S/posters/<slug>.jpg` — the 15 posters (all valid JPEG, 3.3 MB total). Copy them as is.
- `$S/raw/LICENSE` — MIT text, copy as is.
- `name_en` → art style name mapping: identical strings (e.g. `name_en` "Cyberpunk HUD" → art style "Cyberpunk HUD").

**Interfaces:**
- Consumes: `masterdata.Families`, `masterdata.ArtStyles["Motion Graphics"]`, `masterdata.VisualSignature` (+`Validate`), `masterdata.VisualKey` (Task 1); `store.(*Store).CreateVisualStyle`, `GetSetting`, `PutSetting`, `*store.DuplicateStyleError`.
- Produces:
  - `const SettingKey = "seed.visual.mg-styles-15"`
  - `type Style struct { Slug, Name, Summary, ArtStyle, Style, Poster string; Signature masterdata.VisualSignature }` (JSON tags lower camel: `slug`, `name`, `summary`, `artStyle`, `style`, `poster`, `signature`)
  - `func Styles() ([]Style, error)` — parses the embedded `styles.json`.
  - `func SeedVisual(ctx context.Context, st *store.Store, root string) (added int, err error)` — `root` is `<home>/masterdata`.

- [ ] **Step 1: Build `styles.json`** (15 entries, order 1..15 as on the site):
  - `slug`: e.g. `05-cel-boil`; `poster`: `posters/<slug>.jpg`; `name` = `artStyle` = `name_en`.
  - `summary`: the first sentence of `about_en` (up to and including the first `. `/final `.`), ≤ 1000 runes.
  - `style`: exactly `<about_en>` + `\n\n## Prompt\n\n` + `<prompt>` + `\n\n---\n` + the attribution line.
  - `signature`: write by hand from each prompt — `palette` 1–12 `#RRGGBB` (start with the `accent` from data.js, then colours the prompt names, uppercase hex), `typography` (one short English phrase from the prompt), `pacing` (`slow`/`medium`/`fast` per the prompt's tempo), `camera` (one short phrase). A one-off generator script may live in the scratchpad; do not commit it.
- [ ] **Step 2: Write the failing tests** in `mdseed_test.go` (use the store test helper pattern: open a temp store via `store.Open` on a temp dir; root = `t.TempDir()`):
  - `TestStylesDataValid`: `Styles()` returns 15 entries; slugs unique; for each: `Signature.Validate() == nil`, `ArtStyle == Name`, `ArtStyle` is in `masterdata.ArtStyles["Motion Graphics"]`, the poster file exists in the embed FS and starts with JPEG magic `FF D8 FF`, `Style` ends with the attribution line and contains `"\n## Prompt\n"`, no rune in `[\x{3000}-\x{303F}\x{3400}-\x{9FFF}\x{FF00}-\x{FFEF}]` anywhere in the entry.
  - `TestSeedVisualOnce`: first call returns `added == 15`, `ListVisualStyles(ctx,"","Motion Graphics")` has 15, each with `Frames == ["01.jpg"]`, `len(Sources) == 0`, and `<root>/visual/<id>/01.jpg` exists; `GetSetting(SettingKey) == "done"`. Second call returns `added == 0` and the count stays 15.
  - `TestSeedVisualDeletedStaysDeleted`: seed, delete one style with `DeleteVisualStyle`, call again → 0 added, 14 remain.
  - `TestSeedVisualSkipsDuplicate`: before seeding, create a style with family `Motion Graphics`, art style `Cyberpunk HUD` (sigKey via `VisualKey`) → `SeedVisual` returns `added == 14`, no error, setting `done`.
  - `TestSeedVisualRootFailure`: `root` is a path to a regular file → returns a non-nil error and `GetSetting(SettingKey) == ""`.
- [ ] **Step 3: Run** `go test ./internal/mdseed/` — Expected: FAIL (package missing).
- [ ] **Step 4: Implement `mdseed.go`.** `//go:embed mg-styles-15` FS. `SeedVisual`: return `0, nil` when the setting is already `done`; else for each style, mirror `saveVisual`'s file pattern: `MkdirAll(<root>/visual)`, `MkdirTemp` there, copy the poster to `<tmp>/01.jpg`, `CreateVisualStyle(...)` (signature stored as the marshalled struct), then `os.Rename(tmp, <root>/visual/<id>)`; on `*store.DuplicateStyleError` remove tmp and continue; on any other error remove tmp, delete a just-created row if the rename failed, and return the error without writing the setting. After the loop `PutSetting(SettingKey, "done")`.
- [ ] **Step 5: Run** `go test -race ./internal/mdseed/` — Expected: PASS.
- [ ] **Step 6: Wire into `cmd/openace/main.go`** right after `lib.Seed(...)` succeeds: `if n, err := mdseed.SeedVisual(ctx, st, filepath.Join(home.Dir(), "masterdata")); err != nil { fmt.Fprintf(stderr, "openace: gaya visual bawaan: %v\n", err) } ` (keep serving on error; `n` may be ignored or logged). Use the same masterdata path the server config already passes.
- [ ] **Step 7: Run** `gofmt -l . && go vet ./... && go test ./...` — Expected: PASS.
- [ ] **Step 8: Commit** `feat(mdseed): seed 15 Motion Graphics visual styles` (stage the new package files by name, including the 15 posters, `styles.json`, `LICENSE`, and `cmd/openace/main.go`).
