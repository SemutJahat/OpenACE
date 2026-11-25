# OpenACE: generate otomatis terjadwal

Status: rancangan, menunggu persetujuan pemilik.

Ini bagian **C** dari tiga pekerjaan Content Planner. A (kalender) dan B (Judul ke Video) sudah selesai.

## Maksud

Pemilik ingin menyusun rencana konten, lalu membiarkan sistem memproduksinya. Bagian C membuat sistem menekan
**Buat video** sendiri untuk tiap item kalender pada waktu generate yang sudah tersimpan di rencananya. Pemilik tetap
memegang keputusan atas hasilnya.

## Keputusan pemilik

- **Persetujuan akhir tetap ada.** Video terjadwal yang review-nya lolos tetap menunggu klik Setujui sebelum Publisher
  jalan ("Tetap menunggu saya"). Revisi dari Reviewer tetap menunggu pemilik, seperti sekarang.
- **"Saat itu juga" berarti begitu rencana siap.** Semua item rencana itu langsung masuk antrean produksi setelah
  planner menyimpannya.
- **Penjadwal di server, dihitung setiap menit** (dipilih dari tiga pendekatan, lihat di bawah).
- Garis besar berikut disetujui pemilik ("Sudah sesuai"): waktu "X hari sebelum", mengejar yang terlewat, antrean
  satu per satu, profil disimpan di rencana, sakelar Jadwal otomatis, rencana lama tidak jalan sendiri, dan perilaku
  saat gagal.

## Tujuan

- Item yang waktunya tiba diproduksi tanpa klik, lewat jalur Buat video yang sudah ada.
  - Mode `now`: waktunya tiba begitu item ada (item hanya ada setelah `plan save` lolos).
  - Mode `before`: waktunya tiba pukul 00.00 waktu lokal server pada tanggal item dikurangi `generate_days_before`
    hari. Kalau saat itu sudah lewat, item langsung masuk antrean.
- Item yang waktunya terlewat saat OpenACE mati diproduksi begitu OpenACE menyala lagi.
- Produksi terjadwal berjalan **satu per satu** secara default. Batasnya bisa diubah pemilik.
- Tiap rencana punya sakelar **Jadwal otomatis** yang bisa dimatikan dan dinyalakan kapan saja.
- Profil agent per peran Judul ke Video dipilih saat membuat rencana dan disimpan di rencana.
- Kalender menunjukkan dengan jujur keadaan tiap item: kapan dijadwalkan, sedang menunggu giliran, atau gagal dijadwalkan
  beserta alasannya.

## Bukan tujuan

- Persetujuan otomatis, atau unggah otomatis ke platform.
- Jam tayang atau jam generate selain 00.00.
- Mencoba ulang otomatis produksi yang gagal di tengah jalan, atau item yang gagal dijadwalkan.
- Menjadwalkan produksi yang dibuat lewat form Produksi baru (di luar kalender).
- Cron atau launchd di luar OpenACE.

## Anti-tujuan

- Produksi yang mulai tanpa pemilik sadar: rencana lama yang tiba-tiba jalan, atau item yang diproduksi dua kali.
- Kuota yang habis sekaligus karena satu rencana besar.
- Antrean yang macet diam-diam karena satu produksi menunggu pemilik.
- Item yang tampak dijadwalkan padahal tidak akan pernah jalan (sakelar mati, rujukan terhapus, kunci kosong).

## Pendekatan

1. **Dipilih: penjadwal di server, dihitung setiap menit.** Satu goroutine di server, berdetak setiap menit seperti
   detak mesin produksi. Item yang waktunya tiba dihitung langsung dari data rencana dan item tiap detak. Tidak ada
   jadwal yang disimpan, jadi editan item, sakelar, dan server yang mati semalam otomatis tertangani di detak berikutnya.
2. Ditolak: waktu jadwal disimpan di tiap item. Kolom itu harus dihitung ulang setiap kali rencana atau sakelar berubah,
   dan jalur yang lupa memperbaruinya membuat jadwal melenceng diam-diam.
3. Ditolak: cron atau launchd memanggil API. Terikat ke macOS (rancangan VPS Linux sedang diparkir), butuh akses API
   dari luar, dan tetap tidak jalan saat server mati.

## Rancangan

### Data (migrasi baru)

- `content_plans.auto_enabled` (0/1). Migrasi mengisi **0** untuk rencana yang sudah ada. Rencana baru memakai nilai
  dari dialog (default 1).
- `content_plans.roles`: JSON peta peran → ID profil untuk team Judul ke Video. Kosong (`{}`) untuk rencana lama.
- `plan_items.schedule_error`: teks, kosong kalau tidak ada. Berisi alasan terakhir item gagal dijadwalkan.
- Setting `schedule.parallel`: bilangan bulat 1–5, default 1.

### Penjadwal

Tiap detak (setiap menit, juga sekali segera setelah server menyala):

