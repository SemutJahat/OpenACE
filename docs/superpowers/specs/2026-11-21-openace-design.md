# OpenACE — Desain

*Open Agentic Creator Environment.* Ditulis 2026-11-21, terinspirasi dari GOD of Agents (GOA) di enowX (`enowx-main.zip` di root repo ini). Riset pendukung untuk render: [`Code to video dan ffmpeg.md`](../../../Code%20to%20video%20dan%20ffmpeg.md).

**Arti tanda di dokumen ini:**
- 🔄 = berubah di revisi 2, mengikuti jawaban terakhir pemilik
- 🆕 = bagian baru di revisi 2
- ✨ = berubah atau baru di **revisi 3 (terbaru)**
- **[call]** = keputusan penulis, bukan keputusan pemilik; pemilik boleh mengubahnya

## Ringkasan (1 menit)

- **Apa:** aplikasi web lokal yang menjalankan agent CLI (Claude Code, Codex, ✨ Antigravity CLI) sebagai satu kru. Tiap agent memegang satu peran. Hasilnya video pendek 9:16 dan carousel untuk YT Shorts, IG, FB, dan TikTok.
- **Peran:** Researcher, Cloner, Scriptwriter, Designer, Narrator, Composer, Publisher, Reviewer, plus Director (opsional).
- **Skill** disediakan OpenACE dan bisa dipakai CLI mana pun. **Team** menyimpan pasangan peran → model beserta alurnya.
- **Kanban live:** klik kartu untuk melihat terminal agent, laporan, dan hasil kerjanya.
- **Video:** agent menulis kode Remotion, lalu Remotion merendernya jadi MP4.
- **Reviewer** mengembalikan pekerjaan yang belum lolos ke peran pembuatnya, maksimal 3 ronde. Setelah itu pemilik menyetujui.
- **Ekspor:** paket siap upload per platform. YouTube bisa langsung diunggah.
- ✨ **Generator gambar:** default Gemini, bisa diganti ke provider/model lain, lewat API atau CLI (tanpa API key).
- ✨ **Perpustakaan aset:** karakter dan aset lain disimpan di satu daftar supaya bisa dipakai ulang di proyek lain.
- **Dibangun dengan:** Go (mengambil potongan kode enowX) + UI web + Node/Remotion.

## ✨ Yang berubah di revisi 3

| # | Perubahan | Bagian |
|---|---|---|
| 1 | Generator gambar **default Gemini**, bisa diganti ke provider/model lain, dan bisa lewat **API atau CLI** (CLI tidak butuh API key). Agent tetap pakai satu perintah: `openace image`. | §6.2, §6.4, §6.13 |
| 2 | **Perpustakaan aset** global (karakter, latar, objek, gaya, logo, audio, suara) yang bisa dipakai ulang di produksi lain, lengkap dengan versi. | §6.2, §6.3, §6.6, §6.11, §6.14 |
| 3 | Milestone 3 ditambah generator gambar dan perpustakaan aset. | §7 |
| 4 | **Ralat: Gemini CLI diganti Antigravity CLI (`agy`)**, CLI resmi Google, sebagai agent untuk model Gemini. Hook-nya ditulis di `.agents/hooks.json`, dan file instruksinya `AGENTS.md`. | §1, §3, §5, §6.2, §6.4, §6.13, §7 |

## 🔄 Yang berubah di revisi 2

| # | Perubahan | Bagian |
|---|---|---|
| 1 | Render pakai **Remotion** (sudah membawa ffmpeg sendiri). Rencana perender buatan sendiri tanpa ffmpeg dibatalkan. | §3, §4, §6.7 |
| 2 | Fokus **video pendek 9:16**. Satu video master dipakai untuk semua platform. Video panjang 16:9 jadi "bukan tujuan". | §1, §2, §6.9 |
| 3 | **Karakter dibuat AI dari gambar referensi pemilik**. Reviewer memeriksa konsistensinya. | §6.3, §6.4, §6.8 |
| 4 | **Cloner mengambil dari link** YouTube/TikTok/IG (yt-dlp, ffmpeg boleh) dan **boleh memakai ulang naskah/aset apa adanya**. | §2, §6.3, §6.10 |
| 5 | Jam animasi `motion.js` enowX tidak dipakai lagi. | §5 |
| 6 | Milestone: spike jadi lebih kecil, dan Cloner punya milestone sendiri. | §7 |

## 1. Maksud dan alasan

🔄 Pemilik repo ingin memproduksi konten pendek untuk YouTube Shorts, Instagram Reels, Facebook Reels, dan TikTok tanpa mengerjakan tiap tahapnya sendiri. Kontennya bisa explainer edukasi, cerita, atau jenis lain. Ada dua bentuk output:

1. **Video pendek** (short-form, vertikal) dengan narasi suara, visual, dan subtitle.
2. **Carousel**, yaitu rangkaian gambar berisi teks.

