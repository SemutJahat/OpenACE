# OpenACE Cloner — Rencana Implementasi (Plan 5 dari 7)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Cloner bisa mengambil video, transkrip, dan metadata dari link YouTube, TikTok, dan Instagram dengan `openace fetch`, atau memakai video referensi yang pemilik unggah dari komputernya (ditranskrip dengan `openace transcribe`). Lalu Cloner menulis blueprint yang dipakai kru untuk membuat ulang kontennya lewat team "Clone & Reproduce". Asal tiap file dari luar dicatat sampai ke perpustakaan aset.

**Architecture:**
- **Paket `internal/tools/fetch`** menjalankan yt-dlp:
  - Metadata lewat `-J`. Subtitle atau auto-caption dari platform dipilih dari metadata. Audio diambil kalau perlu transkripsi. Video MP4.
  - Semua hasil ditulis ke `source/<platform>-<id>/` di produksi.
  - Paket ini juga mencari yt-dlp dan ffmpeg, serta memasang yt-dlp resmi (binary rilis GitHub, dicek SHA-256) ke `<home>/bin/` setelah pemilik menekan tombol.
- **Paket `internal/tools/stt`:** klien ElevenLabs Scribe (`POST /v1/speech-to-text`) untuk video tanpa subtitle. Kuncinya kunci `elevenlabs` yang sudah ada dan tetap hanya dipakai server.
- **ffmpeg** diambil dari PATH. Kalau tidak ada, dipakai ffmpeg/ffprobe bawaan Remotion dari compositor di `<home>/remotion-template/node_modules`. Tanpa keduanya, fetch tetap bisa mengambil meta dan subtitle.
- **Provenance:**
  - Artefak punya kolom sumber (URL, kreator, waktu ambil).
  - Versi artefak baru tanpa sumber mewarisi sumber versi sebelumnya.
  - Menyimpan file ber-sumber ke perpustakaan aset membuat aset ber-origin `external` dengan URL-nya.
- **Produksi** menyimpan `sourceUrls` (link referensi dari form). Prompt tugas menampilkannya.
- **Video referensi lokal:**
  - Pemilik memilih file di form produksi. Browser mengunggahnya ke area unggahan sementara (`<home>/uploads/<token>/`) sebelum produksi dibuat.
  - Saat produksi dibuat, file dipindah ke `source/lokal-<nama>/` sebelum tugas mana pun mulai.
  - Agent tidak pernah diberi akses ke disk pemilik. Ia hanya melihat file yang sudah ada di folder produksi, dan mentranskripnya dengan `openace transcribe` (ffmpeg → audio → Scribe).
- **Team bawaan baru** `clone-reproduce`. Peran Cloner bawaan dan skill `content-blueprint` diperbarui untuk memakai `openace fetch`.

**Tech Stack:**
- Go 1.27 tanpa dependensi Go baru (`os/exec`, `net/http`, `mime/multipart`, `crypto/sha256`).
- yt-dlp (binary rilis resmi atau yang sudah terpasang di sistem), ffmpeg sistem atau bawaan Remotion, dan ElevenLabs Scribe model `scribe_v2`.
- React 19 + Vite + TS yang sudah ada.

**Spec:** `docs/superpowers/specs/2026-11-21-openace-design.md` (§6.3 Cloner, §6.4 `openace fetch`, §6.5 Clone & Reproduce, §6.10, §6.11 halaman Produksi/Aset/Agent, §6.14 aset dari Cloner), milestone 5. Provider STT diserahkan ke builder (§8): dipilih ElevenLabs Scribe karena kuncinya sudah ada.

