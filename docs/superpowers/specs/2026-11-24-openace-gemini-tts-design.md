# OpenACE: suara narasi Gemini (ekspresif)

Status: rancangan disetujui pemilik 2026-11-24 ("Per persona", "Sudah sesuai"). Dikerjakan sebelum bagian C.

## Maksud

Narasi video bisa dibuat dengan Gemini TTS, model `gemini-3.8-flash-tts`, di samping ElevenLabs. Pemilik ingin
narasinya **ekspresif**, bukan datar: nada, tempo, jeda, dan emosi mengikuti isi kalimat.

## Tujuan

- Persona bisa memakai suara Gemini atau ElevenLabs. Penyedia dipilih **per persona**, bersama suaranya.
- Narasi Gemini diarahkan dengan gaya bicara: satu gaya dasar untuk seluruh narasi, gaya per kalimat, dan tag
  ekspresi di dalam teks.
- Langkah sesudah suara tidak berubah. Storyboard, subtitle, dan Animator tetap membaca `audio/alignment.json` dengan
  format yang sama.

## Bukan tujuan

- Mengubah jalur ElevenLabs. Persona yang memakai suara ElevenLabs berjalan persis seperti sekarang.
- Narasi multi-pembicara (dialog dua suara).
- Gaya atau tag untuk ElevenLabs, misalnya tag model eleven_v3.
- Suara kustom atau kloning suara Gemini.

## Anti-tujuan

- Subtitle menampilkan tag (`<laugh>`) atau ejaan hasil dengar Scribe yang berbeda dari naskah.
- Persona lama berhenti jalan atau harus disunting ulang.
- Agent pernah melihat kunci API.

## Fakta API Gemini TTS (dokumentasi resmi, dibaca 2026-11-24)

- **Endpoint:** `POST https://generativelanguage.googleapis.com/v1beta/interactions` dengan header `x-goog-api-key`.
  Untuk tes, base URL bisa diganti lewat `Config`, seperti `TTSBaseURL`.
- **Body:**
  - `model`;
  - `input: [{"type":"user_input","content":[{"type":"text","text":"…","annotations":[{"type":"speech_metadata","style":"…"}]}]}]`;
  - `response_format: {"type":"audio"}`;
  - `generation_config: {"speech_config":[{"voice":"Kore"}]}`.
- **Respons:**
  - audio base64 ada di `steps[].content[].data`;
  - bentuk bawaannya WAV lengkap (RIFF), 24 kHz, 16-bit, mono;
  - API tidak memberi timestamp kata.
- **Ekspresi:**
  - `speech_metadata.style` berisi gaya bebas, misalnya "berbisik tegang";
  - tag bersudut di dalam teks, misalnya `<laugh>`, `<sigh>`, `<gasp>`, `<breath>`, `<short pause>`, `<long pause>`;
  - dokumentasi menyarankan gaya singkat, bukan blok "director's notes" panjang, karena itu membuat suara bergeser.
- **Suara bawaan (30):** Zephyr, Puck, Charon, Kore, Fenrir, Leda, Orus, Aoede, Callirrhoe, Autonoe, Enceladus,
  Iapetus, Umbriel, Algieba, Despina, Erinome, Algenib, Rasalgethi, Laomedeia, Achernar, Alnilam, Schedar, Gacrux,
  Pulcherrima, Achird, Zubenelgenubi, Vindemiatrix, Sadachbia, Sadaltager, Sulafat. Masing-masing punya deskripsi satu
  kata dari dokumentasi (Bright, Upbeat, Informative, Firm, …). API tidak menyediakan daftar, jadi daftarnya ditulis di
  kode.
- **Bahasa:** bahasa Indonesia didukung.
- **Batas input:** tidak disebut. OpenACE memakai batas yang sama dengan ElevenLabs, 5.000 karakter teks yang diucapkan
  per panggilan.

## Pendekatan yang dipertimbangkan

