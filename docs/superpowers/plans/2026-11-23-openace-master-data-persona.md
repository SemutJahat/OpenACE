# Master Data (Copywriting, Visual) and Brand Persona Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a Master Data group (Copywriting and Visual libraries filled by agent analysis jobs, with style-level dedup) and a Persona library to OpenACE.

**Architecture:**
- A pure Go package `internal/masterdata` holds source keys, style signatures and the visual taxonomy.
- The store gains a migration with the new tables plus `productions.kind`.
- Analysis jobs are productions of kind `copywriting` or `visual`, run by two new built-in teams through the existing engine.
- Agents reach the libraries through new `openace` socket actions. The owner reaches them through new REST routes and three new React pages.

**Tech Stack:** Go 1.27 (SQLite store, net/http mux, Unix-socket agent actions, ffmpeg via `internal/tools/fetch`), React 19 + Vite + Tailwind v4 + shadcn/ui + Radix Icons + sonner, Vitest.

**Spec:** `docs/superpowers/specs/2026-11-23-openace-master-data-persona-design.md`

## Global Constraints

- No new Go or npm dependencies. Markdown is shown and edited as plain text.
- UI copy and server error messages in Indonesian. Radix Icons only. Use the existing shadcn components in `web/src/components/ui/`.
- Agents never see provider keys. Agent actions only read and write inside the task's production folder (`inputFile`/`outputFile`/`store.SafeJoin`).
- Tool access follows skills (`agentToolTask(..., anyOf...)`): `fetch` and `transcribe` accept `content-blueprint`, `copywriting-format` or `visual-style-analysis`; `frames` and `visual *` need `visual-style-analysis`; `copywriting *` needs `copywriting-format`. A caller without the skill gets 403.
- Production kinds are exactly `content`, `copywriting`, `visual`; the default is `content`.
- Visual families are exactly (six): `2D & Anime`, `3D & CGI`, `Tactile & Stop-Motion`, `Painterly & Graphic`, `Motion Graphics`, `Live Action & Lainnya`.
- Copywriting sameness: same `hookType`, same `structure` order, same `ctaPattern` (normalized: trimmed, lowercased, inner spaces collapsed). Visual sameness: same family and same art style (same normalization).
- Source keys: `youtube:<id>`, `tiktok:<numeric id>`, `instagram:<shortcode>`, `upload:<sha256 hex>`.
- Limits: at most 10 videos per job. Visual needs at least 2 videos before dedup and at least 2 new videos after dedup. `frames` gives at most 24 frames per video. A Visual style keeps at most 12 frames. A persona logo is PNG, JPEG, SVG or WebP, at most 5 MiB.
- Persona colors are `#RRGGBB`.
- Analysis jobs never appear in the Produksi list, Galeri or the Produksi badge (`GET /api/productions` defaults to `kind=content`).
- Every new migration is appended to `migrations` in `internal/store/store.go`. Never edit an existing one.
- Run `go vet ./...` and `go test -race ./...` (Go tasks), and `npm run build` plus `npx vitest run` in `web/` (web tasks), before each commit. Restore `web/dist/.gitkeep` after a web build (`git checkout web/dist/.gitkeep`).
- Commit messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. Commit only on `feat/master-data`. Never push.

## Review Focus

1. **One video sent twice in one Generate request through different link forms** (`youtu.be/X` and `youtube.com/watch?v=X`). It counts once, and the second copy is reported as `ganda`. Test in Task 9.
2. **An upload made before this change, whose `upload.json` has no `sha256`.** Generate hashes the file itself and does not fail. Test in Task 9.
3. **An SVG persona logo containing `<script>`.** It is served as `image/svg+xml` with `Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'` and `X-Content-Type-Options: nosniff`, so it never runs. Test in Task 10.
4. **A failed analysis job.** Its videos stop counting as `sedang dianalisis` once its task is `failed`, so the owner can submit them again. Test in Task 2 and Task 9.
5. **Deleting an entry that other videos were reported "sama dengan".** It frees those videos' `same` rows as well as its own source keys. Test in Task 2.

---

## File Structure

**Go, new:**
- `internal/masterdata/sourcekey.go`: `SourceKeyFromURL`, `SourceKeyFromMeta`.
- `internal/masterdata/signature.go`: `CopySignature`, `VisualSignature`, `Normalize`, `CopyKey`, `VisualKey`, `Families`, `ArtStyles`, `CanonicalFamily`.
- `internal/masterdata/persona.go`: `PersonaIdentity` and its validation.
- `internal/store/masterdata.go`: copywritings, visual styles, seen and job-source rows.
- `internal/store/personas.go`: persona rows.
- `internal/skills/builtin/copywriting-format/SKILL.md` and `internal/skills/builtin/visual-style-analysis/SKILL.md`.
- `internal/tools/fetch/frames.go`: ffmpeg frame helpers.
- `internal/server/tools_frames.go`: agent action `frames`.
- `internal/server/tools_masterdata.go`: agent actions `copywriting-*` and `visual-*`.
- `internal/server/masterdata_api.go`: owner CRUD for copywritings, visual styles, frames and the taxonomy.
- `internal/server/masterdata_jobs.go`: `POST /api/masterdata/{kind}/jobs`.
- `internal/server/personas_api.go`: persona CRUD and logo.
- Tests next to each file (`*_test.go`), following the existing server test rigs.

**Go, modified:**
- `internal/store/store.go`: migration.
- `internal/store/productions.go`: `Kind`.
- `internal/pipeline/engine.go`: `NewProduction.Kind`, `analysis/` folder.
- `internal/catalog/roles.go`, `internal/catalog/teams.go`, `internal/catalog/prompt.go`.
- `internal/server/server.go`: Config `MasterDataRoot`, `PersonasRoot`.
- `internal/server/productions.go`: `?kind=` and `kind` in JSON.
- `internal/server/uploads_api.go`: sha256.
- `internal/server/tools_fetch.go`, `internal/server/tools_transcribe.go`: skill lists.
- `internal/agentcli/agentcli.go`.
- `cmd/openace/main.go`.
- `README.md`.

**Web, new:**
- `web/src/masterdata.ts` and `web/src/masterdata.test.ts`: pure helpers.
- `web/src/persona.ts` and `web/src/persona.test.ts`: persona template, example, validation.
- `web/src/components/masterdata/JobStrip.tsx`.
- `web/src/components/masterdata/GenerateDialog.tsx`.
- `web/src/pages/Copywriting.tsx`.
- `web/src/pages/Visual.tsx`.
- `web/src/pages/Personas.tsx`.
- `web/src/components/persona/PersonaEditor.tsx`.

**Web, modified:**
- `web/src/api.ts`.
- `web/src/App.tsx`.
- `web/src/pages/Productions.tsx`: hide `analisis` teams.
- `web/src/components/SourceVideoInput.tsx`: `max` prop.

---

### Task 1: `internal/masterdata` (source keys, signatures, taxonomy, persona identity)

**Files:**
- Create: `internal/masterdata/sourcekey.go`, `internal/masterdata/signature.go`, `internal/masterdata/persona.go`
- Test: `internal/masterdata/masterdata_test.go`

