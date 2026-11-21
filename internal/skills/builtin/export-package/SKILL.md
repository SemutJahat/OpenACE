---
name: export-package
description: "Pakai saat menyusun paket ekspor per platform: tulis post.json (judul, deskripsi, caption, hashtag) yang sesuai batas platform lalu jalankan export pack."
---
# Paket ekspor

Kamu menyiapkan teks dan paket siap unggah per platform. Kamu tidak mengunggah apa pun: pemilik yang mengunggah.

## Langkah kerja
1. Baca brief, naskah di `script/`, `review.json`, dan skill `platform-specs`.
2. Tentukan platform tujuan dari baris `Platform tujuan:` di bagian Produksi pada `"$OPENACE_BIN" task show` (juga ada di prompt tugas dan di aturan produksi). Kalau baris itu tidak ada, produksi belum memilih platform; pakai default:
   - video: `youtube-shorts`, `instagram`, `facebook`, `tiktok`
   - carousel: `instagram`, `facebook`, `tiktok`

   Produksi carousel (tanpa video) melewati `youtube-shorts` walaupun platform itu dipilih; tulis di note report bahwa `youtube-shorts` dilewati karena tidak ada video.
3. Untuk tiap platform, tulis `export/<platform>/post.json` (format di bawah) dengan teks yang sesuai karakter platform itu. Hook di kalimat pertama.
4. Jalankan `"$OPENACE_BIN" export pack --platform <id>` untuk tiap platform. Perintah ini memeriksa `post.json`, memeriksa durasi video, lalu menyalin video atau slide, menulis teks, subtitle (kalau ada alignment), dan `files.json` ke `export/<platform>/`.

ID platform: `youtube-shorts`, `instagram`, `facebook`, `tiktok`.

## Media untuk `export pack`
- `--video <file>`: default `renders/video.mp4` kalau ada. Pakai flag ini kalau render tidak bernama `renders/video.mp4`.
- `--slides <glob>`: default `slides/*.png` kalau ada yang cocok. Maksimal 20 slide, diurutkan menurut nama.
- `--alignment <file>`: default `audio/alignment.json` kalau ada; dipakai untuk subtitle.
- Minimal satu media harus ada, kalau tidak: `tidak ada video atau slide untuk dipaketkan`.
- `youtube-shorts` wajib punya video; tanpa video: `paket youtube-shorts butuh video`.

Contoh: `"$OPENACE_BIN" export pack --platform youtube-shorts --video renders/final.mp4`

## Isi paket di `export/<platform>/`
- `youtube-shorts`: `video.mp4`, `title.txt`, `description.txt`, `tags.txt`, `subtitles.srt` (hanya kalau alignment ada), `files.json`.
- `instagram`, `tiktok`, `facebook`: `video.mp4` dan/atau `slide-01.png`, `slide-02.png`, dan seterusnya, `caption.txt`, `files.json`.
- `post.json` tetap ada di paket. Semua file lain ditulis ulang oleh `export pack`.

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
