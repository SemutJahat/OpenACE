---
name: narration-tts
description: "Pakai saat mengubah naskah menjadi audio narasi MP3 dengan timestamp per kata (alignment.json) lewat perintah openace tts."
---
# Narasi TTS

## Langkah kerja
1. Lihat suara yang tersedia: `"$OPENACE_BIN" tts voices`. Kolomnya `voice_id`, nama, label. Pakai suara default kalau pemilik tidak menyebut yang lain.
2. Kalau `brief/item.md` ada (alur Judul ke Video), narasi sudah ditulis Penulis Narasi: pakai `script/narration.txt` apa adanya. Kalau tidak ada, ambil narasi dari `script/storyboard.json` (kolom `narration`, urut `id`) dan gabung menjadi `script/narration.txt`, juga saat file itu sudah ada. Satu kalimat per baris.
3. Bersihkan teks: tulis angka, singkatan, dan simbol dengan ejaan yang diucapkan (`2025` jadi "dua ribu dua puluh lima", `%` jadi "persen").
4. Buat audio dan alignment dalam satu panggilan:
   `"$OPENACE_BIN" tts --in script/narration.txt --out audio/narration.mp3 --alignment audio/alignment.json`
   Kalau `brief/voice.txt` ada dan tidak kosong, tambahkan `--voice $(cat brief/voice.txt)`. Pakai `--voice <voice_id>` untuk suara tertentu lain.
   `openace tts` bisa makan waktu sampai 2 menit: jalankan dengan batas waktu perintah yang panjang (mis. timeout Bash 660000 ms). Kalau perintah terpotong, cek dulu `"$OPENACE_BIN" artifact list` atau apakah `audio/narration.mp3` sudah ada sebelum mengulang.
5. Periksa durasi `audio/narration.mp3`. Kalau `brief/item.md` ada, bandingkan hanya dengan panjang target di `brief/item.md` dan `brief/copywriting.md` (short 15–30 detik, medium 30–60, long 60–90, selain itu 30–60), jangan dengan `script/storyboard.json` yang sudah ada (storyboard dibuat sesudah suara); selisih lebih dari 10 persen: laporkan ke Penulis Narasi dan report `partly`. Kalau tidak ada, bandingkan dengan total `durationSec` storyboard; selisih lebih dari 10 persen berarti naskah perlu dipangkas atau tempo diatur, laporkan ke Scriptwriter.
6. Dengarkan atau cek `audio/alignment.json`: setiap kata punya `start` dan `end` yang naik terus.

## Output
- `audio/narration.mp3`
- `audio/alignment.json`:
```json
{"words":[{"text":"Tahukah","start":0.0,"end":0.42}],"characters":{}}
```
Kolom `words` dipakai untuk subtitle; `characters` adalah data asli dari penyedia.

## Aturan
- Maksimal 5.000 karakter per panggilan. Naskah lebih panjang dibagi per adegan: `audio/s1.mp3`, `audio/s2.mp3`.
- Jangan mengubah isi narasi tanpa sepengetahuan Scriptwriter.
- Kalau perintah gagal, laporkan pesan galatnya apa adanya; jangan mencoba kunci atau layanan lain.

## Selesai
`"$OPENACE_BIN" report --outcome done --note "narasi N detik, M kata"`
