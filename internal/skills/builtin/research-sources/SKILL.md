---
name: research-sources
description: "Pakai saat mencari bahan konten dari makalah, cerita, berita, dan info terbaru sambil mencatat sumber yang bisa diperiksa ulang."
---
# Riset dan sumber

## Langkah kerja
1. Tulis ulang topik dan sudut pandang dalam satu kalimat. Kalau brief kurang jelas, tanya lewat `"$OPENACE_BIN" ask "..."`.
2. Cari minimal 5 sumber dari jenis berbeda: makalah atau data primer, berita terbaru, penjelasan ahli, dan satu sumber yang berseberangan.
3. Catat tiap klaim bersama sumbernya. Klaim tanpa sumber ditandai `(belum terverifikasi)`.
4. Utamakan sumber terbaru. Tulis tanggal terbit dan tanggal kamu mengaksesnya.
5. Pisahkan fakta, angka, dan opini. Angka harus lengkap dengan satuan dan tahun.
6. Pilih 3 sampai 5 fakta paling kuat sebagai bahan hook dan isi.

## Output: `research/research.md`
```
# Riset: <topik>
## Ringkasan (maks 5 kalimat)
## Fakta kunci
- <fakta> (sumber: [1])
## Sudut cerita yang disarankan
## Hal yang masih ragu
## Sumber
[1] <judul>, <penerbit>, <tanggal terbit>, <url>
```

## Aturan
- Jangan mengarang sumber, angka, atau kutipan.
- Kutipan langsung maksimal satu kalimat pendek; sisanya parafrase.
- Tandai konten yang punya hak cipta jelas supaya Scriptwriter tidak menyalinnya.

## Selesai
Simpan file lalu daftarkan: `"$OPENACE_BIN" artifact put research/research.md`.
Laporkan: `"$OPENACE_BIN" report --outcome done --note "riset selesai, N sumber"`.
