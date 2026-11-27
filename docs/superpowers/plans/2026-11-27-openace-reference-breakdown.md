# Reference Breakdown Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Break one reference video down shot by shot (rea-video's flow), save it as a visual style with a Shot pattern, and have Title to Video follow that pattern on a new topic.

**Architecture:** A new package `internal/visual` cuts videos into shots with ffmpeg; a new agent tool `openace shots` exposes it. Visual styles gain a `shot_pattern` flag that lets patterned styles share a look and makes old unpatterned analyses re-runnable. Three new or changed built-in skills (`reference-breakdown`, `shot-pattern`, `visual-style-analysis`) carry the method to the Visual Analyst, Storyboarder and Animator.

**Tech Stack:** Go 1.27 (stdlib image/jpeg, SQLite via modernc), ffmpeg located by `internal/tools/fetch`, React + TypeScript + vitest.

**Spec:** `docs/superpowers/specs/2026-11-27-openace-reference-breakdown-design.md`

## Global Constraints

- New code in new files or packages; existing files change as little as possible.
- All new text (skills, prompts, CLI and server messages, UI) in English.
- A changed built-in `SKILL.md` adds the sha256 of the version it replaces to `oldBuiltinSkills` (`internal/skills/upgrade.go`); a changed built-in role adds its current version to `oldBuiltinRoles` (`internal/catalog/roles.go`), with a comment `// Before the reference breakdown.`
- No new dependencies (Go modules or npm).
- Do not change how image-engine keys are read; only call `openace image` as it is.
- Do not touch `Motion.tsx`, `motionData.ts`, `Root.tsx`, `storyboard-format`, `storyboard-timing`, `motion-animation`.
- Never stage `.DS_Store`, `.claude/`, `web/tsconfig.tsbuildinfo`. After `npm run build`, run `git checkout web/dist/.gitkeep`.
- Commits: English conventional commits ending with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. Commit only when the owner asks (the executor prepares commits per task but holds them until the owner says so; see Task 7).
- Shot limits: scene threshold 0.3, cuts closer than 0.4 s merged, at most 120 shots, key frames inset 0.1 s, overview splits after 40 shots.

## Review Focus

1. **A video with no cut at all (one static shot, or a slideshow fade):** one shot covering the whole video, three frames, an overview with one cell. Test in Task 1.
2. **A very short video (< 1 s) or a shot shorter than 0.2 s after merging:** frame times stay inside the shot (`a = b = c` at the middle when the shot is shorter than 0.2 s), never past the end. Test in Task 1.
3. **Re-running `openace shots` on the same video:** the folder is replaced, no stale `NNN_*.jpg` from a longer earlier run remains. Test in Task 2.
4. **A source seen as `same` onto a seeded style, then re-analysed:** `visual check` says new, the patterned save succeeds, and the seeded style keeps existing. Test in Task 3.
5. **The owner edits a patterned style's text in the UI (`UpdateVisualStyle`):** the flag and suffixed `sig_key` stay as saved; the edit must not fail on the unique index. Test in Task 3.

---

### Task 1: Shot detection package

**Files:**
- Create: `internal/visual/shots.go`, `internal/visual/overview.go`, `internal/visual/digits.go`
- Test: `internal/visual/shots_test.go`

**Interfaces:**
- Consumes: `fetch.ExeName(name string) string`, `fetch.FramesAt(ctx, ffmpegDir, in, outDir string, at []float64, start int) ([]string, error)`, `fetch.Probe(ctx, ffmpegDir, path) (float64, error)`, `proc.Command(ctx, name string, args ...string) *exec.Cmd`.
- Produces:
  - `type Shot struct { N int \`json:"n"\`; Start, End, Duration float64 \`json:"start"/"end"/"duration"\`; Frames []string \`json:"frames"\` }` (seconds rounded to 2 decimals).
  - `type Result struct { Video string \`json:"video"\`; Duration float64 \`json:"duration"\`; Shots []Shot \`json:"shots"\`; Overview []string \`json:"overview"\` }`.
  - `const DefaultThreshold = 0.3; const MaxShots = 120`.
  - `func Cuts(ctx context.Context, ffmpegDir, video string, threshold float64) ([]float64, error)`: cut times from `ffmpeg -nostdin -hide_banner -i <video> -an -vf "select='gt(scene,T)',showinfo" -f null -`, parsed from `pts_time:` in stderr.
  - `func Segment(cuts []float64, duration float64) []Shot`: merges cuts < 0.4 s apart (and < 0.4 s from 0 or the end), then caps at 120 by repeatedly merging the shortest shot into its shorter neighbour; numbers shots from 1.
  - `func Run(ctx context.Context, ffmpegDir, video, outDir string, threshold float64) (Result, error)`: probe, cut, segment, write `NNN_a.jpg`/`NNN_b.jpg`/`NNN_c.jpg` (start+0.1, middle, end−0.1; all at the middle when the shot is < 0.2 s), overview sheets `overview.jpg`, `overview_2.jpg`, … (40 cells each, 8 columns, cells 180 px wide, shot number drawn top-left in white on a black box using the bitmap digits in `digits.go`), and `shots.json`. `Frames` and `Overview` are file names relative to `outDir`; `Video` is set by the caller.

