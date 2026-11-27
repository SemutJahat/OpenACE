# Reference breakdown: shot-by-shot visual styles (rea-video flow)

Date: 2026-11-27
Status: approved

## Intent

The owner wants to give OpenACE one reference video, have it broken down shot by shot the way
[rea-video](https://github.com/JuneYaooo/rea-video) does, and keep the result as a reusable **visual style** in
Master Data. Productions on a new topic (Title to Video) then use that style: their own narration, but the
reference's rhythm, shot types, transitions and look.

rea-video itself does not make videos. It reverse-engineers one: it cuts the video into shots, gathers evidence for
how each shot was made (filmed, AI-generated, 3D, coded, screen recording, ...), and writes a remake plan. OpenACE
takes that flow and its rules, not its code (Python with heavy ML dependencies), and turns the remake plan into a
pattern the existing Title to Video crew follows.

## Owner's decisions

- **Version of their own = new topic, same frame (option B).** Not a near-copy remake of the reference with a few
  elements swapped.
- **One reference video is enough** for a visual style. The current minimum of two (decision of 2026-11-23) goes.
- **Approach 1:** upgrade the Visual Analysis team into the shot-by-shot breakdown, store the shot pattern inside the
  visual style, and let Title to Video read it. No new team.
- **Every reference becomes its own style (builder check, 1A).** A style with a shot pattern may share its family
  and art style with other styles ("Flat Vector – fast explainer rhythm from video X"). Duplicates are still
  stopped per source video. A video analysed before, whose style has no shot pattern, may be analysed again.
- **One reference shot = one storyboard scene (builder check, 2B).** The pattern's rhythm wins over the 2–6 s
  scene rule of `storyboard-timing`. A 45 s video may become 40+ scenes; the owner accepts the extra image calls
  and render time.

## Goals

- `openace shots <video>`: a new agent tool that cuts a video into shots with ffmpeg and writes, per shot, its start,
  end and key frames, plus one numbered overview sheet.
- A new built-in skill, `reference-breakdown`, that carries rea-video's rules to the agent: the production-method
  taxonomy, evidence before verdicts, narrative role per shot, on-screen packaging, and how each shot type is
  rebuilt in OpenACE.
- A visual style saved from a breakdown holds a **Shot pattern** section, so every production that uses the style
  gets it in `brief/visual.md`.
- Visual Analysis accepts one video, and a breakdown is never lost to a `same as` skip.
- Title to Video follows the shot pattern when the chosen style has one: the Storyboarder matches its rhythm and
  shot types, the Animator builds each scene the way the pattern says (code animation, or an `openace image`
  key frame animated in Remotion).
- rea-video is credited (Apache-2.0).

## Non-goals

- No AI video generation model. OpenACE only has image engines; "AI video" shots become an image key frame with
  motion, or code animation.
- No audio stem separation, BPM or sound-effect detection.
- No VIDEO.md package, no HTML/PDF report.
- No near-copy remake (option A): the reference's footage, audio, script and characters never go into the output.
- No new team, no new production type.

## Anti-goals

- Output that reuses the reference's footage, voice, music, script or characters.
- Breaking what Visual Analysis already guarantees: dedup of analysed videos, one style per job, `same as` skips.
- Verdicts without evidence ("looks AI") in the shot pattern.

## Constraints

- New code goes in new files or packages. Existing files change as little as possible.
- All new text (skill, prompts, CLI messages, UI) is in English.
- Changed built-in skills and roles keep their old text: the old `SKILL.md` sha256 goes into `oldBuiltinSkills`
  (`internal/skills/upgrade.go`), the old role into `oldBuiltinRoles` (`internal/catalog/roles.go`).
- No new dependencies (ffmpeg is already located by `internal/tools/fetch`).
- Parallel work: `feat/english-agents` (all roles and skills in English) merged into `main` (c34f6b8) before this
  work started; this branch builds on it. The old-text entries record those English versions.
- Status: approved by the owner on 2026-11-27.
- The `multi-accounts` session owns the image-engine and key code: this work only calls `openace image` as it is.
- The `ui-compact` session restyles `web/src`: the only UI change here is the minimum in `GenerateDialog.tsx`.

## Approaches considered

1. **Upgrade Visual Analysis, Title to Video reads the pattern (chosen).** One place makes styles; a breakdown is
   done once and reused for any number of titles. Costs: three built-in roles and two skills change, so the work
   waits on `feat/english-agents`.
2. **New built-in team "Reference to Video".** Reference plus new title in one production, style saved on the side.
   All new files, but it duplicates Title to Video and Visual Analysis and gives two ways to make a style.
3. **Automatic breakdown in the server.** Go measures each shot like rea-video's tools; the agent only reviews.
   Rejected: rea-video's measurements lean on ML models and heavy dependencies, and OpenACE's agents can look at
   frames themselves.

## Design

### 1. `openace shots <video>` (new package `internal/visual/`)

- `internal/visual/shots.go`: `Detect(ctx, ffmpegDir, video string, opts) ([]Shot, error)`.
  - Runs ffmpeg with `select='gt(scene,T)',showinfo` and reads each cut's `pts_time` from stderr.
  - Default threshold 0.3. Cuts closer than 0.4 s to the previous one are merged (flashes, fades).
  - At most 120 shots. A longer video keeps the 120 longest shots and merges the rest into their neighbours.
  - `Shot{N int, Start, End, Duration float64}` (seconds, 2 decimals). A video with no cut is one shot.
- Key frames: for each shot, the first, middle and last frame (inset 0.1 s from the cut), using the existing
  `fetch.FramesAt`. Names `NNN_a.jpg`, `NNN_b.jpg`, `NNN_c.jpg`.
- Overview: one JPEG sheet of every shot's middle frame, numbered, in order (`overview.jpg`; split into
  `overview_2.jpg`, ... after 40 shots). It uses the same grid code as `openace render frames` where that fits,
  otherwise ffmpeg `tile`.
