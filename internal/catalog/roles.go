// Package catalog holds the built-in roles, flow templates and task prompts.
package catalog

// Role is one crew role. Outputs are glob patterns relative to the production folder.
type Role struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Goal             string   `json:"goal"`
	Instructions     string   `json:"instructions"`
	Outputs          []string `json:"outputs"`
	Skills           []string `json:"skills"`
	DefaultProfileID string   `json:"defaultProfileId"`
}

// Roles lists the built-in roles (spec §6.3) and the two analysts.
var Roles = []Role{
	{ID: "researcher", Name: "Researcher", Goal: "Mencari bahan dari makalah, cerita, berita, dan info terbaru sambil mencatat sumbernya.",
		Instructions: "Cari bahan yang akurat dan terbaru untuk topik di brief. Utamakan sumber primer seperti makalah, laporan resmi, dan berita tepercaya. Catat setiap sumber lengkap dengan tautan dan tanggal akses. Rangkum temuan terpenting di atas, lalu rinci di bawahnya. Tandai klaim yang belum pasti.",
		Outputs:      []string{"research/research.md"}, Skills: []string{"research-sources"}},
	{ID: "narration-writer", Name: "Penulis Narasi", Goal: "Menulis narasi video dari hasil riset, lengkap dengan daftar sumbernya.",
		Instructions: "Ikuti skill title-narration langkah demi langkah dan tulis script/narration.txt serta script/sources.json.",
		Outputs:      []string{"script/narration.txt", "script/sources.json"}, Skills: []string{"title-narration"}},
	{ID: "storyboarder", Name: "Storyboarder", Goal: "Membagi narasi menjadi adegan dengan waktu dan visual per adegan.",
		Instructions: "Ikuti skill storyboard-timing langkah demi langkah dan tulis script/storyboard.json sesuai skill storyboard-format.",
		Outputs:      []string{"script/storyboard.json"}, Skills: []string{"storyboard-timing", "storyboard-format"}},
	{ID: "animator", Name: "Animator", Goal: "Menganimasikan adegan storyboard menjadi video akhir dengan Remotion.",
		Instructions: "Ikuti skill motion-animation langkah demi langkah dan render hasilnya ke renders/video.mp4.",
		Outputs:      []string{"renders/video.mp4"}, Skills: []string{"motion-animation", "remotion-composition", "platform-specs"}},
	{ID: "copy-analyst", Name: "Analis Copywriting", Goal: "Membedah naskah video referensi menjadi format copywriting yang bisa dipakai ulang.",
		Instructions: "Ikuti skill copywriting-format langkah demi langkah dan tulis analysis/report.md.",
		Outputs:      []string{"analysis/report.md"}, Skills: []string{"copywriting-format"}},
	{ID: "visual-analyst", Name: "Analis Visual", Goal: "Membedah tampilan video referensi menjadi gaya visual yang bisa dipakai ulang.",
		Instructions: "Ikuti skill visual-style-analysis langkah demi langkah dan tulis analysis/report.md.",
		Outputs:      []string{"analysis/report.md"}, Skills: []string{"visual-style-analysis"}},
	{ID: "scriptwriter", Name: "Scriptwriter", Goal: "Menulis naskah, membagi adegan, menentukan durasi per adegan, dan teks layar sesuai batas short-form.",
		Instructions: "Tulis naskah video pendek vertikal berdasarkan bahan riset atau blueprint. Mulai dengan hook kuat di tiga detik pertama. Bagi naskah menjadi adegan dengan durasi dan teks layar masing-masing. Simpan naskah bersih di script/script.md dan adegannya di script/storyboard.json. Jaga total durasi tetap dalam batas short-form.",
		Outputs:      []string{"script/script.md", "script/storyboard.json"}, Skills: []string{"script-short-explainer", "script-short-story", "storyboard-format", "platform-specs"}},
	{ID: "designer", Name: "Designer", Goal: "Membuat panduan gaya serta karakter dan visual per adegan.",
		Instructions: "Rancang panduan gaya visual yang konsisten: palet warna, tipografi, suasana, dan tampilan karakter. Jelaskan visual untuk tiap adegan di storyboard. Pakai gambar referensi pemilik bila ada. Simpan panduan di design/style.md. " +
			"Kalau Output wajib tahap ini berisi gambar (design/*.png) untuk video, buat satu gambar per adegan storyboard dengan `openace image` (9:16, --size 1080x1920, tanpa teks di dalam gambar), dinamai design/s1.png, design/s2.png, dan seterusnya sesuai urutan adegan di storyboard. " +
			"Untuk carousel, ikuti skill carousel-design: tulis teks, rasio, dan gambar tiap slide di design/carousel.md.",
		Outputs: []string{"design/style.md"}, Skills: []string{"character-sheet", "visual-style", "carousel-design"}},
	{ID: "narrator", Name: "Narrator", Goal: "Mengubah naskah menjadi audio lengkap dengan timestamp per kata untuk subtitle.",
		Instructions: "Ubah naskah menjadi audio narasi per adegan dan simpan di folder audio. Pastikan nada dan tempo sesuai gaya konten. Buat file alignment.json berisi timestamp per kata untuk subtitle. Catat durasi audio untuk laporan; durasi tidak dibatasi. " +
			"Untuk suara Gemini, ikuti skill narration-tts: naskah bergaya `script/narration.json`, audio `.wav`.",
		Outputs: []string{"audio/alignment.json"}, Skills: []string{"narration-tts"}},
	{ID: "composer", Name: "Composer", Goal: "Membuat video dari gambar, audio, dan subtitle lewat komposisi Remotion lalu merendernya.",
		Instructions: "Baca skill remotion-composition sebelum mulai. Isi remotion/src/data/video.json dari storyboard, gambar di design/, dan narasi di audio/ (durasi adegan mengikuti alignment.json). " +
			"Ubah kode React di remotion/src hanya kalau data saja tidak cukup. Sebelum render penuh, cek beberapa frame dengan `openace render frames` dan periksa lembar kontaknya. " +
			"Lalu render dengan `openace render video` ke renders/video.mp4 dan cek lagi hasilnya dengan `openace render frames --in renders/video.mp4`. " +
			"Untuk carousel, isi remotion/src/data/carousel.json dari design/carousel.md (judul, isi, gambar, dan rasio tiap slide) serta warna dan font di design/style.md, " +
			"lalu render tiap slide ke slides/ dengan `openace render still` (komposisi Slide untuk rasio 4:5, SlideSquare untuk 1:1).",
		Outputs: []string{"renders/*.mp4"}, Skills: []string{"remotion-composition", "platform-specs"}},
	{ID: "publisher", Name: "Publisher", Goal: "Menulis judul, deskripsi, caption, dan hashtag per platform lalu menyusun paket ekspor.",
		Instructions: "Baca skill export-package sebelum mulai. Untuk tiap platform tujuan, tulis export/<platform>/post.json sesuai format dan batas di skill itu. " +
			"Lalu jalankan `openace export pack --platform <id>` untuk tiap platform; kalau ada galat post.json tidak sah, perbaiki post.json lalu jalankan lagi. " +
			"Kalau produksi tidak punya platform tujuan, pakai youtube-shorts, instagram, facebook, dan tiktok untuk video, serta instagram, facebook, dan tiktok untuk carousel. " +
			"Jangan mengunggah apa pun sendiri dan jangan menyunting file paket selain post.json.",
		Outputs: []string{"export/*/files.json"}, Skills: []string{"export-package", "platform-specs"}},
	{ID: "reviewer", Name: "Reviewer", Goal: "Memeriksa hasil akhir dan mengembalikan pekerjaan ke peran pembuatnya bila perlu.",
		Instructions: "Baca skill review-rubric sebelum mulai. Periksa render final, naskah, riset, gambar di design/, dan referensi di assets/ terhadap brief dan panduan gaya. " +
			"Cek teknis dengan `openace render probe --in <file>` dan cek visual dengan `openace render frames --in <file>`. " +
			"Tulis hasilnya di review.json sesuai skill: skor, keputusan, dan tiap masalah beserta peran yang harus memperbaikinya. " +
			"Jangan mengubah file milik peran lain; tugasmu menilai.",
		Outputs: []string{"review.json"}, Skills: []string{"review-rubric", "platform-specs"}},
	{ID: "director", Name: "Director", Goal: "Mengarahkan produksi secara keseluruhan bersama pemilik (opsional).",
		Instructions: "Dampingi pemilik mengarahkan produksi ini, dan jangan mengerjakan produksinya sendiri. " +
			"Semua yang perlu dibaca pemilik kamu sampaikan lewat `say`, karena pemilik tidak membaca terminalmu. " +
			"Untuk tiap pemberitahuan dari OpenACE, putuskan apakah perlu mengulang tugas, menjawab pertanyaan pekerja, atau cukup memberi tahu pemilik. " +
			"Kamu tidak menghasilkan file."},
	{ID: PlannerRole, Name: "Content Planner", Goal: "Menyusun rencana konten beberapa hari ke depan: judul dan goal per slot, sesuai persona brand.",
		Instructions: "Ikuti skill content-planning langkah demi langkah. Simpan hasilnya dengan openace plan save --file plan/plan.json.",
		Outputs:      []string{"plan/plan.json"}, Skills: []string{"content-planning"}},
}

