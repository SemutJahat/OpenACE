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

Ada dua prompt yang tidak dijawab OpenACE untukmu:

- **Mode "Bypass Permissions" (Claude Code).** Preset Claude Code memakai `--dangerously-skip-permissions`, jadi Claude Code meminta persetujuan sekali. Kamu sendiri yang harus menerimanya satu kali, misalnya dengan menjalankan `claude --dangerously-skip-permissions` di terminal lalu menyetujuinya. OpenACE tidak pernah menerimanya atas namamu.
- **Kepercayaan folder kerja (workspace trust; Claude Code dan Antigravity CLI).** Setiap folder sesi baru memunculkan prompt ini. Selama prompt itu tampil, lencana sesi tetap `idle`. Di Antigravity CLI, hook baru aktif setelah folder dipercaya, jadi giliran pertama di folder baru selesai tanpa lencana `done`. Giliran berikutnya, atau sesi baru di folder yang sudah dipercaya, berjalan normal. Ini keterbatasan Plan 1 yang sudah diketahui.

## Hasil verifikasi E2E

Diuji langsung di browser (Claude Code 2.1.330, Codex CLI 0.171.0, Antigravity CLI 1.5.13):

- Hook working lalu done jalan untuk Claude Code, Codex, dan Antigravity CLI (Antigravity: setelah folder dipercaya).
- `.agents/hooks.json` yang sudah ada di folder digabung, bukan ditimpa: entri milik project tetap ada.
- Tombol Hentikan, agent keluar sendiri, backlog terminal setelah reload, error agent belum terpasang, restart server (normal dan kill -9), dan penolakan Host asing juga sudah dicoba.
- OpenCode belum diuji karena belum terpasang.

## Perhatian: kepercayaan hook Codex

Codex hanya menjalankan hook yang sudah dipercaya. Supaya hook OpenACE jalan, **sebelum memulai sesi Codex, OpenACE menulis entri `trusted_hash` untuk perintah hook miliknya sendiri ke `$CODEX_HOME/config.toml` kalau `CODEX_HOME` diisi, selain itu ke `~/.codex/config.toml`.** Ini mengubah file konfigurasi Codex milikmu. Entri hanya mencakup perintah hook OpenACE, tetapi periksa file itu kalau ingin tahu persisnya.

## Spike Remotion

Folder [`spikes/remotion`](spikes/remotion) membuktikan bahwa Remotion 4.x bisa merender MP4 1080x1920 tanpa ffmpeg sistem (Remotion membawa ffmpeg sendiri) dan mengunduh Chrome Headless Shell otomatis saat render pertama (sekitar 140 MB). Hasil dan kendalanya ada di [`spikes/remotion/FINDINGS.md`](spikes/remotion/FINDINGS.md). Spike ini bukan bagian dari binary `openace`.

**Lisensi Remotion:** gratis untuk individu dan perusahaan sampai 3 karyawan. Perusahaan yang lebih besar perlu lisensi perusahaan. Baca syarat lengkapnya di <https://www.remotion.dev/license>.

## Sisa pekerjaan

- **Prompt workspace trust di setiap folder sesi baru** (Claude Code dan Antigravity CLI). Perlu diselesaikan sebelum Plan 2, misalnya dengan memercayai folder sesi atas izin pemilik, dan menampilkan lencana `waiting` selama prompt tampil.
- **OpenCode belum terverifikasi ujung ke ujung.**
- Linux belum diuji untuk Remotion (unduhan Chrome Headless Shell, dependensi sistem, binary compositor).
- Plan 2 sampai 7 menyusul: peran, skill, team, dan aset; kanban dan mesin pipeline; render; Cloner; Reviewer dan Director; ekspor dan unggah YouTube. Urutannya ada di §7 dokumen rancangan.

## Atribusi

Preset agent dan definisi hook diadaptasi dari enowX (lisensi MIT). Teks lisensinya ada di [`third_party/enowx/LICENSE`](third_party/enowx/LICENSE).
