# OpenACE: aplikasi desktop macOS dan Windows

Status: rancangan, menunggu persetujuan pemilik.

## Maksud

Pemilik ingin OpenACE dipakai sebagai aplikasi desktop di macOS dan Windows: satu paket instal, dashboard tampil di
jendela aplikasi sendiri, tanpa menjalankan `openace serve` di terminal dan tanpa membuka browser. Saat pertama kali
dibuka, aplikasi memandu pengguna sampai ia **langsung bisa membuat produksi**.

Permintaan awal pemilik menyebut Wails dan pilihan database PostgreSQL/SQLite. Keduanya berubah dalam diskusi (lihat
Keputusan pemilik).

## Keputusan pemilik

- **Tetap SQLite, tanpa PostgreSQL.** ("kalau sekarang sudah pakai sqlite, maka tidak usah pakai postgresql")
- **Alat pembuat aplikasi mengikuti enowX** (`github.com/enowdev/enowx`), yaitu **MyGo** (`github.com/egoist/mygo`),
  bukan Wails. Pemilik setuju setelah melihat alasannya: pure Go tanpa cgo, sehingga paket macOS dan Windows bisa
  dibuat dari satu Mac.
- **Onboarding diatur supaya langsung bisa produksi**, bukan hanya memeriksa prasyarat.
- **Program yang kurang:** Node diunduh dan dikelola sendiri oleh OpenACE (pilihan A). Agent CLI hanya dideteksi,
  lalu ditunjukkan perintah pasang resminya (pilihan B).
- **Pendekatan 1:** satu proses. Server OpenACE berjalan di dalam proses aplikasi, dan aplikasi tetap hidup di menu
  bar/tray saat jendelanya ditutup (lihat Pendekatan).
- **Dua tahap: macOS dulu, lalu Windows** ("ya boleh"). Tahap 1 selesai berarti aplikasi macOS siap dipakai.
  Tahap 2 selesai berarti tes Go lulus di runner `windows-latest` GitHub Actions dan satu produksi berhasil dibuat di
  Windows sungguhan (komputer atau VM pemilik).
- **Prompt dibuat netral shell (pilihan b).** Prompt peran memanggil `openace ...`, bukan `"$OPENACE_BIN" ...`, supaya
  jalan di bash, zsh, PowerShell, dan cmd (lihat bagian 5).
- **Izin diberikan** ("ya silahkan") untuk: memperbarui Go ke 1.27.3+, menambah modul MyGo, menjadikan
  `golang.org/x/sys` dependensi langsung, dan unduhan untuk uji akhir di home sementara (Node, `npm ci`, setup
  Remotion).

## Tujuan

- Satu aplikasi bernama **OpenACE** untuk macOS (`.app` dalam `.dmg`, universal arm64 + amd64) dan Windows (installer
  `Setup.exe`, amd64). Keduanya dibangun dari Mac ini dengan satu perintah.
- Membuka aplikasi langsung menampilkan dashboard yang sama dengan `web/`, di jendela aplikasi.
- Menutup jendela tidak menghentikan OpenACE. Produksi, jadwal otomatis, dan sesi agent tetap berjalan, dan ikon di
  menu bar/tray bisa membuka jendela lagi atau keluar.
- Onboarding pertama kali: data, agent, profil, kunci layanan, render, lalu selesai di form Produksi baru.
- Semua yang sekarang jalan di macOS juga jalan di Windows, termasuk sesi agent di terminal, hook, render Remotion,
  unduh video, dan alat lainnya, dengan batasan yang dicatat di bawah.
- `openace serve` dan semua perintah agent tetap ada dan bekerja seperti sekarang. Rancangan Linux VPS yang
  diparkir di `feat/linux-vps` bergantung pada `serve`.

## Bukan tujuan

- PostgreSQL atau database lain.
- Pembaruan otomatis (auto-update). MyGo mendukungnya, tetapi butuh kunci tanda tangan dan rilis GitHub. Ini
  ditunda.
- Notarisasi Apple dan tanda tangan kode Windows. macOS ditandatangani ad hoc seperti enowX. Peringatan Gatekeeper
  dan SmartScreen saat pertama kali dibuka dicatat di README beserta cara membukanya.