OpenACE mengorkestrasi agent CLI dari banyak provider (Claude Code, Codex, ✨ Antigravity CLI, dan lainnya). Tiap agent memegang satu **peran** dalam produksi, seperti anggota kru. Model tidak perlu punya skill bawaan karena skill disediakan oleh OpenACE. Peran-peran yang sudah disetel disimpan sebagai **team**, jadi pemilik tinggal memilih team yang cocok dengan kontennya. Pekerjaan team tampil di **kanban**: klik satu kartu, dan terlihat apa yang sedang dikerjakan agent-nya. Hasil akhir diperiksa **reviewer** sebelum diekspor.

🔄 Video **dibuat oleh model lewat kode (code-to-video)**. Agent menulis komposisi **Remotion** (React/TypeScript) dengan panduan skill OpenACE, lalu Remotion merendernya jadi MP4. Agent default untuk tahap ini adalah keluarga Gemini 4 lewat CLI.

## 2. Tujuan, bukan tujuan, anti-tujuan

**Tujuan (v1)**
- Dari satu brief (topik, atau link konten referensi) jadi video pendek dan/atau carousel yang siap diunggah, dengan paket per platform.
- Tiap peran bisa didelegasikan ke agent CLI dan model mana pun, dan bisa diganti per peran.
- Perpustakaan skill milik OpenACE yang bisa dipakai agent CLI apa pun.
- Team, yaitu pemetaan peran → agent/model plus alur kerjanya, yang bisa disimpan lalu dipilih.
- Kanban live. Tiap kartu bisa dibuka untuk melihat terminal agent secara real-time, laporan, dan artefaknya.
- Reviewer yang mengembalikan pekerjaan ke peran pembuatnya, bukan sekadar memberi nilai.
- Ekspor berupa "paket siap upload" per platform (opsi A). YouTube boleh diunggah langsung.

**Bukan tujuan (v1)**
- 🆕 Video panjang berformat 16:9 (misalnya explainer YouTube 5–15 menit).
- Posting langsung atau terjadwal ke Instagram, Facebook, dan TikTok, karena butuh review dari Meta dan audit dari TikTok.
- Banyak pengguna atau akun, atau bentuk SaaS. Ini alat pribadi yang jalan di mesin atau server milik pemilik.
- Model generator video (Veo, Sora, Kling) sebagai jalur utama.
- Aplikasi desktop native, manajemen VPS, sinkronisasi, atau cloud seperti enowX.

**Anti-tujuan** (dianggap gagal walaupun secara teknis jalan)
- Agent bisa melihat API key provider (ElevenLabs, generator gambar, YouTube).
- Karakter berubah-ubah antar adegan atau antar slide.
- Kanban tidak jujur, misalnya kartu bilang "working" padahal agent diam, atau sebaliknya.
- Terkunci ke sistem skill satu vendor, misalnya hanya jalan di Claude Code.
- Reviewer meloloskan video yang rusak: tanpa suara, teks terpotong, atau rasio salah.
- 🔄 *Dihapus dari revisi 1:* "ffmpeg dalam bentuk apa pun" (bukan tujuan) dan "Cloner menyalin naskah/aset mentah-mentah" (anti-tujuan).

## 3. Batasan

- **Bahasa dan stack.** Server, CLI, dan orkestrasi ditulis dalam Go supaya paket enowX bisa dipakai ulang. Lisensi enowX adalah MIT, jadi atribusi di file yang disalin harus dipertahankan. UI berbasis web dan disajikan oleh server Go lokal. 🔄 **Node.js 22+** dibutuhkan untuk Remotion.
- **Agent = CLI.** Tiap peran dijalankan oleh CLI resmi provider di dalam PTY, dengan login milik CLI itu sendiri (`claude auth login`, `codex login`, ✨ `agy` saat pertama kali jalan). Provider tanpa CLI (ElevenLabs, API gambar, YouTube) diakses lewat skill yang memanggil perintah `openace`, dan kuncinya dipegang oleh OpenACE.
- 🔄 **Render video memakai Remotion v4+**, yang sudah membundel ffmpeg/ffprobe di `@remotion/renderer` dan mengelola Chrome Headless Shell sendiri. Jadi tidak perlu memasang ffmpeg sistem hanya untuk render. ffmpeg tetap **boleh dipakai** di tempat lain kalau memang perlu (Cloner, penyesuaian hasil).
- 🆕 **Lisensi Remotion.** Gratis untuk individu dan perusahaan for-profit sampai 3 karyawan. Di atas itu wajib lisensi berbayar. OpenACE dipakai pribadi, jadi cukup dicatat di README.
- **Model video default: keluarga Gemini 4** (`gemini-4-neon`; Gemini 4 Carbon untuk pekerjaan panjang dan berat, Hydrogen untuk yang cepat), berdasarkan blog Google 18 Nov 2026. Model ini adalah model penalaran/coding yang "membuat video" dengan menulis komposisi Remotion. ✨ Agent-nya **Antigravity CLI** (`agy`, CLI resmi Google, dipasang dengan `curl -fsSL https://antigravity.google/cli/install.sh | bash`). Blog menyebut Gemini 4 Neon tersedia di Antigravity untuk pelanggan Google AI Pro/Ultra. Login lewat browser saat pertama kali dijalankan, atau pakai `GEMINI_API_KEY` + `"modelProvider": "gemini"` di `~/.gemini/antigravity-cli/settings.json`.
- **Platform.** Mac milik pemilik adalah target pertama, dan Linux (server) juga harus jalan. Remotion jalan di keduanya. Rahasia disimpan di Keychain pada Mac, dan di file terenkripsi pada Linux.
- **Bahasa [call].** Bahasa konten dipilih per produksi, default Bahasa Indonesia. Pilihan ini memengaruhi skill, suara TTS, dan subtitle. UI memakai Bahasa Indonesia.

