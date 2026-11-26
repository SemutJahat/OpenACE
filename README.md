# OpenACE

*Open Agentic Creator Environment.* Aplikasi web lokal yang menjalankan agent CLI (Claude Code, Codex, Antigravity CLI, OpenCode) sebagai satu kru untuk membuat konten pendek 9:16. Rancangan lengkap ada di [`docs/superpowers/specs/2026-11-21-openace-design.md`](docs/superpowers/specs/2026-11-21-openace-design.md).

Status: **Plan 7 (ekspor dan unggah YouTube), plan terakhir v1.** Fondasinya: Plan 1 (server, penyimpanan, sesi agent di PTY, terminal live di web), Plan 2 (produksi, papan kanban, mesin pipeline), Plan 3 (peran, skill, team, kunci layanan, mesin gambar, TTS, perpustakaan aset), Plan 4 (render video dan carousel dengan Remotion), Plan 5 (`openace fetch` dan `openace transcribe`), dan Plan 6 (Reviewer dan Director). Plan 7 menambah Publisher: ia menyusun teks dan file per platform di `export/<platform>/`, tiap paket bisa diunduh sebagai zip, ada halaman Galeri, dan paket YouTube Shorts bisa diunggah langsung dari UI. Fitur Judul ke Video menambah team bawaan baru yang membuat video dari judul; team bawaan sekarang Carousel dan Judul ke Video.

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
| `openace tts --in <file> --out <file> [--voice <suara>] [--alignment <file>]` | Mengubah teks narasi jadi audio lewat Gemini atau ElevenLabs, sesuai suaranya. `--voice` berupa rujukan suara (`gemini:<Nama>`, atau ID suara ElevenLabs). `--alignment` menulis juga alignment kata. |
| `openace tts voices` | Daftar suara: 30 suara Gemini (selalu ada, tanpa kunci ElevenLabs) lalu suara untuk kunci ElevenLabs yang tersimpan (id, nama, label, penyedia). |
| `openace image --prompt <teks> --out <file> [--ref <file>]... [--size WxH] [--engine <id>]` | Membuat gambar. `--ref` boleh diulang. |
| `openace image engines` | Daftar mesin gambar dan mana yang default. |
| `openace render video [--composition Main] [--out renders/video.mp4] [--props <json>]` | Merender video MP4 dari komposisi Remotion produksi. Mencetak path dan durasi (detik). |
| `openace render still --composition <id> --out <file.png> [--frame <n>] [--props <json>]` | Merender satu frame jadi PNG, mis. slide carousel (`--props '{"index":0}'`). |
| `openace render frames [--in <video> \| --composition Main] [--at 1,5.5 \| --count 6] [--out renders/contact.png]` | Lembar kontak beberapa frame (dari video jadi atau langsung dari komposisi) untuk dicek sebelum atau sesudah render penuh. `--count` paling banyak 12. |
| `openace render probe --in <file>` | Memeriksa video atau gambar di folder produksi lewat ffprobe bawaan Remotion. Mencetak JSON: `seconds`, `width`, `height`, `fps`, `videoCodec`, `audioCodec`, `hasAudio`. |
| `openace fetch <url> [--meta] [--transcript] [--video] [--lang <kode>]` | Mengambil metadata, transkrip, dan video dari link YouTube, TikTok, atau Instagram ke `source/<platform>-<id>/`. Tanpa flag berarti ketiganya. Mencetak foldernya lalu `transcript: captions\|auto-captions\|stt\|none`. |
| `openace transcribe <file> [--lang <kode>]` | Mentranskrip video atau audio di folder produksi (mis. video yang diambil `openace fetch` di `source/<platform>-<id>/`) ke `transcript.json` dan `transcript.txt` di folder yang sama. Mencetak foldernya. |
| `openace frames <video> [--count N]` | Mengambil frame dari video di folder produksi untuk analisis visual (paling banyak 24 per video). |
| `openace copywriting check <folder>` / `list [--signatures]` / `save --source --name --language --signature --format --transcript` / `skip --source a,b --same-as <id>` | Analisis Copywriting: memeriksa apakah video sudah dianalisis, melihat daftar dan tanda tangan (hook, struktur, CTA) yang ada, menyimpan format baru, atau melewati sumber yang sama dengan format yang sudah ada. |
| `openace visual check <folder>` / `list` / `save --name --summary --family --art-style --signature --style --sources a,b --frames f1,f2` / `skip` | Analisis Visual: sama seperti `copywriting`, untuk gaya visual (keluarga dan gaya seni jadi tanda tangannya; maksimal 12 frame per gaya). |
| `openace export pack --platform <id> [--video <file>] [--slides <pola>] [--alignment <file>]` | Publisher menyusun paket satu platform di `export/<id>/`: memeriksa `post.json` terhadap batas platform dan durasi video, menyalin video atau slide, menulis file teks, `subtitles.srt` (kalau ada alignment), dan `files.json`, lalu mendaftarkan semuanya sebagai artefak. Default: `renders/video.mp4`, `slides/*.png` (paling banyak 20), `audio/alignment.json`. Hanya untuk peran dengan skill `export-package`. |
| `openace asset list [--kind <k>]` / `asset search <kueri> [--kind <k>]` | Mencari aset yang aktif di perpustakaan. |
| `openace asset show <id>` | Detail aset (JSON). |
| `openace asset use <id> [--version <n>]` | Menyalin aset ke `assets/<id>/v<n>/` di folder produksi, mengunci versinya, dan mencetak foldernya. |
| `openace asset save --kind <k> --name <n> [--description <d>] [--tags a,b] <file>...` | Menyimpan file produksi sebagai aset **draf**. |
| `openace say <pesan>` | Director mengirim pesan ke pemilik (tampil di chat Director). |
| `openace director status` | Director melihat status tiap tugas produksinya: satu baris per tugas, `<tahap> · <Peran> · <status>[ · <note>]`. |
| `openace director retry <tahap> --note <catatan>` | Director mengulang tugas sebuah tahap dengan catatan (`Catatan dari Director:`). |
| `openace director answer <tahap> <jawaban>` | Director menjawab pertanyaan pekerja di tahap itu. |
| `openace version` | Menampilkan versi. |

Perintah agent (`report`, `ask`, `artifact`, `task`, `skill`, `tts`, `image`, `asset`, `render`, `fetch`, `transcribe`, `frames`, `copywriting`, `visual`, `export`) hanya jalan di dalam sesi tugas (lewat variabel `OPENACE_SESSION`, `OPENACE_TOKEN`, `OPENACE_TASK`, `OPENACE_SOCKET`, `OPENACE_BIN` yang diisi OpenACE). `say` dan `director` hanya jalan di dalam sesi Director (lewat `OPENACE_DIRECTOR`, tanpa `OPENACE_TASK`); di luar itu exit 2 `perintah ini hanya untuk Director`. Sesi Director tidak bisa memakai perintah tugas (`report`, `tts`, dan seterusnya), dan sesi tugas tidak bisa memakai `say` atau `director` (403). Berbeda dengan `openace hook`, perintah ini boleh gagal. `tts` dan `image` boleh berjalan sampai 11 menit di sisi klien; batas sebenarnya ada di server (lihat bagian Alat). Kalau `openace` terputus di tengah jalan (mis. batas waktu perintah agent habis), server tetap menyelesaikan panggilan itu, menulis file, dan mendaftarkan artefaknya, kecuali tugasnya sudah dihentikan atau diulang (retry) selama itu: hasilnya dibuang, tidak ada file atau artefak, dan panggilan itu dijawab 409. Sesi Claude Code dijalankan dengan `BASH_DEFAULT_TIMEOUT_MS=1020000` dan `BASH_MAX_TIMEOUT_MS=1200000` supaya perintah Bash tidak terpotong lebih dulu (perintah `render` menunggu sampai 16 menit). Exit code: 0 sukses, 1 ditolak atau gagal (pesan ke stderr), 2 salah pakai.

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
| Judul dan brief | Brief ditulis ke `brief.md` di folder produksi. Untuk team Judul ke Video, brief disembunyikan dan form meminta Judul, Goal (opsional), serta Persona, Copywriting, dan Gaya visual (ketiganya wajib). |
| Team | Pilih salah satu team (bawaan atau buatanmu). Alur peran mengikuti team itu. |
| Bahasa | Default `id`. |
| Platform | YouTube Shorts, Instagram, Facebook, TikTok. |
| Profil per peran | Satu dropdown profil agent untuk tiap peran di team. Isian awalnya dari pemetaan team, lalu profil default peran, lalu profil pertama. Pemetaan disimpan per produksi. |
| Mesin gambar | Pilihan mesin gambar untuk produksi ini (kosong: ikut team atau default). |
| Aset | Pilih aset aktif dari perpustakaan. Versi terbarunya disalin ke `assets/<id>/v<n>/` dan dikunci untuk produksi ini. |