1. **Penyedia per persona (dipilih pemilik).** Persona menyimpan penyedia dan suaranya, dan halaman Agent menyimpan
   default. Penyedia memang harus ikut tersimpan bersama suaranya, karena ID suara ElevenLabs tidak berlaku di Gemini.
2. **Satu sakelar global.** Lebih sederhana, tetapi semua persona harus memilih ulang suaranya setiap kali penyedia
   diganti. Ditolak.

**Timestamp untuk audio Gemini:**
- **ElevenLabs Scribe (dipilih).** Kliennya sudah ada (`internal/tools/stt`), jadi tidak perlu alat baru. Konsekuensinya
  kunci ElevenLabs tetap diperlukan.
- **Whisper lokal.** Ditolak karena butuh pemasangan alat baru.
- **Model Gemini untuk transkripsi.** Ditolak karena timestamp-nya tidak bisa diandalkan.

## Rancangan

### Rujukan suara

Satu string menyatakan penyedia dan suara:

- `gemini:<Nama>` untuk suara Gemini, misalnya `gemini:Kore`;
- string lain diperlakukan sebagai voice ID ElevenLabs. Ini sama dengan nilai yang tersimpan sekarang, jadi data lama
  tetap sah tanpa migrasi;
- `elevenlabs:<id>` juga diterima dan berarti hal yang sama.

String ini dipakai di empat tempat:
- `identity.voice` persona;
- pengaturan `tts.voice`;
- `brief/voice.txt`;
- `openace tts --voice`.

Nama suara Gemini dicocokkan dengan daftar 30 suara tanpa memedulikan huruf besar-kecil. Nama yang tidak dikenal
menghasilkan 400 `suara Gemini tidak dikenal: <nama>`.

### Pengaturan (halaman Agent, kartu "Suara narasi")

- **Voice default:** dari isian teks bebas menjadi pemilih berisi suara Gemini dan suara ElevenLabs, sama seperti
  pemilih di form Persona. Nilainya tetap disimpan di `tts.voice`.
- **Model TTS** (`tts.model`) tetap untuk ElevenLabs. Labelnya menjadi "Model TTS ElevenLabs".
- **Isian baru "Model TTS Gemini"** disimpan di pengaturan `tts.gemini.model`, dengan default `gemini-3.8-flash-tts`.
- **Model transkripsi** (`stt.model`) tetap. Isian ini juga dipakai untuk timestamp audio Gemini.

### Daftar suara

- `GET /api/tts/voices` mengembalikan suara Gemini lebih dulu, lalu suara ElevenLabs. Bentuknya
  `{id, name, labels, provider}`:
  - suara Gemini: `id` berisi `gemini:<Nama>`, `name` berisi `<Nama>`, `labels` berisi `{"description": "<deskripsi>"}`;
  - suara ElevenLabs: seperti sekarang, dengan `provider: "elevenlabs"`.
- Kalau kunci ElevenLabs belum diisi, suara Gemini tetap dikembalikan dengan status 200, ditambah penanda bahwa daftar
  ElevenLabs kosong karena kunci belum ada.
- Kalau ElevenLabs gagal (502 sekarang), suara Gemini tetap dikembalikan, ditambah penanda kegagalan.
- Bentuk penanda dan pesannya diserahkan ke builder, selama form tetap menampilkan "Isi kunci ElevenLabs di halaman
  Agent" atau "Daftar suara gagal dimuat" untuk bagian ElevenLabs.
- `openace tts voices` mencetak kedua daftar dalam format yang sama seperti sekarang (`voice_id<TAB>name<TAB>labels`).

### Form Persona

Pemilih Suara menampilkan dua kelompok:
- **Gemini**, dengan label "Kore · Firm";
- **ElevenLabs**, dengan nama suara.

Nilai yang tersimpan adalah rujukan suara. "(suara default)" tetap berarti kosong.

### Brief produksi