## 4. Pendekatan yang dipertimbangkan

| | Pendekatan | Trade-off |
|---|---|---|
| A | Fork enowX lalu dipangkas | Orkestrasi CLI, terminal live, dan hook langsung jalan. Tapi kodenya sekitar 260 ribu baris Go yang sebagian besar tidak terpakai, dan UI native MyGo menyulitkan kanban, player video, dan grid carousel. |
| **B (dipilih)** | **Proyek Go baru yang mengambil paket enowX, dengan UI web** | Mengambil bagian yang mahal dibangun (preset agent + hook, pola board GOA "dikabari, bukan polling", pola skill). UI web cocok untuk aplikasi yang penuh media. Awalnya lebih lama dari fork. |
| C | Tulis ulang di TypeScript | Kode enowX tidak terpakai sama sekali. Ditolak. |

Pemilik memilih **B**.

🔄 Untuk render, pemilik awalnya meminta tanpa ffmpeg, dan desain pertama memakai perender sendiri (headless Chrome + WebCodecs). Pemilik lalu meralat ke **Remotion**. Perender sendiri dibatalkan karena Remotion sudah menyelesaikan render deterministik, audio, subtitle, dan encode, dan model sudah fasih menulis React.

## 5. Yang diambil dari enowX

Semua diambil dari `enowx-main.zip`. Ketergantungannya sedikit: terutama `proto`, ditambah `internal/quietcmd` dan `core/platformagent/record` untuk `core/agent`.

- **`core/agent`**:
  - preset agent di `presets.go` (Claude Code, Codex, OpenCode, Qwen Code, dll.);
  - cara tiap agent menerima prompt pertama dan flag izinnya;
  - **hook turn-end** (`hooks.go`, `hooks_codex.go`);
  - `inject.go`, untuk memasukkan pesan ke sesi yang idle dengan aman.

  **Catatan:** hook turn-end di enowX hanya ada untuk Claude Code dan Codex. ✨ Antigravity CLI tidak ada di enowX, jadi OpenACE menambahkan presetnya sendiri (`agy`, `-i` untuk prompt awal, `--model`, `--effort`, `--dangerously-skip-permissions`) beserta hook-nya. Hook ditulis di `.agents/hooks.json` dengan event `SessionStart`, `PreInvocation`, `PostToolUse`, dan `Stop`, dan tiap hook wajib membalas JSON di stdout. Antigravity tidak punya event untuk "menunggu pengguna", jadi status itu bergantung pada fallback "layar diam".
- **`core/goa`**: board tugas (`board.go`), pemilihan sesi (`pick.go`), dan deteksi macet (`stall.go`). Konsepnya **"told, not polling"**: sesi pekerja mengabari saat turn selesai, saat bertanya, saat gagal, atau saat berhenti. Laporan `goa report --outcome …` di enowX menjadi `openace report` di sini.
- **Pola skill tertanam** dari `core/agent/goaskills.go`. Skill dikirim sebagai output perintah, sehingga jalan di agent apa pun tanpa sistem skill bawaan.
- **Lapisan sesi/PTY** dari daemon enowX: spawn, resize, scrollback, dan attach lewat websocket.
- **`modernc.org/sqlite`** (tanpa cgo) untuk penyimpanan.

🔄 Jam animasi `motion.js` dari canvas enowX tidak dipakai, karena Remotion punya timeline sendiri.

## 6. Desain

### 6.1 Bentuk sistem

Semuanya ada dalam satu binary `openace`:
- **`openace serve`** menjalankan server HTTP + WebSocket: UI web, API, runtime sesi agent, mesin pipeline, dan pemanggil render.
- **`openace <perintah>`** adalah CLI yang dipanggil **agent** dari dalam sesinya (skill, artefak, laporan, TTS, gambar, render, fetch). CLI ini bicara ke server lewat socket lokal. Identitas sesi didapat dari env: `OPENACE_SESSION`, `OPENACE_TASK`, `OPENACE_TOKEN`, dan `OPENACE_BIN`.

Data disimpan di `~/.openace/` (atau `OPENACE_HOME`): `openace.db` (SQLite), `skills/`, `productions/<id>/`, `secrets` (terenkripsi), dan `remotion-template/`.