Setelah dibuat, papan produksi itu langsung terbuka dan tugas yang siap langsung antre. Peran bawaan (antara lain Researcher, Penulis Narasi, Storyboarder, Animator, Scriptwriter, Designer, Narrator, Composer, Publisher, Reviewer, Director) ada di halaman Peran. Team dengan Reviewer atau Publisher baru ditambahkan oleh plan yang membawa alatnya; sementara itu kamu bisa membuatnya sendiri di halaman Team.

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
- **Review** (hanya kartu Reviewer): keputusan, skor isi/visual/teknis, dan masalah per peran dari `review.json`. Tiap peran punya tombol **Minta revisi ke <Peran>** yang membuka catatan berisi masalah dan perbaikannya; kirim untuk mengulang tugas peran itu dengan catatan tersebut. Selagi Reviewer menilai ulang, judulnya menjadi "Review sebelumnya".
- **Riwayat:** urutan kejadian tugas.
- **Setujui** (kartu Butuh kamu): menerima hasil apa adanya, mis. kartu yang melapor `partly`. Output wajib tetap diperiksa; kalau ada yang kurang, muncul `artefak wajib belum ada: <pola>`. Kartu pindah ke Selesai dengan catatan `disetujui pemilik`, sesinya dihentikan, dan tahap berikutnya jalan.
- **Catatan untuk percobaan berikutnya** (opsional, paling panjang 8 KiB): diisi sebelum **Ulangi**. Catatan disimpan sebagai `Catatan dari pemilik:` dan tampil di prompt tugas di bagian `## Catatan untuk percobaan ini`. Ulangi tanpa catatan mengosongkan catatan lama.
- **Hentikan** (selagi berjalan) dan **Ulangi** (dengan pilihan profil lain). Hentikan langsung mengirim SIGTERM, lalu SIGKILL kalau sesi belum keluar setelah 3 detik; kartunya masuk Gagal dengan catatan `dihentikan pemilik`. Riwayat Ulangi menyebut nama profil hanya kalau profilnya diganti.

### Aturan mesin

- **Selesai ditentukan OpenACE, bukan agent.** Laporan `done` dihitung selesai hanya kalau semua pola output wajib peran itu cocok minimal satu file di folder produksi (misalnya Researcher: `research/research.md`; Scriptwriter: `script/script.md` dan `script/storyboard.json`; pola tiap peran bisa dilihat dan diubah di halaman Peran). Kalau ada yang kurang, kartu masuk Butuh kamu dengan catatan `artefak wajib belum ada: <pola>`. Laporan `failed` membuat kartu Gagal; `partly`, `nothing`, `blocked`, `refused` membuat kartu Butuh kamu.
- **Lupa lapor.** Kalau giliran agent selesai dan 30 detik berlalu tanpa laporan, kartu masuk Butuh kamu (`giliran selesai tanpa laporan`). Panggilan alat yang sedang berjalan (mis. `tts` atau `image`) menahan pengatur waktu ini, jadi alat yang lama tidak lagi memindahkan kartu ke Butuh kamu. Kalau sesinya keluar tanpa laporan, kartu Gagal (`sesi berakhir tanpa laporan`).
- **Paling banyak 3 agent berjalan bersamaan** (di semua produksi). Sisanya antre.
- **Tidak ada retry otomatis.** Mengulang lewat tombol Ulangi; satu-satunya yang mengulang tanpa kamu adalah Director (`director retry`), kalau kamu menjalankannya.
- **Ulangi** mengembalikan tugas itu ke Antre (percobaan bertambah, laporan dikosongkan). Semua tugas sesudahnya di alur kembali ke Backlog dan sesi mereka yang hidup dihentikan, jadi Scriptwriter jalan lagi setelah Researcher diulang. Boleh dari Butuh kamu, Gagal, maupun Selesai.
- Setelah laporan `done` (diterima) atau `failed`, sesi tugas dihentikan 3 detik kemudian (supaya `openace report` sempat dapat balasan) untuk membebaskan slot. Sesi di Butuh kamu dibiarkan hidup supaya kamu bisa mengetik. Ulangi menghentikan sesi lama dan sesi hilir yang hidup saat itu juga.
- **Kartu Butuh kamu tetap di sana** sampai agent melapor (laporan dari Butuh kamu tetap diterima) atau kamu menekan Ulangi. Menjawab lewat kotak jawaban mengembalikannya ke Dikerjakan.
- **Server mati saat produksi jalan:** setelah dinyalakan lagi, tugas yang sesinya hilang masuk Butuh kamu (`sesi hilang saat server mati`) dan tugas yang antre dijadwalkan lagi. Saat server berhenti, socket agent dan HTTP ditutup dulu, dan tidak ada sesi tugas baru yang dimulai; tugas yang belum sempat mulai tetap Antre untuk start berikutnya.

### Reviewer dan persetujuan akhir

Team video bawaan diakhiri tahap `review` (Reviewer, setelah Composer). Reviewer menilai hasil dengan skill `review-rubric`, memeriksa video lewat `render probe` dan `render frames`, lalu menulis `review.json` di root folder produksi (paling besar 256 KiB):

```json
{"decision": "revisi", "scores": {"isi": 4, "visual": 2, "teknis": 5},
 "issues": [{"role": "designer", "target": "design/s3.png", "problem": "karakter berbeda dari referensi", "fix": "buat ulang s3 dengan --ref assets/<id>/ref.png"}]}
```

- `decision` hanya `lolos` atau `revisi`. Skor `isi`, `visual`, dan `teknis` wajib, bilangan bulat 1 sampai 5. Tiap issue wajib punya `role`, `problem`, dan `fix`; `target` opsional.
- **Revisi menunggu pemilik, tanpa batas ronde.** Kartu Reviewer masuk Butuh kamu dengan catatan `Reviewer meminta revisi, menunggu keputusan pemilik`, dan panel menampilkan daftar issue-nya. Ada tiga pilihan: **Jalankan revisi**, **Setujui apa adanya** (persetujuan akhir, lihat di bawah), atau **Ulangi dengan catatan**. Ronde tetap bernomor (`revisi ke-<k>`) tetapi tidak ada batasnya; pemilik yang memutuskan kapan berhenti. **Jalankan revisi** (`POST /api/tasks/{id}/revise`; `GET /api/tasks/{id}/revision` membaca issue yang menunggu, 409 kalau tidak ada) memberi semua tugas dengan peran yang disebut di issue catatan `Revisi dari Reviewer (revisi ke-<k>)` berisi masalah dan perbaikannya. Tugas yang disebut paling hulu masuk Antre. Tugas lain yang disebut dan semua tugas hilir masuk Backlog; catatan tugas yang disebut tetap tersimpan sampai tugas itu jalan. Reviewer lalu menilai ulang. Review tiap ronde disalin ke `reviews/round-<n>.json`.
- **Persetujuan akhir:** kalau review `lolos`, kartu Reviewer masuk Butuh kamu dengan catatan `menunggu persetujuan akhir pemilik`. Tekan **Setujui** (pada revisi yang menunggu, **Setujui apa adanya**) untuk menyelesaikannya; aset draf produksi itu (mis. lembar karakter dari Designer) menjadi aktif di perpustakaan. Aset draf juga diaktifkan saat **Setujui** membuat semua tugas produksi selesai, termasuk di team tanpa tahap review. Aset draf produksi lain tidak tersentuh. Ulangi dari pemilik tidak menambah hitungan ronde. Director tetap bisa mengulang tugas sendiri lewat `director retry`.
- **Durasi bukan urusan Reviewer.** Reviewer tidak menilai panjang audio atau video, dan Narrator tidak melapor `partly` karena durasi: panjang video mengikuti narasi.
- **Review tidak sah** (file tidak ada atau terlalu besar, JSON rusak, field salah, atau `revisi` tanpa peran yang punya tugas di produksi ini): kartu Reviewer masuk Butuh kamu dengan catatan `review.json tidak sah: <alasan>`. Sesinya tetap hidup, jadi Reviewer bisa memperbaiki file lalu melapor lagi.

### Director

Director adalah satu sesi agent per produksi yang memantau produksi dan bisa kamu ajak bicara. Buka lewat tombol **Director** di papan, pilih profil, lalu **Mulai Director** (`POST /api/productions` juga menerima `directorProfileId` untuk memulainya langsung).

- Sesi Director berjalan di folder produksi dan **tidak dihitung** dalam batas 3 agent paralel. Paling banyak satu Director hidup per produksi. **Hentikan Director** membunuh sesinya; **Mulai lagi** memulai sesi baru (boleh dengan profil lain). Server yang dinyalakan ulang menandai Director lama berhenti.
- **Chat:** pesanmu (paling panjang 8 KiB) diketik ke terminal Director dengan awalan `[Pemilik] `. Director membalas lewat `say`. Pesan dari OpenACE tampil di chat yang sama: laporan pekerja, pertanyaan, tugas yang butuh perhatian, hasil review, dan `Produksi selesai`. Pemberitahuan itu juga dikirim ke Director dengan awalan `[OpenACE] `.
- **Waktu kirim:** pesan dan pemberitahuan diantre, lalu dikirim sekaligus saat giliran Director selesai (`done`, atau `idle` setelah ia sempat bekerja), tidak pernah saat ia sedang bekerja atau masih memulai. Setelah satu kiriman, kiriman berikutnya menunggu sampai Director terlihat bekerja lalu selesai lagi (paling lama 10 detik), jadi pemberitahuan yang datang beruntun digabung menjadi satu giliran. Teks diketik dulu, lalu Enter menyusul 0,3 detik kemudian supaya teks panjang tidak dianggap tempelan yang belum dikirim. Teks `[Pemilik]` atau `[OpenACE]` di dalam laporan pekerja ditulis `(Pemilik)` / `(OpenACE)` supaya tidak bisa menyamar. Satu kiriman paling besar 8 KiB; kalau lebih, pemberitahuan terlama dilewati dengan penanda `[OpenACE] (<n> pemberitahuan lama dilewati)`.
- Kalau Director gagal dimulai, alasannya tampil di chat panel Director.
- **Batasan:** Director hanya bisa `say`, `director status`, `director retry`, dan `director answer` untuk produksinya sendiri. Ia tidak menulis file produksi, tidak melapor, dan tidak memakai alat pekerja (403). Jawaban Director ke pekerja diketik sebagai satu baris (karakter kontrol diganti spasi). Terminalnya bisa dilihat lewat **Lihat terminal**.

