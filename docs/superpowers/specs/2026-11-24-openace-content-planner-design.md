# OpenACE: Content Planner dan kalender

Status: draf, menunggu persetujuan pemilik.

Ini bagian **A** dari tiga pekerjaan yang disepakati:
- **A.** Content Planner dan kalender (dokumen ini).
- **B.** Alur produksi "dari judul ke video". Urutannya: narasi sesuai judul dan goal, lalu suara, lalu timestamp, lalu storyboard. Setelah itu visual dibuat dengan gaya Visual terpilih, dan daftar sumber (maksimal 5) tampil di akhir video.
- **C.** Generate otomatis terjadwal: tiap item kalender dijadikan produksi pada waktu yang diatur.

B dan C dirancang terpisah sesudah A selesai. A sudah menyimpan semua data yang nanti dibutuhkan B dan C.

## Maksud

Pemilik ingin merencanakan konten beberapa hari ke depan untuk satu brand, lalu membiarkan sistem memproduksinya.

Content Planner adalah agen yang:
- mempelajari brand persona yang dipilih;
- membaca format copywriting dan gaya Visual yang dipilih;
- mengisi tiap slot di kalender dengan **judul** dan **goal**.

Contoh: "judul: Kenapa mesin bensin lebih awet daripada EV, goal: penonton paham kelebihan mesin bensin dan EV".

Judul dan goal itu nanti menjadi produksi (B dan C).

## Keputusan pemilik

- **Isian rencana:**
  - persona;
  - format copywriting;
  - gaya Visual;
  - tanggal mulai;
  - jumlah hari;
  - jumlah konten per hari (boleh lebih dari 1);
  - waktu generate: "saat itu juga" atau "X hari sebelum tanggalnya".
- **Copywriting dan gaya Visual dipilih per rencana.** Tiap item mewarisinya, dan pemilik bisa menggantinya per item di kalender selama konten itu belum di-generate.
- **Cukup tanggal, tanpa jam tayang.**
- **Cara 1:** planner adalah job agen satu tugas, memakai mesin produksi yang sama dengan Analisis Copywriting/Visual.
- **Kalender bulanan seperti Google Calendar**, supaya semua rencana dalam satu bulan terlihat.

## Tujuan

- Menu baru **Content Planner** berisi kalender bulanan.
- Tombol **Rencana baru** menjalankan job Content Planner. Hasilnya muncul sebagai kartu di tanggalnya.
- Kartu bisa dibuka. Di sana judul dan goal bisa diedit, copywriting dan gaya Visual bisa diganti selama status item masih "Direncanakan", dan item bisa dihapus.
- Planner tidak mengulang judul yang sudah pernah direncanakan untuk persona yang sama.

## Bukan tujuan

- Membuat produksi dari item. Itu pekerjaan B dan C. Di A, waktu generate hanya disimpan.
- Jam tayang, pengingat, atau unggah otomatis.
- Memindahkan item ke tanggal lain lewat drag-and-drop.
- Tampilan mingguan atau harian.

## Anti-tujuan

- Kalender yang memperlihatkan data setengah jadi atau tidak jujur. Contohnya: slot kosong yang diam-diam terisi judul ganda, atau item yang tampak siap padahal job planner gagal.
- Planner yang mengabaikan persona, misalnya judul yang tidak cocok dengan audiens atau bahasa brand.

## Pendekatan

- **Dipilih: planner sebagai job agen.**
  - Ada peran dan skill baru, dijalankan oleh profil agent pilihan pemilik (misalnya Antigravity, Gemini 4 Neon).
  - Keuntungannya: terminal live, tanya jawab, ulangi, review dan pilihan model gratis dari mesin yang ada, dan agen bisa riset web.
  - Harganya: lebih lambat, beberapa menit per rencana.
- **Ditolak: server memanggil API model langsung.**
  - Memang cepat.
  - Tetapi tidak ada terminal atau tanya jawab, tidak bisa riset, modelnya terbatas pada kunci yang tersimpan, dan ini jalur baru di luar konsep agen.
- **Kalender** dibuat sendiri dengan grid CSS dan komponen shadcn yang ada. Tidak ada library kalender baru.

## Desain

### Data (migrasi baru)

