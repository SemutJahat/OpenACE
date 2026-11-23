# Judul ke Video Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Turn a title and goal (from a calendar item or the production form) into a finished 9:16 motion-graphics video through one new built-in team, and retire the old video teams.

**Architecture:**
- `internal/catalog` gains three roles (Penulis Narasi, Storyboarder, Animator) and the team `judul-ke-video`. Five old teams and the Cloner role are retired at start.
- The server builds this team's productions through one helper, used by both the form and a new "Buat video" route on plan items. Prepare writes `brief/` from persona, copywriting and visual style.
- The Remotion template gains a `Motion` composition. Its fps comes from data, the Animator's scene components are loaded from a registry, and it adds word captions and a sources end card.

**Tech Stack:** Go 1.27 (net/http, SQLite store), React + TypeScript + shadcn/ui + vitest, Remotion 4.0.545.

**Spec:** `docs/superpowers/specs/2026-11-24-openace-judul-ke-video-design.md`

## Global Constraints

- UI copy, skill text and server error messages are in Indonesian.
- No new Go dependencies.
- No new npm dependencies in `web/`. The Remotion template (`internal/render/template`) gains none either (changed 2026-11-24: `@remotion/google-fonts` made bundles 45-55 s and a failed font load hung the render; fonts load straight from Google Fonts).
- Radix Icons only, and the existing shadcn components.
- Agents never see provider keys.
- Team `judul-ke-video`, name "Judul ke Video", stages in order: `research` → `narration-script` → `voice` → `storyboard` → `animate` → `review` → `publish`.
- Retired built-in teams: `riset-naskah`, `riset-visual-narasi`, `explainer-pendek`, `cerita-pendek`, `clone-reproduce`. Retired built-in role: `cloner`. `carousel` and its roles stay.
- Target length comes from the copywriting signature `length`:
  - `short` is 15–30 s;
  - `medium` is 30–60 s;
  - `long` is 60–90 s;
  - empty or unknown is 30–60 s.
- `script/sources.json` is an array of 0–5 `{title, site, url}` objects. The end card shows "Sumber", lists `judul — situs`, shows the persona logo when there is one, and lasts 3.5 s. With 0 sources there is no card.
- Motion video is 1080×1920. fps is an integer from 24 to 60. Styles: Frame-by-Frame and 3D Render use 24, others 30, and a style without a "Frame rate (fixed)" section uses 30.
- Persona colors replace the style palette. Persona fonts load straight from Google Fonts at render time. An unknown or failed font becomes `sans-serif`.
- Commit messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Never stage `.DS_Store`, `.claude/`, `.superpowers/`, `web/tsconfig.tsbuildinfo`. Stage files by name.
- After a web build, run `git checkout web/dist/.gitkeep`.
- `go vet ./...` and `go test -race ./...` pass before each Go commit.

**Ruling (plan):** OpenACE has no production delete, so the spec's "produksi dihapus" sync has no trigger and is not built. A plan whose items are `diproduksi` stays locked against deletion, as part A already enforces.

## Review Focus

1. An owner-edited retired built-in team is still removed. Team `my-team` (not built-in) survives. The `cloner` role survives while a custom team uses it. (Task 1 test.)
2. A production made with a retired team can still retry a task: its prompt uses the role outputs, with no error. (Task 1 test.)
3. "Buat video" pressed twice on one item, or on an item already `diproduksi`: the second press gives 409 and only one production exists. (Task 5 test.)
4. A persona with no colors, fonts or logo still produces complete brief files:
   - `persona.md` has no Warna/Font section;
   - there is no `brief/logo.*`;
   - `motion.json` with `sources: []` gives no end card, and its duration equals the last scene end.
   (Task 4 and Task 6 tests/checks.)
5. Production `done` changes only the items linked to it. Items of other productions, and items still `direncanakan`, stay unchanged. (Task 3 test.)

---

### Task 1: Roles, team, and retiring the old teams

**Files:**
- Modify: `internal/catalog/roles.go`, `internal/catalog/teams.go`, `internal/catalog/library.go`, `internal/catalog/prompt.go`, `cmd/openace/main.go`
- Test: `internal/catalog/library_test.go`, `internal/catalog/catalog_test.go`, and every test that names a retired team or `cloner`. Find them with `grep -rln 'riset-naskah\|riset-visual-narasi\|explainer-pendek\|cerita-pendek\|clone-reproduce\|"cloner"' internal cmd web/src`.