### Publisher dan ekspor

Team bawaan Carousel dan Judul ke Video punya tahap `publish` (peran Publisher) setelah `review`. Karena Reviewer berhenti di persetujuan akhir, Publisher baru jalan setelah kamu menekan **Setujui**. Team bawaan yang belum kamu ubah dan peran Publisher di-upgrade otomatis saat server dinyalakan.

Publisher menulis teks tiap platform ke `export/<platform>/post.json` (paling besar 64 KiB, UTF-8, field lain ditolak), lalu menjalankan `openace export pack --platform <id>`. ID platform: `youtube-shorts`, `instagram`, `facebook`, `tiktok`.

| Platform | Field `post.json` | Batas | Durasi video maks. |
|---|---|---|---|
| `youtube-shorts` | `title`, `description`, `tags` | `title` wajib, 1-100 karakter; `description` paling besar 5000 byte; `<` dan `>` ditolak di keduanya; tiap tag 1-100 karakter tanpa koma, total tag plus pemisah paling besar 500 | 180 detik |
| `instagram` | `caption`, `hashtags` | lihat di bawah; paling banyak 30 hashtag | 180 detik |
| `facebook` | `caption`, `hashtags` | lihat di bawah | 90 detik |
| `tiktok` | `caption`, `hashtags` | lihat di bawah | 600 detik |

Untuk `caption` dan `hashtags`: `caption` wajib dan tidak kosong; hashtag ditulis tanpa `#`, tiap hashtag 1-100 karakter tanpa spasi, koma, atau `#`; caption, dua baris baru, dan hashtag (masing-masing diberi `#`) paling panjang 2200 karakter. Panjang dihitung dalam karakter, kecuali `description` (byte). Galat menyebut field dan batasnya, mis. `post.json tidak sah: title lebih dari 100 karakter`. Video yang lebih panjang dari batas platform ditolak dengan `video <n> detik melebihi batas <platform> <max> detik`; video tidak dipotong.

- **Platform default** kalau produksi tidak memilih: video ke keempat platform; carousel ke `instagram`, `facebook`, dan `tiktok`. Carousel melewati `youtube-shorts` karena tidak ada video. Ini aturan di skill dan instruksi peran, bukan dipaksa server.
- **Isi paket** yang ditulis `pack`:
  - `youtube-shorts`: `video.mp4`, `title.txt`, `description.txt`, `tags.txt` (tag dipisah `, `), `subtitles.srt` (hanya kalau alignment ada), dan `files.json`. Paket ini wajib punya video; slide diabaikan dengan peringatan.
  - `instagram`, `facebook`, `tiktok`: `video.mp4` dan/atau `slide-01.png`, `slide-02.png`, dan seterusnya, `caption.txt` (caption, baris kosong, hashtag), dan `files.json`.
  - `post.json` tetap ada di paket dan tercantum di `files.json` (bersama nama dan ukuran file lain, `seconds` kalau ada video, `srt`, dan `packedAt`). File lama yang tidak ditulis ulang dihapus saat paket ulang.
- Semua file paket terdaftar sebagai artefak dengan kind `export`.
- **Publisher tidak pernah mengunggah.** Ia tidak punya perintah unggah; unggahan YouTube hanya terjadi kalau kamu mengkliknya di UI.

### Ekspor, zip, dan Galeri

- Tombol **Ekspor** di papan membuka panel Ekspor. Panelnya menampilkan file tiap paket, dan status paket: "Belum dipaketkan" (belum ada `files.json`) atau "Dipaketkan <waktu>".
- **Unduh zip** memanggil `GET /api/productions/{id}/export/{platform}/zip`. Zip hanya berisi file biasa dengan nama datar yang aman, tanpa subfolder dan tanpa symlink. Platform tidak dikenal dijawab 400, paket kosong atau belum ada 404.
- Halaman **Galeri** menampilkan produksi yang selesai atau sudah berpaket, dengan video (atau slide pertama) dan tautan zip per platform.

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

Halaman **Peran** mengelola peran bawaan dan peran buatanmu: nama, instruksi, pola output wajib, profil default, dan daftar skill. Peran yang dipakai sebuah team tidak bisa dihapus.

### Skill

Halaman **Skill** mengelola perpustakaan skill (format Claude: folder berisi `SKILL.md` dengan frontmatter `name` dan `description`). Kamu bisa menambah, mengubah, mengimpor folder skill, dan menghapus skill buatanmu.

- Skill disimpan di `<OPENACE_HOME>/skills/<nama>/`. Agent membacanya lewat `"$OPENACE_BIN" skill show <nama>` atau `skill path <nama>`.
- Skill bawaan disalin ke folder itu kalau foldernya belum ada. Saat start, skill bawaan yang isinya masih persis salah satu versi bawaan lama diperbarui ke versi terbaru; skill yang sudah kamu ubah **tidak pernah ditimpa**. Skill bawaan tidak bisa dihapus, tetapi tombol **Kembalikan ke bawaan** menimpanya dengan versi yang tertanam di binary.
- Skill bawaan: `research-sources`, `content-blueprint`, `script-short-explainer`, `script-short-story`, `storyboard-format`, `character-sheet`, `visual-style`, `carousel-design`, `narration-tts`, `platform-specs`, `review-rubric`, `remotion-composition`, `title-narration`, `storyboard-timing`, `motion-animation`.

### Team

Halaman **Team** mengatur alur peran (tahap dan urutannya), profil per peran, dan mesin gambar per peran. Dua team bawaan:

| Team | Alur |
|---|---|
| Carousel (`carousel`) | Researcher, Scriptwriter, Designer (`design/carousel.md` dan gambar slide), lalu Composer merender `slides/*.png`, lalu Reviewer. |
| Judul ke Video (`judul-ke-video`) | Researcher, Penulis Narasi (narasi dan `script/sources.json`), Narrator (suara dan alignment kata), Storyboarder (`script/storyboard.json`), Animator (adegan Remotion, render `renders/video.mp4`), Reviewer, lalu Publisher. Tahap: `research`, `narration-script`, `voice`, `storyboard`, `animate`, `review`, `publish`. |

Sebuah tahap bisa punya **output wajib sendiri** yang menggantikan output peran (mis. Composer di Carousel wajib `slides/*.png`). Output tahap belum bisa diatur dari halaman Team; editor menyimpannya apa adanya. Output tahap dibaca dari team saat dipakai, jadi mengubah team juga mengubah pemeriksaan selesai pada produksi yang sedang berjalan.

Team bawaan Explainer Pendek, Cerita Pendek, Riset & Naskah, Riset, Naskah, Visual & Narasi, dan Clone & Reproduce sudah dihapus; hanya yang masih tersimpan sebagai bawaan yang dihapus, team buatanmu tidak disentuh. Produksi Clone & Reproduce lama (baris database dan foldernya di `~/.openace/productions/`) dihapus sekali saat start (ditandai pengaturan `cleanup.clone-reproduce`, jadi produksi yang dibuat sesudahnya tidak disentuh), lalu peran Cloner ikut dihapus kecuali masih dipakai team buatanmu. Selama ada team buatanmu dengan id `clone-reproduce`, pembersihan ini tidak dijalankan. Hanya folder langsung di dalam folder produksi yang dihapus; symlink, folder lain, dan folder yang masih dipakai produksi lain dilewati dan dicatat di log. Team bawaan dibuat kalau belum ada. Saat start, team bawaan yang alurnya (nama, jenis konten, dan tahap) masih persis versi bawaan lama diperbarui ke versi terbaru, mis. ditambah tahap review; profil dan mesin gambar per peran yang kamu pilih tetap. Team yang tahapnya sudah kamu ubah tidak disentuh. Tugas review menerima input dari semua tahap hulunya. Instruksi peran bawaan yang belum kamu ubah diperbarui otomatis saat start (profil default yang kamu pilih tetap).

### Aset

Halaman **Aset** adalah perpustakaan karakter, lokasi, dan materi lain yang dipakai ulang antar produksi.

- **Jenis:** `character`, `location`, `object`, `style`, `logo`, `audio`, `voice`.
- **Status:** `draft`, `active`, `archived`. Aset yang disimpan peran lewat `openace asset save` berstatus **draf** dan tidak muncul di `asset list/search` maupun form produksi sampai kamu menekan **Aktifkan**. Aset yang kamu unggah langsung aktif.
- **Versi:** tiap perubahan file menambah versi baru; versi lama tetap tersimpan.
- **Produksi mengunci versi.** Aset yang dipilih di form produksi (atau dipakai agent lewat `asset use`) disalin ke `assets/<id>/v<n>/` di folder produksi dan versinya dikunci. Perubahan aset sesudahnya tidak mengubah produksi yang berjalan; hanya `asset use --version <n>` yang menggeser kunci.
- **Batas unggah:** hanya file gambar atau audio, paling besar 25 MiB per file dan 100 MiB per permintaan.
- **Asal (origin):** `upload` (Unggahan), `role` (Buatan peran), atau `external` (Dari luar). Menyimpan file yang diambil `openace fetch` dari luar (lewat "Simpan ke aset" maupun `openace asset save`) membuat aset `external` dengan URL sumbernya; kreator dan waktu ambil disimpan di meta versi itu.
- Draf yang disimpan peran di sebuah produksi bisa dihapus sekaligus lewat API `DELETE /api/productions/<id>/draft-assets` (belum ada tombolnya di UI).

