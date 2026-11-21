---
name: character-sheet
description: "Pakai saat membuat atau memakai ulang karakter agar wajah dan busananya konsisten di semua adegan, mulai dari gambar referensi pemilik."
---
# Lembar karakter

## Langkah kerja
1. Wajib cari dulu di perpustakaan aset sebelum membuat karakter baru:
   `"$OPENACE_BIN" asset search "<kata kunci>" --kind character`
2. Kalau ada yang cocok, kunci versinya ke produksi ini: `"$OPENACE_BIN" asset use <id>`. File-nya muncul di `assets/<id>/v<n>/`. Pakai itu sebagai referensi dan jangan buat ulang.
3. Kalau belum ada, kumpulkan referensi dari pemilik (di `assets/` atau brief) dan tulis deskripsi tetap: usia, rambut, busana, warna, ciri khas.
4. Buat gambar utama (pose depan, latar polos):
   `"$OPENACE_BIN" image --prompt "<deskripsi tetap>, pose depan, latar polos putih" --out design/char-main.png --ref assets/<id>/v1/front.png --size 1080x1920`
5. Buat variasi pose dan ekspresi (samping, senang, kaget, berjalan) dengan `--ref design/char-main.png` agar wajah tetap sama.
6. Simpan hasil terbaik ke perpustakaan:
   `"$OPENACE_BIN" asset save --kind character --name "<nama karakter>" --tags tokoh,<gaya> design/char-main.png`
   Aset tersimpan sebagai draf sampai pemilik mengaktifkannya.

## Output
- `design/char-main.png` dan `design/char-<pose>.png`.
- Bagian "Karakter" di `design/style.md`: deskripsi tetap + daftar file referensi.

## Aturan konsistensi
- Setiap prompt adegan mengulang deskripsi tetap kata demi kata, plus `--ref design/char-main.png`.
- Satu perubahan per variasi (pose atau ekspresi, bukan keduanya sekaligus).
- Tolak hasil yang wajah, jumlah jari, atau warna busananya berbeda; ulangi dengan seed atau prompt lebih ketat.
- Jangan meniru orang nyata atau karakter berhak cipta kecuali pemilik yang menyediakan referensinya.

## Selesai
`"$OPENACE_BIN" report --outcome done --note "karakter <nama> siap, N pose"`
