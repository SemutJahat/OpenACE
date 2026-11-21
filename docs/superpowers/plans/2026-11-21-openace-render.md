# OpenACE Render Remotion — Rencana Implementasi (Plan 4 dari 7)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Composer bisa mengubah gambar, narasi, dan subtitle jadi video MP4 9:16 dan slide carousel PNG lewat Remotion, dengan `openace render video|still|frames`. Progresnya tampil di kartu kanban. Pemilik menyiapkan Remotion sekali dari halaman Agent.

**Architecture:**
- **Template Remotion** milik OpenACE ditanam di binary (`internal/render/template/`, tanpa `node_modules`). Saat start, template ditulis ke `<home>/remotion-template/`. Pemilik menekan "Siapkan Remotion" untuk menjalankan `npm ci` dan mengunduh Chrome Headless Shell di sana, sekali saja.
- **Per produksi:** folder `remotion/` berisi salinan `src/` dan file konfigurasi template, ditambah symlink `node_modules` ke template bersama. Dibuat saat produksi dibuat kalau team-nya punya peran dengan skill `remotion-composition`.
- **Komposisi berbasis data:** Composer cukup mengisi `remotion/src/data/video.json` atau `carousel.json`. Kode React boleh diubah untuk kebutuhan khusus.
- **Media:** sebelum render, server menyalin media produksi (`design/`, `audio/`, `assets/`, `slides/`) ke `remotion/public/`, jadi komposisi memakai `staticFile("design/x.png")`.
- **Render** dijalankan server, bukan agent: `node <template>/scripts/render.mjs '<json>'` memakai `@remotion/bundler` + `@remotion/renderer` dan mencetak progres sebagai baris JSON. Server meneruskan progres sebagai event `taskProgress`. Metadata dan frame dari MP4 diambil dengan ffprobe/ffmpeg yang dibundel Remotion (`remotion ffprobe`, `remotion ffmpeg`).
- **Paket baru:** `internal/render` (template, setup, runner, lembar kontak).

**Tech Stack:**
- Go 1.27 tanpa dependensi Go baru (`embed`, `os/exec`, `image/png`, `image/draw`).
- Template: Node ≥ 18, `remotion`, `@remotion/cli`, `@remotion/bundler`, `@remotion/renderer`, `@remotion/captions` semuanya `4.0.545`, `react`/`react-dom` `19.3.1`, `typescript` `7.0.2`, `@types/react` `19.3.0` (versi persis, sama dengan spike Plan 1).
- React 19 + Vite + TS yang sudah ada untuk UI.

**Spec:** `docs/superpowers/specs/2026-11-21-openace-design.md` (§6.3 Composer, §6.4 skill `remotion-composition` dan `openace render`, §6.5 team, §6.6 kartu dan folder kerja, §6.7, §6.11 halaman Agent), milestone 4. Temuan spike: `spikes/remotion/FINDINGS.md`.

