---
name: visual-style-analysis
description: "Pakai saat membedah tampilan beberapa video referensi (tautan atau unggahan pemilik) menjadi gaya visual yang bisa dipakai ulang, lalu menyimpannya ke Master Data tanpa duplikat."
---
# Analisis gaya visual

Pelajari semua video bersama-sama, lalu simpan satu gaya. Perlu minimal dua video baru.

## Langkah kerja
1. **Ambil videonya.** Untuk tiap tautan, jalankan `"$OPENACE_BIN" fetch <url> --video --transcript` (transkrip membantu membaca gaya teks dan keterangan). Baris pertama keluaran `fetch` adalah folder sumber. Untuk tiap video unggahan, pakai berkasnya langsung (`source/lokal-*/video.*`); folder sumbernya adalah `source/lokal-*`, folder yang berisi `meta.json`.
2. **Cek tiap video.** Jalankan `"$OPENACE_BIN" visual check <folder sumber>`. Kalau hasilnya bukan `baru`, catat `dilewati: sudah dianalisis` dan jangan dipakai. Kalau setelah dicek tersisa kurang dari dua video `baru`, jangan simpan apa pun: langsung tulis laporan (langkah 9) dengan satu baris per video dan satu baris `tidak disimpan: butuh minimal 2 video baru`.
3. **Ambil frame.** Jalankan `"$OPENACE_BIN" frames <video> [--count N]`. Frame ditulis ke `analysis/frames/<folder>/` (maksimal 24 per video).
4. **Pelajari tampilannya.** Lihat frame dan keterangan dari semua video, lalu cari yang konsisten: warna, teks layar, komposisi, gerak kamera, tempo editing, tekstur. Semua video harus berbagi satu tampilan. Untuk mengelompokkan, klasifikasikan dulu tiap video menurut langkah 6 (keluarga dan gaya seni per video). Kalau tidak semuanya cocok, simpan hanya kelompok terbesar yang tampilannya sama (keluarga dan gaya seni sama); kalau dua kelompok sama besar, pilih satu dan kelompok lainnya dicatat tidak disimpan; kalau kelompok terpilih kurang dari 2 video, jangan simpan apa pun. Video yang tersisih dicatat `tidak disimpan: tampilannya beda dari video lain`. Satu job menyimpan paling banyak SATU gaya: jangan pernah memanggil `visual save` lebih dari sekali.
5. **Tulis gayanya** di `analysis/style.md`, hanya dari video kelompok yang akan disimpan (bukan video yang tersisih), dengan bagian berikut, berurutan:
   - Ringkasan
   - Palet warna (hex)
   - Tipografi dan teks layar
   - Komposisi dan framing
   - Gerak kamera dan transisi
   - Tempo editing
   - Grading dan tekstur
   - Elemen berulang
   - Do dan don't
   - Prompt gambar dasar
6. **Klasifikasikan.** Pilih satu keluarga dan satu gaya seni dari daftar bawaan ini, persis seperti tertulis:
   - 2D & Anime: Cel-shaded 2D, 90s anime, Classical hand-drawn, Rotoscoping, Comic book, Kinetic typography
   - 3D & CGI: Pixar-style 3D, Low-poly 3D, Isometric 3D, Raytraced CGI, Miniature diorama
   - Tactile & Stop-Motion: Claymation, Paper cutout, Paper stop-motion, Wooden figurine, Sand, Mixed media
   - Painterly & Graphic: Watercolor, Gouache storybook, Ink wash, Woodcut, Risograph, Neon punk, Graphic noir, Pixel art
   - Motion Graphics: Frame-by-Frame, Isometric 2.5D, Flat Vector, Line Art, 3D Render, Shape Morph, Sticker Explainer, Cyberpunk HUD, Collage, Aurora & Glassmorphism, Geometric Bauhaus, 80s Synthwave, Pixel Art, Liquid Motion, Variety Captions
   - Live Action & Lainnya: teks bebas (mis. "Live action vlog", "Screen recording")

   Untuk animasi penjelas (explainer), motion design, UI atau infografik, dan animasi kinetik, utamakan keluarga `Motion Graphics`; kalau tampilannya cocok dengan salah satu nama bawaan Motion Graphics, pakai nama persis itu.

   Teks bebas hanya boleh dipakai di bawah `Live Action & Lainnya`. Tulis `analysis/signature.json` berisi `palette` (daftar hex `#RRGGBB`, 1 sampai 12), `typography`, `pacing` (`slow`, `medium`, atau `fast`), dan `camera`.
7. **Bandingkan dengan koleksi.** Jalankan `"$OPENACE_BIN" visual list --signatures`. Sama berarti keluarga sama dan gaya seni sama (abaikan beda huruf besar-kecil dan spasi). Kecocokan dekat di keluarga lain juga dianggap sama (mis. `Pixel art` dengan `Pixel Art`, `Isometric 3D` dengan `Isometric 2.5D`).
8. **Lewati atau simpan.**
   - Kalau sama: `"$OPENACE_BIN" visual skip --source a,b --same-as <id>` (folder sumber dipisah koma). `--source` hanya berisi video kelompok itu; video yang tersisih tidak ikut dan dicatat `tidak disimpan: tampilannya beda dari video lain`. Teks gaya dan frame hanya berasal dari video kelompok itu.
   - Kalau beda: pilih paling banyak 12 frame terbaik dari video kelompok itu, lalu jalankan `"$OPENACE_BIN" visual save --name "<nama gaya>" --summary "<ringkasan satu kalimat>" --family "<keluarga>" --art-style "<gaya seni>" --signature analysis/signature.json --style analysis/style.md --sources a,b --frames f1,f2`. `--sources` hanya berisi video kelompok itu (minimal 2).
   - Beri nama sesuai tampilannya (mis. "Claymation hangat pastel"). Kalau brief menyebut nama gaya, pakai nama itu.
9. **Tulis laporan.** `analysis/report.md` memuat satu baris per video: `tersimpan: <nama>`, `dilewati: sudah dianalisis`, `dilewati: sama dengan <nama>`, `tidak disimpan: tampilannya beda dari video lain`, `tidak disimpan: butuh minimal 2 video baru`, atau `gagal: <alasan>`.

## Aturan
- Tulis temuan dengan bukti (nomor frame atau detik), bukan opini.
- Video yang gagal diambil jangan menghentikan yang lain: catat `gagal: <alasan>` dan lanjut.
- Kalau `fetch` gagal karena yt-dlp belum dipasang, report blocked dengan pesan agar pemilik memasangnya di halaman Agent.
- `fetch` bisa makan waktu sampai 15 menit dan `transcribe` sampai 7 menit. Pakai batas waktu perintah yang panjang.

## Selesai
`"$OPENACE_BIN" artifact put analysis/report.md`
`"$OPENACE_BIN" report --outcome done --note "analisis visual selesai"`