**Interfaces:**
- Produces:
  - `func SourceKeyFromURL(raw string) (key string, ok bool)`
  - `func SourceKeyFromMeta(data []byte) (key string, src Source, err error)`, with `type Source struct { URL, Platform, Creator, Title string }`.
    - yt-dlp meta (`platform`, `id`, `webpageUrl`, `url`, `creator`, `title`) gives `<platform>:<id>`, where `<platform>` is the lowercased `platform` field.
    - Upload meta (`origin: "upload"`, `sha256`, `fileName`) gives `upload:<sha256>`, with `Source{Platform: "upload", Title: fileName}`.
    - Anything else, or an upload without a 64-hex `sha256`, is an error with message `meta.json tidak dikenali`.
  - `func Normalize(s string) string`: trims, lowercases and collapses inner whitespace to one space.
  - `type CopySignature struct { HookType string \`json:"hookType"\`; Structure []string \`json:"structure"\`; CTAPattern string \`json:"ctaPattern"\`; Persuasion string \`json:"persuasion"\`; Length string \`json:"length"\` }`
    - `func (CopySignature) Validate() error`: hookType, ctaPattern and at least one non-empty structure item are required; length is `short`, `medium` or `long`.
  - `func CopyKey(s CopySignature) string` = `Normalize(hook) + "|" + strings.Join(normalized structure, ">") + "|" + Normalize(cta)`.
  - `type VisualSignature struct { Palette []string \`json:"palette"\`; Typography string \`json:"typography"\`; Pacing string \`json:"pacing"\`; Camera string \`json:"camera"\` }`
    - `Validate() error`: every palette item matches `^#[0-9A-Fa-f]{6}$`, palette has 1–12 items, pacing is `slow`, `medium` or `fast`.
  - `func VisualKey(family, artStyle string) string` = `Normalize(family) + "|" + Normalize(artStyle)`.
  - `var Families []string`: the six families in Global Constraints order.
  - `var ArtStyles map[string][]string`, keyed by family, with these exact values (`Live Action & Lainnya` has none):
    - `2D & Anime`: Cel-shaded 2D, 90s anime, Classical hand-drawn, Rotoscoping, Comic book, Kinetic typography.
    - `3D & CGI`: Pixar-style 3D, Low-poly 3D, Isometric 3D, Raytraced CGI, Miniature diorama.
    - `Tactile & Stop-Motion`: Claymation, Paper cutout, Paper stop-motion, Wooden figurine, Sand, Mixed media.
    - `Painterly & Graphic`: Watercolor, Gouache storybook, Ink wash, Woodcut, Risograph, Neon punk, Graphic noir, Pixel art.
    - `Motion Graphics`: Frame-by-Frame, Isometric 2.5D, Flat Vector, Line Art, 3D Render, Shape Morph, Sticker Explainer, Cyberpunk HUD, Collage, Aurora & Glassmorphism, Geometric Bauhaus, 80s Synthwave, Pixel Art, Liquid Motion, Variety Captions.
  - `func CanonicalFamily(f string) (string, bool)`: a case-insensitive match against `Families`.
  - `type PersonaColor struct { Name, Hex, Role string }` (json `name`, `hex`, `role`).
  - `type PersonaFonts struct { Heading, Body string }` (json `heading`, `body`).
  - `type PersonaIdentity struct`, with json keys exactly: `slogan`, `story`, `vision`, `mission`, `culture`, `audience`, `offerings`, `personality`, `tone`, `language`, `communication`, `behavior`, `colors` (`[]PersonaColor`), `fonts` (`PersonaFonts`), `sensory`, `designNotes`.
  - `func (*PersonaIdentity) Clean() error`:
    - trims every string;
    - uppercases hex values to `#RRGGBB`, accepting input with or without `#`;
    - rejects a bad hex with `warna <name>: hex harus #RRGGBB`;
    - rejects more than 12 colors;
    - rejects any text field over 4000 characters with `<key> terlalu panjang`.

- [ ] **Step 1: Write the failing tests** in `internal/masterdata/masterdata_test.go`:

```go
func TestSourceKeyFromURL(t *testing.T) {
	cases := map[string]string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=3": "youtube:dQw4w9WgXcQ",
		"https://youtu.be/dQw4w9WgXcQ?si=x":               "youtube:dQw4w9WgXcQ",
		"https://youtube.com/shorts/dQw4w9WgXcQ":          "youtube:dQw4w9WgXcQ",
		"https://m.youtube.com/watch?v=dQw4w9WgXcQ":       "youtube:dQw4w9WgXcQ",
		"https://www.tiktok.com/@a.b/video/7301234567890123456?lang=id": "tiktok:7301234567890123456",
		"https://www.instagram.com/reel/C1a2B3c4D5e/":     "instagram:C1a2B3c4D5e",
		"https://www.instagram.com/reels/C1a2B3c4D5e":     "instagram:C1a2B3c4D5e",
		"https://instagram.com/p/C1a2B3c4D5e/?igsh=1":     "instagram:C1a2B3c4D5e",
	}
	for in, want := range cases {
		if got, ok := SourceKeyFromURL(in); !ok || got != want {
			t.Errorf("%s: %q %v, want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"https://vm.tiktok.com/ZSabc/", "https://vt.tiktok.com/ZSabc/",
		"https://www.youtube.com/watch?v=short", "https://example.com/watch?v=dQw4w9WgXcQ", "not a url"} {
		if _, ok := SourceKeyFromURL(in); ok {
			t.Errorf("%s resolved", in)
		}
	}
}

func TestSourceKeyFromMeta(t *testing.T) // yt-dlp meta {"platform":"youtube","id":"dQw4w9WgXcQ","webpageUrl":"u","creator":"c","title":"t"} -> "youtube:dQw4w9WgXcQ", Source{u,"youtube",c,t};
// upload meta {"origin":"upload","fileName":"a.mp4","sha256":"<64 hex>"} -> "upload:<hex>", Source{Platform:"upload",Title:"a.mp4"};
// {"origin":"upload"} without sha256, {}, and invalid JSON -> error "meta.json tidak dikenali"
func TestCopyKeySameness(t *testing.T) // {"Pertanyaan  Retoris", [Hook, Masalah, Solusi], "Follow untuk part 2"} and {" pertanyaan retoris", [hook,masalah,solusi], "follow untuk part 2 "} give equal keys; reordered structure gives a different key
func TestCopySignatureValidate(t *testing.T) // missing hookType, empty structure, missing ctaPattern, length "xl" -> error; full valid -> nil
func TestVisualKeyAndFamily(t *testing.T) // VisualKey("Tactile & Stop-Motion","Claymation")==VisualKey(" tactile & stop-motion ","claymation"); CanonicalFamily("3d & cgi") == ("3D & CGI", true); CanonicalFamily("anime") ok==false; len(ArtStyles["Painterly & Graphic"])==8
func TestVisualSignatureValidate(t *testing.T) // palette ["#AABBCC"] pacing "fast" ok; "#abc" error; pacing "kilat" error; empty palette error
func TestPersonaIdentityClean(t *testing.T) // colors [{Name:"Utama",Hex:"f38020"}] -> Hex "#F38020"; Hex "#12345" -> error containing "warna Utama"; 13 colors -> error; story of 4001 runes -> error "story terlalu panjang"
```

- [ ] **Step 2: Run the tests to verify they fail.** Run `go test ./internal/masterdata/`. Expected: build failure (undefined functions).
- [ ] **Step 3: Implement the three files** with the signatures above. YouTube IDs match `^[A-Za-z0-9_-]{11}$`, TikTok IDs `^\d+$`, Instagram shortcodes `^[A-Za-z0-9_-]+$`. The host set is the one `fetch.AllowedURL` accepts; call it first.
- [ ] **Step 4: Run the tests to verify they pass.** Run `go test ./internal/masterdata/ && go vet ./internal/masterdata/`. Expected: PASS.
- [ ] **Step 5: Commit.**

```bash
git add internal/masterdata
git commit -m "feat(masterdata): source keys, style signatures and visual taxonomy"
```

---

### Task 2: Store migration, production kind, master-data and persona rows

**Files:**
- Modify: `internal/store/store.go` (append one migration), `internal/store/productions.go`
- Create: `internal/store/masterdata.go`, `internal/store/personas.go`
- Test: `internal/store/masterdata_test.go`, `internal/store/personas_test.go`, plus one case in `internal/store/upgrade_test.go`

**Interfaces:**
- Consumes: nothing (the store keys are computed by callers with Task 1).
- Produces:
  - `Production.Kind string` (json-free struct field). `CreateProduction` stores `"content"` when empty. `productionCols`/`scanProduction` include `kind`. `ListProductions` is unchanged and returns all kinds.
  - `type SourceInfo struct { Key, URL, Platform, Creator, Title string }`
  - `type Copywriting struct { ID, Name, Language string; Source SourceInfo; Signature json.RawMessage; SigKey, Format, Transcript, ProductionID string; CreatedAt, UpdatedAt time.Time }`
  - `type VisualStyle struct { ID, Name, Summary, Family, ArtStyle string; Signature json.RawMessage; SigKey, Style string; Frames []string; ProductionID string; Sources []SourceInfo; CreatedAt, UpdatedAt time.Time }`
  - `type DuplicateStyleError struct { ID, Name string }`. `Error()` gives `"sama dengan " + Name`. `Unwrap()` returns `ErrConflict`.
  - `type SourceSeenError struct { Key string; Seen Seen }`. `Error()` gives `"video sudah dianalisis: " + Key`. `Unwrap()` returns `ErrConflict`. If the store has no `ErrConflict`, add `var ErrConflict = errors.New("konflik")`.
  - `type Seen struct { Kind, SourceKey, Result, EntryID, EntryName string }`, where Result is `"saved"` or `"same"`.
  - `CreateCopywriting(ctx, c Copywriting) (Copywriting, error)` works in one transaction:
    - a matching `sig_key` gives `*DuplicateStyleError`;
    - a `Source.Key` already in `masterdata_seen` (kind `copywriting`) gives `*SourceSeenError`;
    - otherwise it inserts the entry plus a seen row (`copywriting`, key, `saved`, id).
  - `ListCopywritings(ctx, q string) ([]Copywriting, error)`: newest first; q matches `LIKE %q%` on name, format, source_creator, source_title.
  - `GetCopywriting(ctx, id) (Copywriting, error)` returns `ErrNotFound`.
  - `UpdateCopywriting(ctx, id, name, format string) (Copywriting, error)` sets `updated_at`.
  - `DeleteCopywriting(ctx, id) error` deletes the row and every seen row with `kind='copywriting' AND entry_id=id`.
  - `CreateVisualStyle(ctx, v VisualStyle) (VisualStyle, error)` works the same way for `sig_key` and every `Sources[i].Key` (kind `visual`). It inserts the style, its `visual_style_sources` rows and a `saved` seen row per source.
  - `ListVisualStyles(ctx, q, family string) ([]VisualStyle, error)`, where an empty family means all and q matches name, summary, art_style, style.
  - `GetVisualStyle`, `UpdateVisualStyle(ctx, id, name, summary, style string)`.
  - `DeleteVisualStyle(ctx, id) error` deletes the style, its sources and seen rows with `kind='visual' AND entry_id=id`.
  - `RecordSeen(ctx, kind string, keys []string, result, entryID string) error` uses `INSERT OR IGNORE`.
  - `LookupSeen(ctx, kind, key string) (Seen, bool, error)` fills `EntryName` from the matching library table.
  - `AddJobSources(ctx, productionID, kind string, keys []string) error`
  - `RunningJobKeys(ctx, kind string) (map[string]bool, error)` returns keys whose production still has a task whose status is not `done` or `failed`.
  - `type Persona struct { ID, Name, Description string; Identity json.RawMessage; Logo string; CreatedAt, UpdatedAt time.Time }`
  - `CreatePersona(ctx, p) (Persona, error)`, `ListPersonas(ctx) ([]Persona, error)` (by name), `GetPersona`, `UpdatePersona(ctx, p Persona) (Persona, error)` (name, description, identity), `SetPersonaLogo(ctx, id, logo string) error`, `DeletePersona(ctx, id) error`.