**`content_plans`:**
- `id`, `persona_id`, `copywriting_id` dan `visual_style_id`.
- `start_date` (teks `YYYY-MM-DD`), `days` (1–31) dan `per_day` (1–5).
- `generate_mode`, bernilai `now` atau `before`.
- `generate_days_before`: 1–30 kalau mode `before`, 0 kalau `now`.
- `direction`: arahan tambahan opsional, maksimal 2000 karakter.
- `production_id`: job planner-nya.
- `created_at` dan `updated_at`.

Status rencana **tidak disimpan**. Status dihitung saat dibaca, dari item dan tugas job-nya, supaya selalu jujur tanpa perlu hook baru di mesin:
- **`siap`**: rencana punya item.
- **`menyusun`**: belum ada item, dan tugas job masih aktif (antre, dikerjakan, butuh kamu, atau review).
- **`gagal`**: belum ada item, dan tugas job sudah berhenti. Ini mencakup job yang gagal, dihentikan, atau selesai tanpa memanggil `plan save`. Job yang produksinya sudah tidak ada juga dihitung `gagal`.

Konsekuensinya:
- "Ulangi" pada job membuat rencana `gagal` otomatis kembali `menyusun`.
- Kalau rencana sudah punya item dan job-nya sedang dikerjakan ulang, rencana tetap `siap` (itemnya tetap tampil), dan kalender menambahkan tanda "sedang disusun ulang".

**`plan_items`:**
- `id`, `plan_id`, `date` (`YYYY-MM-DD`) dan `slot` (urutan dalam hari itu, mulai 1).
- `title` (1–150 karakter) dan `goal` (1–500 karakter).
- `copywriting_id` dan `visual_style_id`, disalin dari rencana saat item dibuat.
- `status`, bernilai `direncanakan`, `diproduksi` atau `selesai`. Di A, item hanya pernah berstatus `direncanakan`. Status lain dipakai B dan C.
- `production_id`, kosong sampai C mengisinya.
- `created_at` dan `updated_at`.

Item adalah milik rencananya. Menghapus rencana menghapus semua itemnya yang masih `direncanakan`. Kalau ada item yang tidak berstatus `direncanakan`, penghapusan ditolak dengan 409.

**Rujukan yang terhapus:**
- Persona, copywriting atau gaya Visual yang dihapus tidak ikut menghapus rencana atau item.
- UI menampilkan "(dihapus)" di tempat rujukan itu, dan item seperti itu ditandai perlu diganti.
- C nanti menolak memproduksi item yang rujukannya hilang.

### Job planner

- **Peran bawaan `content-planner`:**
  - nama "Content Planner";
  - skill `content-planning`;
  - output `plan/plan.json`.
- **Team bawaan `content-planner`:** satu tahap `plan`, dengan `contentType` `analisis` supaya tersembunyi dari form Produksi seperti team analisis.
- **Kind produksi baru `plan`.** `GET /api/productions?kind=` mengenalinya, dan daftar Produksi biasa tidak menampilkannya.
- **`POST /api/plans`** menerima body `{personaId, copywritingId, visualStyleId, startDate, days, perDay, generateMode, generateDaysBefore, direction, profileId}`:
  - Validasi:
    - persona, copywriting dan gaya Visual harus ada;
    - `startDate` tidak boleh sebelum hari ini (tanggal lokal server);
    - batas angka sesuai bagian Data.
  - Rentang tanggal boleh bertumpuk dengan rencana lain, termasuk milik persona yang sama. Satu tanggal memang boleh berisi lebih dari satu konten. Judul ganda dicegah oleh `plan save`.
  - Pilihan profil: `profileId`, lalu profil default peran, lalu pemetaan team. Kalau tidak ada sama sekali, 400 `pilih profil agent`.
  - Langkahnya: membuat baris `content_plans` (status `menyusun`), lalu job produksi kind `plan` berjudul `Rencana konten: <persona>, <tanggal mulai>–<tanggal akhir>`.
  - Folder job berisi file bacaan agen, dan isinya juga dirangkum di `brief.md`:
    - `plan/persona.md`: semua isian persona dalam markdown;
    - `plan/copywriting.md`: nama, signature dan format copywriting;
    - `plan/visual.md`: nama, keluarga, gaya seni dan ringkasan gaya Visual;
    - `plan/slots.json`: `[{date, count}]` untuk tiap hari;
    - `plan/previous.md`: judul item rencana lain untuk persona yang sama, maksimal 200 terbaru.
  - Jawabannya 201 `{plan, job}`.