- Linux desktop. MyGo bisa membuatnya, tetapi permintaannya hanya macOS dan Windows.
- Memasang agent CLI otomatis.
- Mengendalikan OpenACE di komputer lain dari aplikasi ini (itu kebutuhan enowX, bukan OpenACE).

## Anti-tujuan

- Data pemakai lama hilang atau terpecah. Pemilik sekarang memakai `~/.openace` lewat `openace serve`, dan aplikasi
  harus memakai data yang sama tanpa migrasi.
- Kunci layanan bocor ke agent. Aturan yang berlaku sekarang tetap: kunci tidak pernah masuk env agent, file produksi,
  prompt, log, respons API, atau event. Onboarding menyimpan kunci lewat API kredensial yang sudah ada.
- Aplikasi yang diam-diam tidak bekerja karena PATH. Aplikasi yang dibuka dari Finder atau menu Start tidak mewarisi
  PATH terminal, jadi `claude`, `node`, dan yang lain tidak ketemu. Ini wajib ditangani, dan kalau tetap tidak ketemu,
  UI mengatakannya dengan jelas.
- Dua server pada folder data yang sama. Kalau `openace serve` atau aplikasi lain sudah memegang folder itu,
  aplikasi tidak ikut menjalankan server kedua.

## Batasan

- Go module `openace`. Go 1.27.1 terpasang, tetapi MyGo butuh **Go 1.27.3+**. Memperbarui Go dan menambah modul
  MyGo (`tool github.com/egoist/mygo/cmd/mygo` di `go.mod`, seperti enowX) **perlu izin pemilik dulu**. Begitu juga
  unduhan apa pun.
- Dashboard memakai HTTP API dan WebSocket (terminal live, event). Custom scheme MyGo di Windows (WebView2) tidak
  meneruskan respons yang terus terbuka, jadi jendela memuat dashboard dari server HTTP lokal, bukan lewat
  `mygo://`.
- Server tetap hanya mendengar di loopback, dengan validasi Host dan CrossOriginProtection seperti sekarang.
- Teks UI dan galat dalam Bahasa Indonesia. JSON camelCase.
- Aturan repo: stage file satu per satu menurut namanya, pulihkan `web/dist/.gitkeep` setelah build web, dan server
  uji memakai port 7879 dengan home sementara. Jangan sentuh `./openace serve` milik pemilik di 127.0.0.1:7878,
  binary `./openace`, atau `~/.openace`.
- Build Windows `GOOS=windows go build ./...` **gagal hari ini**:
  - `Setpgid`, `syscall.Kill`, dan `Getpgrp` di `internal/proc`, `internal/session`, dan `internal/tools/image/cli.go`;
  - `syscall.O_NOFOLLOW` di `internal/tools/image/engine.go` dan `internal/server/tools_image.go`;
  - `creack/pty` tidak mendukung Windows (butuh ConPTY).

## Pendekatan

Tiga pendekatan dipertimbangkan. Pemilik memilih **Pendekatan 1**.

1. **Satu proses, hidup di menu bar/tray (dipilih).** Aplikasi menjalankan server OpenACE di dalam prosesnya, memakai
   ulang `serve()` hampir apa adanya. Jendela memuat `http://127.0.0.1:<port>/`. Menutup jendela hanya
   menyembunyikannya, dan **Keluar** di menu bar/tray menghentikan semuanya, dengan konfirmasi kalau ada tugas
   berjalan. Paling sederhana dan cocok dengan Jadwal otomatis. Kalau aplikasi crash, sesi yang berjalan ikut mati,
   lalu Recover yang sudah ada melanjutkannya saat dibuka lagi.
2. **Aplikasi + daemon terpisah, seperti enowX.** Server tetap hidup walau aplikasi ditutup atau crash. Akibatnya ada
   dua proses yang harus diurus: nyala, mati, dan penggantian saat pembaruan. Kodenya kira-kira dua kali lipat, untuk
   kebutuhan yang belum ada di OpenACE.
