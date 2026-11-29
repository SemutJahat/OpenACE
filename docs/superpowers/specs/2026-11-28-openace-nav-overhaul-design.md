# Rombak navigasi OpenACE: Dashboard, Quota, Social accounts, dan pecah Agents

Tanggal: 2026-11-28. Status: disetujui pemilik (sketsa menu, model data sosmed, dan routing).

## Maksud dan alasannya

OpenACE sudah tumbuh menjadi banyak halaman. Halaman Agents sendiri menampung delapan tab yang tidak saling
berhubungan (profil, kunci, mesin gambar, suara, Remotion, unduh video, YouTube, Google Drive). Pemilik ingin
aplikasi yang ringkas dan informatif:

- Sekilas melihat semua yang penting di satu tempat (Dashboard).
- Mengelola kuota akun Google Antigravity tanpa menebak (Quota).
- Mengaitkan akun media sosial ke Brand, supaya produksi sebuah Brand diunggah ke channel milik Brand itu.
- Membuang yang tidak dipakai: OpenCode, halaman Sessions, dan halaman Productions (alurnya pindah ke Dashboard).
- Menghapus aset yang tidak diperlukan.

UI berbahasa Inggris. Semua halaman harus rapi di lebar 375, 768, dan 1280.

## Tujuan

1. OpenCode hilang dari preset agent, deteksi agent, Setup, test, dan README.
2. Menu Sessions dihapus.
3. Menu Productions dihapus. Alurnya (daftar produksi, form "New production", buka Board) tetap bisa dijangkau
   dari Dashboard dan Gallery.
4. Dashboard baru sebagai halaman pembuka.
5. Menu Quota baru untuk akun Google di Antigravity bridge.
6. Isi halaman Agents dipecah menjadi menu-menu baru per kategori.
7. Menu Social accounts: YouTube multi-akun (OAuth sungguhan) dan catatan akun Instagram, Facebook, TikTok,
   masing-masing bisa dikaitkan ke Brand (Persona).
8. Hapus aset dengan konfirmasi.
9. Alamat halaman di URL (hash routing).

## Bukan tujuan

- Unggah langsung ke Instagram, Facebook, atau TikTok. Itu butuh aplikasi Meta Business yang lolos review dan izin
  TikTok Content Posting API. Akun platform itu hanya dicatat; unggahannya tetap manual memakai paket ekspor zip
  per platform yang sudah ada.
- Mengganti nama "Personas" menjadi "Brands".
- Mengubah alur pipeline, Board, atau Content Planner selain cara membukanya.
- Branch `feat/linux-vps` tidak disentuh.

## Anti-tujuan (gagal walau "jalan")

- Ada alur yang dulu bisa dijangkau dari Productions atau Agents lalu tidak bisa dijangkau lagi.
- Angka kuota yang dikarang. Google hanya mengirim persentase sisa (`remainingFraction`); UI tidak menampilkan
  "x / 1,000 Credits".
- Menghapus aset merusak produksi yang memakainya.
- Sambungan YouTube yang sudah ada hilang setelah upgrade.
- Sidebar atau halaman menggulung ke samping di lebar 375.

## Batasan

- Server Go dengan UI React/Vite (shadcn) yang di-embed. Tidak ada library routing baru.
- Migrasi baru selalu ditambahkan di akhir `migrations` di `internal/store/store.go`.
- Rahasia (refresh token) disegel lewat mekanisme `putSealed` yang sudah ada, tidak pernah dikirim ke UI.
- Setelah `npm run build`, jalankan `git checkout web/dist/.gitkeep`.
- Commit bahasa Inggris (conventional commits). Jangan men-stage `.DS_Store`, `.claude/`, `web/tsconfig.tsbuildinfo`.
- Selesai berarti `go vet ./...`, `go test ./...`, `npx tsc -b`, dan `npx vitest run` lolos, dan dicek di browser
  pada 375, 768, 1280 lewat preview `.claude/launch.json`.

## Pendekatan yang dipertimbangkan

Navigasi:

- **A. Tetap berbasis state** (sekarang `useState<Page>` di `App.tsx`). Paling kecil, tapi refresh kembali ke
  halaman awal, tombol Back mati, dan tidak ada tautan langsung.
