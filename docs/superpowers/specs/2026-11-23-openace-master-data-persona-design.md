# OpenACE Master Data (Copywriting, Visual) and Brand Persona

## Why

The owner's content workflow starts from reusable building blocks, not from one-off briefs:
- **Copywriting formats** learned from viral videos. The owner gives some viral videos (any topic), the agent takes each video's subtitle or transcript, and works out the copywriting format behind it.
- **Visual styles** learned from several reference videos that share one look. The agent works out that look as a style to apply to future content.
- **Brand personas.** The owner runs more than one brand/channel. Each persona holds the name, brand identity (colors, fonts, logo, and so on) and a description, following a template built from the owner's two brand-identity reference images.

This change builds those three libraries. Using them when making a production comes later, after the owner describes the rest of the new workflow.

## Goals

- A new sidebar group **Master Data** with two menus, **Copywriting** and **Visual**, plus a new **Persona** menu.
- **Copywriting:** the owner submits videos (links and/or uploads). For every video the agent takes the transcript and writes one copywriting format entry, so N videos give at most N entries.
- **Visual:** the owner submits several videos with the same look. The agent looks at frames from all of them (plus their transcripts for caption/text style) and writes one visual style entry.
- **No duplicate styles:** the collection holds each copywriting format and each visual style once. If a video's format or style is the same as one already in the collection, it is skipped. No new entry is made and the video is not added to the existing one; the skip is only reported ("sama dengan <nama>"). A video that was already analyzed is skipped up front, before any analysis, as a shortcut.
- **Persona:** the owner creates, edits and deletes brand personas from a guided template that shows an example for every field.
- Entries in all three libraries can be opened, edited by hand and deleted.

## Non-goals and anti-goals

- No wiring into the production form or into agent prompts yet. That comes with the next part of the workflow.
- No new kind of AI access. Analysis runs through the existing agent CLIs, not through a direct LLM API, so no new provider key is needed.
- No new runtime dependencies (Go or npm). Markdown is shown and edited as plain text.
- Anti-goal: a second job runner next to the production engine. Analysis jobs reuse the production engine.
- Anti-goal: analysis jobs cluttering the Produksi page, the Galeri or the Produksi "butuh kamu" badge.

## Constraints

- Same stack: Go 1.27 with the embedded React UI (React 19, Tailwind v4, shadcn/ui, Radix Icons only, sonner). UI copy in Indonesian.
- Agents never see provider keys. Agents only reach owner files through the production folder, as today.
- Tool access follows skills, as today ("Izin alat per peran" in the README).
- The store migrates forward with a new migration in `internal/store/store.go`'s `migrations`. Old databases upgrade on start.
- Reuse: `openace fetch` (yt-dlp), `openace transcribe` (ElevenLabs Scribe), the source-video upload (`POST /api/uploads/source-video`), ffmpeg lookup from `internal/tools/fetch`, the copyright risk text, the task Sheet (`TaskPanel`) and the sheet conventions in `web/src/sheetGuards.ts`.

## Approaches considered

1. **Reuse the production engine for analysis jobs (chosen by the owner).** "Generate" creates a production of a new kind, run by a built-in analysis team. Agent terminal, status, retry, ask/answer, tool permissions and logs come for free. Costs a production `kind` and filtering in a few places.
2. **A new job runner just for Master Data.** Fully separate, but rebuilds session handling, status, retry, prompts and permissions. Rejected.
3. **The server calls an LLM API directly.** Needs a new provider key and a vision-capable API, and breaks the app's agents-only model. Rejected.

## Design

### Data

New migration with these tables:

- `copywritings`:
  - `id`, `name`, `language`;
  - `source_key` (unique, the video it came from), `source_url`, `source_platform`, `source_creator`, `source_title`;
  - `signature` (JSON, see Style signature), `format` (markdown), `transcript` (markdown, `[m:ss] text` lines), `created_at`, `updated_at`, `production_id` (the job that made it, may be empty).
- `visual_styles`:
  - `id`, `name`, `summary` (one line), `family`, `art_style`, `signature` (JSON), `style` (markdown), `created_at`, `updated_at`, `production_id`.
  - Files live in `<home>/masterdata/visual/<id>/frames/` (the sample frames the agent chose, JPEG, at most 12).
