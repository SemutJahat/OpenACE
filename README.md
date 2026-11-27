# OpenACE

*Open Agentic Creator Environment.* Aplikasi lokal yang menjalankan agent CLI (Claude Code, Codex, Antigravity CLI, OpenCode) sebagai satu kru untuk membuat konten pendek 9:16, dari riset sampai video jadi dan paket unggah. Rancangan lengkap ada di [`docs/superpowers/specs/2026-11-21-openace-design.md`](docs/superpowers/specs/2026-11-21-openace-design.md).

## Mulai

**Prasyarat**

- CLI agent yang mau dipakai, sudah kamu pasang dan login sendiri. OpenACE tidak memasang atau me-login-kan agent.
- Node.js 18+ untuk render (bisa dipasang dari tombol **Pasang Node** di halaman Agent).
- Untuk build dari sumber: Go 1.27 dan Node 22+.

**Aplikasi desktop**

- **macOS (Apple Silicon dan Intel):** `.dmg` ada di [GitHub Releases](https://github.com/SemutJahat/OpenACE/releases) untuk tiap tag versi, atau build sendiri dengan `make app` (hasilnya di `build/darwin-universal/`). Build belum dinotarisasi, jadi saat pertama dibuka macOS menolaknya: buka **Pengaturan Sistem → Privasi & Keamanan**, lalu klik **Tetap Buka**.
- **Windows (amd64 dan arm64):** installer ada di [GitHub Releases](https://github.com/SemutJahat/OpenACE/releases) untuk tiap tag versi, atau build sendiri dengan `make app-windows` (butuh NSIS). Installer tidak butuh hak administrator. Build belum ditandatangani, jadi di SmartScreen klik **More info** → **Run anyway**.

Saat pertama dibuka, aplikasi memandu enam langkah: folder data, deteksi agent, profil, kunci Gemini, pasang Node, dan siapkan Remotion. Menutup jendela tidak mematikan OpenACE; aplikasi tetap jalan di tray supaya produksi terus berjalan. Keluar lewat menu tray.

**Dari sumber**

```sh
make build        # build UI lalu binary Go dengan UI tertanam
./openace serve   # buka http://127.0.0.1:7878
```

```sh
make dev          # server Go + Vite dev server (Vite meneruskan /api ke :7878)
make test         # go test ./... dan vitest
```

`openace serve --addr host:port` mengganti alamat; hanya loopback yang diterima.

**Lokasi data.** Semua data (database, produksi, skill, log) ada di `~/.openace`, atau di `OPENACE_HOME` kalau diisi. Satu folder data hanya dilayani satu server pada satu waktu. Untuk mencoba tanpa menyentuh data asli:

```sh
OPENACE_HOME=$(mktemp -d) ./openace serve
```

## Cara kerja

**Produksi** adalah satu pekerjaan membuat satu konten. Saat membuat produksi kamu memilih team, bahasa, platform, profil agent per peran, mesin gambar, dan aset. Tiap peran di team menjadi satu tugas di papan kanban, dan tiap tugas dijalankan oleh satu sesi agent di folder produksi `<OPENACE_HOME>/productions/<id>/`.

**Team bawaan**

| Team | Alur |
|---|---|
| Judul ke Video | Researcher → Penulis Narasi → Narrator (suara + alignment kata) → Storyboarder → Animator (adegan Remotion, render `renders/video.mp4`) → Reviewer → Publisher |
| Carousel | Researcher → Scriptwriter → Designer (gambar slide) → Composer (render `slides/*.png`) → Reviewer → Publisher |

Team, peran (instruksi, output wajib, profil default, skill), dan skill bisa diubah atau ditambah di halaman **Team**, **Peran**, dan **Skill**. Skill bawaan yang sudah kamu ubah tidak pernah ditimpa; **Kembalikan ke bawaan** mengembalikannya.

**Kolom papan:** Backlog, Antre, Dikerjakan, Butuh kamu, Review, Selesai, Gagal. Klik kartu untuk melihat terminal live, laporan, artefak (dengan preview), dan riwayat, serta untuk **Setujui**, **Hentikan**, atau **Ulangi** (bisa dengan catatan dan profil lain).

**Aturan mesin**

- **Selesai ditentukan OpenACE, bukan agent.** Laporan `done` baru dihitung selesai kalau semua output wajib peran itu ada. Kalau kurang, kartu masuk Butuh kamu.
- Laporan `partly`, `nothing`, `blocked`, `refused`, pertanyaan agent (`openace ask`), atau giliran yang selesai tanpa laporan memindahkan kartu ke **Butuh kamu**. Jawabanmu diketik ke terminal agent.
- **Paling banyak 3 agent berjalan bersamaan** di semua produksi; sisanya antre.
- **Tidak ada retry otomatis.** Ulangi mengembalikan tugas itu ke Antre dan semua tugas sesudahnya ke Backlog.
- Server mati di tengah produksi: setelah nyala lagi, tugas yang sesinya hilang masuk Butuh kamu dan antrean dijadwalkan ulang.

**Reviewer.** Reviewer menilai hasil (skor isi, visual, teknis) dan menulis `review.json`. Kalau `revisi`, kamu memilih **Jalankan revisi** (tugas peran yang disebut diulang dengan catatan perbaikan), **Setujui apa adanya**, atau **Ulangi dengan catatan**; tidak ada batas ronde. Kalau `lolos`, produksi menunggu **persetujuan akhir** darimu. Setelah disetujui, aset draf produksi itu menjadi aktif dan Publisher mulai.

**Director** (opsional) adalah satu sesi agent per produksi yang memantau produksi dan bisa kamu ajak chat lewat tombol **Director** di papan. Ia menerima laporan pekerja dan bisa mengulang tugas (`director retry`) atau menjawab pertanyaan pekerja, tetapi tidak menulis file produksi. Director tidak dihitung dalam batas 3 agent.

## Fitur

### Master Data, Persona, dan Content Planner

- **Copywriting** dan **Visual** menganalisis video referensi (link YouTube, TikTok, Instagram) menjadi format naskah dan gaya visual yang bisa dipakai ulang. Paling banyak 10 video per analisis; video dan format yang sudah ada dilewati.
- **Persona** menyimpan identitas brand: warna, font, logo, dan suara narasi.
- **Content Planner** menyusun kalender ide konten per persona: pilih persona, copywriting, gaya visual, rentang tanggal, dan jumlah konten per hari, lalu agent mengisi judul dan tujuan tiap tanggal. Item bisa diubah selama statusnya `direncanakan`. **Buat video** memulai produksi Judul ke Video dari item itu.
- **Jadwal otomatis** membuat produksi dari item yang sudah waktunya (saat itu juga, atau X hari sebelum tanggalnya). Jumlah produksi terjadwal yang berjalan bersamaan diatur di sheet **Rencana** (1 sampai 5). Kalau ada yang menahan (mis. kunci kosong, suara belum dipilih), banner menjelaskan sebabnya dan jadwal lanjut sendiri setelah diperbaiki. Persetujuan akhir tetap di tanganmu.

### Aset

Perpustakaan karakter, lokasi, logo, audio, dan materi lain yang dipakai ulang antar produksi. Tiap perubahan menambah versi. Aset yang dipilih di produksi disalin ke `assets/<id>/v<n>/` dan versinya dikunci, jadi perubahan sesudahnya tidak mengubah produksi yang berjalan. Aset buatan agent berstatus **draf** sampai kamu aktifkan (atau sampai produksinya disetujui).

### Ekspor dan YouTube

Publisher menulis teks tiap platform (`youtube-shorts`, `instagram`, `facebook`, `tiktok`) ke `export/<platform>/post.json`, lalu `openace export pack` memeriksa batas platform dan durasi video dan menyusun paketnya (video atau slide, teks, `subtitles.srt`). Dari tombol **Ekspor** di papan, tiap paket bisa diunduh sebagai zip. Halaman **Galeri** menampilkan semua produksi yang selesai.

**Publisher tidak pernah mengunggah.** Unggahan YouTube Shorts hanya terjadi kalau kamu mengkliknya di panel Ekspor (Private atau Unlisted). Penyiapan sekali:

1. Buat proyek di Google Cloud Console dan aktifkan YouTube Data API v3.
2. Atur OAuth consent screen dan tambahkan akunmu sebagai test user.
3. Buat OAuth client bertipe **Desktop app**.
4. Di halaman Agent → YouTube, isi Client ID dan Client Secret, lalu **Sambungkan**.

Consent screen dalam mode Testing membuat sambungan kedaluwarsa setelah 7 hari, dan proyek yang belum diaudit Google hanya bisa mengunggah sebagai Private. Instagram, Facebook, dan TikTok diunggah manual dari zip.

### Halaman Agent

| Tab | Isi |
|---|---|
| Profil | Agent yang terdeteksi dan profil agent (agent, model, argumen). |
| Kunci layanan | Kunci `gemini`, `elevenlabs`, dan `openai`. |
| Mesin gambar | `gemini` (default, API Gemini), `codex-cli` (memakai kuota akun Codex-mu), `gemini-bridge` (server lokal kompatibel OpenAI di `127.0.0.1:20133`, tidak dipasang OpenACE), atau mesin buatanmu. |
| Suara | Suara narasi default dan model TTS/transkripsi. |
| Remotion | Setup mesin render dan opsi GPU (lihat Render). |
| Unduh video | Pasang atau perbarui yt-dlp, dan status ffmpeg. |
| YouTube | OAuth client dan sambungan kanal. |

**Kunci layanan disimpan terenkripsi** (AES-256-GCM) dengan kunci di `<OPENACE_HOME>/secret.key`, jadi jaga folder itu. Agent tidak pernah melihat kunci: kunci tidak ada di variabel lingkungan, file, prompt, maupun log, dan hanya dipakai server saat agent memanggil `openace tts`, `image`, `fetch`, atau `transcribe`.

**Suara.** Rujukan `gemini:<Nama>` memakai salah satu dari 30 suara Gemini; selain itu dianggap ID suara ElevenLabs. Kunci ElevenLabs tetap wajib untuk suara Gemini, karena waktu per kata untuk subtitle diambil dari transkripsi ElevenLabs Scribe.

### Render (Remotion)

Render dijalankan server, bukan agent. Agent mengisi data komposisi atau mengubah kode React di folder `remotion/` produksinya, lalu memanggil `openace render`.

- **Setup sekali:** tekan **Siapkan Remotion** di halaman Agent. Ini mengunduh paket Remotion (~200 MB) dan Chrome Headless Shell (~140 MB) ke `<OPENACE_HOME>/remotion-template/`. Status **Perlu disiapkan ulang** muncul kalau versi paketnya berubah.
- **Komposisi:** `Motion` (Judul ke Video: adegan animasi, subtitle per kata, kartu sumber), `Main` (adegan gambar dengan gerak), `Slide` 1080×1350 dan `SlideSquare` 1080×1080 (carousel). Teks dijaga di safe zone 9:16.
- **Satu render sekaligus** di seluruh server. Batas waktu: video 900 detik, still 120 detik, frames 180 detik.
- **GPU (opsional, macOS):** saklar **Pakai GPU untuk render** di tab Remotion memakai VideoToolbox untuk encode dan GPU untuk menggambar frame di Chrome. Default mati. Untuk video biasa tidak lebih cepat (waktu render habis untuk menangkap frame di Chrome) dan file jadi sekitar 3× lebih besar; berguna untuk komposisi berat 3D/WebGL. Di Linux dan Windows render selalu memakai CPU.
- **Windows arm64:** render butuh Node x64 dari tombol **Pasang Node** (berjalan lewat emulasi), karena Remotion hanya punya compositor x64 untuk Windows.

**Lisensi Remotion:** gratis untuk individu dan perusahaan sampai 3 karyawan; perusahaan yang lebih besar perlu lisensi. Lihat <https://www.remotion.dev/license>.

### Unduh video

`openace fetch <url>` mengambil metadata, transkrip, dan video dari link YouTube, TikTok, atau Instagram ke `source/<platform>-<id>/`. Transkrip diambil dari subtitle platform; kalau tidak ada, audio ditranskrip lewat ElevenLabs Scribe. `openace transcribe <file>` mentranskrip video atau audio di folder produksi.

- Butuh **yt-dlp** (pasang dari halaman Agent; binary resmi dicek SHA-256-nya) dan **ffmpeg** (dari sistem, atau bawaan Remotion).
- yt-dlp dijalankan tanpa cookie browser, jadi konten yang butuh login (sering terjadi di Instagram) tidak bisa diambil.
- **Risiko:** mengunggah ulang konten orang lain bisa terkena klaim hak cipta, dan mengunduh dari YouTube melanggar ketentuan layanannya. Kamu yang memutuskan pemakaiannya; OpenACE mencatat asal tiap file dari luar.

## Perintah `openace` untuk agent

Perintah ini dipanggil agent dari dalam sesi tugas; OpenACE mengisi variabel sesinya dan menaruh `openace` di PATH sesi. Izin alat mengikuti skill peran: peran tanpa skill yang disyaratkan ditolak (403).

| Perintah | Fungsi |
|---|---|
| `report --outcome <done\|partly\|nothing\|blocked\|refused\|failed> [--note]` | Melaporkan hasil tugas. |
| `ask <pertanyaan>` | Bertanya ke pemilik; kartu pindah ke Butuh kamu. |
| `task show` | Menampilkan lagi prompt tugas. |
| `artifact put <path>` / `list` / `get <path>` | Mendaftarkan dan melihat artefak produksi. |
| `skill show <nama>` / `skill path <nama>` | Membaca skill milik peran tugas. |
| `tts --in <file> --out <file> [--voice] [--alignment <file>]` / `tts voices` | Teks ke suara (Gemini atau ElevenLabs), opsional dengan alignment kata. |
| `image --prompt <teks> --out <file> [--ref <file>]... [--size WxH] [--engine <id>]` / `image engines` | Membuat gambar. |
| `render video` / `render still` / `render frames` / `render probe` | Render MP4, render satu frame PNG, lembar kontak beberapa frame, dan info media. |
| `fetch <url>` / `transcribe <file>` / `frames <video>` | Mengambil video dari luar, mentranskrip, dan mengambil frame untuk analisis. |
| `copywriting ...` / `visual ...` / `plan save` | Menyimpan hasil analisis Master Data dan rencana Content Planner. |
| `asset list\|search\|show\|use\|save` | Mencari, memakai, dan menyimpan aset. |
| `export pack --platform <id>` | Menyusun paket ekspor satu platform. |
| `say` / `director status\|retry\|answer` | Khusus sesi Director. |

`openace hook` dipanggil hook agent untuk melapor status sesi, dan `openace version` menampilkan versi. Exit code: 0 sukses, 1 ditolak atau gagal, 2 salah pakai.

## Yang OpenACE ubah di konfigurasi agent milikmu

Supaya sesi berjalan tanpa prompt yang tidak bisa dijawab, OpenACE menulis ke file konfigurasi agent **hanya untuk folder buatannya sendiri** (`<OPENACE_HOME>/sessions` dan `<OPENACE_HOME>/productions`), dan hanya saat agent itu dipakai:

- **Claude Code:** menandai kedua folder itu dipercaya di `~/.claude.json` (atau `$CLAUDE_CONFIG_DIR/.claude.json`).
- **Antigravity CLI:** menambahkan folder sesi dan produksi ke `trustedWorkspaces` di `~/.gemini/antigravity-cli/settings.json`, lalu membuang entri yang foldernya sudah tidak ada.
- **Codex:** menulis `trusted_hash` untuk perintah hook OpenACE ke `~/.codex/config.toml` (atau `$CODEX_HOME/config.toml`).

Folder yang kamu pilih sendiri tidak pernah dipercaya otomatis. Satu hal tetap harus kamu lakukan sendiri: preset Claude Code memakai `--dangerously-skip-permissions`, dan persetujuan mode itu harus kamu terima sekali (mis. jalankan `claude --dangerously-skip-permissions` di terminal lalu setujui). OpenACE tidak pernah menerimanya atas namamu.

Di Windows, Claude Code butuh Git for Windows, dan hook hanya dipasang untuk Claude Code.

## Keterbatasan

- Preset OpenCode ada, tetapi belum diuji.
- Render Remotion belum diuji di Linux.
- Hanya YouTube Shorts yang bisa diunggah langsung; platform lain lewat zip.
- Reviewer tidak menonton video; ia menilai dari info media, lembar kontak frame, dan file teks.
- Musik latar dan efek suara belum ada di data komposisi (bisa lewat kode React).
- Batas 3 agent paralel belum bisa diubah dari UI.
- Peran, team, atau skill bawaan yang kamu hapus muncul lagi setelah server dinyalakan ulang.
- Batas waktu Bash yang panjang hanya diatur untuk Claude Code; Codex dan Antigravity bisa memotong `openace render` yang lama lalu mengulanginya.

## Atribusi

Preset agent, definisi hook, dan pembacaan PATH login shell diadaptasi dari enowX (lisensi MIT). Teks lisensinya ada di [`third_party/enowx/LICENSE`](third_party/enowx/LICENSE).