- [ ] **Step 1: Write the failing tests** (`ffmpegDir` from `exec.LookPath("ffmpeg")`; `t.Skip` when missing, like the fetch tests)

```go
func TestSegmentMergesAndCaps(t *testing.T) {
	got := Segment([]float64{0.1, 2.0, 2.2, 5.0}, 6.0)
	// 0.1 is within 0.4 s of 0, 2.2 within 0.4 s of 2.0
	want := []Shot{{N: 1, Start: 0, End: 2, Duration: 2}, {N: 2, Start: 2, End: 5, Duration: 3}, {N: 3, Start: 5, End: 6, Duration: 1}}
	// compare N/Start/End/Duration
	many := make([]float64, 300)
	for i := range many { many[i] = float64(i+1) * 0.5 }
	if n := len(Segment(many, 151)); n != MaxShots { t.Fatalf("cap %d", n) }
	if s := Segment(nil, 4.2); len(s) != 1 || s[0].End != 4.2 { t.Fatalf("one shot %+v", s) }
}

func TestRunOnGeneratedVideo(t *testing.T) {
	// ffmpeg lavfi: red 2 s, blue 1.5 s, green 2.5 s concatenated, 30 fps, 360x640
	res, err := Run(ctx, ffDir, video, out, DefaultThreshold)
	// len(res.Shots) == 3; cuts at 2.0 and 3.5 within 1/30 s; res.Duration ≈ 6.0
	// every Frames file exists; overview.jpg exists and decodes; shots.json decodes to res
}

func TestRunTinyVideo(t *testing.T) {
	// 0.15 s single colour: one shot, three frame names, all frames exist
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/visual/`
Expected: FAIL (package does not compile: `Segment` undefined).

- [ ] **Step 3: Implement `Cuts`, `Segment`, `Run` and the overview**

`Cuts` runs ffmpeg through `proc.Command` with stderr in a buffer (do not use `fetch.runFF`, which keeps only the last line); a non-zero exit returns `&fetch.ToolError{Name: "ffmpeg", Stderr: <last line>, Err: err}`. Overview: decode each `NNN_b.jpg`, box-downscale to 180 px wide, place on a #111111 grid with 8 px gaps, draw the number with a 3×5 digit font scaled ×4, encode JPEG quality 85.

- [ ] **Step 4: Run them to see them pass**

Run: `go test ./internal/visual/ && go vet ./internal/visual/`
Expected: PASS.

- [ ] **Step 5: Commit** — `feat(visual): cut a video into shots with key frames and an overview`

### Task 2: `openace shots` agent tool

**Files:**
- Create: `internal/server/tools_shots.go`, `internal/server/tools_shots_test.go`
- Modify: `internal/agentcli/agentcli.go` (one `case "shots"` and `parseShots`), `internal/app/run.go` (`agentCommands["shots"]`, usage line), `internal/catalog/prompt.go` (`longTools`: add "`openace shots` several minutes")
- Test: `internal/agentcli/agentcli_test.go` (parse cases)

**Interfaces:**
- Consumes: `visual.Run`, `visual.Result` (Task 1); in the server, the same helpers `tools_frames.go` uses: `agentToolTask(ctx, b, "shots", skillVisual)`, `inputFile`, `framesExts`, `s.cfg.Fetch.FFmpegDir()`, `acquireFetchSlot`, `cancelWhenStale`, `detachedToolContext`, `transcribeTemp`, `mkdirInProduction`, `fetchProgress`, `ffmpegErr`, `fetchErr`.
- Produces:
  - Agent tool `"shots"`, body `{"in": "<rel video>", "threshold": 0.3}` (0 means default; allowed 0.05–0.9).
  - Response `{"dir": "analysis/shots/<folder>", "count": N, "overview": ["analysis/shots/<folder>/overview.jpg", …], "file": "analysis/shots/<folder>/shots.json"}`.
  - `shotsTimeout = 900 * time.Second` (var, for tests).
  - CLI `openace shots <video> [--threshold 0.3]` prints the dir, then `N shots`, then each overview path, one per line.

