# OpenACE: alur "Judul ke Video"

Status: disetujui pemilik 2026-11-24.

Ini bagian **B** dari tiga pekerjaan Content Planner (A: kalender, sudah selesai; C: generate otomatis terjadwal).

## Maksud

Satu judul dengan goal-nya (dari item kalender, atau diisi manual) dijadikan video 9:16 lengkap, tanpa pemilik harus
mengatur tahap demi tahap. Urutan kerjanya ditentukan pemilik:

1. narasi dibuat sesuai judul dan goal, dari bahan yang dicari agent;
2. suara dibuat dari narasi;
3. timestamp tiap kata dipetakan dari suara itu;
4. storyboard disusun dari timestamp;
5. visual dieksekusi dari storyboard dengan gaya Visual yang ditetapkan.

Di akhir video tampil daftar sumber, paling banyak 5. Kalau sumbernya lebih dari 5, tidak semuanya ditampilkan.

Kenapa urutan ini: di alur lama storyboard dibuat dulu, baru suara, sehingga durasi sering meleset (uji E2E Plan 6:
narasi 32% lebih panjang dari storyboard, adegan harus dipotong ulang). Dengan suara lebih dulu, potongan adegan
mengikuti suara yang sudah jadi.

Pemilik menyatakan ini alur video yang benar. Team video lama dihapus supaya tidak membingungkan.

## Keputusan pemilik

- **Visual: animasi kode untuk semua gaya** (bukan gambar diam). Tiap adegan adalah animasi yang ditulis agent dan
  dirender lewat Remotion, mengikuti panduan gaya Visual item.
- **Suara: ElevenLabs dulu.** Provider lain (API Gemini/OpenAI, atau lewat agent) menyusul sebagai pekerjaan terpisah.
- **Warna dan font persona ikut mewarnai seluruh animasi.** Gaya Visual menentukan teknik, gerak, tempo, dan fps;
  persona menentukan warna dan font.
- **Team video lama dihapus:** Riset & Naskah (`riset-naskah`), Riset, Naskah, Visual & Narasi (`riset-visual-narasi`),
  Explainer Pendek (`explainer-pendek`), Cerita Pendek (`cerita-pendek`), dan **Clone & Reproduce** (`clone-reproduce`).
  Generate Master Data Visual dan Copywriting tidak memakai Clone & Reproduce (punya team Analisis sendiri), jadi tidak
  terpengaruh.
- **Carousel (`carousel`) dipertahankan** apa adanya, beserta peran Designer, Composer, dan Scriptwriter yang dipakainya.
- Pendekatan: **team bawaan baru**, bukan mengubah team lama dan bukan satu agent untuk semua langkah.

## Tujuan

- Team bawaan baru **Judul ke Video** (`judul-ke-video`) dengan tahap:
  `research` → `narration-script` → `voice` → `storyboard` → `animate` → `review` → `publish`.
- Tombol **Buat video** di panel item kalender menjadikan item itu produksi dengan team ini.
- Form **Produksi baru** memakai alur yang sama saat team ini dipilih: judul, goal, persona, copywriting, gaya Visual.
- Video akhir: animasi per adegan, suara narasi, subtitle per kata, lalu kartu sumber (≤ 5) dengan logo persona.
- Team lama hilang dari daftar dan tidak muncul lagi saat OpenACE dijalankan ulang. Produksi lama tetap bisa dibuka.

## Bukan tujuan

- Provider TTS selain ElevenLabs, dan transkripsi lewat Scribe untuk alur ini (lihat "Suara dan timestamp").
- Generate otomatis terjadwal (bagian C).
- Mengubah Carousel ke alur baru.
- Membuat ulang video dari link referensi (fitur Clone & Reproduce yang dihapus).
- Membuat ulang video lama dengan alur baru.

## Anti-tujuan

- Video yang durasinya tidak cocok dengan suara, atau subtitle yang tidak sinkron.
- Animasi yang tidak bisa dikenali sebagai gaya yang dipilih (misalnya gaya "Cyberpunk HUD" tapi hasilnya slide teks
  biasa), atau yang mengabaikan warna dan font persona.
- Alur yang berhenti di tengah meminta persetujuan pemilik padahal tidak ada masalah. Bagian C akan menjalankan alur ini
  tanpa pemilik.
- Team buatan pemilik ikut terhapus.

## Cara kerja

### Peran

