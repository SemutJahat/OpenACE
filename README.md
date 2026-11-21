# OpenACE

*Open Agentic Creator Environment.* Aplikasi web lokal yang menjalankan agent CLI (Claude Code, Codex, Antigravity CLI, OpenCode) sebagai satu kru untuk membuat konten pendek 9:16. Rancangan lengkap ada di [`docs/superpowers/specs/2026-11-21-openace-design.md`](docs/superpowers/specs/2026-11-21-openace-design.md).

Status: **Plan 4 (render dengan Remotion)**. Di atas fondasi Plan 1 (server, penyimpanan, sesi agent di PTY, terminal live di web), Plan 2 (produksi, papan kanban, mesin pipeline), dan Plan 3 (peran, skill, team, kunci layanan, mesin gambar, TTS, perpustakaan aset), sekarang Composer bisa menyusun dan merender video 9:16 dan slide carousel lewat template Remotion, dengan progres render di kartu. Ada lima team bawaan, termasuk Explainer Pendek, Cerita Pendek, dan Carousel. Cloner, Reviewer, dan ekspor belum ada.

## Yang dibuat sekarang

Satu binary Go bernama `openace`:

| Perintah | Fungsi |
|---|---|
| `openace serve` | Menjalankan HTTP API, WebSocket terminal, Unix socket untuk hook, dan UI React yang ditanam di binary, di `http://127.0.0.1:7878`. Alamat bisa diganti dengan `--addr host:port`; hanya loopback (127.0.0.1, ::1, localhost) yang diterima. |
| `openace hook` | Dipanggil oleh hook milik agent untuk melapor status ke server. |
| `openace report --outcome <o> [--note <teks>]` | Dipakai agent di dalam sesi tugas untuk melaporkan hasil. `<o>` salah satu dari `done`, `partly`, `nothing`, `blocked`, `refused`, `failed`. |
| `openace ask <pertanyaan>` | Agent bertanya ke pemilik. Kartunya pindah ke Butuh kamu. |
| `openace artifact put <path> [--kind <k>]` | Mendaftarkan file di folder produksi sebagai artefak (versinya naik tiap kali). |
| `openace artifact list` / `artifact get <path>` | Menampilkan semua artefak produksi ini, bukan hanya milik tugas ini / path absolut sebuah artefak. |
| `openace task show` | Menampilkan lagi prompt tugas. |
| `openace skill show <nama>` / `skill path <nama>` | Isi `SKILL.md` sebuah skill / path absolut foldernya. Hanya untuk skill milik peran tugas pemanggil; skill lain ditolak (403). |
| `openace tts --in <file> --out <file> [--voice <id>] [--alignment <file>]` | Mengubah teks narasi jadi audio lewat ElevenLabs. `--alignment` menulis juga alignment kata. |
| `openace tts voices` | Daftar suara yang tersedia untuk kunci ElevenLabs yang tersimpan (id, nama, label). |
| `openace image --prompt <teks> --out <file> [--ref <file>]... [--size WxH] [--engine <id>]` | Membuat gambar. `--ref` boleh diulang. |
| `openace image engines` | Daftar mesin gambar dan mana yang default. |
| `openace render video [--composition Main] [--out renders/video.mp4] [--props <json>]` | Merender video MP4 dari komposisi Remotion produksi. Mencetak path dan durasi (detik). |
| `openace render still --composition <id> --out <file.png> [--frame <n>] [--props <json>]` | Merender satu frame jadi PNG, mis. slide carousel (`--props '{"index":0}'`). |
| `openace render frames [--in <video> \| --composition Main] [--at 1,5.5 \| --count 6] [--out renders/contact.png]` | Lembar kontak beberapa frame (dari video jadi atau langsung dari komposisi) untuk dicek sebelum atau sesudah render penuh. `--count` paling banyak 12. |
| `openace asset list [--kind <k>]` / `asset search <kueri> [--kind <k>]` | Mencari aset yang aktif di perpustakaan. |
| `openace asset show <id>` | Detail aset (JSON). |
| `openace asset use <id> [--version <n>]` | Menyalin aset ke `assets/<id>/v<n>/` di folder produksi, mengunci versinya, dan mencetak foldernya. |
| `openace asset save --kind <k> --name <n> [--description <d>] [--tags a,b] <file>...` | Menyimpan file produksi sebagai aset **draf**. |
| `openace version` | Menampilkan versi. |

Perintah agent (`report`, `ask`, `artifact`, `task`, `skill`, `tts`, `image`, `asset`, `render`) hanya jalan di dalam sesi tugas (lewat variabel `OPENACE_SESSION`, `OPENACE_TOKEN`, `OPENACE_TASK`, `OPENACE_SOCKET`, `OPENACE_BIN` yang diisi OpenACE). Berbeda dengan `openace hook`, perintah ini boleh gagal. `tts` dan `image` boleh berjalan sampai 11 menit di sisi klien; batas sebenarnya ada di server (lihat bagian Alat). Kalau `openace` terputus di tengah jalan (mis. batas waktu perintah agent habis), server tetap menyelesaikan panggilan itu, menulis file, dan mendaftarkan artefaknya, kecuali tugasnya sudah dihentikan atau diulang (retry) selama itu: hasilnya dibuang, tidak ada file atau artefak, dan panggilan itu dijawab 409. Sesi Claude Code dijalankan dengan `BASH_DEFAULT_TIMEOUT_MS=1020000` dan `BASH_MAX_TIMEOUT_MS=1200000` supaya perintah Bash tidak terpotong lebih dulu (perintah `render` menunggu sampai 16 menit). Exit code: 0 sukses, 1 ditolak atau gagal (pesan ke stderr), 2 salah pakai.

