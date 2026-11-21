# OpenACE Peran, Skill, Team, Aset — Rencana Implementasi (Plan 3 dari 7)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Pemilik bisa:
- mengatur peran, skill, dan team (alur + pemetaan peran → profil) dari UI;
- menyimpan kunci tool provider dengan aman;
- memakai perpustakaan aset.

Agent bisa:
- membaca skill perannya;
- membuat narasi (`openace tts`) dan gambar (`openace image`, lewat API Gemini atau CLI Codex);
- memakai serta menyimpan aset (`openace asset`).

Semua itu tanpa agent pernah melihat kunci.

**Architecture:**
- **Data:**
  - Peran dan team pindah dari data statis (`internal/catalog`) ke SQLite, diisi dari katalog saat pertama jalan.
  - Skill adalah folder di `<home>/skills/`. Skill bawaan ditanam di binary.
- **Paket baru:**
  - `internal/secrets`: enkripsi kunci.
  - `internal/skills`: perpustakaan skill.
  - `internal/tools/tts`: ElevenLabs.
  - `internal/tools/image`: mesin gambar API dan CLI.
  - `internal/assets`: file aset dan versinya.
- **Alur perintah alat:** perintah alat agent tetap lewat socket agent (`POST /agent/<aksi>`). Server mengecek token sesi, tugas aktif, dan izin peran, lalu menjalankan alatnya di luar kunci mesin pipeline.

**Tech Stack:**
- Go 1.27 tanpa dependensi baru: `crypto/aes` + `cipher.GCM`, `net/http`, `embed`, `mime/multipart`.
- React 19 + Vite + TS yang sudah ada.

**Spec:** `docs/superpowers/specs/2026-11-21-openace-design.md` (§6.2, §6.3, §6.4, §6.5, §6.11, §6.12, §6.13, §6.14), milestone 3.

**Base:** branch `feat/peran-aset` dibuat dari `feat/produksi`, karena PR #2 belum di-merge. PR-nya ke `feat/produksi`, dan base-nya diganti ke `main` setelah PR #2 masuk.

## Global Constraints

- Semua aturan Plan 1 dan 2 tetap berlaku:
  - loopback, validasi Host, CrossOriginProtection;
  - JSON camelCase, teks UI dan error dalam Bahasa Indonesia;
  - status dan kolom tugas, serta aturan selesai.
- **Kunci tool provider:**
  - Disimpan terenkripsi AES-256-GCM di tabel `credentials`. Kunci enkripsinya ada di `<home>/secret.key`: 32 byte acak, mode 0600, dibuat saat pertama dipakai.
  - Kunci tidak pernah ditaruh di env agent, file produksi, prompt, log, respons API, atau event. API hanya mengembalikan `{provider, set, updatedAt}`.
  - Provider: `gemini`, `elevenlabs`, `openai`. `openai` sudah disimpan, tetapi adapternya belum ada.
- **Izin alat per peran** (spec §6.12). Server menolak dengan 403 `peran ini tidak boleh memakai <alat>` kalau peran tugas pemanggil tidak punya skill yang disyaratkan:

  | Alat | Skill yang disyaratkan |
  |---|---|
  | `tts` | `narration-tts` |
  | `image` | salah satu dari `character-sheet`, `visual-style`, `carousel-design` |
  | `asset save` | salah satu dari `character-sheet`, `visual-style` |

  `skill show/path`, `asset list/search/show/use`, `tts voices`, dan `image engines` boleh dipakai semua peran.
- **Path dari agent:** selalu relatif ke folder produksi lewat `store.SafeJoin`. File input harus file biasa. Output tidak boleh menimpa file di luar folder produksi.
- **Waktu tunggu alat:** TTS 120 detik, gambar API 180 detik, gambar CLI 600 detik. Kalau lewat, respons 504 `alat kehabisan waktu`.
- **Artefak otomatis:** output `tts` (audio dan alignment) dan `image` didaftarkan otomatis sebagai artefak tugas pemanggil, dengan origin `tool:tts` dan `tool:image:<engine>`. Agent tidak perlu `artifact put` lagi, tetapi boleh.
- **Format skill:**
  - `SKILL.md` berisi frontmatter YAML sederhana dengan `name` dan `description`, mengikuti format Claude. Parser cukup `key: value` di antara dua baris `---`.
  - Nama skill memakai pola `^[a-z0-9][a-z0-9-]{0,62}$`.
- **Skill bawaan Plan 3** (isi 15–60 baris per skill, Bahasa Indonesia, praktis):
  - `research-sources`, `content-blueprint`, `script-short-explainer`, `script-short-story`, `storyboard-format`;
  - `character-sheet`, `visual-style`, `carousel-design`, `narration-tts`, `platform-specs`, `review-rubric`.

  `remotion-composition` menyusul di Plan 4. Skill bawaan disalin ke `<home>/skills/<name>/` hanya kalau foldernya belum ada, jadi editan pemilik tidak pernah ditimpa. Tombol "Kembalikan ke bawaan" menimpa dengan versi yang tertanam di binary.
- **Peran bawaan:** sembilan peran dari katalog Plan 2. Skill default per peran:

  | Peran | Skill default |
  |---|---|
  | researcher | research-sources |
  | cloner | content-blueprint |
  | scriptwriter | script-short-explainer, script-short-story, storyboard-format, platform-specs |
  | designer | character-sheet, visual-style, carousel-design |
  | narrator | narration-tts |
  | composer | platform-specs |
  | publisher | platform-specs |
  | reviewer | review-rubric |
  | director | (tanpa skill) |

  Peran bisa ditambah, diubah, dan dihapus. Peran yang dipakai team tidak bisa dihapus (409).
