# OpenACE: 15 gaya Motion Graphics bawaan di Master Data Visual

Status: draf, menunggu persetujuan pemilik. Branch: `feat/master-data` (fitur Visual belum di-merge).

## Maksud

Pemilik ingin 15 gaya motion design dari https://vincentwei1021.github.io/mg-styles-15/ (MIT) langsung tersedia
di Master Data Visual sebagai koleksi siap pakai, lengkap dengan prompt bahasa Inggris
(`docs/references/mg-styles-15-prompts.md`). Gaya ini jadi rujukan visual untuk produksi nanti, dan nama-namanya
jadi kosakata bersama: agent yang membedah video ber-gaya serupa memakai nama yang sama.

## Keputusan pemilik

- Keluarga baru **Motion Graphics**, keluarga ke-6. Ke-15 gaya masuk semua ke keluarga ini.
- **Bawaan aplikasi**: data dan poster dibundel di binary dan ditanam otomatis, bukan lewat fitur impor.

## Tujuan

- Keluarga `Motion Graphics` ada di taksonomi, dengan 15 gaya seni bawaan sesuai nama gayanya:
  Frame-by-Frame, Isometric 2.5D, Flat Vector, Line Art, 3D Render, Shape Morph, Sticker Explainer,
  Cyberpunk HUD, Collage, Aurora & Glassmorphism, Geometric Bauhaus, 80s Synthwave, Pixel Art,
  Liquid Motion, Variety Captions.
- Database yang belum pernah menerima paket ini mendapat 15 gaya saat OpenACE dijalankan, **sekali per database**.
  Gaya yang dihapus pemilik tidak muncul lagi.
- Chip keluarga di halaman Visual, skill `visual-style-analysis`, dan validasi server ikut mengenali keluarga baru.

## Bukan tujuan

- Fitur impor umum (paket gaya lain): kalau perlu nanti, dirancang terpisah.
- Mengunduh video contoh: hanya URL-nya yang disimpan sebagai referensi (lihat `sources`).
- Mengubah gaya bawaan saat versi aplikasi berganti (tidak ada sinkronisasi ulang).

## Bentuk data tiap gaya

- `name`: nama gaya (mis. "Cyberpunk HUD"). `family`: `Motion Graphics`. `artStyle`: nama gaya yang sama.
- `summary`: kalimat pertama deskripsi bahasa Inggris dari sumber (maks. 1000 karakter).
- `style` (markdown): deskripsi gaya, lalu bagian **Prompt** berisi prompt bahasa Inggris lengkap, lalu baris
  atribusi: sumber, `MIT License, Copyright (c) 2026 Vincentwei1021`.
- `signature`: `palette` 1–12 hex (warna aksen dari sumber plus warna yang disebut prompt), `typography`,
  `pacing` (`slow`/`medium`/`fast`), `camera`, disusun dari isi prompt. Harus lolos `VisualSignature.Validate`.
- `frames`: satu poster (`01.jpg`) dari situs sumber. Poster 16:9 kecuali Variety Captions (9:16); kartu memotongnya
  dengan `object-cover` seperti frame lain.
- `sources`: satu entri, video contoh gaya itu di situs sumber (permintaan pemilik, ditambahkan setelah Task 2):
  `url` = `https://vincentwei1021.github.io/mg-styles-15/videos/<slug>.mp4`, `key` = `web:` + url,
  `platform` = `web`, `creator` = `Vincentwei1021`, `title` = judul film (`work_en`). Kunci `web:` tidak pernah
  dihasilkan dari video yang dianalisis, jadi tidak bentrok dengan dedup. `style` juga mendapat baris
  `Reference video: <url>` sebelum baris atribusi. `productionId`: kosong.

## Cara kerja

- Data ada di `internal/mdseed/mg-styles-15/` (package `internal/mdseed`): `styles.json`, `posters/*.jpg` (15 file, total ±3,4 MB),
  `LICENSE` (MIT asli). Di-embed dengan `embed.FS`.
- Saat start, setelah migrasi dan sebelum server melayani: kalau setting `seed.visual.mg-styles-15` belum ada,
  tanam tiap gaya lewat `CreateVisualStyle` plus salin poster ke `<MasterDataRoot>/visual/<id>/01.jpg`
  (pola tmp-dir + rename seperti `saveVisual`). Gaya yang bentrok tanda (`DuplicateStyleError`) dilewati.
  Setelah semua diproses, tulis setting itu. Gagal di tengah: setting tidak ditulis, gaya yang sudah masuk tetap,
  dan start berikutnya melewati yang sudah ada lewat bentrok tanda.
- `masterdata.Families` mendapat `Motion Graphics` (urutan: sebelum `Live Action & Lainnya`), `ArtStyles` mendapat
  15 nama di atas. Spec Master Data diperbarui: keluarga jadi enam.
- Skill `visual-style-analysis` langkah 6 mendapat baris keluarga Motion Graphics. Teks bebas tetap hanya untuk
  `Live Action & Lainnya`. Karena skill ini belum pernah rilis, tidak perlu entri `oldBuiltinSkills`.

## Diserahkan ke builder

- Teks `signature` per gaya (dari prompt), letak pemanggilan seed di `cmd/openace/main.go`, nama fungsi.
- Tes: seed menanam 15 gaya sekali, start kedua tidak menambah, gaya yang dihapus tidak kembali, bentrok tanda
  dilewati, poster tersaji lewat route frame, taksonomi berisi 6 keluarga.

## Pilihan saya (koreksi kalau keliru)

- Gaya bawaan memakai nama bahasa Inggris dari sumber, bukan terjemahan Indonesia.
- Poster sebagai satu-satunya frame (tidak mengekstrak frame dari video MP4 sumber).

## Revisi 1: prompt jadi panduan gaya visual (disetujui pemilik 2026-11-23)

Maksud: gaya bawaan hanya dipakai untuk menyalin gaya visual ke konten yang akan dibuat, bukan tugas membuat showreel
10 detik. Keputusan pemilik:
- Tidak ada kewajiban ukuran layar; fps tetap mengikuti aturan prompt aslinya (24 fps untuk Frame-by-Frame dan
  3D Render, 30 fps untuk sisanya).
- Tidak ada batas durasi.

Isi baru tiap prompt (deskripsi di atas `## Prompt`, `summary`, `signature`, poster dan sumber tidak berubah):
- Tetap: `Style`, `Suggested technical route`, `Signature features and key techniques`.
- `Output (fixed)` diganti `Frame rate (fixed)`: fps wajib, resolusi, rasio dan durasi mengikuti konten.
- `Creative seed` jadi `Example scene (from the source demo)`: catatan bahwa cerita, teks, merek dan timing hanya ilustrasi
  dari demo 10 detik; baris `Sound:` dan paragraf "You are the director" dibuang.
- `How to work` tinggal tiga langkah visual (key frame, gerak, cek tampilan). `Craft checklist` tinggal empat butir visual.
- Dibuang: spesifikasi audio dan loudness, durasi 10 detik, resolusi, langkah suara, `Rules` (determinisme, lisensi aset,
  `CREDITS.md`, salah ketik), nilai diri, dan `Deliver` (laporan). Baris `Reference video:` dan atribusi tetap.

Database lama: setiap start, gaya keluarga Motion Graphics yang teks `style`-nya persis teks versi pertama (dicek lewat
SHA-256) diganti teks baru. Gaya yang sudah diedit pemilik tidak disentuh; yang dihapus tidak kembali.