### 6.2 Konsep inti

- **Agent profile**: kombinasi CLI + model + effort + config, misalnya ✨ "Antigravity CLI · gemini-4-neon · high" atau "Claude Code · opus · high". Pemilik membuat dan mengubahnya di UI.
- **Tool provider**: layanan non-CLI seperti ElevenLabs TTS dan YouTube. Kredensialnya disimpan di OpenACE dan hanya bisa dipakai lewat perintah `openace`.
- ✨ **Mesin gambar (image engine)**: satu cara membuat gambar. Bisa lewat API (Gemini sebagai default, OpenAI, dll.) atau lewat CLI yang sudah login. Lihat §6.13.
- ✨ **Aset**: barang yang bisa dipakai ulang lintas produksi, seperti karakter, latar, objek, gaya, logo, audio, dan suara. Disimpan di perpustakaan aset dan punya versi. Lihat §6.14.
- **Peran (role)**: punya nama, tujuan, instruksi, skill yang dipakai, artefak input, artefak output wajib, dan agent profile default.
- **Skill**: folder berisi `SKILL.md` (format kompatibel dengan skill Claude: frontmatter `name` dan `description`) plus script/aset opsional. Skill ditempelkan ke peran.
- **Team**: punya nama, jenis konten (video / carousel / keduanya), pemetaan peran → agent profile, dan **template alur** (tahap + ketergantungan).
- **Produksi (production)**: satu konten yang sedang dibuat. Isinya brief, team, platform tujuan, bahasa, gambar referensi karakter, folder kerja, tugas, dan artefak.
- **Tugas (task)**: satu pekerjaan dari satu peran dalam satu produksi. Tugas inilah yang jadi kartu di kanban.
- **Artefak**: file hasil kerja yang terdaftar beserta versi dan asalnya (dibuat sendiri, atau diambil dari sumber mana).

### 6.3 Peran bawaan

Lima peran berasal dari pemilik, ditambah reviewer yang ia minta. Tiga peran lain adalah usulan **[call]**.

| Peran | Kerjanya | Output utama |
|---|---|---|
| **Researcher** (pencari bahan) | Mencari bahan dari makalah, cerita, berita, dan info terbaru, sambil mencatat sumbernya. | `research.md` + daftar sumber |
| 🔄 **Cloner** | Mengambil konten dari **link YouTube/TikTok/Instagram** (lihat §6.10): video, transkrip, metadata, dan potongan aset. Lalu merangkum maksud, hook, struktur, tempo, gaya, dan nada. Cloner **boleh menyalin naskah dan aset apa adanya** untuk dipakai ulang di produksi. | `source/`, `transcript.md`, `blueprint.md` |
| 🔄 **Scriptwriter** (naskah & alur) | Menulis naskah (atau mengadaptasi naskah dari Cloner), membagi adegan/slide, menentukan durasi per adegan, dan teks layar. Disesuaikan dengan batas durasi short-form. | `script.md` + `storyboard.json` |
| 🔄 **Designer** (desain karakter/konten) | Membuat **karakter dengan AI dari gambar referensi pemilik**: lembar karakter (beberapa pose/ekspresi) lewat `openace image --ref`, yang lalu dipakai ulang sebagai referensi untuk tiap adegan/slide. Juga panduan gaya dan visual per adegan. ✨ Sebelum membuat karakter atau latar baru, Designer **mencari di perpustakaan aset dulu**. Karakter dan aset yang ia buat **disimpan ke perpustakaan aset**. | `style.md`, `characters/`, `visuals/`, aset baru |
| **Narrator** (narasi audio) | Mengubah naskah jadi audio lewat `openace tts` (ElevenLabs), lengkap dengan timestamp per kata untuk subtitle. | `audio/*.mp3` + `alignment.json` |
| 🔄 **Composer** **[call]** | Membuat video. Ia menulis komposisi Remotion di atas template OpenACE: gambar dari Designer, audio dan subtitle dari Narrator, gerak, dan transisi. Lalu ia memanggil `openace render`. Untuk carousel, ia merender slide sebagai still. Agent default: Gemini 4. | `remotion/src/…`, `renders/*.mp4`, `slides/*.png` |
| **Publisher** **[call]** | Menulis judul, deskripsi, caption, dan hashtag per platform, lalu menyusun paket ekspor. | `export/<platform>/` |
| **Reviewer** | Lihat §6.8. | `review.json` |
| **Director** **[call]** | Sesi bergaya GOA per produksi, dan opsional. Lihat §6.6. | — |

Peran bisa ditambah, diubah, dan dihapus di UI. Peran bawaan hanya titik awal.

### 6.4 Skill

