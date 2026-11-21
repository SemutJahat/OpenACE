# OpenACE Ekspor + Unggah YouTube — Rencana Implementasi (Plan 7 dari 7)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Setelah pemilik menyetujui hasil akhir, Publisher menyusun paket siap unggah per platform di `export/<platform>/`: video master atau slide, teks platform, dan `.srt` untuk YouTube. Tiap paket bisa diunduh sebagai zip. Pemilik bisa mengunggah paket YouTube Shorts langsung ke kanalnya lewat OAuth + YouTube Data API v3 (resumable upload). Unggahan hanya terjadi kalau pemilik mengklik, dengan status *private* atau *unlisted*.

**Architecture:**
- **Publisher = agent + alat deterministik.**
  - Agent Publisher menulis teks per platform ke `export/<platform>/post.json`.
  - Lalu ia menjalankan `openace export pack --platform <id>`. Server memvalidasi `post.json` terhadap batas platform, mengecek durasi video, menyalin video atau slide, membuat `subtitles.srt` dari `audio/alignment.json`, menulis file teks, lalu menulis `files.json` (manifes) dan mendaftarkan semua file sebagai artefak.
  - Output wajib peran Publisher adalah `export/*/files.json`, jadi tugas hanya selesai kalau `pack` benar-benar sudah dijalankan.
- **Tahap `publish`** ditambahkan setelah `review` di team bawaan Explainer Pendek, Cerita Pendek, Carousel, dan Clone & Reproduce. Karena Reviewer berhenti di persetujuan akhir, Publisher baru jalan setelah pemilik menekan Setujui. Team bawaan yang belum diubah pemilik di-upgrade otomatis.
- **Zip** dialirkan langsung dari `export/<platform>/` lewat `archive/zip`, hanya berisi file biasa, tanpa symlink.
- **YouTube:**
  - Paket baru `internal/tools/youtube` berisi OAuth (PKCE, redirect loopback), refresh token, kanal, revoke, dan resumable upload.
  - Pemilik memasukkan OAuth client (jenis *Desktop app*) miliknya di halaman Agent. Client secret dan refresh token disegel di tabel kredensial yang sudah ada, dan tidak pernah dikembalikan ke UI maupun agent.
  - Unggahan berjalan di goroutine server, tercatat di tabel `youtube_uploads`, dan progresnya dikirim lewat event `youtubeUpload`.
  - Agent tidak punya perintah unggah apa pun.
- **UI:**
  - Panel **Ekspor** di papan produksi: daftar paket, unduh zip, dan unggah ke YouTube.
  - Bagian **YouTube** di halaman Agent.
  - Halaman **Galeri** berisi hasil akhir dan paket ekspor (§6.11).

**Tech Stack:**
- Go 1.27 tanpa dependensi baru (`net/http`, `archive/zip`, `crypto/sha256`).
- React 19 + Vite + TS yang sudah ada.

**Spec:** `docs/superpowers/specs/2026-11-21-openace-design.md` §6.3 (Publisher), §6.5 (alur dengan Publisher), §6.9 (ekspor dan YouTube), §6.11 (Galeri), §6.12 (token YouTube terenkripsi, kunci tidak sampai ke agent), dan milestone 7.

