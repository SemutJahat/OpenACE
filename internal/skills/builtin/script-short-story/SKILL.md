---
name: script-short-story
description: "Pakai saat menulis naskah video pendek vertikal bergaya cerita (narasi dengan tokoh, konflik, dan akhir) berdurasi 30 sampai 90 detik."
---
# Naskah cerita pendek

## Langkah kerja
1. Tentukan tokoh utama, keinginannya, dan penghalangnya dalam tiga kalimat.
2. Mulai dari tengah aksi atau momen paling janggal (hook). Jangan mulai dengan perkenalan panjang.
3. Pakai struktur: hook, situasi, konflik naik, titik balik, akhir. Beri durasi tiap bagian.
4. Beri satu detail konkret per adegan (benda, suara, warna) supaya mudah divisualkan.
5. Akhiri dengan kejutan, pesan, atau pertanyaan yang membuat penonton menonton ulang.
6. Hitung durasi: 2,5 sampai 3 kata per detik. Target 30 sampai 90 detik.

## Output
- `script/script.md`:
```
# <judul>
Durasi perkiraan: <detik> detik
## Tokoh
- <nama>: <ciri singkat, untuk dipakai Designer>
## Cerita
<narasi per adegan>
```
- `script/storyboard.json` (lihat `storyboard-format`). Pada kolom `visual`, tulis nama tokoh persis seperti di bagian Tokoh agar Designer memakai karakter yang sama.

## Gaya
- Sudut pandang konsisten (orang pertama atau ketiga), jangan campur.
- Dialog singkat, maksimal dua baris berturut-turut.
- Jangan menjelaskan perasaan; tunjukkan lewat tindakan.
- Tulis angka dan singkatan dengan ejaan yang diucapkan agar TTS tidak keliru.

## Selesai
`"$OPENACE_BIN" artifact put script/script.md`
`"$OPENACE_BIN" artifact put script/storyboard.json`
`"$OPENACE_BIN" report --outcome done --note "cerita N detik, M adegan"`