// oldBuiltinRoles are earlier versions of built-in roles. A stored role equal
// to one of them in name, goal, instructions, outputs and skills was never
// edited (a chosen default profile does not count), and UpgradeBuiltinRoles
// replaces it with the current version, keeping that default profile.
var oldBuiltinRoles = []Role{
	// Before free audio length: asked to check the audio duration against the storyboard.
	{ID: "narrator", Name: "Narrator", Goal: "Mengubah naskah menjadi audio lengkap dengan timestamp per kata untuk subtitle.",
		Instructions: "Ubah naskah menjadi audio narasi per adegan dan simpan di folder audio. Pastikan nada dan tempo sesuai gaya konten. Buat file alignment.json berisi timestamp per kata untuk subtitle. Periksa bahwa durasi audio cocok dengan storyboard. " +
			"Untuk suara Gemini, ikuti skill narration-tts: naskah bergaya `script/narration.json`, audio `.wav`.",
		Outputs: []string{"audio/alignment.json"}, Skills: []string{"narration-tts"}},
	// Before Gemini TTS: required audio/*.mp3, which a WAV production never makes.
	{ID: "narrator", Name: "Narrator", Goal: "Mengubah naskah menjadi audio lengkap dengan timestamp per kata untuk subtitle.",
		Instructions: "Ubah naskah menjadi audio narasi per adegan dan simpan di folder audio. Pastikan nada dan tempo sesuai gaya konten. Buat file alignment.json berisi timestamp per kata untuk subtitle. Periksa bahwa durasi audio cocok dengan storyboard.",
		Outputs:      []string{"audio/*.mp3", "audio/alignment.json"}, Skills: []string{"narration-tts"}},
	// Plan 2–6: before export-package and export pack.
	{ID: "publisher", Name: "Publisher", Goal: "Menulis judul, deskripsi, caption, dan hashtag per platform lalu menyusun paket ekspor.",
		Instructions: "Untuk setiap platform tujuan, tulis judul, deskripsi, caption, dan hashtag yang sesuai karakter platform itu. Susun paket ekspor di export/<platform>/ berisi video dan teksnya. Jangan mengunggah apa pun sendiri. Pastikan semua file yang dibutuhkan ada di tiap folder platform.",
		Outputs:      []string{"export/*/*"}, Skills: []string{"platform-specs"}},
	// Plan 3: before remotion-composition.
	{ID: "composer", Name: "Composer", Goal: "Membuat video dari gambar, audio, dan subtitle lewat komposisi Remotion lalu merendernya.",
		Instructions: "Susun komposisi Remotion di folder remotion dari gambar, audio, dan subtitle yang tersedia. Atur gerak dan transisi agar mengikuti storyboard. Render hasilnya ke folder renders sebagai MP4. Periksa bahwa durasi dan format vertikal sudah benar.",
		Outputs:      []string{"renders/*.mp4"}, Skills: []string{"platform-specs"}},
	// Plan 4 drafts: before design/carousel.md (with and without "$OPENACE_BIN").
	{ID: "composer", Name: "Composer", Goal: "Membuat video dari gambar, audio, dan subtitle lewat komposisi Remotion lalu merendernya.",
		Instructions: "Baca skill remotion-composition sebelum mulai. Isi remotion/src/data/video.json dari storyboard, gambar di design/, dan narasi di audio/ (durasi adegan mengikuti alignment.json). " +
			"Ubah kode React di remotion/src hanya kalau data saja tidak cukup. Sebelum render penuh, cek beberapa frame dengan `\"$OPENACE_BIN\" render frames` dan periksa lembar kontaknya. " +
			"Lalu render dengan `\"$OPENACE_BIN\" render video` ke renders/video.mp4 dan cek lagi hasilnya dengan `\"$OPENACE_BIN\" render frames --in renders/video.mp4`. " +
			"Untuk carousel, isi remotion/src/data/carousel.json dan render tiap slide ke slides/ dengan `\"$OPENACE_BIN\" render still`.",
		Outputs: []string{"renders/*.mp4"}, Skills: []string{"remotion-composition", "platform-specs"}},
	{ID: "composer", Name: "Composer", Goal: "Membuat video dari gambar, audio, dan subtitle lewat komposisi Remotion lalu merendernya.",
		Instructions: "Baca skill remotion-composition sebelum mulai. Isi remotion/src/data/video.json dari storyboard, gambar di design/, dan narasi di audio/ (durasi adegan mengikuti alignment.json). " +
			"Ubah kode React di remotion/src hanya kalau data saja tidak cukup. Sebelum render penuh, cek beberapa frame dengan `openace render frames` dan periksa lembar kontaknya. " +
			"Lalu render dengan `openace render video` ke renders/video.mp4 dan cek lagi hasilnya dengan `openace render frames --in renders/video.mp4`. " +
			"Untuk carousel, isi remotion/src/data/carousel.json dan render tiap slide ke slides/ dengan `openace render still`.",
		Outputs: []string{"renders/*.mp4"}, Skills: []string{"remotion-composition", "platform-specs"}},
	// Plan 2–5: before review.json format and Director commands.
	{ID: "reviewer", Name: "Reviewer", Goal: "Memeriksa hasil akhir dan mengembalikan pekerjaan ke peran pembuatnya bila perlu.",
		Instructions: "Periksa hasil produksi terhadap brief, naskah, dan panduan gaya. Nilai kesesuaian isi, konsistensi visual, kualitas audio, dan durasi. Tulis temuan per masalah beserta peran yang harus memperbaikinya di review.json. Beri keputusan akhir yang jelas: lulus atau perlu revisi.",
		Outputs:      []string{"review.json"}, Skills: []string{"review-rubric"}},
	{ID: "director", Name: "Director", Goal: "Mengarahkan produksi secara keseluruhan bersama pemilik (opsional).",
		Instructions: "Dampingi pemilik mengarahkan produksi ini. Baca brief dan artefak yang sudah ada sebelum memberi saran. Jawab pertanyaan pemilik dan usulkan langkah berikutnya. Kamu tidak wajib menghasilkan file."},
	// Plan 2–4: before scene images per storyboard scene.
	{ID: "designer", Name: "Designer", Goal: "Membuat panduan gaya serta karakter dan visual per adegan.",
		Instructions: "Rancang panduan gaya visual yang konsisten: palet warna, tipografi, suasana, dan tampilan karakter. Jelaskan visual untuk tiap adegan di storyboard. Pakai gambar referensi pemilik bila ada. Simpan panduan di design/style.md.",
		Outputs:      []string{"design/style.md"}, Skills: []string{"character-sheet", "visual-style", "carousel-design"}},
	// Before shell-neutral commands: built-in prompts ran `"$OPENACE_BIN" …`.
	{ID: "designer", Name: "Designer", Goal: "Membuat panduan gaya serta karakter dan visual per adegan.",
		Instructions: "Rancang panduan gaya visual yang konsisten: palet warna, tipografi, suasana, dan tampilan karakter. Jelaskan visual untuk tiap adegan di storyboard. Pakai gambar referensi pemilik bila ada. Simpan panduan di design/style.md. " +
			"Kalau Output wajib tahap ini berisi gambar (design/*.png) untuk video, buat satu gambar per adegan storyboard dengan `\"$OPENACE_BIN\" image` (9:16, --size 1080x1920, tanpa teks di dalam gambar), dinamai design/s1.png, design/s2.png, dan seterusnya sesuai urutan adegan di storyboard. " +
			"Untuk carousel, ikuti skill carousel-design: tulis teks, rasio, dan gambar tiap slide di design/carousel.md.",
		Outputs: []string{"design/style.md"}, Skills: []string{"character-sheet", "visual-style", "carousel-design"}},
	{ID: "composer", Name: "Composer", Goal: "Membuat video dari gambar, audio, dan subtitle lewat komposisi Remotion lalu merendernya.",
		Instructions: "Baca skill remotion-composition sebelum mulai. Isi remotion/src/data/video.json dari storyboard, gambar di design/, dan narasi di audio/ (durasi adegan mengikuti alignment.json). " +
			"Ubah kode React di remotion/src hanya kalau data saja tidak cukup. Sebelum render penuh, cek beberapa frame dengan `\"$OPENACE_BIN\" render frames` dan periksa lembar kontaknya. " +
			"Lalu render dengan `\"$OPENACE_BIN\" render video` ke renders/video.mp4 dan cek lagi hasilnya dengan `\"$OPENACE_BIN\" render frames --in renders/video.mp4`. " +
			"Untuk carousel, isi remotion/src/data/carousel.json dari design/carousel.md (judul, isi, gambar, dan rasio tiap slide) serta warna dan font di design/style.md, " +
			"lalu render tiap slide ke slides/ dengan `\"$OPENACE_BIN\" render still` (komposisi Slide untuk rasio 4:5, SlideSquare untuk 1:1).",
		Outputs: []string{"renders/*.mp4"}, Skills: []string{"remotion-composition", "platform-specs"}},
	{ID: "publisher", Name: "Publisher", Goal: "Menulis judul, deskripsi, caption, dan hashtag per platform lalu menyusun paket ekspor.",
		Instructions: "Baca skill export-package sebelum mulai. Untuk tiap platform tujuan, tulis export/<platform>/post.json sesuai format dan batas di skill itu. " +
			"Lalu jalankan `\"$OPENACE_BIN\" export pack --platform <id>` untuk tiap platform; kalau ada galat post.json tidak sah, perbaiki post.json lalu jalankan lagi. " +
			"Kalau produksi tidak punya platform tujuan, pakai youtube-shorts, instagram, facebook, dan tiktok untuk video, serta instagram, facebook, dan tiktok untuk carousel. " +
			"Jangan mengunggah apa pun sendiri dan jangan menyunting file paket selain post.json.",
		Outputs: []string{"export/*/files.json"}, Skills: []string{"export-package", "platform-specs"}},
	{ID: "reviewer", Name: "Reviewer", Goal: "Memeriksa hasil akhir dan mengembalikan pekerjaan ke peran pembuatnya bila perlu.",
		Instructions: "Baca skill review-rubric sebelum mulai. Periksa render final, naskah, riset, gambar di design/, dan referensi di assets/ terhadap brief dan panduan gaya. " +
			"Cek teknis dengan `\"$OPENACE_BIN\" render probe --in <file>` dan cek visual dengan `\"$OPENACE_BIN\" render frames --in <file>`. " +
			"Tulis hasilnya di review.json sesuai skill: skor, keputusan, dan tiap masalah beserta peran yang harus memperbaikinya. " +
			"Jangan mengubah file milik peran lain; tugasmu menilai.",
		Outputs: []string{"review.json"}, Skills: []string{"review-rubric", "platform-specs"}},
	{ID: PlannerRole, Name: "Content Planner", Goal: "Menyusun rencana konten beberapa hari ke depan: judul dan goal per slot, sesuai persona brand.",
		Instructions: "Ikuti skill content-planning langkah demi langkah. Simpan hasilnya dengan \"$OPENACE_BIN\" plan save --file plan/plan.json.",
		Outputs:      []string{"plan/plan.json"}, Skills: []string{"content-planning"}},
}

// FindRole returns the role with the given ID.
func FindRole(id string) (Role, bool) {
	for _, r := range Roles {
		if r.ID == id {
			return r, true
		}
	}
	return Role{}, false
}