Agent yang didukung:

| Agent | Perintah |
|---|---|
| Claude Code | `claude` |
| Codex | `codex` |
| Antigravity CLI (CLI resmi Google) | `agy` |
| OpenCode | `opencode` |

Tiap agent berjalan di PTY dan statusnya tampil langsung: `starting`, `working`, `waiting`, `done`, `idle`, `exited`. Sesi yang masih berjalan saat server mati akan tampil `exited` setelah server dinyalakan lagi.

## Produksi dan kanban

**Produksi** adalah satu pekerjaan membuat satu konten. Menu Produksi adalah halaman awal; daftar produksi menampilkan judul, template, status, dan jumlah kartu per kolom.

### Membuat produksi

Tombol **Produksi baru** membuka form:

| Isian | Keterangan |
|---|---|
| Judul dan brief | Brief ditulis ke `brief.md` di folder produksi. |
| Team | Pilih salah satu team (bawaan atau buatanmu). Alur peran mengikuti team itu. |
| Bahasa | Default `id`. |
| Platform | YouTube Shorts, Instagram, Facebook, TikTok. |
| Profil per peran | Satu dropdown profil agent untuk tiap peran di team. Isian awalnya dari pemetaan team, lalu profil default peran, lalu profil pertama. Pemetaan disimpan per produksi. |
| Mesin gambar | Pilihan mesin gambar untuk produksi ini (kosong: ikut team atau default). |
| Aset | Pilih aset aktif dari perpustakaan. Versi terbarunya disalin ke `assets/<id>/v<n>/` dan dikunci untuk produksi ini. |

Setelah dibuat, papan produksi itu langsung terbuka dan tugas yang siap langsung antre. Sembilan peran bawaan (Researcher, Cloner, Scriptwriter, Designer, Narrator, Composer, Publisher, Reviewer, Director) ada di halaman Peran. Team lain, misalnya dengan Composer atau Cloner, baru ditambahkan oleh plan yang membawa alatnya; sementara itu kamu bisa membuatnya sendiri di halaman Team.

### Kolom papan

Kolom dihitung dari status tugas dan status sesinya, bukan disimpan.

| Kolom | Isinya |
|---|---|
| Backlog | Menunggu tugas sebelumnya selesai. |
| Antre | Siap jalan, menunggu slot. |
| Dikerjakan | Agent sedang berjalan. |
| Butuh kamu | Agent bertanya (`openace ask`), sesinya menunggu input, laporannya belum tuntas (`partly`, `nothing`, `blocked`, `refused`), artefak wajib belum ada, giliran selesai tanpa laporan, atau sesinya hilang saat server mati. |
| Review | Tugas peran Reviewer yang sedang berjalan (belum ada template yang memakainya). |
| Selesai | Laporan `done` dan artefak wajib ada. |
| Gagal | Laporan `failed`, sesi berakhir tanpa laporan, atau dihentikan pemilik (tombol Hentikan). |

Kartu berisi nama peran, nama profil dan model, durasi, catatan singkat, dan thumbnail kalau artefak terakhirnya gambar. Papan diperbarui langsung.

### Panel detail kartu

Klik kartu untuk membuka panel di kanan:

- **Terminal:** live selagi sesinya hidup. Setelah selesai, yang tampil adalah log tersimpan di `<OPENACE_HOME>/logs/<id>.log`, juga untuk kartu Butuh kamu yang sesinya sudah berakhir.
- **Laporan:** hasil (Selesai, Sebagian, Tidak ada hasil, Terhambat, Ditolak, Gagal), catatan, dan pertanyaan agent. Kotak jawaban muncul untuk setiap tugas berstatus Butuh kamu yang sesinya masih hidup, ada pertanyaan atau tidak. Jawabanmu diketik ke terminal agent diikuti Enter (paling panjang 8 KiB), lalu kartu kembali ke Dikerjakan. Kalau agent sedang berjalan tetapi menunggu input di terminalnya (kartu tampil di Butuh kamu karena sesinya `waiting`), panel menulis "Agent menunggu di terminal": ketik langsung di terminal.
- **Artefak:** daftar file tugas dengan preview menurut ekstensi (teks, md, json, gambar, audio, video).
- **Riwayat:** urutan kejadian tugas.
- **Hentikan** (selagi berjalan) dan **Ulangi** (dengan pilihan profil lain). Hentikan langsung mengirim SIGTERM, lalu SIGKILL kalau sesi belum keluar setelah 3 detik; kartunya masuk Gagal dengan catatan `dihentikan pemilik`. Riwayat Ulangi menyebut nama profil hanya kalau profilnya diganti.

### Aturan mesin

