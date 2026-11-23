# Built-in Motion Graphics prompts as style guides — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Rewrite the `style` text of the 15 built-in Motion Graphics styles into visual style guides (fixed fps, no size or duration), and upgrade databases that still hold the first version.

**Architecture:** A one-off script (scratchpad, not committed) rewrites `internal/mdseed/mg-styles-15/styles.json` from its parsed sections. `internal/mdseed` gains `UpgradeVisual`, which replaces rows whose `style` hashes to a known first-version sum; `cmd/openace/main.go` calls it right after `SeedVisual`.

**Tech Stack:** Go 1.27, SQLite store, `embed.FS`.

**Spec:** `docs/superpowers/specs/2026-11-23-openace-visual-mg-seed-design.md`, section "Revisi 1".

## Global Constraints

- Only the `style` field of each entry changes. `slug`, `name`, `summary`, `artStyle`, `poster`, `video`, `title`, `signature` stay byte-identical.
- fps per style: Frame-by-Frame 24, 3D Render 24, every other style 30 (read from the old `Output (fixed)` section).
- No CJK runes anywhere in the entry (existing test rule).
- Commit messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. Commit on `main` (owner approved). Never push. Never stage .DS_Store, .claude/, .superpowers/, web/tsconfig.tsbuildinfo.
- `go vet ./...` and `go test -race ./...` pass before each commit.

## Review Focus

- A row the owner edited (text differs from the first version by even one byte) must stay untouched by `UpgradeVisual`.
- A row the owner deleted must not come back (UpgradeVisual never creates rows).
- Running `UpgradeVisual` twice changes nothing the second time.
- A non-Motion-Graphics style whose text happens to differ is never touched (upgrade only matches by sum).
- The rewritten text keeps every per-style technique (route, signature features, example scene body) word for word.

---

### Task 1: Rewrite the prompts and upgrade old rows

**Files:**
- Modify: `internal/mdseed/mg-styles-15/styles.json` (field `style` of all 15 entries)
- Modify: `internal/mdseed/mdseed.go` (add `oldStyleSums`, `UpgradeVisual`)
- Modify: `internal/mdseed/mdseed_test.go`
- Modify: `cmd/openace/main.go` (call `UpgradeVisual` after `SeedVisual`)

**Interfaces:**
- Produces: `func UpgradeVisual(ctx context.Context, st *store.Store) (updated int, err error)`; `var oldStyleSums map[string]string` (slug → SHA-256 hex of the first-version `style` text, taken from `git show 24dd2c1:internal/mdseed/mg-styles-15/styles.json`).

- [ ] **Step 1: Write the failing tests** in `mdseed_test.go`:
  - `TestStylesAreStyleGuides`: for each of `Styles()`:
    - `Style` contains `"\n# Frame rate (fixed)\n- 24 fps."` for Frame-by-Frame and 3D Render, `"- 30 fps."` for the rest;
    - contains `"\n# Example scene (from the source demo)\n"`, `"\n# Suggested technical route\n"`, `"\n# Signature features and key techniques (the result is judged against these)\n"`, `"\n# How to work\n"`, `"\n# Craft checklist (what to judge the look by)\n"`, and `"Reference video: " + s.Video + "\n---\n"`;
    - contains none of: `"10.000 s"`, `"LUFS"`, `"dBTP"`, `"1920×1080"`, `"1080×1920"`, `"# Output"`, `"Sound:"`, `"You are the director"`, `"# Rules"`, `"# Deliver"`, `"score yourself"`, `"CREDITS.md"`.
  - `TestOldStyleSums`: 15 entries; keys equal the slugs of `Styles()`; each value is 64 lowercase hex; no value equals the SHA-256 of that slug's current `Style`.
  - `TestUpgradeVisual` (temp store + temp root; overrides `oldStyleSums` for the test and restores it):
    - seed via `SeedVisual`, then set one seeded row's style to text `T` with `UpdateVisualStyle`, and set `oldStyleSums[thatSlug] = sha256(T)`;
    - set a second seeded row's style to `T + "x"` (an owner edit);
    - `UpgradeVisual` returns 1; the first row's style now equals that slug's current `Style`, name and summary unchanged; the second row still holds `T + "x"`;
    - a second `UpgradeVisual` returns 0;
    - a deleted seeded row stays deleted (row count unchanged after upgrade).
- [ ] **Step 2: Run** `go test ./internal/mdseed/` — expected FAIL (undefined `UpgradeVisual`/`oldStyleSums`, old text).
- [ ] **Step 3: Record the old sums.** From `git show 24dd2c1:internal/mdseed/mg-styles-15/styles.json`, compute SHA-256 of each entry's `style` (UTF-8 bytes) and write `oldStyleSums` with a comment `// first version (e50672d/a61a903, as of 24dd2c1)`.
- [ ] **Step 4: Rewrite `style`** with a scratchpad script (`python3 -I`), parsing each old text into: the description before `\n## Prompt\n`, the sections split on `\n# `, the reference line and the attribution after `\n---\n`. New text, exactly:

```
{description}
## Prompt

# Style
{Style section}

# Frame rate (fixed)
- {fps} fps. Keep this frame rate.
- No fixed screen size or duration: resolution, aspect ratio and length follow the content this style is applied to. Where a technique below names a pixel size or scale, scale it to the content's frame.

# Suggested technical route
{Suggested technical route section}

# Example scene (from the source demo)
This scene only illustrates the style. Its story, copy, brand names and timings come from a 10-second demo: replace them with the content's own and keep the look.

{Creative seed section without the line starting "Sound:" and without the paragraph starting "You are the director", trailing blank lines trimmed}

# Signature features and key techniques (the result is judged against these)
{Signature features section}

# How to work
1. Key frames before motion. Build the look, render stills at key moments and actually look at them. Each still should be poster-worthy: composition, hierarchy, negative space, type set properly (kerning, line-height, weight contrast, ~5 % safe margins). Iterate until nothing looks default, generic, cramped or "AI-template".
2. Motion. Build the choreography and preview at low resolution. Step through the fastest moves frame by frame: spacing, easing, arcs, overlap, anticipation and follow-through, motion blur. No unintended dead spans.
3. Check the look. Every signature feature above is present; no fallback fonts or tofu, no clipped elements at the frame edges, no shimmer on thin lines, no gradient banding.

# Craft checklist (what to judge the look by)
{the old checklist's bullets "Style authenticity", "Motion craft", "Design", "Technical polish", verbatim; drop "Rhythm" and "Sound"}

Reference video: {video}
---
{attribution line, unchanged}
```

  `{description}` keeps its original trailing newline, so there is one blank line before `## Prompt` as today. Keep the JSON layout of the file (indent, key order, `ensure_ascii=False`).
- [ ] **Step 5: Implement `UpgradeVisual`** in `mdseed.go`: list `ListVisualStyles(ctx, "", family)`; for each row whose SHA-256 of `Style` equals `oldStyleSums[slug]` for some slug, call `UpdateVisualStyle(ctx, row.ID, row.Name, row.Summary, current[slug].Style)`; count updates. Never creates or deletes rows. In `cmd/openace/main.go`, right after the `SeedVisual` block: on error print `openace: pembaruan gaya visual bawaan: %v` to stderr and keep starting.
- [ ] **Step 6: Run** `gofmt -l . && go vet ./... && go test -race ./...` — expected PASS.
- [ ] **Step 7: Commit** `feat(mdseed): built-in visual prompts as style guides` (body: no fixed size or duration, fps kept, old rows upgraded by sum).
