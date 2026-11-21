# OpenACE

*Open Agentic Creator Environment.* Aplikasi web lokal yang menjalankan agent CLI (Claude Code, Codex, Antigravity CLI, OpenCode) sebagai satu kru untuk membuat konten pendek 9:16. Rancangan lengkap ada di [`docs/superpowers/specs/2026-11-21-openace-design.md`](docs/superpowers/specs/2026-11-21-openace-design.md).

Status: **Plan 1 (fondasi)**. Yang ada baru intinya, yaitu server, penyimpanan, sesi agent di PTY, dan terminal live di web. Peran, kanban, dan render belum ada.

## Yang dibuat sekarang

Satu binary Go bernama `openace`:

| Perintah | Fungsi |
|---|---|
| `openace serve` | Menjalankan HTTP API, WebSocket terminal, Unix socket untuk hook, dan UI React yang ditanam di binary, di `http://127.0.0.1:7878`. Alamat bisa diganti dengan `--addr host:port`; hanya loopback (127.0.0.1, ::1, localhost) yang diterima. |
| `openace hook` | Dipanggil oleh hook milik agent untuk melapor status ke server. |
| `openace version` | Menampilkan versi. |

Agent yang didukung di Plan 1:

| Agent | Perintah |
|---|---|
| Claude Code | `claude` |
| Codex | `codex` |
| Antigravity CLI (CLI resmi Google) | `agy` |
| OpenCode | `opencode` |

Tiap agent berjalan di PTY dan statusnya tampil langsung: `starting`, `working`, `waiting`, `done`, `idle`, `exited`. Sesi yang masih berjalan saat server mati akan tampil `exited` setelah server dinyalakan lagi.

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

Hanya folder sesi buatan OpenACE yang dipercaya, yaitu saat kamu tidak mengisi folder. **Folder yang kamu pilih sendiri tidak pernah dipercaya otomatis**, jadi project-mu tetap memunculkan prompt bawaan agent. Penulisan juga hanya terjadi saat agent itu dipakai: sesi Claude Code hanya menyentuh file Claude Code, dan sesi Antigravity CLI hanya menyentuh file Antigravity CLI. Kalau penulisan gagal, sesi tetap dimulai dan prompt-nya akan muncul seperti biasa.

## Hasil verifikasi E2E

Diuji langsung di browser (Claude Code 2.1.330, Codex CLI 0.171.0, Antigravity CLI 1.5.13):

- Hook working lalu done jalan untuk Claude Code, Codex, dan Antigravity CLI.
- `.agents/hooks.json` yang sudah ada di folder digabung, bukan ditimpa: entri milik project tetap ada.
- Tombol Hentikan, agent keluar sendiri, backlog terminal setelah reload, error agent belum terpasang, restart server (normal dan kill -9), dan penolakan Host asing juga sudah dicoba.

## Perhatian: kepercayaan hook Codex

Codex hanya menjalankan hook yang sudah dipercaya. Supaya hook OpenACE jalan, **sebelum memulai sesi Codex, OpenACE menulis entri `trusted_hash` untuk perintah hook miliknya sendiri ke `$CODEX_HOME/config.toml` kalau `CODEX_HOME` diisi, selain itu ke `~/.codex/config.toml`.** Ini mengubah file konfigurasi Codex milikmu. Entri hanya mencakup perintah hook OpenACE, tetapi periksa file itu kalau ingin tahu persisnya.

## Spike Remotion

Folder [`spikes/remotion`](spikes/remotion) membuktikan bahwa Remotion 4.x bisa merender MP4 1080x1920 tanpa ffmpeg sistem (Remotion membawa ffmpeg sendiri) dan mengunduh Chrome Headless Shell otomatis saat render pertama (sekitar 140 MB). Hasil dan kendalanya ada di [`spikes/remotion/FINDINGS.md`](spikes/remotion/FINDINGS.md). Spike ini bukan bagian dari binary `openace`.

**Lisensi Remotion:** gratis untuk individu dan perusahaan sampai 3 karyawan. Perusahaan yang lebih besar perlu lisensi perusahaan. Baca syarat lengkapnya di <https://www.remotion.dev/license>.

## Sisa pekerjaan

- Preset OpenCode ada, tetapi tidak dipakai dan tidak diuji.
- Linux belum diuji untuk Remotion (unduhan Chrome Headless Shell, dependensi sistem, binary compositor).
- Plan 2 sampai 7 menyusul: peran, skill, team, dan aset; kanban dan mesin pipeline; render; Cloner; Reviewer dan Director; ekspor dan unggah YouTube. Urutannya ada di §7 dokumen rancangan.

## Atribusi

Preset agent dan definisi hook diadaptasi dari enowX (lisensi MIT). Teks lisensinya ada di [`third_party/enowx/LICENSE`](third_party/enowx/LICENSE).