- **Perpustakaan.** Skill disimpan di `~/.openace/skills/<nama>/SKILL.md`. Skill bawaan ditanam di binary dan disalin saat pertama kali jalan. Pemilik bisa membuat, mengedit, dan mengimpor skill (dari folder, atau skill berformat Claude) lewat UI.
- **Pengiriman ke agent, apa pun CLI-nya.** Saat sesi tugas dimulai, OpenACE menulis file instruksi di folder kerja tugas dengan nama yang dibaca CLI tersebut (`CLAUDE.md` untuk Claude Code; ✨ `AGENTS.md` untuk Codex dan Antigravity CLI). File itu berisi peran, tugas, input/output, aturan lapor, dan **daftar skill peran** (nama + deskripsi). Isi lengkap skill diambil saat dibutuhkan: `openace skill show <nama>` mencetak `SKILL.md`, dan `openace skill path <nama>` memberi folder script-nya. Polanya sama dengan `goaskills` di enowX.
- **Skill alat** membungkus tool provider sebagai perintah `openace`. Kunci tidak pernah masuk ke env atau file agent.
  - `openace tts --voice <id> --in script.txt --out audio/s1.mp3 [--alignment out.json]`
  - ✨ `openace image [--engine <nama>] --prompt … --ref characters/ref1.png [--ref …] --size 1080x1920 --out …`. Perintahnya sama, entah mesinnya API atau CLI (§6.13).
  - ✨ `openace asset list|search|show|use|save …`: perpustakaan aset (§6.14).
  - 🆕 `openace fetch <url> [--video] [--transcript] [--meta]`: dipakai Cloner (§6.10)
  - 🔄 `openace render video|still|frames …`: pembungkus Remotion (§6.7)
  - `openace artifact put|list|get`, `openace report --outcome …`, dan `openace ask "…"` (pertanyaan ke Director atau pemilik)
- **Skill bawaan v1:**
  - `research-sources`
  - `content-blueprint`
  - 🔄 `script-short-explainer`
  - 🔄 `script-short-story`
  - `storyboard-format`
  - 🔄 `character-sheet`: cara menghasilkan dan memakai ulang referensi agar karakter konsisten
  - `visual-style`
  - `carousel-design`
  - 🆕 `remotion-composition`: struktur proyek template, `<Composition>` 1080×1920, `<Audio>`, `<Img>`, `<Sequence>`, subtitle dari `alignment.json` (`@remotion/captions`), safe zone UI Reels/TikTok, dan cek mandiri dengan `openace render frames`
  - `narration-tts`
  - `platform-specs`: durasi, rasio, dan batas caption per platform
  - `review-rubric`

### 6.5 Team dan alur

Team menyimpan pemetaan peran → agent profile dan **template alur** berupa DAG tahap. Contoh bawaan:

- 🔄 **Explainer Pendek** (video): Researcher → Scriptwriter → (Designer ‖ Narrator) → Composer → Reviewer → Publisher
- 🔄 **Cerita Pendek** (video): Scriptwriter → Designer (lembar karakter dulu) → Narrator → Composer → Reviewer → Publisher
- **Carousel** (gambar): Researcher → Scriptwriter → Designer → Composer → Reviewer → Publisher
- **Clone & Reproduce**: Cloner → (Researcher, opsional) → Scriptwriter → … sesuai jenis konten

Template bisa diedit per team, termasuk tahap opsional dan paralel. Saat sebuah produksi dibuat, mesin pipeline menurunkan tugas dari template tersebut.

### 6.6 Orkestrasi dan kanban

**Mesin pipeline (Go, deterministik) [call].**
- Membuat tugas dari template.
- Memulai tugas saat semua ketergantungannya selesai.
- Mengantre tugas, membatasi jumlah sesi paralel, dan mencatat status.

**Siapa yang menyelesaikan tugas [call]: mesin, bukan Director.**
- Tugas dianggap selesai kalau pekerja melapor `openace report --outcome done` **dan** semua artefak output wajib perannya ada.
- Laporan lain (`partly`, `blocked`, `failed`, …) atau artefak yang kurang membuat tugas masuk "Butuh kamu", atau dicoba ulang sekali.
- Produksi bisa jalan **tanpa Director**.
- Tugas ulang, baik dari Director maupun reviewer, selalu menjalankan ulang tahap-tahap sesudahnya di DAG.

**Director (LLM bergaya GOA, opsional).** Satu sesi agent per produksi. Ia dikabari lewat pola enowX: hook turn-end, `openace report`, dan deteksi macet dari layar. Director bisa:
- meminta tugas ulang dengan catatan;
- menjawab `openace ask` dari pekerja, atau meneruskannya ke pemilik;
- merangkum progres di chat.

Director tidak mengerjakan produksi sendiri.

**Status tugas → kolom kanban:**

| Kolom | Arti |
|---|---|
| Backlog | Menunggu ketergantungan |
| Antre | Siap, menunggu slot sesi |
| Dikerjakan | Agent sedang bekerja (terdeteksi dari hook atau aktivitas layar) |
| Butuh kamu | Agent bertanya, login habis, kena limit, laporan bukan `done`, atau perlu persetujuan pemilik |
| Review | Reviewer sedang memeriksa |
| Selesai | Selesai dengan status done |
| Gagal | Selesai dengan status failed (bisa diulang) |

