# OpenACE Reviewer + Director — Rencana Implementasi (Plan 6 dari 7)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Reviewer menilai hasil produksi dan mengembalikan pekerjaan ke peran pembuatnya, paling banyak 3 ronde. Setelah itu pemilik memberi persetujuan akhir. Director opsional menemani tiap produksi lewat chat di samping kanban: ia dikabari kejadian produksi, bisa menjawab pertanyaan pekerja, meminta tugas ulang dengan catatan, dan merangkum progres.

**Architecture:**
- **Loop revisi di mesin pipeline (deterministik):**
  - Saat tugas peran `reviewer` melapor `done`, mesin membaca `review.json` dan menyalinnya ke `reviews/round-<n>.json`.
  - Kalau keputusannya `revisi` dan ronde masih ada, mesin mengulang tugas peran-peran yang disebut, masing-masing dengan catatan berisi masalahnya. Tahap sesudahnya, termasuk Reviewer, diulang.
  - Kalau keputusannya `lolos`, atau ronde ketiga sudah dipakai, kartu Reviewer masuk Butuh kamu dengan tanda **menunggu persetujuan akhir**.
- **Catatan ulang tersimpan di tugas** (`retry_note`) dan tampil di prompt tugas berikutnya. Sumbernya Reviewer, pemilik (Ulangi dengan catatan), atau Director.
- **Setujui:** pemilik bisa menyetujui tugas Butuh kamu mana pun asalkan output wajibnya ada. Persetujuan akhir mengaktifkan aset draf produksi itu (§6.14).
- **Director** adalah sesi agent per produksi di luar kanban dan di luar batas paralel:
  - Server mengantre pemberitahuan dari mesin dan pesan pemilik, lalu mengetiknya ke sesi Director saat gilirannya selesai.
  - Director menjawab lewat `openace say`, yang masuk ke chat.
  - Perintahnya dibatasi ke produksinya sendiri: `openace director status | retry | answer`.
- **Reviewer mendapat alat teknis** `openace render probe` (durasi, resolusi, fps, codec, ada audio) di samping `render frames`.

**Tech Stack:**
- Go 1.27 tanpa dependensi baru.
- React 19 + Vite + TS yang sudah ada.

**Spec:** `docs/superpowers/specs/2026-11-21-openace-design.md` §6.3 (Reviewer, Director), §6.5 (alur dengan Reviewer), §6.6 (Director, tugas ulang), §6.8 (Reviewer dan alur revisi), §6.11 (chat Director di papan produksi), §6.14 (draf aktif saat produksi disetujui), dan milestone 6.