3. **Wails.** Dibuang karena build macOS-nya butuh cgo, sehingga paket Mac dan Windows tidak bisa dibuat dari satu
   Mac. Memanggil Go langsung lewat binding MyGo sebagai pengganti HTTP juga dibuang, karena semua API dan WebSocket
   dashboard harus ditulis ulang tanpa hasil yang berbeda.

## Rancangan

### 1. Bentuk program

- Paket baru `cmd/openace-app` (nama akhir terserah builder) berisi `main.go` dan `mygo.json`, seperti
  `cmd/enowx/mygo.json` (name `OpenACE`, identifier, version, minimum macOS). Ikon aplikasi baru dibuat sederhana dari
  logo yang ada di `web/public` kalau ada. Kalau tidak ada, buat ikon teks "ACE".
- Executable aplikasi juga harus bisa dipakai sebagai CLI, karena agent memanggil `"$OPENACE_BIN" report`, `hook`, dan
  seterusnya, dan `OPENACE_BIN` diisi dari `os.Executable()`. Jadi `main` aplikasi memeriksa argumen dulu: kalau
  argumen pertama adalah perintah yang dikenal `cmd/openace` (`serve`, `hook`, `report`, dan lain-lain), ia
  menjalankan dispatcher yang sama lalu keluar tanpa membuka jendela. Untuk itu dispatcher `run()` dan `serve()`
  dipindah dari `cmd/openace` ke paket bersama (misalnya `internal/app`), supaya kedua `main` memanggil kode yang sama.
- `serve()` dipecah: bagian yang menyalakan semuanya dan mengembalikan alamat HTTP serta fungsi berhenti dipakai oleh
  `openace serve` (yang menunggu sinyal) dan oleh aplikasi (yang menunggu Keluar).
- **Windows:** exe aplikasi dibangun sebagai program GUI (`-H windowsgui`), supaya tidak membuka jendela konsol.
  Program GUI tetap menulis ke stdout yang diwariskan lewat pipe, dan agent menangkap keluaran perintah dengan cara
  itu. Builder harus memverifikasi hal ini di Windows. Kalau keluaran perintah agent tidak sampai, sertakan exe
  konsol `openace.exe` di folder instal, lalu arahkan `OPENACE_BIN` ke exe itu.

### 2. Folder data dan konfigurasi aplikasi

- Folder data tetap seperti sekarang: `OPENACE_HOME` atau `~/.openace` (`%USERPROFILE%\.openace` di Windows). Isinya
  `openace.db` (SQLite), `skills/`, `productions/`, `secret.key`, dan lain-lain.
- Aplikasi menyimpan konfigurasinya sendiri di folder data pengguna OS (`App.Path(mygo.PathUserData)`, misalnya
  `~/Library/Application Support/OpenACE/app.json` atau `%APPDATA%\OpenACE\app.json`):
  - `home`: folder data pilihan onboarding, kosong berarti default;
  - `port`: port terakhir yang dipakai;
  - `onboarding`: status per langkah dan apakah sudah selesai.
- Saat mulai, aplikasi mengisi `OPENACE_HOME` di prosesnya dari `app.json` sebelum memanggil kode server, jadi
  `home.Dir()` dan sesi agent memakai folder itu.
- Port: coba `port` dari `app.json`, kalau kosong 7878. Kalau port itu terpakai, pakai port bebas lain di loopback lalu
  simpan. Port yang tetap menjaga `localStorage` dashboard, karena origin-nya tidak berubah setiap kali dibuka.
- Satu folder data hanya dipegang satu server. Pemeriksaan socket di `serve()` yang sudah ada dipakai. Kalau folder
  sudah dipegang (misalnya `openace serve` di terminal), aplikasi menampilkan halaman yang menjelaskan hal itu dan
  menawarkan **Coba lagi**. Membuka aplikasi untuk kedua kalinya cukup memunculkan jendela aplikasi yang sudah
  berjalan (single instance MyGo).

### 3. Jendela, menu bar/tray, keluar

- Satu jendela utama (sekitar 1280×800, bisa diubah ukurannya) yang memuat `http://127.0.0.1:<port>/`.
- Menutup jendela menyembunyikannya. Ikon di menu bar macOS atau tray Windows punya menu **Buka OpenACE**, jumlah
  tugas yang sedang berjalan, dan **Keluar**. Di macOS, klik ikon Dock juga memunculkan jendela lagi.