| Tahap | Peran | Kerja | Output wajib |
|---|---|---|---|
| `research` | Researcher (sudah ada, tidak diubah) | Cari bahan sesuai judul, goal, dan arahan; catat sumber. | `research/research.md` (seperti sekarang) |
| `narration-script` | **Penulis Narasi** (`narration-writer`, baru) | Tulis narasi saja, dengan format copywriting dan nada serta bahasa persona. Pilih ≤ 5 sumber yang paling banyak dipakai. | `script/narration.txt`, `script/sources.json` |
| `voice` | Narrator (sudah ada) | Buat suara dan timestamp dari `script/narration.txt` lewat `openace tts`. | `audio/narration.mp3`, `audio/alignment.json` |
| `storyboard` | **Storyboarder** (`storyboarder`, baru) | Potong narasi jadi adegan berdasarkan timestamp; tulis teks layar dan arahan visual tiap adegan sesuai gaya. | `script/storyboard.json` |
| `animate` | **Animator** (`animator`, baru) | Tulis animasi Remotion per adegan, rangkai dengan suara, subtitle, dan kartu sumber, lalu render. | `renders/video.mp4` |
| `review` | Reviewer (sudah ada) | Periksa video. | seperti sekarang |
| `publish` | Publisher (sudah ada) | Paket ekspor. | seperti sekarang |

Nama tampilan peran baru: "Penulis Narasi", "Storyboarder", "Animator". Ketiganya bawaan, dengan skill bawaan baru
(bahasa Indonesia) yang memuat langkah kerjanya. Profil tiap peran bisa diatur seperti peran lain; Animator paling
diuntungkan oleh model kuat.

**Narrator** bisa juga dipakai team buatan pemilik. Skill `narration-tts` diubah supaya mengambil narasi dari
`script/narration.txt` kalau ada, dan kalau tidak ada tetap dari `script/storyboard.json` seperti sekarang. Pemeriksaan
durasi terhadap storyboard hanya berlaku kalau storyboard sudah ada sebelum suara; di alur baru durasi dicek terhadap
target panjang (di bawah).

### Bahan yang disiapkan untuk agent

Saat produksi team ini disiapkan, OpenACE menulis folder `brief/` di produksi, dengan isi yang sama seperti berkas
Content Planner (fungsi `personaMD`, `copywritingMD`, `visualMD` dipakai ulang):

- `brief/item.md`: judul, goal, tanggal tayang (kalau dari kalender), arahan rencana (kalau ada).
- `brief/persona.md`: identitas persona, termasuk warna (`colors`) dan font (`fonts`). Logo disalin ke
  `brief/logo.<ext>` kalau ada.
- `brief/copywriting.md`: format copywriting dan signature-nya, termasuk `length`.
- `brief/visual.md`: teks `style` gaya Visual (panduan, termasuk fps), signature, dan sumbernya. Frame contoh gaya
  (atau poster untuk gaya bawaan) disalin ke `brief/visual/` sebagai rujukan lihat.

Isi folder ini adalah salinan saat produksi dibuat. Mengubah persona, copywriting, atau gaya sesudahnya tidak mengubah
produksi yang sedang jalan.

### Target panjang

Dari `length` signature copywriting: `short` 15–30 detik, `medium` 30–60 detik, `long` 60–90 detik. Kalau kosong atau
tidak dikenal, 30–60 detik. Penulis Narasi menulis untuk rentang ini (perkiraan sekitar 2,3 kata per detik untuk bahasa
Indonesia, nilai pastinya diserahkan ke builder) dan menghitung kata sendiri sebelum selesai. Narrator melapor
`partly` kalau durasi suara keluar dari rentang lebih dari 10%, seperti aturan durasi sekarang. `partly` berlaku seperti
sekarang: tugas pindah ke **Butuh kamu**, dan pemilik (atau Director, kalau aktif) meminta Penulis Narasi memangkas
lalu mengulang suara. Tidak ada loop ulang otomatis baru di mesin; pencegahannya ada di hitungan kata Penulis Narasi.

### Suara dan timestamp

- `openace tts` (ElevenLabs) sudah mengembalikan timestamp per kata bersama audionya. Langkah "transcribe" di urutan
  pemilik dipenuhi oleh `audio/alignment.json` itu; tidak ada panggilan Scribe terpisah. Kalau nanti ada provider suara
  tanpa timestamp, langkah transkripsi ditambahkan saat itu.