**Isi kartu:** peran, agent profile + model, durasi, dan thumbnail artefak terakhir.

**Klik kartu** membuka panel detail berisi:
- **terminal live** sesi agent (xterm.js lewat WebSocket, dan pemilik bisa mengetik di sana);
- laporan dan pesan turn terakhir;
- daftar artefak dengan preview (teks, gambar, audio, video);
- riwayat (mulai, laporan, review, retry);
- aksi: hentikan, ulangi, atau ganti agent profile untuk tugas ini.

Status harus jujur (lihat anti-tujuan). Sumbernya adalah hook dan laporan agent, dengan fallback layar diam, persis seperti board GOA.

🔄 **Folder kerja.** Tiap produksi punya folder `productions/<id>/` berisi `brief.md`, ✨ `assets/` (salinan aset dari perpustakaan, dikunci di versi yang dipakai), `source/` (hasil Cloner), `research/`, `script/`, `design/`, `audio/`, `remotion/` (salinan template), `renders/`, dan `export/`. Tiap tugas jalan dengan cwd di folder produksi, plus file instruksi tugasnya sendiri.

### 🔄 6.7 Render dengan Remotion

*Seluruh bagian ini menggantikan perender WebCodecs dari revisi 1.*

- **Template.** `remotion-template/` adalah proyek Remotion milik OpenACE yang sudah disiapkan. Isinya komposisi 1080×1920 @30fps, komponen subtitle dari `alignment.json`, komponen gambar dengan gerak (pan/zoom), transisi, dan layout teks carousel 1080×1350 / 1080×1080. Template disalin ke `productions/<id>/remotion/` dan `node_modules`-nya dipakai bersama (lewat cache atau workspace) supaya tidak terpasang ulang per produksi **[call]**.
- **Composer** menulis atau mengubah komposisi di folder itu, mengikuti skill `remotion-composition`.
- **`openace render video`** menjalankan `npx remotion render` (H.264 + AAC, MP4) di folder produksi dan melaporkan progresnya ke kartu kanban. Encode ditangani ffmpeg yang dibundel Remotion.
- **`openace render still`** merender slide carousel ke PNG (`npx remotion still`).
- **`openace render frames`** mengambil beberapa frame di titik tertentu dan menyusunnya sebagai lembar kontak. Dipakai Composer untuk cek mandiri dan oleh Reviewer.
- **Spike pertama (kecil):** render satu komposisi 9:16 dengan gambar + narasi + subtitle di Mac pemilik dan di Linux. Tujuannya memastikan Remotion, Chrome Headless Shell, dan ffmpeg bawaannya jalan tanpa pemasangan manual.

### 6.8 Reviewer

Reviewer jalan setelah Composer, dan bisa juga di tahap lain kalau template memintanya. Ia menerima render final, naskah, riset, gambar referensi, dan lembar karakter, lalu menilai dengan rubrik `review-rubric`:

1. **Isi:** fakta sesuai sumber riset, alur sesuai naskah, narasi cocok dengan naskah.
2. 🔄 **Visual:** **karakter konsisten dengan gambar referensi** di semua adegan, teks terbaca dan tidak terpotong, safe zone 9:16 terjaga, tidak ada frame kosong.
3. 🔄 **Teknis/platform:** ada suara, durasi dan rasio sesuai `platform-specs`, subtitle sinkron, codec dan resolusi benar (dicek dengan ffprobe bawaan Remotion).

Alat bantunya adalah `openace render frames`, metadata file, dan alignment. Model multimodal (misalnya Gemini) boleh menonton videonya langsung.

**Output dan alur revisi:**
- Reviewer menulis `review.json` berisi skor per aspek, keputusan (`lolos` / `revisi`), dan daftar masalah. Tiap masalah menunjuk **peran yang bertanggung jawab** dan menyertakan saran perbaikan yang konkret.
- Kalau keputusannya `revisi`, mesin membuat tugas ulang untuk peran tersebut dengan review terlampir, lalu tahap-tahap sesudahnya diulang.
- Paling banyak **3 ronde [call]**.
- Setelah lolos, atau setelah ronde ketiga, kartu masuk **Butuh kamu** untuk persetujuan akhir pemilik. Pemilik bisa menyetujui, atau menulis catatan revisi sendiri yang diperlakukan seperti review.

### 6.9 Ekspor (opsi A) dan YouTube

🔄 Fokusnya short-form, jadi satu video master 1080×1920 dipakai untuk semua platform **[call]**. Yang dibuat per platform hanya teksnya, plus pemotongan kalau batas durasi platform berbeda.

| Platform | Isi `export/<platform>/` |
|---|---|
| YouTube Shorts | MP4 9:16, judul, deskripsi, tag, `.srt` |
| Instagram | Reels MP4 9:16, carousel PNG 4:5/1:1, caption + hashtag |
| Facebook | Reels MP4 9:16, carousel PNG, caption |
| TikTok | MP4 9:16, carousel foto, caption + hashtag |