### Halaman Agent

Profil agent bisa diubah lewat tombol **Ubah**. Kolom Model berupa dropdown dari daftar model CLI (misalnya `agy models`), dengan pilihan **Default** dan **Lainnya…** untuk mengetik sendiri.

Selain profil agent, halaman Agent punya enam bagian:

- **Kunci layanan:** kunci `gemini`, `elevenlabs`, dan `openai`. Hanya status "terisi" dan waktu ubah yang ditampilkan.
- **Mesin gambar:** tambah, ubah, hapus, dan pilih mesin default.
- **Suara narasi:** suara default (Gemini atau ElevenLabs, disimpan sebagai rujukan suara di `tts.voice`; `--voice` di `openace tts` menimpanya), **Model TTS ElevenLabs** (`tts.model`, awal `eleven_multilingual_v2`), **Model TTS Gemini** (`tts.gemini.model`, awal `gemini-3.8-flash-tts`), dan model transkripsi (`stt.model`, awal `scribe_v2`).
- **Remotion:** versi Node, status (`Belum disiapkan`, `Sedang disiapkan…`, `Siap`, `Gagal`, `Perlu disiapkan ulang`), log setup, dan tombol **Siapkan Remotion** (lihat bagian Render).
- **Prasyarat unduh video:** status, versi, dan asal yt-dlp (terkelola OpenACE atau dari sistem) dengan tombol **Pasang yt-dlp** / **Perbarui yt-dlp**, serta asal ffmpeg (sistem atau bawaan Remotion). Lihat bagian Unduh video.
- **YouTube:** OAuth client milikmu dan tombol sambung ke kanal (lihat bagian Unggah ke YouTube).

## Alat untuk agent

### Unggah ke YouTube

Penyiapan sekali saja oleh pemilik:

1. Buat proyek di Google Cloud Console, lalu aktifkan YouTube Data API v3.
2. Atur OAuth consent screen dan tambahkan akunmu sebagai test user.
3. Buat OAuth client dengan tipe **Desktop app**.
4. Di halaman Agent, bagian YouTube, isi Client ID dan Client Secret lalu **Simpan**, kemudian klik **Sambungkan**. Halaman izin Google terbuka; redirect-nya ke loopback `http://127.0.0.1:<port>/api/youtube/callback`.

- Izin yang diminta harus mencakup unggah. Kalau izin itu tidak dicentang, halaman galat menampilkan: `Izin unggah YouTube tidak diberikan. Sambungkan ulang dan centang izin untuk mengelola video YouTube.`
- Client secret dan refresh token disegel seperti kunci layanan dan tidak pernah dikembalikan ke UI maupun agent.
- **Putuskan** mencabut token di Google (sebisanya) dan melupakannya di sini. **Hapus** membuang OAuth client.
- Consent screen dalam mode Testing membuat sambungan kedaluwarsa setelah 7 hari.

Mengunggah, dari panel Ekspor pada paket `youtube-shorts`:

- Pilih privasi **Private** atau **Unlisted**, centang "Konten untuk anak" dan "Berisi konten sintetis/AI yang realistis" bila perlu, lalu **Unggah ke YouTube**.
- Judul, deskripsi, dan tag dibaca dari `title.txt`, `description.txt`, dan `tags.txt` di paket, bukan dari `post.json`. Mengubah `post.json` butuh `export pack` ulang.
- Unggahan memakai resumable upload dengan progres, dan hanya satu unggahan aktif per produksi (yang kedua dijawab 409).
- Progres, galat, dan tautan unggahan terbaru tampil di bawah tombol **Unggah ke YouTube**; unggahan lama ada di "Unggahan sebelumnya" di bawah panel.
- Unggahan yang terputus karena server berhenti ditandai gagal (`server berhenti saat mengunggah`) saat server dinyalakan lagi.
- Video yang berubah selama unggahan terdeteksi dan unggahannya gagal.
- Proyek Google yang belum lolos audit hanya bisa mengunggah sebagai Private (catatan ini juga tampil di panel).

### Kunci layanan

- Kunci disimpan terenkripsi (AES-256-GCM) di database. Kunci enkripsinya ada di `<OPENACE_HOME>/secret.key`: 32 byte acak, mode 0600, dibuat saat pertama dipakai. File dengan izin lebih longgar ditolak. Siapa pun yang bisa membaca file itu beserta database bisa membuka kuncinya, jadi jaga `<OPENACE_HOME>`.
- **Agent tidak pernah melihat kunci.** Kunci tidak ada di variabel lingkungan, file produksi, prompt, log, respons API, maupun event. API hanya mengembalikan `{provider, set, updatedAt}`. Kunci dipakai server sendiri saat agent menjalankan `openace tts`, `openace image`, `openace fetch` (transkripsi), atau `openace transcribe`, dan hanya dikirim ke penyedianya lewat header permintaan.
- `openai` bisa disimpan, tetapi hanya dikirim ke `https://api.openai.com`. Mesin berprovider `openai` dengan `baseUrl` lain (mis. `gemini-bridge` lokal) tidak pernah menerima kunci itu.

### Izin alat per peran

Server menolak dengan 403 `peran ini tidak boleh memakai <alat>` kalau peran tugas tidak punya skill yang disyaratkan.

| Alat | Skill yang disyaratkan |
|---|---|
| `tts` | `narration-tts` |
| `image` | salah satu dari `character-sheet`, `visual-style`, `carousel-design`, `motion-animation` (Animator, opsional untuk gambar atau tekstur latar) |
| `asset save` | salah satu dari `character-sheet`, `visual-style` |
| `render video`, `render still` | `remotion-composition` (Animator punya skill ini bersama `motion-animation`; `motion-animation` saja tidak membuka `render`) |
| `render frames`, `render probe` | salah satu dari `remotion-composition`, `review-rubric` |
| `fetch`, `transcribe` | salah satu dari `content-blueprint`, `copywriting-format`, `visual-style-analysis` |
| `plan save` | `content-planning` |
| `frames`, `visual *` | `visual-style-analysis` |
| `copywriting *` | `copywriting-format` |

`asset list/search/show/use`, `tts voices`, dan `image engines` boleh dipakai semua peran. `skill show/path` boleh dipakai semua peran, tetapi hanya untuk skill milik peran itu sendiri (skill lain ditolak 403). Karena izin mengikuti skill, mencabut skill dari sebuah peran juga mencabut alatnya.

### Master Data dan Persona

- **Generate.** Di halaman Copywriting dan Visual, Generate memulai job analisis: paling banyak 10 video per job, dan Visual butuh minimal 2 video. Job analisis tidak muncul di daftar Produksi, Galeri, maupun badge Produksi.
- **Dedup.** Video yang sudah dianalisis, sedang dianalisis, atau dobel dalam satu permintaan dilewati. Format atau gaya yang cocok dengan entri yang sudah ada dilaporkan "sama dengan <nama>" dan tidak ditambahkan (copywriting: hook, urutan struktur, dan pola CTA sama; visual: keluarga dan gaya seni sama).
- **Persona.** Persona menyimpan identitas brand (warna `#RRGGBB`, font, logo PNG/JPEG/SVG/WebP sampai 5 MiB, dan **Suara**) dan bisa diisi dari template. Suara dipilih dari `GET /api/tts/voices`; pilihannya dua kelompok, Gemini (selalu tersedia) dan ElevenLabs. `(suara default)` berarti memakai suara default di halaman Agent. Di halaman Agent sendiri, pilihan pertamanya `(belum dipilih)` mengosongkan suara default. Tanpa kunci ElevenLabs, hanya kelompok ElevenLabs yang menampilkan `Isi kunci ElevenLabs di halaman Agent`; kelompok Gemini tetap bisa dipilih.

### Content Planner

Halaman **Content Planner** menampilkan kalender bulanan (Senin sampai Minggu) berisi ide konten per tanggal, per persona. Header punya navigasi bulan, `Hari ini`, filter persona, `Rencana` (daftar semua rencana) dan `Rencana baru`.