**Interfaces:**
- Produces:
  - `catalog.TitleVideoTeam = "judul-ke-video"`.
  - Roles, each `{ID, Name, Outputs, Skills}`:
    - `narration-writer`, "Penulis Narasi", `[script/narration.txt, script/sources.json]`, `[title-narration]`;
    - `storyboarder`, "Storyboarder", `[script/storyboard.json]`, `[storyboard-timing, storyboard-format]`;
    - `animator`, "Animator", `[renders/video.mp4]`, `[motion-animation, remotion-composition, platform-specs]`.
    - Goal and Instructions are short Indonesian lines that point to their skill.
  - Team `{ID: TitleVideoTeam, Name: "Judul ke Video", ContentType: "video", Builtin: true}` with these stages:
    - `research`/researcher;
    - `narration-script`/narration-writer, after research;
    - `voice`/narrator, after narration-script;
    - `storyboard`/storyboarder, after voice and narration-script;
    - `animate`/animator, after storyboard, voice and narration-script;
    - `review`/reviewer, after animate;
    - `publish`/publisher, after review.
  - `func (l *Library) RetireBuiltins(ctx context.Context) error`:
    - deletes stored teams whose ID is in `retiredTeams` and that are stored with `Builtin == true`;
    - deletes role `cloner` when no stored team uses it (`store.RoleInUse`);
    - running it twice is a no-op.
  - `var retiredTeams = []string{"riset-naskah", "riset-visual-narasi", "explainer-pendek", "cerita-pendek", "clone-reproduce"}`.
- Remove the five teams from `Teams` and from `oldBuiltinTeams`, and `cloner` from `Roles` and `oldBuiltinRoles`. Fix the count asserts in `library_test.go` (for example `len(oldBuiltinTeams) != 11`) to the new counts.
- `usesLongTools` in `prompt.go` also returns true for `motion-animation`.
- `cmd/openace/main.go` calls `lib.RetireBuiltins(ctx)` right after `lib.UpgradeBuiltinTeams(ctx)`, and returns its error.

- [ ] **Step 1: Write the failing tests** in `internal/catalog/library_test.go`:
  - `TestRetireBuiltins`:
    - store the retired teams as built-ins; edit `explainer-pendek`'s name first;
    - also store a custom team `my-team` (Builtin false) with a `researcher` stage, plus role `cloner`;
    - after `RetireBuiltins`, all five IDs return `ErrNotFound`, `my-team` remains, and `cloner` is gone;
    - a second `RetireBuiltins` returns nil;
    - after `Seed`, none of the five comes back.
  - `TestRetireKeepsClonerInUse`: custom team `mine` with a `cloner` stage. After `RetireBuiltins`, role `cloner` still exists.
  - `TestTitleVideoTeam`:
    - `findTeam(TitleVideoTeam)` exists;
    - its stage IDs are exactly the seven in order;
    - `Validate` passes with every role existing;
    - roles `narration-writer`, `storyboarder` and `animator` have the outputs and skills listed above.
  - In `internal/catalog/catalog_test.go`, `TestUsesLongToolsMotion`: `usesLongTools([]string{"motion-animation"})` is true.
- [ ] **Step 2: Run** `go test ./internal/catalog/ -run 'Retire|TitleVideo|LongToolsMotion'`. Expect FAIL (undefined names).
- [ ] **Step 3: Implement** the Interfaces above. Then update the tests found by the grep:
  - a test that only needs some team uses `carousel`, `judul-ke-video`, or a team it creates itself;
  - a test of Cloner-specific behaviour that no longer exists is deleted;
  - a prompt test of source URLs keeps working with a role named in the test itself (for example `Role{Name: "Researcher"}`).
- [ ] **Step 4: Retry test for old productions.** In `internal/pipeline` (next to the existing retry tests), add `TestRetryTaskOfRetiredTeam`:
  - create a production with a test team;
  - delete the team from the library;
  - retry one of its tasks;
  - expect no error, and a prompt that lists the role's outputs.
- [ ] **Step 5: Run** `go vet ./... && go test -race ./...`. Expect PASS.
- [ ] **Step 6: Commit** `feat(catalog): judul ke video team, retire old video teams`.