**Base:** branch `feat/cloner` dari `main` (be1ae26, sesudah PR #4).

## Global Constraints

- Semua aturan Plan 1–4 tetap berlaku:
  - loopback, validasi Host, CrossOriginProtection, JSON camelCase;
  - teks UI dan error dalam Bahasa Indonesia;
  - path agent lewat `store.SafeJoin` / `os.Root`;
  - kunci tidak pernah sampai ke agent;
  - `detachedToolContext` + `toolStillCurrent` sebelum menulis output dan sebelum mendaftarkan artefak;
  - output alat didaftarkan otomatis sebagai artefak;
  - proses anak di grup proses sendiri, tanpa env `OPENACE_*`, dan seluruh grup dibunuh saat batas waktu, Hentikan atau Ulangi, dan server mati.
- **Link yang diterima:** skema `http`/`https` dengan host persis salah satu dari:
  - `youtube.com`, `www.youtube.com`, `m.youtube.com`, `youtu.be`;
  - `tiktok.com`, `www.tiktok.com`, `m.tiktok.com`, `vm.tiktok.com`, `vt.tiktok.com`;
  - `instagram.com`, `www.instagram.com`.

  Selain itu → 400 `tautan harus dari YouTube, TikTok, atau Instagram`. Produksi menerima paling banyak 5 link.
- **Izin fetch:** skill `content-blueprint`. Tanpa skill itu → 403 `peran ini tidak boleh memakai fetch`.
- **Perintah agent:** `openace fetch <url> [--meta] [--transcript] [--video] [--lang <kode>]`.
  - Tanpa flag berarti ketiganya. `--lang` kosong berarti bahasa asli video diutamakan (lihat Pemilihan subtitle); bahasa produksi lalu `en` jadi cadangan. *(Diubah saat eksekusi, ruling R18.)*
  - CLI mencetak folder hasil di baris pertama, lalu `transcript: captions|auto-captions|stt|none`.
  - Waktu tunggu socket 16 menit. URL yang bukan `http(s)://` → exit 2.
- **Aksi server `fetch`:**
  - Body: `{url, meta, transcript, video, lang}`.
  - Respons: `{dir, title, creator, duration, transcript, files:[...]}`. `transcript` bernilai `captions | auto-captions | stt | none`.
- **Folder hasil:** `source/<platform>-<id>/`.
  - `platform` ∈ `youtube | tiktok | instagram` (dari `extractor_key`, huruf kecil). `id` dari metadata, disaring ke `[A-Za-z0-9_-]`, maksimal 64 karakter.
  - Isi:
    - `meta.json` (selalu);
    - `transcript.json` dan `transcript.txt` (kalau transkrip diminta dan ada);
    - `audio.mp3` (kalau transkripsi STT dipakai);
    - `video.mp4` (kalau video diminta; `video.webm` hanya kalau tanpa ffmpeg tidak ada MP4).
  - Panggilan ulang menimpa file di folder yang sama, dan artefaknya naik versi.
- **`meta.json`:** `{"url":"<url diminta>","webpageUrl":"…","platform":"youtube","id":"…","title":"…","description":"…","creator":"<uploader | channel | creator>","creatorUrl":"…","uploadDate":"YYYYMMDD","duration":42.0,"viewCount":0,"likeCount":0,"commentCount":0,"tags":[],"hashtags":[],"fetchedAt":"<RFC3339 UTC>"}`. Field yang tidak ada dikosongkan (0, `""`, atau `[]`). `hashtags` diambil dari kata `#…` di deskripsi dan judul, tanpa duplikat.
- **`transcript.json`:** `{"source":"captions|auto-captions|stt","language":"id","segments":[{"start":0.0,"end":2.1,"text":"…"}]}` (detik). `transcript.txt` berisi satu segmen per baris, `[m:ss] teks`.
- **Pemilihan subtitle** dari metadata, dengan urutan:
  1. `subtitles` berbahasa `lang` (kunci yang sama dengan `lang` atau diawali `lang-`);
  2. `automatic_captions` berbahasa `lang` (utamakan `<lang>-orig`);
  3. `subtitles` `en`;
  4. `automatic_captions` `en`.

  *(R18, saat eksekusi: urutan di atas berlaku kalau `--lang` diisi. Tanpa `--lang`: subtitle manual berbahasa video (`language` di metadata), lalu auto-caption `*-orig`, lalu bahasa produksi manual/auto, lalu `en` manual/auto. Kalau unduhan subtitle gagal dan transkrip diminta, dipakai STT bila kunci dan ffmpeg ada. Siaran langsung ditolak.)*

  Yang terpilih diunduh tepat satu (`--write-subs` atau `--write-auto-subs`, `--sub-langs <kunci>`, `--sub-format vtt`). Kalau tidak ada sama sekali dan transkrip diminta, dipakai STT.
- **Parser VTT:** buang tag `<c>`, `<…>`, dan timestamp sebaris. Gabungkan baris yang berulang dari auto-caption YouTube yang bergulir (teks yang sudah ada di cue sebelumnya tidak ditulis lagi). Buang cue kosong.
- **STT (ElevenLabs Scribe):**
  - `POST https://api.elevenlabs.io/v1/speech-to-text` multipart: `model_id` (setting `stt.model`, default `scribe_v2`), `file` (audio.mp3), `language_code` (hanya kalau agent mengisi `--lang`; selain itu Scribe mendeteksi bahasa dan hasil deteksinya dicatat, R18), `timestamps_granularity=word`, `tag_audio_events=false`. Header `xi-api-key`.
  - Kata dengan `type` `word` dikelompokkan jadi segmen paling banyak 12 kata, dan segmen dipotong kalau jeda antar kata lebih dari 0,8 detik.
  - Kunci kosong → 400 `video ini tidak punya subtitle dan kunci ElevenLabs belum diisi untuk transkripsi`.
- **Argumen yt-dlp** selalu: `--ignore-config --no-playlist --no-cookies-from-browser --no-warnings --newline`, lalu `--` sebelum URL. Output memakai nama tetap di folder sementara `source/.fetch-<acak>/`, bukan judul. `--ffmpeg-location <dir>` kalau ffmpeg ditemukan.
  - **Video:**
    - dengan ffmpeg: `-f "bv*[ext=mp4][height<=1920]+ba[ext=m4a]/b[ext=mp4]/bv*+ba/b" --merge-output-format mp4`;
    - tanpa ffmpeg: `-f "b[ext=mp4]/b"`;
    - selalu `--max-filesize 500M`.
  - **Audio untuk STT:** `-f ba/b -x --audio-format mp3 --audio-quality 5`. Butuh ffmpeg; tanpa ffmpeg → 400 `ffmpeg dibutuhkan untuk transkripsi audio; pasang ffmpeg atau siapkan Remotion`.
- **Batas:**
  - Video dan STT ditolak kalau durasi lebih dari 1200 detik, dengan 400 `video lebih dari 20 menit; ambil meta dan subtitle saja`. Penolakan ini terjadi sebelum ada unduhan.
  - Waktu per langkah: meta 60 detik, subtitle 120 detik, audio + STT 420 detik, video 600 detik.
  - Seluruh aksi paling lama 900 detik (termasuk antre). Lewat batas → 504 `alat kehabisan waktu`.
  - Paling banyak 2 fetch berjalan bersamaan di seluruh server.
- **Artefak:** origin `fetch:<platform>`, dengan sumber `{url: webpageUrl, creator, fetchedAt}`. Semua file di folder hasil didaftarkan.
- **Progres ke kartu:** event `taskProgress` dengan `tool:"fetch"` dan `stage` ∈ `meta | captions | transcribe | download`. Persen dari progres unduh yt-dlp untuk `download`; tahap lain 0 lalu 100. Throttle sama dengan render (500 ms).
- **Prasyarat:**
  - **yt-dlp:**
    - Dicari di `<home>/bin/yt-dlp` (terkelola) lebih dulu, lalu `yt-dlp` di PATH.
    - Pemasangan mengunduh `https://github.com/yt-dlp/yt-dlp/releases/latest/download/<aset>` dan `SHA2-256SUMS` dari rilis yang sama. Aset: darwin → `yt-dlp_macos`, linux/amd64 → `yt-dlp_linux`, linux/arm64 → `yt-dlp_linux_aarch64`. OS lain → 400 `pemasangan otomatis yt-dlp tidak didukung di sistem ini; pasang sendiri`.
    - Unduhan maksimal 100 MiB. SHA-256 harus cocok dengan baris aset di `SHA2-256SUMS`. File ditulis ke file sementara di `<home>/bin/`, diberi mode 0755, lalu di-rename. Setelah itu `--version` harus berhasil.
    - Status: `absent | installing | ready | failed`, plus 200 baris log terakhir. Tombol yang sama memperbarui ke rilis terbaru.
  - **ffmpeg:** `ffmpeg` dan `ffprobe` di PATH (`source:"system"`). Kalau tidak ada, folder compositor Remotion `@remotion/compositor-<darwin-arm64|darwin-x64|linux-x64-gnu|linux-arm64-gnu>` di `<home>/remotion-template/node_modules` yang berisi keduanya (`source:"remotion"`). Selain itu kosong.
- **API pemilik:**
  - `GET /api/prereqs` → `{"ytdlp":{"path","version","managed":bool,"state","log":[]},"ffmpeg":{"path","source"}}`.
  - `POST /api/prereqs/yt-dlp/install` → 202 (berjalan dengan context server), 409 kalau sedang berjalan, 400 kalau OS tidak didukung.
  - Setting baru `stt.model` (diterima `PUT /api/settings`).
- **Produksi:** JSON dan body `POST /api/productions` mendapat `sourceUrls: []string`. Divalidasi dengan aturan link di atas, maksimal 5, tanpa duplikat, spasi dibuang.
- **Prompt tugas** menampilkan `Tautan referensi:` (satu per baris) di bagian brief kalau `sourceUrls` tidak kosong. Catatan alat lama menyebut `fetch` bisa sampai 15 menit, dan berlaku juga untuk peran ber-skill `content-blueprint`.
- **JSON artefak** mendapat `source: {url, creator, fetchedAt}`, atau `null` kalau tidak ada.
- **Aset dari luar:**
  - Menyimpan file ke aset, baik "Simpan ke aset" pemilik maupun `openace asset save` agent, menghasilkan `origin:"external"` dan `sourceUrl` kalau salah satu file punya artefak terbaru ber-sumber.
  - `creator` dan `fetchedAt` disimpan di `meta` versi aset.
  - Status tetap mengikuti aturan lama: pemilik → aktif, agent → draf.
- **Unggah video referensi (pemilik):**
  - `POST /api/uploads/source-video`: multipart, satu field `file` per permintaan.
    - Ekstensi `.mp4`, `.mov`, atau `.webm` (huruf kecil/besar), dan isinya harus cocok: `ftyp` di byte 4–7 untuk MP4/MOV, atau `1A 45 DF A3` di awal untuk WebM. Kalau tidak → 400 `file harus video MP4, MOV, atau WebM`.
    - Maksimal 500 MiB (`http.MaxBytesReader`). Lebih → 413 `video lebih dari 500 MiB`.
    - Disimpan ke `<home>/uploads/<token>/video.<ext>` beserta `upload.json` `{"fileName","size","uploadedAt"}`. `token` 16 byte acak dalam hex.
    - Respons `{"token","fileName","size"}`.
  - Unggahan yang lebih tua dari 24 jam dihapus saat server start dan sekali per jam.
  - `POST /api/productions` mendapat `sourceVideos: [token]` (maksimal 3, tanpa duplikat).
    - Sebelum tugas dibuat, tiap token dipindah ke `source/lokal-<nama>/video.<ext>`, ditambah `meta.json` `{"origin":"upload","fileName","size","duration","uploadedAt"}`. `duration` dari ffprobe kalau ada, selain itu 0.
    - `<nama>` dari nama file asli: huruf kecil, selain `[a-z0-9]` jadi `-`, `-` ganda dirapatkan, maksimal 40 karakter, kosong jadi `video`. Nama kembar diberi akhiran `-2`, `-3`, dst.
    - Token yang tidak ada atau sudah dipakai → 400 `video unggahan tidak ditemukan; unggah ulang`. Token terhapus setelah dipindah, jadi tidak bisa dipakai dua kali.
    - Kalau pembuatan produksi gagal, token yang belum dipindah tetap ada sampai kedaluwarsa.
  - File didaftarkan sebagai artefak origin `upload` tanpa sumber. `store.Production.SourceVideos` menyimpan path relatifnya, mis. `source/lokal-iklan-kopi/video.mp4`.
- **Perintah agent `openace transcribe <file> [--lang <kode>]`:**
  - Aksi `transcribe` dengan body `{file, lang}`, izin skill `content-blueprint` (403 `peran ini tidak boleh memakai transcribe`).
  - `file` relatif ke produksi lewat `store.SafeJoin`, harus file biasa berekstensi `mp4 mov webm mp3 wav m4a`. Selain itu → 400.
  - Durasi dari ffprobe di atas 1200 detik → 400 `video lebih dari 20 menit`.
  - Audio diambil dengan `ffmpeg -nostdin -hide_banner -y -i <abs> -vn -ac 1 -ar 44100 -b:a 128k <dir>/audio.mp3`, kecuali file sudah MP3. Tanpa ffmpeg → 400 `ffmpeg dibutuhkan untuk transkripsi audio; pasang ffmpeg atau siapkan Remotion`.
  - Lalu Scribe dan `Segments`. Hasilnya `transcript.json` (`source:"stt"`) dan `transcript.txt` di folder yang sama dengan `file`.
  - Batas 420 detik, berbagi semaphore 2 slot dengan fetch.
  - Respons `{dir, language, files}`. CLI mencetak `dir`. Waktu tunggu socket 16 menit.
  - Artefak origin `tool:transcribe`. Sumber diwarisi dari artefak `file` kalau ada (transkrip dari video fetch tetap "dari luar").
- **Prompt tugas** juga menampilkan `Video referensi (unggahan pemilik):` (satu path per baris) kalau `SourceVideos` tidak kosong.
- **Teks risiko** (form produksi saat ada link, dan dialog pasang yt-dlp), persis: `Mengunggah ulang naskah atau aset orang lain apa adanya bisa terkena klaim hak cipta (Content ID, takedown, strike) di platform tujuan. Mengunduh dari YouTube juga melanggar ketentuan layanan YouTube. Kamu yang memutuskan pemakaiannya; OpenACE mencatat asal tiap file dari luar.`
- **Team bawaan baru** `clone-reproduce` "Clone & Reproduce", video:
  - `clone` (cloner);
  - `script` (scriptwriter, setelah clone);
  - `design` (designer, setelah script, `outputs: ["design/style.md","design/*.png"]`) paralel dengan `narration` (narrator, setelah script);
  - `compose` (composer, setelah design dan narration).
- **Peran Cloner bawaan:** instruksi baru (Task 4). Cloner lama yang belum diubah diperbarui saat start lewat `UpgradeBuiltinRoles`, dengan aturan yang sama seperti Composer: `defaultProfileId` diabaikan saat membandingkan dan tetap dipertahankan.

## Review Focus

1. **Link berbahaya atau aneh.** Contohnya `http://127.0.0.1`, `file://`, host mirip (`youtube.com.evil.test`), playlist, dan URL berisi argumen yang diawali `-`. Semuanya ditolak sebelum yt-dlp jalan, atau diteruskan setelah `--` tanpa bisa jadi flag. Diuji di Task 1 (`TestAllowedURL`, `TestArgsEndWithURLAfterDashes`) dan Task 6 (`TestFetchRejectsBadURL`).
2. **yt-dlp palsu atau rusak saat dipasang.** SHA-256 yang tidak cocok, unduhan terlalu besar, atau binary yang gagal `--version` tidak boleh menggantikan binary lama. Diuji di Task 1 (`TestInstallRejectsBadChecksum`, `TestInstallKeepsOldOnFailure`).
3. **Video tanpa subtitle, tanpa kunci, atau tanpa ffmpeg.** Fetch memberi pesan yang menunjuk apa yang kurang, tetap menyimpan meta yang sudah didapat, dan tidak meninggalkan folder sementara. Diuji di Task 6 (`TestFetchNoCaptionsNoKey`, `TestFetchCleansTempDir`).
4. **Video panjang atau unduhan macet.** Durasi di atas 20 menit ditolak sebelum mengunduh. yt-dlp yang macet dibunuh beserta anak-anaknya saat batas waktu, Hentikan, atau Ulangi. Diuji di Task 1 (`TestRunKillsTreeOnTimeout`) dan Task 6 (`TestFetchRejectsLongVideo`, `TestFetchDroppedWhenStopped`).
5. **Unggahan yang bukan video atau berbahaya.** File `.mp4` yang isinya bukan video, file lebih dari 500 MiB, nama file berisi `../`, token milik produksi lain atau yang sudah dipakai, dan `openace transcribe ../../x.mp4` semuanya ditolak tanpa menulis apa pun di luar produksi. Diuji di Task 7 (`TestUploadRejectsFakeVideo`, `TestUploadTooLarge`, `TestUploadNameSanitized`, `TestUploadTokenSingleUse`, `TestTranscribeRejectsOutsidePath`).
6. **Asal file hilang di tengah jalan.** File dari fetch yang didaftarkan ulang agent lewat `artifact put`, atau disimpan ke aset, tetap tercatat dari luar beserta URL-nya. Diuji di Task 3 (`TestArtifactInheritsSource`) dan Task 6 (`TestSaveAssetFromFetchedIsExternal`).

---

### Task 1: Paket `internal/tools/fetch`

**Files:**
- Create: `internal/tools/fetch/locate.go`, `install.go`, `ytdlp.go`, `vtt.go`, `url.go`, dan tes `*_test.go`.

**Interfaces:**
- Produces:
  - `func AllowedURL(raw string) (string, error)`: URL yang sudah dirapikan, atau galat dengan pesan link di Global Constraints.
  - `type Tools struct { Home string; LookPath func(string) (string, error) /* nil = exec.LookPath */ }`
    - `(t *Tools) YtDlp(ctx) (path, version string, managed bool)`
    - `(t *Tools) FFmpegDir() (dir, source string)`
  - `type Installer struct { Home, BaseURL string /* "" = rilis GitHub latest */; Client *http.Client; GOOS, GOARCH string }`:
    - `Install(ctx) error`: satu yang berjalan; yang kedua → `ErrInstallRunning`. OS tidak didukung → `ErrUnsupportedOS`.
    - `Status() InstallStatus{State string; Log []string}`.
  - `type Runner struct { Bin, FFmpegDir string }`:
    - `Meta(ctx, url) (Meta, json.RawMessage, error)`: `Meta` berisi field `meta.json` beserta peta `Subtitles`/`AutoCaptions` (bahasa → ada).
    - `Captions(ctx, url, key string, auto bool, dir string) (vttPath string, err error)`
    - `Audio(ctx, url, dir) (mp3Path string, err error)`
    - `Video(ctx, url, dir string, onProgress func(percent int)) (path string, err error)`
  - `func PickCaption(m Meta, lang string) (key string, auto bool, ok bool)`
  - `func ParseVTT(r io.Reader) ([]Segment, error)` dengan `type Segment struct { Start, End float64; Text string }`.
  - `func WriteTranscript(dir string, source, lang string, segs []Segment) error`: menulis `transcript.json` dan `transcript.txt`.
  - `func FolderName(m Meta) string`: `<platform>-<id>` yang sudah disaring.
- Proses: grup proses sendiri. Saat context berakhir: SIGTERM ke grup, tunggu 3 detik, lalu SIGKILL ke grup dan semua grup keturunan. Pola sama dengan `internal/render/proc.go`; boleh dipindah ke paket bersama `internal/proc` kalau dipakai keduanya.

- [ ] Tes gagal (yt-dlp palsu berupa skrip shell yang mencatat argumennya; `httptest` untuk installer):
  - `TestAllowedURL`: tabel diterima/ditolak, termasuk `youtube.com.evil.test`, `http://127.0.0.1/x`, `file:///etc/passwd`, `ftp://youtube.com/x`, dan `-x`.
  - `TestArgsEndWithURLAfterDashes`: tiap perintah memuat `--ignore-config`, `--no-playlist`, dan `--no-cookies-from-browser`, dengan `--` tepat sebelum URL di posisi terakhir.
  - `TestPickCaption`: urutan pilihan di Global Constraints, termasuk `id-orig` dan fallback `en`.
  - `TestParseVTTRollingAutoCaptions`: VTT auto-caption YouTube yang bergulir menghasilkan segmen tanpa teks ganda dan tanpa tag.
  - `TestMetaFields`: JSON `-J` contoh menghasilkan field `meta.json` (creator dari `uploader`, lalu `channel`; hashtag dari deskripsi).
  - `TestFolderName`: id dengan karakter aneh disaring dan dibatasi 64.
  - `TestInstallVerifiesChecksum`, `TestInstallRejectsBadChecksum`, `TestInstallRejectsTooLarge`, `TestInstallKeepsOldOnFailure` (binary lama tetap ada kalau `--version` binary baru gagal), `TestInstallSingleFlight`, `TestInstallUnsupportedOS`.
  - `TestYtDlpPrefersManaged`, `TestFFmpegDirFallsBackToRemotion`.
  - `TestRunKillsTreeOnTimeout`: yt-dlp palsu yang menjalankan anak di grup proses baru; setelah context habis, keduanya mati.
  - `TestVideoProgress`: baris progres palsu → `onProgress` naik sampai 100.
- [ ] Jalankan `go test ./internal/tools/fetch/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: fetch package for yt-dlp, captions and installer`.

### Task 2: Paket `internal/tools/stt`

**Files:**
- Create: `internal/tools/stt/scribe.go`, `scribe_test.go`

**Interfaces:**
- Produces:
  - `type Client struct { BaseURL string /* "" = https://api.elevenlabs.io */; HTTP *http.Client }`
  - `func (c *Client) Transcribe(ctx, key, model, lang, file string) (Result, error)`, dengan `type Result struct { Language string; Words []Word }` dan `type Word struct { Text string; Start, End float64 }` (hanya `type` `word`).
  - `func Segments(words []Word) []Segment` dengan `type Segment struct { Start, End float64; Text string }` (sama bentuknya dengan `fetch.Segment`, tanpa saling impor; server yang mengonversi): aturan 12 kata atau jeda 0,8 detik.
  - Galat HTTP: 401 → `kunci ElevenLabs ditolak`; status lain → `transkripsi gagal: <status> <pesan>`. Kunci tidak pernah muncul di pesan galat.

- [ ] Tes gagal: `TestTranscribeSendsMultipart` (field multipart dan header `xi-api-key`), `TestTranscribeSkipsAudioEvents`, `TestSegmentsSplitOnPauseAndLength`, `TestErrorNeverContainsKey`.
- [ ] Jalankan `go test ./internal/tools/stt/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: ElevenLabs Scribe speech-to-text client`.

### Task 3: Store — sumber artefak dan link produksi

**Files:**
- Modify: `internal/store/store.go` (migrasi 7), `artifacts.go`, `productions.go`, `upgrade_test.go`, dan tes terkait.

**Interfaces:**
- Migrasi 7:

  ```sql
  ALTER TABLE artifacts ADD COLUMN source_url TEXT NOT NULL DEFAULT '';
  ALTER TABLE artifacts ADD COLUMN source_creator TEXT NOT NULL DEFAULT '';
  ALTER TABLE artifacts ADD COLUMN source_fetched_at TEXT NOT NULL DEFAULT '';
  ALTER TABLE productions ADD COLUMN source_urls TEXT NOT NULL DEFAULT '[]';
  ALTER TABLE productions ADD COLUMN source_videos TEXT NOT NULL DEFAULT '[]';
  ```

- Produces:
  - `store.Artifact` mendapat `Source ArtifactSource` dengan `type ArtifactSource struct { URL, Creator, FetchedAt string }`.
    - `PutArtifact` menyimpannya.
    - Versi baru dengan `Source.URL` kosong mewarisi sumber versi terbaru path yang sama.
    - Semua fungsi baca artefak mengembalikannya.
  - `func (s *Store) LatestArtifactSource(ctx, productionID, path string) (ArtifactSource, error)`.
  - `store.Production` mendapat `SourceURLs []string` dan `SourceVideos []string`. Create dan Get menyimpan serta membacanya (JSON di kolom `source_urls` dan `source_videos`).

- [ ] Tes gagal: `TestArtifactSourceStored`, `TestArtifactInheritsSource`, `TestProductionSourceURLs` (termasuk `SourceVideos`), dan perluasan `TestUpgradeFromPlan2` sampai `user_version` 7.
- [ ] Jalankan `go test ./internal/store/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: artifact source provenance and production source links`.

### Task 4: Katalog — Cloner, skill, team, dan prompt

**Files:**
- Modify: `internal/catalog/roles.go`, `library.go` (daftar instruksi lama), `teams.go`, `prompt.go`, `internal/skills/builtin/content-blueprint/SKILL.md`, dan tes terkait.

**Interfaces:**
- Consumes: `store.Production.SourceURLs` (Task 3).
- Instruksi Cloner baru, persis:

  > Untuk tiap tautan referensi di brief, jalankan `"$OPENACE_BIN" fetch <url>` untuk mengambil meta, transkrip, dan video ke source/<platform>-<id>/. Untuk tiap video referensi unggahan pemilik, jalankan `"$OPENACE_BIN" transcribe <path video>`. Baca skill content-blueprint. Simpan transkrip utuh beserta waktunya di source/transcript.md, lalu tulis source/blueprint.md: maksud, hook, struktur, tempo, gaya, dan nada. Kamu boleh menyalin naskah dan aset asli apa adanya bila berguna; tandai bagian yang diambil dari luar beserta tautannya.

  Instruksi lama masuk daftar versi lama untuk upgrade.
- `content-blueprint` SKILL.md (40–90 baris):
  - Langkah memakai `"$OPENACE_BIN" fetch` untuk tiap link dan `"$OPENACE_BIN" transcribe` untuk tiap video unggahan pemilik (`source/lokal-*/`). Unggahan pemilik tidak perlu ditandai "dari luar".
  - Membaca `meta.json` dan `transcript.json`.
  - Format `transcript.md` (`[m:ss] teks` per segmen, dengan judul, kreator, dan URL di atasnya).
  - Format blueprint lama, ditambah bagian `## Asal` (URL, kreator, tanggal ambil).
  - Aturan "boleh menyalin apa adanya; tandai `Diambil dari luar: <url>`", menggantikan larangan lama.
  - Kalau fetch gagal karena yt-dlp belum dipasang → report blocked dengan pesan agar pemilik memasang di halaman Agent.
  - Kalau video panjang → ambil meta dan subtitle saja (`--meta --transcript`).
- Team `clone-reproduce` sesuai Global Constraints.
- `prompt.go`:
  - `TaskPrompt` dan `ProductionInstructions` menampilkan `Tautan referensi:` kalau `Production.SourceURLs` tidak kosong, dan `Video referensi (unggahan pemilik):` kalau `Production.SourceVideos` tidak kosong.
  - `longTools` menyebut `fetch` sampai 15 menit dan `transcribe` sampai 7 menit. `usesLongTools` mencakup `content-blueprint`.

- [ ] Tes gagal:
  - `TestUpgradeBuiltinCloner`: Cloner lama tanpa perubahan diperbarui. Kalau punya `defaultProfileId` "p1", tetap diperbarui dan p1 dipertahankan. Cloner yang diubah dibiarkan.
  - `TestBuiltinTeamsValid` diperluas dengan `clone-reproduce`.
  - `TestPromptShowsSourceURLs` (termasuk video unggahan).
  - `TestClonerPromptMentionsLongFetch`.
  - Tes skill: frontmatter valid, menyebut `"$OPENACE_BIN" fetch`.
- [ ] Jalankan `go test ./internal/catalog/ ./internal/skills/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: Cloner fetch instructions, Clone & Reproduce team, source links in prompts`.

### Task 5: Agent CLI `openace fetch` dan `openace transcribe`

**Files:**
- Modify: `internal/agentcli/agentcli.go`, `agentcli_test.go`

**Interfaces:**
- Produces:
  - `openace fetch <url> [--meta] [--transcript] [--video] [--lang <kode>]` → aksi `fetch` dengan body sesuai Global Constraints. Kalau ketiga flag tidak ada, ketiganya `true`. Mencetak `dir`, lalu `transcript: <nilai>`.
  - `openace transcribe <file> [--lang <kode>]` → aksi `transcribe` `{file, lang}`. Mencetak `dir`. Path absolut atau berisi `..` ditolak di CLI (exit 2); server tetap memeriksa ulang.
  - Waktu tunggu socket untuk keduanya 16 menit.

- [ ] Tes gagal: `TestFetchRequestDefaultsAll`, `TestFetchOnlyMeta`, `TestFetchRejectsNonHTTP` (exit 2), `TestFetchWaitsLong`, `TestFetchPrintsDirAndTranscript`, `TestTranscribeRequest`, `TestTranscribeRejectsAbsoluteAndDotDot`, `TestTranscribeWaitsLong`.
- [ ] Jalankan `go test ./internal/agentcli/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: openace fetch and transcribe agent commands`.

### Task 6: Server — aksi fetch, prasyarat, link produksi, dan aset dari luar

**Files:**
- Create: `internal/server/tools_fetch.go`, `prereqs_api.go`, `tools_fetch_test.go`
- Modify:
  - `server.go`: Config `Fetch *fetch.Tools`, `Installer *fetch.Installer`, `STT *stt.Client` di akhir Config.
  - `productions.go`: `sourceUrls` di body dan JSON, `source` di artefak JSON.
  - `assets_api.go` / `tools_asset.go`: origin `external`.
  - `credentials_api.go`: setting `stt.model`.
  - `cmd/openace/main.go`.

**Interfaces:**
- Consumes: Task 1–4.
- Alur aksi `fetch`:
  1. Validasi URL, izin, dan flag.
  2. Semaphore 2. Batas 900 detik dimulai sebelum menunggu.
  3. `Meta`. Tolak video/STT di atas 1200 detik.
  4. Buat `source/.fetch-<acak>/`.
  5. Transkrip: `PickCaption` → `Captions` → `ParseVTT`, atau `Audio` → `stt.Transcribe` → `Segments`, lalu `WriteTranscript`.
  6. `Video` dengan progres.
  7. `toolStillCurrent`.
  8. Pindahkan file ke `source/<folder>/` lewat `os.Root`.
  9. `toolStillCurrent`.
  10. Daftarkan artefak dengan sumber.
  11. Hapus folder sementara di semua jalur, termasuk galat dan pembatalan.
  - Galat yt-dlp → 502 dengan baris terakhir stderr-nya (tanpa env).
  - yt-dlp tidak ada → 400 `yt-dlp belum terpasang; pasang di halaman Agent`.
- `fetch.Tools` di-nil-kan di tes lama; nil → 400 yt-dlp belum terpasang.
- `main.go` membuat `fetch.Tools{Home}`, `fetch.Installer{Home}`, dan `stt.Client{}`.
- `Close` menunggu instalasi dan fetch yang sedang membunuh prosesnya, sama seperti render.

- [ ] Tes gagal (yt-dlp palsu, `httptest` untuk Scribe):
  - `TestFetchWritesSourceFolder`: `meta.json`, `transcript.*`, dan `video.mp4` di `source/youtube-abc/`, artefak `fetch:youtube` dengan sumber, dan respons sesuai.
  - `TestFetchUsesSTTWhenNoCaptions`: kunci dikirim hanya ke server Scribe palsu, segmen tersusun.
  - `TestFetchNoCaptionsNoKey`: 400 dengan pesan, dan `meta.json` tetap tersimpan.
  - `TestFetchRequiresSkill`, `TestFetchRejectsBadURL`, `TestFetchRejectsLongVideo`, `TestFetchDroppedWhenStopped` (409, tidak ada artefak), `TestFetchCleansTempDir`, `TestFetchRunsAtMostTwo`.
  - `TestPrereqsAPI`: status, 202, dan 409 saat berjalan.
  - `TestProductionSourceURLsValidated`: link buruk, lebih dari 5, dan duplikat → 400; yang benar tersimpan dan muncul di prompt tugas.
  - `TestSaveAssetFromFetchedIsExternal`: lewat pemilik maupun agent.
  - `TestSTTModelSetting`.
- [ ] Jalankan `go test ./internal/server/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: openace fetch on the server with prerequisites and external asset provenance`.

### Task 7: Server — unggah video referensi dan transcribe

**Files:**
- Create: `internal/server/uploads_api.go`, `tools_transcribe.go` (aksi `transcribe` didaftarkan di `agentTools` lewat `init`, seperti `tools_render.go`), `uploads_api_test.go`, `tools_transcribe_test.go`
- Modify:
  - `server.go`: rute `POST /api/uploads/source-video`, pembersihan unggahan saat start dan tiap jam (berhenti saat `Close`).
  - `productions.go`: `sourceVideos` di body dan `Production.SourceVideos` di JSON.

**Interfaces:**
- Consumes: Task 1 (`Tools.FFmpegDir`, `WriteTranscript`), Task 2 (`Client.Transcribe`, `Segments`), Task 3 (`Production.SourceVideos`, sumber artefak dan pewarisannya), Task 6 (semaphore fetch 2 slot, `STT` di Config, `toolStillCurrent`).
- Unggah:
  - Body dibaca lewat `http.MaxBytesReader` 500 MiB + 1 MiB.
  - File ditulis dulu ke `<home>/uploads/<token>/video.part`, lalu magic-nya dicek dan di-rename ke `video.<ext>`.
  - Magic yang gagal, atau ekstensi yang tidak cocok dengan magic, menghapus folder token.
  - `upload.json` berisi `{fileName, size, ext, createdAt}`. `fileName` asli disimpan apa adanya hanya di JSON, tidak pernah dipakai sebagai path.
- `createProduction` dengan `sourceVideos`:
  1. Validasi semua token sebelum menulis apa pun.
  2. Buat produksi.
  3. Pindahkan tiap video lewat `os.Root` produksi ke `source/lokal-<nama>/`.
  4. Probe durasi (ffprobe dari ffmpeg dir; kalau tidak ada, `duration` = 0).
  5. Tulis `meta.json` dan daftarkan artefak origin `upload`.
  6. Hapus folder token.
  7. Baru buat tugas.
  - Kalau pemindahan gagal, produksi dihapus dan 500 dijawab, sehingga token tetap bisa dipakai ulang.
- Aksi `transcribe`: alur sesuai Global Constraints. Galat ffmpeg → 502 dengan baris terakhir stderr. ffmpeg tidak ada → 400 `ffmpeg tidak ditemukan; pasang ffmpeg atau siapkan Remotion`.

- [ ] Tes gagal:
  - `TestUploadRejectsFakeVideo`: teks bernama `.mp4` → 400, tidak ada folder tersisa.
  - `TestUploadTooLarge`: `MaxBytesReader` diturunkan lewat variabel paket di tes → 413.
  - `TestUploadNameSanitized`: `../../Klip Saya!.MP4` → `source/lokal-klip-saya/`; dua file bernama sama → `-2`.
  - `TestUploadTokenSingleUse`: token kedua kali → 400 `video unggahan tidak ditemukan; unggah ulang`.
  - `TestUploadsExpire`: folder dengan `createdAt` lebih dari 24 jam dihapus, yang baru tetap.
  - `TestProductionMovesSourceVideos`: file ada sebelum tugas pertama dibuat, `meta.json` sesuai, artefak `upload`, dan prompt tugas memuat path-nya.
  - `TestTranscribeWritesTranscript`: ffmpeg palsu + Scribe `httptest` → `transcript.json`/`.txt` di folder yang sama, respons sesuai.
  - `TestTranscribeRejectsOutsidePath`: `../../x.mp4` dan path absolut → 400, tidak ada file tertulis.
  - `TestTranscribeInheritsSource`: transkrip dari video `fetch:youtube` mewarisi sumber URL-nya.
  - `TestTranscribeNeedsFFmpeg`, `TestTranscribeRequiresSkill`, `TestTranscribeNoKey`.
- [ ] Jalankan `go test ./internal/server/`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `go test -race ./...`. Expected: PASS.
- [ ] Commit `feat: upload local reference videos and transcribe them`.

### Task 8: UI — prasyarat, link dan video referensi, dan tanda "dari luar"

**Files:**
- Create: `web/src/components/ClonerPrereqs.tsx`, `web/src/components/SourceVideoInput.tsx`
- Modify:
  - `web/src/pages/Agents.tsx`: bagian prasyarat, dan field "Model transkripsi" (`stt.model`) di Suara narasi.
  - Form produksi:
    - textarea "Tautan referensi (satu per baris, maks 5)", dengan teks risiko yang tampil saat terisi;
    - input file "Video referensi (file, maks 3, ≤ 500 MB)" (`accept="video/mp4,video/quicktime,video/webm"`). Tiap file diunggah ke `/api/uploads/source-video` dengan progres (`XMLHttpRequest.upload.onprogress`), bisa dihapus dari daftar sebelum dikirim. Tombol Buat nonaktif selama unggahan berjalan, lalu produksi dibuat dengan `sourceVideos: [token]`.
  - `TaskPanel.tsx`: artefak ber-`source` memakai badge "dari luar" yang menaut ke URL dengan `target=_blank rel="noopener noreferrer"`. Artefak origin `upload` memakai badge "unggahan".
  - `pages/Assets.tsx`: label origin `upload` "Unggahan", `role` "Buatan peran", `external` "Dari luar" + tautan sumber.
  - `board.ts`: label progres `meta` "Metadata", `captions` "Subtitle", `transcribe` "Transkrip", `download` "Unduh".
  - `api.ts`: tipe baru dan `uploadSourceVideo(file, onProgress)`. Tes vitest.

**Interfaces:**
- Consumes: kontrak API di Global Constraints. Belum ada server, jadi tes memakai data palsu.
- Bagian prasyarat:
  - **yt-dlp:** status, versi, dan path ("terkelola OpenACE" / "dari sistem"), log, serta tombol "Pasang yt-dlp" (atau "Perbarui yt-dlp" kalau terkelola). Tombol membuka dialog konfirmasi berisi asal unduhan (rilis resmi yt-dlp di GitHub, sekitar 35 MB) dan teks risiko. Setelah dikonfirmasi baru `POST`. Polling status selama `installing`.
  - **ffmpeg:** path dan asal ("sistem" / "bawaan Remotion"), atau "tidak ditemukan: meta dan subtitle tetap bisa, tetapi video terbaik dan transkripsi audio butuh ffmpeg (mis. `brew install ffmpeg`) atau Remotion yang sudah disiapkan."

- [ ] Tes gagal (vitest):
  - `prereqLabel` untuk tiap state;
  - `parseSourceUrls` (baris kosong, spasi, duplikat, maksimal 5, dan pesan host salah sama dengan server);
  - `checkSourceVideo` (ekstensi, ukuran di atas 500 MiB, lebih dari 3 file; pesan sama dengan server);
  - `originLabel`;
  - label progres fetch dan transcribe.
- [ ] Jalankan `npx vitest run`. Expected: FAIL.
- [ ] Implementasikan.
- [ ] Jalankan `npx vitest run`, `npx tsc --noEmit`, `npm run build`. Expected: PASS.
- [ ] Commit `feat: Cloner prerequisites, reference links and videos, and external badges in the UI`.

### Task 9: README dan E2E (controller)

- [ ] README:
  - bagian "Cloner (fetch)": prasyarat, pemasangan yt-dlp, ffmpeg, transkrip dan STT, folder hasil, batas, dan risiko;
  - video referensi lokal: unggah, batas, folder `source/lokal-*`, dan `openace transcribe`;
  - perintah `fetch` dan `transcribe` di tabel;
  - izin `fetch` dan `transcribe`;
  - team Clone & Reproduce;
  - "Hasil verifikasi E2E Plan 5";
  - perbarui sisa pekerjaan.
- [ ] E2E langsung (butuh izin pemilik untuk memasang yt-dlp):
  - pasang yt-dlp dari halaman Agent;
  - buat produksi "Clone & Reproduce" dengan satu link video pendek yang dipilih pemilik;
  - Cloner menjalankan fetch (meta, transkrip, video) dan menulis blueprint;
  - kru membuat ulang sampai MP4;
  - cek tanda "dari luar" di artefak dan saat disimpan ke aset;
  - satu link tanpa subtitle untuk mencoba STT, kalau ada;
  - satu produksi dengan video referensi lokal milik pemilik: unggah dari form, Cloner menjalankan `transcribe`, dan blueprint terbentuk.
- [ ] Commit `docs: Plan 5 Cloner and E2E results`.

## Urutan dan paralel

- **Gelombang A** (paralel, worktree terpisah): Task 1, Task 2, Task 3, Task 5, Task 8.
- **Task 4** mulai begitu Task 3 digabung (masih paralel dengan sisa gelombang A).
- **Gelombang B:** Task 6 setelah Task 1–4 digabung, lalu Task 7 setelah Task 6 digabung (paket server yang sama).
- **Lalu:** review akhir seluruh branch dan Task 9.

## Di luar cakupan

- Cookie browser untuk konten yang butuh login (Instagram sering menolak tanpa login). yt-dlp tidak pernah diberi akses cookie browser.
- Memotong klip dari video sumber ke komposisi Remotion (template baru mendukung gambar per adegan). Video sumber tetap tersedia di `source/` untuk dipakai manual atau lewat kode React.
- Whisper lokal sebagai STT alternatif.
- Researcher opsional di tengah alur Clone (DAG belum mendukung tahap opsional).
