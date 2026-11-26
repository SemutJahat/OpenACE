# OpenACE desktop tahap 2: Windows

Status: disetujui pemilik (2026-11-25, "Setuju, pasang makensis").

Melanjutkan `2026-11-25-openace-desktop-app-design.md` (bagian 5 dan Tahapan, tahap 2). Spec itu tetap berlaku.
Dokumen ini mencatat apa yang ditemukan dan diputuskan saat tahap 2 dimulai.

## Maksud

OpenACE.app versi Windows, amd64 dan arm64, dengan installer `Setup.exe` (NSIS), dibangun dari Mac ini. Semua yang
jalan di macOS juga jalan di Windows: jendela, tray, sesi agent di terminal, render, unduh video, dan alat lain.

## Selesai berarti

- `GOOS=windows GOARCH=amd64 go build ./...`, `GOOS=windows GOARCH=arm64 go build ./...`, dan
  `GOOS=windows go vet ./...` bersih. Ini mencakup file tes.
- `go test ./...` dan tes web hijau di macOS.
- `make app-windows` menghasilkan `OpenACE Setup <versi> amd64.exe` dan `... arm64.exe` di `build/`.
- PR ke `main`. Push dan PR hanya dengan izin pemilik.
- Belum termasuk: uji satu produksi di Windows sungguhan (oleh pemilik), dan tes Go yang benar-benar dijalankan di
  Windows (workflow GitHub Actions ikut di PR, dan baru jalan setelah di-push).

## Temuan

- Build Windows hari ini gagal di `internal/proc`, `internal/session`, dan `internal/tools/image`: `Setpgid`,
  `syscall.Kill`, `Getpgrp`, `O_NOFOLLOW`. `creack/pty` tidak punya ConPTY.
- MyGo v0.6.4 membangun `windows/arm64` dan membuat installer per arsitektur. Di Mac, installer hanya jadi kalau
  `makensis` terpasang (dipasang lewat Homebrew dengan izin pemilik).
- Di Windows, MyGo menjawab WM_QUERYENDSESSION dengan "boleh". Pada WM_ENDSESSION, MyGo memanggil `finish()` (OnQuit,
  lalu loop berhenti) tanpa OnBeforeQuit. Jadi dialog Keluar tidak pernah menghalangi logout. Tetapi `c.Stop()` di
  `main` baru jalan setelah `App.Run` kembali, padahal Windows boleh mematikan proses begitu WM_ENDSESSION selesai
  ditangani.
- Resources MyGo di Windows diletakkan di samping exe, dan sistem filenya tidak membedakan huruf besar-kecil:
  `openace.exe` di folder yang sama akan bentrok dengan `OpenACE.exe`.
- Di Windows, kunci PATH dari `os.Environ()` biasanya bernama `Path`. `pathFirst` yang mencari `PATH=` akan
  menambahkan kunci kedua.
- Codex `notify` memakai `/bin/sh`, yang tidak ada di Windows tanpa Git Bash.

## Pendekatan

### Perintah `openace` untuk agent

1. **Exe konsol terpisah (dipilih).** `cmd/openace` dibangun untuk Windows sebagai program konsol dan ikut
   terpasang sebagai `bin\openace.exe` lewat `resources/windows-<arch>/bin/` MyGo. `OPENACE_BIN` mengarah ke exe ini,
   dan foldernya ditaruh paling depan di PATH sesi. Perintahnya bisa dipanggil dari Git Bash, PowerShell, dan cmd.
   Kelemahannya, ukuran installer bertambah kira-kira satu binary.
2. **Exe GUI aplikasi langsung.** Dibuang. cmd dan PowerShell tidak menunggu program GUI selesai, dan keluarannya
   bisa hilang di konsol.
3. **Salinan exe aplikasi yang header PE-nya diubah ke konsol saat jalan.** Dibuang. Satu binary saja, tetapi exe
   yang menyalin dan mengubah dirinya berisiko ditandai antivirus.

### Terminal sesi

ConPTY sendiri, diadaptasi dari `plugins/terminal/internal/pty/pty_windows.go` MyGo (MIT, atribusi di
`third_party/`), di balik interface kecil di `internal/session`. Versi Unix tetap memakai `creack/pty`.
`creack/pty` v1 tidak punya ConPTY, dan paket MyGo bersifat internal sehingga tidak bisa diimpor.

### Pohon proses