- **Team bawaan.** ID team sama dengan ID template lama, supaya produksi Plan 2 tetap terbaca.
  - `riset-naskah`: Riset & Naskah, video. Alur: research → script.
  - `riset-visual-narasi`: Riset, Naskah, Visual & Narasi, video. Alur: research → script → (design ‖ narration). Peran: researcher, scriptwriter, designer, narrator.

  Template lain (Explainer penuh dengan Composer, Carousel, Clone & Reproduce) ditambahkan oleh plan yang membawa alatnya. Pemilik bisa membuatnya sendiri dengan editor team.
- **Pemetaan peran → profil:**
  - Disimpan di team (`roles: {roleId: profileId}`).
  - Form produksi mengisi default dari team, dan pemilik bisa mengubahnya per produksi. Yang disimpan di produksi tetap `Production.Roles`.
  - Profil kosong di team berarti "pilih saat membuat produksi".
- **Mesin gambar:**
  - Tabel `image_engines`: `id, name, kind (api|cli), provider (gemini|openai|""), model, baseUrl, command (template CLI), isDefault`.
  - Bawaan:
    - `gemini` (api, provider gemini, model `gemini-3.1-flash-image-preview`, default);
    - `codex-cli` (cli, template di bawah);
    - `gemini-bridge` (api, provider openai, baseUrl `http://127.0.0.1:20133`, model kosong): server lokal OpenAI-compatible seperti gemini-stealth-bridge yang dijalankan pemilik sendiri. Bukan default.
  - **Provider `openai` (OpenAI-compatible):** `POST {baseUrl}/v1/images/generations` dengan `{model, prompt, size, response_format: "b64_json"}` dan header `Authorization: Bearer <kunci openai>` (dikirim hanya kalau kunci `openai` diisi). baseUrl kosong berarti `https://api.openai.com`. Ambil `data[0].b64_json`. Kalau hanya ada `data[0].url`, unduh hanya bila host dan port-nya sama dengan baseUrl (selain itu 502). Endpoint ini tidak menerima gambar referensi, jadi permintaan dengan `--ref` ditolak 400 `mesin ini tidak mendukung gambar referensi; pakai mesin gemini atau codex-cli`.
  - Model bisa diubah di UI.
  - **Template CLI Codex**, sudah diuji: `codex exec --skip-git-repo-check --ephemeral -s workspace-write -C {dir} {refs_flags} "Buat gambar dengan alat pembuat gambarmu: {prompt}. Ukuran/rasio {size}. Simpan hasilnya sebagai file PNG di {out}. Jawab hanya dengan path file."`
  - Placeholder `{prompt} {size} {out} {dir}`, dan `{refs_flags}` yang diulang `-i <ref>` per referensi.
  - Argumen dipecah dengan aturan kutip shell sederhana dan dijalankan langsung, tanpa shell. Nilai placeholder disisipkan sebagai satu argumen utuh, jadi tidak bisa terjadi injeksi.
  - Setelah perintah selesai, `{out}` harus ada dan berupa PNG/JPEG/WebP yang valid (dicek dari magic bytes). Kalau tidak, 502 `mesin gambar tidak menghasilkan file`.
- **Pemilihan mesin** (spec §6.13): `--engine` di perintah → `Production.ImageEngine` → `team.imageEngines[roleId]` → mesin `isDefault`.
- **Log gambar:** tabel `image_log` berisi `id, productionId, taskId, engineId, model, prompt, refs JSON, size, seed, out, createdAt`.
- **TTS (ElevenLabs):**
  - `POST {base}/v1/text-to-speech/{voice}/with-timestamps` dengan `{text, model_id, output_format: "mp3_44100_128"}`, header `xi-api-key`. Respons: `audio_base64` dan `alignment{characters, character_start_times_seconds, character_end_times_seconds}`.
  - Model default `eleven_multilingual_v2`, bisa diubah di pengaturan `tts.model`.
  - File alignment yang ditulis OpenACE: `{"words":[{"text","start","end"}], "characters": <alignment asli>}`. Kata dibentuk dengan memecah karakter di whitespace.
  - Teks maksimal 5.000 karakter per panggilan (400 kalau lebih).
  - `openace tts voices` memakai `GET {base}/v1/voices` dan mencetak `voice_id<TAB>name<TAB>labels`.
  - Voice default dari pengaturan `tts.voice`. `--voice` boleh kosong kalau default sudah diisi.
- **Pengaturan global:** tabel `settings(key, value)`. Kunci yang dipakai: `tts.voice`, `tts.model`.
- **Aset** (spec §6.14):
  - **Jenis:** `character, location, object, style, logo, audio, voice`.
  - **Status:** `draft, active, archived`.
  - **Origin:** `upload, role, external`.
  - **Penyimpanan:** `<home>/assets/<id>/v<n>/<file...>`, ditambah `<home>/assets/<id>/asset.json` sebagai salinan metadata versi terakhir.
  - **Versi:** mengubah file atau metadata membuat versi baru, dan versi lama tidak pernah diubah.
  - **Produksi mengunci versi:** `asset use` dan aset yang dipilih di form produksi disalin ke `productions/<id>/assets/<assetId>/v<n>/`, lalu dicatat di tabel `production_assets(productionId, assetId, version)`.
  - **`asset save`:** membuat aset `draft` dengan origin `role` dan `sourceProductionId`. Aset jadi `active` saat pemilik menekan "Aktifkan".
  - Draf dari produksi tertentu bisa dihapus sekaligus.
  - **Unggahan:** maksimal 25 MiB per file, gambar/audio saja (dicek dari magic bytes).

## Review Focus