- [ ] **Step 1: Write the failing tests** — table test like `tools_frames_test.go`: forbidden without `visual-style-analysis`; bad extension; video not inside a folder; threshold 0.01 and 0.95 rejected; missing ffmpeg gives the frames tool's "ffmpeg is not installed" message; with a real ffmpeg (skip if absent) a generated 3-colour video returns `count: 3` and a `shots.json` whose `video` equals the request path; a second run on a shorter video leaves no `004_*.jpg` from a 4-shot first run. Agentcli: `shots a/v.mp4 --threshold 0.4` builds `{"in":"a/v.mp4","threshold":0.4}`; no argument and an absolute path print usage.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/server/ -run Shots && go test ./internal/agentcli/ -run Shots`
Expected: FAIL (`agentTools["shots"]` missing, `parseShots` undefined).

- [ ] **Step 3: Implement** — mirror `runFrames`/`framesInto`: write into a temp folder under `analysis/shots`, set `Result.Video`, then replace `analysis/shots/<folder>` with it (remove old, rename temp). Progress tool name `"shots"`.

- [ ] **Step 4: Run them to see them pass**

Run: `go test ./internal/server/ ./internal/agentcli/ ./internal/app/ ./internal/catalog/`
Expected: PASS.

- [ ] **Step 5: Commit** — `feat: openace shots agent tool`

### Task 3: Patterned visual styles in the store

**Files:**
- Modify: `internal/store/store.go` (append one migration), `internal/store/masterdata.go`
- Test: `internal/store/masterdata_test.go`

**Interfaces:**
- Produces:
  - Migration: `ALTER TABLE visual_styles ADD COLUMN shot_pattern INTEGER NOT NULL DEFAULT 0;`
  - `VisualStyle.ShotPattern bool` (read in `scanVisualStyle`, written in `CreateVisualStyle`; `visualCols` gains `shot_pattern`).
  - `CreateVisualStyle` when `v.ShotPattern`:
    - stores `sig_key = v.SigKey + "|pattern:" + v.ID` and skips `duplicateSig`;
    - for each source whose seen row is stale (see below), deletes that seen row and the `visual_style_sources` row with the same `source_key` before inserting.
  - `lookupSeen` for kind `visual`: a row whose entry is missing or has `shot_pattern = 0` returns `ok == false` (stale). Copywriting is unchanged.
  - `UpdateVisualStyle` leaves `shot_pattern` and `sig_key` as they are.

- [ ] **Step 1: Write the failing tests**

```go
func TestPatternedStylesShareALook(t *testing.T) {
	// two ShotPattern styles, same family+art style, different sources: both saved; SigKey has "|pattern:<id>"
	// an unpatterned style with that look: saved once; a second unpatterned one: *DuplicateStyleError
}
func TestStaleSeenIsNotSeen(t *testing.T) {
	// unpatterned style U with source "youtube:a"; LookupSeen("visual","youtube:a") → ok == false
	// RecordSeen("visual", {"youtube:b"}, "same", U.ID); LookupSeen → ok == false
	// patterned save with sources youtube:a, youtube:b succeeds; LookupSeen → ok, EntryID == new id
	// U still exists (GetVisualStyle) and no longer lists youtube:a in Sources
	// a second patterned save with youtube:a → *SourceSeenError
}
func TestUpdateKeepsPattern(t *testing.T) {
	// UpdateVisualStyle on a patterned style: no error, ShotPattern still true, SigKey unchanged
}
func TestMigrationLeavesOldStylesUnpatterned(t *testing.T) {
	// a style created without ShotPattern reads back ShotPattern == false
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/store/ -run 'Pattern|Stale|Migration'`
Expected: FAIL (`ShotPattern` undefined).

- [ ] **Step 3: Implement** the migration, field, `lookupSeen` stale rule (one extra `SELECT shot_pattern FROM visual_styles WHERE id=?`), and the patterned branch in `CreateVisualStyle`. `checkSeen` keeps working through `lookupSeen`.

- [ ] **Step 4: Run them to see them pass**