- Prepare menulis rujukan suara ke `brief/voice.txt`: suara persona, atau kalau kosong, `tts.voice` saat produksi dibuat.
- Isi file ini berubah dari "kosong berarti default" menjadi rujukan yang sudah ditentukan, supaya Penulis Narasi tahu
  penyedianya.
- Kalau keduanya kosong, file tetap kosong. Narrator lalu gagal dengan pesan "voice belum dipilih" seperti sekarang.

### Naskah ekspresif (Penulis Narasi, skill `title-narration`)

Penulis Narasi selalu menulis `script/narration.txt` (teks polos, satu kalimat per baris, tanpa tag) dan
`script/sources.json`, seperti sekarang.

Kalau `brief/voice.txt` diawali `gemini:`, ia juga menulis `script/narration.json`:

```json
{
  "style": "hangat, bercerita, sedikit antusias",
  "lines": [
    {"text": "Tahukah kamu <short pause> bahwa lebah bisa mengenali wajah?", "style": "penasaran, pelan"},
    {"text": "Ini bukan dongeng.", "style": "tegas"}
  ]
}
```

- **Gaya dasar** (`style`, wajib) diturunkan dari nada persona di `brief/persona.md` dan dari format copywriting.
- **Gaya per baris** (`lines[].style`, opsional) dipakai untuk momen yang berubah emosinya: kejutan, ketegangan, humor,
  penutup.
- **Tag:** hanya yang ada di daftar yang diizinkan, yaitu `<short pause>`, `<long pause>`, `<breath>`, `<laugh>`,
  `<chuckle>`, `<sigh>`, `<gasp>`. Pakai seperlunya, kira-kira maksimal satu tag per kalimat. Tag lain ditolak oleh alat.
- **Gaya singkat:** maksimal sekitar 8 kata, sesuai saran dokumentasi.
- **Teks harus konsisten:** setelah tag dibuang dan spasi dirapikan, `lines[].text` harus sama per baris dengan
  `script/narration.txt`. Skill menyuruh memeriksanya, dan alat menolak kalau tidak cocok (lihat di bawah).
- **Hitungan kata** untuk target durasi memakai `script/narration.txt`, jadi tag tidak ikut terhitung.

### `openace tts` dengan suara Gemini

`openace tts --in script/narration.json --out audio/narration.wav --alignment audio/alignment.json --voice gemini:Kore`

**Pemeriksaan sebelum memanggil API.** Semua ini dicek dulu, jadi panggilan yang ditolak tidak menulis apa pun, seperti
sekarang:
- `--in` adalah `.json` dengan bentuk seperti di atas, atau `.txt`. Untuk `.txt`, setiap baris menjadi satu baris tanpa
  gaya, dengan gaya dasar kosong.
- `--out` berakhiran `.mp3` atau `.wav`. Kalau ekstensinya tidak sesuai format penyedia (MP3 untuk ElevenLabs, WAV
  untuk Gemini), alat menulis ke nama yang sama dengan ekstensi yang benar. Path sebenarnya dikembalikan di `out`.
  - Contoh: `--out audio/narration.mp3` dengan suara Gemini menghasilkan `audio/narration.wav`.
  - Dengan begitu produksi lama, atau team kustom yang skill-nya masih menulis `.mp3`, tetap jalan.
  - Ekstensi lain ditolak dengan 400. *(Keputusan saya setelah builder check.)*
- Tag di luar daftar ditolak dengan 400.
- Total teks yang diucapkan (tanpa tag) tidak boleh lebih dari 5.000 karakter.
- Kalau `--in` adalah `.json` dan ada `script/narration.txt` di folder yang sama, isinya harus cocok per baris dengan
  teks tanpa tag. Kalau tidak cocok, 400 `narration.json tidak sama dengan narration.txt (baris N)`.
- Kunci `gemini` dan kunci `elevenlabs` (untuk timestamp) harus ada. Kalau salah satu tidak ada, pesannya sama seperti
  kunci yang hilang sekarang.