- **Selesai ditentukan OpenACE, bukan agent.** Laporan `done` dihitung selesai hanya kalau semua pola output wajib peran itu cocok minimal satu file di folder produksi (misalnya Researcher: `research/research.md`; Scriptwriter: `script/script.md` dan `script/storyboard.json`; pola tiap peran bisa dilihat dan diubah di halaman Peran). Kalau ada yang kurang, kartu masuk Butuh kamu dengan catatan `artefak wajib belum ada: <pola>`. Laporan `failed` membuat kartu Gagal; `partly`, `nothing`, `blocked`, `refused` membuat kartu Butuh kamu.
- **Lupa lapor.** Kalau giliran agent selesai dan 30 detik berlalu tanpa laporan, kartu masuk Butuh kamu (`giliran selesai tanpa laporan`). Panggilan alat yang sedang berjalan (mis. `tts` atau `image`) menahan pengatur waktu ini, jadi alat yang lama tidak lagi memindahkan kartu ke Butuh kamu. Kalau sesinya keluar tanpa laporan, kartu Gagal (`sesi berakhir tanpa laporan`).
- **Paling banyak 3 agent berjalan bersamaan** (di semua produksi). Sisanya antre.
- **Tidak ada retry otomatis.** Mengulang selalu lewat tombol Ulangi.
- **Ulangi** mengembalikan tugas itu ke Antre (percobaan bertambah, laporan dikosongkan). Semua tugas sesudahnya di alur kembali ke Backlog dan sesi mereka yang hidup dihentikan, jadi Scriptwriter jalan lagi setelah Researcher diulang. Boleh dari Butuh kamu, Gagal, maupun Selesai.
- Setelah laporan `done` (diterima) atau `failed`, sesi tugas dihentikan 3 detik kemudian (supaya `openace report` sempat dapat balasan) untuk membebaskan slot. Sesi di Butuh kamu dibiarkan hidup supaya kamu bisa mengetik. Ulangi menghentikan sesi lama dan sesi hilir yang hidup saat itu juga.
- **Kartu Butuh kamu tetap di sana** sampai agent melapor (laporan dari Butuh kamu tetap diterima) atau kamu menekan Ulangi. Menjawab lewat kotak jawaban mengembalikannya ke Dikerjakan.
- **Server mati saat produksi jalan:** setelah dinyalakan lagi, tugas yang sesinya hilang masuk Butuh kamu (`sesi hilang saat server mati`) dan tugas yang antre dijadwalkan lagi. Saat server berhenti, socket agent dan HTTP ditutup dulu, dan tidak ada sesi tugas baru yang dimulai; tugas yang belum sempat mulai tetap Antre untuk start berikutnya.

### Folder produksi

Tiap produksi punya folder `<OPENACE_HOME>/productions/<id>/`:

```
brief.md  CLAUDE.md  AGENTS.md
assets/ source/ research/ script/ design/ audio/ remotion/ renders/ export/
```

Semua tugas berjalan dengan folder ini sebagai folder kerja. `CLAUDE.md` dan `AGENTS.md` berisi aturan umum yang sama untuk semua tugas supaya tugas paralel tidak saling menimpa. Detail tugas ada di prompt awal dan bisa dibaca ulang dengan `"$OPENACE_BIN" task show`. Path artefak selalu relatif ke folder produksi; path absolut, `..`, dan symlink yang keluar dari folder ditolak. Log terminal sesi disimpan terpisah di `<OPENACE_HOME>/logs/<id>.log`.

## Peran, skill, team, dan aset

Menu di samping sekarang berisi Produksi, Peran, Skill, Team, Aset, dan Agent.

### Peran

Halaman **Peran** mengelola sembilan peran bawaan dan peran buatanmu: nama, instruksi, pola output wajib, profil default, dan daftar skill. Peran yang dipakai sebuah team tidak bisa dihapus.

### Skill

Halaman **Skill** mengelola perpustakaan skill (format Claude: folder berisi `SKILL.md` dengan frontmatter `name` dan `description`). Kamu bisa menambah, mengubah, mengimpor folder skill, dan menghapus skill buatanmu.

- Skill disimpan di `<OPENACE_HOME>/skills/<nama>/`. Agent membacanya lewat `"$OPENACE_BIN" skill show <nama>` atau `skill path <nama>`.
- Skill bawaan disalin ke folder itu hanya kalau foldernya belum ada, jadi **editanmu tidak pernah ditimpa**. Skill bawaan tidak bisa dihapus, tetapi tombol **Kembalikan ke bawaan** menimpanya dengan versi yang tertanam di binary.
- Skill bawaan: `research-sources`, `content-blueprint`, `script-short-explainer`, `script-short-story`, `storyboard-format`, `character-sheet`, `visual-style`, `carousel-design`, `narration-tts`, `platform-specs`, `review-rubric`, `remotion-composition`.

### Team

Halaman **Team** mengatur alur peran (tahap dan urutannya), profil per peran, dan mesin gambar per peran. Lima team bawaan:

| Team | Alur |
|---|---|
| Riset & Naskah (`riset-naskah`) | Researcher, lalu Scriptwriter. |
| Riset, Naskah, Visual & Narasi (`riset-visual-narasi`) | Researcher, Scriptwriter, lalu Designer dan Narrator berjalan paralel. |
| Explainer Pendek (`explainer-pendek`) | Researcher, Scriptwriter, lalu Designer (panduan gaya dan satu gambar per adegan) dan Narrator paralel, lalu Composer merender `renders/*.mp4`. |
| Cerita Pendek (`cerita-pendek`) | Scriptwriter, Designer (panduan gaya dan gambar adegan), Narrator, lalu Composer merender video. |
| Carousel (`carousel`) | Researcher, Scriptwriter, Designer (`design/carousel.md` dan gambar slide), lalu Composer merender `slides/*.png`. |