1. Hitung **produksi terjadwal yang sedang jalan**: produksi yang ditautkan ke item rencana mana pun (`production_id`
   item berstatus `diproduksi`) dan punya tugas `queued` atau `running`. Produksi yang hanya menunggu pemilik (Butuh
   kamu, persetujuan akhir, revisi) atau gagal **tidak dihitung**, supaya antrean tetap bergerak. Produksi dari Buat
   video manual pada item kalender ikut dihitung karena memakai kuota yang sama. Produksi yang tidak tertaut ke item
   (form Produksi baru, job planner, job Master Data) tidak dihitung.
2. Kalau jumlahnya sudah mencapai `schedule.parallel`, berhenti.
3. Ambil item yang **siap dijadwalkan**:
   - status `direncanakan`;
   - `schedule_error` kosong;
   - rencananya `auto_enabled = 1`;
   - waktunya sudah tiba (lihat Tujuan; "hari ini" adalah tanggal lokal server).
4. Urutkan menurut tanggal item, lalu `created_at` rencana, lalu `slot`. Mulai item pertama lewat jalur yang sama dengan
   `producePlanItem`: `startTitleVideo` dengan judul, goal, persona rencana, copywriting dan gaya Visual item, arahan
   rencana, dan `roles` rencana (peran tanpa profil tersimpan jatuh ke profil team lalu default peran, seperti
   sekarang). Satu detak memulai paling banyak sebanyak sisa slot.
5. **Penghalang dicek per lingkup sebelum memulai, dihitung ulang tiap detak, tanpa disimpan.** Begitu pemilik
   memperbaiki penyebabnya, jadwal jalan lagi sendiri di detak berikutnya tanpa klik Coba lagi, dan tidak ada produksi
   yang dibuat selama penghalang ada:
   - **Global** (semua rencana tertahan): team Judul ke Video tidak ada; kunci ElevenLabs kosong. Ditampilkan sekali
     sebagai pita `Jadwal otomatis tertahan: <alasan>` di halaman Content Planner.
   - **Rencana** (semua item rencana itu tertahan): persona terhapus; suara persona (atau suara default kalau persona
     tidak punya) kosong atau tidak sah; suara Gemini tanpa kunci Gemini; profil di `roles` yang sudah terhapus, atau
     peran tanpa profil sama sekali. Ditampilkan di rencana (Sheet Rencana) dan di tiap itemnya.
   - **Item**: copywriting atau gaya Visual item terhapus. Ditampilkan di item; diperbaiki dengan mengganti pilihan di
     panel item.
   Pesannya memakai teks pemeriksaan yang sudah ada di `startTitleVideo`.
6. Kalau `startTitleVideo` tetap menolak dengan 400 karena hal lain, simpan pesannya di `schedule_error` item, terbitkan
   event `plan`, dan lanjut ke item berikutnya. Item itu tidak dicoba lagi sampai pemilik menekan **Coba lagi** atau
   Buat video.
7. Kalau item sudah ditautkan oleh Buat video manual di antara pembacaan dan penautan (`ErrConflict`), lewati tanpa
   menandai error.
8. Galat lain (500, database, file) dicatat di log dan dicoba lagi di detak berikutnya. Selama galat itu berulang, pita
   global menampilkan `Jadwal otomatis galat: <pesan>`; pita hilang begitu satu detak berhasil. 503 saat server sedang
   berhenti hanya dicatat di log.

Tidak ada pemicu tambahan setelah `plan save`: item mode `now` mulai paling lambat satu menit kemudian. `autoEnabled` dan
`roles` sudah tersimpan di baris rencana sejak `POST /api/plans`, sebelum planner berjalan.

Penjadwal hanya memilih item `direncanakan`. Item yang produksinya gagal atau dihapus tetap `diproduksi` (perilaku B),
jadi tidak pernah diproduksi ulang sendiri; pemilik memakai Buat video seperti sekarang.

### API

- `POST /api/plans` menerima tambahan `autoEnabled` (bool, default true) dan `roles` (peta peran → profil). Profil yang
  disebut harus ada (400 `profil untuk peran <peran> tidak ditemukan`). Peran yang tidak ada di team Judul ke Video
  ditolak 400.
- `PATCH /api/plans/{id}` (baru) dengan `{autoEnabled?, roles?}`. Validasi sama.
- `POST /api/plan-items/{id}/retry-schedule` (baru) mengosongkan `schedule_error`. 409 kalau item bukan `direncanakan`.
- `GET /api/plans` dan `GET /api/plan-items` menambahkan:
  - rencana: `autoEnabled`, `roles`;
  - rencana: `scheduleBlock` (alasan penghalang lingkup rencana, kosong kalau tidak ada);
  - item: `scheduleError` (penghalang item, penghalang rencana, atau `schedule_error`, mana yang ada lebih dulu),
    `dueDate` (tanggal waktunya tiba, `YYYY-MM-DD`; kosong untuk mode `now`, yang waktunya tiba begitu item ada), dan
    `scheduleState`: `off` (sakelar mati), `scheduled` (belum waktunya), `waiting` (sudah waktunya, menunggu giliran),
    `error`, atau kosong untuk item yang bukan `direncanakan`. Penghalang global tidak membuat item `error`; item tetap
    `waiting` dan pita global menjelaskan sebabnya.