### Task 2: Skills for the new roles and the Narrator

**Files:**
- Create: `internal/skills/builtin/title-narration/SKILL.md`, `internal/skills/builtin/storyboard-timing/SKILL.md`, `internal/skills/builtin/motion-animation/SKILL.md`
- Modify: `internal/skills/builtin/narration-tts/SKILL.md`, `internal/skills/upgrade.go` (`oldBuiltinSkills`)
- Test: `internal/skills/` existing seed/upgrade tests, plus a new content test

**Interfaces:**
- Consumes:
  - role and skill names from Task 1;
  - brief files from Task 4: `brief/item.md`, `brief/persona.md`, `brief/copywriting.md`, `brief/visual.md`, `brief/voice.txt`, `brief/logo.<ext>`, `brief/visual/`;
  - Motion data from Task 6: `remotion/src/data/motion.json`, `remotion/src/scenes/index.ts`, composition `Motion`.
- Each SKILL.md has front matter `name` and `description`, then numbered "Langkah kerja", "Output", "Aturan" and "Selesai" sections, like `narration-tts`.

- [ ] **Step 1: Write the failing test** `TestNewSkillsContent` in `internal/skills/`. It reads the embedded files and asserts these substrings:
  - `title-narration`: `brief/item.md`, `script/narration.txt`, `script/sources.json`, `15–30`, `30–60`, `60–90`, `2,3 kata per detik`, `maksimal 5`.
  - `storyboard-timing`: `audio/alignment.json`, `start`, `end`, `0,5 detik`, `script/storyboard.json`.
  - `motion-animation`:
    - `brief/visual.md`, `Frame rate (fixed)`, `brief/persona.md`, `motion.json`, `src/scenes/index.ts`;
    - `--composition Motion`, `render frames`, `sans-serif`;
    - `Root.tsx` appears in a "jangan disunting" sentence.
  - `narration-tts`: `script/narration.txt`, `brief/voice.txt`.