Sebuah tahap bisa punya **output wajib sendiri** yang menggantikan output peran (mis. Designer di Explainer Pendek wajib menghasilkan `design/*.png`, Composer di Carousel wajib `slides/*.png`). Output tahap belum bisa diatur dari halaman Team; editor menyimpannya apa adanya. Output tahap dibaca dari team saat dipakai, jadi mengubah team juga mengubah pemeriksaan selesai pada produksi yang sedang berjalan.

Team bawaan hanya dibuat kalau belum ada. Instruksi peran bawaan yang belum kamu ubah diperbarui otomatis saat start (profil default yang kamu pilih tetap).

### Aset

Halaman **Aset** adalah perpustakaan karakter, lokasi, dan materi lain yang dipakai ulang antar produksi.

- **Jenis:** `character`, `location`, `object`, `style`, `logo`, `audio`, `voice`.
- **Status:** `draft`, `active`, `archived`. Aset yang disimpan peran lewat `openace asset save` berstatus **draf** dan tidak muncul di `asset list/search` maupun form produksi sampai kamu menekan **Aktifkan**. Aset yang kamu unggah langsung aktif.
- **Versi:** tiap perubahan file menambah versi baru; versi lama tetap tersimpan.
- **Produksi mengunci versi.** Aset yang dipilih di form produksi (atau dipakai agent lewat `asset use`) disalin ke `assets/<id>/v<n>/` di folder produksi dan versinya dikunci. Perubahan aset sesudahnya tidak mengubah produksi yang berjalan; hanya `asset use --version <n>` yang menggeser kunci.
- **Batas unggah:** hanya file gambar atau audio, paling besar 25 MiB per file dan 100 MiB per permintaan.
- Draf yang disimpan peran di sebuah produksi bisa dihapus sekaligus lewat API `DELETE /api/productions/<id>/draft-assets` (belum ada tombolnya di UI).

### Halaman Agent

Selain profil agent, halaman Agent punya empat bagian:

- **Kunci layanan:** kunci `gemini`, `elevenlabs`, dan `openai`. Hanya status "terisi" dan waktu ubah yang ditampilkan.
- **Mesin gambar:** tambah, ubah, hapus, dan pilih mesin default.
- **Suara narasi:** suara dan model ElevenLabs default (model awal `eleven_multilingual_v2`; `--voice` di `openace tts` menimpa suara default).
- **Remotion:** versi Node, status (`Belum disiapkan`, `Sedang disiapkan…`, `Siap`, `Gagal`, `Perlu disiapkan ulang`), log setup, dan tombol **Siapkan Remotion** (lihat bagian Render).

## Alat untuk agent

### Kunci layanan

- Kunci disimpan terenkripsi (AES-256-GCM) di database. Kunci enkripsinya ada di `<OPENACE_HOME>/secret.key`: 32 byte acak, mode 0600, dibuat saat pertama dipakai. File dengan izin lebih longgar ditolak. Siapa pun yang bisa membaca file itu beserta database bisa membuka kuncinya, jadi jaga `<OPENACE_HOME>`.
- **Agent tidak pernah melihat kunci.** Kunci tidak ada di variabel lingkungan, file produksi, prompt, log, respons API, maupun event. API hanya mengembalikan `{provider, set, updatedAt}`. Kunci dipakai server sendiri saat agent menjalankan `openace tts` atau `openace image`, dan hanya dikirim ke penyedianya lewat header permintaan.
- `openai` bisa disimpan, tetapi hanya dikirim ke `https://api.openai.com`. Mesin berprovider `openai` dengan `baseUrl` lain (mis. `gemini-bridge` lokal) tidak pernah menerima kunci itu.

### Izin alat per peran

Server menolak dengan 403 `peran ini tidak boleh memakai <alat>` kalau peran tugas tidak punya skill yang disyaratkan.

| Alat | Skill yang disyaratkan |
|---|---|
| `tts` | `narration-tts` |
| `image` | salah satu dari `character-sheet`, `visual-style`, `carousel-design` |
| `asset save` | salah satu dari `character-sheet`, `visual-style` |
| `render video`, `render still` | `remotion-composition` |
| `render frames` | salah satu dari `remotion-composition`, `review-rubric` |

`asset list/search/show/use`, `tts voices`, dan `image engines` boleh dipakai semua peran. `skill show/path` boleh dipakai semua peran, tetapi hanya untuk skill milik peran itu sendiri (skill lain ditolak 403). Karena izin mengikuti skill, mencabut skill dari sebuah peran juga mencabut alatnya.

### TTS (ElevenLabs)

`openace tts --in script/narasi.txt --out audio/narasi.mp3 --alignment audio/alignment.json` membaca teks dari `--in`, memanggil ElevenLabs dengan kunci yang tersimpan, dan menulis audio (dan alignment kata kalau `--alignment` diisi). Suara diambil dari `--voice`, atau dari suara default di halaman Agent; kalau keduanya kosong, perintah gagal dengan pesan yang menyuruh memilih suara. Batas waktu 120 detik (504 `alat kehabisan waktu`).

### Mesin gambar

Mesin gambar dikelola di halaman Agent. Tiga mesin bawaan dibuat saat pertama jalan:

| Mesin | Cara kerja |
|---|---|
| `gemini` (default) | Gemini API dengan kunci `gemini`, mendukung gambar referensi (`--ref`). Model bisa diubah; bawaannya `gemini-3.1-flash-image-preview`. **Nama model ini bisa berubah atau dicabut oleh Google; kalau ditolak, ganti di halaman Agent.** |
| `codex-cli` | Menjalankan Codex CLI yang sudah kamu pasang dan login. **Memakai kuota akun Codex-mu**, bukan kunci API. Mendukung `--ref`. |
| `gemini-bridge` | Server lokal yang kompatibel dengan OpenAI di `http://127.0.0.1:20133`, misalnya jembatan Gemini web yang kamu pasang dan jalankan sendiri. OpenACE hanya memanggil `/v1/images/generations` dan tidak memasang atau menjalankan jembatan itu. **Tidak mendukung gambar referensi.** |