- **Suara per persona:** Persona mendapat isian **Suara** (voice ElevenLabs), dipilih dari daftar suara di form
  Persona. Daftar itu berasal dari route UI baru `GET /api/tts/voices`, yang memanggil `Voices` dengan kunci `elevenlabs`
  yang tersimpan (suara yang bisa dipakai akun itu, tanpa paging atau cache). Kalau kunci belum diisi, form menampilkan
  "Isi kunci ElevenLabs di halaman Agent" dan isian Suara kosong. Persona yang sudah ada tidak punya suara dan memakai
  suara default (`tts.voice`). Prepare menulis voice ID terpilih ke `brief/voice.txt` (kosong berarti default), dan
  Narrator memakainya dengan `--voice`. Letak penyimpanannya (di JSON `identity` atau kolom sendiri) diserahkan ke
  builder; persona.md tidak perlu menampilkannya.

### Storyboard dari timestamp

`script/storyboard.json` tetap memakai bentuk yang dikenal skill `storyboard-format`, ditambah waktu nyata tiap adegan:
`start` dan `end` (detik) diambil dari kata pertama adegan dan kata pertama adegan berikutnya, seperti aturan pembagian
adegan di skill `remotion-composition` sekarang. Adegan pertama mulai di 0; adegan terakhir berakhir di kata terakhir
plus sekitar 0,5 detik. Tiap adegan juga punya arahan visual (apa yang tampil dan bergerak) yang ditulis menurut gaya.

### Animasi

- Animator menulis satu komponen Remotion per adegan di folder `remotion/` produksi, mengikuti `brief/visual.md`
  (teknik, gerak, tempo, fps), memakai warna dan font dari `brief/persona.md`. Panduan gaya boleh menyarankan teknik
  seperti Canvas2D, SVG, atau 3D; semuanya ditulis di dalam Remotion dan digerakkan per frame (`useCurrentFrame`),
  supaya hasil render selalu sama.
- **Warna:** palet persona menggantikan palet gaya. Kalau persona tidak punya warna, palet signature gaya dipakai.
- **Font:** font persona (`fonts.heading`, `fonts.body`) adalah nama bebas, biasanya nama Google Font. Font dimuat
  langsung dari Google Fonts saat render, lewat kode template sendiri: tidak ada paket npm baru dan tidak ada
  "Perlu disiapkan ulang". Nama yang tidak dikenal, atau font yang gagal dimuat (jaringan, batas waktu 15 detik),
  selalu jatuh ke `sans-serif` (tidak menebak font "mirip"), dan Animator menyebutnya di laporan.
  (diubah 2026-11-24: paket @remotion/google-fonts membuat bundle 45–55 dtk dan render macet saat font gagal)
- **fps** mengikuti gaya: Animator membaca bagian "Frame rate (fixed)" di `brief/visual.md` (gaya bawaan: 24 untuk
  Frame-by-Frame dan 3D Render, 30 untuk yang lain). Gaya tanpa bagian itu memakai 30. Animator menulis fps ke data
  komposisi; komposisi menerima bilangan bulat 24–60 dan menolak nilai lain dengan pesan jelas. Resolusi 1080×1920.
- **Template Remotion** mendapat komposisi baru untuk video animasi, berdampingan dengan komposisi gambar dan slide yang
  sudah ada (sekarang `FPS` tetap 30 di `timing.ts`; komposisi lama tidak berubah):
  - data `remotion/src/data/motion.json`: fps, adegan (`id`, `start`, `end` dalam detik, dari storyboard), path audio,
    kata subtitle, dan sumber;
  - berkas registri `remotion/src/scenes/index.ts` yang mengekspor komponen adegan per `id`. Animator menulis komponen
    di `remotion/src/scenes/` dan mendaftarkannya di registri; `Root.tsx` tidak disunting;
  - antaradegan **potong langsung** di batas waktu adegan, supaya sinkron dengan suara. Transisi, kalau ada, dibuat di
    dalam komponen adegan itu sendiri;
  - komposisi menghitung durasi dari adegan terakhir plus kartu sumber;
  - `openace render video` dan `render frames` diperluas supaya bisa memilih komposisi animasi. Caranya (flag atau
    deteksi `motion.json`) diserahkan ke builder.
  - Satu tugas Animator mengerjakan semua adegan. Skill-nya menyuruh bekerja adegan demi adegan dan memeriksa frame tiap
    adegan sebelum lanjut.