1. **Kunci bocor.** Kunci tidak boleh muncul di respons `/api/credentials`, `/api/events`, log server, env atau file sesi agent, prompt tugas, dan `image_log`. Diuji di Task 1 dan Task 5/6 (`TestKeyNeverInAgentEnv`, `TestCredentialsNeverReturnValue`).
2. **Peran tanpa izin memakai alat.** Scriptwriter yang memanggil `tts`/`image`/`asset save` ditolak 403, dan tidak ada file yang tertulis. Diuji di Task 5, Task 6, dan Task 7.
3. **Template CLI disalahgunakan.** Prompt agent yang berisi tanda kutip, `;`, `$(...)`, atau baris baru tidak boleh mengeksekusi apa pun di luar argumen CLI. Diuji di Task 6 (`TestCLITemplateNoInjection`).
4. **Skill bawaan menimpa editan pemilik.** Restart server tidak boleh mengubah `SKILL.md` yang sudah diedit pemilik. Diuji di Task 2 (`TestSeedKeepsEdits`).
5. **Mengubah team atau aset saat produksi berjalan.** Produksi yang sudah dibuat tidak berubah: tugasnya tetap, dan aset tetap di versi yang dikunci. Diuji di Task 3 (`TestTeamEditDoesNotTouchProductions`) dan Task 7 (`TestUseLocksVersion`).

---

## Peta file

| File | Task |
|---|---|
| `internal/secrets/*`, `internal/store/credentials.go`, `settings.go` (migrasi 3a) | 1 |
| `internal/skills/*` (+ `internal/skills/builtin/<name>/SKILL.md`) | 2 |
| `internal/store/roles.go`, `teams.go` (migrasi 3b), `internal/catalog/library.go`, seed | 3 |
| `internal/pipeline/*`, `internal/catalog/prompt.go`, `internal/server/catalog_api.go` (peran/team/skill API), `productions.go` | 4 |
| `internal/tools/tts/*`, `internal/server/tools_tts.go`, settings API | 5 |
| `internal/tools/image/*`, `internal/store/image.go` (migrasi 3c), `internal/server/tools_image.go`, engines API | 6 |
| `internal/assets/*`, `internal/store/assets.go` (migrasi 3d), `internal/server/assets_api.go`, `tools_asset.go` | 7 |
| `internal/agentcli/*` (skill, tts, image, asset), `cmd/openace/main.go` | 8 |
| `web/src/*`: halaman Peran, Skill, Team, Aset, Agent (kredensial, mesin gambar, suara), form produksi | 9 |
| `README.md` | 10 |

**Migrasi:** tiap task yang menambah tabel menambah satu migrasi di akhir array, dengan urutan merge 1 → 3 → 6 → 7. Ruling: migrasi diberi nomor saat merge oleh controller. Implementer menambah migrasinya di akhir array dan, kalau terjadi konflik, controller menyusunnya ulang tanpa mengubah isinya.

**Gelombang paralel:**
- A: Task 1, 2, 3, 8, 9.
- B: Task 4, 5, 6, 7 (setelah 1, 2, 3).
- C: Task 10.

---

### Task 1: Kunci terenkripsi dan pengaturan

**Files:** Create `internal/secrets/secrets.go`, `internal/store/credentials.go`, `internal/store/settings.go`, and `internal/server/credentials_api.go`. Modify `store.go` (migrasi) and `server.go` (rute). Test: `internal/secrets/secrets_test.go`, `internal/store/credentials_test.go`, `internal/server/credentials_test.go`.

**Interfaces — Produces:**
- `secrets.Open(home string) (*Box, error)`: membaca `<home>/secret.key`. Kalau belum ada, membuatnya (32 byte acak, mode 0600, folder 0700). File dengan mode lebih longgar dari 0600 ditolak dengan error yang jelas.
- `(*Box).Seal(plain []byte) ([]byte, error)` dan `(*Box).Open(sealed []byte) ([]byte, error)`. Formatnya `nonce(12) || ciphertext`.
- Store:
  - `PutCredential(ctx, provider string, sealed []byte) error`
  - `GetCredential(ctx, provider) ([]byte, time.Time, error)`, mengembalikan ErrNotFound kalau tidak ada
  - `DeleteCredential`
  - `ListCredentials(ctx) ([]CredentialInfo{Provider string; UpdatedAt time.Time}, error)`
  - `GetSetting(ctx, key) (string, error)` (kosong kalau tidak ada) dan `PutSetting(ctx, key, value) error`
- `Config.Secrets *secrets.Box`.
- `Server.Credential(ctx, provider) (string, error)` untuk dipakai alat. Mengembalikan `ErrNoCredential` dengan pesan `kunci <provider> belum diisi di halaman Agent`.
- Rute API:

  | Rute | Respons |
  |---|---|
  | `GET /api/credentials` | `[{provider, set, updatedAt}]` untuk ketiga provider |
  | `PUT /api/credentials/{provider}` | body `{value}`, 204. Provider tidak dikenal atau value kosong → 400 |
  | `DELETE /api/credentials/{provider}` | 204 |
  | `GET /api/settings` | `{key: value}` |
  | `PUT /api/settings` | body `{key: value}`, hanya kunci yang dikenal, 204 |

- `serve` membuka Box dari home.

- [ ] Tes gagal:
  - `TestSealOpenRoundTrip`;
  - `TestKeyFileCreated0600`;
  - `TestLooseKeyFileRejected`;
  - `TestTamperedCiphertextFails`;
  - `TestCredentialsNeverReturnValue`: value tidak muncul di body GET, maupun di event yang dikirim;
  - `TestUnknownProvider400`;
  - `TestSettingsRoundTrip`.