- `GET /api/settings/schedule` (baru) mengembalikan `{parallel, block}`; `block` berisi teks pita global atau kosong.
  `PUT` menerima `{parallel}`; nilai di luar 1–5 ditolak 400.
- `POST /api/plan-items/{id}/produce` (Buat video manual) memakai `roles` rencana sebagai default sebelum profil team dan
  default peran; dialog Buat video terisi dengan urutan yang sama.
- Tiap perubahan menerbitkan event `plan` seperti sekarang.

### Web

- **Dialog Rencana baru:** kotak centang **Jadwal otomatis** (default menyala) dan pilihan profil per peran Judul ke
  Video, terisi dari profil team lalu default peran, seperti dialog Buat video.
- **Kartu item di kalender:** penanda kecil sesuai `scheduleState`: jam untuk `scheduled`, jam pasir untuk `waiting`,
  tanda seru merah untuk `error`.
- **Panel item:** baris status jadwal: `Dijadwalkan <tanggal>`, `Menunggu giliran`, `Jadwal otomatis mati`, atau
  peringatan merah `Gagal dijadwalkan: <alasan>` dengan tombol **Coba lagi**. Buat video tetap ada.
- **Halaman Content Planner:** pita `Jadwal otomatis tertahan: <alasan>` atau `Jadwal otomatis galat: <pesan>` di atas
  kalender selama ada penghalang global, dengan tautan ke halaman Agent kalau penyebabnya kunci.
- **Sheet Rencana:** sakelar Jadwal otomatis per rencana, dan peringatan merah kalau rencana tertahan. Menyalakan rencana yang `roles`-nya masih kosong membuka
  pilihan profil lebih dulu. Di atas daftar ada isian **Produksi terjadwal bersamaan** (1–5).

## Batasan

- Tidak ada dependensi Go atau npm baru. Teks UI dan pesan error dalam bahasa Indonesia.
- Waktu memakai jam lokal mesin server; jam penjadwal bisa diganti di tes.
- Penjadwal berhenti bersih saat server dimatikan, seperti detak produksi.
- Agen tidak pernah melihat kunci provider.

## Sudah diputuskan, menjadi panggilan saya (bisa dikoreksi pemilik)

- Yang dihitung sebagai "sedang jalan" adalah produksi item rencana yang punya tugas antre atau dikerjakan, termasuk dari
  Buat video manual.
- Batas bersamaan 1–5, diatur di Sheet Rencana (OpenACE tidak punya halaman Pengaturan terpisah).
- **Penghalang yang sudah dikenal dicek dulu dan dihitung ulang tiap detak** (global, rencana, item), sehingga jadwal
  jalan lagi sendiri begitu penyebabnya diperbaiki. Ini menyempurnakan "tidak dicoba ulang sendiri" di garis besar:
  tidak ada produksi yang dibuat ulang-ulang, tetapi satu kunci kosong juga tidak membuat 30 item gagal dan menuntut 30
  klik. Coba lagi hanya untuk penolakan lain yang tidak terduga.
- Buat video manual memakai profil rencana sebagai default.
- Setelah server lama mati, item yang terlewat tetap diproduksi dari yang tanggalnya paling awal, termasuk yang tanggalnya
  sudah lewat. Pemilik bisa mematikan sakelar rencana kalau tidak menginginkannya.
- Item mode `now` mulai paling lambat satu menit setelah rencana siap.
- "Hari ini" memakai zona waktu lokal proses server. Saat rancangan VPS dilanjutkan, zona waktu perlu diatur di sana.
- Rencana baru: sakelar menyala secara default. Pemilik yang ingin mengedit judul dulu bisa mematikannya di dialog.
- Celah status rencana `gagal` saat semua item dihapus (diparkir di A) tidak memengaruhi C, karena penjadwal membaca item,
  bukan status rencana.

## Diserahkan ke builder

- Nama fungsi dan file, nomor migrasi, letak goroutine (sendiri atau satu loop dengan detak produksi).
- Bentuk persis ikon penanda di kartu.
- Susunan tes. Tes minimal:
  - mode `now` dan `before` (termasuk tanggal yang sudah lewat saat rencana siap);
  - mengejar item yang terlewat setelah server menyala;
  - batas bersamaan, dan produksi yang menunggu pemilik tidak menahan antrean;
  - sakelar mati dan rencana lama tidak jalan;
  - penghalang global, rencana, dan item menahan item yang tepat tanpa membuat produksi, dan jadwal jalan lagi setelah
    diperbaiki;
  - `schedule_error` diisi untuk penolakan lain, item dilewati, Coba lagi mengosongkannya;
  - Buat video manual memakai `roles` rencana;
  - balapan dengan Buat video manual tidak menghasilkan dua produksi;
  - item yang produksinya dihapus tidak diproduksi ulang sendiri;
  - urutan antrean.
