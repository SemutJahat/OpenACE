# OpenACE

*Open Agentic Creator Environment.* Aplikasi web lokal yang menjalankan agent CLI (Claude Code, Codex, Antigravity CLI, OpenCode) sebagai satu kru untuk membuat konten pendek 9:16. Rancangan lengkap ada di [`docs/superpowers/specs/2026-11-21-openace-design.md`](docs/superpowers/specs/2026-11-21-openace-design.md).

Status: **Plan 2 (produksi dan kanban)**. Di atas fondasi Plan 1 (server, penyimpanan, sesi agent di PTY, terminal live di web), sekarang ada produksi, papan kanban, katalog sembilan peran, mesin pipeline yang menjalankan tugas, dan perintah `openace report|ask|artifact|task` untuk agent. Baru satu template yang bisa dipakai: Riset & Naskah. Render, Cloner, Reviewer, dan ekspor belum ada.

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
| `openace version` | Menampilkan versi. |

Empat perintah agent di atas (`report`, `ask`, `artifact`, `task`) hanya jalan di dalam sesi tugas (lewat variabel `OPENACE_SESSION`, `OPENACE_TOKEN`, `OPENACE_TASK`, `OPENACE_SOCKET`, `OPENACE_BIN` yang diisi OpenACE). Berbeda dengan `openace hook`, perintah ini boleh gagal. Exit code: 0 sukses, 1 ditolak atau gagal (pesan ke stderr), 2 salah pakai.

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
| Judul dan brief | Brief ditulis ke `brief.md` di folder produksi. |
| Template | Sekarang hanya **Riset & Naskah**: Researcher, lalu Scriptwriter setelah Researcher selesai. |
| Bahasa | Default `id`. |
| Platform | YouTube Shorts, Instagram, Facebook, TikTok. |
| Profil per peran | Satu dropdown profil agent untuk tiap peran di template (default profil pertama). Pemetaan peran ke profil ini disimpan per produksi. |

Setelah dibuat, papan produksi itu langsung terbuka dan tugas yang siap langsung antre. Sembilan peran (Researcher, Cloner, Scriptwriter, Designer, Narrator, Composer, Publisher, Reviewer, Director) sudah ada di katalog, tetapi template lain baru ditambahkan oleh plan yang membawa alatnya.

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
- **Riwayat:** urutan kejadian tugas.
- **Hentikan** (selagi berjalan) dan **Ulangi** (dengan pilihan profil lain). Hentikan langsung mengirim SIGTERM, lalu SIGKILL kalau sesi belum keluar setelah 3 detik; kartunya masuk Gagal dengan catatan `dihentikan pemilik`. Riwayat Ulangi menyebut nama profil hanya kalau profilnya diganti.

### Aturan mesin

- **Selesai ditentukan OpenACE, bukan agent.** Laporan `done` dihitung selesai hanya kalau semua pola output wajib peran itu cocok minimal satu file di folder produksi (Researcher: `research/research.md`; Scriptwriter: `script/script.md` dan `script/storyboard.json`). Kalau ada yang kurang, kartu masuk Butuh kamu dengan catatan `artefak wajib belum ada: <pola>`. Laporan `failed` membuat kartu Gagal; `partly`, `nothing`, `blocked`, `refused` membuat kartu Butuh kamu.
- **Lupa lapor.** Kalau giliran agent selesai dan 30 detik berlalu tanpa laporan, kartu masuk Butuh kamu (`giliran selesai tanpa laporan`). Kalau sesinya keluar tanpa laporan, kartu Gagal (`sesi berakhir tanpa laporan`).
- **Paling banyak 3 agent berjalan bersamaan** (di semua produksi). Sisanya antre.
- **Tidak ada retry otomatis.** Mengulang selalu lewat tombol Ulangi.
- **Ulangi** mengembalikan tugas itu ke Antre (percobaan bertambah, laporan dikosongkan). Semua tugas sesudahnya di alur kembali ke Backlog dan sesi mereka yang hidup dihentikan, jadi Scriptwriter jalan lagi setelah Researcher diulang. Boleh dari Butuh kamu, Gagal, maupun Selesai.
- Setelah laporan `done` (diterima) atau `failed`, sesi tugas dihentikan 3 detik kemudian (supaya `openace report` sempat dapat balasan) untuk membebaskan slot. Sesi di Butuh kamu dibiarkan hidup supaya kamu bisa mengetik. Ulangi menghentikan sesi lama dan sesi hilir yang hidup saat itu juga.
- **Kartu Butuh kamu tetap di sana** sampai agent melapor (laporan dari Butuh kamu tetap diterima) atau kamu menekan Ulangi. Menjawab lewat kotak jawaban mengembalikannya ke Dikerjakan.
- **Server mati saat produksi jalan:** setelah dinyalakan lagi, tugas yang sesinya hilang masuk Butuh kamu (`sesi hilang saat server mati`) dan tugas yang antre dijadwalkan lagi. Saat server berhenti, socket agent dan HTTP ditutup dulu, dan tidak ada sesi tugas baru yang dimulai; tugas yang belum sempat mulai tetap Antre untuk start berikutnya.