Run: `go test ./internal/store/`
Expected: PASS (existing dedup tests unchanged).

- [ ] **Step 5: Commit** — `feat(store): visual styles with a shot pattern may share a look`

### Task 4: One-video Visual Analysis and pattern-aware save

**Files:**
- Create: `internal/masterdata/pattern.go`, `internal/masterdata/pattern_test.go`
- Modify: `internal/server/tools_masterdata.go` (`mdMinVisualSources`, `saveVisual`, `agentVisualList`), `internal/server/masterdata_jobs.go` (drop the two-video checks), `internal/agentcli/agentcli.go` (`visual list --signatures` prints `pattern` when set), `web/src/components/masterdata/GenerateDialog.tsx` (`MIN_VISUAL = 1`)
- Test: `internal/server/tools_masterdata_test.go`, `internal/server/masterdata_jobs_test.go`, the GenerateDialog test if one exists (else `web/src/masterdata.test.ts` does not change)

**Interfaces:**
- Consumes: `store.VisualStyle.ShotPattern` (Task 3).
- Produces:
  - `func HasShotPattern(style string) bool` in `internal/masterdata`: true when a line, trimmed, equals `## Shot pattern` (case-insensitive), outside fenced code blocks.
  - `saveVisual` sets `ShotPattern: masterdata.HasShotPattern(string(style))`; minimum sources 1.
  - `mdListItem` gains `Pattern bool \`json:"pattern,omitempty"\``.
  - `minVisualVideos`, `errVisualFew`, `errVisualFewNew` and their two checks are removed.

- [ ] **Step 1: Write the failing tests**
  - `HasShotPattern`: `"# Style\n## Shot pattern\n| # |"` → true; `"## shot pattern  "` → true; `` "```\n## Shot pattern\n```" `` → false; `"### Shot pattern"` → false.
  - Rename `TestVisualSaveNeedsTwoSources` to `TestVisualSaveOneSource`: one source saves (201/200 as the other save tests); a style text with `## Shot pattern` saves twice for the same family and art style from two jobs; without it the second gives 409 "same as".
  - Jobs: a visual job with one link is created (no `errVisualFew`); a link whose seen row points at an unpatterned style is not skipped.
  - `visual-list` returns `"pattern": true` for the patterned style.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/masterdata/ ./internal/server/ -run 'Pattern|Visual|Job'`
Expected: FAIL.

- [ ] **Step 3: Implement** the changes above; GenerateDialog only changes the constant.

- [ ] **Step 4: Run them to see them pass**

Run: `go test ./internal/... && (cd web && npx tsc -b && npx vitest run)`
Expected: PASS.

- [ ] **Step 5: Commit** — `feat: visual analysis from one video, patterned styles never skipped as same`

### Task 5: Skills and roles

**Files:**
- Create: `internal/skills/builtin/reference-breakdown/SKILL.md`, `internal/skills/builtin/shot-pattern/SKILL.md`
- Modify: `internal/skills/builtin/visual-style-analysis/SKILL.md`, `internal/skills/upgrade.go`, `internal/catalog/roles.go`, `internal/skills/skills_test.go` (`wantNames`), `internal/catalog/library_test.go` and `catalog_test.go` where they pin role skills
- Test: those tests plus a new `TestUpgradeVisualStyleAnalysis` in `internal/skills/skills_test.go`

**Interfaces:**
- Produces:
  - Role `visual-analyst` skills `["visual-style-analysis", "reference-breakdown"]`; `storyboarder` `["storyboard-timing", "storyboard-format", "shot-pattern"]`; `animator` `["motion-animation", "remotion-composition", "platform-specs", "shot-pattern"]`. Names, goals and instructions unchanged. The three current versions go into `oldBuiltinRoles`.
  - `oldBuiltinSkills["visual-style-analysis"]` gains the sha256 of the current file (comment `// before the reference breakdown`).
  - Storyboard scene fields `pattern` (int, row number) and `route` (`"code" | "image" | "asset"`), optional, described only in `shot-pattern`.