- Output folder: `analysis/shots/<source folder name>/` with `shots.json`:
  `{"video":"source/x/video.mp4","duration":31.4,"fps":30,"shots":[{"n":1,"start":0,"end":2.37,"duration":2.37,"frames":["001_a.jpg","001_b.jpg","001_c.jpg"]}]}`.
  The run replaces that folder (temporary folder, then rename, like `openace frames`).
- Server: `internal/server/tools_shots.go`, registered in `agentTools` like `tools_frames.go`. Same input checks as
  `frames` (file in the production, mp4/mov/webm, inside a folder), same fetch slot and timeout pattern, progress
  shown on the task card. It needs the `visual-style-analysis` skill (`skillVisual`), like `frames`.
- CLI: `internal/agentcli` parses `openace shots <video> [--threshold 0.3]` and prints the folder, the shot count
  and the overview path. `internal/app/run.go` adds `shots` to `agentCommands` and to the usage line.

### 2. Skill `reference-breakdown` (new, `internal/skills/builtin/reference-breakdown/SKILL.md`)

English, with a header line crediting rea-video (Apache-2.0, © 2026 JuneYaooo) as the source of the method and
taxonomy. Content, adapted from rea-video's skill and references:

- **Look first.** Read `overview.jpg` for the whole video, then each shot's three frames. Use the transcript from
  `fetch` for narration and captions.
- **Production method per shot**, one of: live action, film/TV clip, AI video, avatar (talking portrait), 3D render,
  2D animation, stop-motion, code/template motion graphics, screen recording, still with motion (pan/zoom on a
  photo), static frame. Plus AI edits on live action (face swap, lip-sync, restyle).
- **Evidence before verdict.** Each label cites what is visible (frame and second): hands and text artefacts,
  physics, geometry that stays exact (code), whole-frame flat motion (still with motion). Not sure means
  "uncertain (leaning X)", never a guess stated as fact. Style alone is not evidence (cartoon 3D can be AI or a
  Blender render).
- **Per shot also:** shot size and camera move, transition into the next shot, narrative role (hook, context,
  information, proof, turn, conclusion, call to action, mood), on-screen text and how it enters, stickers or
  picture-in-picture.
- **Whole video:** the hook (first seconds), shot rhythm (average and range of shot length, cuts per 10 s, whether
  cuts follow the beat or the words), the order of narrative roles, the mix of production methods.
