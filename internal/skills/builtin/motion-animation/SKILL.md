---
name: motion-animation
description: "Pakai saat membuat video motion graphics dengan Remotion dari storyboard bertimestamp: mengisi motion.json, menulis komponen adegan, dan merender komposisi Motion."
---
# Animasi motion graphics

## Langkah kerja
1. Baca `brief/visual.md` dan ambil fps dari bagian "# Frame rate (fixed)" (mis. "24 fps"). Tanpa bagian itu, pakai 30. fps harus bilangan bulat 24–60.
2. Warna: pakai warna di bagian `## Warna` `brief/persona.md`; bila kosong, pakai palet dari `brief/visual.md`.
   Urutkan `theme.colors` dengan aksen utama persona di depan: `colors[0]` adalah warna aksen (kata subtitle yang aktif dan sorotan), `colors[1]` adalah latar kartu "Sumber" dan adegan contoh (cadangan `#101820`).
   Jangan pakai `colors[0]` sebagai latar penuh adegan di belakang area subtitle: kata subtitle yang aktif memakai warna itu dan jadi tidak terbaca.
3. Font: pakai nama `- Judul:` dan `- Isi:` di bagian `## Font` `brief/persona.md` (heading dan body); bila kosong, ikuti font di gaya visual; bila keduanya tidak menyebut font, pakai `sans-serif`.
4. Tulis `remotion/src/data/motion.json` dari `script/storyboard.json`, `audio/alignment.json`, dan `script/sources.json`:
   `{"fps":30,"audio":"audio/narration.mp3","alignment":"audio/alignment.json","scenes":[{"id":"s1","start":0,"end":3.2}],"captions":{"enabled":true,"combineMs":800},"theme":{"colors":["#112233"],"headingFont":"Poppins","bodyFont":"Inter"},"logo":"brief/logo.png","sources":[{"title":"…","site":"…"}],"endCardSeconds":3.5}`
   Nilai `audio` adalah berkas audio narasi yang ada di `audio/` (`audio/narration.mp3` atau `audio/narration.wav`); cek dulu mana yang ada, contoh di atas memakai `audio/narration.mp3`.
   `captions` (`{"enabled":true,"combineMs":800}`) dan `endCardSeconds` (3.5) adalah nilai tetap: salin apa adanya. `sources` di sini hanya `title` dan `site` (tanpa `url`). Adegan harus bersambung dari 0 (`start` sama dengan `end` sebelumnya). `logo` hanya bila ada `brief/logo.*`. `sources` maksimal 5; tanpa sumber, tidak ada kartu penutup.
5. Tulis satu komponen per adegan di `remotion/src/scenes/` dan daftarkan di `src/scenes/index.ts` dengan kunci `id` adegan. Isi adegan dari `onScreenText` dan `visual` adegan itu di storyboard. Komponen menerima `{durationInFrames, theme}`. `Root.tsx` jangan disunting.
   Opsional: gambar atau tekstur latar boleh dibuat dengan `"$OPENACE_BIN" image` (simpan di `design/`, rujuk dengan `staticFile("design/<nama>.png")`).
6. Kerjakan satu adegan sekali, lalu cek: `"$OPENACE_BIN" render frames --composition Motion --at <detik>`. Perbaiki sebelum lanjut.
7. Render penuh: `"$OPENACE_BIN" render video --composition Motion`, lalu cek hasilnya dengan `"$OPENACE_BIN" render frames --in renders/video.mp4 --count 6`.
8. Laporkan font yang jatuh ke `sans-serif` (tidak termuat) di catatan akhir.

## Output
- `remotion/src/data/motion.json`, `remotion/src/scenes/*.tsx`, `src/scenes/index.ts`
- `renders/video.mp4`

## Aturan
- Subtitle kata per kata dan kartu "Sumber" digambar oleh komposisi sendiri dari alignment dan `sources`; jangan menulisnya di komponen adegan.
- Jangan menyunting `Root.tsx` atau file komposisi di luar `src/scenes/` dan `motion.json`.
- Render bisa makan beberapa menit: pakai batas waktu panjang (timeout Bash 1020000 ms). Kalau galat menyebut Remotion belum disiapkan, report blocked.

## Selesai
`"$OPENACE_BIN" report --outcome done --note "N adegan, D detik, fps F"`
