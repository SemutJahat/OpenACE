---
name: content-blueprint
description: "Pakai saat membedah konten referensi (video atau post) menjadi blueprint: maksud, hook, struktur, tempo, gaya, dan nada yang bisa ditiru."
---
# Blueprint konten

## Langkah kerja
1. Ambil transkrip dan metadata sumber. Simpan transkrip utuh di `source/transcript.md`. Kalau ada video, catat waktu tiap perubahan adegan.
2. Tentukan maksud konten: menghibur, mengajari, atau menjual. Satu kalimat.
3. Bedah hook: apa yang muncul di 3 detik pertama, teks layarnya, dan kenapa orang bertahan.
4. Petakan struktur: hook, isi, puncak, penutup atau ajakan. Beri durasi tiap bagian.
5. Ukur tempo: jumlah kata per detik narasi, rata-rata durasi adegan, jumlah potongan.
6. Catat gaya visual (warna, tipografi, jenis gambar) dan nada bicara (santai, serius, lucu).
7. Pisahkan apa yang boleh dipakai ulang apa adanya (naskah, aset milik pemilik) dari yang hanya jadi inspirasi.

## Output wajib: `source/transcript.md` dan `source/blueprint.md`
`source/blueprint.md`:
```
# Blueprint: <judul sumber>
Sumber: <url> | Durasi: <detik> | Platform: <nama>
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
- Jangan menyalin naskah orang lain ke produksi kecuali pemilik menyuruhnya.

## Selesai
`"$OPENACE_BIN" artifact put source/transcript.md`
`"$OPENACE_BIN" artifact put source/blueprint.md`
`"$OPENACE_BIN" report --outcome done --note "blueprint selesai"`
