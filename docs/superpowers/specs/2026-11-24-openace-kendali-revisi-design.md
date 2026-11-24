# OpenACE: durasi audio bebas dan revisi Reviewer atas izin pemilik

Status: rancangan disetujui pemilik 2026-11-24 ("Reviewer only", "Approved, write plan"). Perubahan kecil.

## Maksud

1. Hasil audio tidak dibatasi durasinya. Pemilik tidak ingin produksi berhenti atau diulang hanya karena narasi lebih
   panjang atau lebih pendek dari target.
2. Build ulang yang diminta Reviewer selalu lewat pemilik. Reviewer menjelaskan alasannya; pemilik yang memutuskan
   menjalankan revisi atau tidak.

## Tujuan

- Narrator tidak melapor `partly` karena durasi. Durasi hanya dicatat di laporan.
- Reviewer tidak menilai durasi dan tidak boleh meminta revisi karena durasi.
- Saat Reviewer memutuskan `revisi`, tidak ada tugas yang diulang otomatis. Kartu Reviewer masuk **Butuh kamu** dengan
  tanda **menunggu keputusan revisi**, menampilkan masalah per peran, dan pemilik memilih:
  - **Jalankan revisi**: mengulang peran yang disebut dengan catatan Reviewer (perilaku otomatis yang sekarang);
  - **Setujui apa adanya**: persetujuan akhir, sama seperti Setujui pada review `lolos`;
  - **Ulangi dengan catatan**: seperti biasa.

## Bukan tujuan

- Director tidak berubah: `director retry` tetap boleh mengulang tugas sendiri (pilihan pemilik: "Reviewer only").
- Target panjang untuk Penulis Narasi (short 15–30, medium 30–60, long 60–90 detik) tetap ada sebagai panduan menulis.
- Batas keras platform saat ekspor (skill `export-package`) tidak berubah.
- Skill penulisan naskah lain (`script-short-*`, `storyboard-format`, `platform-specs`) tidak berubah.

## Anti-tujuan

- Revisi Reviewer yang berjalan tanpa klik pemilik.
- Narasi yang ditolak atau masuk Butuh kamu hanya karena durasinya.

## Pendekatan

1. **Mesin pipeline berhenti saat `revisi`** (dipilih). Deterministik; usulan Reviewer tetap siap pakai lewat satu klik.
2. Instruksi skill yang menyuruh Reviewer bertanya dulu: tidak andal, agent bisa lupa.
3. Hapus revisi otomatis, pemilik mengulang tiap peran manual: kehilangan catatan Reviewer yang sudah tersusun.

## Rancangan

### Durasi audio

- Skill `narration-tts` langkah 5: tidak ada perbandingan dengan target atau storyboard dan tidak ada `partly` karena
  durasi; Narrator mencatat durasi di laporan (`narasi N detik, M kata`).
- Skill `review-rubric`: hapus "Durasi sesuai batas platform" dari cek teknis dan "durasi sesuai platform" dari aspek
  teknis; tambahkan bahwa durasi bukan alasan `revisi`.
- Instruksi peran Reviewer: "kualitas audio, dan durasi" menjadi "dan kualitas audio" (tanpa durasi).
- Skill dan peran bawaan yang berubah dicatat versi lamanya (`oldBuiltinSkills`, `oldBuiltinRoles`) supaya instalasi
  yang belum diubah pemilik ikut terbarui.

### Revisi atas izin pemilik

- Review `revisi` yang sah: salinan `reviews/round-<n>.json` tetap ditulis, lalu tugas review menjadi `needs_you` dengan
  `awaiting_approval = 1` dan kolom baru `pending_review` berisi path salinan itu. Note: note laporan +
  `; Reviewer meminta revisi, menunggu keputusan pemilik`. Event `review`: `Review: revisi diminta untuk <peran>,
  menunggu keputusan pemilik`. Sesinya dihentikan dengan grace. Director menerima pemberitahuan yang sama.
- **Jalankan revisi** (`POST /api/tasks/{id}/revise`, `Engine.RunRevision`): hanya untuk tugas review yang
  `pending_review`-nya terisi. Mesin membaca ulang salinan itu dan menjalankan langkah revisi yang sekarang (ronde naik,
  catatan per peran, review kembali ke Backlog).
- **Setujui apa adanya** memakai Setujui yang ada: karena `awaiting_approval = 1`, aset draf diaktifkan.
- Retry, Ulangi dengan catatan, Setujui, Stop, dan Jalankan revisi mengosongkan `pending_review` di mana pun
  `awaiting_approval` dikosongkan.
- Batas 3 ronde dihapus (`MaxReviewRounds`): tiap ronde sekarang butuh klik pemilik. Nomor ronde tetap dihitung dan
  catatan menjadi `Revisi dari Reviewer (revisi ke-<k>). Review lengkap: ...` dan `Review ulang setelah revisi ke-<k>.
  Review sebelumnya: ...`.
- **Web:** label kartu `Menunggu keputusan revisi`. Panel tugas menampilkan daftar masalah (nama peran, target, masalah,
  perbaikan) dari `GET /api/tasks/{id}/revision`, dengan tombol **Jalankan revisi** di samping Setujui dan Ulangi.

## Diserahkan ke builder

- Nama dan bentuk tepat respons `GET /api/tasks/{id}/revision`, selama berisi nama peran yang terbaca.
- Penempatan tombol di panel, mengikuti pola tombol aksi yang ada.