- **Perintah agen `openace plan save --file plan/plan.json`** (butuh skill `content-planning`):
  - Isi file: `[{date, title, goal}]`.
  - Server menolak dengan 400 dan pesan bahasa Indonesia kalau:
    - jumlah item per tanggal tidak tepat sama dengan `slots.json`;
    - ada tanggal di luar rentang;
    - ada judul ganda dalam rencana itu;
    - ada judul yang sudah ada di rencana lain persona yang sama (dibandingkan tanpa beda huruf besar kecil dan spasi);
    - batas panjang dilanggar.
  - Pemeriksaan bersifat ketat: tidak ada mode "simpan yang valid saja". Agen memperbaiki file lalu memanggil ulang sampai lolos.
  - Kalau lolos, server menyimpan semua item dalam satu transaksi.
  - **Simpan ulang** dari job yang sama (saat pemilik meminta ulang) mengganti semua item rencana itu, termasuk editan pemilik pada item tersebut.
    - Kalau ada item yang statusnya bukan `direncanakan`, server menjawab 409 `ada konten rencana ini yang sudah di-generate`.
    - Item lama dari rencana itu sendiri tidak dihitung sebagai judul ganda.
- **Rencana `gagal`** bisa diulang lewat tombol "Ulangi" di job (memakai perilaku ulangi yang sudah ada, termasuk pilihan profil di sana), atau dihapus.
- **Rute dan konstanta planner terpisah dari Master Data.** `POST /api/plans` adalah route sendiri, bukan `startMasterJob`. Team dan peran planner tidak masuk `catalog.MasterTeam`/`MasterRole`; planner memakai konstanta sendiri.
- **Skill `content-planning`** (bahasa Indonesia, gaya skill bawaan lain). Langkahnya:
  1. Baca semua file di `plan/`.
  2. Pahami audiens, nada, bahasa dan misi persona.
  3. Opsional: riset topik yang sedang relevan.
  4. Tulis judul yang sesuai pola hook copywriting, dan goal yang menyatakan apa yang penonton pahami atau lakukan setelah menonton.
  5. Variasikan topik antar hari, dan jangan ulangi `previous.md`.
  6. Tulis `plan/plan.json`, panggil `plan save`, dan perbaiki sampai lolos.
  7. Lapor.

### API kalender

- **`GET /api/plan-items?from=YYYY-MM-DD&to=YYYY-MM-DD&personaId=`** mengembalikan item dalam rentang tanggal, lengkap dengan nama persona, copywriting dan gaya Visual. Nama yang rujukannya terhapus ditandai.
- **`GET /api/plans`** mengembalikan daftar rencana: status, persona, rentang tanggal dan id job.
- **`PATCH /api/plan-items/{id}`** dengan isi `{title?, goal?, copywritingId?, visualStyleId?}`:
  - 409 `konten ini sudah di-generate` kalau status bukan `direncanakan`;
  - rujukan yang tidak ada menghasilkan 400.
- **`DELETE /api/plan-items/{id}`** menghasilkan 409 kalau statusnya bukan `direncanakan`.
- **`DELETE /api/plans/{id}`** mengikuti aturan di bagian Data.
  - Kalau tugas job-nya masih aktif, tugas itu dihentikan lebih dulu.
  - Produksi job-nya tidak ikut dihapus, jadi riwayat dan terminalnya tetap ada. Yang dihapus hanya baris rencana dan itemnya.
- **Urutan kartu dalam satu tanggal:** `created_at` rencana lebih dulu, lalu `slot`.
- Tiap perubahan menerbitkan event `plan` lewat WebSocket, supaya kalender yang terbuka ikut diperbarui.

### Halaman Content Planner