- [ ] Jalankan `go test ./internal/secrets/ ./internal/store/ ./internal/server/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: encrypted tool credentials and settings`.

---

### Task 2: Perpustakaan skill

**Files:** Create `internal/skills/skills.go`, `internal/skills/builtin.go` (`//go:embed builtin`), and `internal/skills/builtin/<11 skill>/SKILL.md`. Test: `internal/skills/skills_test.go`.

**Interfaces — Produces:**
- `type Skill struct { Name, Description, Dir string; Builtin bool /* ada versi tertanam */ ; Edited bool /* beda dari versi tertanam */ }`
- `skills.Open(root string) (*Library, error)`: root = `<home>/skills`. Membuat root, lalu menyalin skill bawaan yang foldernya belum ada.
- `(*Library).List() ([]Skill, error)`: urut nama, skill dengan SKILL.md rusak dilewati.
- `Get(name) (Skill, string /* isi SKILL.md */, error)`
- `Put(name, content string) error`: validasi nama dan frontmatter (`name` harus sama dengan nama folder, `description` tidak kosong). Error validasi bertipe `ErrInvalid`.
- `Import(srcDir string) (Skill, error)`:
  - menyalin folder skill berformat Claude (punya `SKILL.md`), tanpa symlink, maksimal 200 file dan 20 MiB;
  - nama diambil dari frontmatter;
  - ditolak kalau sudah ada (`ErrExists`).
- `Delete(name) error`: skill bawaan tidak boleh dihapus (`ErrBuiltin`), hanya bisa di-reset.
- `Reset(name) error`: menimpa dengan versi tertanam.
- `Path(name) (string, error)`
- `ValidName(name) bool`
- Isi skill bawaan memakai daftar 11 skill di Global Constraints. Tiap skill memuat:
  - frontmatter `name` dan `description` (satu kalimat, kapan dipakai);
  - langkah kerja;
  - format output yang dicocokkan dengan output peran: `research/research.md`, `script/script.md`, `script/storyboard.json` (skema adegan: `id, durationSec, narration, onScreenText, visual`), `design/style.md`, `audio/*.mp3`, `audio/alignment.json`;
  - perintah `openace` yang relevan (`tts`, `image`, `asset search/use/save`) dengan contoh persis;
  - `character-sheet` dan `visual-style` mewajibkan `"$OPENACE_BIN" asset search` sebelum membuat aset baru, dan `asset save` setelahnya.

- [ ] Tes gagal:
  - `TestSeedCopiesBuiltins`;
  - `TestSeedKeepsEdits`: Put isi baru, Open lagi, isi tetap;
  - `TestPutValidates` (nama salah, frontmatter salah, `name` tidak cocok);
  - `TestImportClaudeSkill`;
  - `TestImportRejectsSymlinkAndDuplicate`;
  - `TestDeleteBuiltinRefused`;
  - `TestResetRestoresBuiltin`;
  - `TestBuiltinsAllParse`: 11 skill dengan nama dan deskripsi.
- [ ] Jalankan `go test ./internal/skills/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./internal/skills/`. Expected: PASS.
- [ ] Commit `feat: skill library with embedded built-ins`.

---

### Task 3: Peran dan team di store, seed, dan library katalog

**Files:** Create `internal/store/roles.go`, `internal/store/teams.go`, and `internal/catalog/library.go`. Modify `internal/catalog/roles.go` (tambah `Skills`), `templates.go` (tambah team `riset-visual-narasi`), and `store.go` (migrasi: tabel `roles`, `teams`, kolom `productions.image_engine TEXT NOT NULL DEFAULT ''`). Test: `internal/store/roles_test.go`, `internal/catalog/library_test.go`.

**Interfaces — Produces:**
- `catalog.Role` mendapat field baru: `Skills []string`, `DefaultProfileID string`. Data bawaan memakai tabel skill default di Global Constraints.
- `type Team struct { ID, Name, ContentType string; Stages []Stage; Roles map[string]string /* roleID→profileID, boleh kosong */; ImageEngines map[string]string /* roleID→engineID */; Builtin bool }`
- `func (t Team) Validate(roleExists func(string) bool) error`: sama dengan `Template.Validate`, tetapi peran dicek lewat fungsi.
- `catalog.Teams []Team` berisi data bawaan:
  - `riset-naskah` (stage dan nama sama dengan template Plan 2);
  - `riset-visual-narasi`: stages `research(researcher)`, `script(scriptwriter, after research)`, `design(designer, after script)`, `narration(narrator, after script)`.
- `Template`/`Templates` dihapus dan diganti `Team`. Semua pemakai diperbarui.
- Store:
  - `ListRoles`, `GetRole`, `PutRole` (upsert), `DeleteRole`: menyimpan `catalog.Role` sebagai baris dengan kolom JSON.
  - `ListTeams`, `GetTeam`, `PutTeam`, `DeleteTeam`.
  - `RoleInUse(ctx, id) (bool, error)`: dipakai di stage team mana pun.
- `catalog.Library` (`library.go`):
  - `NewLibrary(st *store.Store, skillExists func(string) bool) *Library`
  - `Seed(ctx) error`: memasukkan peran dan team bawaan yang ID-nya belum ada. Tidak pernah menimpa.
  - `Role(ctx, id) (Role, error)`, `Roles(ctx)`
  - `Team(ctx, id) (Team, error)`, `Teams(ctx)`
  - `SaveRole(ctx, Role) error`: validasi ID `^[a-z][a-z0-9-]{0,31}$`, nama tidak kosong, skill harus ada (lewat callback `skillExists`).
  - `DeleteRole`: 409 (`ErrInUse`) kalau dipakai.
  - `SaveTeam`: Validate.
  - `DeleteTeam`.
