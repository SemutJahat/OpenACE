---
name: review-rubric
description: "Pakai saat menilai hasil akhir produksi (isi, visual, teknis) dengan rubrik tetap lalu menulis review.json berisi skor, keputusan lolos atau revisi, dan masalah per peran."
---
# Rubrik review

Kamu menilai, bukan memperbaiki. Hasil penilaianmu satu file: `review.json`.

## Langkah kerja
1. Daftar artefak dengan `"$OPENACE_BIN" artifact list`. Baca brief, `research/research.md`, `script/`, `design/style.md`, gambar di `design/`, dan referensi di `assets/` bila ada.
2. Cek teknis: jalankan `"$OPENACE_BIN" render probe --in renders/video.mp4` (untuk carousel, probe satu file di `slides/`). Perintah ini mencetak durasi, ukuran, fps, kodek, dan ada tidaknya audio.
   - Video harus punya audio. Video tanpa suara adalah masalah yang merusak.
   - Rasio video 9:16 (1080x1920). Carousel 4:5 (1080x1350) atau 1:1.
   - Durasi sesuai batas platform di skill `platform-specs`.
3. Cek visual: jalankan `"$OPENACE_BIN" render frames --in <file>` lalu lihat lembar kontaknya. Cari teks terpotong atau kecil, karakter yang berubah antar adegan, gambar yang menyimpang dari `design/style.md` atau referensi di `assets/`, dan subtitle yang tidak terbaca.
4. Cek isi: hook di 3 detik pertama, klaim punya sumber di riset, satu gagasan per adegan, sesuai brief, tanpa hak cipta atau klaim berbahaya.
5. Beri skor 1 sampai 5 untuk tiap aspek, lalu putuskan.

## Aspek
| Aspek | Yang diperiksa |
|---|---|
| isi | sesuai brief, hook kuat, klaim bersumber, alur jelas |
| visual | konsisten dengan gaya dan referensi, karakter sama, teks terbaca dan tidak terpotong |
| teknis | ada audio, rasio benar, durasi sesuai platform, file bisa diputar |

## Keputusan
- `lolos`: tiap aspek bernilai 3 ke atas dan tidak ada masalah yang merusak (tanpa suara, teks terpotong, rasio salah).
- `revisi`: selain itu. Wajib ada minimal satu masalah dengan peran yang bisa memperbaikinya.

## Output: `review.json`
```json
{
  "decision": "revisi",
  "scores": {"isi": 4, "visual": 2, "teknis": 5},
  "issues": [
    {"role": "designer", "target": "design/s3.png", "problem": "karakter berbeda dari referensi", "fix": "buat ulang s3 dengan --ref assets/<id>/ref.png"}
  ]
}
```
- `decision` hanya `lolos` atau `revisi`.
- `scores` wajib berisi `isi`, `visual`, dan `teknis`, masing-masing bilangan bulat 1 sampai 5.
- Tiap issue punya `role`, `problem`, dan `fix` yang terisi; `target` boleh dikosongkan. Satu peran per issue: kalau masalahnya ada di dua peran, tulis dua issue.
- `role` memakai ID peran yang punya tugas di produksi ini (mis. `scriptwriter`, `designer`, `narrator`, `composer`), jangan `reviewer`.
- `target` menunjuk file dan bagian yang tepat; `fix` menjelaskan cara memperbaikinya.
- Maksimal 256 KiB.

## Aturan
- Jangan mengubah file milik peran lain.
- Tulis hanya yang kamu periksa. Kalau ini review ulang, cek dulu apakah masalah di review sebelumnya sudah diperbaiki.

## Selesai
`"$OPENACE_BIN" artifact put review.json`
`"$OPENACE_BIN" report --outcome done --note "review: <lolos atau revisi>"`