- [ ] **Step 1: Write the failing tests.**

```go
// masterdata_test.go (use the existing newTestStore helper of the package)
func TestCopywritingCreateDedup(t *testing.T) // create A (key youtube:a, sigKey k1); create B with sigKey k1 -> errors.As *DuplicateStyleError{ID:A.ID, Name:A.Name}, errors.Is ErrConflict; create C with key youtube:a, sigKey k2 -> *SourceSeenError; LookupSeen("copywriting","youtube:a") -> Result "saved", EntryName A.Name
func TestCopywritingUpdateDeleteFreesKeys(t *testing.T) // RecordSeen("copywriting",["tiktok:9"],"same",A.ID); DeleteCopywriting(A) -> LookupSeen youtube:a and tiktok:9 both not found; a new entry with key youtube:a and sigKey k1 now succeeds
func TestListCopywritingsSearch(t *testing.T) // q matches name and creator, newest first
func TestVisualStyleCreateDedupAndDelete(t *testing.T) // sources [youtube:x, upload:h]; second style reusing upload:h -> *SourceSeenError; same sigKey -> *DuplicateStyleError; ListVisualStyles("", "3D & CGI") filters by family; delete frees both keys
func TestRunningJobKeys(t *testing.T) // production P with task status "running": AddJobSources(P,"visual",[k]) -> RunningJobKeys("visual")[k]; set task "failed" -> not present; kind "copywriting" never sees it
func TestProductionKindDefault(t *testing.T) // CreateProduction without Kind -> GetProduction Kind "content"; with Kind "visual" -> "visual"
// personas_test.go
func TestPersonaCRUD(t *testing.T) // create, list sorted by name, update identity, SetPersonaLogo, delete -> ErrNotFound
// upgrade_test.go: add a case that opens a database at the previous user_version with one production row and asserts kind == "content" after Open.
```

- [ ] **Step 2: Run the tests to verify they fail.** Run `go test ./internal/store/`. Expected: build failure.
- [ ] **Step 3: Append the migration.** Add one string to `migrations`:

```sql
ALTER TABLE productions ADD COLUMN kind TEXT NOT NULL DEFAULT 'content';
CREATE TABLE copywritings (id TEXT PRIMARY KEY, name TEXT NOT NULL, language TEXT NOT NULL DEFAULT '',
	source_key TEXT NOT NULL UNIQUE, source_url TEXT NOT NULL DEFAULT '', source_platform TEXT NOT NULL DEFAULT '',
	source_creator TEXT NOT NULL DEFAULT '', source_title TEXT NOT NULL DEFAULT '',
	signature TEXT NOT NULL DEFAULT '{}', sig_key TEXT NOT NULL, format TEXT NOT NULL DEFAULT '',
	transcript TEXT NOT NULL DEFAULT '', production_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE UNIQUE INDEX copywritings_sig ON copywritings(sig_key);
CREATE TABLE visual_styles (id TEXT PRIMARY KEY, name TEXT NOT NULL, summary TEXT NOT NULL DEFAULT '',
	family TEXT NOT NULL, art_style TEXT NOT NULL, signature TEXT NOT NULL DEFAULT '{}', sig_key TEXT NOT NULL,
	style TEXT NOT NULL DEFAULT '', frames TEXT NOT NULL DEFAULT '[]', production_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE UNIQUE INDEX visual_styles_sig ON visual_styles(sig_key);
CREATE TABLE visual_style_sources (style_id TEXT NOT NULL, source_key TEXT NOT NULL UNIQUE,
	source_url TEXT NOT NULL DEFAULT '', source_platform TEXT NOT NULL DEFAULT '',
	source_creator TEXT NOT NULL DEFAULT '', source_title TEXT NOT NULL DEFAULT '');
CREATE TABLE masterdata_seen (kind TEXT NOT NULL, source_key TEXT NOT NULL, result TEXT NOT NULL,
	entry_id TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, PRIMARY KEY (kind, source_key));
CREATE TABLE masterdata_job_sources (production_id TEXT NOT NULL, kind TEXT NOT NULL, source_key TEXT NOT NULL,
	PRIMARY KEY (production_id, source_key));
CREATE TABLE personas (id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
	identity TEXT NOT NULL DEFAULT '{}', logo TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
```

- [ ] **Step 4: Implement `productions.go` (Kind), `masterdata.go` and `personas.go`** with the signatures above. Use `newID()`, `formatTime` and `ErrNotFound` as the other store files do. Duplicate checks run before the insert inside the transaction, so the unique indexes are a backstop. Map a unique-constraint error to the same typed errors.
- [ ] **Step 5: Run the tests to verify they pass.** Run `go test -race ./internal/store/ && go vet ./internal/store/`. Expected: PASS.
- [ ] **Step 6: Commit.**

```bash
git add internal/store
git commit -m "feat(store): master data, persona tables and production kind"
```

---

### Task 3: Engine kind, `?kind=` listing, analyst roles, teams and skills

**Files:**
- Modify: `internal/pipeline/engine.go`, `internal/catalog/roles.go`, `internal/catalog/teams.go`, `internal/catalog/prompt.go`, `internal/server/productions.go`, `internal/server/tools_fetch.go`, `internal/server/tools_transcribe.go`, `web/src/api.ts` (only `ProductionInfo.kind` and `listProductions(kind?)`), `web/src/pages/Productions.tsx`
- Create: `internal/skills/builtin/copywriting-format/SKILL.md`, `internal/skills/builtin/visual-style-analysis/SKILL.md`
- Test: `internal/pipeline/engine_test.go`, `internal/catalog/catalog_test.go`, `internal/server/productions_test.go`, `internal/server/tools_fetch_test.go`

**Interfaces:**
- Consumes: `store.Production.Kind` (Task 2).
- Produces:
  - `pipeline.NewProduction.Kind string`. It is passed to `CreateProduction`. When Kind is `copywriting` or `visual`, `writeProductionFolder` also creates `analysis/`.
  - `catalog.ProductionInstructions` adds `- Hasil analisis ditulis di analysis/.` for those kinds.
  - Built-in roles:
    - `copy-analyst`: Name `Analis Copywriting`, Outputs `["analysis/report.md"]`, Skills `["copywriting-format"]`.
    - `visual-analyst`: Name `Analis Visual`, Outputs `["analysis/report.md"]`, Skills `["visual-style-analysis"]`.
    - Write a one-line Indonesian Goal for each. Instructions: `Ikuti skill <name> langkah demi langkah dan tulis analysis/report.md.`
  - Built-in teams, both with `ContentType: "analisis"` and `Builtin: true`:
    - `analisis-copywriting`: Name `Analisis Copywriting`, one stage `{ID: "analyze", Role: "copy-analyst"}`.
    - `analisis-visual`: Name `Analisis Visual`, one stage `{ID: "analyze", Role: "visual-analyst"}`.
  - The constants `MasterTeam = map[string]string{"copywriting": "analisis-copywriting", "visual": "analisis-visual"}` and `MasterRole = map[string]string{"copywriting": "copy-analyst", "visual": "visual-analyst"}` go in `internal/catalog/teams.go`.
  - `productionJSON.Kind string \`json:"kind"\``.
  - `GET /api/productions?kind=`:
    - empty means `content`;
    - `content`, `copywriting` and `visual` filter the list;
    - anything else is 400 `jenis produksi tidak dikenal`.
  - Web: `ProductionInfo.kind?: string`, `listProductions(kind = "content")` adds `?kind=`. The Produksi form's team picker drops teams whose `contentType === "analisis"`.
  - `fetch` and `transcribe` accept `"content-blueprint", "copywriting-format", "visual-style-analysis"`.