**Panggilan ke Gemini:**
- Satu panggilan `interactions` dengan satu item `content` per baris.
- Setiap item membawa `speech_metadata.style`, yaitu gaya dasar ditambah gaya baris kalau ada, misalnya
  "hangat, bercerita; saat ini: penasaran, pelan".
- Cara menggabungkan gaya dasar dengan gaya baris boleh disesuaikan builder setelah mencoba hasilnya. Satu-satunya
  syarat: gaya dasar tetap berlaku di setiap baris.

**Timestamp:**
- Audio WAV dikirim ke Scribe dengan model `stt.model` (default `scribe_v2`), memakai bahasa produksi
  (`Production.Language`, default `id` kalau kosong). *(Keputusan saya: produksi berbahasa lain tetap dapat timestamp
  yang benar.)*
- Kata-kata hasil Scribe **dipasangkan dengan kata naskah**, yaitu teks tanpa tag, dipecah di spasi.
  `alignment.json.words[].text` selalu berisi kata naskah. Scribe hanya menyumbang waktu.
- Pemasangannya urut dengan toleransi beda ejaan: angka, tanda baca, kata yang digabung atau dipecah. Algoritmanya
  diserahkan ke builder, dengan syarat:
  - setiap kata naskah mendapat `start` dan `end`;
  - waktunya tidak pernah turun;
  - kata yang tidak terpasang mendapat waktu hasil interpolasi dari tetangganya;
  - `end` kata terakhir tidak melebihi durasi audio.
- `characters` di file alignment berisi data asli Scribe (kata dan waktunya), sebagai pengganti alignment karakter
  ElevenLabs.
- Kalau Scribe gagal, perintah gagal tanpa menulis apa pun, dengan pesan Scribe apa adanya. Audio tidak disimpan
  setengah jadi.

**Hasil:**
- `audio/narration.wav` dan `audio/alignment.json` ditulis atomik dan didaftarkan sebagai artefak (`audio`,
  `alignment`), seperti sekarang.
- Respons `{out, alignment, seconds}`, dengan `seconds` adalah durasi WAV.

**Batas waktu:** 120 detik untuk Gemini dan 120 detik untuk Scribe, dihitung terpisah. Skill Narrator menyebut perintah
ini bisa makan waktu sampai 4 menit.

**Galat:** dipetakan seperti ElevenLabs:
- 401 atau 403 menjadi `kunci Gemini ditolak`;
- lainnya menjadi `Gemini: <status> <detail>`;
- kunci tidak pernah muncul di pesan.

### Narrator (skill `narration-tts`)

- Baca `brief/voice.txt`. Kalau diawali `gemini:`, pakai `script/narration.json` dan `--out audio/narration.wav`. Kalau
  tidak, pakai langkah yang sekarang (MP3). Path audio sebenarnya diambil dari `out` di respons alat.
- **Cadangan agar narasi tetap ekspresif** *(keputusan saya setelah builder check)*:
  - Suara Gemini tetapi `script/narration.json` tidak ada: Narrator membuatnya sendiri dari `script/narration.txt`, dengan
    kata yang persis sama. Gaya dasar diambil dari nada persona (`brief/persona.md`), gaya per baris ditambahkan di momen
    yang berubah emosinya, dan tag jeda ditambahkan seperlunya. Isi narasi tidak berubah, jadi aturan "jangan mengubah
    isi narasi" tetap terpenuhi.
  - Alat menolak karena `narration.json tidak sama dengan narration.txt`: `narration.txt` adalah sumber kebenaran.
    Narrator menyusun ulang `lines[].text` dari baris `narration.txt`, sambil mempertahankan gaya dan tag yang masih
    cocok, lalu mengulang perintah sekali. Kalau masih ditolak, report `partly` dengan pesan galatnya.
  - `brief/voice.txt` kosong atau tidak ada (produksi lama atau team kustom): Narrator memanggil tanpa `--voice`, dan
    server memakai `tts.voice`. Kalau `tts.voice` adalah suara Gemini dan masukannya `narration.txt`, server membacanya
    sebagai baris tanpa gaya, dan audionya tetap jadi meskipun kurang ekspresif. Ini batas yang diterima untuk produksi
    lama.