- **Rebuild route in OpenACE** per production method:
  - code/template, kinetic text, UI, charts → code animation in Remotion;
  - AI video, 3D, 2D, stop-motion, live action, film clip, avatar → an `openace image` key frame in the style's look,
    animated in the scene component (pan, zoom, parallax, layered elements);
  - still with motion, static frame → `openace image` with the matching move;
  - screen recording and other real material → the owner's asset when the production has one, otherwise a code
    mock-up; never the reference's pixels.
- **Writes** `analysis/breakdown.md` (one row per shot with the fields above) and the **Shot pattern** section of
  `analysis/style.md` (below).

### 3. Shot pattern inside the visual style

The style text (`analysis/style.md`, saved by `openace visual save --style`) gets one more section after
"Editing tempo": `## Shot pattern`. It is plain Markdown, so the text itself needs no new field or API and reaches
`brief/visual.md` through the existing `visualMD` helper (the one store change, a `shot_pattern` flag, is in §4). It holds:

- a short "How to use" paragraph (scale the pattern to the new narration; do not copy the reference's content);
- rhythm: average shot length, range, cuts per 10 seconds, what cuts follow;
- the hook: what the first 1–3 seconds do;
- the sequence: a table, one row per shot (at most 120 rows, like `openace shots`):
  `# | seconds | share of video | narrative role | method | rebuild route | shot size / camera | transition | visual pattern`
  where "visual pattern" describes the shot in general terms (a subject, not the reference's product or person);
  rows that show the same set or subject say so ("same set as 3"), so a key frame can be reused;
- an image prompt fragment per rebuild route that uses images.

The 12 saved frames are picked to cover the main shot types of the pattern.

### 4. Visual Analysis with one video

- Server: `minVisualVideos` (`masterdata_jobs.go`) and `mdMinVisualSources` (`tools_masterdata.go`) become 1. The
  error texts that say "at least 2" change to match.
- Web: `MIN_VISUAL` in `GenerateDialog.tsx` becomes 1, and its hint text matches.
- One job still saves at most one style, from the largest same-look group (now possibly one video). Videos left
  out are still reported `not saved: look differs from the other videos` and not marked as seen, so they can be
  analysed in another job.

#### Patterned styles may share a look (1A)

- Store: a new migration adds `visual_styles.shot_pattern INTEGER NOT NULL DEFAULT 0`. The server sets it when the
  saved style text has a `## Shot pattern` heading (the text is the single source of truth; no extra flag).
- A patterned style skips the `duplicateSig` check. Its stored `sig_key` is the usual key plus `|pattern:<style id>`,
  so the existing unique index `visual_styles_sig` stays and still guards the unpatterned styles (the seeded ones
  among them). A later unpatterned save is still compared with unpatterned styles only, as today.
- The `visual list --signatures` output marks patterned styles, so the agent can see them, but the skill no
  longer skips a breakdown as `same as`: when the breakdown has a shot pattern (always, after this change), it
  saves. `visual skip --same-as` stays for the case where `openace shots` failed and no pattern could be written.
- Re-analysis: a `masterdata_seen` row of kind `visual` whose entry is missing or has `shot_pattern = 0` (an old
  style, a seeded style, or a `same as` skip onto one) no longer counts as seen, for `visual check`, for
  Generate's dedup in `masterdata_jobs.go`, and for save. Saving a patterned style for that source replaces the
  old seen row. Deleting the old unpatterned style is not needed and does not happen.
- The style name says what sets it apart: `<art style> – <rhythm or format> (<source title, short>)`, unless the
  brief names the style.
- Skill `visual-style-analysis` (changed; the old text's sha256 goes into `oldBuiltinSkills`):
  - one new video is enough; the "fewer than two" stop becomes "no new video";
  - after `frames`, run `openace shots` on each video of the group and follow `reference-breakdown`;
  - `style.md` gets the Shot pattern section; when the group has several videos, the pattern describes what they
    share and names the most typical video;
  - the rest (classification, signatures, dedup, skip/save, report lines) stays as it is.
- Role Visual Analyst gains the skill `reference-breakdown` (old version into `oldBuiltinRoles`).

### 5. Title to Video follows the pattern

- New skill `shot-pattern` (new file) for the Storyboarder and the Animator. When `brief/visual.md` has a
  `## Shot pattern` section:
  - **Storyboarder (2B):** one scene per pattern row. Scene lengths follow the rows' seconds, scaled by one factor
    so the scenes cover the whole narration in `alignment.json`; each cut snaps to the nearest word boundary. When
    the narration is longer than the scaled pattern allows (a scene would pass 1.5× its row), the pattern repeats
    from its first non-hook row; when shorter, trailing rows are dropped, never the hook. This overrides
    `storyboard-timing`'s 2–6 s and sentence-boundary rules; the other rules of that skill (contiguous scenes from
    0, `start`/`end`/`durationSec`, `onScreenText` limits) still apply. Each scene in `script/storyboard.json`
    gets two optional fields: `pattern` (the row number it follows) and `route` (`code`, `image`, or `asset`).
    `visual` uses the row's visual pattern with the new topic's subject.
  - **Animator:** for `route: image`, make the key frame with `openace image` (9:16, `--size 1080x1920`, no text in
    the image, the row's prompt fragment plus `brief/visual/` frames as references), save it to
    `design/<scene id>.png`, and animate it in the scene component with `staticFile`. Rows marked "same set as N"
    reuse that key frame with another crop, zoom or layer instead of a new image. For many scenes, one shared
    component with props may serve several scene ids in `src/scenes/index.ts`. For `route: code`, animate in code
    as today. For `route: asset`, use the production's asset.
  - **No image engine:** when `openace image` fails because no engine resolves (or the engine errors twice), the
    scene falls back to code animation and the Animator lists those scenes in its report. The production never
    blocks on images, scheduled ones included. There is no image cap beyond one per image-route scene.
  - **Transitions** follow the pattern's column as entry and exit animation inside each scene component. The
    Motion composition and `motionData.ts` do not change (scenes stay back to back).
  - Without a Shot pattern section, both roles work exactly as today.
- Roles Storyboarder and Animator gain the skill `shot-pattern` (old versions into `oldBuiltinRoles`). Their
  instructions do not change.
- The owner's decision of 2026-11-24 still holds: every scene is a Remotion component; images are content inside
  it.
- `storyboard-format` and `storyboard-timing` stay unchanged; the two new fields are optional and described in
  `shot-pattern`.

### 6. Attribution

- `reference-breakdown/SKILL.md` header credits rea-video and its licence.
- README "Credits" (or a new short section) gets one line: the reference breakdown method and taxonomy are
  adapted from rea-video by JuneYaooo, Apache-2.0. No rea-video code is copied, so no licence file is vendored.

## Testing

- `internal/visual`: shot detection on a video generated in the test with ffmpeg `lavfi` (colour blocks with known
  cut times): cut times within one frame, merge of close cuts, one-shot video, the 120-shot cap. Skipped when
  ffmpeg is missing, like the existing fetch tests.
- Server: `tools_shots` input checks and skill gate (table tests like `tools_frames`); visual save and generate
  accept one video; the `oldBuiltinSkills`/`oldBuiltinRoles` upgrade tests cover the changed skill and roles.
- Store: two patterned styles with the same family and art style both save; an unpatterned duplicate is still
  refused; a source seen onto an unpatterned style (or a seeded one) checks as new, and saving a patterned style
  replaces its seen row; the migration leaves existing styles unpatterned.
- Web: the GenerateDialog test for the minimum.
- End to end, without paid keys: a Visual Analysis job on one short reference video with a subscription agent
  (Claude Code), checking `analysis/shots/`, `breakdown.md`, the saved style with its Shot pattern; then a Title
  to Video production with that style, using the Codex CLI image engine if it is signed in, through the Remotion
  render. What could not be run is reported.
- `go vet ./...`, `go test ./...`, `npx tsc -b`, `npx vitest run` pass.

## Left to the builder

- The exact ffmpeg arguments and parsing for scene detection and the overview sheet.
- Wording of the two new skills within the content above.
- Whether `openace shots` also accepts `--max` (not required).