- Tiap platform bisa diunduh sebagai zip.
- **Unggah langsung ke YouTube** jadi milestone terakhir v1. Caranya OAuth + YouTube Data API v3 dengan resumable upload. Default *private* atau *unlisted*, dipilih pemilik saat unggah, dan unggahan hanya terjadi kalau pemilik mengklik.

### 🆕 6.10 Cloner: mengambil dari link

- **`openace fetch <url>`** menangani link YouTube, TikTok, dan Instagram:
  - mengunduh video/audio dengan **yt-dlp** (dan ffmpeg sistem kalau yt-dlp memerlukannya untuk menggabungkan stream);
  - mengambil **transkrip**: subtitle/auto-caption platform lebih dulu, lalu transkripsi audio kalau tidak ada (lewat provider STT, misalnya ElevenLabs Scribe, atau whisper lokal **[call]**);
  - mengambil metadata: judul, deskripsi, hashtag, durasi, dan statistik kalau tersedia.
- Hasilnya masuk ke `source/` dan terdaftar sebagai artefak dengan **asal sumber dicatat** (URL, kreator, tanggal ambil).
- Cloner boleh memakai naskah dan aset asli apa adanya. Scriptwriter, Designer, dan Composer boleh memakainya ulang.
- **Prasyarat.** yt-dlp dan ffmpeg sistem dibutuhkan khusus untuk Cloner. Halaman Agent menampilkan apakah keduanya terpasang, dan OpenACE meminta izin pemilik sebelum memasangnya.
- **Risiko yang perlu diketahui pemilik.** Mengunggah ulang naskah atau aset orang lain apa adanya bisa terkena klaim hak cipta (Content ID, takedown, strike) di platform tujuan. Mengunduh dari YouTube juga melanggar ketentuan layanan YouTube. Pemilik memutuskan pemakaiannya. OpenACE mencatat asal tiap aset supaya pemilik tahu mana yang diambil dari luar.

### 6.11 UI web

- 🔄 **Produksi:** daftar produksi dan tombol produksi baru. Form produksi baru berisi brief/topik atau link referensi (untuk Cloner), jenis konten, platform, bahasa, ✨ **pilih aset dari perpustakaan** (atau unggah gambar referensi baru, yang otomatis jadi aset), dan team.
- ✨ **Aset:** grid perpustakaan aset dengan filter jenis dan tag. Halaman detail menampilkan file, versi, asal (unggahan / buatan Designer / dari Cloner), dan produksi yang memakainya. Ada tombol unggah, edit, arsipkan, dan "Simpan ke aset" dari artefak produksi mana pun.
- **Papan produksi:** kanban, panel detail kartu, dan chat Director di samping.
- **Team:** editor team, pemetaan peran → profil, dan editor alur.
- **Peran:** editor peran beserta skill yang ditempel.
- **Skill:** perpustakaan skill, editor `SKILL.md`, dan impor.
- 🔄 **Agent:** profil agent, status CLI (terpasang/login), kredensial tool provider, ✨ mesin gambar (tambah/ubah, pilih default), dan status prasyarat (Node, yt-dlp, ffmpeg).
- **Galeri:** hasil akhir dan paket ekspor.

### 6.12 Kredensial dan keamanan

- Kunci tool provider dan token YouTube disimpan terenkripsi.
- **Tingkat perlindungan [call]: best-effort, bukan sandbox.**
  - Kunci tidak pernah ditaruh di env, file, atau prompt agent.
  - Socket lokal meminta **token acak per sesi** (`OPENACE_TOKEN`, dicabut saat sesi berakhir), sehingga satu sesi tidak bisa menyamar sebagai peran lain.
  - Perintah `openace` memeriksa token dan peran pemanggil. Contoh: hanya peran yang punya skill `narration-tts` yang boleh memanggil `tts`.
  - Agent yang sengaja nakal dan jalan sebagai user OS yang sama tetap bisa mengakali ini. Sandbox atau user OS terpisah per agent termasuk bukan tujuan v1.
- Agent CLI jalan dengan mode izin yang memungkinkan kerja tanpa interupsi di folder produksi. Permintaan izin yang tetap muncul masuk ke kolom "Butuh kamu".
- Server hanya listen di localhost secara default. Akses dari jaringan lain (misalnya lewat Tailscale) diatur di konfigurasi.
- ✨ Mesin gambar CLI memakai login CLI-nya sendiri, jadi tidak ada API key yang disimpan. Perintahnya tetap dijalankan oleh OpenACE (bukan agent), supaya pembatasan per peran tetap berlaku.

### ✨ 6.13 Generator gambar