Template perintah `codex-cli` (tidak lewat shell; `{prompt}`, `{size}`, `{out}`, `{dir}` diganti di dalam tiap argumennya, `{refs_flags}` jadi `-i <ref>` per referensi; `--` perlu karena `-i` Codex menerima banyak file, jadi tanpa itu prompt terbaca sebagai gambar. Perintah bawaan lama yang belum diubah pemilik diperbarui otomatis saat start):

```
codex exec --skip-git-repo-check --ephemeral -s workspace-write -C {dir} {refs_flags} -- "Buat gambar dengan alat pembuat gambarmu: {prompt}. Ukuran/rasio {size}. Simpan hasilnya sebagai file PNG di {out}. Jawab hanya dengan path file."
```

Kamu bisa menambah mesin sendiri: jenis `api` (provider `gemini` atau `openai`, dengan `baseUrl` dan model) atau jenis `cli` (template seperti di atas). Mesin default tidak bisa dihapus; pindahkan defaultnya dulu.

**Urutan pemilihan mesin:** `--engine` dari agent, lalu mesin yang dipilih di produksi, lalu mesin per peran di team, lalu mesin default. Mesin yang disebut tetapi tidak ada ditolak (400).

Hasil gambar divalidasi (PNG, JPEG, atau WebP). Batas waktu: gambar lewat API 180 detik, lewat CLI 600 detik. Output `tts` dan `image` didaftarkan otomatis sebagai artefak tugas (origin `tool:tts` dan `tool:image:<engine>`).

### Render (Remotion)

Render dijalankan oleh server, bukan oleh agent. Agent (Composer) mengisi data komposisi atau mengubah kode React di folder `remotion/` produksinya, lalu memanggil `openace render`.

**Setup sekali.** Tekan **Siapkan Remotion** di halaman Agent. Server menjalankan `npm ci --no-audit --no-fund` lalu `npx remotion browser ensure` di `<OPENACE_HOME>/remotion-template/`: mengunduh paket Remotion (sekitar 200 MB) dan Chrome Headless Shell (sekitar 140 MB). Butuh Node.js 18 atau lebih baru. Template tertanam di binary dan ditulis ulang ke folder itu kalau versinya berubah; kalau `package-lock.json` ikut berubah, status jadi **Perlu disiapkan ulang**. Selama setup berjalan, render ditolak; setup ditolak (409) selama ada render yang berjalan atau antre.

**Per produksi.** Produksi yang team-nya punya peran ber-skill `remotion-composition` mendapat `remotion/` berisi salinan sumber template (`src/`, `package.json`, `tsconfig.json`, `remotion.config.ts`) dan symlink `node_modules` ke template bersama. Salinan di produksi tidak pernah ditimpa, jadi editan Composer aman. Sebelum tiap render, media produksi (gambar, audio, video, font, dan JSON seperti `alignment.json` dari `design/`, `audio/`, `assets/`, `slides/`) disalin ke `remotion/public/` dengan struktur yang sama; symlink dan file di luar produksi tidak pernah diikuti.

**Komposisi.** `Main` 1080×1920 @30fps dari `remotion/src/data/video.json` (adegan: gambar, durasi, gerak, teks layar; narasi dan subtitle per kata dari `alignment.json`). `Slide` 1080×1350 dan `SlideSquare` 1080×1080 dari `remotion/src/data/carousel.json`, satu slide per render (`--props '{"index":N}'`), dengan gambar sebagai latar penuh (`layout: background`, bawaan) atau kartu (`layout: card`). Teks dijaga di dalam safe zone: 250 px dari atas, 420 px dari bawah, 80 px kiri-kanan. Skill `remotion-composition` menjelaskan semuanya ke Composer.

**Aturan:**

- **Satu render sekaligus** di seluruh server; panggilan berikutnya menunggu giliran.
- **Batas waktu** (termasuk waktu antre): `render video` 900 detik, `render still` 120 detik, `render frames` 180 detik. Lewat batas → 504 `alat kehabisan waktu`.
- **Output:** `render video` hanya `.mp4` (default `renders/video.mp4`); `render still` dan `render frames` hanya `.png` (default lembar kontak `renders/contact.png`). Path harus di dalam produksi. Hasilnya didaftarkan otomatis sebagai artefak (origin `tool:render`).
- **Progres di kartu:** selama render, kartu dan panel tugas menampilkan tahap (`Menyiapkan` saat bundling, `Merender`, `Encode`) dan persennya. Progres tidak disimpan.
- **Hentikan atau Ulangi** di tengah render membatalkan render itu dalam sekitar satu detik (proses node, Chrome, dan anak-anaknya dimatikan) dan panggilannya dijawab 409.
- Remotion belum siap → 400 `Remotion belum disiapkan; tekan "Siapkan Remotion" di halaman Agent`. Render gagal → 502 dengan pesan galatnya.

## Prasyarat

- Go 1.27
- Node 22 atau lebih baru
- CLI agent yang mau dipakai, dipasang dan sudah login sendiri oleh pengguna. OpenACE tidak memasang atau me-login-kan agent.