**Base:** branch `feat/export-youtube` dari `main` (377146d, sesudah PR #6).

## Global Constraints

- Semua aturan Plan 1–6 tetap berlaku:
  - loopback, validasi Host, CrossOriginProtection, JSON camelCase;
  - teks UI dan error dalam Bahasa Indonesia;
  - path agent lewat `store.SafeJoin` / `os.Root`;
  - kunci tidak pernah sampai ke agent, ke log, atau ke respons API;
  - socket agent memeriksa sesi + token;
  - alat agent didaftarkan lewat `agentTools` dari `init`, dan rute HTTP lewat `apiRoutes` dari `init`.
- **ID platform** (sama dengan form produksi): `youtube-shorts`, `instagram`, `facebook`, `tiktok`. Folder paket: `export/<id>/`.
- **`export/<platform>/post.json`** (ditulis Publisher, maksimal 64 KiB, UTF-8). Panjang dihitung dalam rune:
  - `youtube-shorts`: `{"title": string, "description": string, "tags": [string]}`.
    - `title` wajib, 1–100 rune.
    - `description` maksimal 5000 byte.
    - Tidak boleh ada `<` atau `>` di `title` maupun `description`.
    - Tiap tag 1–100 rune tanpa koma. Panjang total semua tag ditambah satu per pemisah maksimal 500.
  - `instagram`, `tiktok`, `facebook`: `{"caption": string, "hashtags": [string]}`.
    - `caption` wajib, tidak kosong.
    - Hashtag ditulis tanpa `#`. Tiap hashtag 1–100 rune dan tanpa spasi, koma, atau `#`.
    - Panjang `caption` + `"\n\n"` + hashtag (masing-masing diberi `#`, dipisah spasi) maksimal 2200 rune.
    - Instagram: maksimal 30 hashtag.
  - Field lain ditolak (`DisallowUnknownFields`).
  - Galat validasi menyebut field dan batasnya, misalnya `post.json tidak sah: title lebih dari 100 karakter`.
- **Durasi maksimal video per platform** (detik): `youtube-shorts` 180, `instagram` 180, `facebook` 90, `tiktok` 600. Video yang lebih panjang ditolak dengan galat `video <n> detik melebihi batas <platform> <max> detik`. Video tidak dipotong.
- **Isi paket yang ditulis `pack`:**
  - `youtube-shorts`: `video.mp4`, `title.txt`, `description.txt`, `tags.txt` (tag dipisah `, `), `subtitles.srt` (hanya kalau alignment ada), dan `files.json`. Wajib ada video; tanpa video → `paket youtube-shorts butuh video`.
  - `instagram`, `tiktok`, `facebook`: `video.mp4` dan/atau `slide-01.png`, `slide-02.png`, … (urut nama sumber), `caption.txt` (caption + baris kosong + hashtag), dan `files.json`.
  - `post.json` tetap ada di paket.
  - `files.json`: `{"platform": "<id>", "files": [{"name": "video.mp4", "bytes": 123}], "seconds": 22.0, "srt": true, "packedAt": "<RFC3339>"}`. `seconds` hanya ada kalau ada video.
  - File lama di folder paket yang tidak ditulis ulang dan bukan `post.json` dihapus sebelum menulis, supaya paket ulang tidak menyisakan slide lama.
- **Sumber media `pack`:**
  - `--video <file>`, default `renders/video.mp4` kalau ada.
  - `--slides <glob>`, default `slides/*.png` kalau ada yang cocok.
  - `--alignment <file>`, default `audio/alignment.json` kalau ada.
  - Minimal satu media harus ada, kalau tidak → `tidak ada video atau slide untuk dipaketkan`.
  - Maksimal 20 slide.
- **SRT** dibuat dari `alignment.json` (`{"words":[{"text","start","end"}]}`, detik dari awal video):
  - Kata dikelompokkan berurutan menjadi cue.
  - Cue ditutup sebelum kata berikutnya kalau teks cue akan melebihi 42 rune, durasinya akan melebihi 3,0 detik, atau jeda ke kata berikutnya lebih dari 0,6 detik.
  - Waktu `HH:MM:SS,mmm`, nomor cue mulai dari 1, baris kosong antar cue, akhir baris `\n`.
  - Kata dengan `end < start` atau waktu negatif → `alignment tidak sah`.
- **Izin alat:** `export pack` hanya untuk peran yang punya skill `export-package`. Origin artefak: `tool:export`.
- **Platform produksi kosong:** Publisher memakai `youtube-shorts`, `instagram`, `facebook`, dan `tiktok` untuk video, serta `instagram`, `facebook`, dan `tiktok` untuk carousel (ditulis di skill dan instruksi peran, bukan dipaksa server).
- **Zip:**
  - `GET /api/productions/{id}/export/{platform}/zip` → `application/zip`, `Content-Disposition: attachment; filename="<judul-slug>-<platform>.zip"`.
  - Isinya file biasa di `export/<platform>/` (tanpa subfolder, tanpa symlink).
  - Platform tidak dikenal → 400. Folder tidak ada atau kosong → 404 `paket belum ada`.
  - Slug judul: huruf kecil, `[a-z0-9]` dan `-`, maksimal 60 karakter, fallback `produksi`.
- **Kredensial YouTube** (tabel `credentials` yang sudah ada, nilai disegel `secrets.Box`):
  - Provider `youtube-client` berisi JSON `{"clientId","clientSecret"}`.
  - Provider `youtube-token` berisi JSON `{"refreshToken","scope"}`.
  - Keduanya tidak termasuk `credentialProviders`, jadi tidak muncul di daftar kredensial biasa.
  - Setting `youtube.channel` = judul kanal dan `youtube.channelId` = ID kanal (tidak rahasia).
- **OAuth:**
  - Endpoint default: auth `https://accounts.google.com/o/oauth2/v2/auth`, token `https://oauth2.googleapis.com/token`, revoke `https://oauth2.googleapis.com/revoke`, API `https://www.googleapis.com/youtube/v3`, upload `https://www.googleapis.com/upload/youtube/v3/videos`.
  - Scope: `https://www.googleapis.com/auth/youtube.upload https://www.googleapis.com/auth/youtube.readonly`.
  - Parameter: `access_type=offline`, `prompt=consent`, `code_challenge_method=S256`, dan `state` 32 byte acak base64url.
  - Verifier PKCE 64 karakter base64url dari byte acak.
  - State disimpan di memori server, sekali pakai, kedaluwarsa 10 menit, maksimal 8 state aktif (yang tertua dibuang).
  - `redirect_uri` = `http://<host>/api/youtube/callback`. `<host>` diambil dari Host permintaan connect (sudah pasti loopback), dengan `localhost` diganti `127.0.0.1`.
- **Unggahan YouTube:**
  - `POST /api/productions/{id}/youtube` dengan body `{"privacy":"private"|"unlisted","madeForKids":bool,"syntheticMedia":bool}`.
  - Butuh `export/youtube-shorts/files.json`, `video.mp4`, dan `post.json` yang sah.
  - Metadata: `snippet{title, description, tags, categoryId:"22", defaultLanguage: <bahasa produksi>}` dan `status{privacyStatus, selfDeclaredMadeForKids, containsSyntheticMedia}`.
  - Satu unggahan aktif (`queued`/`uploading`) per produksi. Yang kedua → 409 `unggahan YouTube sedang berjalan`.
  - YouTube belum tersambung → 409 `YouTube belum tersambung di halaman Agent`.
  - Chunk 8 MiB (kelipatan 256 KiB). Kesalahan sementara (jaringan, 5xx, 429) dipulihkan dengan menanyakan offset (`Content-Range: bytes */<total>`), maksimal 5 kali dengan jeda 1, 2, 4, 8, 16 detik.
  - `invalid_grant` saat refresh → token dihapus, unggahan `failed` dengan `Sambungan YouTube kedaluwarsa atau dicabut; sambungkan ulang di halaman Agent`.
  - Unggahan yang masih `queued`/`uploading` saat server start menjadi `failed` dengan `server berhenti saat mengunggah`. Tidak ada lanjut otomatis antar restart.
- **Tabel `youtube_uploads`** (migrasi ke-9, `user_version` 8 → 9): `id TEXT PK, production_id TEXT NOT NULL, privacy TEXT NOT NULL, status TEXT NOT NULL` (`queued|uploading|done|failed`)`, video_id TEXT NOT NULL DEFAULT '', error TEXT NOT NULL DEFAULT '', bytes_sent INTEGER NOT NULL DEFAULT 0, bytes_total INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL`, plus indeks `(production_id, created_at)`.
- **Event `youtubeUpload`** berisi `uploadJSON`: `{id, productionId, privacy, status, videoId, error, bytesSent, bytesTotal, createdAt, updatedAt}`. Selama upload, event dikirim paling sering sekali per 500 ms.
- **Tautan hasil:** `https://youtu.be/<videoId>`.

## Review Focus

1. **`post.json` buatan agent melanggar batas** (judul 140 karakter, 35 hashtag Instagram, field salah ketik). `pack` harus menolak dengan pesan yang menyebut field dan batasnya, supaya agent bisa memperbaikinya sendiri. Tidak boleh ada paket setengah jadi yang lolos sebagai `done`. → tes di Task 2 dan Task 3.
2. **Folder `export/` berisi symlink atau subfolder** (agent menulis `export/youtube-shorts/x -> ~/.ssh/id_rsa`). Zip tidak boleh membaca keluar folder produksi, dan `pack` tidak boleh menulis lewat symlink. → tes di Task 3 dan Task 6.
3. **Jaringan putus di tengah unggahan.** Unggahan harus melanjutkan dari offset yang dilaporkan server dan tidak mengulang dari nol. Kalau server OpenACE berhenti, unggahan tidak boleh tertinggal di status `uploading` selamanya. → tes di Task 5 dan Task 6.
4. **Refresh token kedaluwarsa** (OAuth consent screen dalam mode *Testing* membuat token mati setelah 7 hari) atau dicabut. Status di halaman Agent harus menjadi "belum tersambung", dengan pesan yang menyuruh menyambung ulang, bukan galat 500 yang samar. → tes di Task 5 dan Task 6.
5. **Klik ganda tombol Unggah, atau callback OAuth diputar ulang.** Unggahan kedua untuk produksi yang sama → 409. State OAuth yang sudah dipakai atau kedaluwarsa → halaman galat tanpa menyimpan token. → tes di Task 6.

---

## Peta file

| File | Task | Isi |
|---|---|---|
| `internal/store/youtube.go`, `store.go` (migrasi) | 1 | tabel dan fungsi unggahan |
| `internal/export/` (baru) | 2 | validasi `post.json`, SRT, susun paket |
| `internal/server/tools_export.go`, `internal/agentcli/agentcli.go`, `cmd/openace/main.go` (daftar perintah) | 3 | alat agent `export pack` |
| `internal/skills/builtin/export-package/`, `internal/catalog/roles.go`, `teams.go`, `prompt.go` | 4 | skill, peran Publisher, tahap publish |
| `internal/tools/youtube/` (baru) | 5 | klien OAuth + unggah |
| `internal/server/export_api.go`, `youtube_api.go`, `server.go` (Config), `cmd/openace/main.go` (wiring) | 6 | API ekspor, zip, YouTube |
| `web/src/api.ts`, `components/ExportPanel.tsx`, `components/YouTubeSettings.tsx`, `pages/Gallery.tsx`, `Board.tsx`, `Agents.tsx`, `App.tsx` | 7 | UI |
| `README.md` | 8 | dokumentasi + E2E |

Gelombang paralel (worktree terpisah, file tidak bersinggungan): **[1, 2, 4, 5]** → **[3, 6]** → **[7]** → **[8]**. Task 3 dan 6 sama-sama mengubah `cmd/openace/main.go` di baris yang berbeda (daftar perintah vs wiring Config); konflik merge diselesaikan controller.

---

### Task 1: Store unggahan YouTube

**Files:**
- Modify: `internal/store/store.go` (migrasi ke-9)
- Create: `internal/store/youtube.go`, `internal/store/youtube_test.go`
- Modify: `internal/store/upgrade_test.go` (versi skema 9)

**Interfaces — Produces:**
- `type YouTubeUpload struct { ID, ProductionID, Privacy, Status, VideoID, Error string; BytesSent, BytesTotal int64; CreatedAt, UpdatedAt time.Time }`
- `func (s *Store) CreateYouTubeUpload(ctx, u YouTubeUpload) (YouTubeUpload, error)`: mengisi ID (format ID yang sudah dipakai store), CreatedAt dan UpdatedAt. Status `queued`. Kalau produksi itu sudah punya unggahan `queued`/`uploading` → `ErrUploadActive` (variabel baru), dicek dalam satu transaksi.
- `func (s *Store) UpdateYouTubeUpload(ctx, id string, fn func(*YouTubeUpload)) (YouTubeUpload, error)`: baca–ubah–tulis dalam transaksi, UpdatedAt diisi.
- `func (s *Store) GetYouTubeUpload(ctx, id) (YouTubeUpload, error)` (`ErrNotFound`)
- `func (s *Store) ListYouTubeUploads(ctx, productionID string) ([]YouTubeUpload, error)`: terbaru dulu.
- `func (s *Store) FailInterruptedUploads(ctx, msg string) (int, error)`: semua `queued`/`uploading` → `failed` dengan `error = msg`.

- [ ] **Step 1:** Tulis tes:
  - `TestYouTubeUploadLifecycle`: create → update status `uploading`/bytes → get → list (urutan terbaru dulu).
  - `TestYouTubeUploadOneActive`: create kedua untuk produksi sama → `ErrUploadActive`; setelah yang pertama `done`, create berhasil.
  - `TestFailInterruptedUploads`: dua aktif dan satu `done` → `n == 2`, yang `done` tidak berubah.
  - Ubah tes versi skema menjadi 9.
- [ ] **Step 2:** `go test ./internal/store/` → FAIL.
- [ ] **Step 3:** Implementasi migrasi dan fungsi sesuai Global Constraints.
- [ ] **Step 4:** `go test -race ./internal/store/` → PASS.
- [ ] **Step 5:** Commit `feat(store): youtube uploads table`.

### Task 2: Paket `internal/export`

**Files:**
- Create: `internal/export/post.go`, `srt.go`, `pack.go`, `export_test.go`

**Interfaces — Produces:**
- `var Platforms = []string{"youtube-shorts", "instagram", "facebook", "tiktok"}`, `func KnownPlatform(id string) bool`, `func MaxSeconds(id string) float64`.
- `type Post struct { Title, Description string; Tags []string; Caption string; Hashtags []string }`
- `func ParsePost(platform string, data []byte) (Post, error)`: memakai struct JSON per platform dengan `DisallowUnknownFields`, ukuran maksimal 64 KiB. Galatnya `ErrInvalidPost` dibungkus dengan pesan `post.json tidak sah: …`.
- `func SRT(alignmentJSON []byte) ([]byte, error)`: aturan cue di Global Constraints; galat `ErrBadAlignment` (`alignment tidak sah`).
- `type Media struct { Video string /* abs, boleh "" */; VideoSeconds float64; Slides []string /* abs, urut */; Alignment []byte /* boleh nil */ }`
- `type Manifest struct { Platform string; Files []FileInfo; Seconds float64 \`json:"seconds,omitempty"\`; SRT bool; PackedAt time.Time }`, `type FileInfo struct { Name string; Bytes int64 }` (JSON camelCase).
- `func Pack(dir *os.Root, platform string, post Post, m Media, now time.Time) (Manifest, error)`:
  - `dir` adalah `os.Root` untuk `export/<platform>/` (dibuka pemanggil).
  - Menghapus file lama selain `post.json`. Subfolder dan symlink → galat `folder paket berisi <nama> yang bukan file biasa`.
  - Menyalin media dan menulis file teks serta `files.json` sesuai Global Constraints.
  - Semua penulisan lewat `dir`, jadi tidak bisa keluar lewat symlink.
  - Memeriksa batas durasi dan aturan "youtube-shorts butuh video" sebelum menulis apa pun.

- [ ] **Step 1:** Tulis tes tabel:
  - `TestParsePostYouTube`: judul 100 rune lolos, 101 gagal dengan pesan `title`; `<` ditolak; deskripsi 5001 byte gagal; tag berkoma gagal; total tag 501 gagal; field asing gagal.
  - `TestParsePostCaption`: Instagram 31 hashtag gagal, TikTok 31 lolos; panjang gabungan 2200 lolos dan 2201 gagal; hashtag `#x` atau berspasi gagal; caption kosong gagal.
  - `TestSRT`: tiga kata rapat → satu cue `00:00:00,000 --> 00:00:00,900`; jeda 0,7 s memecah cue; batas 42 rune dan 3 s memecah cue; `end < start` → `ErrBadAlignment`; daftar kata kosong → keluaran kosong.
  - `TestPackYouTube`: menulis `video.mp4`, `title.txt`, `description.txt`, `tags.txt`, `subtitles.srt`, `files.json`; isi manifes cocok.
  - `TestPackCarousel`: tiga slide jadi `slide-01..03.png` dan `caption.txt` berisi `caption\n\n#a #b`.
  - `TestPackRemovesStale`: paket ulang dengan 2 slide menghapus `slide-03.png`, dan `post.json` tetap ada.
  - `TestPackTooLong`: facebook dengan video 91 s → galat batas, dan folder tidak berubah.
  - `TestPackRefusesSymlink`: symlink di folder paket → galat, dan target symlink tidak tersentuh.
  - `TestPackYouTubeNeedsVideo`.
- [ ] **Step 2:** `go test ./internal/export/` → FAIL.
- [ ] **Step 3:** Implementasi.
- [ ] **Step 4:** `go test -race ./internal/export/` → PASS.
- [ ] **Step 5:** Commit `feat(export): platform post validation, srt and packing`.

### Task 3: Alat agent `openace export pack`

**Files:**
- Create: `internal/server/tools_export.go`, `internal/server/tools_export_test.go`
- Modify: `internal/agentcli/agentcli.go` (+ tes), `cmd/openace/main.go` (tambah `export` ke daftar perintah agent dan `usage`)

**Interfaces:**
- Consumes: `export.ParsePost`, `export.Pack`, `export.KnownPlatform`, `export.MaxSeconds` (Task 2); `agentToolTask`, `recordArtifact`, `detachedToolContext`, `inputFile`, dan `s.cfg.Render.Probe` yang sudah ada.
- Produces:
  - aksi socket `export-pack` dengan body `{platform, video?, slides?, alignment?}`;
  - respons `export.Manifest` (JSON), ditambah `"warnings": []string` (mis. `alignment tidak ada, subtitles.srt tidak dibuat`).
  - CLI: `openace export pack --platform <id> [--video <file>] [--slides <glob>] [--alignment <file>]`, mencetak manifes ber-indentasi.
  - `waitFor("export-pack")` = `renderWait`.

- [ ] **Step 1:** Tulis tes server (pakai helper tes alat render/tts yang sudah ada untuk sesi palsu dan Render palsu):
  - `TestExportPackRegistersArtifacts`: semua file paket terdaftar dengan origin `tool:export`, dan `files.json` ada.
  - `TestExportPackForbidden`: peran tanpa `export-package` → 403.
  - `TestExportPackBadPost`: 400 dengan pesan `post.json tidak sah: title …`.
  - `TestExportPackUnknownPlatform`: 400 `platform tidak dikenal: <id>`.
  - `TestExportPackSymlinkedFolder`: `export/youtube-shorts` adalah symlink ke luar produksi → 400, dan tidak ada file yang ditulis di luar.
  - `TestExportPackProbeFails`: probe video gagal → 400 `file media tidak bisa dibaca`.
  - `TestExportPackNoAlignment`: sukses dengan warning dan `srt:false`.
  - Remotion belum siap dan ada video → 409 (`notReadyErr`). Kalau tanpa video (hanya slide), probe tidak dibutuhkan.
  - Tes agentcli: parsing flag, body yang dikirim, dan pesan pemakaian.
- [ ] **Step 2:** Jalankan → FAIL.
- [ ] **Step 3:** Implementasi:
  - Glob slide di-resolve di dalam produksi lewat `filepath.Glob` atas `SafeJoin` dari pola. Tiap hasil dicek dengan `inputFile`, lalu diurutkan.
  - Folder paket dibuat lalu dibuka dengan `os.OpenRoot` setelah memastikan `export/<platform>` bukan symlink (`Lstat` per elemen dari folder produksi).
  - Durasi diambil dari `Probe`.
  - Sesudah `Pack`, cek `toolStillCurrent`, lalu `recordArtifact` untuk tiap file manifes (path `export/<platform>/<name>`, kind `export`) dan untuk `files.json`.
- [ ] **Step 4:** `go test -race ./internal/server/ ./internal/agentcli/ ./cmd/openace/` → PASS.
- [ ] **Step 5:** Commit `feat: openace export pack agent tool`.

### Task 4: Skill `export-package`, peran Publisher, tahap publish

**Files:**
- Create: `internal/skills/builtin/export-package/SKILL.md`
- Modify: `internal/skills/skills_test.go` (daftar skill bawaan), `internal/catalog/roles.go`, `internal/catalog/teams.go`, `internal/catalog/prompt.go` (`usesLongTools`: tambah `export-package`), tes katalog dan library
- Modify: `internal/skills/builtin/platform-specs/SKILL.md` (tambah baris Facebook Reels: 9:16, 1080x1920, 15–30 detik, maksimal 90 detik; caption 2.200 karakter). Versi lama skill ini ditambahkan ke daftar versi lama di `internal/skills/upgrade.go` (pola yang sama dengan `review-rubric` di Plan 6, dengan testdata) supaya salinan pemilik yang belum diubah ikut diperbarui.

**Interfaces — Produces:**
- Skill `export-package` (frontmatter `name`, `description` satu kalimat). Isinya:
  - langkah kerja: baca brief, naskah, `review.json`, dan `platform-specs`; tentukan platform dari daftar platform produksi (`"$OPENACE_BIN" task show`) atau default di Global Constraints;
  - format `post.json` per platform persis seperti di Global Constraints, dengan contoh;
  - perintah `"$OPENACE_BIN" export pack --platform <id>` per platform;
  - cara memperbaiki galat `post.json tidak sah` lalu menjalankan pack lagi;
  - larangan mengunggah sendiri dan larangan menyunting file paket selain `post.json`;
  - penutup `report --outcome done --note "paket: youtube-shorts, instagram"`.
- Peran `publisher`:
  - `Skills: {"export-package", "platform-specs"}`, `Outputs: {"export/*/files.json"}`.
  - Instruksi baru 3–5 kalimat: baca skill export-package; tulis `post.json` per platform; jalankan `export pack`; jangan mengunggah apa pun.
  - Versi lama (Instructions/Outputs/Skills persis yang sekarang ada di `roles.go`) ditambahkan ke `oldBuiltinRoles`.
- Team: `{ID: "publish", Role: "publisher", After: []string{"review"}}` ditambahkan di akhir explainer-pendek, cerita-pendek, carousel, dan clone-reproduce. Keempat versi Plan 6 (dengan review, tanpa publish) ditambahkan ke `oldBuiltinTeams`.
- Tidak perlu migrasi: `UpgradeBuiltinRoles` dan `UpgradeBuiltinTeams` yang sudah ada menangani upgrade.

- [ ] **Step 1:** Tulis tes:
  - Skill bawaan bertambah `export-package` dan frontmatter-nya sah.
  - Team bawaan video dan carousel diakhiri tahap `publish` setelah `review`, dan `Validate` lolos.
  - `TestUpgradeBuiltinTeams`: team versi Plan 6 di DB menjadi versi baru; team yang sudah diubah pemilik tidak tersentuh.
  - `TestUpgradeBuiltinRoles`: publisher lama menjadi baru, dan profil default tetap.
  - Skill `platform-specs` versi lama yang belum diubah ter-upgrade.
- [ ] **Step 2:** Jalankan → FAIL.
- [ ] **Step 3:** Implementasi.
- [ ] **Step 4:** `go test -race ./internal/catalog/ ./internal/skills/ ./internal/pipeline/` → PASS. Tes pipeline atau server yang menghitung tahap team bawaan disesuaikan kalau ikut berubah.
- [ ] **Step 5:** Commit `feat(catalog): publisher stage and export-package skill`.

### Task 5: Paket `internal/tools/youtube`

**Files:**
- Create: `internal/tools/youtube/oauth.go`, `upload.go`, `youtube_test.go`

**Interfaces — Produces:**
- `type Endpoints struct { Auth, Token, Revoke, API, Upload string }` dan `var Google = Endpoints{…}` (nilai di Global Constraints).
- `type Client struct { HTTP *http.Client; EP Endpoints; Sleep func(time.Duration) }`. `HTTP` nil berarti `http.DefaultClient` dengan timeout per permintaan 60 s untuk API, tanpa timeout total untuk unggahan. `Sleep` nil berarti `time.Sleep`.
- `type App struct { ClientID, ClientSecret string }`
- `func NewPKCE() (verifier, challenge string, err error)`, `func NewState() (string, error)`
- `func (c *Client) AuthURL(app App, redirect, state, challenge string) string`
- `func (c *Client) Exchange(ctx, app App, code, verifier, redirect string) (refresh, access, scope string, err error)`
- `func (c *Client) Access(ctx, app App, refresh string) (string, error)`: `invalid_grant` → `ErrRevoked`.
- `func (c *Client) Channel(ctx, access string) (id, title string, err error)`: `channels?part=snippet&mine=true`. Tanpa kanal → `ErrNoChannel` (`akun Google ini belum punya kanal YouTube`).
- `func (c *Client) Revoke(ctx, token string) error`
- `type Video struct { Title, Description string; Tags []string; CategoryID, Language, Privacy string; MadeForKids, Synthetic bool }`
- `func (c *Client) Upload(ctx, access func(context.Context) (string, error), file string, v Video, onProgress func(sent, total int64)) (videoID string, err error)`:
  - memulai sesi resumable (`uploadType=resumable&part=snippet,status`, header `X-Upload-Content-Type: video/mp4` dan `X-Upload-Content-Length`);
  - mengirim chunk 8 MiB dengan `Content-Range`; 308 → lanjut dari `Range`;
  - kesalahan sementara dipulihkan sesuai Global Constraints;
  - 401 → minta access token baru lewat `access` sekali, lalu ulang;
  - galat API diringkas sebagai `youtube: <reason>: <message>`, tanpa token di pesan.
- Galat `ErrRevoked`, `ErrNoChannel`.
- Ukuran chunk dan jeda bisa diubah lewat variabel paket untuk tes.

- [ ] **Step 1:** Tulis tes dengan `httptest.Server` palsu:
  - `TestAuthURL`: parameter lengkap (scope, PKCE S256, `access_type`, `prompt`, `state`, `redirect_uri`).
  - `TestPKCE`: challenge = base64url(SHA-256(verifier)) tanpa padding.
  - `TestExchange`: body form berisi `code_verifier` dan `grant_type=authorization_code`.
  - `TestAccessRevoked`: `{"error":"invalid_grant"}` → `ErrRevoked`.
  - `TestChannel` dan `TestChannelNone`.
  - `TestUploadChunks`: file 20 MiB dengan chunk kecil di tes → semua byte diterima berurutan dan videoID dikembalikan.
  - `TestUploadResumesAfter503`: server menjawab 503 di chunk kedua, query offset menjawab 308 `Range: bytes=0-N`, lalu unggahan lanjut dari N+1 tanpa mengirim ulang byte sebelumnya.
  - `TestUploadGivesUpAfterRetries`.
  - `TestUploadRefreshOn401`.
  - `TestUploadMetadata`: JSON snippet dan status sesuai `Video`.
  - `TestErrorsHideToken`: pesan galat tidak memuat access token.
- [ ] **Step 2:** Jalankan → FAIL.
- [ ] **Step 3:** Implementasi.
- [ ] **Step 4:** `go test -race ./internal/tools/youtube/` → PASS.
- [ ] **Step 5:** Commit `feat(youtube): oauth pkce and resumable upload client`.

### Task 6: API ekspor, zip, dan YouTube di server

**Files:**
- Create: `internal/server/export_api.go`, `internal/server/youtube_api.go`, tes untuk keduanya
- Modify: `internal/server/server.go` (`Config.YouTube *youtube.Client`; dokumentasi event `youtubeUpload` di `events.go`), `cmd/openace/main.go` (`YouTube: &youtube.Client{EP: youtube.Google}`)

**Interfaces:**
- Consumes: Task 1 (store), Task 2 (`export.KnownPlatform`, `ParsePost`, `Manifest`), Task 5 (klien). `s.Credential`-style buka segel, `secrets.Box.Seal`, `s.events.publish`.
- Produces (semua JSON camelCase):
  - `GET /api/productions/{id}/export` → `{"packages":[{"platform","manifest": Manifest|null, "files":[{"name","bytes"}]}], "uploads":[uploadJSON]}`. Hanya platform yang foldernya ada. File dibaca lewat `os.Root`, dan symlink dilewati.
  - `GET /api/productions/{id}/export/{platform}/zip` (Global Constraints).
  - `GET /api/youtube` → `{"clientSet":bool,"clientId":string,"connected":bool,"channel":string,"channelId":string}`. Client secret tidak pernah dikembalikan.
  - `PUT /api/youtube/client` `{clientId, clientSecret}`:
    - keduanya wajib dan tanpa spasi di tepi; `clientId` harus berakhiran `.apps.googleusercontent.com` → kalau tidak, 400;
    - mengganti client juga menghapus token dan setting kanal;
    - jawaban 204.
  - `DELETE /api/youtube/client` → hapus client, token, dan kanal (204).
  - `POST /api/youtube/connect` → `{"authUrl":…}`. Tanpa client → 409 `isi OAuth client YouTube dulu`.
  - `GET /api/youtube/callback?code&state` (atau `error`) → halaman HTML pendek berbahasa Indonesia:
    - sukses: `YouTube tersambung ke kanal <judul>. Tab ini boleh ditutup.`;
    - gagal: pesan alasannya, misalnya `state tidak dikenal atau kedaluwarsa` atau `Google menolak: <error>`.
    - Sukses menyimpan token tersegel dan setting kanal, lalu mengirim event `youtube` (status baru).
    - Judul kanal di-escape HTML.
  - `POST /api/youtube/disconnect` → revoke best-effort, lalu hapus token dan setting kanal (204).
  - `POST /api/productions/{id}/youtube` (Global Constraints) → 202 `uploadJSON`:
    - galat validasi → 400;
    - belum tersambung, paket belum ada, atau unggahan aktif → 409;
    - privacy selain `private`/`unlisted` → 400.
  - Runner unggahan:
    - goroutine dengan konteks turunan `s.ctx`, dicatat di `waitProcs` supaya `Close` menunggunya, dan dibatalkan saat `Close`;
    - status dari `queued` ke `uploading`, lalu progres ke `done` (videoID) atau `failed`;
    - `ErrRevoked` menghapus token;
    - `StartPipeline` memanggil `FailInterruptedUploads(ctx, "server berhenti saat mengunggah")` sebelum yang lain.

- [ ] **Step 1:** Tulis tes:
  - `TestExportList` (paket dengan dan tanpa manifes, symlink dilewati).
  - `TestExportZip`: isi zip = file biasa saja; symlink dan subfolder tidak ikut; nama file; 404 dan 400.
  - `TestYouTubeClientSecretNeverReturned`: GET tidak memuat secret; respons dan log tidak memuatnya.
  - `TestYouTubeConnectFlow` dengan Google palsu (`httptest`):
    - connect → authUrl memuat redirect `http://127.0.0.1:<port>/api/youtube/callback`;
    - callback dengan state benar → token tersimpan tersegel dan status `connected` dengan kanal;
    - callback yang sama diulang → halaman galat, dan token tidak berubah.
  - `TestYouTubeCallbackExpiredState`.
  - `TestYouTubeCallbackGoogleError` (`?error=access_denied`).
  - `TestUploadFlow`: unggahan sampai `done`; event `youtubeUpload` terkirim; daftar uploads di `GET export`.
  - `TestUploadSecondIs409`.
  - `TestUploadNotConnected409`.
  - `TestUploadRevokedClearsToken`.
  - `TestInterruptedUploadsFailOnStart`.
  - `TestUploadCanceledOnClose`.
- [ ] **Step 2:** Jalankan → FAIL.
- [ ] **Step 3:** Implementasi.
- [ ] **Step 4:** `go test -race ./internal/server/ ./cmd/openace/` → PASS.
- [ ] **Step 5:** Commit `feat(server): export packages, zip and youtube upload api`.

### Task 7: UI — panel Ekspor, YouTube di Agent, Galeri

**Files:**
- Modify: `web/src/api.ts` (+ `api.test.ts`): tipe `ExportInfo`, `ExportPackage`, `YouTubeStatus`, `UploadInfo`; fungsi `getExport`, `exportZipURL`, `getYouTube`, `saveYouTubeClient`, `deleteYouTubeClient`, `connectYouTube`, `disconnectYouTube`, `uploadYouTube`; tipe event `youtubeUpload` dan `youtube` di `useEvents`.
- Create: `web/src/components/ExportPanel.tsx`, `web/src/components/YouTubeSettings.tsx`, `web/src/pages/Gallery.tsx`, `web/src/exportView.ts` (+ `exportView.test.ts`: label platform, format ukuran, label status unggahan, `uploadPercent`).
- Modify: `web/src/pages/Board.tsx` (tombol **Ekspor** di kepala papan; panel di slot yang sama dengan DirectorPanel, saling menggantikan), `web/src/pages/Agents.tsx` (bagian YouTube), `web/src/App.tsx` (halaman `gallery` berlabel **Galeri** setelah Produksi), `web/src/styles.css`.

**Isi:**
- **ExportPanel:**
  - Per paket: label platform, daftar file dengan ukuran (tiap file bisa dibuka lewat `fileURL`), dan tautan **Unduh zip**.
  - Paket YouTube Shorts juga menampilkan judul dari `title.txt` dan kontrol unggah:
    - pilihan privasi (**Private** default, **Unlisted**);
    - kotak centang "Konten untuk anak" (default mati) dan "Berisi konten sintetis/AI yang realistis" (default menyala);
    - tombol **Unggah ke YouTube**, nonaktif saat belum tersambung (dengan teks "Sambungkan YouTube di halaman Agent") atau saat ada unggahan aktif;
    - catatan: "Proyek Google yang belum lolos audit hanya bisa mengunggah sebagai Private."
  - Riwayat unggahan: status, progres (`ProgressBar`), galat, dan tautan `https://youtu.be/<id>`. Diperbarui dari event `youtubeUpload`.
  - Kalau belum ada paket: "Belum ada paket. Paket dibuat Publisher setelah persetujuan akhir."
- **YouTubeSettings:**
  - Langkah singkat membuat OAuth client *Desktop app* di Google Cloud Console (aktifkan YouTube Data API v3, buat consent screen, tambahkan akunmu sebagai test user).
  - Input Client ID dan Client Secret (`type="password"`; nilai dikosongkan setelah disimpan, seperti kredensial lain), lalu tombol **Simpan** dan **Hapus**.
  - Status "Tersambung ke kanal …" atau "Belum tersambung".
  - **Sambungkan** membuka `authUrl` di tab baru. **Putuskan** memutus sambungan. Status dimuat ulang saat event `youtube` datang.
  - Catatan: "Consent screen dalam mode Testing membuat sambungan kedaluwarsa setelah 7 hari."
- **Galeri:** daftar produksi berstatus selesai atau yang punya paket, terbaru dulu.
  - Isi tiap item: judul, `<video>` dari `renders/video.mp4` kalau ada (kalau tidak, slide pertama), tautan zip per paket, dan tombol buka papan.
  - Data dari `listProductions` + `getExport` per produksi (maksimal 30 produksi terbaru).
- [ ] **Step 1:** Tulis tes vitest untuk `exportView.ts` dan fungsi api baru (URL, metode, body).
- [ ] **Step 2:** `npx vitest run` → FAIL.
- [ ] **Step 3:** Implementasi.
- [ ] **Step 4:** `npx vitest run`, `npx tsc --noEmit`, dan `npm run build` → PASS. Pulihkan `web/dist/.gitkeep`.
- [ ] **Step 5:** Commit `feat(web): export panel, youtube settings and gallery`.

### Task 8: README dan E2E

**Files:** `README.md`

- [ ] **Step 1:** Dokumentasikan:
  - tahap Publisher, `post.json`, `export pack`, dan isi paket per platform;
  - zip dan Galeri;
  - penyiapan YouTube (OAuth client Desktop, test user, scope);
  - batasan:
    - unggahan dari proyek yang belum diaudit selalu Private;
    - token mode Testing 7 hari;
    - kuota API;
    - `.srt` tidak diunggah otomatis;
    - video tidak dipotong;
    - unggahan tidak dilanjutkan setelah restart.
  - Perbarui tabel perintah, upgrade team, dan "Sisa pekerjaan" (Plan 7 selesai).
- [ ] **Step 2:** E2E langsung:
  - produksi Explainer Pendek sampai persetujuan akhir;
  - Publisher membuat paket keempat platform;
  - unduh zip dan periksa isinya (`unzip -l`, `ffprobe`, `.srt`);
  - Galeri menampilkan produksi;
  - kalau pemilik sudah menyiapkan OAuth client: sambungkan lalu unggah sebagai Private, dan pastikan videonya ada di YouTube Studio.
- [ ] **Step 3:** Tulis "Hasil verifikasi E2E Plan 7".
- [ ] **Step 4:** Commit `docs: Plan 7 export and youtube upload`.