- **Keluar**: kalau ada tugas atau sesi berjalan, aplikasi bertanya dulu. Setelah dikonfirmasi, urutannya sama dengan
  shutdown `serve()` sekarang, dan sesi yang terputus dilanjutkan oleh Recover saat aplikasi dibuka lagi.
- Tautan keluar dari dashboard (misalnya OAuth YouTube atau halaman unduhan agent) dibuka di browser bawaan sistem,
  bukan di jendela aplikasi.

### 4. PATH

- Saat mulai di macOS, aplikasi membaca PATH dari login shell (`$SHELL -ilc`, dengan penanda di sekitar keluarannya)
  dan menambahkan `~/.local/bin` kalau ada, seperti `daemon/loginpath_unix.go` di enowX (MIT, atribusi di
  `third_party/enowx`). Batas waktunya 5 detik, dan kalau gagal aplikasi memakai PATH yang ada.
- Di Windows, aplikasi membaca PATH pengguna dan sistem terbaru dari registry, supaya program yang dipasang setelah
  aplikasi dibuka tetap ketemu.
- Node terkelola **tidak** dimasukkan ke PATH sesi atau terminal. Ia hanya dipakai render (bagian 6), jadi agent
  CLI yang dipasang lewat npm tetap memakai Node milik pengguna, sama seperti `openace serve` sekarang. *(Keputusan
  builder check.)*
- Tombol **Cek lagi** di onboarding membaca ulang PATH sebelum mendeteksi.

### 5. Port Windows

Semua paket harus bisa di-build untuk `windows/amd64`, dan tesnya lulus di Windows. Bagian yang khusus Unix dipisah
dengan file `_unix.go` / `_windows.go`:

- **PTY sesi agent (`internal/session`):** di Windows memakai ConPTY (`CreatePseudoConsole` lewat `golang.org/x/sys/windows`).
  Contohnya `plugins/terminal/internal/pty/pty_windows.go` di MyGo; paket itu internal, jadi kodenya diadaptasi,
  bukan diimpor. Ubah ukuran terminal memakai `ResizePseudoConsole`. Interface PTY kecil dibuat supaya `session.go`
  tidak tahu OS-nya.