- [ ] **Step 2: Run** `go test ./internal/skills/ -run NewSkillsContent`. Expect FAIL.
- [ ] **Step 3: Before editing** `narration-tts/SKILL.md`, run `shasum -a 256 internal/skills/builtin/narration-tts/SKILL.md`. Add that sum to `oldBuiltinSkills["narration-tts"]` with a comment naming this change.
- [ ] **Step 4: Write the skills:**
  - **title-narration:**
    - read the brief files and `research/research.md`;
    - pick the target range from the copywriting `length` using the Global Constraints table, at 2,3 kata per detik;
    - write in persona tone and language, following the copywriting format;
    - write `script/narration.txt`, one sentence per line, with numbers and symbols written as spoken;
    - count the words before finishing;
    - write `script/sources.json` (maksimal 5): only sources the narration actually uses, ordered by how much is used, shown as title and site.
  - **storyboard-timing:**
    - split the narration into scenes of about 2–6 s;
    - each scene's `start` is its first word's `start`; its `end` is the next scene's first word `start`;
    - the first scene starts at 0, and the last ends at the last word's `end` plus 0,5 detik;
    - each scene gets `text` (screen text, may be empty) and `visual` (what appears and moves, in the style's terms);
    - keep the `storyboard-format` fields, plus `start`/`end`.
  - **motion-animation:**
    1. read the style guide and its fps from the "Frame rate (fixed)" section (30 if absent);
    2. colors: persona colors replace the style palette, and the style palette is used if the persona has none;
    3. fonts: persona heading/body names;
    4. write `remotion/src/data/motion.json` (shape in Task 6) from the storyboard, alignment and sources;
    5. write one component per scene in `remotion/src/scenes/` and register it in `src/scenes/index.ts`. Never edit `Root.tsx`;
    6. work one scene at a time and check each with `"$OPENACE_BIN" render frames --composition Motion --at <detik>`;
    7. render with `"$OPENACE_BIN" render video --composition Motion`, then check the result with `render frames --in renders/video.mp4`;
    8. report any font that fell back to `sans-serif`.
  - **narration-tts:**
    - take the narration from `script/narration.txt` when present; otherwise from `script/storyboard.json` as now;
    - use `--voice $(cat brief/voice.txt)` when that file is non-empty;
    - check the duration against the target range when there is no storyboard yet, and against the storyboard otherwise.
- [ ] **Step 5: Run** `go test -race ./internal/skills/ ./internal/catalog/`. Expect PASS. Existing upgrade tests must still pass.
- [ ] **Step 6: Commit** `feat(skills): narration, storyboard timing and motion animation skills`.

### Task 3: Store: production master-data IDs, item link and status sync, persona voice

**Files:**
- Modify: `internal/store/store.go` (migration 12), `internal/store/productions.go`, `internal/store/plans.go`, `internal/store/upgrade_test.go`, `internal/pipeline/engine.go` (NewProduction pass-through), `internal/masterdata/persona.go`
- Test: `internal/store/production_test.go`, `internal/store/plans_test.go`, `internal/masterdata/persona_test.go`

**Interfaces:**
- Produces:
  - Migration 12:
    ```sql
    ALTER TABLE productions ADD COLUMN persona_id TEXT NOT NULL DEFAULT '';
    ALTER TABLE productions ADD COLUMN copywriting_id TEXT NOT NULL DEFAULT '';
    ALTER TABLE productions ADD COLUMN visual_style_id TEXT NOT NULL DEFAULT '';
    ```
    `upgrade_test.go` expects `user_version` 12.
  - `store.Production` gains `PersonaID, CopywritingID, VisualStyleID string`, stored and read by every production read.
  - `pipeline.NewProduction` gains the same three fields, passed to `CreateProduction`.
  - `func (s *Store) LinkPlanItemProduction(ctx context.Context, itemID, productionID string) error`:
    - sets `production_id` and status `diproduksi` only when the item's status is `direncanakan`;
    - returns `ErrNotFound` for an unknown item, and an error wrapping `ErrConflict` when the status is anything else.
  - `SetProductionStatus(ctx, id, "done")`, in the same transaction, sets status `selesai` and `updated_at` on plan items with that `production_id` and status `diproduksi`. Other statuses touch no items.
  - `masterdata.PersonaIdentity` gains `Voice string \`json:"voice"\``. Validation: at most 100 characters and no whitespace, else error `suara tidak valid`. `personaMD` does not print it.

- [ ] **Step 1: Write the failing tests:**
  - `TestProductionMasterDataIDs`: create with the three IDs; `GetProduction` and `ListProductions` return them; an old row reads `""`.
  - `TestLinkPlanItemProduction`:
    - a planned item links, giving status `diproduksi` and the production ID;
    - a second link gives `ErrConflict`;
    - an unknown item gives `ErrNotFound`.
  - `TestProductionDoneSyncsItems`:
    - items A (linked to P1, diproduksi), B (linked to P2, diproduksi) and C (direncanakan);
    - `SetProductionStatus(P1, "done")` makes A `selesai`, while B and C are unchanged;
    - `SetProductionStatus(P2, "failed")` leaves B `diproduksi`.
  - `TestPersonaVoice`: `"abc123"` is valid; `"a b"` and a 101-character string give `suara tidak valid`; `personaMD` output does not contain the voice.
- [ ] **Step 2: Run** `go test ./internal/store/ ./internal/masterdata/ ./internal/server/ -run 'MasterDataIDs|LinkPlanItem|DoneSyncs|PersonaVoice'`. Expect FAIL.
- [ ] **Step 3: Implement** the Interfaces above.
- [ ] **Step 4: Run** `go vet ./... && go test -race ./...`. Expect PASS.
- [ ] **Step 5: Commit** `feat(store): production master data, plan item link and done sync`.

### Task 4: Server: creating title-video productions, brief files, voices route

**Files:**
- Create: `internal/server/titlevideo.go`, `internal/server/titlevideo_test.go`
- Modify: `internal/server/productions.go` (delegate when the team is `judul-ke-video`), `internal/server/server.go` (route), `internal/server/tools_tts.go` (voices route handler next to `agentTTSVoices`)

**Interfaces:**
- Consumes: Task 1 `catalog.TitleVideoTeam`; Task 3 `NewProduction` IDs and `PersonaIdentity.Voice`; existing `personaMD`, `copywritingMD`, `visualMD`, `s.personaDir`, `s.elevenKey`, `s.Credential`.
- Produces:
  - `type titleVideoInput struct { Title, Goal, Date, Direction, PersonaID, CopywritingID, VisualStyleID, Language, ImageEngine, DirectorProfileID string; Platforms []string; Roles map[string]string; Prepare func(ctx context.Context, p store.Production) error }`.
    - `Date` and `Direction` are empty for manual productions.
    - `Prepare` is an extra step run after the brief files are written (Task 5 links the item there).
  - `func (s *Server) startTitleVideo(ctx context.Context, in titleVideoInput) (store.Production, []store.Task, int, string)`: it returns an HTTP code and message on failure, and code 0 on success. Checks run in this order, and nothing is created on failure:
    1. team `judul-ke-video` exists, else 409 `team judul-ke-video tidak ada; jalankan ulang OpenACE untuk memulihkannya`;
    2. persona, copywriting and visual style exist, else 400 with the same messages `createPlan` uses for each;
    3. credential `elevenlabs` exists, else 400 `kunci ElevenLabs belum diisi; isi di halaman Agent`;
    4. a voice exists (persona `Voice`, else setting `tts.voice`), else 400 `pilih suara untuk persona ini, atau suara default di halaman Agent`;
    5. every team role resolves to an existing profile, in the order request, then team `Roles`, then role `DefaultProfileID`. The errors are the existing `peran <id> belum punya profil` and `profil untuk peran <id> tidak ditemukan`.
  - Prepare writes, under `<production>/brief/`:
    - `item.md`: `# <judul>`, then `Goal: <goal or "(tidak diisi)">`, `Tanggal tayang: <date>` when set, and `Arahan: <direction>` when set;
    - `persona.md`, `copywriting.md` and `visual.md` (existing helpers);
    - `voice.txt`: the persona voice ID or empty;
    - `logo.<ext>`: copied from the persona folder when the persona has a logo;
    - `visual/`: copies of the style's frame files from `<masterdata root>/visual/<id>/frames/` (same root `masterdata_api.go` uses).
    - Then it prepares `remotion/` (same as `createProduction`, non-fatal) and runs `in.Prepare` if set.
  - Brief text (`titleVideoBrief`) lists judul, goal, persona, copywriting and gaya, and points to `brief/`.
  - The production is created with Kind `content`, the three master-data IDs, and Language `in.Language` or `id`.
  - `createProduction`: when the resolved team is `judul-ke-video`, it reads `goal`, `personaId`, `copywritingId` and `visualStyleId` from the body, ignores `brief`, `sourceUrls` and `sourceVideos`, and calls `startTitleVideo`. The 201 response shape is unchanged.
  - `GET /api/tts/voices` returns 200 `[{"id","name","labels"}]` from `Voices` with the stored key. With no key it gives 400 and the credential error message; other failures give 502 with the TTS error text.

- [ ] **Step 1: Write the failing tests** in `titlevideo_test.go`, using the server test harness the plan tests use, with a fake ElevenLabs server via `Config.TTSBaseURL`:
  - `TestTitleVideoChecks`: each check failure (missing team, persona, copywriting, style, key, voice, profile) gives its code and message, and there are 0 productions afterwards.
  - `TestTitleVideoBriefFiles`:
    - a full persona (colors, fonts, logo, voice `v1`) and a style with 2 frames;
    - `POST /api/productions` with team `judul-ke-video` gives 201;
    - the production has the three IDs;
    - `brief/item.md` contains `Goal: (tidak diisi)` when goal is empty;
    - `brief/voice.txt` is `v1`;
    - `brief/logo.png` exists, and `brief/visual/` has 2 files.
  - `TestTitleVideoBarePersona`: a persona with only a name, plus setting `tts.voice` = `d1`. The response is 201, `persona.md` has no `## Warna` and no `## Font`, there is no `brief/logo.*`, and `voice.txt` is empty.
  - `TestTTSVoicesRoute`: with a fake server, 200 with 2 voices; with no key, 400.
- [ ] **Step 2: Run** `go test ./internal/server/ -run 'TitleVideo|TTSVoicesRoute'`. Expect FAIL.
- [ ] **Step 3: Implement** the Interfaces above.
- [ ] **Step 4: Run** `go vet ./... && go test -race ./...`. Expect PASS.
- [ ] **Step 5: Commit** `feat(server): title-to-video productions and voices route`.

### Task 5: Server: "Buat video" from a plan item, master-data names on productions

**Files:**
- Modify: `internal/server/plans_api.go` (route), `internal/server/titlevideo.go`, the production JSON builder used by `productionWithTasks`
- Test: `internal/server/titlevideo_test.go`

**Interfaces:**
- Consumes: Task 4 `startTitleVideo`; Task 3 `LinkPlanItemProduction`.
- Produces:
  - `POST /api/plan-items/{id}/produce` with body `{roles?: {roleID: profileID}}`:
    - an unknown item gives the existing plan-item 404 message;
    - an item not `direncanakan` gives 409 `item ini sudah diproduksi`;
    - otherwise it calls `startTitleVideo` with the item's title, goal and date, the plan's direction, the plan's persona, the item's copywriting and visual style, Language `id`, and no platforms;
    - its `Prepare` calls `LinkPlanItemProduction`. A conflict there fails with `item ini sudah diproduksi`;
    - success gives 201 `{production, tasks, item}` and publishes the `plan` event for the item's plan.
  - The production JSON gains `persona`, `copywriting` and `visualStyle`, each `{id, name}` or null when the ID is empty. A deleted entry gives name `(dihapus)`. Names are resolved with one list query per kind per request.
- [ ] **Step 1: Write the failing tests:**
  - `TestProducePlanItem`:
    - a planned item gives 201;
    - the item is `diproduksi` with `productionId` set;
    - the production title equals the item title, and `brief/item.md` holds the item's goal and date;
    - a second POST gives 409 `item ini sudah diproduksi` and still only 1 production;
    - an unknown ID gives 404.
  - `TestProductionMasterDataNames`:
    - the production JSON names persona, copywriting and style;
    - after deleting the copywriting, its name is `(dihapus)`;
    - a production without IDs has null for all three.
- [ ] **Step 2: Run** `go test ./internal/server/ -run 'ProducePlanItem|MasterDataNames'`. Expect FAIL.
- [ ] **Step 3: Implement** the Interfaces above.
- [ ] **Step 4: Run** `go vet ./... && go test -race ./...`. Expect PASS.
- [ ] **Step 5: Commit** `feat(server): make a video from a plan item`.

### Task 6: Remotion template: the Motion composition

**Files:**
- Modify: `internal/render/template/package.json`, `internal/render/template/package-lock.json`, `internal/render/template/src/Root.tsx`, `internal/render/template/src/types.ts`
- Create:
  - `internal/render/template/src/Motion.tsx`;
  - `src/motion.ts` (timing and validation);
  - `src/fonts.ts`;
  - `src/components/MotionCaptions.tsx`;
  - `src/components/SourcesCard.tsx`;
  - `src/data/motion.json`;
  - `src/scenes/index.ts`;
  - `src/scenes/Contoh.tsx`.
- Test: `internal/render/render_test.go` (embedded-file checks)

**Interfaces:**
- Produces:
  - `motion.json` shape (`MotionData` in `types.ts`):
    ```json
    {"fps":30,"audio":"audio/narration.mp3","alignment":"audio/alignment.json",
     "scenes":[{"id":"s1","start":0,"end":3.2}],
     "captions":{"enabled":true,"combineMs":800},
     "theme":{"colors":["#112233"],"headingFont":"Poppins","bodyFont":"Inter"},
     "logo":"brief/logo.png","sources":[{"title":"…","site":"…"}],"endCardSeconds":3.5}
    ```
    Paths use the same `staticFile` convention as `video.json`. `logo` may be `""`.
  - The default `motion.json` has one scene `contoh` (0–2 s), no audio (`""`), no sources, and fps 30.
  - The registry `src/scenes/index.ts` exports `scenes: Record<string, React.FC<SceneProps>>`, where `SceneProps = {durationInFrames: number; theme: Theme}`. `Contoh` is a minimal placeholder.
  - `src/motion.ts`:
    - `validateMotion(d: MotionData, registry): void` throws these Indonesian messages:
      - `fps harus bilangan bulat 24 sampai 60`;
      - `adegan kosong`;
      - `adegan harus berurutan tanpa celah: <id>` (first `start` ≠ 0, `end` ≤ `start`, or `start` ≠ previous `end` beyond 0.001);
      - `komponen adegan tidak ada: <id>`;
      - `sumber maksimal 5`.
    - `motionTimeline(d)` returns, per scene, `{from: round(start*fps), duration: round(end*fps) - round(start*fps)}`, and `total`, which is the last scene's end frame plus `round(endCardSeconds*fps)` when `sources.length > 0`.
  - Composition `Motion`: 1080×1920, `fps` from data. `calculateMetadata` validates, loads caption pages like `calculateMain`, and returns `durationInFrames: total` and `fps`. Scenes are plain `Sequence`s (hard cuts). Audio comes from `<Audio>` when `audio` is non-empty.
  - `fonts.ts`: `loadThemeFonts(theme): Promise<{heading: string; body: string}>` loads the font straight from the Google Fonts css2 endpoint with `FontFace` (15 s timeout, never throws). An empty or unknown name, or any failed load, gives `sans-serif`. No npm package (changed 2026-11-24, see Global Constraints).
  - `MotionCaptions` uses the same safe zone as `Captions`, body font, white text with shadow, and the active word in `theme.colors[0]` (white if none).
  - `SourcesCard`: heading `Sumber` in the heading font, rows `judul — situs`, logo when set, and background and colors from `theme`.
  - `Main`, `Slide` and `SlideSquare` are unchanged.
- [ ] **Step 1: Write the failing Go test** `TestTemplateHasMotion` in `render_test.go`:
  - the embedded template holds `src/Motion.tsx`, `src/motion.ts`, `src/fonts.ts`, `src/data/motion.json` and `src/scenes/index.ts`;
  - `package.json` does NOT contain `@remotion/google-fonts`, and `src/fonts.ts` does not import it (changed 2026-11-24).
- [ ] **Step 2: Run** `go test ./internal/render/ -run TemplateHasMotion`. Expect FAIL.
- [ ] **Step 3: (dropped 2026-11-24: no dependency is added; package.json and the lock stay unchanged.)** Was: Add the dependency. This needs network access to the npm registry; the controller confirms with the owner before this step.
  - Add the line to `package.json`.
  - Regenerate the lock with `npm install --package-lock-only --ignore-scripts` inside a scratch copy of the template (never inside the repo's `node_modules`).
  - Copy back only `package-lock.json`.
- [ ] **Step 4: Implement** the files above.
- [ ] **Step 5: Type-check** in a scratch copy:
  - run `npm ci --ignore-scripts && npx tsc --noEmit` in a copy of the template;
  - expect no errors;
  - delete the copy afterwards.
- [ ] **Step 6: Run** `go vet ./... && go test -race ./internal/render/`. Expect PASS.
- [ ] **Step 7: Commit** `feat(render): Motion composition with captions and sources card`.

### Task 7: Web: Buat video, production form, persona voice, prerequisites title

**Files:**
- Create: `web/src/nav.ts`, `web/src/nav.test.ts`, `web/src/components/planner/ProduceDialog.tsx`, `web/src/rolePrefill.ts`, `web/src/rolePrefill.test.ts`
- Modify:
  - `web/src/api.ts`;
  - `web/src/App.tsx`;
  - `web/src/pages/Productions.tsx`;
  - `web/src/components/planner/ItemSheet.tsx`;
  - `web/src/components/persona/PersonaEditor.tsx`;
  - `web/src/components/ClonerPrereqs.tsx`;
  - the production board header component that shows the production title.

**Interfaces:**
- Consumes: the routes from Tasks 4–5; production JSON `persona`, `copywriting` and `visualStyle`.
- Produces:
  - `api.ts`:
    - `produceItem(id: string, roles: Record<string, string>): Promise<{production: ProductionInfo; tasks: TaskInfo[]; item: PlanItem}>`;
    - `listTTSVoices(): Promise<{id: string; name: string; labels: Record<string, string>}[]>`;
    - `ProductionInfo` gains `persona`, `copywriting` and `visualStyle` (`{id: string; name: string} | null`);
    - `createProduction` body gains `goal?`, `personaId?`, `copywritingId?` and `visualStyleId?`;
    - `PersonaIdentity` gains `voice: string`.
  - `rolePrefill(team: Team, roles: Role[], profiles: Profile[]): Record<string, string>`: for each team role, the team profile, else the role's `defaultProfileId`, kept only when that profile exists, else `""`.
  - `nav.ts`:
    - `openProduction(id: string): void` stores the id and dispatches `window` event `openace:open-production`;
    - `takePendingProduction(): string | null` returns and clears it.
    - `App` listens and switches to page `productions`, and `Productions` selects the pending production on mount and on the event.
  - `ProduceDialog` (props `{item: PlanItem; open: boolean; onOpenChange(v: boolean): void; onDone(): void}`):
    - title `Buat video`;
    - one profile Select per role of team `judul-ke-video`, prefilled with `rolePrefill`;
    - a submit button `Buat video` that calls `produceItem`;
    - on success, toast `Produksi dimulai: <judul>`;
    - on error, toast with the server message.
  - `ItemSheet`:
    - button `Buat video` (enabled only when status is `direncanakan`) opens `ProduceDialog`;
    - when `productionId` is set, a link `Lihat produksi` calls `openProduction`.
  - `Productions` form, when team `judul-ke-video` is picked:
    - shows `Goal (opsional)` (Textarea);
    - shows `Persona`, `Copywriting` and `Gaya visual` Selects (required; empty libraries show the same hints as `NewPlanDialog`);
    - hides `Brief`;
    - the submit is disabled until the three are picked;
    - the `Tautan referensi` textarea and `SourceVideoInput` are removed for every team.
  - Board header: when `persona` is non-null, it shows a muted line `<persona> · <copywriting> · <gaya>`.
  - `PersonaEditor`:
    - Select `Suara` with first option `(suara default)` (value `""`), then `listTTSVoices()` as `name`;
    - on a 400 from voices, the Select is disabled and the muted text reads `Isi kunci ElevenLabs di halaman Agent`;
    - a saved voice missing from the list still shows as its ID.
  - `ClonerPrereqs` card title becomes `Prasyarat unduh video`.
- [ ] **Step 1: Write the failing tests:**
  - `rolePrefill.test.ts`:
    - the team profile wins;
    - the role default is used when the team has none;
    - an unknown profile gives `""`.
  - `nav.test.ts`:
    - `openProduction("p1")` fires the event once;
    - `takePendingProduction()` returns `"p1"`, then `null`.
- [ ] **Step 2: Run** `cd web && npx vitest run src/rolePrefill.test.ts src/nav.test.ts`. Expect FAIL.
- [ ] **Step 3: Implement** the Interfaces above. Update any web test that names a retired team.
- [ ] **Step 4: Run** `cd web && npx vitest run && npx tsc -b && npm run build`, then `git checkout web/dist/.gitkeep`. Expect all to pass.
- [ ] **Step 5: Commit** `feat(web): make a video from the calendar, title-video production form`.

### Task 8: README and end-to-end check

**Files:**
- Modify: `README.md`

- [ ] **Step 1: Update the README:**
  - the Team table: remove the five retired teams and add Judul ke Video with its flow;
  - the production form: the title-video fields, and the removed reference links/videos;
  - Content Planner: Buat video, item status sync, and Lihat produksi;
  - Persona: the Suara field;
  - Halaman Agent: "Prasyarat unduh video";
  - Render: the Motion composition, direct Google Fonts loading, and the font fallback;
  - the roles list: Penulis Narasi, Storyboarder, Animator; Cloner removed;
  - the tool permissions table: `render` is also open to `motion-animation` roles through `remotion-composition`.
- [ ] **Step 2: Controller E2E (no provider keys).**
  - Build, then start a temporary server on 127.0.0.1:7879 with `OPENACE_HOME=.superpowers/v`.
  - Check in the browser:
    - the Team page lists Carousel, Judul ke Video and the hidden-type teams only;
    - the Produksi form shows the title-video fields and no reference links;
    - Buat video on an item gives the 400 key message;
    - the Persona Suara Select shows the key hint;
    - the Agent page shows "Prasyarat unduh video".
  - Stop the server and delete `.superpowers/v`.
- [ ] **Step 3: Motion render smoke.**
  - Run Siapkan Remotion in the temporary home (this downloads npm packages; confirm with the owner first).
  - Make a scratch production folder with a two-scene `motion.json` at fps 24, a 3-source list, and a short silent audio.
  - Render `Motion` via `openace render video --composition Motion` (or the render manager directly).
  - Expect an MP4 at 24 fps whose duration is the last scene end plus 3.5 s; check frames with `render frames`.
- [ ] **Step 4: Commit** `docs: judul ke video in README`.