### Folder produksi

Tiap produksi punya folder `<OPENACE_HOME>/productions/<id>/`:

```
brief.md  CLAUDE.md  AGENTS.md
assets/ source/ research/ script/ design/ audio/ remotion/ renders/ export/
```

Semua tugas berjalan dengan folder ini sebagai folder kerja. `CLAUDE.md` dan `AGENTS.md` berisi aturan umum yang sama untuk semua tugas supaya tugas paralel tidak saling menimpa. Detail tugas ada di prompt awal dan bisa dibaca ulang dengan `"$OPENACE_BIN" task show`. Path artefak selalu relatif ke folder produksi; path absolut, `..`, dan symlink yang keluar dari folder ditolak. Log terminal sesi disimpan terpisah di `<OPENACE_HOME>/logs/<id>.log`.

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

## Perhatian: kepercayaan hook Codex

Codex hanya menjalankan hook yang sudah dipercaya. Supaya hook OpenACE jalan, **sebelum memulai sesi Codex, OpenACE menulis entri `trusted_hash` untuk perintah hook miliknya sendiri ke `$CODEX_HOME/config.toml` kalau `CODEX_HOME` diisi, selain itu ke `~/.codex/config.toml`.** Ini mengubah file konfigurasi Codex milikmu. Entri hanya mencakup perintah hook OpenACE, tetapi periksa file itu kalau ingin tahu persisnya.

## Spike Remotion

Folder [`spikes/remotion`](spikes/remotion) membuktikan bahwa Remotion 4.x bisa merender MP4 1080x1920 tanpa ffmpeg sistem (Remotion membawa ffmpeg sendiri) dan mengunduh Chrome Headless Shell otomatis saat render pertama (sekitar 140 MB). Hasil dan kendalanya ada di [`spikes/remotion/FINDINGS.md`](spikes/remotion/FINDINGS.md). Spike ini bukan bagian dari binary `openace`.

**Lisensi Remotion:** gratis untuk individu dan perusahaan sampai 3 karyawan. Perusahaan yang lebih besar perlu lisensi perusahaan. Baca syarat lengkapnya di <https://www.remotion.dev/license>.

## Sisa pekerjaan

- Preset OpenCode ada, tetapi tidak dipakai dan tidak diuji.
- Linux belum diuji untuk Remotion (unduhan Chrome Headless Shell, dependensi sistem, binary compositor).
- Plan 3 sampai 7 menyusul: alat, skill, team, dan aset untuk peran; render; Cloner; Reviewer dan Director; ekspor dan unggah YouTube. Urutannya ada di §7 dokumen rancangan.
- Baru template Riset & Naskah yang ada. Template lain menunggu alat dari plan berikutnya.
- Panggilan alat yang lama dan diam (sekitar 45 detik atau lebih tanpa output: 15 detik sampai sesi dianggap selesai giliran, lalu 30 detik tanpa laporan) bisa membuat kartu masuk Butuh kamu (`giliran selesai tanpa laporan`). Kartu tetap di Butuh kamu, tetapi kalau agent lalu melapor, laporan itu tetap menyelesaikan kartunya.
- Tidak ada retry otomatis dan batas paralel (3) belum bisa diubah dari UI.

## Atribusi

Preset agent dan definisi hook diadaptasi dari enowX (lisensi MIT). Teks lisensinya ada di [`third_party/enowx/LICENSE`](third_party/enowx/LICENSE).