- **Letak:** menu di grup **Kerja**, di bawah Produksi dan Galeri, bernama "Content Planner".
- **Kalender bulanan:**
  - Ada judul bulan dan tahun, tombol ‹ ›, dan tombol "Hari ini". Minggu dimulai hari Senin.
  - Tiap sel tanggal menampilkan kartu item, diurutkan per `slot`. Tanggal di luar bulan tampil redup, dan tanggal hari ini ditandai.
  - Kalau kartunya lebih dari 3, sel menampilkan "+N lainnya" yang membuka daftar lengkap hari itu.
  - Kartu menampilkan judul satu baris. Warnanya per persona, dan bulatan statusnya mengikuti status item.
  - Ada filter persona: "Semua persona" atau satu persona.
- **Rencana yang masih `menyusun`** tampil sebagai pita "Sedang disusun…" di rentang tanggalnya, dengan tautan ke terminal job. Rencana `gagal` tampil sebagai pita merah dengan tombol buka job dan hapus.
- **Rencana baru** dibuka lewat dialog berisi persona, copywriting, gaya Visual, tanggal mulai, jumlah hari, konten per hari, waktu generate (dua pilihan, dengan angka X untuk pilihan kedua), arahan tambahan dan profil agent. Kalau salah satu pustaka masih kosong, pilihannya nonaktif dengan petunjuk ke halaman terkait.
- **Detail item** dibuka di Sheet berisi:
  - judul dan goal (bisa diedit);
  - persona;
  - copywriting dan gaya Visual (Select, nonaktif kalau status bukan `direncanakan`);
  - status;
  - tautan ke job yang membuatnya;
  - tombol Hapus.
- **Daftar rencana** ada di Sheet terpisah ("Rencana"), sehingga pemilik bisa melihat dan menghapus rencana tanpa mencari di kalender.

```
 November 2026            ‹  ›  Hari ini     Persona: Semua ▾   [Rencana]  [Rencana baru]
 ┌────────┬────────┬────────┬────────┬────────┬────────┬────────┐
 │ Sen    │ Sel    │ Rab    │ Kam    │ Jum    │ Sab    │ Min    │
 ├────────┼────────┼────────┼────────┼────────┼────────┼────────┤
 │ 23     │ 24 ●   │ 25     │ 26     │ 27     │ 28     │ 29     │
 │        │○ Kenapa│○ Baterai│○ ...  │        │        │        │
 │        │○ Kopi..│ EV ... │        │        │        │        │
 ├────────┼────────┼────────┼────────┼────────┼────────┼────────┤
 │ 30     │ 1      │ 2  ▒▒ Sedang disusun… ▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒ │
 └────────┴────────┴────────┴────────┴────────┴────────┴────────┘
```

## Batasan

- Tidak ada dependensi Go atau npm baru. Hanya Radix Icons, dan komponen shadcn di `web/src/components/ui/`.
- Teks UI dan pesan error server memakai bahasa Indonesia.
- Agen tidak pernah melihat kunci provider. Agen hanya membaca dan menulis di dalam folder job.
- Akses perintah `plan save` mengikuti skill, seperti `copywriting`/`visual save`. Pemanggil tanpa skill mendapat 403.
- Tanggal disimpan sebagai tanggal kalender (`YYYY-MM-DD`) tanpa zona waktu.
- Untuk validasi, "hari ini" adalah tanggal lokal mesin server. Penanda hari ini di kalender memakai jam browser. Server dan browser berjalan di mesin yang sama, jadi selisihnya diabaikan.

## Diserahkan ke builder

- Nama fungsi dan file, nomor migrasi, dan susunan komponen React.
- Warna per persona, diturunkan stabil dari id persona memakai palet yang selaras dengan tema.
- Bentuk persis markdown `persona.md`, `copywriting.md` dan `visual.md`.
- Tes minimal:
  - validasi `POST /api/plans`;
  - semua penolakan `plan save`, termasuk jumlah per tanggal dan judul ganda lintas rencana;
  - simpan ulang mengganti item;
  - aturan 409 untuk PATCH dan DELETE;
  - status rencana `gagal` saat job gagal tanpa item;
  - penghapusan rencana yang masih `menyusun` menghentikan job;
  - helper kalender (grid bulan yang dimulai Senin, termasuk bulan yang mulai hari Minggu) sebagai tes vitest.