- **Mengakhiri pohon proses (`internal/proc`, `session`, `tools/image/cli.go`):** di Unix tetap grup proses dan
  sinyal. Di Windows memakai Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`): proses dimasukkan ke job saat dibuat,
  lalu dihentikan dengan `TerminateJobObject`. Windows tidak punya SIGTERM, jadi "lembut lalu paksa" menjadi: kirim
  Ctrl+Break ke grup konsol kalau bisa, tunggu masa tenggang, lalu hentikan job.
- **`O_NOFOLLOW` / `O_NONBLOCK` (image engine, tools_image, `pipeline/review.go`):** di Windows file dibuka biasa,
  setelah `Lstat` menolak symlink dan reparse point. FIFO tidak ada di Windows, jadi jaga-jaga FIFO menjadi no-op di
  sana.
- **Socket hook/agent:** Unix socket juga didukung Windows 10 1803+ dan Go mendukung `unix` di Windows, jadi
  `home.SocketPath()` tetap dipakai. Builder memastikan path-nya di bawah batas panjang dan file socket lama dibersihkan.
- **Symlink `node_modules` Remotion (`internal/render/media.go`):** symlink folder di Windows butuh hak admin atau
  Developer Mode, jadi di Windows memakai directory junction.
- **`ps` (`internal/proc`):** pencarian turunan proses lewat `ps` hanya untuk Unix. Di Windows, Job Object sudah
  menangkap turunan.
- **Hook agent:** perintah hook adalah shell POSIX (`[ -z "$OPENACE_BIN" ] || "$OPENACE_BIN" hook ...`), begitu
  juga perintah di prompt peran (`"$OPENACE_BIN" render ...`).
  - Claude Code di Windows menjalankan hook dan tool Bash lewat Git Bash, jadi tetap jalan. Onboarding di Windows
    memeriksa Git for Windows saat Claude Code dipilih.
  - Untuk agent lain di Windows (Codex, Antigravity, OpenCode), hook dimatikan dan status agent dibaca dari layar,
    seperti cara enowX (`core/agent/hooks_windows.go`) dan fallback layar OpenACE untuk Antigravity sekarang.
  - **Prompt netral shell (keputusan pemilik, pilihan b).** Setiap sesi mendapat folder di depan PATH-nya yang berisi
    perintah `openace` yang menjalankan executable OpenACE yang sedang berjalan. Di Unix berupa symlink, misalnya
    `<home>/run/bin/openace`. Di Windows berupa salinan `openace.exe`, karena Git Bash tidak menjalankan `.cmd` dengan
    nama polos. Builder memilih caranya, asalkan `openace` bisa dipanggil dari bash, zsh, PowerShell, dan cmd.
    - Semua teks prompt bawaan (`internal/catalog`: roles, prompt.go, dan teks peran lain yang menyebut
      `"$OPENACE_BIN"`) diganti menjadi `openace ...`. Skill bawaan yang menyebutnya juga diganti.
    - Peran bawaan yang belum diedit pemilik ikut diperbarui lewat mekanisme upgrade yang ada
      (`UpgradeBuiltinRoles`, dengan teks lama dicatat sebagai versi sebelumnya).
    - `OPENACE_BIN` tetap diisi, jadi peran buatan atau editan pemilik yang masih memakai `"$OPENACE_BIN"` tetap jalan
      di macOS.
    - Perintah hook tidak diubah: tetap shell POSIX dengan penjaga `[ -z "$OPENACE_BIN" ]`, supaya agent di luar
      OpenACE tidak gagal.
    - Bagian ini dikerjakan di tahap 1 (macOS), karena tidak bergantung pada Windows dan bisa diuji di Mac.
- Tes yang memakai `sh`, `syscall.Kill`, atau FIFO diberi build tag atau versi Windows. Tes baru untuk ConPTY, Job
  Object, dan junction jalan di Windows.

### 6. Node terkelola

- Mengikuti pola yt-dlp terkelola (`internal/tools/fetch` Installer). Ada paket atau tipe baru yang mengunduh Node LTS
  resmi dari `https://nodejs.org/dist/v<versi>/`:
  - `node-v<versi>-darwin-arm64.tar.gz` / `-darwin-x64.tar.gz` / `-win-x64.zip`;
  - checksum diverifikasi terhadap `SHASUMS256.txt` dari folder yang sama;
  - diekstrak ke `<home>/bin/node-v<versi>/`, lalu ditandai siap.
- Versinya dipatok di kode: Node LTS terbaru saat implementasi, minimal yang dibutuhkan Remotion.
- `render.Manager` mencari Node terkelola dulu, lalu `node` di PATH, sama seperti urutan yt-dlp. npm dan npx diambil
  dari folder Node yang dipakai, seperti sekarang.
- API: status Node masuk ke `GET /api/prereqs` (path, versi, terkelola atau tidak, state, log), ditambah
  `POST /api/prereqs/node/install`. Pemasangan ditolak (409) saat setup Remotion atau render berjalan.
- Halaman Agent (bagian Remotion) juga mendapat tombol **Pasang Node** / **Perbarui Node**, jadi kemampuan ini tidak
  hanya ada di onboarding.

### 7. Onboarding

Halaman React baru di `web/` (misalnya rute `/setup`), dengan gaya dashboard sekarang. Isinya enam langkah, dengan
**Kembali**, **Lanjut**, dan **Lewati** untuk langkah yang tidak wajib.

*(Keputusan builder check)*:
- Pengalihan otomatis ke `/setup` hanya terjadi di aplikasi desktop. Server tahu ia berjalan di aplikasi (misalnya
  `server.Config.Desktop`) dan melaporkannya di API status onboarding.
- Di `openace serve` lewat browser, halaman setup tetap bisa dibuka dari Pengaturan, dan langkah yang belum beres
  hanya muncul sebagai pengingat. Langkah Data di browser hanya menampilkan folder, tanpa dialog pilih folder.
