---
name: content-blueprint
description: "Pakai saat membedah konten referensi (tautan YouTube, TikTok, Instagram, atau video unggahan pemilik) menjadi transkrip dan blueprint: maksud, hook, struktur, tempo, gaya, dan nada yang bisa ditiru."
---
# Blueprint konten

## Langkah kerja
1. Untuk tiap tautan referensi di brief, jalankan `"$OPENACE_BIN" fetch <url>`. Hasilnya masuk ke `source/<platform>-<id>/`; baris pertama keluarannya adalah folder itu, lalu `transcript: captions|auto-captions|stt|none`.
2. Untuk tiap video unggahan pemilik (`source/lokal-*/video.*`), jalankan `"$OPENACE_BIN" transcribe <path video>`. Transkripnya ditulis di folder video itu. Unggahan pemilik milik pemilik sendiri, jadi tidak perlu ditandai "dari luar".
3. Baca `meta.json` (judul, kreator, durasi, tag, hashtag, tanggal ambil) dan `transcript.json` (`segments` dengan `start`, `end`, `text` dalam detik) di tiap folder.
4. Tentukan maksud konten: menghibur, mengajari, atau menjual. Satu kalimat.
5. Bedah hook: apa yang muncul di 3 detik pertama, teks layarnya, dan kenapa orang bertahan.
6. Petakan struktur (hook, isi, puncak, penutup atau ajakan) dengan durasi tiap bagian, lalu ukur tempo: kata per detik, rata-rata durasi adegan, jumlah potongan.
7. Catat gaya visual (warna, tipografi, jenis gambar) dan nada bicara (santai, serius, lucu).

## Output wajib
`source/transcript.md`: judul, kreator, dan URL di atas, lalu satu segmen per baris dengan format `[m:ss] teks`. Untuk beberapa sumber, beri satu bagian per sumber.
```
# <judul> | <kreator> | <url>
[0:00] teks segmen pertama
[0:02] teks segmen kedua
```

`source/blueprint.md`:
```
# Blueprint: <judul sumber>
Sumber: <url> | Durasi: <detik> | Platform: <nama>
## Asal
URL: <url> | Kreator: <nama> | Diambil: <tanggal dari fetchedAt>
## Maksud
## Hook (0-3 detik)
## Struktur
| Bagian | Mulai-selesai | Isi |
## Tempo
## Gaya visual
## Nada
## Yang bisa dipakai ulang
## Yang harus dibuat baru
```

## Aturan
- Tulis temuan, bukan opini. Sertakan waktu (detik) sebagai bukti.
- Naskah dan aset asli boleh disalin apa adanya bila berguna. Tandai tiap bagian yang diambil dari luar dengan `Diambil dari luar: <url>`.
- Kalau `fetch` gagal karena yt-dlp belum dipasang, report blocked dengan pesan agar pemilik memasangnya di halaman Agent.
- Kalau video lebih dari 20 menit, ambil meta dan subtitle saja: `"$OPENACE_BIN" fetch <url> --meta --transcript`.
- `fetch` bisa makan waktu sampai 15 menit dan `transcribe` sampai 7 menit. Pakai batas waktu perintah yang panjang.

## Selesai
`"$OPENACE_BIN" artifact put source/transcript.md`
`"$OPENACE_BIN" artifact put source/blueprint.md`
`"$OPENACE_BIN" report --outcome done --note "blueprint selesai"`