- **Rencana baru.** Pilih persona, copywriting, gaya visual, tanggal mulai, jumlah hari, jumlah konten per hari, kapan konten dibuat (saat itu juga, atau sekian hari sebelum tanggalnya), arahan opsional, dan profil agent. Agent Content Planner lalu menyusun judul dan tujuan untuk tiap tanggal. Selama menyusun, kalender menampilkan pita `Sedang disusun…`; kalau gagal, pita merah `Penyusunan gagal` dengan `Lihat job` dan `Hapus`. Job-nya tampil di strip Job Content Planner di atas kalender.
- **Yang dibaca job.** Folder `plan/` berisi `persona.md`, `copywriting.md`, `visual.md`, `slots.json` (jumlah konten per tanggal) dan `previous.md` (judul rencana lain untuk persona yang sama, supaya tidak berulang), dirangkum juga di `brief.md`.
- **Mengubah item.** Klik kartu di kalender untuk mengubah judul dan tujuan, mengganti copywriting atau gaya visual, atau menghapusnya. Semua itu hanya bisa selama item berstatus `direncanakan`; item `diproduksi` atau `selesai` terkunci, dan rencana yang punya item seperti itu tidak bisa dihapus (409). Rujukan yang sudah dihapus tampil sebagai `(dihapus)` dan kartunya diberi cincin merah. Lebih dari tiga kartu sehari dilipat jadi `+N lainnya`.
- **Buat video.** Tombol **Buat video** di item hanya aktif saat statusnya `direncanakan`. Dialog meminta konfirmasi profil agent per peran, lalu produksi team Judul ke Video dimulai dengan judul, tujuan, persona, copywriting, dan gaya visual item itu. Item menjadi `diproduksi` dan menampilkan **Lihat produksi**; saat produksinya selesai (`done`), item menjadi `selesai`. Menekan sekali lagi tidak bisa: tombolnya nonaktif kecuali item berstatus `direncanakan`. Permintaan yang diulang ke server (mis. dua kali kirim bersamaan) dijawab 409 `item ini sudah diproduksi`. Saat produksi dibuat, server memeriksa dulu kunci ElevenLabs (kosong: 400 `kunci ElevenLabs belum diisi; isi di halaman Agent`, juga untuk suara Gemini, karena Scribe memberi waktu kata), lalu suara persona atau, kalau kosong, suara default `tts.voice` (keduanya kosong: 400 `pilih suara untuk persona ini, atau suara default di halaman Agent`). Nama suara Gemini yang tidak dikenal dijawab 400 `suara Gemini tidak dikenal: <nama>`. Untuk suara Gemini, kunci Gemini juga diperiksa (kosong: 400 `kunci Gemini belum diisi; isi di halaman Agent`), supaya riset dan naskah tidak terbuang. Suara yang dipakai ditulis sebagai rujukan suara ke `brief/voice.txt` di produksi.
- **`plan save`.** Agent menyimpan hasilnya dengan `openace plan save --file plan/plan.json` (isi: `[{date, title, goal}]`, butuh skill `content-planning`). Server menolak dengan pesan galat kalau jumlah item per tanggal tidak sama dengan `slots.json`, ada tanggal di luar rentang, judul ganda, atau batas panjang dilanggar; agent memperbaiki file lalu memanggil ulang. Simpan ulang dari job yang sama mengganti semua item rencana itu.
- **Jadwal otomatis.** Server membuat produksi dari item `direncanakan` yang sudah waktunya. Waktunya: mode `saat itu juga` berarti begitu item ada; mode `X hari sebelum tanggalnya` berarti mulai tanggal item dikurangi X hari (tanggal yang sudah lewat langsung jatuh tempo). Jam yang dipakai jam lokal server. Berapa produksi boleh berjalan bersamaan diatur di sheet `Rencana` (`Produksi terjadwal bersamaan`, 1 sampai 5, awal 1); yang dihitung hanya produksi item yang tasknya `queued` atau `running`, jadi produksi yang menunggu persetujuanmu atau yang gagal tidak menahan antrean. Antrean berurutan menurut tanggal item, lalu waktu rencana dibuat, lalu urutan slot.
- **Saklar dan profil.** Tiap rencana punya saklar `Jadwal otomatis` di sheet `Rencana`. Rencana baru menyala dan memilih profil agent untuk tiap peran team Judul ke Video; rencana yang dibuat sebelum fitur ini mati dan tidak pernah jalan sendiri sampai kamu menyalakannya (dialog meminta profil per peran lebih dulu). Tombol **Buat video** memakai profil rencana itu sebagai pilihan awal.
- **Penghambat dan Coba lagi.** Kalau sesuatu menahan jadwal (mis. kunci ElevenLabs kosong, suara belum dipilih, profil terhapus), tidak ada item yang dicoret: banner `Jadwal otomatis tertahan: ...` muncul di atas kalender (untuk penghambat rencana, tampil di rencana dan pada tiap itemnya), dan jadwal lanjut sendiri begitu penyebabnya kamu perbaiki. Kegagalan yang tersimpan pada satu item ditampilkan di sheet item dengan tombol **Coba lagi**. Persetujuan akhir produksi tetap di tanganmu; jadwal hanya memulai produksinya.

### TTS (Gemini dan ElevenLabs)

`openace tts --in script/narasi.txt --out audio/narasi.mp3 --alignment audio/alignment.json` membaca teks dari `--in`, memanggil penyedia suara dengan kunci yang tersimpan, dan menulis audio (dan alignment kata kalau `--alignment` diisi). Suara diambil dari `--voice`, atau dari suara default `tts.voice` di halaman Agent; kalau keduanya kosong, perintah gagal dengan pesan yang menyuruh memilih suara.

**Rujukan suara.** `gemini:<Nama>` (mis. `gemini:Kore`; salah satu dari 30 suara Gemini, huruf besar-kecil bebas) memakai Gemini. Selain itu dianggap ID suara ElevenLabs; `elevenlabs:<id>` juga diterima. Nama Gemini yang tidak dikenal ditolak 400.

**ElevenLabs.** Teks dibaca dari `--in`, audionya MP3, dan alignment kata datang langsung dari ElevenLabs. Model dari `tts.model`. Batas waktu 120 detik (504 `alat kehabisan waktu`, berlaku juga untuk Gemini dan Scribe). `--in` bisa juga `narration.json`: baris-barisnya dibaca sebagai teks, tag ekspresi dibuang, gaya diabaikan, dan tag yang tidak dikenal ditolak 400. Teks `.txt` dibaca apa adanya, tanpa pemrosesan tag. `elevenlabs:` tanpa ID ditolak 400 `suara kosong; pilih suara di halaman Agent atau persona`.

**Gemini.** Audionya WAV (24 kHz, mono), model dari `tts.gemini.model` (awal `gemini-3.8-flash-tts`), memakai kunci `gemini`. Ekstensi `--out` menyesuaikan penyedia: `.mp3` jadi `.wav` untuk suara Gemini, dan `.wav` jadi `.mp3` untuk suara ElevenLabs; path sebenarnya ada di `out` pada respons alat. Gemini tidak memberi waktu kata, jadi dengan `--alignment` audionya ditranskrip oleh ElevenLabs Scribe (model `stt.model`, bahasa produksi) dan waktu itu dipasang pada kata naskah sendiri. Karena itu kunci ElevenLabs tetap wajib untuk suara Gemini. Gemini dan Scribe masing-masing mendapat batas 120 detik, jadi satu panggilan bisa sampai sekitar 4 menit. Naskah paling banyak 5.000 karakter yang diucapkan (tag tidak dihitung).

**`script/narration.json`.** Untuk suara Gemini (dan, tanpa gaya, untuk suara ElevenLabs), `--in` bisa berupa JSON: `{"style": "<gaya dasar>", "lines": [{"text": "...", "style": "<gaya baris, opsional>"}]}`. `style` wajib ada dan harus ada minimal satu baris berisi teks. Teks baris boleh berisi tag ekspresi: `<short pause>`, `<long pause>`, `<breath>`, `<laugh>`, `<chuckle>`, `<sigh>`, `<gasp>`; tag lain ditolak 400 (`tag tidak dikenal`). Kalau ada `narration.txt` di folder yang sama, katanya harus sama dengan `narration.json` (kalau tidak: `narration.json tidak sama dengan narration.txt (baris N)`). Teks biasa (`.txt`) juga bisa dipakai untuk suara Gemini, satu baris per baris, tanpa gaya.

Skill `narration-tts` memandu Narrator memilih perintahnya dari `brief/voice.txt`. Output Narrator sekarang `audio/alignment.json` (tanpa pola `audio/*.mp3`, supaya WAV juga lolos). Instruksi peran Narrator yang sudah kamu ubah sendiri tidak diperbarui otomatis ke versi ini, jadi ubah outputnya sendiri atau buat peran baru kalau perlu (instruksi peran bawaan yang belum kamu ubah tetap diperbarui otomatis).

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

**Komposisi.** `Motion` (team Judul ke Video) 1080×1920 dengan fps dari data (bilangan bulat 24 sampai 60), pindah adegan dengan potongan keras, subtitle per kata dari `audio/alignment.json`, dan kartu akhir **Sumber** selama 3,5 detik berisi paling banyak 5 sumber (`judul — situs`) beserta logo persona; tanpa sumber tidak ada kartu. Animator menulis `remotion/src/data/motion.json` dan komponen adegan di `remotion/src/scenes/`, didaftarkan di `src/scenes/index.ts`. Warna persona menggantikan palet gaya (`colors[0]` aksen, `colors[1]` latar kartu). Font persona dimuat langsung dari Google Fonts saat render; nama yang tidak dikenal atau gagal dimuat jatuh ke `sans-serif`. Tidak ada paket npm baru, jadi instalasi Remotion yang sudah ada tidak perlu **Siapkan Remotion** lagi. `Main` 1080×1920 @30fps dari `remotion/src/data/video.json` (adegan: gambar, durasi, gerak, teks layar; narasi dan subtitle per kata dari `alignment.json`). `Slide` 1080×1350 dan `SlideSquare` 1080×1080 dari `remotion/src/data/carousel.json`, satu slide per render (`--props '{"index":N}'`), dengan gambar sebagai latar penuh (`layout: background`, bawaan) atau kartu (`layout: card`). Teks dijaga di dalam safe zone: 250 px dari atas, 420 px dari bawah, 80 px kiri-kanan. Skill `remotion-composition` menjelaskan semuanya ke Composer.

**Aturan:**

- **Satu render sekaligus** di seluruh server; panggilan berikutnya menunggu giliran.
- **Batas waktu** (termasuk waktu antre): `render video` 900 detik, `render still` 120 detik, `render frames` 180 detik. Lewat batas → 504 `alat kehabisan waktu`.
- **Output:** `render video` hanya `.mp4` (default `renders/video.mp4`); `render still` dan `render frames` hanya `.png` (default lembar kontak `renders/contact.png`). Path harus di dalam produksi. Hasilnya didaftarkan otomatis sebagai artefak (origin `tool:render`).
- **Progres di kartu:** selama render, kartu dan panel tugas menampilkan tahap (`Menyiapkan` saat bundling, `Merender`, `Encode`) dan persennya. Progres tidak disimpan.
- **Hentikan atau Ulangi** di tengah render membatalkan render itu dalam sekitar satu detik (proses node, Chrome, dan anak-anaknya dimatikan) dan panggilannya dijawab 409.
- Remotion belum siap → 400 `Remotion belum disiapkan; tekan "Siapkan Remotion" di halaman Agent`. Render gagal → 502 dengan pesan galatnya.

