# Temuan template Remotion (Plan 4, Task 1)

Tanggal: 2026-11-21. macOS arm64, Node v26.8.2, Remotion 4.0.545.

## Hasil uji nyata (testdata/)
- `video`: MP4 h264 yuv420p 1080x1920 30 fps + aac 48 kHz stereo (`npx remotion ffprobe`), 159 frame untuk dua adegan 2,5 s + 2,8 s. Event progres: `bundling` -> `rendering` -> `encoding` -> `done`.
- `still` (`Slide`, index 1): PNG 1080x1350. `stills` (frame 0, 45, scale 0,25): dua PNG 270x480.
- Subtitle tersorot per kata, teks layar dan subtitle di dalam safe zone (250 px atas, 420 px bawah, 80 px samping).

## Waktu
- Render pertama (bundling + unduh Chrome Headless Shell): sekitar 37 detik.
- Render berikutnya, 5,3 detik video: sekitar 11 detik total (bundling ikut dihitung; bundle dibuat ulang tiap panggilan).

## Chrome Headless Shell
- Lokasi: `<template>/node_modules/.remotion/chrome-headless-shell/mac-arm64/chrome-headless-shell-mac-arm64/` (di dalam `node_modules` template, bukan di home). Ikut hilang bila `node_modules` dihapus.

## Symlink `node_modules` (Step 6): BERHASIL
- Salinan `src/`, `package.json`, `tsconfig.json`, `remotion.config.ts` di folder lain (`out/prod/remotion/`) dengan `node_modules` berupa symlink ke `node_modules` template. `render.mjs` dijalankan dari `<template>/scripts/` dengan **cwd = folder template**, `entry` menunjuk ke `src/index.ts` salinan, `publicDir` terpisah. Hasil: sukses, MP4 454 KB, 11,5 detik, Chrome yang sama dipakai (tidak diunduh ulang).
- **Syarat cwd:** dengan cwd lain (mis. `/`) render gagal: `ENOENT: mkdir '/.remotion'`. Remotion memakai cwd untuk menemukan folder `.remotion`/Chrome, jadi sisi Go wajib menjalankan proses dengan `cmd.Dir = <home>/remotion-template`.
- `render.mjs` harus dijalankan dari salinan template bersama (import `@remotion/*` diselesaikan relatif ke lokasi skrip), bukan dari salinan produksi.

## Catatan
- Data komposisi (`video`, `carousel`) dioper lewat `inputProps` (`{"video":{...}}`, `{"carousel":{...},"index":n}`); tanpa inputProps dipakai `src/data/*.json` sebagai default.
- npm memberi peringatan `install-scripts` untuk esbuild; tidak menghalangi render.
- Linux belum diuji.
