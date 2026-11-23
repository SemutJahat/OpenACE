# OpenACE: memilih model agent sendiri

Status: disetujui pemilik 2026-11-23 (desain singkat). Langkah pertama sebelum fitur "gaya Visual di produksi".

## Maksud

Pemilik mau menjalankan produksi dengan model tertentu, misalnya Antigravity CLI + Gemini 4 Neon untuk membuat video
motion graphics. Saat ini hanya ada "default". Penyebabnya:
- profil "Antigravity" dibuat dengan model kosong (kosong berarti CLI memakai model bawaannya);
- profil yang sudah ada tidak bisa diubah: server hanya punya `GET`/`POST /api/profiles` dan `DELETE /api/profiles/{id}`;
- kolom Model di form profil baru berupa teks bebas tanpa daftar, jadi nama model yang sah tidak terlihat.

`agy` sudah menerima `--model` (preset `ModelFlag`), dan `agy models` mencetak model yang tersedia, satu per baris,
`<id>\t<label>`. Contohnya `gemini-4-neon-high\tGemini 4 Neon (High)`. Effort sudah menjadi bagian dari id model.

## Tujuan

- Kolom Model berupa dropdown berisi model yang dilaporkan CLI agent itu, ditambah:
  - **Default (bawaan CLI)**, yang berarti model kosong;
  - **Lainnya…** untuk isian manual.
  Model yang tersimpan tapi tidak ada di daftar tetap tampil sebagai pilihan, sehingga tidak hilang diam-diam.
- Profil yang sudah ada bisa diubah lewat tombol **Ubah** di daftar profil. Yang bisa diubah: nama, model, effort,
  dan argumen tambahan.
- Perubahan profil berlaku untuk sesi yang dimulai sesudahnya. Sesi yang sedang jalan tidak terpengaruh.

## Bukan tujuan

- Mengubah agent (CLI) sebuah profil. Daftar model bergantung pada CLI-nya, jadi kalau CLI-nya beda, buat profil baru.
- Mengubah kolom Effort jadi dropdown.
- Memeriksa apakah model yang diisi manual benar-benar ada.

## Cara kerja

- **Preset:**
  - `agent.Preset` mendapat `ModelList []string`, yaitu perintah untuk mencetak daftar model.
  - Antigravity memakai `{"agy", "models"}`, dan OpenCode memakai `{"opencode", "models"}`.
  - Claude Code tidak punya perintah daftar, jadi memakai daftar tetap `ModelHints`: `fable`, `opus`, `sonnet`, `haiku`.
  - Codex tidak punya keduanya, sehingga pilihannya hanya Default dan Lainnya.
- **`GET /api/agents/{id}/models`** mengembalikan `{models: [{id, label}], source: "cli"|"preset"|"none", error?: string}`:
  - CLI dijalankan dengan batas waktu 30 detik.
  - Hasilnya diparse per baris: kolom pertama sebelum tab adalah id, sisanya label (label kosong berarti sama dengan id).
    Baris kosong dilewati, begitu juga baris yang id-nya mengandung spasi, misalnya "Fetching available models...".
  - CLI gagal, tidak terpasang, atau melewati batas waktu menghasilkan `200` dengan `models` kosong dan `error` berisi
    pesan bahasa Indonesia. Dengan begitu UI tetap bisa memakai Default dan Lainnya.
  - Agent yang tidak dikenal menghasilkan 404.
- **`PUT /api/profiles/{id}`** dengan isi `{name, model, effort, extraArgs}`:
  - divalidasi sama seperti saat membuat (nama kosong diganti nama preset);
  - `agentId` di isi permintaan diabaikan;
  - id yang tidak ada menghasilkan 404, dan berhasil mengembalikan 200 berisi profil baru.
  - Store mendapat `UpdateProfile`.
- **UI halaman Agent:**
  - Form profil dipakai bersama untuk membuat dan mengubah. **Ubah** membuka form yang sama di dialog.
  - Dropdown Model memuat daftar saat agent dipilih, dengan teks "Memuat model…".
  - Kalau ada `error`, pesannya ditampilkan kecil di bawah dropdown.

## Diserahkan ke builder

Nama fungsi, letak parser, cache daftar model (boleh tanpa cache), dan susunan tes. Tes minimal mencakup:
- parser dengan contoh keluaran `agy models` di atas;
- route models untuk sumber cli, preset, dan none;
- `PUT` profil untuk kasus 200, 404, nama kosong, dan `agentId` yang diabaikan.
