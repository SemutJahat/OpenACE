---
name: platform-specs
description: "Pakai saat perlu batas durasi, rasio, ukuran, dan panjang caption per platform (TikTok, Instagram Reels, YouTube Shorts, Facebook Reels, carousel) sebelum menulis atau merender."
---
# Spesifikasi platform

Angka ini pedoman praktis, bukan janji dari platform. Platform bisa mengubahnya; kalau pemilik menyebut angka lain, ikuti pemilik.

## Video vertikal
| Platform | Rasio dan resolusi | Durasi disarankan | Durasi maksimal | Caption |
|---|---|---|---|---|
| TikTok | 9:16, 1080x1920 | 21-45 detik | 10 menit | sekitar 2.200 karakter |
| Instagram Reels | 9:16, 1080x1920 | 15-30 detik | 3 menit | 2.200 karakter, hashtag maks 30 |
| YouTube Shorts | 9:16, 1080x1920 | 30-55 detik | 3 menit | judul 100 karakter |
| Facebook Reels | 9:16, 1080x1920 | 15-30 detik | 90 detik | 2.200 karakter |

## Carousel
| Platform | Rasio dan resolusi | Jumlah slide | Caption |
|---|---|---|---|
| Instagram | 4:5, 1080x1350 | 2-20, ideal 6-10 | 2.200 karakter |
| LinkedIn | 1:1 atau 4:5 | ideal 6-10 | sekitar 3.000 karakter |

## Teknis video
- Kodek H.264, audio AAC, 30 fps, ukuran file di bawah 100 MB.
- Area aman: sisakan 150 px atas, 250 px bawah, dan 80 px kiri-kanan bebas dari teks penting karena tertutup antarmuka aplikasi.
- Teks layar minimal 48 px dengan kontras 4,5:1.
- Subtitle selalu ada: banyak orang menonton tanpa suara.

## Cara memakai
1. Tanya atau baca platform tujuan di brief. Kalau tidak disebut, pakai batas paling ketat (Reels, 30 detik).
2. Scriptwriter: total `durationSec` di storyboard harus di bawah durasi disarankan.
3. Composer: render sesuai resolusi dan rasio tabel.
4. Publisher: tulis caption di bawah batas karakter, hook di 125 karakter pertama.

Simpan ringkasan pilihan di catatan laporan: `"$OPENACE_BIN" report --outcome done --note "target TikTok 9:16, 35 detik"`.
