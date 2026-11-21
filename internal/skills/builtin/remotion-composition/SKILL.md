---
name: remotion-composition
description: "Pakai saat menyusun video atau carousel dengan Remotion di folder remotion/: mengisi video.json atau carousel.json, mengubah komposisi bila perlu, lalu merender lewat openace render."
---
# Komposisi Remotion

## Struktur remotion/
```
remotion/src/index.ts                  memanggil registerRoot(Root)
remotion/src/Root.tsx                  mendaftarkan komposisi Main, Slide, SlideSquare
remotion/src/types.ts                  tipe data video.json dan carousel.json
remotion/src/timing.ts                 menghitung frame dari seconds dan fps
remotion/src/Main.tsx                  video 9:16 dari data/video.json
remotion/src/Slide.tsx                 slide carousel dari data/carousel.json
remotion/src/components/Scene.tsx      satu adegan: gambar, gerak, teks layar
remotion/src/components/Captions.tsx   subtitle dari alignment
remotion/src/data/video.json
remotion/src/data/carousel.json
remotion/public/                       salinan media produksi (diisi server, jangan diedit)
```
Komposisi: `Main` 1080×1920 @30fps; `Slide` 1080×1350 dan `SlideSquare` 1080×1080, satu frame, `index` memilih slide (default 0). Index di luar jangkauan gagal dengan pesan "slide ke-N tidak ada; jumlah slide M".

## remotion/src/data/video.json
```json
{"audio":"audio/narration.mp3","alignment":"audio/alignment.json","transitionSeconds":0.4,
 "captions":{"enabled":true,"combineMs":1200},
 "scenes":[{"image":"design/a.png","seconds":4.5,"motion":"zoom-in","text":"teks layar opsional"}]}
```
- `audio` dan `alignment` boleh `null` (video tanpa narasi atau subtitle).
- `motion`: `zoom-in`, `zoom-out`, `pan-left`, `pan-right`, atau `none`. `text` boleh dihapus.
- Durasi video = jumlah `seconds` semua adegan, minimal 1 detik.

## remotion/src/data/carousel.json
```json
{"background":"#111111","foreground":"#ffffff","accent":"#ffcc00","font":"Poppins, sans-serif",
 "slides":[{"image":"design/s1.png","title":"…","body":"…"}]}
```
`image` boleh `null` untuk slide teks saja. Warna dan font diambil dari `design/style.md`.

## Mengisi data
1. Baca `script/storyboard.json` dan `design/style.md`. Untuk tiap adegan pilih gambar di `design/` yang paling cocok dengan visual adegan itu; urutan adegan mengikuti storyboard.
2. Hitung `seconds` dari `audio/alignment.json`. Petakan kata ke adegan dengan menghitung jumlah kata `narration` tiap adegan storyboard secara berurutan. Adegan i berlangsung dari `start` kata pertamanya sampai `start` kata pertama adegan berikutnya; adegan pertama mulai di 0; adegan terakhir berakhir di `end` kata terakhir ditambah ekor sekitar 0,5 detik. Dengan begitu jumlah `seconds` otomatis sama dengan panjang audio.
3. Path media selalu relatif ke root produksi (`design/a.png`, `audio/narration.mp3`), bukan `public/...` dan bukan path absolut.

## Kapan mengubah kode React
Urutan, durasi, gerak, teks, dan warna cukup diatur lewat data. Ubah `Main.tsx`, `Slide.tsx`, atau `components/` hanya kalau brief atau panduan gaya butuh tata letak, efek, atau animasi yang tidak bisa dicapai lewat data.
Di kode, media wajib dirujuk dengan `staticFile("<path dari root produksi>")`, mis. `staticFile("design/a.png")`: server menyalin media ke `public/` dengan struktur yang sama. Jangan memakai URL internet, path absolut, atau memasang paket baru.

## Safe zone 9:16
Subtitle dan teks layar harus berada di antara 250 px dari atas dan 420 px dari bawah, dengan margin kiri-kanan 80 px. Area di luarnya tertutup tombol dan teks aplikasi.

Kalau Output wajib berisi slides/*.png, ikuti Langkah carousel saja (jangan render video).

## Langkah video
1. Isi `remotion/src/data/video.json`.
2. Cek cepat: `"$OPENACE_BIN" render frames --composition Main --count 6` (hasil `renders/contact.png`). Pakai `--at 1,5.5,10` untuk detik tertentu.
3. Periksa lembar kontak: gambar tiap adegan benar, teks di dalam safe zone, tidak ada frame kosong. Perbaiki lalu ulangi langkah 2.
4. Render penuh: `"$OPENACE_BIN" render video` (default `--composition Main --out renders/video.mp4`).
5. Cek hasil: `"$OPENACE_BIN" render frames --in renders/video.mp4 --count 6`, lalu periksa lagi lembar kontaknya.
6. Lapor: `"$OPENACE_BIN" report --outcome done --note "video N detik, M adegan"`.

## Langkah carousel
1. Isi `remotion/src/data/carousel.json`.
2. Render tiap slide, `index` mulai dari 0 dan nama file mulai dari 01:
   `"$OPENACE_BIN" render still --composition Slide --props '{"index":0}' --out slides/01.png`
   lalu `{"index":1}` ke `slides/02.png`, dan seterusnya. Pakai `--composition SlideSquare` untuk rasio 1:1.
3. Buka tiap PNG, pastikan teks tidak terpotong, lalu lapor dengan jumlah slide.

## Waktu dan ulangan
- Render bisa makan beberapa menit. Jalankan perintah render dengan batas waktu panjang (timeout Bash 660000 ms).
- Kalau perintah terpotong, cek dulu `"$OPENACE_BIN" artifact list` atau apakah file output sudah ada sebelum mengulang.
- Hanya satu render berjalan sekaligus di server; perintah berikutnya menunggu giliran.
- File hasil render didaftarkan otomatis sebagai artefak.
- Kalau render gagal, baca pesan galatnya, perbaiki data atau kode, lalu ulangi. Kalau galat menyebut Remotion belum disiapkan, report blocked.