- **B. Hash routing tanpa library (dipilih pemilik).** `#/dashboard`, `#/quota`, `#/board/<id>`, dst. Refresh
  mempertahankan halaman, Back berfungsi, Dashboard bisa menautkan langsung ke Board atau Quota. Event
  `openace:open-production` / `open-agents` / `open-new-production` di `nav.ts` diganti navigasi hash.
- C. React Router: dibuang, menambah dependensi tanpa manfaat lebih dari B untuk aplikasi lokal.

Media sosial:

- **A. YouTube multi-akun dengan OAuth, IG/FB/TikTok dicatat (dipilih pemilik).**
- B. Unggah langsung ke IG/FB/TikTok: dibuang karena persetujuan platform di luar kendali (lihat Bukan tujuan).

## Sidebar baru

```
Overview      Dashboard                      #/dashboard (halaman awal; "/" dan hash kosong ke sini)
Work          Gallery                        #/gallery
              Content Planner                #/planner
Brand         Personas                       #/personas
Master Data   Copywriting                    #/copywriting
              Visual                         #/visual
Crew          Roles · Teams · Skills · Assets   #/roles #/teams #/skills #/assets
AI            Agents                         #/agents   (agent terpasang + profil + "Run setup again")
              Quota                          #/quota
              Service keys                   #/keys
Media         Image engines                  #/image-engines
              Voice                          #/voice
              Video tools                    #/video-tools (Remotion + Download videos, dua bagian)
Publish       Social accounts                #/social
              Google Drive                   #/drive
```

Board dibuka di `#/board/<productionId>`; tombol kembali memakai `history.back()` bila ada riwayat di aplikasi,
selain itu ke `#/dashboard`. Hash yang tidak dikenal jatuh ke Dashboard.

Badge "needs you": yang dulu milik Productions (kind `content`) pindah ke Dashboard. Badge Copywriting, Visual,
dan Content Planner tetap.

Sidebar tetap tiga bentuk yang sudah ada (sidebar penuh, icon rail, drawer ponsel) dari satu daftar `NAV`.

## Yang dihapus

- **OpenCode:** preset di `internal/agent/presets.go`, kasus di `launch_test.go` dan `hooks_test.go`
  (`TestNoHooksForOpencode`), contoh di `web/src/setup.test.ts` (ganti dengan perintah npm lain), dan dua baris
  README. Komentar `opencode.cmd` di `internal/session/term_windows.go` diganti contoh lain (`codex.cmd`).
  Dokumen lama di `docs/superpowers` dibiarkan sebagai sejarah.
  Profil tersimpan yang memakai `agentId: "opencode"`: biarkan; agent itu tampil sebagai tidak dikenal seperti
  agent lain yang tidak ada (builder memastikan halaman Agents dan pembuatan produksi tidak crash).
- **Sessions:** halaman `web/src/pages/Sessions.tsx` dan entri nav. Backend sesi (`/api/sessions*`, `/term`)
  tetap karena terminal tugas di Board memakainya. Fungsi API web yang hanya dipakai Sessions boleh dihapus.
- **Productions:** halaman `web/src/pages/Productions.tsx` dihapus. Form `NewProduction` dipindah ke komponen
  sendiri (mis. `components/NewProductionDialog.tsx`) yang dipakai Dashboard. Helper di `productionsHelpers.ts`
  tetap.

## Pecah halaman Agents

Komponen yang sudah ada dipindah apa adanya, satu halaman per menu, dengan `PageHeader` masing-masing:

| Menu | Isi |
|---|---|
| Agents | Kartu "Installed agents" (tanpa `BridgeAccounts` di dalamnya; kartu Antigravity bridge menautkan ke Quota), Profiles, New profile, tombol "Run setup again" |
| Quota | Halaman baru (lihat di bawah) menggantikan `BridgeAccounts`; sign-in akun baru, ganti nama, dan urutan tetap ada di sini |
| Service keys | `Credentials` |
| Image engines | `ImageEngines` |
| Voice | `Voice` |
| Video tools | `RemotionSetup` lalu `ClonerPrereqs` |
| Social accounts | Halaman baru; menggantikan `YouTubeSettings` (client OAuth YouTube pindah ke sini) |
| Google Drive | `GoogleDriveSettings` |