- `visual_style_sources`: `style_id`, `source_key` (unique across all styles), `source_url`, `source_platform`, `source_creator`, `source_title`.
- `personas`:
  - `id`, `name`, `description`;
  - `identity` (JSON with every other template field, see Persona template below);
  - `logo` (file name or empty), `created_at`, `updated_at`.
  - Logo file in `<home>/personas/<id>/` (PNG, JPEG, SVG or WebP, at most 5 MiB).
- `productions` gains `kind TEXT NOT NULL DEFAULT 'content'`, with values `content`, `copywriting`, `visual`.

Identity is stored as JSON so the template can grow without another migration.

### Persona template

The template comes from the owner's two reference images. Both are "brand identity" diagrams. The first has Name, Story, Personality, Sensory, Logo, Products and services, Tone of voice, Slogan and Target audience. The second has Communication, Logo, Behavior, Language, Mission, Vision, Culture and Design. Merged and grouped into five sections, all text fields optional except the name:

1. **Dasar:**
   - Nama brand/channel (required);
   - Slogan;
   - Deskripsi singkat.
2. **Cerita dan arah:**
   - Cerita brand (story);
   - Visi;
   - Misi;
   - Nilai dan budaya (culture).
3. **Audiens dan penawaran:**
   - Target audiens: who they are, what they need, what bothers them;
   - Produk dan layanan.
4. **Kepribadian dan komunikasi:**
   - Kepribadian: a few traits;
   - Nada bicara (tone of voice);
   - Bahasa: language, register, words to use and avoid;
   - Gaya komunikasi: how and where the brand talks, preferred formats;
   - Perilaku: how the brand acts and responds, do and don't.
5. **Desain dan indra:**
   - Logo: upload;
   - Warna: name plus hex, with roles such as utama, aksen, latar;
   - Font judul and font isi;
   - Elemen indra (sensory): sound, music, jingle, texture, signature visual elements;
   - Catatan desain lain.

Identity JSON keys: `slogan`, `story`, `vision`, `mission`, `culture`, `audience`, `offerings`, `personality`, `tone`, `language`, `communication`, `behavior`, `colors` (`[{name, hex, role}]`), `fonts` (`{heading, body}`), `sensory`, `designNotes`.

Every field shows a short hint and a concrete Indonesian example of one made-up channel, used consistently across the fields. For example, for the channel "Kopi Pagi Sains":
- Slogan: "Sains ringan sebelum kopimu dingin";
- Target audiens: "Pekerja 20–35 tahun yang penasaran tapi sibuk".

The example appears as the placeholder. A "Pakai contoh" button per section fills the example in, and a "Mulai dari contoh" choice in "Persona baru" fills all of it.

### Dedup

Dedup works at two levels. The style level is the rule the owner asked for. The video level is a shortcut so a video that was already analyzed is not analyzed again.

#### Style level (the rule)

- **Style signature.** Every entry stores a short structured signature that the agent fills in. Sameness is judged on it, not on topic.
  - **Copywriting** (`signature`): `hookType`, `structure` (ordered list of beat names), `ctaPattern`, `persuasion` (main trigger), `length` (short, medium or long). Two formats are the same when hook type, beat order and CTA pattern match, even if the topics, wording or language differ.
  - **Visual:**
    - `family`, one of:
      - `2D & Anime`;
      - `3D & CGI`;
      - `Tactile & Stop-Motion`;
      - `Painterly & Graphic`;
      - `Motion Graphics`;
      - `Live Action & Lainnya` (for real footage and anything outside the five families).
    - `art_style`, picked from the built-in list when it fits, otherwise free text:
      - **2D & Anime:** Cel-shaded 2D, 90s anime, classical hand-drawn, rotoscoping, comic book, kinetic typography.
      - **3D & CGI:** Pixar-style 3D, low-poly 3D, isometric 3D, raytraced CGI, miniature diorama.
      - **Tactile & Stop-Motion:** claymation, paper cutout, paper stop-motion, wooden figurine, sand, mixed media.
      - **Painterly & Graphic:** watercolor, gouache storybook, ink wash, woodcut, risograph, neon punk, graphic noir, pixel art.
      - **Motion Graphics:** Frame-by-Frame, Isometric 2.5D, Flat Vector, Line Art, 3D Render, Shape Morph, Sticker Explainer, Cyberpunk HUD, Collage, Aurora & Glassmorphism, Geometric Bauhaus, 80s Synthwave, Pixel Art, Liquid Motion, Variety Captions.
    - `signature`: `palette` (main hex values), `typography`, `pacing` (slow, medium or fast), `camera`.

    Two visual styles are the same when family and art style match. For example, two claymation styles are one style, even with different palettes.