- Setup selalu punya **Nanti saja**, termasuk di langkah wajib, supaya pengguna tanpa agent tidak terkunci di luar
  dashboard. Langkah yang belum beres lalu muncul sebagai pengingat.
- Perintah pasang agent yang butuh npm (misalnya Codex) menyebutkan bahwa Node harus dipasang lebih dulu, dengan
  tautan ke nodejs.org. Node terkelola milik OpenACE tidak dipakai untuk itu.

Tampilannya:

```
┌ Selamat datang di OpenACE ─────────────────── langkah 2/6 ┐
│ 1 Data      Folder data: ~/.openace (SQLite: openace.db)   │
│ 2 Agent     Claude Code ✓   Codex ✗   Antigravity ✗  ...   │
│ 3 Profil    Profil pertama: Claude Code · sonnet · high    │
│ 4 Kunci     Gemini [••••]  ElevenLabs [opsional]           │
│ 5 Render    Node ✓ → [Siapkan Remotion] ▓▓▓▓░░ 340 MB      │
│ 6 Selesai   → buka form Produksi baru                      │
└────────────────────────────────────────────────────────────┘
```

1. **Data (wajib).** Menampilkan folder data dan bahwa databasenya SQLite (`openace.db`) di folder itu. Kalau folder
   default sudah berisi data, tampilkan ringkasannya (misalnya jumlah produksi) dan **Pakai folder ini**. **Pilih
   folder lain** membuka dialog folder lewat binding MyGo. Mengganti folder menyimpan `home` di `app.json` lalu
   menyalakan ulang server di dalam aplikasi (berhenti, set `OPENACE_HOME`, mulai lagi), dan jendela memuat ulang.
2. **Agent (wajib, minimal satu).** Deteksi `claude`, `codex`, `agy`, dan `opencode` lewat `agent.Detect` yang sudah
   ada. Agent yang tidak ketemu menampilkan perintah pasang resmi per OS, dengan tombol **Salin** dan tautan ke
   halaman resminya. **Cek lagi** membaca ulang PATH lalu mendeteksi lagi. Agent yang ketemu punya tombol **Buka
   terminal untuk login**, yang menjalankan agent di sesi terminal OpenACE (komponen `Terminal` yang ada) supaya
   pengguna bisa login. OpenACE tidak bisa tahu apakah agent sudah login, jadi UI tidak mengklaimnya. Di Windows,
   Git for Windows diperiksa saat Claude Code dipilih.
3. **Profil (wajib).** Membuat satu profil agent dari agent yang ketemu (form `ProfileForm` yang ada, dengan model
   dan effort default yang masuk akal), lalu menjadikannya default untuk semua peran bawaan yang belum punya profil
   default. Kalau sudah ada profil, langkah ini menampilkan profil yang ada dan boleh langsung dilanjutkan.
4. **Kunci layanan.** Gemini dianjurkan, karena dipakai TTS Gemini dan mesin gambar default. ElevenLabs dan OpenAI
   opsional. Kunci disimpan lewat API kredensial yang ada, dan UI hanya menampilkan status terisi. Boleh dilewati,
   dengan peringatan apa yang tidak akan jalan (misalnya suara Gemini dan mesin gambar Gemini).
5. **Render.** Kalau Node tidak ada atau terlalu tua: **Pasang Node** (bagian 6). Lalu **Siapkan Remotion** (setup
   yang sudah ada, sekitar 340 MB) dengan log dan progres. yt-dlp ditawarkan di langkah yang sama (**Pasang yt-dlp**,
   opsional). Boleh dilewati, dengan peringatan bahwa render tidak akan jalan.
6. **Selesai.** Ringkasan per langkah (siap, dilewati, atau gagal), lalu **Buat produksi pertama**, yang membuka form
   Produksi baru.

Perilaku lain:
- Status onboarding disimpan di server: setting `onboarding` di SQLite, berisi langkah yang selesai dan waktu
  selesai. Dengan begitu, `openace serve` di browser juga bisa memakai halaman ini. `app.json` hanya menyimpan pilihan
  folder.