Tab dengan `forceMount` hilang. Polling instalasi dan tautan auth yang dulu "selamat" karena forceMount: builder
memastikan tetap benar saat pindah halaman (mis. polling dimulai ulang saat halaman dibuka lagi).

Semua tautan lama ke "halaman Agent" (pesan error server seperti `YouTube belum tersambung di halaman Agent`,
langkah Setup, `SetupReminder`, `openAgents()`) diarahkan ke menu baru yang tepat.

## Dashboard

Halaman awal. Data dari API yang sudah ada; endpoint agregat baru hanya bila builder menilai perlu.

```
Dashboard                                          [+ New production]
[Needs you n] [Running n] [Done this week n] [Scheduled next 7 days n]
┌ Running & recent productions ────────────┐ ┌ System ──────────────────┐
│ kartu: judul · team · status · progress   │ │ Agents: ✓/✗ per agent    │
│ · needs you · klik → #/board/<id>        │ │ Bridge: n ready/n resting│
│ "View all" → daftar lengkap (lihat bawah) │ │ Lowest quota: 12% (akun) │
└──────────────────────────────────────────┘ │ Assets: n active · n draft│
┌ Upcoming schedule ──┐ ┌ Recent uploads ───┐ └──────────────────────────┘
│ plan item terjadwal │ │ Drive / YouTube   │
└─────────────────────┘ └───────────────────┘
```

- **Produksi:** yang berjalan dulu (running / needs you / waiting quota / queued), lalu yang terbaru, maksimal
  sekitar 8 kartu. Tautan "View all productions" membuka daftar lengkap di Dashboard (bagian yang bisa dibuka, atau
  `#/dashboard?all` / `#/productions-all`; pilihan bentuknya diserahkan ke builder), supaya produksi lama tetap
  terjangkau tanpa menu Productions.
- **New production:** tombol membuka dialog yang sama dengan form lama. Setelah dibuat, langsung ke Board.
  `openNewProduction()` (dari Setup) membuka Dashboard dengan dialog terbuka.
- **System:** status tiap agent terpasang/tidak (dari `GET /api/agents`), ringkasan akun bridge, kuota terendah
  (tautan ke Quota), jumlah aset aktif/draft (tautan ke Assets).
- **Upcoming schedule (keputusan builder-check):** plan item berstatus planned dengan tanggal target dalam 7 hari
  ke depan (`GET /api/plan-items?from&to`), urut tanggal. Item yang dijadwalkan otomatis (state "scheduled" yang
  sudah dihitung API) diberi badge "Auto" beserta tanggal produksi dimulai. Kartu angka "Scheduled next 7 days"
  menghitung himpunan yang sama. Tautan ke Content Planner.
- **Done this week (keputusan builder-check):** 7 hari bergulir, bukan minggu kalender. Waktu selesai produksi
  diturunkan dari `ended_at` tugas terakhirnya (produksi berstatus done); tidak ada migrasi baru. Bila server lebih
  murah menghitungnya, `listProductions` boleh menambah field turunan `doneAt`.
- **Recent uploads:** status unggahan YouTube dan arsip Google Drive terbaru per produksi, dengan tautan hasil
  (`youtu.be/...`, folder Drive). Bila tidak ada cara murah membaca daftar lintas produksi, builder boleh menambah
  endpoint ringkas (mis. `GET /api/uploads/recent`).
- Diperbarui lewat event SSE yang sudah ada (`production`, `task`, `youtubeUpload`, dll.), dengan debounce.
- Di 375 semua bagian bertumpuk satu kolom; di 768 dua kolom; di 1280 seperti sketsa.

## Quota

Satu kartu per akun Google, mengikuti contoh gambar pemilik:

```
[ikon] Name   [Antigravity]                 (activity) (refresh) (delete) [● on]
       email@gmail.com
       Last refreshed: Nov 28, 2026, 7:30 PM
QUOTA WINDOWS
Gemini · weekly          ███████████████████████  100%
                                                   Resets in 4d 14h 10m
Claude & GPT · weekly    ██████████████████████▌   99%
                                                   Resets in 2d 17h 40m
...
```