- **How the check runs.** After analyzing, and before saving, the agent runs `openace copywriting list --signatures` or `openace visual list --signatures`, which returns every entry's ID, name and signature. It compares them with the new signature using the rule above.
  - If it matches, the agent does not save, and writes `sama dengan <nama entri>` for that video in the report.
  - If it doesn't match, the agent saves with the signature.
- **Server guard.** As a last guard, `visual save` refuses with 409 when an entry with the same family and art style (case-insensitive, trimmed) already exists, and names it. `copywriting save` refuses with 409 when an entry with the same hook type, structure and CTA pattern (normalized, case-insensitive) exists. Free-text fields can make the server guard miss near-matches; the agent's judgment is the main check.
- **Visual page:** the built-in family and art-style list is shown as filter chips. The detail Sheet shows family, art style and the signature.

#### Video level (shortcut)

- A source key names one video regardless of the link form:
  - YouTube: `youtube:<video id>` from `watch?v=`, `youtu.be/`, `shorts/`;
  - TikTok: `tiktok:<numeric id>` from `/video/<id>`;
  - Instagram: `instagram:<shortcode>` from `/reel/`, `/reels/` or `/p/`;
  - an uploaded file: `upload:<sha256 of the file>`.
- A pure Go helper `SourceKeyFromURL(url) (key string, ok bool)` resolves what it can from the link alone. Short links (`vm.tiktok.com`, `vt.tiktok.com`) can't be resolved until fetched.
- **Two checks:**
  1. **On Generate (server):** each link with a resolvable key, and each upload (hashed when the upload lands), is checked against the source keys already recorded for the target kind. Known videos are dropped before the job starts. If nothing is left, no job is created. The response lists what was skipped and why, and the UI shows it in a toast and in the dialog.
  2. **In the job (agent):** after `fetch` or `transcribe`, the agent runs `openace copywriting check <source folder>` or `openace visual check <source folder>`. The server reads `meta.json` (yt-dlp extractor and id) or the upload's hash and answers `baru` or `sudah dianalisis: <hasil>`. The agent skips known videos.
- Source keys are recorded for every analyzed video: those saved as an entry, and those skipped as "sama dengan" (in `masterdata_seen(kind, source_key, result, entry_id)`). A video whose style matched an existing entry therefore isn't analyzed again either. Deleting an entry removes its rows, so those videos can be analyzed again.

### Analysis jobs (reusing the engine)

- **Built-in roles** (seeded like the others, editable):
  - `copy-analyst` "Analis Copywriting", skill `copywriting-format`;
  - `visual-analyst` "Analis Visual", skill `visual-style-analysis`.
- **Built-in teams:** `analisis-copywriting` and `analisis-visual`, each with one stage (`analyze`). Their `contentType` is `analisis`. Teams with that content type are hidden from the Produksi form's team picker and from the Team page's "new production" paths, but stay visible and editable on the Team page.
- **Generate** (`POST /api/masterdata/{copywriting|visual}/jobs`):
  - body: `{ sourceUrls, sourceVideos (upload tokens), profileId, name? }`;
  - URL rules as today (`fetch.AllowedURL`), at most 10 videos per job, at least 1 after dedup; Visual needs at least 2 before dedup;
  - creates a production with `kind` copywriting or visual, the matching team, a generated title ("Analisis copywriting: 3 video"), and a brief listing the videos, the skipped ones, and for Visual the optional style name.
- **Prompt and tools:**
  - Both analyst skills grant `fetch` and `transcribe`, in addition to `content-blueprint`.
  - A new tool `openace frames <video> [--count N]` writes evenly spaced plus scene-change frames (ffmpeg) as JPEG to `analysis/frames/<source>/`, at most 24 per video. It needs `visual-style-analysis`.
  - `openace copywriting check|list|save|skip` needs `copywriting-format`. `openace visual check|list|save|skip` needs `visual-style-analysis`.
  - `openace copywriting save --source <folder> --name <name> --language <code> --signature <file.json> --format <file.md> --transcript <file.md>` creates one entry per call.
  - `openace visual save --name <name> --summary <text> --family <family> --art-style <style> --signature <file.json> --style <file.md> --sources <folder,...> --frames <file,...>` creates one style and copies the chosen frames.
  - `skip --source <folder,...> --same-as <entry id>` records analyzed videos whose style matched, so they are not analyzed again.