- **Subtitle:** per kata dari `audio/alignment.json`, dalam zona aman yang sama dengan komponen `Captions` sekarang,
  dengan font dan warna persona.
- **Gambar AI tidak wajib.** Animator boleh memakai `openace image` untuk tekstur atau elemen tertentu; mesin gambarnya
  mengikuti aturan mesin gambar produksi seperti sekarang.
- **Pemeriksaan sendiri** sebelum dan sesudah render penuh dengan `openace render frames` (lembar kontak), seperti
  Composer sekarang.

### Kartu sumber

- `script/sources.json`: array berisi 0–5 objek `{title, site, url}`. Penulis Narasi memilih sumber Researcher yang
  isinya benar-benar dipakai narasi, diurutkan menurut seberapa banyak isinya dipakai (penilaian agent, tanpa konvensi
  sitasi di teks narasi).
- Kartu tampil sesudah narasi selesai, sekitar 3–4 detik, tanpa suara narasi. Isinya judul "Sumber", tiap sumber sebagai
  "judul — situs" (URL tidak ditampilkan), dan logo persona kalau ada. Gaya, warna, dan font sama dengan animasinya.
- Kalau `sources.json` kosong, tidak ada kartu.

### Membuat produksi

**Dari kalender.** Panel item (`ItemSheet`) mendapat tombol **Buat video**, aktif hanya saat status item
`direncanakan`. Tombol membuka dialog kecil berisi profil tiap peran team ini, sudah terisi dari profil team lalu
default peran. Saat dikonfirmasi:
- produksi dibuat dengan judul item, goal item, persona rencana, copywriting dan gaya Visual item;
- `production_id` item diisi dan statusnya jadi `diproduksi`;
- kartu item di kalender menunjukkan status itu, dan panel item mendapat tautan **Lihat produksi**.

**Manual.** Di form Produksi baru, memilih team Judul ke Video menampilkan isian goal (opsional), persona, copywriting,
dan gaya Visual (wajib), menggantikan isian brief bebas. Isian lain form (profil per peran, bahasa, platform, Director)
tetap. Tanpa goal, judul saja cukup: `brief/item.md` menulis "Goal: (tidak diisi)" dan Researcher bekerja dari judul.
Produksi manual tidak membuat item kalender dan tidak terhubung ke rencana mana pun.

**Pemeriksaan sebelum dibuat** (permintaan ditolak 400 dengan pesan bahasa Indonesia, tanpa membuat apa pun):
- persona, copywriting, dan gaya Visual harus ada;
- kunci ElevenLabs harus sudah diisi, dan harus ada suara (suara persona atau suara default);
- setiap peran punya profil.

Produksi menyimpan ID persona, copywriting, dan gaya Visual-nya (kolom baru), supaya papan produksi bisa menampilkan
"Persona · Copywriting · Gaya". Data master yang sudah dihapus tampil sebagai "(dihapus)", seperti di panel item.

**Persetujuan akhir tetap ada.** Mesin sekarang selalu menaruh tugas Reviewer di **Butuh kamu** menunggu persetujuan
pemilik, juga saat review lolos. Itu dipertahankan: video yang sudah jadi menunggu satu klik setuju sebelum Publisher
jalan. Ini akhir alur, bukan berhenti di tengah. Apakah bagian C perlu persetujuan otomatis diputuskan saat merancang C.

**Status item mengikuti produksi**, disinkronkan saat kejadian (bukan dihitung saat dibaca):
- produksi selesai (`done`, sesudah persetujuan dan Publisher) → item `selesai`. Dipasang di titik mesin menandai
  produksi `done`;
- produksi dihapus → item kembali `direncanakan` dan `production_id` dikosongkan. Dipasang di handler hapus produksi;
- produksi gagal atau tugas menunggu pemilik → item tetap `diproduksi`; pemilik mengulang tugas dari papan produksi
  seperti biasa.
Hanya tombol **Buat video** yang mengisi `production_id` item; produksi yang dibuat lewat jalan lain tidak menyentuh
item mana pun.

### Menghapus team lama

- Kelima team lama dihapus dari daftar bawaan (`catalog.Teams`) dan dari daftar versi lama untuk upgrade.
- Saat start, baris team yang ID-nya salah satu dari kelima ID itu dan bertanda bawaan dihapus dari database, termasuk
  yang sudah diedit pemilik (pemilik meminta semuanya hilang). Team buatan pemilik (ID lain, tidak bawaan) tidak disentuh.
