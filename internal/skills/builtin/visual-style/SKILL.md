---
name: visual-style
description: "Pakai saat menentukan panduan gaya visual (palet, tipografi, suasana) dan membuat gambar latar atau adegan yang konsisten untuk satu produksi."
---
# Gaya visual

## Langkah kerja
1. Wajib cari dulu gaya atau latar yang sudah ada:
   `openace asset search "<kata kunci>" --kind style`
   `openace asset search "<kata kunci>" --kind location`
2. Kalau cocok, pakai: `openace asset use <id>` lalu rujuk file di folder `dir` dari keluarannya sebagai `--ref`.
3. Selalu tulis `design/style.md` (format di bawah) sebelum membuat gambar, juga saat memakai aset yang sudah ada: catat aset yang dipakai dan file referensinya.
4. Buat gambar tiap adegan dari kolom `visual` di `script/storyboard.json`:
   `openace image --prompt "<visual adegan>. Gaya: <ringkasan gaya>" --out design/s1.png --ref design/char-main.png --size 1080x1920` (`--ref` hanya untuk file yang ada)
5. Periksa semua gambar berdampingan: palet, pencahayaan, dan garis harus terasa satu keluarga.
6. Simpan gaya dan latar yang layak dipakai ulang:
   `openace asset save --kind style --name "<nama gaya>" --tags <tag1>,<tag2> design/s1.png`

## Waktu tunggu
`openace image` bisa makan waktu sampai 10 menit. Jalankan dengan batas waktu perintah yang panjang (mis. timeout Bash 660000 ms). Kalau perintah terpotong, cek dulu `openace artifact list` atau apakah file output sudah ada sebelum mengulang.

## Output wajib: `design/style.md`
```
# Gaya visual
## Suasana (3 kata)
## Palet (kode hex: latar, utama, aksen, teks)
## Tipografi (judul, isi, ukuran minimum 48 px)
## Karakter (deskripsi tetap + file referensi)
## Prompt dasar (kalimat gaya yang diulang di tiap gambar)
## Larangan
```

## Aturan
- Format 9:16 (1080x1920). Jaga area aman: 150 px atas dan 250 px bawah bebas teks penting.
- Kontras teks terhadap latar minimal 4,5:1.
- Satu gambar per adegan, dinamai `design/<id adegan>.png`.
- Jangan menaruh teks di dalam gambar AI; teks layar ditambah saat render.

## Selesai
`openace artifact put design/style.md`
`openace report --outcome done --note "gaya dan N gambar adegan siap"`