- Pemeriksaan durasi dan aturan lain tidak berubah. Rujukan ke `audio/narration.mp3` di skill ini menjadi "file audio
  narasi (`.mp3` atau `.wav`)".
- `openace tts voices` sekarang menampilkan kedua penyedia.

### Langkah sesudah suara

- **Storyboarder, Animator, skill `motion-animation`, dan `remotion-composition`:** contoh `"audio":"audio/narration.mp3"`
  menjadi "berkas audio narasi yang ada (`audio/narration.mp3` atau `audio/narration.wav`)".
- **Remotion:** memutar WAV, dan `audio/` sudah tersinkron ke `public`. Builder memastikan WAV ikut tersalin. Kalau
  sinkronisasi media menyaring ekstensi, `.wav` ditambahkan.
- **Paket ekspor (`export-package`):** builder memeriksa apakah ada anggapan MP3, lalu menyesuaikannya.

### Output wajib peran Narrator

Peran `narrator` (`internal/catalog/roles.go`) sekarang mewajibkan `audio/*.mp3` dan `audio/alignment.json`. Engine
tidak menyelesaikan tugas selama sebuah pola tidak cocok dengan file apa pun, jadi produksi Gemini (WAV) akan macet.

*Keputusan saya setelah builder check:* output wajib Narrator menjadi `audio/alignment.json` saja.
- `openace tts` menulis audio dan alignment secara atomik dalam satu panggilan, jadi adanya alignment membuktikan
  audionya ada.
- Aturan "naskah panjang dibagi per adegan" (`audio/s1.mp3`) tetap jalan.
- Prompt Storyboarder dan Animator yang menyebut input `audio/*.mp3` ikut berubah menjadi "audio narasi di `audio/`
  (`.mp3` atau `.wav`)".
- Perubahan peran bawaan dicatat di `oldBuiltinRoles`, seperti skill di `oldBuiltinSkills`.
- Peran Narrator yang sudah disunting pemilik tidak ikut diperbarui. Ini sama dengan skill yang disunting, dan dicatat
  di README.

### Perubahan skill bawaan

Skill bawaan yang berubah (`title-narration`, `narration-tts`, `motion-animation`, `remotion-composition`, dan
`storyboard-timing` / `export-package` kalau tersentuh) dicatat hash lamanya di `oldBuiltinSkills`, supaya salinan
pemilik ikut diperbarui. Ini sama dengan pola sebelumnya.

### README

Bagian TTS dijelaskan ulang untuk dua penyedia: rujukan suara, model Gemini, kebutuhan kunci ElevenLabs untuk timestamp,
format WAV, dan naskah ekspresif.

## Batasan

- Tidak ada dependensi Go atau npm baru, dan tidak ada ffmpeg di jalur ini.
- Teks UI dan pesan galat server dalam bahasa Indonesia.
- Kunci hanya dibaca server. Agent tidak pernah melihatnya.

## Diserahkan ke builder

- Algoritma pemasangan kata Scribe dengan kata naskah, dengan syarat di atas.
- Cara menggabungkan gaya dasar dengan gaya baris.
- Bentuk penanda "ElevenLabs tidak tersedia" di respons daftar suara.
- Letak daftar 30 suara Gemini di kode.
- Pengecekan sinkronisasi `.wav` ke Remotion `public` dan ke paket ekspor.

## Uji akhir

Satu produksi Judul ke Video dengan persona bersuara Gemini, dijalankan dengan kunci asli pemilik di server uji
terpisah. Hasilnya:
- `audio/narration.wav` terdengar ekspresif;
- `alignment.json` waktunya naik terus dan teksnya sama dengan naskah;
- video akhir subtitle-nya pas dengan suara.

Uji ini memakai kuota API pemilik, jadi dijalankan setelah pemilik setuju.