- **Baris kuota:** dari `Account.Quota` yang sudah dibaca agbridge (`quotaView`: jendela per keluarga dari
  `retrieveUserQuotaSummary`, dengan cadangan kuota per model). Tampilkan progress bar, persentase sisa, dan
  "Resets in …" (dihitung di UI dari `resetAt`, diperbarui tiap menit). Tidak ada "Credits".
  Warna: hijau ≥ 50%, kuning 15–49%, merah < 15% (keputusan builder boleh disesuaikan dengan token warna yang ada).
- **Status dan alasan** (`ready`, `resting`, `needs_sign_in`, `blocked`, plus `Reason`) tampil sebagai badge kecil
  di kartu; akun `needs_sign_in` punya tombol "Sign in again" seperti sekarang.
- **Activity:** dialog/popover berisi model yang tersedia, "Last used", dan cooldown yang berlaku per model atau
  keluarga (dari `Reason` sekarang; bila perlu, agbridge menambah daftar cooldown terstruktur di `Account`).
- **Backend baru di agbridge dan server:**
  - `Account.LastRefreshed` (waktu pembacaan model/kuota terakhir yang berhasil) → `lastRefreshedAt` di JSON.
  - Refresh per akun: `POST /api/bridge/accounts/{id}/refresh` (refresh semua tetap ada).
  - Sakelar aktif: `PATCH /api/bridge/accounts/{id}` menerima `{"enabled": bool}` di samping ganti nama.
    Disimpan di baris `bridge_accounts` (kolom baru `enabled`, tempat label dan urutan sudah disimpan) dan
    diteruskan ke bridge seperti urutan (`SetDisabled`), jadi bertahan setelah restart dan setelah "Sign in again"
    (yang hanya menulis ulang file akun); akun yang dinonaktifkan tetap nonaktif sampai dinyalakan. Akun nonaktif tidak dipilih pool untuk
    permintaan apa pun dan tidak ikut di `Models()`; kuotanya tetap boleh direfresh manual. Status publik baru
    `disabled` (atau field `enabled:false`; pilihan builder) supaya Dashboard tidak menghitungnya sebagai siap.
  - Hapus akun memakai `DELETE /api/bridge/accounts/{id}` yang sudah ada, dengan dialog konfirmasi.
- Sign-in akun baru, ganti nama, dan urutan akun yang sekarang ada di `BridgeAccounts` tetap tersedia di halaman
  ini.

## Social accounts

### Model data

Tabel baru `social_accounts` (migrasi di akhir daftar):

| Kolom | Isi |
|---|---|
| `id` | TEXT PK |
| `platform` | `youtube` \| `instagram` \| `facebook` \| `tiktok` |
| `name` | nama tampilan (untuk YouTube: judul channel dari API) |
| `handle` | mis. `@brand` (opsional) |
| `url` | tautan profil (opsional) |
| `persona_id` | Brand pemilik, `''` bila belum dikaitkan |
| `external_id` | YouTube: ID channel; lainnya kosong |
| `created_at`, `updated_at` | |

- Satu akun dimiliki paling banyak satu Brand; satu Brand boleh punya banyak akun, termasuk beberapa per platform.
- Refresh token YouTube per akun disegel lewat `putSealed` dengan kunci per akun (mis. `youtube.token.<id>`).
  Client OAuth YouTube (client id/secret) tetap satu untuk seluruh aplikasi.
- Menghapus Persona mengosongkan `persona_id` akun-akunnya (tidak menghapus akun).

### Migrasi sambungan lama

Saat server start, bila ada sambungan YouTube lama (token `ytTokenProvider` + setting `youtube.channel` /
`youtube.channelId`) dan belum ada akun YouTube, buat satu baris `social_accounts` dari situ, pindahkan tokennya ke
kunci per akun, lalu hapus kunci lama. Idempoten. `persona_id` kosong; pemilik mengaitkannya sendiri.

### API

