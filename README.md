# OpenACE

*Open Agentic Creator Environment.* Aplikasi web lokal yang menjalankan agent CLI (Claude Code, Codex, Antigravity CLI, OpenCode) sebagai satu kru untuk membuat konten pendek 9:16. Rancangan lengkap ada di [`docs/superpowers/specs/2026-11-21-openace-design.md`](docs/superpowers/specs/2026-11-21-openace-design.md).

Status: **Plan 1 (fondasi)**. Yang ada baru intinya, yaitu server, penyimpanan, sesi agent di PTY, dan terminal live di web. Peran, kanban, dan render belum ada.

## Yang dibuat sekarang

Satu binary Go bernama `openace`:

| Perintah | Fungsi |
|---|---|
| `openace serve` | Menjalankan HTTP API, WebSocket terminal, Unix socket untuk hook, dan UI React yang ditanam di binary, di `http://127.0.0.1:7878`. |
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

Untuk pengembangan UI:

```sh
make dev          # server dev Vite; /api diteruskan ke 127.0.0.1:7878
```

`make dev` mengharapkan `openace serve` sudah jalan di port itu. Target Makefile ini ditambahkan di task terpisah pada plan yang sama; kalau belum ada di cabangmu, pakai `npm run build` di `web/` lalu `go build ./cmd/openace`.

### Lokasi data

Semua data (database, sesi, konfigurasi) disimpan di `~/.openace`. Ubah dengan variabel lingkungan `OPENACE_HOME`. Untuk mencoba tanpa menyentuh data asli:

```sh
OPENACE_HOME=$(mktemp -d) ./openace serve
```

## Perhatian: kepercayaan hook Codex

Codex hanya menjalankan hook yang sudah dipercaya. Supaya hook OpenACE jalan, **sebelum memulai sesi Codex, OpenACE menulis entri `trusted_hash` untuk perintah hook miliknya sendiri ke `~/.codex/config.toml`.** Ini mengubah file konfigurasi Codex milikmu. Entri hanya mencakup perintah hook OpenACE, tetapi periksa file itu kalau ingin tahu persisnya.

## Spike Remotion

Folder [`spikes/remotion`](spikes/remotion) membuktikan bahwa Remotion 4.x bisa merender MP4 1080x1920 tanpa ffmpeg sistem (Remotion membawa ffmpeg sendiri) dan mengunduh Chrome Headless Shell otomatis saat render pertama (sekitar 140 MB). Hasil dan kendalanya ada di [`spikes/remotion/FINDINGS.md`](spikes/remotion/FINDINGS.md). Spike ini bukan bagian dari binary `openace`.

**Lisensi Remotion:** gratis untuk individu dan perusahaan sampai 3 karyawan. Perusahaan yang lebih besar perlu lisensi perusahaan. Baca syarat lengkapnya di <https://www.remotion.dev/license>.

## Sisa pekerjaan

- **Antigravity CLI (`agy`) belum terverifikasi ujung ke ujung.** Tidak terpasang di mesin pengembangan, jadi hook dan preset-nya belum dicoba dengan agent asli. Tanpa agy, yang diharapkan: pesan error `agy tidak ditemukan di PATH` dan tidak ada sesi baru.
- Linux belum diuji untuk Remotion (unduhan Chrome Headless Shell, dependensi sistem, binary compositor).
- Plan 2 sampai 7 menyusul: peran, skill, team, dan aset; kanban dan mesin pipeline; render; Cloner; Reviewer dan Director; ekspor dan unggah YouTube. Urutannya ada di §7 dokumen rancangan.

## Atribusi

Preset agent dan definisi hook diadaptasi dari enowX (lisensi MIT). Teks lisensinya ada di [`third_party/enowx/LICENSE`](third_party/enowx/LICENSE).