- **Skills (new built-ins):**
  - `copywriting-format`: per video, fetch or transcribe, check, then write a format with these sections:
    - Ringkasan;
    - Hook (first 3 seconds);
    - Struktur per bagian with timing;
    - Pola kalimat dan gaya bahasa;
    - Emosi/pemicu;
    - CTA;
    - Panjang dan tempo;
    - Template isian (a fill-in version with placeholders);
    - Contoh singkat.

    Then fill the signature and compare it with `copywriting list --signatures`. Save, or skip as "sama dengan". Name the entry after the pattern, not the topic.
  - `visual-style-analysis`: fetch every video, check, extract frames, study frames and captions across all videos, then write the style with these sections:
    - Ringkasan;
    - Palet warna (hex);
    - Tipografi dan teks layar;
    - Komposisi dan framing;
    - Gerak kamera dan transisi;
    - Tempo editing;
    - Grading dan tekstur;
    - Elemen berulang;
    - Do and don't;
    - Prompt gambar dasar (a reusable image prompt fragment).

    Classify the family and art style from the built-in list (or free text under Live Action & Lainnya), fill the signature, and compare it with `visual list --signatures`. If it matches, skip and report "sama dengan". Otherwise choose up to 12 representative frames and save. Name the style after its look, for example "Claymation hangat pastel".
- The job is done when its single task is approved, like any production. The owner can review the terminal and the result, ask the agent to redo it, and so on.

### Where analysis jobs show up

- `GET /api/productions` gains `?kind=`, default `content`. The Produksi page, Galeri and the Produksi sidebar badge only see `content`.
- The Copywriting and Visual pages each show their own jobs (`kind=copywriting` or `visual`) in a strip above the collection:
  - status and progress;
  - "butuh kamu" when the agent asks;
  - a click opens the existing task Sheet (detail, terminal, artifacts, history, approve/retry).
- The sidebar shows a "butuh kamu" count on the Copywriting and Visual items when their jobs need the owner.

### UI

- **Sidebar order:**
  - Kerja (Produksi, Galeri);
  - Brand (Persona);
  - Master Data (Copywriting, Visual);
  - Kru;
  - Sistem.
- **Copywriting page:**
  - PageHeader with a "Generate" button and search;
  - a job strip;
  - a grid of cards: name, platform icon and creator, the hook line, created date.
  - The detail Sheet has tabs:
    - Format: an editable textarea with Simpan;
    - Transkrip: read-only;
    - Sumber: link, creator, title, the job that made it.

    Hapus uses ConfirmDialog. Empty state explains how to start.
- **Generate dialog:**
  - links (one per line);
  - the existing SourceVideoInput for uploads;
  - the agent profile, defaulting to the role's default profile;
  - for Visual, an optional style name.

  The copyright risk text shows when links are present. After submit, a toast says the job started and how many videos were skipped.
- **Visual page:** same layout. Cards show a strip of 3–4 frames, the name and the summary. The Sheet has tabs:
  - Gaya: editable;
  - Frame: gallery;
  - Sumber: the list of source videos.
- **Persona page:**
  - PageHeader with "Persona baru" and a grid of cards: logo, name, slogan, color swatches, and how many of the template fields are filled.
  - The editor Sheet (wide) follows the Persona template, one collapsible section per group. Colors are rows of name, hex and role, with a live swatch and add/remove. The logo upload shows a preview. Hex values are validated (`#RRGGBB`).
  - Simpan and Hapus give toasts.

### API (owner)

- Copywriting:
  - `GET /api/copywritings?q=`;
  - `GET`, `PUT` (name, format) and `DELETE` on `/api/copywritings/{id}`.
- Visual:
  - `GET /api/visual-styles?q=`;
  - `GET`, `PUT` (name, summary, style) and `DELETE` on `/api/visual-styles/{id}`;
  - `GET /api/visual-styles/{id}/frames/{name}`.
- Persona:
  - `GET` and `POST` on `/api/personas`;
  - `GET`, `PUT` and `DELETE` on `/api/personas/{id}`;
  - `PUT` and `GET` on `/api/personas/{id}/logo`.