Memakai Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`). Proses dimasukkan ke job segera setelah dibuat, dan
`TerminateJobObject` menghentikan seluruh turunannya. Windows tidak punya SIGTERM, jadi "lembut lalu paksa" menjadi:
kirim CTRL_BREAK ke grup konsol proses (dibuat dengan `CREATE_NEW_PROCESS_GROUP`), tunggu masa tenggang, lalu
hentikan job. Untuk sesi ConPTY, langkah lembutnya adalah menutup pseudo console.

## Rancangan

- **Pemisahan per OS:** `_unix.go` / `_windows.go` untuk `proc`, `session` (PTY dan sinyal), `tools/image/cli.go`,
  dan pembukaan file tanpa symlink (`tools/image/engine.go`, `server/tools_image.go`, `pipeline/review.go`).
  - Di Windows, file dibuka setelah `Lstat` menolak symlink dan reparse point.
  - Jaga-jaga FIFO tidak dipakai di Windows.
- **`node_modules` Remotion:** di Windows berupa directory junction, bukan symlink.
- **`app.EnsureCommandLink`:**
  - Unix tetap memakai symlink.
  - Di Windows, kalau ada `bin\openace.exe` di samping exe aplikasi (atau di resources MyGo), foldernya dipakai
    langsung sebagai PathDir dan `OPENACE_BIN`.
  - Di luar aplikasi (`openace serve` dari `openace.exe` konsol), folder exe itu sendiri yang dipakai.
- **`desktop.WantsCLI`:** nama `openace.exe` (huruf apa pun) dihitung sebagai `openace`.
- **`pathFirst`:** di Windows mencari kunci PATH tanpa membedakan huruf besar-kecil, dan hanya menyisakan satu kunci.
- **`loginpath` Windows:** PATH sistem (`HKLM\...\Session Manager\Environment`) lalu PATH pengguna (`HKCU\Environment`),
  dengan `REG_EXPAND_SZ` diperluas. Entri dari PATH proses yang belum ada ikut disimpan di belakang. Kalau registry
  gagal dibaca, PATH dibiarkan.
- **`nodeinst`:** tambah `win-x64.zip`, juga untuk Windows arm64 (jalan lewat emulasi x64 Windows 11), karena Remotion
  hanya punya compositor `win32-x64-msvc`. Node arm64 asli tidak dipakai.
- **Aplikasi (`cmd/openace-app`):** server dihentikan di `OnQuit`, sehingga juga jalan saat logout Windows. `Stop`
  setelah `Run` tetap ada dan aman dipanggil dua kali. Komentar di `session_other.go` dibetulkan.
- **Hook:**
  - Claude Code di Windows tetap memakai hook (dijalankan lewat Git Bash).
  - Codex, Antigravity, dan OpenCode di Windows tidak mendapat hook atau notify. Statusnya dibaca dari layar, seperti
    fallback Antigravity sekarang.
  - Onboarding Windows memeriksa Git for Windows (`git.exe` di PATH, atau `CLAUDE_CODE_GIT_BASH_PATH` yang menunjuk ke
    file yang ada) saat Claude Code ada. `bash.exe` tidak dihitung, karena bisa jadi peluncur WSL di `System32`.
- **Agent `.cmd`/`.bat`** (shim npm) dijalankan lewat `cmd.exe /d /e:on /v:off /s /c` di ConPTY.
- **Build:**
  - `make app-windows`:
    1. build web;
    2. `GOOS=windows go build` `cmd/openace` ke `cmd/openace-app/resources/windows-<arch>/bin/openace.exe` untuk
       amd64 dan arm64;
    3. `go tool mygo build -platform windows/amd64,windows/arm64`.
  - Folder resources hasil build masuk `.gitignore` lewat `cmd/openace-app/resources/.gitignore`, supaya
    `.gitignore` root milik pemilik tidak disentuh.
- **Tes:**
  - Tes yang butuh `sh`, sinyal, FIFO, atau symlink diberi build tag atau `t.Skip` di Windows.
  - Tes baru untuk ConPTY, Job Object, junction, registry PATH, dan `pathFirst` (`Path`).
  - Workflow `.github/workflows/test.yml` menjalankan `go test ./...` di `windows-latest` dan `macos-latest`.

## Diserahkan ke builder

Detail API Win32, nama file, dan susunan tes, selama perilakunya sama dengan versi Unix.