- **Pemakai lama:** kalau folder data sudah punya profil dan produksi, onboarding tetap muncul sekali, dengan langkah
  yang sudah terpenuhi ditandai siap, sehingga cukup menekan Lanjut beberapa kali.
- Halaman Pengaturan atau Agent mendapat **Jalankan setup lagi**.
- Langkah yang dilewati muncul sebagai pengingat kecil di dashboard sampai dibereskan atau ditutup.
- Membuat produksi tetap bisa tanpa onboarding (misalnya lewat `openace serve`). Pemeriksaan yang sudah ada,
  seperti "kunci Gemini belum diisi", tetap berlaku.

### 8. Build dan paket

- `make app` (atau `scripts/package.sh`, mengikuti enowX):
  1. build `web/` (`npm ci && npm run build`), lalu pulihkan `web/dist/.gitkeep`;
  2. `go tool mygo build -platform darwin/universal,windows/amd64 ./cmd/openace-app`;
  3. salin `.dmg` dan `Setup.exe` ke `dist/<versi>/` beserta `SHA256SUMS`.
- `make build` (binary `openace` CLI) tetap seperti sekarang.
- `dist/` dan keluaran build MyGo masuk `.gitignore`. `.gitignore` saat ini punya perubahan yang belum di-stage milik
  pemilik, jadi bagian ini ditambahkan tanpa menyentuh perubahan itu, atau ditanyakan dulu.
- Tidak ada yang dipublikasikan otomatis.

### 9. Pengujian

- `go test ./...` dan `cd web && npm test -- --run` hijau di macOS.
- `GOOS=windows GOARCH=amd64 go build ./...` dan `go vet` untuk Windows lulus di Mac.
- Tes Go di Windows: GitHub Actions `windows-latest` dan uji manual (lihat Tahapan).
- Tes baru, antara lain:
  - pembacaan PATH login (keluaran dengan penanda dan teks rc yang mengganggu);
  - pemilihan port;
  - `app.json`;
  - unduh Node (server HTTP palsu dengan tarball dan `SHASUMS256.txt`, termasuk checksum salah);
  - status onboarding di API;
  - dispatcher CLI di executable aplikasi;
  - versi Windows dari PTY, Job Object, dan junction;
  - komponen onboarding di web (vitest, seperti tes yang ada).
- Uji manual di Mac: buka `.app` dari Finder dengan home sementara (`OPENACE_HOME` lewat `app.json` uji), lalu jalani
  onboarding sampai produksi pertama dibuat. Server uji tidak boleh memakai port 7878 milik pemilik atau
  `~/.openace`.

## Tahapan

- **Tahap 1, macOS:**
  - memindah dispatcher dan `serve()` ke paket bersama;
  - aplikasi MyGo (jendela, menu bar, single instance, keluar);
  - PATH login shell dan `app.json`;
  - Node terkelola;
  - prompt netral shell;
  - API dan halaman onboarding;
  - `make app` untuk `.dmg`;
  - README.
- **Tahap 2, Windows:**
  - port bagian 5 (ConPTY, Job Object, junction, `O_NOFOLLOW`, FIFO, hook);
  - PATH dari registry;
  - Git for Windows di onboarding;
  - `Setup.exe`. Di Mac, MyGo membuat installer Windows hanya kalau NSIS (`makensis`, lewat Homebrew) terpasang. Ini
    ditemukan setelah spec disetujui, dan memasangnya perlu izin pemilik dulu;
  - workflow GitHub Actions (`.github/workflows/`) yang menjalankan `go test ./...` di `windows-latest` dan
    `macos-latest`. Workflow ini tidak di-push tanpa izin pemilik;
  - uji manual satu produksi di Windows oleh pemilik.

## Pertanyaan terbuka

Tidak ada.

## Diserahkan ke builder

- Nama paket dan perintah build, struktur `internal/app`, dan cara memecah `serve()`.
- Detail ConPTY, Job Object, dan junction, selama perilakunya sama dengan versi Unix.
- Versi Node yang dipatok.
- Ukuran jendela, ikon, dan teks menu tray.
- Susunan komponen React onboarding, selama mengikuti gaya dan komponen `ui/` yang ada.