**Base:** branch `feat/render` dari `main` (877b82f, sesudah PR #3).

## Global Constraints

- Semua aturan Plan 1–3 tetap berlaku: loopback, validasi Host, CrossOriginProtection, JSON camelCase, teks UI dan error dalam Bahasa Indonesia, path agent lewat `store.SafeJoin`, kunci tidak pernah sampai ke agent, panggilan alat lepas dari pembatalan request (`detachedToolContext`) dan dibuang kalau tugasnya dihentikan atau diulang (`toolStillCurrent`), output alat didaftarkan otomatis sebagai artefak.
- **Izin render** (403 `peran ini tidak boleh memakai render`):

  | Perintah | Skill yang disyaratkan |
  |---|---|
  | `render video`, `render still` | `remotion-composition` |
  | `render frames` | salah satu dari `remotion-composition`, `review-rubric` |

- **Waktu tunggu:** `render video` 900 detik, `render still` 120 detik, `render frames` 180 detik. Lewat batas → 504 `alat kehabisan waktu`.
- **Satu render sekaligus** di seluruh server. Panggilan berikutnya menunggu giliran (waktu tunggu antre ikut dihitung dalam batas waktunya).
- **Remotion belum siap** → 400 `Remotion belum disiapkan; tekan "Siapkan Remotion" di halaman Agent`. Node tidak ada atau versi < 18 → status `node` kosong dan setup ditolak 400 `Node.js 18 atau lebih baru dibutuhkan`.
- **Lokasi:** template bersama di `<home>/remotion-template/`. Per produksi di `productions/<id>/remotion/` (sudah dibuat kosong oleh Plan 2).
- **Template tertanam** hanya file sumber: `package.json`, `package-lock.json`, `tsconfig.json`, `remotion.config.ts`, `src/**`, `scripts/**`. `node_modules` tidak pernah ditanam (pola `//go:embed` eksplisit, bukan `all:`).
- **Pembaruan template:** file template di `<home>/remotion-template/` ditimpa saat hash isi tertanam berubah (disimpan di `.openace-version`). Kalau hash `package-lock.json` berubah, status jadi `outdated` sampai setup diulang. Salinan di produksi **tidak pernah** ditimpa.
- **Output:** `render video` → `.mp4` (default `renders/video.mp4`). `render still` → `.png`. `render frames` → `.png` (default `renders/contact.png`). Ekstensi lain → 400.
- **Artefak otomatis:** origin `tool:render`.
- **Media yang disalin ke `public/`:** file biasa (bukan symlink) di `design/`, `audio/`, `assets/`, `slides/` dengan ekstensi `png jpg jpeg webp gif svg mp3 wav m4a aac ogg mp4 webm mov json ttf otf woff woff2`, maksimal 200 MiB per file. Disalin hanya kalau ukuran atau waktu ubahnya berbeda. File lama di `public/` tidak dihapus.
- **Env proses render:** tanpa variabel `OPENACE_*`. Proses dijalankan di grup proses sendiri dan seluruh grup dibunuh saat batas waktu atau server mati.
- **Protokol `render.mjs`:** satu argumen JSON.

  ```json
  {"mode":"video|still|stills","entry":"<abs>/src/index.ts","publicDir":"<abs>/public",
   "composition":"Main","out":"<abs file>","outDir":"<abs dir, khusus stills>",
   "frame":0,"frames":[0,45,90],"scale":0.25,"inputProps":{}}
  ```

  stdout satu objek JSON per baris:
  - `{"type":"progress","stage":"bundling|rendering|encoding","progress":0.42}`;
  - terakhir `{"type":"done","durationInFrames":900,"fps":30,"width":1080,"height":1920,"files":["<abs>"...]}`;
  - atau `{"type":"error","message":"..."}` dengan exit code 1.

  `stills` menulis `frame-<n>.png` di `outDir` dengan skala `scale`.
- **Data komposisi** (`remotion/src/data/`):
  - `video.json`: `{"audio":"audio/narration.mp3"|null,"alignment":"audio/alignment.json"|null,"transitionSeconds":0.4,"captions":{"enabled":true,"combineMs":1200},"scenes":[{"image":"design/a.png","seconds":4.5,"motion":"zoom-in|zoom-out|pan-left|pan-right|none","text":"teks layar opsional"}]}`. Durasi = jumlah `seconds` semua adegan, minimal 1 detik.
  - `carousel.json`: `{"background":"#111111","foreground":"#ffffff","accent":"#ffcc00","font":"Poppins, sans-serif","slides":[{"image":"design/s1.png"|null,"title":"…","body":"…"}]}`.
  - Alignment memakai format Plan 3: `{"words":[{"text","start","end"}],"characters":…}` (detik).
- **Komposisi template:** `Main` 1080×1920 @30fps; `Slide` 1080×1350 dan `SlideSquare` 1080×1080, 1 frame, `inputProps.index` memilih slide (default 0).
- **Safe zone subtitle 9:16:** teks subtitle dan teks layar berada di antara 250 px dari atas dan 420 px dari bawah, dengan margin kiri-kanan 80 px.
- **Progres ke kartu:** event `taskProgress` `{taskId, tool:"render", stage, percent}` (0–100, bulat), paling sering sekali per 500 ms per tugas, ditambah event terakhir `percent:100`. Tidak disimpan di DB.
- **Peran Composer** (bawaan baru): skill `remotion-composition`, `platform-specs`; output `renders/*.mp4`. Peran Composer lama yang belum diubah pemilik diperbarui saat start.
- **Output per tahap:** `Stage.outputs` opsional. Kalau diisi, menggantikan output peran untuk tahap itu (cek selesai, daftar input tahap sesudahnya, dan prompt).
- **Team bawaan baru** (tanpa Reviewer dan Publisher; keduanya ditambahkan Plan 6 dan 7):
  - `explainer-pendek` "Explainer Pendek", video: research → script → (design ‖ narration) → compose.
  - `cerita-pendek` "Cerita Pendek", video: script → design → narration → compose.
  - `carousel` "Carousel", carousel: research → script → design → compose, dengan `outputs: ["slides/*.png"]` di tahap compose.

## Review Focus

1. **Render menggantung atau menumpuk.** Remotion yang macet harus dibunuh beserta Chrome-nya saat batas waktu, dan dua render bersamaan harus antre, bukan jalan berbarengan. Diuji di Task 2 (`TestRunKillsProcessGroupOnTimeout`) dan Task 3 (`TestRenderRunsOneAtATime`).
2. **Path dan symlink di media.** Symlink di `design/` yang menunjuk keluar produksi tidak boleh tersalin ke `public/`, dan `--out` di luar produksi atau dengan ekstensi salah ditolak. Diuji di Task 2 (`TestSyncPublicSkipsSymlinks`) dan Task 3 (`TestRenderRejectsBadOut`).
3. **Editan Composer tertimpa.** Restart server atau pembaruan template tidak boleh menimpa `productions/<id>/remotion/src`. Diuji di Task 2 (`TestPrepareProductionKeepsEdits`).
4. **Remotion belum disiapkan atau setup gagal di tengah.** Render ditolak dengan pesan yang menunjuk ke halaman Agent, dan status setup yang gagal tetap bisa diulang. Diuji di Task 2 (`TestStatusAfterFailedSetup`) dan Task 3 (`TestRenderNotReady`).
5. **Instalasi lama.** Database Plan 3 punya peran Composer lama (tanpa `remotion-composition`) dan tanpa team baru. Setelah start, Composer yang belum diubah pemilik mendapat skill baru, team baru ditambahkan, dan editan pemilik tetap. Diuji di Task 5 (`TestUpgradeBuiltinComposer`).

---

### Task 1: Template Remotion dan `render.mjs`

**Files:**
- Create: `internal/render/template/package.json` (nama `openace-remotion-template`, `"private": true`, `"type": "module"`, versi persis dari Tech Stack, script `"check": "tsc --noEmit"`), `package-lock.json` (hasil `npm install`), `tsconfig.json`, `remotion.config.ts`, `src/index.ts`, `src/Root.tsx`, `src/Main.tsx`, `src/Slide.tsx`, `src/components/Scene.tsx`, `src/components/Captions.tsx`, `src/data/video.json`, `src/data/carousel.json`, `src/types.ts`, `scripts/render.mjs`
- Create: `internal/render/template/testdata/` berisi media contoh kecil (2 PNG 1080×1920 buatan skrip, 1 WAV dari `say`, `alignment.json`), dan `internal/render/template/FINDINGS.md`
- Modify: `.gitignore` (tambah `/internal/render/template/node_modules/` dan `/internal/render/template/out/`)

**Interfaces:**
- Produces: protokol `render.mjs` dan skema data di Global Constraints. Task 2 memanggilnya, Task 5 menjelaskannya di skill.

- [ ] **Step 1:** Di `internal/render/template/`, buat `package.json` lalu jalankan `npm install` (sekali, dengan izin pemilik) untuk menghasilkan `package-lock.json`.
- [ ] **Step 2:** Tulis komposisi:
  - `Main` memakai `calculateMetadata` untuk durasi dari `video.json`, `<Sequence>` per adegan dengan `<Img src={staticFile(scene.image)}>` dan gerak sesuai `motion` (skala 1→1,12 untuk zoom-in, kebalikannya untuk zoom-out, geser ±6% untuk pan), crossfade `transitionSeconds` antar adegan, `<Audio>` kalau `audio` tidak null, teks layar adegan, dan subtitle.
  - `Captions` membaca alignment lewat `fetch(staticFile(...))` di `calculateMetadata`, mengubah `words` jadi caption `@remotion/captions` (`createTikTokStyleCaptions` dengan `combineTokensWithinMilliseconds` dari `captions.combineMs`), dan menyorot kata yang sedang diucapkan. Posisi di dalam safe zone.
  - `Slide`/`SlideSquare` menampilkan gambar (kalau ada), judul, dan isi slide `index` dari `carousel.json`, dengan warna dan font dari tema.
- [ ] **Step 3:** Tulis `scripts/render.mjs` sesuai protokol: `bundle({entryPoint, publicDir})`, `selectComposition({serveUrl, id, inputProps})`, lalu `renderMedia` (codec `h264`, audio `aac`, `onProgress` → baris progres; `stage` dari `stitchStage`) atau `renderStill` (`frame`, `scale`). Semua kesalahan ditangkap jadi baris `error` dan exit 1.
- [ ] **Step 4:** Jalankan `npm run check`. Expected: lolos tanpa error.
- [ ] **Step 5:** Uji nyata dengan media `testdata/` (salin ke folder `out/run/public/`): `node scripts/render.mjs` mode `video`, `still` (`Slide` index 1), dan `stills` (frame 0, 45). Expected: MP4 h264 + aac 1080×1920 (cek dengan `npx remotion ffprobe`), PNG 1080×1350, dua PNG 270×480, baris progres naik sampai `done`.
- [ ] **Step 6:** Uji symlink: salin `src/`, `package.json`, `tsconfig.json`, `remotion.config.ts` ke folder lain, buat `node_modules` sebagai symlink ke `node_modules` template, lalu render `video` dengan `entry` di folder itu dan `cwd` di folder template. Expected: berhasil. Catat hasilnya, waktu render, dan lokasi Chrome di `FINDINGS.md`. Kalau symlink gagal, berhenti dan laporkan (BLOCKED) dengan pesan errornya.
- [ ] **Step 7:** Commit `feat: OpenACE Remotion template and render script`.

### Task 2: Paket `internal/render`

**Files:**
- Create: `internal/render/embed.go`, `template.go`, `setup.go`, `runner.go`, `media.go`, `contact.go`, dan tesnya `render_test.go`, `contact_test.go`
- Test fixture: skrip `node` palsu (shell) di tes yang mencetak baris JSON dan menulis file output

**Interfaces:**
- Consumes: file template dari Task 1 (lewat `//go:embed` eksplisit). Sementara Task 1 belum masuk, pakai file template minimal di branch sendiri; controller menggabungkannya.
- Produces:
  - `type Manager struct { Home string; NodeBin string /* "" = cari "node" di PATH */ }`
  - `func (m *Manager) Install() error`: tulis atau perbarui `<home>/remotion-template/` sesuai hash.
  - `func (m *Manager) Status(ctx context.Context) Status` dengan `type Status struct { Node string; State string /* absent|installing|ready|failed|outdated */; Log []string /* 200 baris terakhir */ }`.
  - `func (m *Manager) Setup(ctx context.Context) error`: hanya satu berjalan (yang kedua → `ErrSetupRunning`). Menjalankan `npm ci --no-audit --no-fund` lalu `npx remotion browser ensure` di folder template, mencatat log, dan menandai siap (`.openace-lock` berisi hash lock) kalau keduanya sukses.
  - `func (m *Manager) Ready() error`: nil, atau `ErrNotReady`.
  - `func (m *Manager) PrepareProduction(prodDir string) error`: isi `remotion/` kalau `remotion/src` belum ada, dan pastikan symlink `node_modules`.
  - `func SyncPublic(prodDir string) error`: aturan media dari Global Constraints.
  - `type Request struct { Mode, Composition string; Out, OutDir string; Frame int; Frames []int; Scale float64; InputProps json.RawMessage }`
  - `type Progress struct { Stage string; Percent int }`
  - `type Result struct { DurationInFrames, FPS, Width, Height int; Files []string }`
  - `func (m *Manager) Run(ctx context.Context, prodDir string, req Request, onProgress func(Progress)) (Result, error)`: render lewat `render.mjs` (cwd folder template, entry `remotion/src/index.ts` produksi, publicDir `remotion/public`).
  - `type Probe struct { Seconds float64; Width, Height int; FPS float64; VideoCodec, AudioCodec string }`
  - `func (m *Manager) Probe(ctx context.Context, file string) (Probe, error)` lewat `node_modules/.bin/remotion ffprobe -v error -print_format json -show_streams -show_format`.
  - `func (m *Manager) VideoFrames(ctx context.Context, file string, at []float64, dir string) ([]string, error)` lewat `remotion ffmpeg -ss <t> -i <file> -frames:v 1 -vf scale=270:-2 -y <dir>/frame-<i>.png`.
  - `func ContactSheet(pngs []string, cols int) ([]byte, error)`: grid PNG, jarak 8 px, latar `#111111`, kolom = `min(len, cols)`.
  - Error: `ErrNotReady`, `ErrSetupRunning`, `ErrNoNode`, dan `RenderError{Msg}` (pesan dari baris `error` atau 20 baris stderr terakhir).

- [ ] Tes gagal:
  - `TestInstallWritesAndUpdates`: file tertulis, `.openace-version` ada, panggilan kedua tidak menulis ulang, hash berbeda menimpa `src/` template.
  - `TestStatusStates`: absent → ready (dengan penanda palsu) → outdated (hash lock berubah).
  - `TestStatusAfterFailedSetup`: `npm` palsu exit 1 → `failed` dengan log, lalu `Setup` lagi boleh.
  - `TestSetupSingleFlight`.
  - `TestPrepareProductionKeepsEdits`: `remotion/src/Main.tsx` yang sudah diubah tetap sama setelah `PrepareProduction` dan `Install` dengan hash baru, dan symlink `node_modules` dibuat ulang kalau hilang.
  - `TestSyncPublicSkipsSymlinks`: symlink dan ekstensi lain tidak tersalin, file yang sama tidak disalin ulang.
  - `TestRunParsesProgress`: node palsu → `onProgress` menerima persen naik, `Result` dari baris `done`, env tanpa `OPENACE_`.
  - `TestRunError`: baris `error` → `RenderError` dengan pesannya.
  - `TestRunKillsProcessGroupOnTimeout`: node palsu yang menjalankan anak `sleep` → context habis → proses anak juga mati.
  - `TestContactSheet`: 3 PNG 10×20, `cols` 2 → PNG 28×56.
- [ ] Jalankan `go test ./internal/render/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: render package for the Remotion template, setup and runs`.

### Task 3: Server — alat render, setup, dan progres

**Files:**
- Create: `internal/server/tools_render.go`, `internal/server/render_api.go`, `internal/server/tools_render_test.go`
- Modify: `internal/server/server.go` (Config `Render *render.Manager` di akhir Config), `internal/server/productions.go` (Prepare juga memanggil `PrepareProduction` kalau team punya peran ber-skill `remotion-composition`), `internal/server/events.go` bila perlu, `cmd/openace/main.go` (buat Manager, `Install()` saat start)

**Interfaces:**
- Consumes: `render.Manager` (Task 2), `agentToolTask`, `detachedToolContext`, `toolStillCurrent`, `outputFile`, `recordArtifact`, registri `agentTools`/`apiRoutes`.
- Produces (aksi agent, body `{session, token, task}` + field):

  | Aksi | Field | Respons |
  |---|---|---|
  | `render-video` | `composition` (default `Main`), `out` (default `renders/video.mp4`), `props` (JSON objek, ≤ 64 KiB) | `{out, seconds, width, height, fps}` dari `Probe` |
  | `render-still` | `composition` (wajib), `out` (wajib), `frame` (default 0), `props` | `{out, width, height}` |
  | `render-frames` | `in` (MP4 di produksi) **atau** `composition` (default `Main`), `at` (detik, array) **atau** `count` (default 6, maks 12), `out` (default `renders/contact.png`) | `{out, at: [detik...]}` |

  - `render-frames` dengan `in`: `at` dari `count` dibagi rata di dalam durasi hasil `Probe`, lalu `VideoFrames`. Dengan `composition`: frame = `round(detik × fps)` lewat mode `stills` (skala 0,25).
  - API pemilik: `GET /api/remotion` → `{node, state, log}`; `POST /api/remotion/setup` → 202 (setup berjalan di latar dengan context server), 409 kalau sedang berjalan, 400 kalau Node tidak ada.
  - Event `taskProgress` sesuai Global Constraints.

- [ ] Tes gagal (pakai Manager dengan node palsu dan folder template palsu yang ditandai siap):
  - `TestRenderVideoWritesArtifact`: MP4 palsu tertulis, artefak `tool:render`, respons berisi `seconds` dari probe palsu, event `taskProgress` sampai 100.
  - `TestRenderRequiresSkill`: Scriptwriter → 403, tidak ada proses dijalankan.
  - `TestFramesAllowedForReviewer`.
  - `TestRenderRejectsBadOut`: `../x.mp4`, `renders/x.mov`, dan `renders/x.mp4` untuk `render-still` → 400.
  - `TestRenderNotReady` → 400 dengan pesan halaman Agent.
  - `TestRenderRunsOneAtATime`: dua panggilan bersamaan, node palsu mencatat waktu mulai/selesai → tidak tumpang tindih.
  - `TestRenderDroppedWhenStoppedMidCall`: Hentikan saat render berjalan → 409, tidak ada artefak.
  - `TestProductionGetsRemotionFolder`: team dengan Composer → `remotion/src/index.ts` dan symlink `node_modules` ada. Team tanpa Composer → `remotion/` tetap kosong.
  - `TestRemotionSetupAPI`: status, 202, 409 saat berjalan.
- [ ] Jalankan `go test ./internal/server/`. Expected: FAIL.
- [ ] Implementasikan. Render memanggil `SyncPublic` dulu. Semaphore satu slot dengan context. Batas waktu dimulai sebelum menunggu giliran.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: openace render video, still and frames with card progress`.

### Task 4: Agent CLI `openace render`

**Files:**
- Modify: `internal/agentcli/agentcli.go`, `internal/agentcli/agentcli_test.go`

**Interfaces:**
- Produces:
  - `openace render video [--composition Main] [--out renders/video.mp4] [--props '<json>']` → aksi `render-video`, mencetak `out` lalu `seconds` (dipisah TAB).
  - `openace render still --composition Slide --out slides/01.png [--frame 0] [--props '<json>']` → `render-still`, mencetak `out`.
  - `openace render frames [--in renders/video.mp4 | --composition Main] [--at 1,5.5,10 | --count 6] [--out renders/contact.png]` → `render-frames`, mencetak `out`.
  - `--props` harus JSON objek yang valid (dicek di CLI, exit 2). `--in` dan `--composition` saling eksklusif, begitu juga `--at` dan `--count`.
  - Waktu tunggu socket `render` 16 menit.

- [ ] Tes gagal: `TestRenderVideoRequest`, `TestRenderStillNeedsCompositionAndOut`, `TestRenderFramesExclusiveFlags`, `TestRenderPropsMustBeObject`, `TestRenderWaitsLong`.
- [ ] Jalankan `go test ./internal/agentcli/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: openace render agent command`.

### Task 5: Skill, Composer, output per tahap, dan team baru

**Files:**
- Create: `internal/skills/builtin/remotion-composition/SKILL.md` (40–90 baris, Bahasa Indonesia)
- Modify: `internal/catalog/roles.go` (Composer), `internal/catalog/teams.go` (`Stage.Outputs`, team baru, `Validate` menolak pola output kosong atau absolut atau berisi `..`), `internal/catalog/library.go` (upgrade peran bawaan yang belum diubah), `internal/catalog/prompt.go` (output tahap dan catatan alat render yang lama), `internal/pipeline/engine.go` (pakai output tahap), `cmd/openace/main.go` (panggil upgrade), tes terkait
- Modify: `web/src/flow.ts` atau `Teams.tsx` hanya supaya `outputs` tahap tidak hilang saat team disimpan

**Interfaces:**
- Produces:
  - `Stage{ID, Role string; After []string; Outputs []string \`json:"outputs,omitempty"\`}`.
  - `func (l *Library) UpgradeBuiltinRoles(ctx context.Context) error`: peran bawaan yang tersimpan dan masih persis sama dengan versi lama di daftar `oldBuiltinRoles` diganti dengan versi sekarang.
  - Composer baru: skill `remotion-composition`, `platform-specs`. Instruksinya menyebut `remotion/src/data/video.json`, `openace render video`, cek dengan `openace render frames`, dan output `renders/video.mp4`.
  - Engine: output wajib tugas = `stage.Outputs` kalau tidak kosong, selain itu `role.Outputs`. Sama untuk daftar input tahap sesudahnya dan untuk prompt.
- Isi skill `remotion-composition`:
  - struktur `remotion/`;
  - skema `video.json` dan `carousel.json` (salin dari Global Constraints);
  - memilih gambar per adegan dari `design/style.md` dan storyboard, dan menyamakan `seconds` dengan durasi narasi (lihat `alignment.json`);
  - kapan perlu mengubah kode React, dan bahwa media harus dirujuk dengan `staticFile("<path dari root produksi>")`;
  - safe zone;
  - langkah: isi data → `openace render frames --composition Main --count 6` → periksa lembar kontak → `openace render video` → `openace render frames --in renders/video.mp4` → lapor;
  - carousel: `openace render still --composition Slide --props '{"index":N}' --out slides/NN.png` per slide (`SlideSquare` untuk 1:1);
  - render bisa makan beberapa menit: pakai timeout Bash 660000 ms dan periksa `openace artifact list` sebelum mengulang.

- [ ] Tes gagal:
  - `TestStageOutputsOverrideRole`: tugas tahap compose di team `carousel` selesai dengan `slides/01.png` tanpa MP4.
  - `TestStageOutputsFeedNextInputs`.
  - `TestValidateRejectsBadStageOutputs`.
  - `TestUpgradeBuiltinComposer`: Composer versi Plan 3 diganti, Composer yang diedit pemilik dibiarkan, team baru ditambahkan oleh `Seed`.
  - `TestBuiltinTeamsValid` diperluas untuk tiga team baru.
  - Tes skill bawaan: `remotion-composition` ada dan frontmatter-nya valid.
  - Tes web: stage dengan `outputs` tetap membawa `outputs` setelah diedit dan disimpan.
- [ ] Jalankan `go test ./internal/catalog/ ./internal/pipeline/ ./internal/skills/` dan `npx vitest run`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...` dan `npx vitest run`. Expected: PASS.
- [ ] Commit `feat: remotion-composition skill, stage outputs and render teams`.

### Task 6: UI — Remotion di halaman Agent dan progres di kartu

**Files:**
- Modify: `web/src/pages/Agents.tsx` (bagian "Remotion"), `web/src/api.ts`, `web/src/useEvents.ts`, `web/src/board.ts`, `web/src/pages/Board.tsx` dan/atau `web/src/components/TaskPanel.tsx`, `web/src/styles.css`, tes `web/src/*.test.ts`

**Interfaces:**
- Consumes: `GET /api/remotion`, `POST /api/remotion/setup`, event `taskProgress` (bentuk di Task 3).
- Produces:
  - Bagian "Remotion" di halaman Agent: versi Node (atau "Node.js tidak ditemukan"), status (`Belum disiapkan`, `Sedang disiapkan…`, `Siap`, `Gagal`, `Perlu disiapkan ulang`), tombol "Siapkan Remotion" (atau "Siapkan ulang"), dan kotak log yang diperbarui tiap 2 detik selama `installing`. Teks kecil: "Mengunduh paket Remotion (~200 MB) dan Chrome Headless Shell (~140 MB) ke folder OpenACE."
  - Progres render: kartu Dikerjakan dan panel kartu menampilkan bilah progres dengan label tahap (`Menyiapkan`, `Merender`, `Encode`) dan persen. Progres hilang saat status tugas berubah atau `percent` 100.
  - Fungsi murni `progressLabel(stage: string, percent: number): string` di `board.ts` dan reducer progres yang dites.

- [ ] Tes gagal: `progressLabel`, reducer progres (update, hapus saat 100, hapus saat status tugas berubah), dan `remotionStateLabel`.
- [ ] Jalankan `npx vitest run`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `npx vitest run`, `npx tsc --noEmit`, `npm run build`. Expected: PASS. Pulihkan `web/dist/.gitkeep`.
- [ ] Commit `feat: Remotion setup on the Agent page and render progress on cards`.

### Task 7: README dan E2E (controller)

- [ ] README: bagian "Render (Remotion)" (setup, perintah, data komposisi, team baru, batas waktu, satu render sekaligus), hapus butir sisa pekerjaan yang sudah beres, dan tambah "Hasil verifikasi E2E Plan 4".
- [ ] E2E langsung: siapkan Remotion dari halaman Agent, buat produksi "Explainer Pendek", lalu Composer merender MP4 dengan narasi dan subtitle. Cek progres di kartu, pratinjau video, dan lembar kontak. Satu produksi "Carousel" merender slide PNG.
- [ ] Commit `docs: Plan 4 render and E2E results`.

## Urutan dan paralel

- **Gelombang A** (paralel, worktree terpisah): Task 1, Task 2 (dengan template minimal sementara), Task 4, Task 5, Task 6.
- **Gelombang B:** Task 3 setelah Task 1 dan 2 digabung.
- **Lalu:** review akhir seluruh branch dan Task 7.

## Di luar cakupan
- Uji di Linux. Belum ada mesin Linux; dicatat di sisa pekerjaan.
- Reviewer dan Publisher di team baru (Plan 6, 7).
- Musik latar dan sfx (bisa lewat kode komposisi, belum ada di data).
