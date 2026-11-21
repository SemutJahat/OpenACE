---
name: carousel-design
description: "Pakai saat merancang slide carousel (4:5 atau 1:1 untuk Instagram dan LinkedIn) dari naskah: urutan slide, teks, dan visual per slide."
---
# Desain carousel

## Langkah kerja
1. Baca naskah dan tentukan satu pesan utama. Carousel yang baik mengajarkan satu hal.
2. Rancang 6 sampai 10 slide: sampul (hook), 4 sampai 8 isi, satu penutup (ajakan simpan atau bagikan).
3. Tiap slide: judul maksimal 8 kata dan isi maksimal 25 kata. Satu gagasan per slide.
4. Tentukan rasio: 4:5 (1080x1350) sebagai bawaan, 1:1 (1080x1080) bila diminta.
5. Cari karakter atau gaya yang sudah ada: `"$OPENACE_BIN" asset search "<kata>" --kind style`, lalu `"$OPENACE_BIN" asset use <id>`.
6. Buat gambar latar tiap slide:
   `"$OPENACE_BIN" image --prompt "<visual slide>, ruang kosong untuk teks di atas" --out design/slide-1.png --size 1080x1350`
7. Tulis teks tiap slide di `design/carousel.md`; teks ditambahkan saat render, bukan digambar AI.
8. Selalu tulis `design/style.md` (palet, tipografi, kalimat gaya, aset yang dipakai), juga saat memakai aset yang sudah ada.

## Waktu tunggu
`openace image` bisa makan waktu sampai 10 menit. Jalankan dengan batas waktu perintah yang panjang (mis. timeout Bash 660000 ms). Kalau perintah terpotong, cek dulu `"$OPENACE_BIN" artifact list` atau apakah file output sudah ada sebelum mengulang.

## Output: `design/style.md` (wajib) dan `design/carousel.md`
```
# Carousel: <judul>
Rasio: 4:5 | Jumlah slide: <n>
## Slide 1 (sampul)
Judul: ...
Isi: ...
Gambar: design/slide-1.png
```

## Aturan
- Slide pertama menjawab "kenapa harus geser?". Slide terakhir berisi ajakan satu tindakan.
- Font minimal 40 px, kontras teks minimal 4,5:1, margin 80 px di semua sisi.
- Urutan visual konsisten: posisi judul, warna aksen, dan nomor slide tidak berpindah-pindah.
- Gambar bergaya sama di semua slide; ulangi kalimat gaya yang sama di tiap prompt.

## Selesai
`"$OPENACE_BIN" artifact put design/style.md`
`"$OPENACE_BIN" artifact put design/carousel.md`
`"$OPENACE_BIN" report --outcome done --note "carousel N slide siap"`