- [ ] **Step 1: Write the failing tests.**

```go
func TestNewProductionAnalysisKind(t *testing.T) // NewProduction{Kind:"visual", TeamID:"riset-naskah", ...}: stored Kind "visual", <dir>/analysis is a dir; Kind "" stores "content" and has no analysis/
func TestBuiltinAnalysisTeams(t *testing.T) // FindRole("copy-analyst").Skills == ["copywriting-format"]; the two teams exist with ContentType "analisis", one stage "analyze"; Library.Seed re-creates a deleted analisis-visual
func TestListProductionsKind(t *testing.T) // one content + one visual production: GET /api/productions -> only content (kind "content" in JSON); ?kind=visual -> only visual; ?kind=x -> 400
func TestFetchAllowsAnalystSkills(t *testing.T) // a running task whose role has only "visual-style-analysis" passes the fetch skill gate (fails later for another reason, not 403); a role with none of the three -> 403
```

- [ ] **Step 2: Run the tests to verify they fail.** Run `go test ./internal/pipeline/ ./internal/catalog/ ./internal/server/`. Expected: FAIL.
- [ ] **Step 3: Implement the Go changes above. Write the two SKILL.md files** with the same frontmatter shape as `internal/skills/builtin/content-blueprint/SKILL.md`.
  - **`copywriting-format`.** It walks through these steps, one video at a time, then writes the report:
    1. **Get the transcript.** Read brief.md and the sources. For each link, `openace fetch <url> --meta --transcript`. For each upload, `openace transcribe <video>`.
    2. **Skip known videos.** `openace copywriting check <source folder>` skips anything that is not `baru`.
    3. **Write the format.** Use the sections, in order: Ringkasan; Hook (3 detik pertama); Struktur per bagian dengan timing; Pola kalimat dan gaya bahasa; Emosi/pemicu; CTA; Panjang dan tempo; Template isian; Contoh singkat.
    4. **Write the signature and transcript.** Write `analysis/<folder>/signature.json` (the CopySignature JSON shape with its five keys) and `analysis/<folder>/transcript.md` (`[m:ss] teks` lines).
    5. **Compare with the collection.** Run `openace copywriting list --signatures` and apply the sameness rule (hook type, beat order, CTA pattern).
    6. **Skip or save.**
       - On a match: `openace copywriting skip --source <folder> --same-as <id>`.
       - Otherwise: `openace copywriting save --source <folder> --name "<nama pola>" --language <kode> --signature ... --format ... --transcript ...`. Name the entry after the pattern, never the topic.
    7. **Write the report.** `analysis/report.md` lists every video as `tersimpan: <nama>`, `dilewati: sudah dianalisis`, `dilewati: sama dengan <nama>` or `gagal: <alasan>`. Then `artifact put` and `report`.
  - **`visual-style-analysis`.** Same skeleton, with these differences:
    1. **Fetch the videos.** Fetch every video with `--video`.
    2. **Check every video.**
    3. **Extract frames.** `openace frames <video> [--count N]`.
    4. **Study the look.** Study frames and captions across all videos.
    5. **Write the style.** Use the sections, in order: Ringkasan; Palet warna (hex); Tipografi dan teks layar; Komposisi dan framing; Gerak kamera dan transisi; Tempo editing; Grading dan tekstur; Elemen berulang; Do dan don't; Prompt gambar dasar.
    6. **Classify it.** Pick the family and art style from the built-in list, which the skill repeats verbatim from Task 1. Free text is allowed under `Live Action & Lainnya`. Write `signature.json` (palette, typography, pacing, camera).
    7. **Compare with the collection.** `openace visual list --signatures`, same family and art style means same.
    8. **Skip or save.** On a match, `visual skip --source a,b --same-as <id>`. Otherwise pick at most 12 frames and run `visual save ...`. Name the style after its look (e.g. "Claymation hangat pastel"). If the brief gives a style name, use it.
    9. **Write the report.** As above.