### Unduh video (`openace fetch` dan `transcribe`)

**Risiko yang perlu kamu ketahui.** Mengunggah ulang naskah atau aset orang lain apa adanya bisa terkena klaim hak cipta (Content ID, takedown, strike) di platform tujuan. Mengunduh dari YouTube juga melanggar ketentuan layanan YouTube. Kamu yang memutuskan pemakaiannya; OpenACE mencatat asal tiap file dari luar.

**Prasyarat.**

- **yt-dlp:** dipakai `openace fetch`. OpenACE memakai `<OPENACE_HOME>/bin/yt-dlp` (terkelola; di Windows `yt-dlp.exe`) kalau ada, selain itu `yt-dlp` di PATH. Tombol **Pasang yt-dlp** di halaman Agent (setelah dialog konfirmasi) mengunduh binary rilis resmi terbaru dari GitHub (`yt-dlp_macos`, `yt-dlp_linux`, `yt-dlp_linux_aarch64`, atau `yt-dlp.exe` untuk Windows, sekitar 35 MB; Windows arm64 memakai `yt-dlp.exe` x64 itu lewat emulasi) beserta `SHA2-256SUMS`, mencocokkan SHA-256, menjalankan `--version`, baru menggantikan binary lama. Unduhan paling besar 100 MiB dan paling lama 10 menit; kalau gagal, binary lama tetap dipakai. Tombol yang sama memperbarui ke rilis terbaru. OS lain: pasang sendiri.
- **ffmpeg:** dari PATH (`ffmpeg` dan `ffprobe`), atau bawaan Remotion kalau Remotion sudah disiapkan (di Windows `ffmpeg.exe` dan `ffprobe.exe`). Tanpa ffmpeg, fetch tetap bisa mengambil meta dan subtitle, tetapi video terbaik (gabungan stream) dan transkripsi audio butuh ffmpeg (mis. `brew install ffmpeg`).
- **Kunci `elevenlabs`:** untuk transkripsi audio (ElevenLabs Scribe, model `stt.model`, awal `scribe_v2`), dipakai kalau video tidak punya subtitle dan untuk `openace transcribe`.

**`openace fetch <url>`** (hanya peran ber-skill `content-blueprint`, `copywriting-format`, atau `visual-style-analysis`):

- **Link** harus `http(s)` dengan host persis `youtube.com`, `www.youtube.com`, `m.youtube.com`, `youtu.be`, `tiktok.com`, `www.tiktok.com`, `m.tiktok.com`, `vm.tiktok.com`, `vt.tiktok.com`, `instagram.com`, atau `www.instagram.com`. Port, user info, playlist, kanal, dan siaran langsung ditolak.
- **Hasil** di `source/<platform>-<id>/`: `meta.json` (judul, deskripsi, kreator, tanggal unggah, durasi, statistik, tag, hashtag, waktu ambil), `transcript.json` dan `transcript.txt` (`[m:ss] teks` per segmen), `video.mp4`, dan `audio.mp3` kalau transkripsi audio dipakai. Mengambil ulang menimpa file dan menaikkan versi artefaknya.
- **Transkrip:** subtitle platform lebih dulu. Tanpa `--lang`, bahasa asli video yang diutamakan (subtitle manual berbahasa video, lalu auto-caption `*-orig`, lalu bahasa produksi, lalu `en`); dengan `--lang`, bahasa itu dulu lalu `en`. Kalau tidak ada subtitle (atau unduhannya gagal), audio ditranskrip lewat ElevenLabs Scribe; tanpa `--lang`, Scribe mendeteksi bahasanya sendiri.
- **Batas:** video lebih dari 20 menit hanya boleh `--meta --transcript` (tanpa video dan tanpa transkripsi audio). Waktu per langkah: meta 60 detik, subtitle 120 detik, audio dan transkripsi 420 detik, video 600 detik; seluruh panggilan paling lama 900 detik termasuk antre (504). Video paling besar 500 MB. Paling banyak 2 fetch atau transcribe berjalan bersamaan.
- **Keamanan:** yt-dlp dijalankan dengan `--ignore-config --no-playlist --no-cookies-from-browser`, tanpa cookie browser, dan URL selalu sesudah `--`. Semua unduhan masuk folder sementara `source/.fetch-<acak>/` dulu, lalu dipindah; folder sementara dihapus di semua jalur. Hentikan atau Ulangi mematikan yt-dlp beserta anak-anaknya.
- **Progres** tampil di kartu: Metadata, Subtitle, Transkrip, Unduh (dengan persen).

**`openace transcribe <file>`** mentranskrip file `mp4`, `mov`, `webm`, `mp3`, `wav`, atau `m4a` di dalam folder produksi: ffmpeg mengambil audionya ke folder sementara, ElevenLabs Scribe mentranskrip, lalu `transcript.json` dan `transcript.txt` ditulis di samping file itu. Batas 20 menit dan 420 detik. Kalau file itu hasil fetch, transkripnya ikut tercatat dari luar.

**Asal file.** File hasil fetch didaftarkan dengan origin `fetch:<platform>` dan sumber (URL, kreator, waktu ambil); panel tugas memberi tanda **dari luar** yang menaut ke URL-nya. Versi baru yang didaftarkan ulang agent tetap membawa sumber itu. Video unggahanmu bertanda **unggahan**.

## Prasyarat

- Go 1.27
- Node 22 atau lebih baru
- CLI agent yang mau dipakai, dipasang dan sudah login sendiri oleh pengguna. OpenACE tidak memasang atau me-login-kan agent.
- Untuk `openace fetch`: yt-dlp (bisa dipasang dari halaman Agent) dan ffmpeg (atau Remotion yang sudah disiapkan).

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

## Aplikasi desktop

OpenACE juga tersedia sebagai aplikasi macOS (`OpenACE.app`) yang membungkus server dan UI yang sama dalam satu jendela.

**Membuat paket.** `make app` membangun UI, lalu `OpenACE.app` dan berkas `OpenACE 0.1.0.dmg` di `build/darwin-universal/`. `make app-dev` menjalankan aplikasi dari sumber untuk pengembangan.

**Memasang.** Buka `.dmg`, lalu seret `OpenACE` ke folder Applications.

**Membuka aplikasi yang belum dinotarisasi.** Build ini belum dinotarisasi Apple, jadi macOS menolak membukanya dengan klik ganda. Klik kanan `OpenACE` lalu pilih **Buka**, atau buka Pengaturan Sistem → Privasi & Keamanan lalu klik **Buka Saja** pada OpenACE. Cukup sekali.

**Tray dan keluar.** Menutup jendela tidak mematikan OpenACE: aplikasi tetap berjalan di bilah menu supaya produksi terus jalan. Untuk keluar, pilih **Keluar** di menu tray. Selama masih ada tugas yang berjalan, Keluar meminta konfirmasi. Saat macOS logout, restart, atau shutdown, aplikasi tidak bertanya apa pun dan tidak menghalangi prosesnya.

**Konfigurasi aplikasi.** Pengaturan aplikasi disimpan di `app.json` di `~/Library/Application Support/OpenACE/`. Lokasinya bisa diganti dengan variabel lingkungan `OPENACE_APP_CONFIG`. Folder data produksi tetap `OPENACE_HOME` atau `~/.openace`. Kalau `app.json` rusak, berkas itu disimpan sebagai `app.json.bad` dan aplikasi dibuka dengan pengaturan bawaan.

**Hubungan dengan `openace serve`.** Satu folder data hanya dilayani satu server pada satu waktu, baik aplikasi maupun `openace serve`. Kalau folder itu sedang dipakai, aplikasi menampilkan dialog "sudah berjalan" dan tidak memulai server kedua. Tutup yang satu sebelum menjalankan yang lain, atau pakai `OPENACE_HOME` yang berbeda.

**Onboarding.** Saat pertama dibuka, aplikasi memandu enam langkah: folder data, deteksi agent (lewat PATH login shell, jadi agent yang terpasang di shell-mu ikut terdeteksi walau aplikasi dibuka dari Finder), profil, kunci Gemini, pasang Node, dan siapkan Remotion. Onboarding tidak muncul lagi setelah selesai.

**Node terkelola.** Tombol Pasang Node memasang Node ke `<folder data>/bin/node`. Node ini dipakai hanya untuk render Remotion dan tidak ditambahkan ke PATH sesi agent.

**Prompt memanggil `openace ...`.** Folder `<folder data>/run/bin` ditaruh di PATH sesi agent dan berisi perintah `openace`, jadi prompt sekarang cukup memanggil `openace task show`, `openace report`, dan seterusnya tanpa `$OPENACE_BIN`. `OPENACE_BIN` tetap diisi di setiap sesi.

**Izin privasi macOS.** Sesi agent sekarang berjalan sebagai proses anak `OpenACE.app`, jadi permintaan izin macOS untuk folder seperti Downloads, Desktop, atau Documents menyebut OpenACE, bukan Terminal.

## Aplikasi desktop di Windows

OpenACE juga tersedia sebagai aplikasi Windows (amd64 dan arm64) yang membungkus server dan UI yang sama dalam satu jendela.