**Base:** branch `feat/review-director` dari `main` (974b73b, sesudah PR #5).

## Global Constraints

- Semua aturan Plan 1–5 tetap berlaku:
  - loopback, validasi Host, CrossOriginProtection, JSON camelCase;
  - teks UI dan error dalam Bahasa Indonesia;
  - path agent lewat `store.SafeJoin` / `os.Root`;
  - kunci tidak pernah sampai ke agent;
  - socket agent memeriksa sesi + token (constant-time);
  - Starter dipanggil dengan lock mesin dan tidak boleh memanggil balik mesin.
- **Tugas review** adalah tugas dengan `RoleID == "reviewer"`, sama dengan aturan kolom `review` di `pipeline.Column`.
- **`review.json`** ada di root folder produksi, maksimal 256 KiB:

  ```json
  {
    "decision": "revisi",
    "scores": {"isi": 4, "visual": 2, "teknis": 5},
    "issues": [
      {"role": "designer", "target": "design/s3.png", "problem": "karakter berbeda dari referensi", "fix": "buat ulang s3 dengan --ref assets/<id>/ref.png"}
    ]
  }
  ```

  - `decision` ∈ `lolos | revisi`.
  - `scores` berisi `isi`, `visual`, dan `teknis`, masing-masing bilangan bulat 1–5. Ketiganya wajib.
  - Tiap issue wajib punya `role`, `problem`, dan `fix` yang tidak kosong; `target` opsional.
  - Untuk `revisi`, minimal satu issue harus menyebut peran yang punya tugas di produksi ini dan bukan `reviewer`. Issue lain yang perannya tidak dikenal diabaikan.
- **Review tidak sah** (file tidak ada atau melebihi 256 KiB, JSON rusak, field salah, atau `revisi` tanpa peran yang sah): tugas review masuk Butuh kamu dengan note `review.json tidak sah: <alasan>`. Sesinya dibiarkan hidup, jadi Reviewer bisa memperbaiki lalu melapor lagi.
- **Ronde:**
  - `review_rounds` tugas review menghitung revisi yang dimulai oleh review tugas itu sendiri. Batasnya 3.
  - Revisi dari pemilik atau Director tidak dihitung dan tidak mengubah hitungan ini.
  - Review ke-`n` disalin ke `reviews/round-<n>.json`, dengan `n = review_rounds + 1` saat review dibaca.
- **Revisi dari Reviewer** (`revisi` dan `review_rounds < 3`):
  - `review_rounds++`, lalu event `review` di tugas review berbunyi `revisi ke-<k>: <Nama peran>, <Nama peran>`.
  - Tugas yang disebut ("named") adalah semua tugas produksi dengan peran yang ada di issue. Tiap tugas named mendapat `retry_note`:

    ```
    Revisi dari Reviewer (revisi ke-<k> dari 3). Review lengkap: reviews/round-<n>.json
    - <target>: <problem> → <fix>
    ```

    Baris `<target>: ` dihilangkan kalau `target` kosong.
  - Tugas named yang tidak punya leluhur named masuk Antre dengan `attempt+1`. Tugas named lain beserta semua hilir masuk Backlog dengan report dikosongkan.
    - Tugas named di Backlog menyimpan `retry_note`-nya.
    - Tugas hilir yang tidak disebut `retry_note`-nya dikosongkan, kecuali tugas review itu sendiri.
  - Tugas review mendapat `retry_note`:

    `Review ulang setelah revisi ke-<k> (maksimal 3). Review sebelumnya: reviews/round-<n>.json. Periksa dulu apakah masalah di sana sudah diperbaiki.`
  - Sesi hidup tugas yang direset dihentikan seperti pada Retry.
- **Persetujuan akhir** (`lolos`, atau `revisi` dengan `review_rounds == 3`):
  - Tugas review menjadi `needs_you` dengan `awaiting_approval = 1`.
  - Note-nya: note laporan + `; menunggu persetujuan akhir pemilik` (untuk `lolos`), atau `; batas 3 revisi tercapai, menunggu persetujuan akhir pemilik`.
  - Sesinya dihentikan dengan grace.
  - Tugas yang menunggu persetujuan tidak mendapat note `sesi berakhir` atau `sesi hilang saat server mati`.
  - Retry, Revise, Approve, dan Stop mengosongkan `awaiting_approval`.
- **Setujui** (`Engine.Approve`):
  - Hanya untuk `needs_you`. Status lain → `ErrConflict` (409 `status tugas tidak mengizinkan aksi ini`).
  - Output wajib (milik tahap atau peran) yang kurang → galat `artefak wajib belum ada: <pola>, <pola>` (409).
  - Kalau berhasil: status `done`, `EndedAt` diisi, note ditambah `disetujui pemilik`, dan event `approve`. Sesi hidup dihentikan dengan grace, lalu jadwal dijalankan.
  - Kalau tugasnya menunggu persetujuan akhir, aset draf produksi itu menjadi aktif.
- **Ulangi dengan catatan:**
  - `POST /api/tasks/{id}/retry` menerima `{profileId?, note?}`. Note maksimal 8 KiB; kalau lebih → 400 `catatan terlalu panjang`.
  - Note pemilik disimpan sebagai `Catatan dari pemilik:\n<note>`. Note kosong mengosongkan `retry_note` tugas itu.
- **Prompt tugas:** `retry_note` yang tidak kosong tampil di bagian `## Catatan untuk percobaan ini`. Judul ini menggantikan `## Catatan ulang dari pemilik`.
  - Tugas review menerima input dari **semua** tahap hulunya (transitif), bukan hanya hulu langsung.
- **Director:**
  - Paling banyak satu sesi hidup per produksi. Sesi Director tidak dihitung dalam batas paralel 3.
  - cwd-nya folder produksi. Env-nya `OPENACE_DIRECTOR=<productionID>` tanpa `OPENACE_TASK`.
  - Prompt pertama: `catalog.DirectorPrompt`.
- **Pengiriman ke Director:**
  - Pemberitahuan mesin dan pesan pemilik diantre per produksi. Antrean dikirim saat state sesi Director `done` atau `idle`, tidak pernah saat `working`, `waiting`, atau `starting`.
  - Satu kiriman berisi semua item yang antre, dipisah spasi, lalu `\r`:
    - item pemberitahuan berawalan `[OpenACE] `;
    - item pesan pemilik berawalan `[Pemilik] `;
    - baris baru di dalam item diganti satu spasi.
  - Kiriman maksimal 8 KiB. Kalau lebih, item terlama dibuang dan kiriman diawali `[OpenACE] (<n> pemberitahuan lama dilewati)`.
  - Antrean produksi tanpa Director yang hidup dibuang.
- **Pemberitahuan mesin** (`Engine.OnNotice(productionID, text string)`, dipanggil dengan lock dipegang):
  - laporan tugas: `<Peran> (<tahap>) melapor <Label outcome>: <note>`;
  - pertanyaan: `<Peran> (<tahap>) bertanya: <pertanyaan>`;
  - tugas masuk Butuh kamu karena giliran selesai tanpa laporan, sesi berakhir, atau gagal mulai: `<Peran> (<tahap>) butuh perhatian: <note>`;
  - review: `Review: lolos, menunggu persetujuan akhir` / `Review: revisi ke-<k> untuk <Peran>, <Peran>` / `Review: batas 3 revisi tercapai, menunggu persetujuan akhir` / `Review tidak sah: <alasan>`;
  - produksi selesai: `Produksi selesai`.

  Teks yang sama juga disimpan sebagai pesan chat ber-author `system`.
- **Chat:**
  - Tabel `chat_messages`. `author` ∈ `owner | director | system`. Teks maksimal 8 KiB (400 `pesan terlalu panjang`). GET mengembalikan 200 pesan terakhir, urut waktu naik.
- **API (baru):**
  - `POST /api/tasks/{id}/approve` → 200 `taskJSON`.
  - `GET /api/productions/{id}/director` → `{state: "none"|"running"|"ended", sessionId, profileId, startedAt, messages: [...]}`, dengan bentuk pesan `{id, productionId, author, text, at}`.
  - `POST /api/productions/{id}/director` `{profileId}` → 201 (bentuk sama).
    - 409 `Director sudah berjalan`;
    - 400 `profil tidak ditemukan`;
    - 404 untuk produksi tidak ada.
  - `DELETE /api/productions/{id}/director` → 204. Sesinya dibunuh, state jadi `ended`.
  - `POST /api/productions/{id}/director/messages` `{text}` → 201 pesan. 409 `Director tidak berjalan`.
  - `POST /api/productions` menerima `directorProfileId` opsional. Kalau diisi, Director dimulai setelah produksi dibuat. Gagal memulai Director tidak menggagalkan produksi; galatnya dicatat sebagai pesan `system`.
  - `taskJSON` mendapat `retryNote`, `reviewRounds`, dan `awaitingApproval`.
  - Event baru di `/api/events`:
    - `chat`: data berupa pesan;
    - `director`: data `{productionId, state, sessionId, profileId, startedAt}`.
- **Aksi agent baru** (POST `/agent/<action>`, body sesi + token):
  - Untuk Director, body membawa `production`. Sesi harus Director yang hidup untuk produksi itu; selain itu 403 `sesi ini tidak berhak atas tugas tersebut`.
    - `say {text}` → pesan chat ber-author `director`, maksimal 8 KiB.
    - `director-status` → `{production: {title, status}, tasks: [{stage, role, roleName, status, note, question, attempt, awaitingApproval}]}`.
    - `director-retry {stage, note}` → `Engine.RetryWithNote` untuk tugas tahap itu di produksinya, dengan note `Catatan dari Director:\n<note>`. Tahap tidak dikenal → 400 `tahap tidak dikenal: <stage>`.
    - `director-answer {stage, text}` → `Engine.AnswerAs(…, "Director")`.
  - `render-probe {task, in}` → `{seconds, width, height, fps, videoCodec, audioCodec, hasAudio}`.
    - Izin: skill `review-rubric` atau `remotion-composition`; tanpa keduanya → 403 `peran ini tidak boleh memakai render`.
    - Butuh Remotion siap (ffprobe bawaannya); kalau belum → 409 `Remotion belum disiapkan`.
- **Perintah CLI baru:**
  - `openace say <pesan>`;
  - `openace director status` (teks: satu baris per tugas `<tahap> · <Peran> · <status>[ · <note>]`);
  - `openace director retry <tahap> --note <catatan>`;
  - `openace director answer <tahap> <jawaban>`;
  - `openace render probe --in <file>` (mencetak JSON).

  Perintah `director` dan `say` butuh `OPENACE_DIRECTOR`; tanpa itu → exit 2 `perintah ini hanya untuk Director`.
- **Katalog:**
  - Tahap `review` (peran `reviewer`, setelah `compose`) ditambahkan ke team bawaan `explainer-pendek`, `cerita-pendek`, `carousel`, dan `clone-reproduce`.
  - `UpgradeBuiltinTeams` mengganti team bawaan tersimpan yang Name, ContentType, dan Stages-nya sama persis dengan versi bawaan lama. Roles dan ImageEngines tersimpan dipertahankan.
  - Peran Reviewer dan Director bawaan mendapat instruksi baru, dan versi lamanya masuk `oldBuiltinRoles`.
  - Skill `review-rubric` ditulis ulang ke format `review.json` di atas, dan hash SHA-256 versi lamanya masuk daftar upgrade skill.

## Review Focus

1. **`review.json` rusak atau nakal.** Contohnya file tidak ada, file 10 MB, JSON rusak, `decision: "approve"`, skor 0 atau 9, `revisi` yang hanya menyebut `reviewer` atau peran yang tidak ada, dan `target` berisi `../../etc`. Hasilnya harus selalu Butuh kamu dengan note yang jelas, tanpa loop dan tanpa menulis di luar folder. Diuji di Task 3 (`TestReviewInvalidNeedsOwner`, tabel kasus).
2. **Reviewer yang selalu minta revisi.** Tepat 3 revisi, lalu persetujuan akhir. Tidak ada revisi ke-4, dan hitungan tidak bertambah oleh Ulangi pemilik. Diuji di Task 3 (`TestReviewStopsAfterThreeRounds`, `TestOwnerRetryDoesNotCountRound`).
3. **Revisi ke beberapa peran yang saling bergantung.** Issue untuk `scriptwriter` dan `designer`: script masuk Antre, design masuk Backlog dengan note-nya utuh, lalu compose dan review diulang. Saat design jalan, prompt-nya memuat note itu. Diuji di Task 3 (`TestReviseKeepsNotesForDownstreamNamed`).
4. **Director keluar dari wilayahnya.** Director produksi A mengulang tahap produksi B, sesi pekerja memanggil `director-retry` atau `say`, dan sesi Director memanggil `report` atau `tts`. Semuanya ditolak 403. Diuji di Task 6 (`TestDirectorActionsScopedToProduction`, `TestWorkerCannotActAsDirector`).
5. **Banjir pemberitahuan dan waktu kirim.** Pemberitahuan saat Director sedang bekerja diantre dan dikirim sekali saat `done`. Antrean di atas 8 KiB dipangkas dengan penanda. Director yang mati tidak membuat server macet. Server mati lalu hidup menandai Director `ended`. Diuji di Task 6 (`TestDirectorDeliversWhenIdle`, `TestDirectorQueueTrimmed`, `TestDirectorRecoverEnded`).
6. **Setujui tugas yang belum lengkap.** Setujui saat output wajib kurang → 409 berisi daftar pola. Setujui tugas `running` → 409. Persetujuan akhir mengaktifkan draf hanya untuk produksi itu. Diuji di Task 3 (`TestApproveNeedsOutputs`) dan Task 5 (`TestApproveActivatesDraftsOfThatProduction`).

---

### Task 1: Store — catatan ulang, ronde review, Director, chat

**Files:**
- Modify: `internal/store/store.go` (migrasi 8), `tasks.go`, `assets.go`, `upgrade_test.go`
- Create: `internal/store/directors.go`, `chat.go`, dan tesnya.

**Interfaces:**
- Migrasi 8:

  ```sql
  ALTER TABLE tasks ADD COLUMN retry_note TEXT NOT NULL DEFAULT '';
  ALTER TABLE tasks ADD COLUMN review_rounds INTEGER NOT NULL DEFAULT 0;
  ALTER TABLE tasks ADD COLUMN awaiting_approval INTEGER NOT NULL DEFAULT 0;
  CREATE TABLE directors (
    production_id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL DEFAULT '',
    profile_id TEXT NOT NULL,
    started_at TEXT NOT NULL,
    ended INTEGER NOT NULL DEFAULT 0
  );
  CREATE TABLE chat_messages (
    id TEXT PRIMARY KEY,
    production_id TEXT NOT NULL,
    author TEXT NOT NULL,
    text TEXT NOT NULL,
    at TEXT NOT NULL
  );
  CREATE INDEX chat_messages_production ON chat_messages(production_id, at);
  ```

- Produces:
  - `store.Task` mendapat `RetryNote string`, `ReviewRounds int`, dan `AwaitingApproval bool`. Semua baca/tulis tugas menyertakannya.
  - `type Director struct { ProductionID, SessionID, ProfileID string; StartedAt time.Time; Ended bool }`
    - `PutDirector(ctx, Director) error`: upsert.
    - `GetDirector(ctx, productionID) (Director, error)`: `ErrNotFound` kalau tidak ada.
    - `ListDirectors(ctx) ([]Director, error)`.
    - `SetDirectorEnded(ctx, productionID string) error`.
  - `type ChatMessage struct { ID, ProductionID, Author, Text string; At time.Time }`
    - `AddChatMessage(ctx, ChatMessage) (ChatMessage, error)`: mengisi ID dan At kalau kosong. Author di luar `owner | director | system` → galat.
    - `ListChatMessages(ctx, productionID string, limit int) ([]ChatMessage, error)`: pesan terakhir sebanyak `limit`, urut waktu naik.
  - `func (s *Store) ActivateDraftsOf(ctx, productionID string) ([]string, error)`: semua aset `draft` dengan `source_production_id` itu menjadi `active`. Mengembalikan ID-nya.

- [ ] Tes gagal: `TestTaskReviewFieldsRoundTrip`, `TestDirectorUpsertAndEnd`, `TestChatMessagesLastN` (250 pesan → 200 terakhir, urut naik), `TestChatRejectsUnknownAuthor`, `TestActivateDraftsOfOnlyThatProduction`, dan perluasan `TestUpgradeFromPlan2` sampai `user_version` 8.
- [ ] Jalankan `go test ./internal/store/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: store retry notes, review rounds, directors and chat`.

### Task 2: Katalog — team dengan Reviewer, peran, skill, dan prompt

**Files:**
- Modify: `internal/catalog/teams.go`, `roles.go`, `prompt.go`, `library.go`, `catalog_test.go`, `library_test.go`, `internal/skills/builtin/review-rubric/SKILL.md`, `internal/skills/upgrade.go` (+ tes), `cmd/openace/main.go` (memanggil `UpgradeBuiltinTeams` setelah `UpgradeBuiltinRoles`).

**Interfaces:**
- Consumes: `store.Production`, `store.Task` (tanpa field baru).
- Produces:
  - Team bawaan `explainer-pendek`, `cerita-pendek`, `carousel`, dan `clone-reproduce` mendapat tahap terakhir `{ID: "review", Role: "reviewer", After: ["compose"]}`.
  - `var oldBuiltinTeams []Team`: definisi keempat team itu persis seperti sebelum task ini.
  - `func (l *Library) UpgradeBuiltinTeams(ctx) error`: aturannya di Global Constraints, dengan pola yang sama seperti `UpgradeBuiltinRoles`.
  - Peran `reviewer`:
    - Goal tetap.
    - Instruksi baru yang meminta: baca skill `review-rubric`; periksa render final, naskah, riset, gambar di `design/`, dan referensi di `assets/`; cek teknis dengan `"$OPENACE_BIN" render probe --in <file>` dan visual dengan `"$OPENACE_BIN" render frames --in <file>`; tulis `review.json` sesuai skill; tiap masalah menyebut peran yang memperbaikinya; jangan mengubah file peran lain.
    - Skills `["review-rubric", "platform-specs"]`.
  - Peran `director`: instruksi baru (3–5 kalimat): dampingi pemilik; jangan mengerjakan produksi sendiri; pakai `say` untuk semua yang perlu dibaca pemilik; putuskan atas tiap pemberitahuan. Outputs tetap kosong.
  - Versi peran Reviewer dan Director yang sekarang masuk `oldBuiltinRoles`.
  - `review-rubric/SKILL.md` ditulis ulang:
    - aspek `isi`, `visual`, `teknis` (§6.8);
    - langkah cek teknis memakai `render probe`: ada audio, rasio 9:16 atau 4:5/1:1 untuk carousel, durasi sesuai `platform-specs`;
    - langkah cek visual memakai `render frames`;
    - keputusan `lolos` hanya kalau tiap aspek ≥ 3 dan tidak ada masalah yang merusak (tanpa suara, teks terpotong, rasio salah);
    - format `review.json` persis seperti Global Constraints, satu peran per issue;
    - selesai: `artifact put review.json` lalu `report --outcome done --note "review: <decision>"`.
  - Hash SHA-256 `review-rubric/SKILL.md` versi lama ditambahkan ke daftar upgrade skill.
  - `PromptInput.Note` tampil di `## Catatan untuk percobaan ini`. Kata "dari pemilik" tidak lagi ada di judul, karena sumbernya ada di isi note.
  - `usesLongTools` juga benar untuk `review-rubric`.
  - `type StageInfo struct { ID, Role, RoleName string; After []string }`
  - `type DirectorInput struct { Role Role; Production store.Production; Stages []StageInfo }`
  - `func DirectorPrompt(in DirectorInput) string`. Bagiannya:
    - peran dan tujuan;
    - instruksi peran;
    - produksi (judul, brief di `<brief>`, sumber);
    - alur tahap (`- <id> (<Nama peran>)[ setelah <a>, <b>]`);
    - cara kerja: pemberitahuan datang sebagai baris `[OpenACE] …` dan pesan pemilik sebagai `[Pemilik] …`;
    - perintah: `say`, `director status`, `director retry <tahap> --note`, `director answer <tahap>`;
    - aturan: tulis jawaban ke pemilik hanya lewat `say` (pemilik tidak membaca terminal); jangan menulis file produksi; jangan memanggil `report`; pertanyaan pekerja boleh dijawab atau diserahkan ke pemilik; buka dengan satu `say` singkat bahwa kamu siap.

- [ ] Tes gagal:
  - `TestBuiltinTeamsEndWithReview` (keempat team, tahap `review` setelah `compose`; `Validate` lolos);
  - `TestUpgradeBuiltinTeamsKeepsRolesAndEngines`;
  - `TestUpgradeBuiltinTeamsSkipsEdited`;
  - `TestOldReviewerUpgraded`;
  - `TestReviewRubricMentionsFormat` (memuat `"decision"`, `lolos`, `revisi`, `isi`, `visual`, `teknis`, `render probe`);
  - `TestOldReviewRubricRefreshed` (di paket skills);
  - `TestPromptRetryNoteHeading`;
  - `TestReviewerPromptHasLongTools`;
  - `TestDirectorPrompt` (memuat keempat perintah, alur tahap, `[Pemilik]`, dan aturan `say`).
- [ ] Jalankan `go test ./internal/catalog/ ./internal/skills/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: reviewer stage in built-in teams, review rubric and director prompt`.

### Task 3: Mesin — loop revisi, Setujui, catatan ulang, pemberitahuan

**Files:**
- Modify: `internal/pipeline/engine.go`
- Create: `internal/pipeline/review.go`, `review_test.go`
- Modify: `engine_test.go`

**Interfaces:**
- Consumes: Task 1 (`RetryNote`, `ReviewRounds`, `AwaitingApproval`, `ActivateDraftsOf`), Task 2 (`PromptInput.Note`).
- Produces:
  - `type Review struct { Decision string; Scores map[string]int; Issues []ReviewIssue }` dan `type ReviewIssue struct { Role, Target, Problem, Fix string }`, dengan tag JSON huruf kecil.
  - `func ParseReview(data []byte, roles map[string]bool) (Review, error)`: validasi persis seperti Global Constraints. `roles` berisi peran yang punya tugas di produksi, tanpa `reviewer`. Pesan galat dipakai apa adanya setelah `review.json tidak sah: `.
  - `const MaxReviewBytes = 256 << 10` dan `const MaxReviewRounds = 3`.
  - `Engine.OnNotice func(productionID, text string)`: dipanggil dengan lock dipegang; nil berarti tidak ada. Teks dan kapan dipanggil ada di Global Constraints.
  - `func (e *Engine) RetryWithNote(ctx, taskID, profileID, note string) error`: sama dengan Retry, ditambah `RetryNote = note`. `Retry` memanggilnya dengan note `""`.
  - `func (e *Engine) Approve(ctx, taskID string) error`: lihat Global Constraints. Galat output kurang dibungkus `ErrConflict`, dengan pesan `artefak wajib belum ada: …` yang bisa diambil lewat `err.Error()`.
  - `func (e *Engine) AnswerAs(ctx, taskID, text, by string) error`: Answer dengan teks event `by + ": " + text` kalau `by` diisi. `Answer` memanggilnya dengan `by` kosong.
  - Report dari tugas review dengan outcome `done` dan output lengkap menjalankan alur review (Global Constraints) alih-alih langsung `done`.
  - Revise (internal): menghitung tugas named, akar, dan hilir dengan `downstream` yang sudah ada.
  - `prompt()`: tugas review memakai input dari semua hulu transitif; semua tugas mengirim `t.RetryNote` sebagai `PromptInput.Note`.
  - `SessionChanged("exited")` dan `Recover` tidak menambah note pada tugas yang `AwaitingApproval`.

- [ ] Tes gagal (pakai Starter palsu dan Library dari `catalog`, mengikuti `engine_test.go`):
  - `TestParseReview` (tabel valid/tidak valid);
  - `TestReviewLolosAwaitsApproval` (note, `awaiting_approval`, sesi dihentikan, copy `reviews/round-1.json`);
  - `TestReviewRevisiRetriesNamedRole` (named Antre dengan `attempt+1` dan note berformat persis; review Backlog dengan note ronde; event `review`);
  - `TestReviseKeepsNotesForDownstreamNamed`;
  - `TestReviewStopsAfterThreeRounds`;
  - `TestOwnerRetryDoesNotCountRound`;
  - `TestReviewInvalidNeedsOwner` (tabel, sesi tetap hidup, laporan berikutnya diterima);
  - `TestApproveNeedsOutputs`;
  - `TestApproveFinalActivatesDrafts`;
  - `TestApproveRunningConflict`;
  - `TestRetryWithNoteInPrompt`;
  - `TestReviewerGetsTransitiveInputs`;
  - `TestAwaitingApprovalNoLostNote`;
  - `TestNoticesEmitted` (laporan, pertanyaan, giliran selesai, review, produksi selesai);
  - `TestAnswerAsRecordsBy`.
- [ ] Jalankan `go test ./internal/pipeline/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: review revision loop, approval and retry notes in the pipeline`.

### Task 4: Agent CLI — `say`, `director`, dan `render probe`

**Files:**
- Modify: `internal/agentcli/agentcli.go`, `agentcli_test.go`, `cmd/openace/main.go` (dispatch `say` dan `director`).

**Interfaces:**
- Consumes: kontrak aksi agent di Global Constraints (server belum perlu ada; tes memakai `httptest`).
- Produces:
  - `openace say <pesan…>`: argumen digabung spasi. Kosong → exit 2 `pesan kosong`. POST `say` `{session, token, production, text}`.
  - `openace director status`: POST `director-status`, lalu cetak baris per tugas.
  - `openace director retry <tahap> --note <catatan>`: note wajib (kosong → exit 2 `--note wajib diisi`).
  - `openace director answer <tahap> <jawaban…>`.
  - `openace render probe --in <file>`: POST `render-probe` `{session, token, task, in}`, lalu cetak JSON respons (diindentasi).
  - `say` dan `director` membaca `OPENACE_DIRECTOR`; tanpa itu → exit 2 `perintah ini hanya untuk Director`. Galat server dicetak ke stderr dengan exit 1, seperti perintah lain.

- [ ] Tes gagal: `TestSaySendsProduction`, `TestDirectorStatusPrintsLines`, `TestDirectorRetryNeedsNote`, `TestDirectorAnswer`, `TestDirectorCommandsNeedEnv`, `TestRenderProbePrintsJSON`, dan perluasan tes dispatch `main.go` untuk `say` dan `director`.
- [ ] Jalankan `go test ./internal/agentcli/ ./cmd/openace/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: say, director and render probe agent commands`.

### Task 5: Server — Setujui, Ulangi dengan catatan, field tugas, dan `render probe`

**Files:**
- Modify: `internal/server/server.go` (rute), `productions.go` (taskJSON, retry, approve), `tools_render.go` (aksi `render-probe`), dan tes terkait.

**Interfaces:**
- Consumes: Task 3 (`Approve`, `RetryWithNote`), Task 1 (field tugas), `render.Manager.Probe`.
- Produces:
  - `POST /api/tasks/{id}/approve` (Global Constraints). 404 untuk tugas yang tidak ada.
  - `POST /api/tasks/{id}/retry` dengan `note` (Global Constraints).
  - `taskJSON` dengan `retryNote`, `reviewRounds`, dan `awaitingApproval`.
  - Aksi agent `render-probe` (Global Constraints). `hasAudio` bernilai benar kalau `AudioCodec` tidak kosong. Path di luar produksi → 400.

- [ ] Tes gagal: `TestApproveEndpoint`, `TestApproveMissingOutputs409`, `TestApproveActivatesDraftsOfThatProduction`, `TestRetryWithNote`, `TestRetryNoteTooLong`, `TestTaskJSONReviewFields`, `TestRenderProbeAllowedForReviewer`, `TestRenderProbeForbiddenForNarrator`, `TestRenderProbeRejectsOutsidePath`, `TestRenderProbeNeedsRemotion`.
- [ ] Jalankan `go test ./internal/server/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: approve, retry notes and render probe on the server`.

### Task 6: Server — Director dan chat

**Files:**
- Create: `internal/server/director.go`, `director_test.go`
- Modify: `internal/server/server.go` (rute, `OnNotice`, Recover Director saat start), `api.go` (`run` bisa memberi env Director dan mencatat `directorOf`), `agentsock.go` (aksi Director), `productions.go` (`directorProfileId` saat membuat produksi), `events.go` (tipe `chat` dan `director`).

**Interfaces:**
- Consumes: Task 1 (directors, chat), Task 2 (`DirectorPrompt`), Task 3 (`OnNotice`, `RetryWithNote`, `AnswerAs`), dan `launchFor` / `trustOwnDir` / `run` yang sudah ada.
- Produces:
  - Semua API, event, dan aksi agent Director di Global Constraints.
  - `type directorQueue`: antrean per produksi. Dikirim dari `SessionChanged` saat state `done` atau `idle`, dan langsung saat item masuk kalau state sudah `done` atau `idle`. Kirim lewat `writeWithin` dengan `injectTimeout`. Aturan pemangkasan 8 KiB ada di Global Constraints.
  - `OnNotice` dari mesin hanya menaruh item ke antrean dan menyimpan pesan `system` lewat goroutine antrean perubahan yang sudah ada (`changes`). Ia tidak pernah memanggil mesin dan tidak menulis ke PTY dengan lock mesin dipegang.
  - Saat server start, Director yang sesinya tidak hidup ditandai `Ended`.
  - Sesi Director keluar → `SetDirectorEnded`, event `director`, dan pesan `system` `Director berhenti`.
  - Hentikan Director atau produksi dihapus → sesi dibunuh tanpa grace.

- [ ] Tes gagal (sesi palsu yang mencatat input, mengikuti tes server yang ada):
  - `TestDirectorStartAndGet`;
  - `TestDirectorSecondStart409`;
  - `TestDirectorStop`;
  - `TestOwnerMessageQueuedUntilIdle`;
  - `TestDirectorDeliversWhenIdle` (pemberitahuan saat `working` → satu kiriman saat `done`, dengan awalan dan tanpa baris baru);
  - `TestDirectorQueueTrimmed`;
  - `TestMessageWithoutDirector409`;
  - `TestSayStoresDirectorMessage`;
  - `TestDirectorStatusLists`;
  - `TestDirectorRetryAddsNote`;
  - `TestDirectorAnswer`;
  - `TestDirectorActionsScopedToProduction`;
  - `TestWorkerCannotActAsDirector`;
  - `TestDirectorCannotReport`;
  - `TestDirectorRecoverEnded`;
  - `TestCreateProductionWithDirector`;
  - `TestDirectorNotCountedInParallel`;
  - `TestChatEvents`.
- [ ] Jalankan `go test ./internal/server/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: production director sessions and chat`.

### Task 7: UI — Setujui, catatan ulang, tampilan review, dan chat Director

**Files:**
- Modify: `web/src/api.ts` (+ tes), `web/src/board.ts` (+ tes), `web/src/components/TaskPanel.tsx`, `web/src/pages/Board.tsx`, `web/src/pages/Productions.tsx`, `web/src/styles.css`
- Create: `web/src/components/DirectorPanel.tsx`, `web/src/components/ReviewView.tsx`, `web/src/review.ts` (+ `review.test.ts`)

**Interfaces:**
- Consumes: API dan event di Global Constraints.
- Produces:
  - `api.ts`:
    - `approveTask(id)`;
    - `retryTask(id, profileId?, note?)`;
    - `getDirector(prodId)`, `startDirector(prodId, profileId)`, `stopDirector(prodId)`, `sendDirectorMessage(prodId, text)`;
    - `createProduction` dengan `directorProfileId`;
    - tipe `ChatMessage` dan `DirectorInfo`;
    - `TaskInfo` dengan `retryNote`, `reviewRounds`, dan `awaitingApproval`;
    - `parseEvent` menerima `chat` dan `director`.
  - `review.ts`:
    - `parseReview(text): Review | null` (toleran: field yang salah diabaikan);
    - `issuesByRole(review): {role, issues}[]`;
    - `revisionNote(issues): string`, dengan baris `- <target>: <problem> → <fix>` seperti mesin.
  - TaskPanel:
    - **Setujui** untuk `needs_you`. Galat 409 tampil di panel.
    - Banner `Menunggu persetujuan akhir` untuk `awaitingApproval`.
    - Ulangi punya kolom `Catatan untuk percobaan berikutnya (opsional)`.
    - `retryNote` tugas tampil sebagai `Catatan percobaan ini`.
    - Tugas review menampilkan ReviewView, dari `/api/productions/<id>/files/review.json`:
      - keputusan, skor per aspek, dan ronde (`revisi ke-<reviewRounds> dari 3`);
      - issue per peran, tiap peran dengan tombol `Minta revisi ke <Nama peran>`;
      - tombol itu membuka catatan yang sudah terisi `revisionNote` dan bisa diedit, lalu memanggil `retryTask` untuk tugas peran itu.
  - DirectorPanel, di sisi kanan board saat tidak ada tugas terpilih, dengan tombol `Director` di kepala board untuk membukanya:
    - **Tanpa Director:** pilih profil, lalu `Mulai Director`.
    - **Berjalan:**
      - daftar pesan (pemilik di kanan, Director di kiri, sistem kecil abu-abu), otomatis gulir ke bawah;
      - kotak pesan dan `Kirim`;
      - `Lihat terminal`, yang menampilkan komponen Terminal sesi Director;
      - `Hentikan Director`.
    - **`ended`:** `Director berhenti`, riwayat pesan, dan `Mulai lagi`.
    - Pesan dan state diperbarui dari event `chat` dan `director`.
  - Form produksi: pilihan `Director (opsional)` berisi daftar profil dengan bawaan "Tanpa Director".

- [ ] Tes gagal: `review.test.ts` (`parseReview` toleran, `issuesByRole`, dan `revisionNote` persis), `api.test.ts` (`parseEvent` untuk `chat` dan `director`; body `retryTask` dengan note), dan `board.test.ts` (`canApprove(t)` benar hanya untuk `needs_you`).
- [ ] Jalankan `npx vitest run`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `npx vitest run` dan `npx tsc --noEmit`. Expected: PASS.
- [ ] Commit `feat: approve, retry notes, review view and director chat in the UI`.

### Task 8: README dan E2E (controller)

- [ ] README:
  - Reviewer, `review.json`, ronde revisi, persetujuan akhir, Setujui, dan Ulangi dengan catatan;
  - Director: mulai dan hentikan, chat, pemberitahuan, perintah, dan batasannya;
  - perintah `say`, `director`, dan `render probe` di tabel;
  - izin `render probe`;
  - team bawaan dengan tahap review dan upgrade team bawaan;
  - "Hasil verifikasi E2E Plan 6";
  - perbarui sisa pekerjaan.
- [ ] E2E langsung:
  - produksi Explainer Pendek sampai Reviewer;
  - bila Reviewer minta revisi, peran yang disebut mengulang dengan catatan;
  - persetujuan akhir dari UI, dan aset draf menjadi aktif;
  - Director dimulai dari board: menyapa lewat `say`, menerima pemberitahuan, menjawab pesan pemilik, dan `director status`;
  - Setujui pada kartu `partly` (mis. Narrator).
- [ ] Commit `docs: Plan 6 reviewer, director and E2E results`.

## Urutan dan paralel

- **Gelombang A** (paralel, worktree terpisah): Task 1, Task 2, Task 4, Task 7.
- **Task 3** setelah Task 1 dan Task 2 digabung.
- **Gelombang B:** Task 5 setelah Task 3 (dan Task 4) digabung. Task 6 setelah Task 5 digabung (paket server yang sama).
- **Lalu:** review akhir seluruh branch dan Task 8.

## Di luar cakupan

- Model multimodal yang menonton video langsung. Reviewer memakai `render frames` dan `render probe`; agent yang bisa melihat gambar membaca lembar kontaknya.
- Publisher dan ekspor (Plan 7). Team bawaan belum punya tahap Publisher.
- Director yang memulai atau membatalkan produksi, mengubah team, atau mengerjakan file produksi.
- Tahap review di tengah alur selain setelah Composer (bisa diatur lewat editor team, tetapi team bawaan hanya punya satu).
- Batas paralel atau retry otomatis yang bisa diatur dari UI.