## Build dan jalan

```sh
make build        # build UI (web/dist), lalu binary Go dengan UI tertanam
./openace serve   # buka http://127.0.0.1:7878
```

Untuk pengembangan, `make dev` menjalankan server Go (`go run ./cmd/openace serve`) dan server dev Vite sekaligus; Ctrl-C menghentikan keduanya. Vite meneruskan `/api` ke `127.0.0.1:7878`.

```sh
make dev
make test         # go test ./... dan tes web (vitest)
```

Tanpa `make`, build manual: `cd web && npm ci && npm run build`, lalu `go build -o openace ./cmd/openace`.

### Lokasi data

Semua data (database, sesi, konfigurasi) disimpan di `~/.openace`. Ubah dengan variabel lingkungan `OPENACE_HOME`. Untuk mencoba tanpa menyentuh data asli:

```sh
OPENACE_HOME=$(mktemp -d) ./openace serve
```

## Perhatian: prompt pertama agent

Ada satu prompt yang tidak dijawab OpenACE untukmu:

- **Mode "Bypass Permissions" (Claude Code).** Preset Claude Code memakai `--dangerously-skip-permissions`, jadi Claude Code meminta persetujuan sekali. Kamu sendiri yang harus menerimanya satu kali, misalnya dengan menjalankan `claude --dangerously-skip-permissions` di terminal lalu menyetujuinya. OpenACE tidak pernah menerimanya atas namamu.

## Perhatian: kepercayaan folder sesi

Claude Code dan Antigravity CLI bertanya "Do you trust this folder?" saat pertama kali jalan di sebuah folder. Antigravity CLI juga baru memuat hook `.agents/hooks.json` kalau foldernya sudah dipercaya saat agent mulai. Supaya prompt ini tidak muncul di folder sesi buatan OpenACE sendiri, **sebelum memulai sesi, OpenACE menulis ke file konfigurasi agent milikmu:** (`<OPENACE_HOME>` di bawah ditulis sebagai path absolut dengan symlink sudah diurai, misalnya `/private/var/...` untuk `/var/...` di macOS, karena begitulah agent melihat folder kerjanya)

- **Claude Code:** `projects["<OPENACE_HOME>/sessions"].hasTrustDialogAccepted = true` di `~/.claude.json`, atau di `$CLAUDE_CONFIG_DIR/.claude.json` kalau `CLAUDE_CONFIG_DIR` diisi. Kepercayaan pada folder induk ini mencakup semua folder sesi di dalamnya, jadi cukup ditulis sekali. Isi lain file itu tidak diubah, dan file itu hanya ditulis ulang kalau entri itu belum bernilai `true`. Kalau file itu belum ada (Claude Code belum disiapkan), OpenACE tidak membuatnya.
- **Antigravity CLI:** path folder sesi ditambahkan ke `trustedWorkspaces` di `~/.gemini/antigravity-cli/settings.json`, satu entri per folder sesi, karena Antigravity hanya memercayai path yang persis sama. Entri folder sesi lain di `<OPENACE_HOME>/sessions` yang foldernya sudah tidak ada ikut dihapus supaya daftarnya tidak terus bertambah. Entri di luar folder itu tidak disentuh, begitu juga isi lain file itu. Kalau `settings.json` belum ada, OpenACE membuatnya. Kalau folder `~/.gemini/antigravity-cli` belum ada (Antigravity CLI belum disiapkan), OpenACE tidak menulis apa pun.

**Folder produksi** (`<OPENACE_HOME>/productions/<id>`) diperlakukan sama karena milik OpenACE juga:

- **Claude Code:** root `<OPENACE_HOME>/productions` (path yang sudah diurai symlink-nya) ditandai dipercaya sekali, sehingga mencakup semua folder produksi di dalamnya.
- **Antigravity CLI:** path persis tiap folder produksi ditambahkan ke `trustedWorkspaces`. Fungsi yang sama dipakai untuk folder sesi dan folder produksi, jadi pembersihan entri basi juga berlaku di sini: saat memercayai satu folder, entri lain dengan induk yang sama (sesama folder di `productions/`) yang foldernya sudah tidak ada ikut dihapus. Saat ini OpenACE belum punya fitur menghapus produksi, jadi praktis belum ada yang terhapus.
- **Codex:** kepercayaan hook seperti di bagian Codex di bawah.

Hanya folder sesi dan folder produksi buatan OpenACE yang dipercaya, yaitu saat kamu tidak mengisi folder. **Folder yang kamu pilih sendiri tidak pernah dipercaya otomatis**, jadi project-mu tetap memunculkan prompt bawaan agent. Penulisan juga hanya terjadi saat agent itu dipakai: sesi Claude Code hanya menyentuh file Claude Code, dan sesi Antigravity CLI hanya menyentuh file Antigravity CLI. Kalau penulisan gagal, sesi tetap dimulai dan prompt-nya akan muncul seperti biasa.

## Hasil verifikasi E2E

Diuji langsung di browser (Claude Code 2.1.330, Codex CLI 0.171.0, Antigravity CLI 1.5.13):

- Hook working lalu done jalan untuk Claude Code, Codex, dan Antigravity CLI.
- `.agents/hooks.json` yang sudah ada di folder digabung, bukan ditimpa: entri milik project tetap ada.
- Tombol Hentikan, agent keluar sendiri, backlog terminal setelah reload, error agent belum terpasang, restart server (normal dan kill -9), dan penolakan Host asing juga sudah dicoba.