- `GET /api/social-accounts` → daftar akun (tanpa rahasia), plus status sambungan untuk YouTube.
- `POST /api/social-accounts` → buat akun IG/FB/TikTok (`platform, name, handle, url, personaId`).
- `PUT /api/social-accounts/{id}` → ubah `name, handle, url, personaId` (untuk YouTube, `name` mengikuti channel).
- `DELETE /api/social-accounts/{id}` → hapus; untuk YouTube juga mencabut token (revoke, error diabaikan).
- `POST /api/social-accounts/youtube/connect` → `{authUrl}` untuk menambah channel baru; callback yang ada membuat
  akun baru, atau memperbarui token bila channel yang sama sudah tercatat. Bisa juga
  `POST /api/social-accounts/{id}/reconnect` untuk akun yang kedaluwarsa.
- `/api/youtube/client` (PUT/DELETE) tetap untuk client OAuth.
- `POST /api/productions/{id}/youtube` menerima `accountId` opsional.

### Unggah YouTube

- Akun default = akun YouTube milik Brand produksi (`productions.persona_id`) bila tepat satu yang **tersambung**
  (akun "needs reconnect" tidak dihitung).
- Bila Brand punya lebih dari satu channel tersambung, atau tidak punya, atau produksi tanpa Brand: dialog unggah
  meminta memilih channel. Pilihan berisi semua akun YouTube; yang "needs reconnect" tampil nonaktif dengan label
  dan tautan reconnect. Server menolak (409) unggahan tanpa `accountId` bila pilihannya tidak tunggal, dan menolak
  `accountId` yang perlu reconnect.
- Saat ini tidak ada unggahan YouTube otomatis (`CreateYouTubeUpload` hanya dipanggil dari `uploadYouTube`), jadi
  tidak ada jalur otomatis yang perlu disesuaikan.
- `youtube_uploads` mendapat kolom `account_id` supaya Dashboard bisa menampilkan channel tujuan.
- `invalid_grant` menandai akun itu "needs reconnect" (bukan menghapus seluruh YouTube).

### Halaman

- Atas: kartu "YouTube app" (client OAuth, dari `YouTubeSettings`).
- Lalu satu bagian per platform (YouTube, Instagram, Facebook, TikTok) berisi kartu akun: ikon platform, nama,
  handle, tautan, pemilih Brand, status sambungan (YouTube), tombol reconnect/hapus. Tombol "Connect channel"
  (YouTube) atau "Add account" (lainnya).
- Halaman Persona menampilkan akun-akun yang terkait (baca saja, tautan ke Social accounts).

## Hapus aset

- `DELETE /api/assets/{id}`: menghapus baris aset, versi, kunci `production_assets`, dan folder aset
  (`assets.Store.RemoveAll`). Logika hapus yang sama sudah dipakai `DeleteDraftsOf`.
- Produksi menyimpan salinan versinya sendiri di `assets/<id>/v<n>/`, jadi produksi tidak rusak.
- UI: tombol Delete di detail aset (dan menu kartu bila ada), `ConfirmDialog` yang menyebut nama aset, jumlah
  produksi yang memakainya (dari `productions` di `GET /api/assets/{id}`), dan bahwa salinan di produksi aman.
  Tidak bisa dibatalkan.
- Tidak ada referensi lain ke ID aset (logo Persona adalah file biasa; plans, teams, roles, master data tidak
  menyimpan ID aset), jadi tidak perlu jalur tolak atau peringatan tambahan.

## Urutan PR

Setiap PR dari branch sendiri, merge hanya atas permintaan pemilik.

1. Hapus OpenCode dan menu Sessions.
2. Hash routing, sidebar baru, dan pecah Agents (Quota sementara memakai `BridgeAccounts` yang ada; Social accounts
   sementara memakai `YouTubeSettings`).
3. Dashboard sekaligus hapus Productions.
4. Quota (UI kartu + backend last refreshed, refresh per akun, sakelar aktif).
5. Social accounts (tabel, migrasi sambungan lama, multi-channel YouTube, kaitan Brand).
6. Hapus aset.

## Diserahkan ke builder

- Bentuk persis komponen router hash dan cara menyimpan scroll.
- Bentuk "View all productions" di Dashboard.
- Perlu tidaknya endpoint agregat untuk Dashboard dan unggahan terbaru.
- Ikon tiap menu (Radix icons yang sudah dipakai).
- Representasi akun bridge nonaktif (status baru atau field `enabled`).
- Detail tata letak kartu dan breakpoint, asal tidak ada gulung samping di 375.