Skill content (English; frontmatter `name` + `description` like the others):
- `reference-breakdown`: first line under the title: `Method and taxonomy adapted from rea-video by JuneYaooo (https://github.com/JuneYaooo/rea-video), Apache-2.0.` Then spec §2 in order: look first (`overview*.jpg`, then `NNN_a/b/c.jpg`, transcript), the 11 production methods plus AI edits, evidence rules (cite second/frame; "uncertain (leaning X)"; style alone is not evidence; missing metadata is not evidence), per-shot fields, whole-video fields, the rebuild routes, outputs `analysis/breakdown.md` and the `## Shot pattern` section format of spec §3 (columns exactly `# | seconds | share of video | narrative role | method | rebuild route | shot size / camera | transition | visual pattern`, "same set as N", How to use paragraph, rhythm, hook, prompt fragments per image route). Rule: never name the reference's product, person, brand or script in the pattern.
- `shot-pattern`: spec §5 for the Storyboarder (one scene per row, one scale factor, snap to word boundaries, 1.5× repeat rule from the first non-hook row, drop trailing rows never the hook, what it overrides in `storyboard-timing` and what still applies, the two fields) and the Animator (image route with `openace image --size 1080x1920`, `design/<scene id>.png`, "same set as N" reuse, shared component for many ids, code and asset routes, fallback to code animation after no engine or two engine errors and list those scenes in the report, transitions as in-scene entry/exit). First line: "Use only when `brief/visual.md` has a `## Shot pattern` section; otherwise ignore this skill."
- `visual-style-analysis` changes (rest verbatim): intro "At least one new video is needed."; step 2 stops only when no `new` video remains, report line `not saved: no new video`; new step after frames: "Run `openace shots <video>` on each video of the group and follow the reference-breakdown skill: write `analysis/breakdown.md` and the `## Shot pattern` section."; step 4 group minimum 1; step 5 adds `Shot pattern` after `Editing tempo` (several videos: what they share, name the most typical one); step 7: patterned styles show `pattern` in the list; step 8: when `style.md` has a Shot pattern, always save (never `skip --same-as`), name `<art style> – <rhythm or format> (<short source title>)` unless the brief names one; `skip --same-as` only when `openace shots` failed for every video; `--sources` at least 1; pick the 12 frames to cover the pattern's main shot types (frames from `analysis/frames/` or `analysis/shots/`, jpg only); report lines replace `not saved: needs at least 2 new videos` with `not saved: no new video`.

- [ ] **Step 1: Write the failing tests** — `wantNames` gains `reference-breakdown` and `shot-pattern` in sorted order; the role-skill tables expect the new lists; `TestUpgradeVisualStyleAnalysis`: write the previous embedded text (read from git into `testdata/visual-style-analysis-before-breakdown.md`) to a home, `Open`, and the file equals the new embedded version; a role stored equal to the old Visual Analyst is upgraded and keeps its default profile.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/skills/ ./internal/catalog/`
Expected: FAIL.

- [ ] **Step 3: Write the skills and role changes**

- [ ] **Step 4: Run them to see them pass**

Run: `go test ./internal/skills/ ./internal/catalog/ ./internal/server/`
Expected: PASS.

- [ ] **Step 5: Commit** — `feat: reference breakdown and shot pattern skills`

### Task 6: Attribution and docs

**Files:**
- Modify: `README.md` (one line in its credits section, or a new `## Credits` section at the end)
- Modify: `docs/superpowers/specs/2026-11-27-openace-reference-breakdown-design.md` only if something built differs

- [ ] **Step 1:** Add: "The reference breakdown (shot-by-shot production-method taxonomy and remake routes) is adapted from [rea-video](https://github.com/JuneYaooo/rea-video) by JuneYaooo, Apache-2.0. No rea-video code is included."
- [ ] **Step 2: Commit** — `docs: credit rea-video for the reference breakdown method`

### Task 7: Full checks and end-to-end run

- [ ] **Step 1:** `go vet ./... && go test ./...` → PASS.
- [ ] **Step 2:** `cd web && npx tsc -b && npx vitest run` → PASS; if `npm run build` was run, `git checkout web/dist/.gitkeep`.
- [ ] **Step 3:** E2E without paid keys, on a dev server from this worktree with its own `OPENACE_HOME` in the scratchpad:
  1. Generate a Visual style from one short public reference link (or a local upload) with a Claude Code profile.
  2. Check `analysis/shots/<folder>/shots.json`, `overview.jpg`, `analysis/breakdown.md`, and the saved style text with `## Shot pattern` (Visual page and `GET /api/masterdata/visual`).
  3. Start a Title to Video production with that style; image engine Codex CLI if signed in, else none (fallback path). Follow it through storyboard (`pattern`/`route` fields) and render.
  4. Write down what could not be run (paid voice/image engines) for the report.
- [ ] **Step 4:** Ask the owner before committing and pushing; then open the PR from this branch (no merge).