- `NewLibrary(st, skillExists func(string) bool)`.

- [ ] Tes gagal:
  - `TestSeedInsertsBuiltinsOnce`: ubah peran, Seed lagi, perubahan tetap;
  - `TestSaveRoleValidates`;
  - `TestDeleteRoleInUse`;
  - `TestTeamValidate` (siklus, peran tidak ada);
  - `TestTeamEditDoesNotTouchProductions`: buat produksi lewat engine (fake starter, seperti tes pipeline), ubah stage team, tugas produksi tetap. Tes ini boleh ditulis sebagai test di `internal/pipeline` jika Task 4 belum ada. Untuk Task 3 cukup di level store: produksi lama tetap punya `TemplateID`, dan tugasnya tidak berubah.
- [ ] Jalankan `go test ./internal/store/ ./internal/catalog/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS. Tes pipeline dan server lama tetap lulus setelah `Template` → `Team`.
- [ ] Commit `feat: roles and teams in the store, seeded from the catalog`.

---

### Task 4: Mesin, prompt, dan API untuk peran, team, dan skill

**Files:** Modify `internal/pipeline/engine.go`, `internal/catalog/prompt.go`, `internal/server/productions.go`, `server.go`, and `cmd/openace/main.go`. Create `internal/server/catalog_api.go`. Test: `internal/pipeline/engine_test.go`, `internal/server/catalog_api_test.go`.

**Interfaces — Consumes:** Library (Task 3) and skills.Library (Task 2).

**Interfaces — Produces:**
- `Engine.Library *catalog.Library` (wajib). `NewProduction.TeamID` menggantikan `TemplateID`; `Production.TemplateID` tetap menyimpan ID team.
- `NewProduction.ImageEngine` disimpan ke `Production.ImageEngine`.
- Prompt dan instruksi:
  - Prompt tugas memakai peran dari Library pada saat tugas dimulai.
  - `PromptInput.Skills []SkillRef{Name, Description}` dicantumkan di prompt sebagai daftar skill peran, dengan perintah `"$OPENACE_BIN" skill show <nama>` dan `"$OPENACE_BIN" skill path <nama>`.
  - `ProductionInstructions` menyebut kedua perintah itu juga.
- Endpoint socket agent:
  - `skill-show {name}` → `{content}`;
  - `skill-path {name}` → `{path}`.
  - Keduanya hanya untuk skill milik peran tugas pemanggil (403 kalau bukan).
- Rute HTTP:

  | Rute | Isi |
  |---|---|
  | `GET /api/roles` | `[{id, name, goal, instructions, outputs, skills, defaultProfileId, inUse}]` |
  | `PUT /api/roles/{id}` | body peran; 400 untuk validasi |
  | `DELETE /api/roles/{id}` | 409 kalau dipakai |
  | `GET /api/teams` | `[{id, name, contentType, stages:[{id, role, after}], roles, imageEngines, builtin}]` |
  | `PUT /api/teams/{id}` | |
  | `DELETE /api/teams/{id}` | 409 kalau team bawaan |
  | `GET /api/skills` | `[{name, description, builtin, edited}]` |
  | `GET /api/skills/{name}` | `{name, description, content, builtin, edited}` |
  | `PUT /api/skills/{name}` | body `{content}` |
  | `POST /api/skills/import` | body `{dir}`, path absolut di mesin ini |
  | `POST /api/skills/{name}/reset` | |
  | `DELETE /api/skills/{name}` | |

  - `/api/templates` dihapus.
  - `POST /api/productions` memakai `teamId` (bukan `templateId`), plus `imageEngine` dan `assetIds` (dipakai Task 7; Task 4 mengabaikan `assetIds` dulu).
  - Roles default dari team. Peran yang tidak punya profil, baik di request maupun di team, ditolak 400.
- `serve` membuka skills.Library (`<home>/skills`) dan Library, menjalankan `Seed`, lalu memasang keduanya ke Engine dan Config.

- [ ] Tes gagal:
  - `TestPromptListsRoleSkills`;
  - `TestRoleEditAppliesToNextStart`: ubah instruksi peran, Retry, prompt baru memuat instruksi baru;
  - `TestTeamEditDoesNotTouchProductions` (versi engine);
  - `TestCreateProductionUsesTeamDefaults`;
  - `TestSkillShowOnlyOwnRole`;
  - `TestRolesTeamsSkillsRoutes` (CRUD, 400/409);
  - `TestImportSkillRoute`.
- [ ] Jalankan `go test ./internal/pipeline/ ./internal/server/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: editable roles, teams and skills wired into the pipeline`.

---

### Task 5: `openace tts` (ElevenLabs)

**Files:** Create `internal/tools/tts/elevenlabs.go` and `internal/server/tools_tts.go`. Test: `internal/tools/tts/elevenlabs_test.go`, `internal/server/tools_tts_test.go`.

**Interfaces — Consumes:** `Server.Credential` (Task 1), Library (Task 3, untuk skill peran), dan pengaturan.

**Interfaces — Produces:**
- `tts.Client{BaseURL string /* default https://api.elevenlabs.io */; HTTP *http.Client}`
- `(c *Client) Speak(ctx, key, voice, model, text string) (audio []byte, align Alignment, err error)`
- `(c *Client) Voices(ctx, key) ([]Voice{ID, Name string; Labels map[string]string}, error)`
- `type Alignment struct { Characters []string; Start, End []float64 }`
- `func Words(a Alignment) []Word{Text string; Start, End float64}`
- Error dari ElevenLabs dipetakan ke pesan yang jelas: 401 → `kunci ElevenLabs ditolak`, dan status lain → `ElevenLabs: <status> <detail>`. Kunci tidak boleh muncul di pesan error.
- `Config.TTSBaseURL string` untuk tes.
- Endpoint socket agent:
  - `tts {voice, in, out, alignment}`: membaca file `in` (SafeJoin, file biasa, maksimal 5.000 karakter), menulis `out` (mp3) dan, kalau diisi, `alignment` (JSON format Global Constraints). Folder tujuan dibuat bila perlu. Respons `{out, alignment, seconds}`. Kedua file didaftarkan sebagai artefak.
  - `tts-voices` → `[{id, name, labels}]`.
- `voice` kosong memakai `tts.voice`. Kalau `tts.voice` juga kosong: 400 `voice belum dipilih (isi --voice atau pilih suara default di halaman Agent)`.

- [ ] Tes gagal (pakai server httptest tiruan ElevenLabs):
  - `TestSpeakParsesAudioAndAlignment`;
  - `TestWordsFromCharacters`;
  - `TestKeyRejected401Message` (kunci tidak muncul di pesan);
  - `TestTTSRequiresNarrationSkill` (Scriptwriter → 403, tidak ada file);
  - `TestTTSWritesFilesAndArtifacts`;
  - `TestTTSMissingKey`;
  - `TestTTSPathEscapeRejected`;
  - `TestKeyNeverInAgentEnv`: env dan file sesi tugas tidak memuat kunci.
- [ ] Jalankan `go test ./internal/tools/tts/ ./internal/server/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: openace tts via ElevenLabs with word alignment`.

---

### Task 6: `openace image` (mesin API Gemini dan mesin CLI)

**Files:** Create `internal/tools/image/engine.go`, `gemini.go`, `cli.go`, `internal/store/image.go`, and `internal/server/tools_image.go` (termasuk API mesin). Modify `store.go` (migrasi: `image_engines`, `image_log`) and seed. Test: `internal/tools/image/*_test.go`, `internal/server/tools_image_test.go`.

**Interfaces — Produces:**
- `type Request struct { Prompt string; Refs []string /* path absolut */; Size string /* "1080x1920" */; Out string /* path absolut */; Dir string /* folder produksi */; Model string }`
- `type Result struct { Seed string; Model string }`
- `type Engine interface { Generate(ctx, Request) (Result, error) }`
- `image.Gemini{BaseURL /* https://generativelanguage.googleapis.com */, Key string, HTTP}`:
  - memanggil `POST {base}/v1beta/models/{model}:generateContent`, header `x-goog-api-key`;
  - body: `contents[0].parts` = teks prompt plus `inline_data{mime_type, data(base64)}` per referensi, dan `generationConfig{responseModalities:["IMAGE"], imageConfig{aspectRatio}}`;
  - `aspectRatio` diturunkan dari Size (1080x1920 → "9:16", 1920x1080 → "16:9", 1080x1080 → "1:1", 1080x1350 → "4:5", 1350x1080 → "5:4", selain itu dibulatkan ke rasio terdekat dari daftar itu);
  - mengambil `inlineData` pertama dari kandidat dan menulisnya ke Out;
  - error API dipetakan tanpa membocorkan kunci.
- `image.OpenAI{BaseURL, Key string /* boleh kosong */, HTTP}`: sesuai "Provider `openai`" di Global Constraints.
- `image.CLI{Command string}`:
  - template dipecah dengan aturan kutip shell sederhana;
  - placeholder di dalam sebuah token diganti, dan `{refs_flags}` sebagai token sendiri diperluas jadi `-i <ref>` berulang;
  - dijalankan dengan `exec.CommandContext` tanpa shell, cwd = Dir, env = env proses tanpa variabel `OPENACE_*`;
  - setelah selesai, Out dicek: ada, dan magic bytes PNG/JPEG/WebP.
- Store:
  - `ListImageEngines`, `GetImageEngine`, `PutImageEngine`, `DeleteImageEngine` (mesin default tidak bisa dihapus: 409);
  - `SetDefaultImageEngine`;
  - `AddImageLog`, `ListImageLog(ctx, productionID)`.
- Seed bawaan: `gemini` dan `codex-cli` (Global Constraints). Seed tidak menimpa yang sudah ada.
- Endpoint socket agent:
  - `image {engine, prompt, refs[], size, out}`:
    - default size "1080x1920";
    - pilih mesin (Global Constraints), lalu Generate dengan timeout sesuai jenis;
    - catat `image_log` dan artefak;
    - respons `{out, engine, model}`.
  - `image-engines` → `[{id, name, kind, isDefault}]`.
- Rute HTTP:

  | Rute | Isi |
  |---|---|
  | `GET /api/image-engines` | `[{id, name, kind, provider, model, command, isDefault}]` |
  | `PUT /api/image-engines/{id}` | |
  | `DELETE /api/image-engines/{id}` | |
  | `POST /api/image-engines/{id}/default` | |
  | `GET /api/productions/{id}/images` | log gambar |

- `Config.GeminiBaseURL string` untuk tes.

- [ ] Tes gagal:
  - `TestGeminiRequestShape`: ref jadi inline_data, aspectRatio 9:16, header kunci;
  - `TestGeminiWritesImage`;
  - `TestAspectRatioFromSize`;
  - `TestCLITemplateExpandsRefs`;
  - `TestCLITemplateNoInjection`: prompt `a"; touch /tmp/x; echo "` tidak membuat file, dan diteruskan sebagai satu argumen ke script tiruan yang mencatat argv;
  - `TestCLIOutputMissing502`;
  - `TestCLIRejectsNonImage`;
  - `TestImageRequiresDesignSkill` (Scriptwriter → 403);
  - `TestEngineSelectionOrder` (flag → produksi → team → default);
  - `TestImageLogged`;
  - `TestDefaultEngineNotDeletable`;
  - `TestOpenAIEngineB64AndSameHostURL`: b64_json ditulis, url dengan host sama diunduh, url host lain ditolak, tanpa kunci tidak ada header Authorization;
  - `TestOpenAIEngineRejectsRefs`.
- [ ] Jalankan `go test ./internal/tools/image/ ./internal/server/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: openace image with Gemini API and CLI engines`.

---

### Task 7: Perpustakaan aset

**Files:** Create `internal/assets/assets.go`, `internal/store/assets.go`, `internal/server/assets_api.go`, and `internal/server/tools_asset.go`. Modify `store.go` (migrasi: `assets`, `asset_versions`, `production_assets`) and `productions.go` (`assetIds` saat membuat produksi). Test: `internal/assets/assets_test.go`, `internal/server/assets_test.go`.

**Interfaces — Produces:**
- Store:
  - `type Asset struct { ID, Kind, Name, Description, Status, Origin, SourceProductionID, SourceURL string; Tags []string; Version int; CreatedAt, UpdatedAt time.Time }`
  - `type AssetVersion struct { AssetID string; Version int; Files []string /* relatif ke folder versi */; Meta map[string]string; CreatedAt time.Time }`
  - `CreateAsset`, `GetAsset`, `ListAssets(ctx, AssetFilter{Kind, Status, Tag, Query string})`. Query mencocokkan nama, deskripsi, dan tag secara case-insensitive. Default tanpa `archived`.
  - `UpdateAssetMeta` (membuat versi baru), `AddAssetVersion`, `GetAssetVersion`, `SetAssetStatus`.
  - `DeleteDraftsOf(ctx, productionID) (int, error)`.
  - `LockProductionAsset(ctx, productionID, assetID string, version int)` dan `ListProductionAssets`.
- `assets.Store{Root string /* <home>/assets */}`:
  - `WriteVersion(id string, version int, files map[string]io.Reader) ([]string, error)`: nama file disanitasi (basename, tanpa `..`). `asset.json` juga ditulis.
  - `CopyInto(id string, version int, dst string) error`.
  - `Open(id, version, file) (*os.File, error)`.
  - `RemoveAll(id) error`.
- Rute HTTP:

  | Rute | Isi |
  |---|---|
  | `GET /api/assets?kind=&status=&tag=&q=` | daftar aset |
  | `GET /api/assets/{id}` | `{asset, versions:[...], productions:[{id, title, version}]}` |
  | `POST /api/assets` | multipart: `kind, name, description, tags (koma)`, file di field `files` (boleh berulang) → 201. Origin `upload`, status `active` |
  | `PUT /api/assets/{id}` | multipart dengan meta dan, opsional, files baru → versi baru |
  | `POST /api/assets/{id}/activate` | |
  | `POST /api/assets/{id}/archive` | |
  | `DELETE /api/productions/{id}/draft-assets` | → `{deleted}` |
  | `GET /api/assets/{id}/v/{version}/files/{name}` | header file sama dengan rute file produksi: `nosniff`, sandbox CSP |
  | `POST /api/productions/{id}/artifacts/save-asset` | body `{path, kind, name, description, tags}` → aset `active`, origin `role`, sourceProductionId |

  - `POST /api/productions` dengan `assetIds` menyalin versi terkini tiap aset aktif ke folder produksi dan menguncinya.
- Endpoint socket agent:
  - `asset-list {kind}`, `asset-search {query, kind}` → `[{id, kind, name, description, tags, version, status}]`, hanya yang aktif;
  - `asset-show {id}` → aset beserta versi terkini dan daftar file;
  - `asset-use {id, version}` → menyalin ke `assets/<id>/v<n>/`, mengunci, dan merespons `{dir}`;
  - `asset-save {kind, name, description, tags, files[] /* path relatif produksi */}` → aset `draft`, origin `role`, respons `{id, version}`. Butuh skill sesuai Global Constraints.

- [ ] Tes gagal:
  - `TestCreateAndVersion`: edit meta jadi v2, file v1 tetap;
  - `TestUseLocksVersion`: aset diperbarui ke v2, produksi tetap v1 dan filenya tidak berubah;
  - `TestSearch`;
  - `TestSaveCreatesDraftAndNeedsSkill`;
  - `TestActivateArchive`;
  - `TestDeleteDraftsOfProduction`;
  - `TestUploadRejectsNonMediaAndLarge`;
  - `TestFileNameSanitized`;
  - `TestCreateProductionCopiesAssets`;
  - `TestSaveArtifactAsAsset`.
- [ ] Jalankan `go test ./internal/assets/ ./internal/store/ ./internal/server/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: asset library with versions and production locks`.

---

### Task 8: CLI agent: `skill`, `tts`, `image`, `asset`

**Files:** Modify `internal/agentcli/agentcli.go` and `cmd/openace/main.go`. Test: `internal/agentcli/agentcli_test.go`.

**Interfaces — Produces:** perintah baru, dengan pola request seperti Plan 2: body `{session, token, task}` ditambah field di bawah, `POST /agent/<aksi>`, exit code 0/1/2, dan pesan error server ke stderr.

| Perintah | Aksi | Body tambahan | Cetak |
|---|---|---|---|
| `skill show <nama>` | `skill-show` | `{name}` | isi |
| `skill path <nama>` | `skill-path` | `{name}` | path |
| `tts --in <f> --out <f> [--voice <id>] [--alignment <f>]` | `tts` | `{in, out, voice, alignment}` | `<out> (<seconds> dtk)` |
| `tts voices` | `tts-voices` | — | `id<TAB>name<TAB>labels` per baris |
| `image --prompt <t> --out <f> [--ref <f>]... [--size WxH] [--engine <id>]` | `image` | `{prompt, out, refs, size, engine}` | `<out> (<engine>/<model>)` |
| `image engines` | `image-engines` | — | `id<TAB>name<TAB>kind[ *default]` |
| `asset list [--kind k]` | `asset-list` | `{kind}` | `id<TAB>kind<TAB>name<TAB>v<n>` |
| `asset search <query> [--kind k]` | `asset-search` | `{query, kind}` | sama |
| `asset show <id>` | `asset-show` | `{id}` | JSON rapi |
| `asset use <id> [--version n]` | `asset-use` | `{id, version}` | dir |
| `asset save --kind k --name n [--description d] [--tags a,b] <file>...` | `asset-save` | `{kind, name, description, tags, files}` | `<id> v<n> (draf)` |

- Klien HTTP untuk aksi `tts` dan `image` memakai timeout 11 menit, dan aksi lain tetap memakai timeout lama.
- Bantuan `openace` mencantumkan perintah baru.

- [ ] Tes gagal (server socket tiruan, seperti tes Plan 2): satu tes body + output per perintah, `TestImageRepeatsRef`, `TestBadFlagsExit2New`, dan `TestLongTimeoutForTools`.
- [ ] Jalankan `go test ./internal/agentcli/ ./cmd/openace/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./internal/agentcli/ ./cmd/openace/`. Expected: PASS.
- [ ] Commit `feat: agent commands skill, tts, image and asset`.

---

### Task 9: UI: Peran, Skill, Team, Aset, Agent, form produksi

**Files:**
- Create `web/src/pages/Roles.tsx`, `Skills.tsx`, `Teams.tsx`, `Assets.tsx`, and `web/src/components/FlowEditor.tsx`.
- Modify `api.ts`, `App.tsx`, `pages/Agents.tsx`, `pages/Productions.tsx`, `components/TaskPanel.tsx`, and `styles.css`.
- Test: `web/src/api.test.ts`, `web/src/flow.test.ts`.

**Interfaces — Consumes:** semua rute di Task 1, 4, 5, 6, 7, persis.

**Produces UI** (Bahasa Indonesia):
- **Navigasi:** Produksi, Aset, Team, Peran, Skill, Agent, Sesi.
- **Peran:** daftar peran. Editor peran berisi nama, tujuan, instruksi (textarea), output wajib (satu pola per baris), skill (checkbox dari `/api/skills`), dan profil default. Tombol Hapus dinonaktifkan kalau `inUse`.
- **Skill:**
  - daftar dengan label "bawaan" atau "diubah";
  - editor `SKILL.md` (textarea monospace) dengan tombol Simpan dan, untuk skill bawaan, Kembalikan ke bawaan;
  - Impor dari path folder;
  - Skill baru dibuat dari template frontmatter.
- **Team:**
  - daftar team, editor nama dan jenis konten;
  - `FlowEditor`: daftar tahap (id, peran, setelah: multi-pilih tahap lain) dengan tambah, hapus, dan validasi siklus di klien;
  - pemetaan peran → profil dan peran → mesin gambar untuk peran yang ada di alur.
  - Helper murni `validateFlow(stages): string | null` diekspor dan diuji.
- **Aset:**
  - grid kartu (thumbnail gambar, nama, jenis, status) dengan filter jenis, status, dan cari;
  - unggah (jenis, nama, deskripsi, tag, file);
  - detail: file per versi dengan pratinjau, riwayat versi, produksi pemakai, serta tombol Aktifkan, Arsipkan, dan Edit (versi baru).
- **Agent:** bagian tambahan:
  - "Kunci layanan": status set/belum per provider, input password, Simpan, Hapus. Nilai tidak pernah ditampilkan kembali.
  - "Mesin gambar": daftar, tambah/ubah (jenis api/cli, provider, model, template perintah), dan jadikan default.
  - "Suara narasi": voice default (input ID) dan model TTS.
- **Form produksi:** pilih team (bukan template), dengan profil per peran terisi dari default team. Ditambah mesin gambar (opsional) dan pilih aset aktif (multi-pilih dengan thumbnail).
- **TaskPanel:** tombol "Simpan ke aset" per artefak gambar/audio, yang membuka form kecil (jenis, nama, deskripsi, tag).

- [ ] Tes gagal: `validateFlow` (siklus, tahap tak dikenal, id ganda), parsing respons kredensial, dan builder FormData unggahan aset.
- [ ] Jalankan `cd web && npx vitest run`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `npx vitest run && npx tsc --noEmit && npm run build`. Expected: PASS.
- [ ] Commit `feat: roles, skills, teams, assets and tool settings in the UI`.

---

### Task 10: README dan E2E

- [ ] README:
  - halaman baru;
  - kunci layanan (di mana disimpan dan bagaimana dilindungi);
  - mesin gambar (Gemini dan Codex CLI, berikut template-nya);
  - perintah agent baru;
  - perpustakaan aset;
  - izin alat per peran;
  - catatan bahwa Codex CLI image memakai kuota akun Codex.
- [ ] (controller) Buat team "Riset, Naskah, Visual & Narasi" dengan Claude Haiku, lalu jalankan produksi:
  - Designer membuat gambar lewat `codex-cli`;
  - Narrator membuat audio lewat ElevenLabs, kalau kunci sudah diisi pemilik;
  - aset karakter disimpan, lalu diaktifkan dari halaman Aset.
- [ ] (controller) Mesin `gemini` diuji kalau pemilik mengisi kunci Gemini.
- [ ] Commit `docs: roles, skills, teams, tools and assets`.
