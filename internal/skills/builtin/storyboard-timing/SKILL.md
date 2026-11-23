---
name: storyboard-timing
description: "Pakai saat membagi narasi yang sudah bersuara menjadi adegan dengan waktu mulai dan selesai dari audio/alignment.json."
---
# Storyboard dari timestamp

Untuk waktu dan kolom, skill ini menggantikan `storyboard-format`: adegan 2–6 detik dengan waktu dari alignment (bukan 3–8 detik dari jumlah kata), dan `start` serta `end` ditambahkan meski `storyboard-format` hanya menyebut kolomnya sendiri.

## Langkah kerja
1. Baca `script/narration.txt`, `audio/alignment.json` (kata dengan `start` dan `end` dalam detik), dan `brief/visual.md`.
2. Bagi narasi menjadi adegan sekitar 2–6 detik, di batas kalimat atau jeda. Satu adegan, satu gagasan.
3. Pasangkan kata-kata adegan ke `audio/alignment.json` urut dari awal; jangan ada kata yang terlewat atau terhitung dua kali.
4. `start` adegan adalah `start` kata pertamanya. `end` adegan adalah `start` kata pertama adegan berikutnya, jadi adegan bersambung tanpa celah.
5. Adegan pertama mulai di 0. Adegan terakhir berakhir di `end` kata terakhir ditambah 0,5 detik.
6. Isi `onScreenText` (teks layar singkat, maks 8 kata, boleh kosong `""`) dan `visual` (apa yang muncul dan bergerak, dengan istilah gaya di `brief/visual.md`).
7. Isi `narration` dengan kalimat adegan persis seperti di narasi, dan `durationSec` sebesar `end` dikurangi `start`.

## Output: `script/storyboard.json`
Kolom `storyboard-format` (`id`, `durationSec`, `narration`, `onScreenText`, `visual`) tetap dipakai, ditambah `start` dan `end`:
```json
{"scenes":[{"id":"s1","start":0,"end":3.2,"durationSec":3.2,"narration":"Tahukah kamu, madu tidak pernah basi?","onScreenText":"Madu tidak pernah basi","visual":"Teks besar muncul, madu menetes"}]}
```
Animator membaca `id`, `start`, dan `end` untuk `motion.json`, serta `onScreenText` dan `visual` untuk isi adegan.

## Aturan
- Waktu selalu dari `audio/alignment.json`, bukan dari perkiraan jumlah kata.
- `id` berurutan `s1`, `s2`, dan seterusnya; `start` tiap adegan sama dengan `end` sebelumnya.
- Jangan mengubah isi narasi; masalah naskah dilaporkan, bukan diperbaiki sendiri.

## Selesai
`"$OPENACE_BIN" artifact put script/storyboard.json`
`"$OPENACE_BIN" report --outcome done --note "N adegan, total D detik"`