**Membuat paket.** `make app-windows` membangun UI, `openace.exe` untuk kedua arsitektur, lalu dua installer NSIS di `build/`: `OpenACE Setup <versi> amd64.exe` dan `OpenACE Setup <versi> arm64.exe`. Pembuatan installer butuh `makensis` (NSIS) terpasang.

**Memasang.** Jalankan `OpenACE Setup <versi> <arch>.exe` yang sesuai dengan komputermu. Installer memasang OpenACE untuk pengguna yang sedang masuk, tanpa hak administrator, ke `%LOCALAPPDATA%\Programs\OpenACE`.

**Render di Windows arm64.** Tombol Pasang Node memasang Node x64, yang jalan lewat emulasi x64 Windows 11, karena Remotion hanya punya compositor x64 untuk Windows. Node arm64 di PATH tidak bisa merender, jadi pakai Node dari tombol itu.

**SmartScreen.** Build ini belum ditandatangani, jadi Windows SmartScreen menampilkan "Windows protected your PC". Klik **More info** lalu **Run anyway**. Cukup sekali.

**Git for Windows untuk Claude Code.** Claude Code di Windows butuh Git for Windows. Kalau Claude Code terpasang tetapi `git` tidak ditemukan di PATH dan `CLAUDE_CODE_GIT_BASH_PATH` tidak menunjuk ke file yang ada, halaman Setup menampilkan peringatan. `bash` saja tidak cukup, karena bisa jadi peluncur WSL.

**Perintah `openace` untuk agent.** Perintah `openace` yang dipanggil agent adalah `bin\openace.exe` di folder pemasangan, di samping `OpenACE.exe`. Folder `bin` itu ditaruh paling depan di PATH sesi agent, jadi prompt cukup memanggil `openace ...`. Di Windows tidak ada tautan di `<folder data>\run\bin`.

**Hook agent.** Di Windows hook hanya dipasang untuk Claude Code (lewat Git Bash). Agent lain berjalan tanpa hook.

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

## Hasil verifikasi E2E Plan 5

Diuji langsung di browser (macOS, yt-dlp 2026.10.26 terkelola, ffmpeg sistem dari Homebrew) dengan Claude Code (model Claude Haiku) untuk semua peran dan mesin gambar `codex-cli`, memakai team Clone & Reproduce:

- **Pasang yt-dlp dari UI:** bagian "Prasyarat Cloner" di halaman Agent memasang yt-dlp 2026.10.26 ke `~/.openace/bin/yt-dlp` (37 MB, SHA-256 cocok dengan rilis resmi), lalu status berubah jadi Siap. ffmpeg terdeteksi dari sistem.
- **Clone dari link** ("Clone: Shorts referensi", satu link YouTube Shorts): teks risiko muncul di form begitu link diisi. Cloner menjalankan `openace fetch` dan menulis `source/youtube-<id>/`, berisi:
  - `meta.json`: judul, kreator, durasi 66 detik, dan 10 hashtag;
  - transkrip dari subtitle otomatis bahasa Indonesia (28 segmen);
  - `video.mp4`: AV1 + AAC, 1080×1920, 5 MB.

  Blueprint selesai dalam 30 detik. Scriptwriter, Designer (14 gambar adegan dan satu karakter), Narrator, lalu Composer menghasilkan `renders/video.mp4` (H.264 + AAC, 1080×1920, 57,5 detik), sekitar 8 menit dari awal. Artefak hasil fetch tercatat sebagai `fetch:youtube` dengan URL sumbernya, dan panel tugas menampilkan lencana "dari luar".
- **Clone dari video lokal** ("Clone: video Borobudur (lokal)", WebM VP9/Opus 70 detik, 46 MB):
  - Unggahan lewat `POST /api/uploads/source-video` (endpoint yang sama dengan form) mengembalikan token. File palsu berekstensi `.mp4` ditolak dengan `file harus video MP4, MOV, atau WebM`.
  - Saat produksi dibuat, file dipindah ke `source/lokal-borobudur/video.webm` dengan `meta.json` (asal `upload`, durasi 70,1 detik), dan folder unggahan dikosongkan. Memakai token yang sama lagi ditolak (`video unggahan tidak ditemukan; unggah ulang`).
  - Cloner menjalankan `openace transcribe`: Scribe mendeteksi bahasa `ind`, 14 segmen, dengan artefak `tool:transcribe` dan video berlencana "unggahan".
  - `blueprint.md` lengkap: asal, maksud, hook, struktur, tempo (potongan adegan terdeteksi), gaya visual, nada, serta bagian yang dipakai ulang dan yang dibuat baru.
  - Narrator melapor `partly` karena audionya 12% lebih panjang dari storyboard (sama seperti di Plan 3), jadi kartunya masuk Butuh kamu sampai diulang. Setelah diulang, Narrator selesai (62,7 detik, 128 kata) dan Composer merender `renders/video.mp4` (H.264 + AAC, 1080×1920 @30fps, 63,2 detik, 12 adegan dengan teks layar dan subtitle per kata, durasi adegan dari `alignment.json`).
- **Bug yang ditemukan saat E2E dan sudah diperbaiki:**
  - Instalasi yang sudah ada masih memakai salinan lama skill `content-blueprint`, karena seed versi itu belum ada di daftar versi bawaan lama. Daftar itu sekarang memuat semua versi bawaan sebelumnya, dan setelah server dinyalakan ulang skillnya diperbarui.
  - Board menggambar kolom kosong berjudul "Produksi" selagi data dimuat, sehingga produksi terlihat kosong. Sekarang tertulis "Memuat..." dulu.

Belum dicoba langsung, hanya dicakup tes otomatis:
- transkrip lewat STT untuk link yang tidak punya subtitle;
- "Simpan ke aset" dari file hasil fetch (asal `external`);
- memilih file di form (diuji dengan vitest);
- WebM yang durasinya tidak tertulis di header;
- Hentikan atau batas waktu di tengah fetch.

## Hasil verifikasi E2E Plan 6

Diuji di Mac dengan server asli dan Claude Code (Haiku) untuk semua peran, mesin gambar `codex-cli`, dan ElevenLabs:

- **Upgrade team bawaan:** di database lama (user_version 7), start pertama menaikkan skema ke 8 dan menambah tahap `review` ke Explainer Pendek, Cerita Pendek, Carousel, dan Clone & Reproduce. Team Riset & Naskah dan Riset, Naskah, Visual & Narasi tidak berubah.
- **Setujui pada kartu `partly`:** kartu Narrator lama ("Kenapa kucing suka kotak", audio 32,6 detik vs storyboard 29 detik) disetujui dari panel. Kartunya pindah ke Selesai dengan catatan `disetujui pemilik`, dan produksinya selesai.
- **Explainer Pendek "Kenapa langit berwarna biru"** (brief 20 detik, 4 adegan), dibuat lewat API dengan `directorProfileId`:
  - Director menyapa lewat `say`, lalu membalas tiap pemberitahuan (laporan pekerja, review, `Produksi selesai`). Ia juga bertindak sendiri: setelah Narrator melapor `partly` (26,4 detik), ia menjalankan `director retry script` dengan catatan untuk memangkas naskah. Scriptwriter memangkas ke 44 kata, dan narasi berikutnya 21,1 detik.
  - **Ulangi dengan catatan** dari panel Narrator: catatan tersimpan sebagai `Catatan dari pemilik:` dan tampil di prompt percobaan berikutnya.
  - **Reviewer ronde 1:** `revisi` (isi 3, visual 2, teknis 5) dengan 6 issue untuk Composer (kontras subtitle, figur adegan 3 terpotong, crossfade yang menumpuk teks, ikon di luar area aman) dan Scriptwriter (hook yang menyesatkan, deskripsi visual s2). Scriptwriter masuk Antre, tahap hilir masuk Backlog dengan catatannya, dan review disalin ke `reviews/round-1.json`.
  - **Reviewer ronde 2:** `lolos` (isi 4, visual 4, teknis 5), dengan catatan bahwa masalah ronde 1 sudah diperbaiki. Kartu Reviewer menunggu persetujuan akhir, dan panel Review menampilkan keputusan, skor, dan issue per peran.
  - **Persetujuan akhir** dari UI: produksi selesai. Video akhir: 22,0 detik, H.264 + AAC, 1080x1920 @30fps. Produksi ini tidak menyimpan aset draf; aset draf produksi lain tetap draf (aktivasi draf diuji di tes otomatis).
  - Dua pesan pemilik yang dikirim berurutan dijawab Director dalam satu balasan.
- **Ditemukan dan diperbaiki saat E2E:**
  - Kiriman ke Director yang panjang tertahan di kotak input Claude Code karena dianggap tempelan. Sekarang Enter dikirim terpisah setelah teks (berlaku juga untuk jawaban pemilik ke pekerja).
  - Restart server yang cepat membuat proses lama menghapus socket milik server baru, sehingga agent tidak bisa menghubungi server (`server OpenACE tidak terjangkau`). Sekarang server hanya menghapus socket miliknya sendiri. Ini diuji lagi dengan restart cepat: socket tetap ada.

## Hasil verifikasi E2E Plan 7

Diuji di Mac dengan server asli dan Claude Code (Haiku) untuk semua peran, mesin gambar `codex-cli`, dan ElevenLabs:

- **Upgrade:** di database lama (user_version 8), start pertama menaikkan skema ke 9. Keempat team bawaan mendapat tahap `publish` dan peran Publisher di-upgrade. `GET /api/youtube` menjawab `clientSet` false.
- **Explainer Pendek "Kenapa kucing suka kotak"**, keempat platform:
  - Review ronde 1 `revisi`, ronde 2 `lolos` (isi 4, visual 3, teknis 5).
  - Setelah persetujuan akhir, tahap publish mulai sendiri dan selesai dalam sekitar 46 detik. Note Publisher: `paket: youtube-shorts, instagram, facebook, tiktok`. Empat paket jadi tanpa peringatan.
- **Zip:** tiap zip sekitar 9,7 MB, `application/zip`.
  - `youtube-shorts`: `description.txt`, `files.json`, `post.json`, `subtitles.srt`, `tags.txt`, `title.txt`, `video.mp4`.
  - `instagram`, `facebook`, `tiktok`: `caption.txt`, `files.json`, `post.json`, `video.mp4`.
  - Video H.264 + AAC, 1080x1920 @30fps, 19,97 detik. `subtitles.srt` sah (cue pertama 00:00:00,000 → 00:00:01,335), tag dipisah koma, caption berhashtag.
- **UI:**
  - Kartu Galeri menampilkan video dan 4 tautan zip.
  - Panel Ekspor menampilkan file, "Dipaketkan 22/11/2026 05.06", judul, Privasi Private/Unlisted, kotak konten AI tercentang, dan tombol unggah nonaktif dengan "Sambungkan YouTube di halaman Agent".
- **Unggah langsung ke YouTube:** pemilik memasang OAuth client Desktop app miliknya sendiri dan menyambungkan kanalnya dari halaman Agent. Dari panel Ekspor, paket `youtube-shorts` diunggah sebagai Private (konten AI dicentang).
  - Unggahan selesai dalam sekitar 5 detik (9.711.122 byte), dengan status `done` dan video ID dari YouTube. Status unggahan terbaru (progres, galat, atau `Selesai · Private` dengan tautan youtu.be) tampil tepat di bawah tombol unggah. Unggahan yang lebih lama ada di "Unggahan sebelumnya".
  - Halaman videonya di YouTube menampilkan "Private video".
  - Lanjut setelah terputus, revoke, dan izin yang kurang hanya diuji otomatis terhadap Google palsu.
- **Review akhir:** satu gelombang perbaikan:
  - nama file aman di zip dan daftar paket;
  - metadata unggahan dibaca dari file paket;
  - pemeriksaan izin (scope);
  - popup sambung;
  - label "Belum dipaketkan";
  - video yang berubah saat unggah terdeteksi;
  - glob slide aman untuk nama folder yang berisi karakter glob.

## Perhatian: kepercayaan hook Codex

Codex hanya menjalankan hook yang sudah dipercaya. Supaya hook OpenACE jalan, **sebelum memulai sesi Codex, OpenACE menulis entri `trusted_hash` untuk perintah hook miliknya sendiri ke `$CODEX_HOME/config.toml` kalau `CODEX_HOME` diisi, selain itu ke `~/.codex/config.toml`.** Ini mengubah file konfigurasi Codex milikmu. Entri hanya mencakup perintah hook OpenACE, tetapi periksa file itu kalau ingin tahu persisnya.

## Spike Remotion

Folder [`spikes/remotion`](spikes/remotion) membuktikan bahwa Remotion 4.x bisa merender MP4 1080x1920 tanpa ffmpeg sistem (Remotion membawa ffmpeg sendiri) dan mengunduh Chrome Headless Shell otomatis saat render pertama (sekitar 140 MB). Hasil dan kendalanya ada di [`spikes/remotion/FINDINGS.md`](spikes/remotion/FINDINGS.md). Spike ini bukan bagian dari binary `openace`.

**Lisensi Remotion:** gratis untuk individu dan perusahaan sampai 3 karyawan. Perusahaan yang lebih besar perlu lisensi perusahaan. Baca syarat lengkapnya di <https://www.remotion.dev/license>.

## Sisa pekerjaan

- Preset OpenCode ada, tetapi tidak dipakai dan tidak diuji.
- Linux belum diuji untuk Remotion (unduhan Chrome Headless Shell, dependensi sistem, binary compositor).
- Unggah Instagram, Facebook, dan TikTok manual (hanya zip).
- Kesegaran paket: paket bisa basi kalau video berubah setelah dipaketkan. Panel hanya menampilkan waktu paket dibuat.
- Hasil suntingan tangan pada `title.txt` dikirim apa adanya.
- Belum ada penjadwalan atau waktu tayang.
- Reviewer tidak menonton video langsung; ia menilai dari `render probe`, lembar kontak `render frames`, dan file teks. Agent yang tidak bisa melihat gambar hanya bisa menilai visual dari teks.
- Director tidak bisa memulai atau membatalkan produksi, mengubah team, atau mengerjakan file produksi. Ia baru menerima pesan di akhir gilirannya, jadi balasannya bisa tertunda selama ia bekerja. Giliran Director yang sangat singkat bisa membuat kiriman berikutnya menunggu batas 10 detik.
- Director cenderung membalas setiap pemberitahuan dengan `say`, jadi chat bisa ramai. Pemberitahuan beruntun yang datang saat Director sedang diam masih memakan dua giliran: yang pertama dikirim sendiri, sisanya digabung di giliran berikutnya.
- `tts` tidak punya opsi tempo. Panjang narasi bebas: Narrator tidak melapor `partly` karena durasi, dan video mengikuti audionya. Naskah yang terlalu panjang bisa dipangkas lewat Ulangi dengan catatan.
- Memulai Director dari form produksi baru belum ada di UI (hanya lewat API `directorProfileId`, atau tombol Director di papan).
- Unduh video: konten yang butuh login (Instagram sering menolak tanpa login) belum bisa diambil, karena yt-dlp sengaja tidak diberi cookie browser. Memotong klip dari video sumber ke komposisi Remotion belum ada (video sumber tetap ada di `source/` untuk kode React). Whisper lokal belum didukung.
- Video hasil fetch memakai codec yang dipilih YouTube (sering AV1). Chrome dan Remotion bisa memutarnya, tetapi QuickTime di Mac lama mungkin tidak.
- Mengambil ulang link yang sama bisa meninggalkan file lama yang tidak dipakai lagi (mis. `video.webm` di samping `video.mp4` baru, atau `audio.mp3` saat transkrip kini dari subtitle).
- Video yang durasinya tidak diketahui (0 di metadata) tidak terkena batas 20 menit saat fetch; ukuran video tetap dibatasi 500 MB.
- Bahasa transkrip dicatat berbeda menurut sumbernya: kode subtitle yt-dlp (mis. `id`, `en`) atau kode tiga huruf dari Scribe (mis. `ind`).
- Aset `external` hanya mencatat kreator dan waktu ambil di versi pertamanya; versi berikutnya tetap `external` dengan URL sumbernya.
- "Simpan ke aset" hanya menerima gambar dan audio, jadi video hasil fetch atau unggahan tidak bisa disimpan ke perpustakaan aset.
- Output wajib per tahap belum bisa diatur dari halaman Team. Team bawaan yang tahapnya sudah kamu ubah tidak mendapat tahap review otomatis; tambahkan sendiri lewat editor team.
- Kalau node mati sendiri (bukan karena dibatalkan), Chrome milik Remotion bisa tertinggal. Pembatalan, batas waktu, Hentikan, Ulangi, dan server mati sudah mematikannya.
- Batas waktu Bash yang lebih panjang hanya diatur untuk Claude Code. Codex dan Antigravity bisa memotong `openace render` yang lama lalu mengulanginya; server tetap menyelesaikan render pertama.
- Durasi adegan dihitung dari jumlah kata narasi per adegan, jadi bisa sedikit bergeser kalau Narrator mengeja angka (mis. "18" jadi "delapan belas").
- Musik latar dan efek suara belum ada di data komposisi (bisa lewat kode React).
- Peran, team, atau skill bawaan yang kamu hapus akan muncul lagi setelah server dinyalakan ulang (seed hanya menambah yang belum ada; editanmu tidak ditimpa).
- API OpenAI asli hanya menerima ukuran gambar tetap, sedangkan `--size` bebas (mis. `1080x1920`); mesin `openai` dengan `api.openai.com` bisa menolak ukuran yang tidak didukung. Mesin lokal seperti `gemini-bridge` tidak terpengaruh.
- Pengatur waktu "giliran selesai tanpa laporan" ditahan selama panggilan alat berjalan, tetapi alat yang diam di luar `openace` (mis. perintah shell yang lama tanpa output) masih bisa membuat kartu masuk Butuh kamu. Kartu tetap di sana, dan kalau agent lalu melapor, laporan itu tetap menyelesaikan kartunya.
- Tidak ada retry otomatis (kecuali yang dilakukan Director sendiri) dan batas paralel (3) belum bisa diubah dari UI.
- Mesin gambar per peran di team dibaca langsung saat `openace image` dipanggil, tidak disalin ke produksi. Mengubah team mengubah mesin untuk produksi yang sedang berjalan juga (kecuali produksi itu memilih mesinnya sendiri).
- "Simpan ke aset" menyimpan file yang ada di disk saat itu, bukan versi artefak tertentu.
- Belum ada tombol di UI untuk menghapus sekaligus aset draf sebuah produksi (API-nya sudah ada).
- Kunci `openai` hanya dikirim ke `api.openai.com`; mesin OpenAI-compatible lain yang butuh kunci belum didukung.

## Atribusi

Preset agent, definisi hook, dan pembacaan PATH login shell diadaptasi dari enowX (lisensi MIT). Teks lisensinya ada di [`third_party/enowx/LICENSE`](third_party/enowx/LICENSE).
