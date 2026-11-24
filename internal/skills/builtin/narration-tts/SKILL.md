---
name: narration-tts
description: "Pakai saat mengubah naskah menjadi audio narasi (MP3 untuk ElevenLabs, WAV untuk Gemini) dengan timestamp per kata (alignment.json) lewat perintah openace tts."
---
# Narasi TTS

## Langkah kerja
1. Lihat suara yang tersedia: `"$OPENACE_BIN" tts voices`. Kolomnya `voice_id`, nama, label. Pakai suara default kalau pemilik tidak menyebut yang lain.
2. Kalau `brief/item.md` ada (alur Judul ke Video), narasi sudah ditulis Penulis Narasi: pakai `script/narration.txt` apa adanya. Kalau tidak ada, ambil narasi dari `script/storyboard.json` (kolom `narration`, urut `id`) dan gabung menjadi `script/narration.txt`, juga saat file itu sudah ada. Satu kalimat per baris.
3. Bersihkan teks: tulis angka, singkatan, dan simbol dengan ejaan yang diucapkan (`2025` jadi "dua ribu dua puluh lima", `%` jadi "persen").
4. Baca `brief/voice.txt`. Buat audio dan alignment dalam satu panggilan:
   - Suara ElevenLabs (isi tidak diawali `gemini:`, atau tidak ada suara Gemini): `"$OPENACE_BIN" tts --in script/narration.txt --out audio/narration.mp3 --alignment audio/alignment.json`
   - Suara Gemini (isi diawali `gemini:`): `"$OPENACE_BIN" tts --in script/narration.json --out audio/narration.wav --alignment audio/alignment.json --voice $(cat brief/voice.txt)`
   Untuk ElevenLabs, kalau `brief/voice.txt` ada dan tidak kosong, tambahkan `--voice $(cat brief/voice.txt)`. Pakai `--voice <voice_id>` untuk suara tertentu lain.
   Path audio sebenarnya diambil dari `out` di respons alat (ekstensi bisa disesuaikan alat dengan penyedia suara), dan dipakai di langkah berikutnya.
   `openace tts` bisa makan waktu sampai 4 menit: jalankan dengan batas waktu perintah yang panjang (mis. timeout Bash 660000 ms). Kalau perintah terpotong, cek dulu `"$OPENACE_BIN" artifact list` atau apakah file audio narasi sudah ada sebelum mengulang.
   Cadangan untuk suara Gemini:
   - `script/narration.json` tidak ada: buat sendiri dari `script/narration.txt`, dengan kata yang persis sama. Gaya dasar (`style`) diambil dari nada persona di `brief/persona.md`, tambahkan gaya per baris (`lines[].style`) di momen yang berubah emosinya, dan tag jeda seperlunya (tag yang boleh: `<short pause>`, `<long pause>`, `<breath>`, `<laugh>`, `<chuckle>`, `<sigh>`, `<gasp>`; kira-kira maksimal satu per kalimat; gaya maksimal 8 kata). Isi narasi tidak berubah. Tag hanya di `script/narration.json`, jangan di `script/narration.txt`.
   - Alat menolak dengan `narration.json tidak sama dengan narration.txt`: `script/narration.txt` adalah sumber kebenaran. Susun ulang `lines[].text` dari baris `script/narration.txt`, pertahankan gaya dan tag yang masih cocok, lalu ulangi perintah sekali. Kalau masih ditolak, report `partly` dengan pesan galatnya.
   - `brief/voice.txt` kosong atau tidak ada: panggil tanpa `--voice` (dengan `--in script/narration.txt`, kecuali `script/narration.json` memang ada dan suaranya Gemini); server memakai suara default `tts.voice`.
5. Periksa durasi file audio narasi (`.mp3` atau `.wav`). Kalau `brief/item.md` ada, bandingkan hanya dengan panjang target di `brief/item.md` dan `brief/copywriting.md` (short 15–30 detik, medium 30–60, long 60–90, selain itu 30–60), jangan dengan `script/storyboard.json` yang sudah ada (storyboard dibuat sesudah suara); selisih lebih dari 10 persen: laporkan ke Penulis Narasi dan report `partly`. Kalau tidak ada, bandingkan dengan total `durationSec` storyboard; selisih lebih dari 10 persen berarti naskah perlu dipangkas atau tempo diatur, laporkan ke Scriptwriter.
6. Dengarkan atau cek `audio/alignment.json`: setiap kata punya `start` dan `end` yang naik terus.

## Output
- `audio/narration.mp3` (ElevenLabs) atau `audio/narration.wav` (Gemini)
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