## Hasil verifikasi E2E Plan 2

Diuji langsung di browser dengan Claude Code (model Claude Haiku) untuk Researcher dan Scriptwriter, dan Codex untuk Scriptwriter lewat Ulangi dengan ganti profil:

- Form produksi baru membuat produksi dan papannya langsung terbuka.
- Researcher berjalan di folder produksi tanpa prompt kepercayaan folder, mendaftarkan artefak (`artifact put`) lalu melapor `report done`. Sesinya ditutup otomatis.
- Scriptwriter mulai setelah Researcher selesai dan menulis `script/script.md` serta `script/storyboard.json`. Produksi menjadi Selesai.
- Pratinjau `research.md` tampil di panel kartu.
- Ulangi pada Researcher mengembalikan Scriptwriter ke Backlog dan menjalankan rantainya lagi (artefak v2).
- Ulangi Scriptwriter dengan profil Codex menghasilkan artefak v3.
- Tanya-jawab: Researcher menjalankan `openace ask`, kartunya pindah ke Butuh kamu dengan pertanyaannya. Jawaban pemilik diketik ke sesi itu, lalu agent melanjutkan dan risetnya mengikuti jawaban tersebut. Catatan: agent kadang juga melapor `blocked` sambil menunggu jawaban. Kartunya tetap di Butuh kamu dan selesai normal setelah dijawab.

Belum dicoba langsung, hanya dicakup tes otomatis: pemulihan setelah server restart dan Antigravity CLI di produksi.

## Hasil verifikasi E2E Plan 3

Diuji langsung di browser dengan team "Riset, Naskah, Visual & Narasi", Claude Code (model Claude Haiku) untuk keempat peran, dan mesin gambar `codex-cli`:

- Database Plan 2 yang sudah ada (`user_version` 2) ter-migrasi tanpa masalah. Form produksi langsung mengisi profil untuk peran bawaan.
- Researcher lalu Scriptwriter selesai. Designer dan Narrator berjalan paralel setelah Scriptwriter.
- **TTS:** Narrator memakai `openace tts` dengan kunci ElevenLabs yang diisi pemilik. Hasilnya MP3 32,6 detik dan `alignment.json` (`words` dan `characters`, 76 kata). Keduanya terdaftar otomatis sebagai artefak `tool:tts`. Narrator melapor `partly` karena durasinya 12,4% di atas storyboard, sesuai skill (batas 10%), dan kartunya pindah ke Butuh kamu.
- **Gambar:** Designer membuat `design/style.md` dan dua gambar 1080×1920 lewat Codex CLI. Keduanya terdaftar sebagai `tool:image:codex-cli` dan tercatat di log gambar. Codex menimpa file output kosong yang disiapkan OpenACE.
- **Bug yang ditemukan dan diperbaiki:** gambar dengan `--ref` gagal di Codex, karena `-i` menerima banyak file sehingga prompt terbaca sebagai gambar. Template sekarang memakai `--` sebelum prompt, dan perintah bawaan lama diperbarui saat start. Setelah perbaikan, perintah yang sama dengan satu gambar referensi menghasilkan kucing yang sama di adegan baru.
- **Aset:** "Simpan ke aset" pada `design/gambar-a.png` membuat aset karakter "Kucing Oyen" (v1, aktif) dengan deskripsi dan tag.
- Ulangi Designer: agent memeriksa artefak yang sudah ada dan memakai ulang gambarnya, tidak membuat ulang.

Belum dicoba langsung, hanya dicakup tes otomatis: mesin `gemini` dan `gemini-bridge` (tidak ada kunci Gemini atau jembatan yang berjalan), pemakaian aset terkunci di produksi baru (`assetIds`), dan batas waktu alat yang sebenarnya.

## Hasil verifikasi E2E Plan 4

Diuji langsung di browser (macOS, Node 26.8.2, Remotion 4.0.545) dengan Claude Code (model Claude Haiku) untuk semua peran dan mesin gambar `codex-cli`:

- **Setup:** "Siapkan Remotion" di halaman Agent selesai dalam sekitar 20 detik (paket npm dan Chrome Headless Shell 140 MB), status berubah jadi Siap dengan log setup. Composer bawaan yang belum diubah otomatis mendapat skill `remotion-composition`.
- **Explainer Pendek** ("Kenapa lebah membuat madu", TikTok): produksi baru langsung punya `remotion/` dengan symlink `node_modules`. Researcher, Scriptwriter, lalu Designer dan Narrator paralel (narasi ElevenLabs 23,2 detik, 52 kata). Composer mengisi `video.json` dari storyboard dan `alignment.json`, mengecek frame dengan `render frames` (lembar kontak), merender `renders/video.mp4` (23,7 detik, H.264 + AAC, 1080×1920 @30fps, gambar per adegan, teks layar, dan subtitle per kata), lalu mengecek hasilnya lagi. Pratinjau video di panel tugas memutar file itu.
- **Bug yang ditemukan dan diperbaiki:** di percobaan pertama Designer selesai hanya dengan `design/style.md` karena output tahapnya belum mewajibkan gambar, sehingga Composer (yang tidak boleh membuat gambar) berhenti di Butuh kamu. Tahap Designer di Explainer Pendek dan Cerita Pendek sekarang wajib `design/*.png`, dan instruksi Designer menyuruh membuat satu gambar per adegan. Setelah diulang, Designer membuat `design/s1.png` sampai `s3.png` dan video berhasil dirender.
- **Carousel** ("3 fakta unik tentang gurita"): Designer menulis `design/carousel.md` dan tiga gambar slide; Composer mengubahnya jadi `carousel.json` dan merender `slides/01.png` sampai `03.png` (1080×1350) dengan gambar sebagai latar penuh dan teks di atasnya. Selama render, kartu Composer menampilkan progres `Menyiapkan` lalu `Merender` beserta persennya.
- **Kebersihan:** setelah render selesai tidak ada proses Chrome yang tertinggal, dan bundle Remotion dibuat di folder render sementara milik produksi lalu dihapus (sebelum perbaikan, tiap render meninggalkan sekitar 43 MB di `$TMPDIR`).