- `POST /api/masterdata/{copywriting|visual}/jobs` as above.
- Every change publishes an event on `/api/events` (`copywriting`, `visualStyle`, `persona`) so open pages refresh.

### Details settled during the builder check [builder's calls]

- **Completion:** the `analyze` stage requires `analysis/report.md`, which lists every video as saved (with entry name), skipped because it was already analyzed, skipped as "sama dengan <nama>" (same style), or failed (with reason). The task ends like any production task. A job where every video was skipped or failed still completes, and its report says so. The `save` calls are the real effect. The report makes the outcome visible and gives the engine its usual output check.
- **Dedup lifecycle:**
  - Deleting a Copywriting entry or a Visual style frees its source keys and its `masterdata_seen` rows, so those videos can be analyzed again.
  - Generate also skips videos whose key is listed for a still-running job of the same kind, reported as "sedang dianalisis". Keys are kept in `masterdata_job_sources(production_id, kind, source_key)` and stop counting when the job's task is done or failed.
  - Short links that only resolve after fetch can still be skipped late, by the agent. That is acceptable.
  - **Visual threshold:** Visual needs at least 2 new videos after dedup. Otherwise Generate refuses with the skip list.
  - **Visual save rules (87084ae):** a style needs at least 2 distinct same-look sources (sources that collapse to one video count once), and one job saves at most one style. Videos left out of the saved group are reported `tidak disimpan: tampilannya beda dari video lain` and are not marked seen, so they can be analyzed again.
  - **One style per job (server guard):** `visual save` refuses with 400 `job ini sudah menyimpan satu gaya visual` when a visual style with that job's production already exists; nothing is created.
- **Upload hash:** the upload endpoint records the file's SHA-256 in the `meta.json` written next to the video under `source/lokal-*/`. `check` and `save` read the source folder's `meta.json`, which holds either the yt-dlp extractor and id or the upload hash. A folder without a valid `meta.json` is refused with 400.
- **Kind boundaries:**
  - Analysis productions get an `analysis/` folder. They are only opened through the task Sheet, not the Board page, so they have no Director or Ekspor.
  - They are left out of every content path that lists productions: the Produksi list, Galeri, the Produksi badge and the Director's production picker, if any.
  - Their "butuh kamu" counts feed the Copywriting and Visual badges instead.
- **Entries are self-contained:**
  - Transcripts and formats live in the database, and Visual frames are copied to `masterdata/visual`.
  - `production_id` is a soft reference: the Sumber tab shows "job tidak tersedia" when the production is gone.
- **Built-in analysis teams and roles:**
  - They are seeded like other built-ins, so a deleted one comes back on the next start.
  - When the team is missing, Generate answers 409 `team <id> tidak ada; jalankan ulang OpenACE untuk memulihkannya`.
  - Owner edits to them are respected.
- **Language:** the agent detects each video's language from its transcript and passes `--language` to `copywriting save`.
- **Immutable fields:** PUT only changes name and format (Copywriting), or name, summary and style (Visual). Source fields, keys and transcripts never change.

## Verification

- **Go tests:**
  - `SourceKeyFromURL` for every link form, including unresolvable short links;
  - video-level dedup on Generate (all skipped means no job; partly skipped means the brief lists them);
  - the style-level server guard (409 for the same family and art style, or the same hook, structure and CTA), `list --signatures`, and `skip` recording;
  - `check` and `save` including 409 on duplicates;
  - permissions (403 without the skill);
  - `frames` limits;
  - the migration on an old database;
  - `kind` filtering of the productions list;
  - persona CRUD and logo upload limits.
- Vitest for new pure UI helpers (job strip status, persona form validation, color hex parsing). `tsc`, build, `go test -race ./...` and `go vet`.
- **E2E on the Mac with a real agent:**
  - Copywriting from 2 short links, then the same 2 again: all skipped, no job. Then a different video with the same pattern as one of them: reported "sama dengan" and not saved.
  - Visual from 2–3 videos with one look, with frames shown.
  - Create a persona from the template with a logo.
  - Results checked in the browser.

## Left to the builder

- Exact frame-sampling settings, the job strip layout, card density, and the wording of hints and examples (natural Indonesian).
- How the agent writes its result files inside the production folder before calling `save`.
