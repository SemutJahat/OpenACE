---
name: title-narration
description: "Pakai saat menulis narasi video dari judul dan hasil riset, beserta daftar sumbernya (script/narration.txt dan script/sources.json)."
---
# Narasi dari judul

## Langkah kerja
1. Baca `brief/item.md` (judul, `Goal:`, dan bila ada `Tanggal tayang:` dan `Arahan:`), `brief/persona.md`, `brief/copywriting.md`, dan `research/research.md`.
2. Tentukan target panjang dari `length` di `brief/copywriting.md`: short 15–30 detik, medium 30–60 detik, long 60–90 detik. Kalau `length` kosong atau lain, pakai 30–60 detik.
3. Hitung jumlah kata: target detik dikali 2,3 kata per detik. Contoh: 30–60 detik berarti sekitar 69–138 kata.
4. Tulis narasi dengan bahasa dan nada persona, mengikuti format di `brief/copywriting.md` (pembuka, isi, penutup). Pakai hanya fakta dari riset; patuhi `Goal:` dan `Arahan:`.
5. Tulis angka, singkatan, dan simbol seperti diucapkan (`2025` jadi "dua ribu dua puluh lima", `%` jadi "persen"). Satu kalimat per baris.
6. Hitung kata di `script/narration.txt` (`wc -w`). Di luar target? Pangkas atau tambah, ulangi sampai masuk rentang.
7. Kalau `brief/voice.txt` diawali `gemini:`, tulis juga `script/narration.json` (lihat "Naskah ekspresif" di bawah) setelah `script/narration.txt` selesai dan masuk rentang.
8. Tulis `script/sources.json`: hanya sumber yang benar-benar dipakai narasi, urut dari yang paling banyak dipakai, maksimal 5.

## Output
- `script/narration.txt`: teks narasi saja, tanpa judul, tanda waktu, catatan, atau tag.
- `script/narration.json`: hanya untuk suara Gemini, lihat di bawah.
- `script/sources.json`, ditampilkan sebagai judul dan situs:
```json
[{"title":"Judul artikel","site":"situs.com","url":"https://situs.com/artikel"}]
```
Larik kosong `[]` bila tidak ada sumber yang dipakai. Isi 0–5 butir, tiap butir punya `title`, `site`, dan `url`.

## Naskah ekspresif (hanya untuk suara Gemini)
Berlaku kalau `brief/voice.txt` diawali `gemini:`. `script/narration.txt` tetap ditulis seperti biasa (teks polos, tanpa tag). Tulis juga `script/narration.json`:
```json
{
  "style": "hangat, bercerita, sedikit antusias",
  "lines": [
    {"text": "Tahukah kamu <short pause> bahwa lebah bisa mengenali wajah?", "style": "penasaran, pelan"},
    {"text": "Ini bukan dongeng.", "style": "tegas"}
  ]
}
```
- `style` (wajib) adalah gaya dasar, diturunkan dari nada persona di `brief/persona.md` dan format di `brief/copywriting.md`.
- `lines[].style` (opsional) hanya untuk momen yang berubah emosinya: kejutan, ketegangan, humor, penutup.
- Tag yang boleh dipakai hanya: `<short pause>`, `<long pause>`, `<breath>`, `<laugh>`, `<chuckle>`, `<sigh>`, `<gasp>`. Pakai seperlunya, kira-kira maksimal satu tag per kalimat. Tag lain ditolak oleh alat.
- Gaya dibuat singkat, maksimal 8 kata.
- Setelah tag dibuang dan spasi dirapikan, `lines[].text` harus sama persis, baris per baris, dengan `script/narration.txt`. Periksa sebelum selesai; alat menolak kalau tidak cocok.
- Hitungan kata untuk target durasi memakai `script/narration.txt`, jadi tag tidak ikut terhitung.
- Tag hanya boleh ada di `script/narration.json`, jangan di `script/narration.txt`.

## Aturan
- Jangan menulis klaim yang tidak ada di `research/research.md`.
- Jangan menyalin kalimat sumber; tulis ulang dengan kata sendiri.
- Daftar sumber maksimal 5 dan tidak boleh memuat sumber yang tidak dipakai.
- Jangan memakai `openace fetch`; bahan sudah ada di folder riset.

## Selesai
`"$OPENACE_BIN" artifact put script/narration.txt`
`"$OPENACE_BIN" artifact put script/sources.json`
Kalau menulis `script/narration.json`: `"$OPENACE_BIN" artifact put script/narration.json`
`"$OPENACE_BIN" report --outcome done --note "narasi N kata, M sumber"`