- **Default: Gemini**, yaitu model gambar Gemini lewat Gemini API yang mendukung gambar referensi. ID modelnya bisa diatur. Builder memastikan model terbaru yang tersedia.
- **Bisa diganti.** Pemilik bisa menambah beberapa mesin gambar di halaman Agent. Tiap mesin punya nama, jenis, model, dan pengaturan. Ada dua jenis mesin:
  - **API:** Gemini (default), OpenAI, dan provider lain lewat satu antarmuka adapter di Go. Masukannya prompt, gambar referensi, ukuran/rasio, jumlah, dan seed kalau didukung. Kuncinya dipegang OpenACE.
  - **CLI (tanpa API key):** OpenACE menjalankan CLI yang sudah terpasang dan login secara non-interaktif lewat **template perintah** dengan placeholder `{prompt}`, `{refs}`, `{size}`, `{out}`. ✨ Contohnya `agy -p` (Antigravity CLI dalam mode headless) yang diminta membuat gambar, kalau model atau tool-nya mendukung. Setelah perintah jalan, OpenACE memeriksa apakah file hasilnya ada. Builder perlu memastikan CLI mana yang benar-benar bisa membuat gambar tanpa interaksi, dan menyediakan minimal satu template contoh yang sudah diuji.
- **Pemilihan mesin [call]:** urutannya `--engine` di perintah → pengaturan produksi → pengaturan peran di team → default global (Gemini).
- **Agent tidak perlu tahu** mesinnya API atau CLI, karena perintahnya tetap `openace image`.
- Tiap gambar dicatat bersama mesin, model, prompt, referensi, dan seed-nya, supaya bisa diulang dan dilacak.

### ✨ 6.14 Perpustakaan aset

- **Global, di luar produksi.** Aset disimpan di `~/.openace/assets/<id>/` (berisi file + `asset.json`) dan diindeks di SQLite.
- **Jenis aset [call]:** karakter, latar/lokasi, objek/properti, gaya visual, logo/brand, audio (musik, sfx), dan suara (preset suara ElevenLabs).
- **Isi aset karakter [call]:** nama, deskripsi, gambar referensi asli dari pemilik, lembar karakter (pose dan ekspresi), prompt/gaya yang dipakai, dan suara (opsional, supaya karakter yang sama selalu bersuara sama).
- **Versi [call].** Mengubah aset membuat versi baru. Produksi mengunci versi yang dipakainya dan menyalinnya ke `productions/<id>/assets/`. Jadi produksi lama tidak berubah saat aset diperbarui.
- **Dari mana aset masuk:**
  - **Unggahan pemilik.** Gambar referensi di form produksi otomatis jadi aset.
  - **Buatan Designer (atau peran lain).** Lewat `openace asset save`, statusnya **draf** dan terhubung ke produksinya. Status berubah jadi **aktif** saat pemilik menyetujui produksi itu, atau saat pemilik mengaktifkannya sendiri **[call]**. Draf dari produksi yang dibatalkan bisa dihapus sekaligus.
  - **Dari Cloner.** Asal sumbernya dicatat, dan aset ditandai "dari luar".
- **Dipakai agent.** `openace asset search` (nama, jenis, tag, deskripsi) dan `openace asset use <id> [--version]` menyalin aset ke folder produksi. Skill `character-sheet` dan `visual-style` mewajibkan Designer mencari di perpustakaan sebelum membuat yang baru.

## 🔄 7. Urutan milestone yang diusulkan [call]

0. 🔄 **Spike render:** template Remotion 9:16 dengan gambar + audio + subtitle dirender jadi MP4 di Mac dan Linux. Hasilnya throwaway.
1. **Inti:** server, SQLite, sesi agent CLI di PTY (preset + hook dari enowX, ditambah ✨ preset + hook Antigravity CLI), dan terminal live di web.
2. **Kanban + mesin pipeline:** produksi, tugas, status yang jujur, dan panel detail kartu.
3. ✨ **Peran, skill, team, dan aset:** editor dan pengiriman skill ke agent, skill alat `tts`, mesin gambar (Gemini API sebagai default, plus satu mesin CLI), dan perpustakaan aset.
4. **Render:** `openace render video|still|frames`, template Remotion, dan skill `remotion-composition`.
5. 🆕 **Cloner:** `openace fetch` (yt-dlp, transkrip, metadata) dan alur Clone & Reproduce.
6. **Reviewer + Director:** loop revisi dan chat Director.
7. **Ekspor + unggah YouTube.**

## 8. Diserahkan ke builder

- Framework frontend (cukup yang ringan; wajib ada xterm.js, player media, dan drag kanban).
- Skema SQLite, bentuk API, dan protokol WebSocket.
- Cara persis memindahkan paket enowX (salin, sesuaikan `proto`, pertahankan header lisensi MIT).
- ✨ ID model gambar Gemini yang dipakai, CLI pembuat gambar yang pertama didukung, dan provider STT untuk transkripsi.
- Isi detail tiap skill bawaan, dan pemilihan suara ElevenLabs default.
- Batas sesi paralel default dan timeout macet.
- Cara berbagi `node_modules` Remotion antar produksi.