- **Peran Cloner** dihapus dari peran bawaan. Saat start, baris peran `cloner` bawaan dihapus kalau tidak dipakai team
  mana pun; kalau team buatan pemilik memakainya, peran itu dibiarkan.
- Skill `content-blueprint` tetap ada, karena gerbang `fetch`/`transcribe` menerimanya; mengubah gerbang dan menghapus
  skill bawaan di luar cakupan.
- **Form Produksi baru** tidak lagi menampilkan isian "Tautan referensi" dan "Video referensi", yang hanya dipakai
  Cloner. Kolom `source_urls`/`source_videos` di store dan API tetap (dipakai job Master Data). Bagian **Prasyarat
  Cloner** di halaman Agent (yt-dlp dan ffmpeg) tetap ada karena dipakai generate Master Data; judulnya diganti
  "Prasyarat unduh video".
- Produksi lama yang memakai team itu tetap bisa dibuka, dilihat, dan diulang tugasnya. Mesin sudah menangani team yang
  terhapus (`stageOutputs` mengembalikan kosong, tugas memakai output peran). Tabel `productions` menyimpan ID team
  sebagai teks biasa tanpa foreign key, jadi penghapusan tidak terhalang atau berantai.
- Peran Researcher, Scriptwriter, Designer, Narrator, Composer, Reviewer, Publisher tetap ada.
- Skill `storyboard-format` tidak lagi perlu menjaga Clone & Reproduce; ia tetap harus cocok dengan Carousel kalau
  Carousel memakainya.
- README (tabel Team, form produksi, Content Planner) diperbarui.

## Sudah diputuskan, menjadi panggilan saya (bisa dikoreksi pemilik)

- Profil per peran diambil dari team lalu default peran, dan dialog **Buat video** menampilkannya untuk dikonfirmasi.
- Target panjang dari `length` copywriting dengan rentang di atas.
- Kartu sumber: judul dan situs saja, sekitar 3–4 detik, tidak tampil kalau tidak ada sumber.
- Alur tidak berhenti untuk persetujuan di tengah; Reviewer di akhir tetap ada.
- Tahap `publish` tetap ada seperti team video lama, supaya hasil masuk Galeri dan bisa diekspor.
- Pemeriksaan kunci ElevenLabs dan suara dilakukan saat produksi dibuat, bukan saat Narrator gagal di tengah.
- Persetujuan akhir pemilik tetap ada sebelum Publisher; item jadi `selesai` sesudahnya.
- Durasi narasi yang meleset ditangani seperti sekarang (Butuh kamu), tanpa loop ulang otomatis baru.
- Font persona dimuat langsung dari Google Fonts saat render (tanpa paket npm baru, tanpa "Perlu disiapkan ulang"),
  dengan cadangan tetap `sans-serif`. (diubah 2026-11-24: paket @remotion/google-fonts membuat bundle 45–55 dtk dan
  render macet saat font gagal)
- Struktur animasi: data `motion.json` plus registri komponen adegan, potong langsung antaradegan.

## Diserahkan ke builder

- Nama skill baru, isi langkah kerjanya, dan susunan berkas di template Remotion.
- Cara memuat font persona.
- Letak penyimpanan suara persona.
- Bentuk persis kolom tambahan di `storyboard.json` (`start`/`end` dan arahan visual), selama skill `storyboard-format`
  tetap berjalan untuk pemakainya yang lain.
- Susunan tes. Tes minimal mencakup:
  - team lama terhapus saat start, termasuk yang diedit; team pemilik tetap; Seed tidak mengembalikannya;
  - peran Cloner terhapus kalau tidak dipakai, tetap ada kalau team pemilik memakainya;
  - generate Master Data Visual dan Copywriting tetap bisa memakai `fetch`/`transcribe` sesudah Cloner hilang;
  - produksi lama dengan team terhapus tetap bisa diulang tugasnya;
  - pembuatan produksi: validasi persona/copywriting/gaya, kunci dan suara ElevenLabs, berkas `brief/` lengkap;
  - Buat video dari item: status item dan `production_id`; sinkron status saat produksi selesai dan dihapus;
  - komposisi animasi menerima fps 24 dan 30;
  - Narrator membaca `script/narration.txt` kalau ada dan storyboard kalau tidak.
