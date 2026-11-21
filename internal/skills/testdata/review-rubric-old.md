---
name: review-rubric
description: "Pakai saat menilai hasil produksi (naskah, visual, audio, video) dengan rubrik tetap dan menulis review.json berisi skor, temuan, dan keputusan."
---
# Rubrik review

## Langkah kerja
1. Daftar semua artefak produksi dengan `"$OPENACE_BIN" artifact list`, lalu ambil yang perlu dengan `"$OPENACE_BIN" artifact get <path>`.
2. Cocokkan hasil dengan brief pemilik dan batas di skill `platform-specs`.
3. Beri skor 1 sampai 5 untuk tiap kriteria di bawah. Skor di bawah 3 wajib disertai temuan konkret.
4. Putuskan: `approve` (semua kriteria 3 ke atas, rata-rata minimal 4), `revise` (ada perbaikan jelas), atau `reject` (menyimpang dari brief).

## Kriteria
| Kriteria | Yang diperiksa |
|---|---|
| hook | 3 detik pertama menarik dan jelas |
| akurasi | klaim punya sumber di `research/research.md` |
| alur | satu gagasan per adegan, durasi sesuai platform |
| visual | konsisten dengan `design/style.md`, karakter sama, teks terbaca |
| audio | narasi jelas, durasi cocok dengan storyboard, alignment rapi |
| kepatuhan | tidak ada hak cipta atau klaim berbahaya, sesuai brief |

## Output: `review.json`
```json
{
  "decision": "revise",
  "average": 3.8,
  "scores": {"hook": 4, "akurasi": 5, "alur": 3, "visual": 4, "audio": 4, "kepatuhan": 5},
  "findings": [
    {"criterion": "alur", "target": "script/storyboard.json#s3", "problem": "adegan 14 detik", "fix": "pecah jadi dua adegan"}
  ]
}
```

## Aturan
- Temuan harus menunjuk file dan bagian yang tepat, plus cara memperbaikinya.
- Jangan mengubah file orang lain; tugasmu menilai.
- Tulis hanya apa yang kamu periksa. Bagian yang belum ada ditulis "belum ada", bukan dinilai.

## Selesai
`"$OPENACE_BIN" artifact put review.json`
`"$OPENACE_BIN" report --outcome done --note "review: revise, rata-rata 3.8"`
