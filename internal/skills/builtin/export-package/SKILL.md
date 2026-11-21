---
name: export-package
description: "Pakai saat menyusun paket ekspor per platform: tulis post.json (judul, deskripsi, caption, hashtag) yang sesuai batas platform lalu jalankan export pack."
---
# Paket ekspor

Kamu menyiapkan teks dan paket siap unggah per platform. Kamu tidak mengunggah apa pun: pemilik yang mengunggah.

## Langkah kerja
1. Baca brief, naskah di `script/`, `review.json`, dan skill `platform-specs`.
2. Tentukan platform tujuan dari daftar platform produksi (`"$OPENACE_BIN" task show`). Kalau daftarnya kosong, pakai default:
   - video: `youtube-shorts`, `instagram`, `facebook`, `tiktok`
   - carousel: `instagram`, `facebook`, `tiktok`
3. Untuk tiap platform, tulis `export/<platform>/post.json` (format di bawah) dengan teks yang sesuai karakter platform itu. Hook di kalimat pertama.
4. Jalankan `"$OPENACE_BIN" export pack --platform <id>` untuk tiap platform. Perintah ini memeriksa `post.json`, memeriksa durasi video, lalu menyalin video atau slide, menulis teks, subtitle (kalau ada alignment), dan `files.json` ke `export/<platform>/`.

ID platform: `youtube-shorts`, `instagram`, `facebook`, `tiktok`.

## Format `post.json`
Maksimal 64 KiB, UTF-8. Field lain ditolak. Panjang dihitung dalam karakter (rune).

### `youtube-shorts`
```json
{
  "title": "Kenapa langit biru?",
  "description": "Jawaban singkat dalam 30 detik.\n\nSumber: NASA.",
  "tags": ["sains", "langit", "shorts"]
}
```
- `title` wajib, 1 sampai 100 karakter.
- `description` maksimal 5000 byte.
- Jangan pakai `<` atau `>` di `title` maupun `description`.
- Tiap tag 1 sampai 100 karakter dan tanpa koma. Panjang semua tag ditambah satu per pemisah maksimal 500.

### `instagram`, `tiktok`, `facebook`
```json
{
  "caption": "Kenapa langit biru? Ini jawabannya.",
  "hashtags": ["sains", "langit", "faktaunik"]
}
```
- `caption` wajib dan tidak kosong.
- Hashtag ditulis tanpa `#`. Tiap hashtag 1 sampai 100 karakter dan tanpa spasi, koma, atau `#`.
- Panjang `caption` + dua baris baru + hashtag (masing-masing diberi `#`, dipisah spasi) maksimal 2200 karakter.
- Instagram: maksimal 30 hashtag.

## Durasi maksimal video (detik)
`youtube-shorts` 180, `instagram` 180, `facebook` 90, `tiktok` 600. Video yang lebih panjang ditolak dan tidak dipotong; minta Composer atau Scriptwriter memperpendek.

## Kalau pack menolak
Galat berbentuk `post.json tidak sah: title lebih dari 100 karakter` menyebut field dan batasnya. Perbaiki `post.json` sesuai pesan itu, lalu jalankan `export pack --platform <id>` lagi. Ulangi sampai berhasil; paket baru dianggap selesai kalau pack sukses.

## Aturan
- Jangan mengunggah ke platform mana pun dan jangan mengirim apa pun keluar.
- Jangan menyunting file paket selain `post.json`: `video.mp4`, `slide-*.png`, `caption.txt`, `title.txt`, `files.json`, dan lainnya ditulis oleh `export pack`.
- Jangan mengarang klaim yang tidak ada di naskah atau riset.

## Selesai
`"$OPENACE_BIN" report --outcome done --note "paket: youtube-shorts, instagram"` (tulis platform yang benar-benar kamu paketkan).