- [ ] **Step 4: Run the tests to verify they pass.** Run `go test -race ./internal/... && go vet ./...`, then in `web/` run `npx tsc -b --noEmit` (or the project's type-check script) and `npx vitest run`. Expected: PASS. Any existing test that counts built-in roles or teams is updated to the new count.
- [ ] **Step 5: Commit.**

```bash
git add internal web/src/api.ts web/src/pages/Productions.tsx
git commit -m "feat: analysis production kind, analyst roles, teams and skills"
```

---

### Task 4: Upload hash and agent actions `copywriting-*` / `visual-*`

**Files:**
- Modify: `internal/server/uploads_api.go`, `internal/server/server.go` (Config `MasterDataRoot string`, `<home>/masterdata`; `""` makes `visual-save` and the frame routes answer 503), `cmd/openace/main.go` (pass `MasterDataRoot: filepath.Join(home.Dir(), "masterdata")`)
- Create: `internal/server/tools_masterdata.go`
- Test: `internal/server/tools_masterdata_test.go`, `internal/server/uploads_api_test.go`

**Interfaces:**
- Consumes: Task 1 (`SourceKeyFromMeta`, signatures, `CanonicalFamily`) and Task 2 (store methods and typed errors).
- Produces:
  - **Uploads.** `uploadMeta.SHA256` and `sourceVideoMeta.SHA256`, both `json:"sha256"`, computed while `saveUpload` copies the file (`io.MultiWriter` with `sha256.New()`). `pendingVideo.meta.SHA256` is available to Task 9.
  - **Common rules for every action:**
    - each needs its skill (`copywriting-format` or `visual-style-analysis`);
    - a source argument is a folder relative to the production, holding a `meta.json` that `SourceKeyFromMeta` accepts, otherwise 400;
    - file arguments go through `inputFile`, with caps: signature 16 KiB, format/style 256 KiB, transcript 1 MiB, each frame 5 MiB;
    - a typed store error maps to 409 with its message;
    - a successful save, or a skip, publishes the event `copywriting` or `visualStyle` with `{"id": <id>}`.
  - **The actions:**
    - `copywriting-check` and `visual-check`:
      - body `{source}`;
      - answer `{"key", "status": "baru"|"sudah", "result", "entryId", "entryName"}`.
    - `copywriting-list` and `visual-list`:
      - body `{}`;
      - answer `[{"id", "name", "signature", "family", "artStyle"}]` (family and artStyle are visual only).
    - `copywriting-save`:
      - body `{source, name, language, signature, format, transcript}`;
      - name is 1–120 characters, language matches `langRe`, the signature passes `CopySignature.Validate`;
      - it stores `SigKey = CopyKey(sig)`, Source from the meta and `ProductionID = p.ID`;
      - answer `{"id", "name"}`.
    - `visual-save`:
      - body `{name, summary, family, artStyle, signature, style, sources[], frames[]}`;
      - family goes through `CanonicalFamily` (else 400 `family tidak dikenal`); artStyle is 1–80 characters; sources has 1–10 items; frames has 1–12 `.jpg`/`.jpeg` files;
      - it copies the frames to `<MasterDataRoot>/visual/.tmp-<random>/NN.jpg` (NN = 01…), creates the row with `Frames` = those names, then renames the folder to `<MasterDataRoot>/visual/<id>`;
      - a failed insert removes the temp folder; a failed rename deletes the row and the temp folder;
      - answer `{"id", "name"}`.
    - `copywriting-skip` and `visual-skip`:
      - body `{sources[], sameAs}`;
      - sameAs must be an existing entry of that kind (else 400 `entri <id> tidak ada`);
      - it calls `RecordSeen(kind, keys, "same", sameAs)`;
      - answer `{"name": <entry name>}`.

- [ ] **Step 1: Write the failing tests** using the existing agent-tool rig (see `tools_transcribe_test.go` for a running task with a role and skills):

```go
func TestUploadRecordsSHA256(t *testing.T) // upload a small valid mp4; upload.json has sha256 == hex(sha256(file)); after a production places it, source/lokal-*/meta.json has the same sha256
func TestCopywritingCheckSaveList(t *testing.T) // folder source/youtube-a with yt-dlp meta.json: check -> "baru"; save -> 200 id; check -> "sudah", result "saved", entryName; list -> one item with signature
func TestCopywritingSaveDuplicateStyle(t *testing.T) // second source with an equal signature (different case/spaces) -> 409 body error "sama dengan <name>"
func TestCopywritingSaveRejects(t *testing.T) // folder without meta.json -> 400; signature missing hookType -> 400; signature path "../x" -> 400; bad language -> 400
func TestMasterActionsNeedSkill(t *testing.T) // role with only content-blueprint: copywriting-check -> 403, visual-save -> 403
func TestVisualSaveCopiesFrames(t *testing.T) // 2 sources, 3 jpg frames: <root>/visual/<id>/01.jpg..03.jpg exist, no .tmp-* left; same family+artStyle again -> 409 and no new folder; 13 frames -> 400; family "anime" -> 400
func TestSkipRecordsSame(t *testing.T) // visual-skip sources [b] sameAs <id> -> visual-check b -> "sudah", result "same", entryName; sameAs "nope" -> 400
```

- [ ] **Step 2: Run the tests to verify they fail.** Run `go test ./internal/server/ -run 'Upload|Copywriting|Visual|MasterActions|Skip'`. Expected: FAIL.
- [ ] **Step 3: Implement** `tools_masterdata.go`, registering each action in `init()` through `agentTools[...]`, and the upload hash.
- [ ] **Step 4: Run the tests to verify they pass.** Run `go test -race ./internal/server/ && go vet ./...`. Expected: PASS.
- [ ] **Step 5: Commit.**

```bash
git add internal/server cmd/openace/main.go
git commit -m "feat(server): agent actions for copywriting and visual libraries"
```

---

### Task 5: `frames` tool

**Files:**
- Create: `internal/tools/fetch/frames.go`, `internal/server/tools_frames.go`
- Test: `internal/tools/fetch/frames_test.go`, `internal/server/tools_frames_test.go`

**Interfaces:**
- Consumes: `fetch.Probe`, `runFF`, `s.cfg.Fetch.FFmpegDir()`, `acquireFetchSlot`, `cancelWhenStale`.
- Produces:
  - `func fetch.FramesAt(ctx, ffmpegDir, in, outDir string, at []float64, start int) ([]string, error)` writes `NN.jpg` (scaled to at most 720 px wide, `-q:v 3`), numbered from `start`.
  - `func fetch.SceneFrames(ctx, ffmpegDir, in, outDir string, max, start int) ([]string, error)` uses `select='gt(scene,0.4)'` with `-vsync vfr -frames:v max`.
  - Agent action `frames`:
    - body `{in, count}`; count defaults to 8 and must be 1–24, else 400 `count harus 1 sampai 24`;
    - needs `visual-style-analysis`;
    - the input is a production file with extension mp4/mov/webm;
    - with no ffmpeg it answers 400 `ffmpeg belum terpasang; pasang di halaman Agent`;
    - output goes to `analysis/frames/<name of the input's parent folder>/`, replacing earlier frames there;
    - it takes `count` evenly spaced frames, at `(i+0.5)*duration/count`, then up to `min(count, 24-count)` scene-change frames;
    - answer `{"dir", "files"}`, with files relative to the production and never more than 24.

- [ ] **Step 1: Write the failing tests.** The fetch test generates a 4-second `testsrc` video with the located ffmpeg and calls `t.Skip` when there is none, like `ffmpeg_test.go`.

```go
func TestFramesAt(t *testing.T)       // at [0.5,1.5,2.5] -> 3 files 01.jpg..03.jpg, each a JPEG (FF D8 prefix)
func TestSceneFramesCap(t *testing.T) // max 2 -> at most 2 files
func TestAgentFramesLimits(t *testing.T) // count 25 -> 400; count 0 -> 400; role without visual-style-analysis -> 403; ".txt" input -> 400
func TestAgentFramesWrites(t *testing.T) // (skips without ffmpeg) count 3 on source/x/video.mp4 -> dir "analysis/frames/x", 3 <= len(files) <= 6
```

- [ ] **Step 2: Run the tests to verify they fail.** Run `go test ./internal/tools/fetch/ ./internal/server/ -run Frames`. Expected: FAIL.
- [ ] **Step 3: Implement both files.**
- [ ] **Step 4: Run the tests to verify they pass.** Run `go test -race ./internal/tools/fetch/ ./internal/server/`. Expected: PASS.
- [ ] **Step 5: Commit.**

```bash
git add internal/tools/fetch internal/server/tools_frames.go internal/server/tools_frames_test.go
git commit -m "feat(tools): openace frames for visual analysis"
```

---

### Task 6: Agent CLI commands

**Files:**
- Modify: `internal/agentcli/agentcli.go`, `cmd/openace/main.go` (add `"frames"`, `"copywriting"`, `"visual"` to the agent command case)
- Test: `internal/agentcli/agentcli_test.go`

**Interfaces:**
- Consumes: the action names and bodies from Tasks 4 and 5.
- Produces:
  - **Paths.** Every path flag goes through one helper, `relPath(cmd, p string, stderr) bool`. It holds the relative/no-`..` checks now in `parseTranscribe`; `parseTranscribe` is refactored to use it.
  - **Commands**, each with its action and printed output:
    - `openace frames <video> [--count N]`:
      - action `frames`;
      - prints the dir, then one file per line.
    - `openace copywriting check <folder>` (and `visual check`):
      - action `copywriting-check` / `visual-check`;
      - prints `baru`, `sudah dianalisis: tersimpan sebagai <name>` or `sudah dianalisis: sama dengan <name>`.
    - `openace copywriting list [--signatures]` (and `visual`):
      - action `*-list`;
      - prints `<id>\t<name>` per line, or the indented JSON when `--signatures` is set.
    - `openace copywriting save --source --name --language --signature --format --transcript`:
      - all flags required;
      - prints `<id>\t<name>`.
    - `openace visual save --name --summary --family --art-style --signature --style --sources a,b --frames f1,f2`:
      - all flags required; lists are split on commas, with spaces trimmed;
      - prints `<id>\t<name>`.
    - `openace copywriting skip --source a,b --same-as <id>` (and `visual skip`):
      - prints `dilewati: sama dengan <name>`.
  - **Timeouts.** `waitFor`: `frames` gets `renderWait`; `visual-save` gets `toolWait`.

- [ ] **Step 1: Write the failing tests** in the style of the existing parse tests:

```go
func TestParseFrames(t *testing.T)      // ["source/x/video.mp4","--count","6"] -> action "frames", body {in, count:6}; "/abs" -> misuse; "--count" "0" -> misuse
func TestParseCopywriting(t *testing.T) // check/list/--signatures/save (missing --transcript -> misuse)/skip -> correct actions and bodies; unknown sub -> misuse
func TestParseVisual(t *testing.T)      // save with "--sources", "source/a, source/b" -> sources ["source/a","source/b"]; frames "../x.jpg" -> misuse
func TestPrintCheck(t *testing.T)       // {"status":"sudah","result":"same","entryName":"X"} prints "sudah dianalisis: sama dengan X\n"
func TestMainDispatchesMasterCommands(t *testing.T) // in cmd/openace/main_test.go: "copywriting" with no OPENACE_TASK exits 1 with notTaskSession, not "perintah tak dikenal"
```

- [ ] **Step 2: Run the tests to verify they fail.** Run `go test ./internal/agentcli/ ./cmd/openace/`. Expected: FAIL.
- [ ] **Step 3: Implement the parsers and printers.**
- [ ] **Step 4: Run the tests to verify they pass.** Run `go test -race ./internal/agentcli/ ./cmd/openace/ && go vet ./...`. Expected: PASS.
- [ ] **Step 5: Commit.**

```bash
git add internal/agentcli cmd/openace
git commit -m "feat(cli): openace frames, copywriting and visual commands"
```

---

### Task 7: Owner API for copywritings, visual styles, frames and taxonomy

**Files:**
- Create: `internal/server/masterdata_api.go`
- Test: `internal/server/masterdata_api_test.go`

**Interfaces:**
- Consumes: Task 2 store methods, Task 1 taxonomy, Config `MasterDataRoot`.
- Produces (routes registered through `apiRoutes` in `init()`):
  - **`copywritingJSON`:**
    - `{id, name, language, source: {key, url, platform, creator, title}, signature (raw object), format, transcript, productionId, productionExists, createdAt, updatedAt}`;
    - in list responses, `format` and `transcript` are empty strings;
    - `productionExists` is set only by GET one.
  - **Copywriting routes:**
    - `GET /api/copywritings?q=`;
    - `GET /api/copywritings/{id}` (404 `copywriting tidak ditemukan`);
    - `PUT /api/copywritings/{id}` with `{name, format}`: name 1–120 characters, other fields ignored;
    - `DELETE /api/copywritings/{id}`, which answers 204.
  - **`visualStyleJSON`:** `{id, name, summary, family, artStyle, signature, style, frames: [names], sources: [...], productionId, productionExists, createdAt, updatedAt}`. List responses leave `style` empty.
  - **Visual routes:**
    - `GET /api/visual-styles?q=&family=`;
    - `GET /api/visual-styles/{id}`;
    - `PUT /api/visual-styles/{id}` with `{name, summary, style}`;
    - `DELETE /api/visual-styles/{id}`, which also removes `<MasterDataRoot>/visual/<id>`.
  - **Frames route:** `GET /api/visual-styles/{id}/frames/{name}` serves the file only when `name` is in the style's `Frames` and matches `^\d{2}\.jpe?g$`. It sets `Content-Type: image/jpeg` and answers 404 otherwise.
  - **Taxonomy route:** `GET /api/visual-taxonomy` answers `{"families": [{"name", "artStyles": []}]}` in `Families` order.
  - **Events.** PUT and DELETE publish `copywriting` or `visualStyle` with `{"id", "deleted": bool}`.

- [ ] **Step 1: Write the failing tests.**

```go
func TestCopywritingRoutes(t *testing.T)  // seed via store; list hides transcript; q filters; GET one has transcript and productionExists false for a gone production; PUT changes name+format and ignores "transcript"; PUT empty name -> 400; DELETE -> 204 then GET 404
func TestVisualStyleRoutes(t *testing.T)  // seed a style with frames ["01.jpg"] and the file on disk; family filter; frame route serves bytes; "02.jpg" -> 404; "../x" -> 404; DELETE removes the folder
func TestVisualTaxonomy(t *testing.T)     // six families in order, "Tactile & Stop-Motion" has "Claymation"
func TestMasterdataEvents(t *testing.T)   // subscribe to the hub, PUT a copywriting -> one "copywriting" event with its id
```

- [ ] **Step 2: Run the tests to verify they fail.** Run `go test ./internal/server/ -run 'CopywritingRoutes|VisualStyleRoutes|VisualTaxonomy|MasterdataEvents'`. Expected: FAIL.
- [ ] **Step 3: Implement `masterdata_api.go`.**
- [ ] **Step 4: Run the tests to verify they pass.** Run `go test -race ./internal/server/ && go vet ./...`. Expected: PASS.
- [ ] **Step 5: Commit.**

```bash
git add internal/server/masterdata_api.go internal/server/masterdata_api_test.go
git commit -m "feat(api): copywriting and visual style library routes"
```

---

### Task 8: README and agent instructions

**Files:**
- Modify: `README.md` (section "Izin alat per peran" plus a short "Master Data dan Persona" section), `internal/catalog/prompt.go` (only if `longTools` or a similar tool list names the long-running tools; add `frames` there)

**Interfaces:**
- Consumes: the commands from Task 6.
- Produces: the README rows:
  - `fetch`/`transcribe`: content-blueprint, copywriting-format, visual-style-analysis;
  - `frames`: visual-style-analysis;
  - `copywriting *`: copywriting-format;
  - `visual *`: visual-style-analysis.
  - The new section adds three lines on how Generate, dedup and Persona work, in Indonesian.

- [ ] **Step 1: Edit the README and prompt.go.**
- [ ] **Step 2: Run** `go test ./internal/catalog/`. Expected: PASS (prompt tests updated if they pin the text).
- [ ] **Step 3: Commit.**

```bash
git add README.md internal/catalog/prompt.go
git commit -m "docs: master data tools and persona in README"
```

---

### Task 9: Generate endpoint (`POST /api/masterdata/{kind}/jobs`)

**Files:**
- Create: `internal/server/masterdata_jobs.go`
- Modify: `internal/server/uploads_api.go` (`cleanSourceVideoTokens(in []string, max int)`; existing callers pass `maxSourceVideos`)
- Test: `internal/server/masterdata_jobs_test.go`

**Interfaces:**
- Consumes:
  - `masterdata.SourceKeyFromURL`;
  - `loadUploads` and `pendingVideo.meta.SHA256` (Task 4);
  - `store.LookupSeen`, `RunningJobKeys`, `AddJobSources`;
  - `catalog.MasterTeam`/`MasterRole` (Task 3);
  - `planSourceVideos`, `placeSourceVideos`, `dropUploads`;
  - `pipeline.NewProduction{Kind}`.
- Produces:
  - **Request.** Body `{sourceUrls, sourceVideos, profileId, name}`. kind is `copywriting` or `visual`, otherwise 404.
  - **Order of checks:**
    1. **Validate and count.** URLs go through `fetch.AllowedURL` (400 on a bad one). Tokens go through `cleanSourceVideoTokens(tokens, 10)` and `loadUploads`.
       - Total 0: 400 `tambahkan minimal satu video`.
       - Total over 10: 400 `paling banyak 10 video per job`.
       - Visual with total under 2: 400 `gaya visual butuh minimal 2 video`.
    2. **Compute keys.** URL keys come from `SourceKeyFromURL`. Upload keys are `upload:<sha256>`; when `upload.json` has no sha256, hash the file. Unresolvable links have no key and always pass.
    3. **Drop known videos.** Skip each video whose key:
       - appeared earlier in this request: reason `ganda`;
       - is in `LookupSeen`: reason `sudah dianalisis: tersimpan sebagai <name>` or `sudah dianalisis: sama dengan <name>`;
       - is in `RunningJobKeys(kind)`: reason `sedang dianalisis`.
       - Each skip is `{"video": <url or upload file name>, "reason": ...}`.
    4. **Stop if too few are left.**
       - Nothing new: 200 `{"job": null, "skipped": [...]}`.
       - Visual with fewer than 2 new videos: 400 `{"error": "gaya visual butuh minimal 2 video baru", "skipped": [...]}`.
    5. **Find the team and profile.**
       - The team comes from `MasterTeam[kind]`. If it is missing: 409 `team <id> tidak ada; jalankan ulang OpenACE untuk memulihkannya`.
       - The profile is the request's `profileId`, else the role's `DefaultProfileID`, else `team.Roles[role]`. With none: 400 `pilih profil agent`. An unknown profile: 400 `profil tidak ditemukan`.
    6. **Create the production** through `e.NewProduction`:
       - Kind is the job's kind;
       - title `Analisis copywriting: N video` or `Analisis visual: N video`, where N is the new count;
       - brief: markdown with `## Video`, one line per new video, `## Dilewati`, one line per skip, and for Visual `## Nama gaya` when `name` is set;
       - `SourceURLs` holds the new URLs and `SourceVideos` the planned uploads;
       - `Prepare` places the uploads, calls `AddJobSources(p.ID, kind, keys of new videos)` and `dropUploads`.
    7. **Answer** 201 `{"job": productionJSON, "tasks": [...], "skipped": [...]}`, then `flushProductions()`.

- [ ] **Step 1: Write the failing tests** with the production test rig used by `productions_test.go`:

```go
func TestJobAllSkippedCreatesNothing(t *testing.T)   // RecordSeen copywriting youtube:dQw4w9WgXcQ saved; body with "https://youtu.be/dQw4w9WgXcQ" -> 200 job null, skipped[0].reason starts "sudah dianalisis: tersimpan sebagai"; no production in store
func TestJobDuplicateLinkForms(t *testing.T)          // "https://youtu.be/dQw4w9WgXcQ" + "https://www.youtube.com/watch?v=dQw4w9WgXcQ" -> 201, title "Analisis copywriting: 1 video", skipped [{reason "ganda"}]
func TestJobPartialSkipBrief(t *testing.T)            // one seen + one new -> brief.md lists both under ## Video and ## Dilewati; production kind "copywriting"; tasks[0].roleId "copy-analyst"
func TestJobRunningKeysAndFailedRelease(t *testing.T) // first job running; same link again -> skipped "sedang dianalisis", job null; mark first job's task failed -> same link starts a new job
func TestJobVisualThresholds(t *testing.T)            // visual with 1 video -> 400 "gaya visual butuh minimal 2 video"; 2 videos, one seen -> 400 with skipped list; 11 videos -> 400
func TestJobUploadWithoutHash(t *testing.T)           // an upload folder whose upload.json lacks sha256 and whose file hash is recorded as seen -> skipped "sudah dianalisis"
func TestJobTeamMissing(t *testing.T)                 // delete analisis-visual from the library -> 409 with "jalankan ulang OpenACE"
func TestJobProfile(t *testing.T)                     // no profileId and no default -> 400 "pilih profil agent"; unknown -> 400
```

- [ ] **Step 2: Run the tests to verify they fail.** Run `go test ./internal/server/ -run Job`. Expected: FAIL.
- [ ] **Step 3: Implement `masterdata_jobs.go`** and the token cap parameter.
- [ ] **Step 4: Run the tests to verify they pass.** Run `go test -race ./internal/server/ && go vet ./...`. Expected: PASS.
- [ ] **Step 5: Commit.**

```bash
git add internal/server
git commit -m "feat(api): generate copywriting and visual analysis jobs with dedup"
```

---

### Task 10: Persona API

**Files:**
- Create: `internal/server/personas_api.go`
- Modify: `internal/server/server.go` (Config `PersonasRoot string`, `<home>/personas`; `""` makes the logo routes answer 503), `cmd/openace/main.go` (pass `PersonasRoot: filepath.Join(home.Dir(), "personas")`)
- Test: `internal/server/personas_api_test.go`

**Interfaces:**
- Consumes: `masterdata.PersonaIdentity.Clean` (Task 1) and the store persona methods (Task 2).
- Produces:
  - `personaJSON`: `{id, name, description, identity (object), logo: bool, createdAt, updatedAt}`.
  - **CRUD routes:**
    - `GET /api/personas`;
    - `POST /api/personas` with `{name, description, identity}`:
      - name 1–120 characters (400 `nama wajib diisi`); description at most 4000 characters;
      - the identity goes through `Clean`, and the cleaned struct is what gets stored;
      - answers 201.
    - `GET /api/personas/{id}`;
    - `PUT /api/personas/{id}`, same body;
    - `DELETE /api/personas/{id}`, which also removes `<PersonasRoot>/<id>` and answers 204.
  - **Logo upload:** `PUT /api/personas/{id}/logo`:
    - multipart field `file`, at most 5 MiB (413 `logo lebih dari 5 MB`);
    - the extension is png, jpg, jpeg, svg or webp, and the content must match it:
      - PNG: `\x89PNG`;
      - JPEG: `FF D8 FF`;
      - WebP: `RIFF....WEBP`;
      - SVG: after trimming a BOM and whitespace, it starts with `<svg` or `<?xml` and contains `<svg`;
      - otherwise 400 `logo harus PNG, JPEG, SVG, atau WebP`;
    - writes `<PersonasRoot>/<id>/logo.<ext>` (a temp file, then rename), removes any other `logo.*`, calls `SetPersonaLogo` and answers the persona JSON.
  - **Logo download:** `GET /api/personas/{id}/logo` serves the file with its content type. For SVG it adds `Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'`. It always adds `X-Content-Type-Options: nosniff`.
  - **Events.** Every change publishes `persona` with `{"id", "deleted"}`.

- [ ] **Step 1: Write the failing tests.**

```go
func TestPersonaRoutes(t *testing.T)      // POST with identity colors [{name:"Utama",hex:"f38020"}] -> 201, stored hex "#F38020"; bad hex -> 400; empty name -> 400; unknown identity key is dropped; PUT; DELETE -> 204 and folder gone
func TestPersonaLogo(t *testing.T)        // PNG upload -> logo true, GET returns image/png; a ".png" with JPEG bytes -> 400; 5 MiB + 1 -> 413; upload SVG then PNG -> only logo.png remains
func TestPersonaSVGLogoHeaders(t *testing.T) // SVG containing <script> -> GET Content-Type image/svg+xml, CSP "default-src 'none'; style-src 'unsafe-inline'", nosniff
```

- [ ] **Step 2: Run the tests to verify they fail.** Run `go test ./internal/server/ -run Persona`. Expected: FAIL.
- [ ] **Step 3: Implement `personas_api.go`.**
- [ ] **Step 4: Run the tests to verify they pass.** Run `go test -race ./... && go vet ./...`. Expected: PASS.
- [ ] **Step 5: Commit.**

```bash
git add internal/server cmd/openace/main.go
git commit -m "feat(api): brand persona routes with logo upload"
```

---

### Task 11: Web API client and pure helpers

**Files:**
- Modify: `web/src/api.ts`, `web/src/components/SourceVideoInput.tsx` (`max?: number` prop, default `MAX_SOURCE_VIDEOS`, used in the label and the disabled check)
- Create: `web/src/masterdata.ts`, `web/src/masterdata.test.ts`, `web/src/persona.ts`, `web/src/persona.test.ts`

**Interfaces:**
- Consumes: the JSON shapes of Tasks 7, 9 and 10.
- Produces:
  - **`api.ts` types:**
    - `SourceInfo`;
    - `CopySignature`;
    - `Copywriting`;
    - `VisualSignature`;
    - `VisualStyle`;
    - `VisualTaxonomy = { families: { name: string; artStyles: string[] }[] }`;
    - `JobSkip = { video: string; reason: string }`;
    - `MasterJobResult = { job: ProductionInfo | null; tasks?: TaskInfo[]; skipped: JobSkip[] }`;
    - `Persona`;
    - `PersonaIdentity` (keys as in Task 1);
    - `PersonaColor`;
    - `MasterKind = "copywriting" | "visual"`.
  - **`api.ts` constant:** `MAX_JOB_VIDEOS = 10`.
  - **`api.ts` functions:**
    - copywriting: `listCopywritings(q?)`, `getCopywriting(id)`, `updateCopywriting(id, {name, format})`, `deleteCopywriting(id)`;
    - visual: `listVisualStyles(q?, family?)`, `getVisualStyle(id)`, `updateVisualStyle(id, {name, summary, style})`, `deleteVisualStyle(id)`, `visualFrameURL(id, name)`, `getVisualTaxonomy()`;
    - jobs: `startMasterJob(kind, {sourceUrls, sourceVideos, profileId, name?})`. On a 400 whose JSON has `skipped`, it throws an `Error` with a `skipped` property, so the dialog can show the list;
    - persona: `listPersonas()`, `getPersona(id)`, `createPersona(p)`, `updatePersona(id, p)`, `deletePersona(id)`, `uploadPersonaLogo(id, file)`, `personaLogoURL(id, version: string)`, which appends `?v=<updatedAt>` to bust the cache.
  - **`masterdata.ts`:**
    - `jobState(p: ProductionInfo): { label: string; tone: "running" | "needs" | "done" | "failed"; needsYou: number }`:
      - `taskCounts.butuh_kamu > 0` gives `needs` / `Butuh kamu`;
      - `gagal > 0` gives `failed` / `Gagal`;
      - `p.status === "done"` gives `done` / `Selesai`;
      - anything else gives `running` / `Berjalan`.
    - `needsYouCount(list: ProductionInfo[]): number`.
    - `skipSummary(skipped: JobSkip[]): string`: `""` for none, else `"<n> video dilewati"`.
    - `parseJobLinks(text): { urls: string[]; error: string }`: like `parseSourceUrls`, but with a limit of `MAX_JOB_VIDEOS`.
  - **`persona.ts`:**
    - `normalizeHex(s): string | null`: accepts `RRGGBB` or `#RRGGBB` in any case and returns `#RRGGBB` uppercased; anything else is null.
    - `PERSONA_SECTIONS: { id; title; fields: { key: keyof PersonaIdentity | "name" | "description"; label; hint; example; multiline: boolean }[] }[]`. These are the five sections and fields of the spec, with labels in spec order. Examples come from one channel, "Kopi Pagi Sains", and include, verbatim:
      - Slogan: `Sains ringan sebelum kopimu dingin`;
      - Target audiens: `Pekerja 20–35 tahun yang penasaran tapi sibuk`.
    - `PERSONA_EXAMPLE: { name; description; identity: PersonaIdentity }`. It includes 3 colors with roles utama, aksen, latar, and fonts heading and body.
    - `emptyIdentity(): PersonaIdentity`.
    - `applySectionExample(identity, sectionId): PersonaIdentity`: fills only that section's empty fields.
    - `validatePersona({name, identity}): Record<string, string>`: `name` gives `Nama wajib diisi`; `colors.<i>` gives `Hex harus #RRGGBB`.
    - `filledCount({name, description, identity}): { filled: number; total: number }`. It counts the text fields, plus colors as one field when at least one exists, plus fonts as one field when either is set. `total` is the number of fields in `PERSONA_SECTIONS` excluding the logo.

- [ ] **Step 1: Write the failing tests.**

```ts
// masterdata.test.ts
test("jobState maps counts and status", ...) // butuh_kamu 1 -> needs; gagal 1 -> failed; status done -> done; else running
test("needsYouCount sums butuh_kamu", ...)
test("skipSummary", ...) // [] -> ""; two -> "2 video dilewati"
test("parseJobLinks limits to 10 and rejects bad hosts", ...)
// persona.test.ts
test("normalizeHex", ...) // "f38020" -> "#F38020"; "#abcdef" -> "#ABCDEF"; "#abc" -> null; "zzzzzz" -> null
test("validatePersona", ...) // empty name -> {name}; color hex "12" at index 1 -> {"colors.1": "Hex harus #RRGGBB"}
test("applySectionExample keeps filled fields", ...)
test("filledCount", ...) // emptyIdentity with name only -> filled 1; PERSONA_EXAMPLE -> filled === total
test("example matches the spec", ...) // PERSONA_EXAMPLE.identity.slogan === "Sains ringan sebelum kopimu dingin"
```

- [ ] **Step 2: Run the tests to verify they fail.** Run `cd web && npx vitest run src/masterdata.test.ts src/persona.test.ts`. Expected: FAIL.
- [ ] **Step 3: Implement the helpers and the api.ts additions.**
- [ ] **Step 4: Run the tests to verify they pass.** Run `cd web && npx vitest run && npm run build && git checkout dist/.gitkeep`. Expected: PASS and the build succeeds.
- [ ] **Step 5: Commit.**

```bash
git add web/src
git commit -m "feat(web): master data and persona API client and helpers"
```

---

### Task 12: Sidebar, job strip, Generate dialog and Copywriting page

**Files:**
- Modify: `web/src/App.tsx`
- Create: `web/src/components/masterdata/JobStrip.tsx`, `web/src/components/masterdata/GenerateDialog.tsx`, `web/src/pages/Copywriting.tsx`

**Interfaces:**
- Consumes: Task 11 (`listProductions(kind)`, `jobState`, `needsYouCount`, `startMasterJob`, `skipSummary`, `parseJobLinks`, copywriting functions), `TaskPanel`, `SourceVideoInput max`, `useEvents`, `PageHeader`, `EmptyState`, `ConfirmDialog`, `isInsideTerminal`.
- Produces:
  - **`App.tsx`:**
    - `Page` adds `"personas" | "copywriting" | "visual"`.
    - NAV groups in this order:
      - Kerja (Produksi, Galeri);
      - Brand (Persona, `PersonIcon`);
      - Master Data (Copywriting `FileTextIcon`, Visual `BlendingModeIcon`);
      - Kru;
      - Sistem.
    - `useNeedsYou(kind)` drives the badges on productions, copywriting and visual, reusing the existing badge markup.
    - The Visual and Persona pages are placeholders until Tasks 13 and 14 (`EmptyState` with "Segera"). Tasks 13 and 14 replace them.
  - **`JobStrip`** (`{ kind: MasterKind }`):
    - lists that kind's jobs that are running, need the owner, or ended in the last 24 hours, newest first, at most 6 shown;
    - shows each one's title, a status badge (`jobState`) and a progress ring from task counts;
    - a click loads `getProduction` and `listProfiles` and renders `TaskPanel` for its single task;
    - it refreshes, debounced 500 ms, on `production`, `task` and `taskProgress` events, and passes progress to TaskPanel the way `Board.tsx` does;
    - with no jobs it renders nothing.
  - **`GenerateDialog`** (`{ kind; open; onOpenChange; onStarted(r: MasterJobResult) }`):
    - fields:
      - a links textarea (one per line), validated with `parseJobLinks`;
      - `SourceVideoInput max={10}`;
      - an agent profile `Select`, defaulting to the analyst role's `defaultProfileId` from `listRoles()`;
      - for Visual, an optional "Nama gaya" input;
    - `RISK_TEXT` shows when links are present;
    - submit is disabled while uploads are busy, or when the total is 0, over 10, or (Visual) under 2;
    - after submit:
      - when `job` is set: `toast.success("Job analisis dimulai")`, with the description `skipSummary`;
      - when `job` is null: `toast.info("Semua video sudah dianalisis")`, and the dialog lists the skips;
      - on a thrown error with `skipped`: `toast.error(message)`, and the dialog lists the skips.
  - **`Copywriting` page:**
    - `PageHeader` with the title "Copywriting", a search `Input` (debounced 300 ms, passed as `q`) and a "Generate" button;
    - `JobStrip kind="copywriting"`;
    - a card grid: name, platform and creator, `signature.hookType`, the created date (`id-ID`);
    - an empty state explains: "Tempel beberapa link video viral, agent akan menyimpulkan format copywriting-nya";
    - the detail `Sheet` (`max-w-2xl`, Escape ignored inside a terminal via `isInsideTerminal`) has tabs:
      - Format: an editable name `Input`, a monospace `Textarea` and Simpan with a toast;
      - Transkrip: read-only `pre`;
      - Sumber: link via `safeHref`, creator, title, and the job ("job tidak tersedia" when `productionExists` is false);
    - Hapus goes through `ConfirmDialog`, then a toast;
    - it refreshes on `copywriting` events.

- [ ] **Step 1: Implement the components.**
- [ ] **Step 2: Type-check and build.** Run `cd web && npx vitest run && npm run build && git checkout dist/.gitkeep`. Expected: PASS.
- [ ] **Step 3: Check it in the browser.** Run `go build -o /tmp/openace-dev ./cmd/openace` with `OPENACE_HOME` set to a scratch folder, start it through the preview tools, open Copywriting, check the sidebar order and that the Generate dialog validates, and take a screenshot.
- [ ] **Step 4: Commit.**

```bash
git add web/src
git commit -m "feat(web): master data sidebar, job strip, generate dialog and copywriting page"
```

---

### Task 13: Visual page

**Files:**
- Create: `web/src/pages/Visual.tsx`
- Modify: `web/src/App.tsx` (swap the placeholder)

**Interfaces:**
- Consumes: Task 11 visual functions, `getVisualTaxonomy`, and `JobStrip`/`GenerateDialog` (Task 12).
- Produces:
  - **Layout.** Same as Copywriting: header with search and Generate, plus `JobStrip kind="visual"`.
  - **Filter chips.** One row of family chips ("Semua" plus the five families). Under the selected family, a row of art-style chips (built-in list) that filters client-side by `artStyle`, case-insensitive.
  - **Cards.** A strip of the first 4 frames (`visualFrameURL`, `object-cover`, 9:16 thumbnails), name, summary, and family and art style badges.
  - **Detail Sheet** (`max-w-3xl`), with tabs:
    - Gaya: editable name, summary and style textarea, plus Simpan;
    - Frame: a grid of all frames, click to open full size in a new tab;
    - Sumber: source list plus the job.
  - The detail Sheet also shows the signature (palette swatches, typography, pacing, camera).
  - **Delete and refresh.** Hapus goes through `ConfirmDialog`. The page refreshes on `visualStyle` events.

- [ ] **Step 1: Implement `Visual.tsx`** and wire it in `App.tsx`.
- [ ] **Step 2: Type-check and build.** Run `cd web && npx vitest run && npm run build && git checkout dist/.gitkeep`. Expected: PASS.
- [ ] **Step 3: Check it in the browser.** Seed one style through the store (or a quick `visual-save` from a test task), check the chips filter, the frames render and the Sheet tabs, and take a screenshot.
- [ ] **Step 4: Commit.**

```bash
git add web/src
git commit -m "feat(web): visual style library page"
```

---

### Task 14: Persona page and editor

**Files:**
- Create: `web/src/pages/Personas.tsx`, `web/src/components/persona/PersonaEditor.tsx`
- Modify: `web/src/App.tsx` (swap the placeholder)

**Interfaces:**
- Consumes: Task 11 persona functions and `persona.ts` helpers.
- Produces:
  - **`Personas` page.**
    - `PageHeader` "Persona" with a "Persona baru" button. The button opens a small choice: "Kosong" or "Mulai dari contoh", the latter filling `PERSONA_EXAMPLE`.
    - Card grid: logo (`personaLogoURL`, or the initials), name, slogan, up to 6 color swatches, and `filled/total` as "x dari y terisi".
    - Empty state.
    - It refreshes on `persona` events.
  - **`PersonaEditor`** (`{ persona?: Persona; initial?: {...}; open; onOpenChange; onSaved }`), in a wide Sheet (`sm:max-w-3xl`):
    - one `Collapsible` per `PERSONA_SECTIONS` entry, the first open;
    - every field uses its example as the placeholder and its hint under the label;
    - each section has a "Pakai contoh" button (`applySectionExample`);
    - colors are rows of name, hex and role, with a live swatch (`normalizeHex`), add/remove (at most 12) and inline errors from `validatePersona`;
    - fonts are two inputs;
    - logo: a file input (`accept=".png,.jpg,.jpeg,.svg,.webp"`, at most 5 MB, checked client-side) with a preview. For a new persona it is uploaded right after create;
    - Simpan: create or update, then upload the logo if one was chosen, then `toast.success("Persona tersimpan")`;
    - Hapus (existing only) goes through `ConfirmDialog`.

- [ ] **Step 1: Implement both components** and wire them in `App.tsx`. If `web/src/components/ui/` lacks `collapsible`, use the existing pattern in the codebase (search for a disclosure in `TaskPanel.tsx` or `Teams.tsx`) rather than adding a dependency.
- [ ] **Step 2: Type-check and build.** Run `cd web && npx vitest run && npm run build && git checkout dist/.gitkeep`. Expected: PASS.
- [ ] **Step 3: Check it in the browser.** Create a persona from the example with a PNG logo, edit a color to a bad hex (inline error, Simpan blocked), fix it, save, reload (the data persists), delete. Take a screenshot.
- [ ] **Step 4: Commit.**

```bash
git add web/src
git commit -m "feat(web): brand persona page and template editor"
```

---

### Task 15: Whole-feature verification (controller)

**Files:** none, unless a defect is found.

- [ ] **Step 1: Run the full suites.** `go vet ./... && go test -race ./...`, then `cd web && npx vitest run && npm run build && git checkout dist/.gitkeep`. Expected: all PASS.
- [ ] **Step 2: Upgrade check.** Start the built binary against a copy of the owner's existing `OPENACE_HOME` database in a scratch folder (never the live one). It starts, the Produksi list is unchanged, and the Peran and Team pages show the analyst roles and teams.
- [ ] **Step 3: E2E on the Mac with a real agent.** Ask the owner which profile and which test videos to use. Then:
  - Copywriting from 2 short links: entries saved, report written.
  - The same 2 links again: all skipped, no job.
  - A different video with the same pattern as one of them: reported "sama dengan" and not saved.
  - Visual from 2–3 videos with one look: frames shown.
  - A persona from the template with a logo.
  - Check the results in the browser.
- [ ] **Step 4: Report** the results to the owner with screenshots.
