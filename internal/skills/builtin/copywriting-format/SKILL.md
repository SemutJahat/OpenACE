---
name: copywriting-format
description: "Pakai saat membedah naskah video referensi (tautan atau unggahan pemilik) menjadi format copywriting yang bisa dipakai ulang, lalu menyimpannya ke Master Data tanpa duplikat."
---
# Format copywriting

Kerjakan satu video demi satu video, lalu tulis laporan di akhir.

## Langkah kerja
1. **Ambil transkrip.** Baca `brief.md` dan daftar sumbernya. Untuk tiap tautan, jalankan `"$OPENACE_BIN" fetch <url> --meta --transcript`. Baris pertama keluaran `fetch` adalah folder sumber. Untuk tiap video unggahan, jalankan `"$OPENACE_BIN" transcribe <path video>` dengan berkas `source/lokal-*/video.*`; folder sumbernya adalah `source/lokal-*`, folder yang berisi `meta.json`.
2. **Lewati video yang sudah dikenal.** Jalankan `"$OPENACE_BIN" copywriting check <folder sumber>`. Kalau hasilnya bukan `baru`, catat `dilewati: sudah dianalisis` dan lanjut ke video berikutnya.
3. **Tulis formatnya** di `analysis/<folder>/format.md` dengan bagian berikut, berurutan:
   - Ringkasan
   - Hook (3 detik pertama)
   - Struktur per bagian dengan timing
   - Pola kalimat dan gaya bahasa
   - Emosi/pemicu
   - CTA
   - Panjang dan tempo
   - Template isian
   - Contoh singkat
4. **Tulis signature dan transkrip.**
   - `analysis/<folder>/signature.json` berisi lima kunci: `hookType`, `structure` (daftar nama bagian berurutan), `ctaPattern`, `persuasion`, `length` (`short`, `medium`, atau `long`).
   - `analysis/<folder>/transcript.md` berisi satu segmen per baris: `[m:ss] teks`.
5. **Bandingkan dengan koleksi.** Jalankan `"$OPENACE_BIN" copywriting list --signatures`. Sama berarti hook type sama, urutan bagian (beat) sama, dan pola CTA sama (abaikan beda huruf besar-kecil dan spasi).
6. **Lewati atau simpan.**
   - Kalau sama: `"$OPENACE_BIN" copywriting skip --source <folder> --same-as <id>`.
   - Kalau beda: `"$OPENACE_BIN" copywriting save --source <folder> --name "<nama pola>" --language <kode> --signature analysis/<folder>/signature.json --format analysis/<folder>/format.md --transcript analysis/<folder>/transcript.md`.
   - Beri nama sesuai polanya (mis. "Hook pertanyaan, 3 poin, CTA komentar"), jangan sesuai topiknya.
7. **Tulis laporan.** `analysis/report.md` memuat satu baris per video: `tersimpan: <nama>`, `dilewati: sudah dianalisis`, `dilewati: sama dengan <nama>`, atau `gagal: <alasan>`.

## Aturan
- Tulis temuan dengan bukti waktu (detik), bukan opini.
- Video yang gagal diambil jangan menghentikan yang lain: catat `gagal: <alasan>` dan lanjut.
- Kalau `fetch` gagal karena yt-dlp belum dipasang, report blocked dengan pesan agar pemilik memasangnya di halaman Agent.
- `fetch` bisa makan waktu sampai 15 menit dan `transcribe` sampai 7 menit. Pakai batas waktu perintah yang panjang.

## Selesai
`"$OPENACE_BIN" artifact put analysis/report.md`
`"$OPENACE_BIN" report --outcome done --note "analisis copywriting selesai"`