Belum dicoba langsung, hanya dicakup tes otomatis: Hentikan di tengah render (Chrome ikut dimatikan; diuji dengan probe Remotion asli oleh implementer), batas waktu render yang sebenarnya, render bersamaan dari dua produksi, dan setup ulang saat status **Perlu disiapkan ulang**.

## Perhatian: kepercayaan hook Codex

Codex hanya menjalankan hook yang sudah dipercaya. Supaya hook OpenACE jalan, **sebelum memulai sesi Codex, OpenACE menulis entri `trusted_hash` untuk perintah hook miliknya sendiri ke `$CODEX_HOME/config.toml` kalau `CODEX_HOME` diisi, selain itu ke `~/.codex/config.toml`.** Ini mengubah file konfigurasi Codex milikmu. Entri hanya mencakup perintah hook OpenACE, tetapi periksa file itu kalau ingin tahu persisnya.

## Spike Remotion

Folder [`spikes/remotion`](spikes/remotion) membuktikan bahwa Remotion 4.x bisa merender MP4 1080x1920 tanpa ffmpeg sistem (Remotion membawa ffmpeg sendiri) dan mengunduh Chrome Headless Shell otomatis saat render pertama (sekitar 140 MB). Hasil dan kendalanya ada di [`spikes/remotion/FINDINGS.md`](spikes/remotion/FINDINGS.md). Spike ini bukan bagian dari binary `openace`.

**Lisensi Remotion:** gratis untuk individu dan perusahaan sampai 3 karyawan. Perusahaan yang lebih besar perlu lisensi perusahaan. Baca syarat lengkapnya di <https://www.remotion.dev/license>.

## Sisa pekerjaan

- Preset OpenCode ada, tetapi tidak dipakai dan tidak diuji.
- Linux belum diuji untuk Remotion (unduhan Chrome Headless Shell, dependensi sistem, binary compositor).
- Plan 5 sampai 7 menyusul: Cloner; Reviewer dan Director; ekspor dan unggah YouTube. Urutannya ada di §7 dokumen rancangan. Team Clone menunggu Plan 5; Reviewer dan Publisher di team video menunggu Plan 6 dan 7.
- Output wajib per tahap belum bisa diatur dari halaman Team. Team bawaan juga tidak diperbarui di instalasi yang sudah ada (hanya dibuat kalau belum ada).
- Kalau node mati sendiri (bukan karena dibatalkan), Chrome milik Remotion bisa tertinggal. Pembatalan, batas waktu, Hentikan, Ulangi, dan server mati sudah mematikannya.
- Batas waktu Bash yang lebih panjang hanya diatur untuk Claude Code. Codex dan Antigravity bisa memotong `openace render` yang lama lalu mengulanginya; server tetap menyelesaikan render pertama.
- Durasi adegan dihitung dari jumlah kata narasi per adegan, jadi bisa sedikit bergeser kalau Narrator mengeja angka (mis. "18" jadi "delapan belas").
- Musik latar dan efek suara belum ada di data komposisi (bisa lewat kode React).
- Peran, team, atau skill bawaan yang kamu hapus akan muncul lagi setelah server dinyalakan ulang (seed hanya menambah yang belum ada; editanmu tidak ditimpa).
- API OpenAI asli hanya menerima ukuran gambar tetap, sedangkan `--size` bebas (mis. `1080x1920`); mesin `openai` dengan `api.openai.com` bisa menolak ukuran yang tidak didukung. Mesin lokal seperti `gemini-bridge` tidak terpengaruh.
- Pengatur waktu "giliran selesai tanpa laporan" ditahan selama panggilan alat berjalan, tetapi alat yang diam di luar `openace` (mis. perintah shell yang lama tanpa output) masih bisa membuat kartu masuk Butuh kamu. Kartu tetap di sana, dan kalau agent lalu melapor, laporan itu tetap menyelesaikan kartunya.
- Tidak ada retry otomatis dan batas paralel (3) belum bisa diubah dari UI.
- Mesin gambar per peran di team dibaca langsung saat `openace image` dipanggil, tidak disalin ke produksi. Mengubah team mengubah mesin untuk produksi yang sedang berjalan juga (kecuali produksi itu memilih mesinnya sendiri).
- "Simpan ke aset" menyimpan file yang ada di disk saat itu, bukan versi artefak tertentu.
- Belum ada tombol di UI untuk menghapus sekaligus aset draf sebuah produksi (API-nya sudah ada).
- Kunci `openai` hanya dikirim ke `api.openai.com`; mesin OpenAI-compatible lain yang butuh kunci belum didukung.

## Atribusi

Preset agent dan definisi hook diadaptasi dari enowX (lisensi MIT). Teks lisensinya ada di [`third_party/enowx/LICENSE`](third_party/enowx/LICENSE).
