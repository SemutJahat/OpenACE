---
name: content-planning
description: "Pakai saat menyusun rencana konten beberapa hari ke depan untuk satu persona brand: judul dan goal per slot tanggal, tanpa mengulang judul lama, lalu menyimpannya lewat plan save."
---
# Perencanaan konten

Kerjakan dari bahan di folder `plan/`, lalu simpan rencananya dan tulis laporan.

## Langkah kerja
1. **Baca bahannya.** Baca `brief.md` (arahan pemilik), lalu `plan/persona.md`, `plan/copywriting.md` dan `plan/visual.md`. Dari persona, tangkap bahasa, suara, audiens, dan topik brand.
2. **Baca slotnya.** `plan/slots.json` berisi `[{"date": "YYYY-MM-DD", "count": N}]`. Tiap tanggal wajib punya tepat `count` item, tidak lebih dan tidak kurang.
3. **Baca judul lama.** `plan/previous.md` berisi judul yang sudah dipakai rencana lain untuk persona ini (bisa kosong atau tidak ada). Judul baru tidak boleh sama dengan judul di sana, juga tidak dengan judul lain di rencana ini.
4. **Susun item.** Tiap item punya `title` dan `goal`.
   - `title` (1-150 karakter) mengikuti pola hook dari `plan/copywriting.md`, dan cocok dengan gaya di `plan/visual.md`.
   - `goal` (1-500 karakter) menyatakan apa yang dipahami atau dilakukan penonton setelah menonton.
   - Tulis keduanya dalam bahasa persona, bukan bahasa skill ini.
   - Variasikan topik antar hari dan antar slot di hari yang sama.
5. **Tulis `plan/plan.json`:**
   ```json
   [{"date": "YYYY-MM-DD", "title": "...", "goal": "..."}]
   ```
   Pakai tanggal persis seperti di `slots.json`, satu objek per item.
6. **Simpan lewat server.** Jalankan `"$OPENACE_BIN" plan save --file plan/plan.json`. Server memeriksa dengan ketat: jumlah item per tanggal, tanggal di luar rentang, judul ganda (juga terhadap rencana lain persona ini, tanpa beda huruf besar-kecil dan spasi), dan batas panjang. Kalau ditolak, baca pesannya, perbaiki `plan/plan.json`, lalu jalankan perintah yang sama lagi sampai lolos.
7. **Lapor.** Setelah `plan save` berhasil: `"$OPENACE_BIN" report --outcome done --note "rencana konten tersimpan"`.

## Aturan
- Jangan mengarang tanggal di luar `slots.json`.
- Goal harus spesifik pada satu konten, bukan tujuan brand yang umum.
- Kalau bahan di `plan/` tidak lengkap atau tidak bisa dibaca, report blocked dengan alasannya.
