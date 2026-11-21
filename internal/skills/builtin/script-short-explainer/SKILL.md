---
name: script-short-explainer
description: "Pakai saat menulis naskah video pendek vertikal bergaya penjelasan (explainer) berdurasi 30 sampai 60 detik dari bahan riset."
---
# Naskah explainer pendek

## Langkah kerja
1. Baca `research/research.md` dan brief. Pilih satu ide utama saja.
2. Tulis hook 1 kalimat (maks 12 kata) yang berupa pertanyaan, angka mengejutkan, atau klaim berani. Harus kuat dalam 3 detik pertama.
3. Susun 3 sampai 5 poin isi. Tiap poin: satu fakta, satu penjelasan sederhana, satu gambaran.
4. Tutup dengan satu kalimat simpulan dan ajakan (simpan, ikuti, komentar).
5. Hitung durasi: 2,5 sampai 3 kata per detik. Target total 30 sampai 60 detik, maksimal 90 detik.
6. Bagi menjadi adegan 3 sampai 8 detik. Detail pembagian ada di skill `storyboard-format`.

## Output
- `script/script.md`:
```
# <judul>
Durasi perkiraan: <detik> detik | Jumlah kata: <n>
## Hook
## Isi
## Penutup
```
- `script/storyboard.json` (lihat `storyboard-format`).

## Gaya
- Kalimat pendek, bahasa lisan, tanpa istilah yang tidak dijelaskan.
- Satu adegan, satu gagasan. Hindari paragraf panjang.
- Teks layar memperkuat narasi, bukan menyalinnya kata demi kata.
- Teks narasi harus bisa dibaca mesin TTS: tulis angka dan singkatan dengan ejaan yang diucapkan.

## Selesai
`"$OPENACE_BIN" artifact put script/script.md`
`"$OPENACE_BIN" artifact put script/storyboard.json`
`"$OPENACE_BIN" report --outcome done --note "naskah N detik, M adegan"`
