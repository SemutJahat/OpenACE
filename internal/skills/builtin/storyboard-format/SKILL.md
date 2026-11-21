---
name: storyboard-format
description: "Pakai saat membagi naskah menjadi adegan dan menulis script/storyboard.json dengan skema yang dibaca Designer, Narrator, dan Composer."
---
# Format storyboard

## Langkah kerja
1. Bagi naskah menjadi adegan 3 sampai 8 detik. Satu adegan, satu gagasan.
2. Beri `id` berurutan: `s1`, `s2`, dan seterusnya.
3. Isi `narration` dengan kalimat yang akan dibacakan, persis seperti di `script/script.md`.
4. Isi `onScreenText` dengan teks layar singkat (maks 8 kata). Boleh kosong `""`.
5. Isi `visual` dengan deskripsi gambar: subjek, aksi, latar, sudut kamera. Sebut nama tokoh persis seperti di naskah.
6. Hitung `durationSec` dari jumlah kata narasi (2,5 sampai 3 kata per detik), lalu jumlahkan. Total harus sesuai batas platform (lihat `platform-specs`).

## Output: `script/storyboard.json`
```json
{
  "scenes": [
    {
      "id": "s1",
      "durationSec": 4,
      "narration": "Tahukah kamu, madu tidak pernah basi?",
      "onScreenText": "Madu tidak pernah basi",
      "visual": "Close-up sendok madu menetes, latar dapur hangat, vertikal 9:16"
    }
  ]
}
```
Kolom wajib: `id` (string), `durationSec` (angka), `narration` (string), `onScreenText` (string), `visual` (string).

## Aturan
- JSON harus valid dan hanya berisi kolom di atas, tidak ada komentar.
- Jangan menaruh teks di `visual` yang harus muncul di layar; itu tugas `onScreenText`.
- Total `durationSec` dicocokkan dengan audio oleh Narrator, jadi jangan dibulatkan sembarangan.

## Selesai
`"$OPENACE_BIN" artifact put script/storyboard.json`
