# Temuan spike Remotion

Tanggal: 2026-11-21. Mesin: macOS arm64.

## Versi
- Node v26.8.2, npm 11
- remotion, @remotion/cli, @remotion/bundler: 4.0.545
- react / react-dom: versi terbaru saat `npm i`; typescript terpasang (tsc lolos tanpa error)

## Chrome Headless Shell
- Diunduh otomatis pada render pertama dari `https://remotion.media/chromium-headless-shell-mac-arm64-158.0.8127.2.zip` (sekitar 140 MB).
- Disimpan di `node_modules/.remotion/chrome-headless-shell/mac-arm64/` (di dalam proyek, bukan di home). Karena itu ikut hilang bila `node_modules` dihapus, dan di server/CI harus diunduh ulang atau di-cache.

## Waktu render
- Render pertama (termasuk bundling + unduh Chrome): 36,9 detik total.
- Render berikutnya (Chrome sudah ada): sekitar 4,7 detik untuk 90 frame (3 detik, 1080x1920, 30 fps), 385,8 kB.

## Bukti tanpa ffmpeg sistem
- Render ulang dengan `PATH=<dir berisi symlink node>:/usr/bin:/bin` (tanpa `/opt/homebrew/bin`); `which ffmpeg ffprobe` kosong. Render tetap sukses (`Encoded 90/90`, `out/short.mp4`).
- Catatan: percobaan awal keliru karena `node` sendiri ada di `/opt/homebrew/bin`, sehingga ffmpeg Homebrew masih terlihat. Dibetulkan dengan symlink `node` di folder terpisah.
- Remotion membawa binary ffmpeg/ffprobe sendiri (paket `@remotion/compositor-darwin-arm64`), jadi ffmpeg sistem tidak diperlukan.

## Hasil ffprobe (`npx remotion ffprobe out/short.mp4`)
- Durasi 00:00:03.01, bitrate total 1026 kb/s
- Stream #0:0: Video h264 (avc1), yuv420p, 1080x1920, SAR 1:1 DAR 9:16, 30 fps
- Stream #0:1: Audio aac (mp4a), 48000 Hz, stereo, 317 kb/s
- ffprobe bawaan Remotion: versi n7.1 (build khusus, libx264/aac/libfdk_aac tersedia).

## Kendala
- npm menampilkan peringatan `install-scripts` untuk esbuild postinstall (belum di-allow); tidak menghalangi render.
- `say` menghasilkan WAV LEF32@22050 (mono) yang diterima `<Audio>`; audio ditransrode ke AAC 48 kHz stereo.
- `alignment.json` diisi manual (kira-kira), subtitle per kata ditampilkan satu kata sekaligus.
- Nama paket di package.json default (`remotion`) bentrok secara nama dengan dependensi `remotion`; sebaiknya diganti pada proyek sungguhan.

## Sisa pekerjaan (plan 4)
- Linux belum diuji di spike ini: perlu cek unduhan Chrome Headless Shell dan dependensi sistem (libnss3, dll.), binary compositor linux, dan performa render.
- Putuskan lokasi cache Chrome (`browserExecutable` atau `npx remotion browser ensure`) untuk deployment.
