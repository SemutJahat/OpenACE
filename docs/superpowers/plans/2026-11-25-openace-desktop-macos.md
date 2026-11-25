# OpenACE Desktop Tahap 1 (macOS) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** OpenACE menjadi aplikasi macOS (MyGo) yang menjalankan server di dalam prosesnya sendiri, tetap hidup di menu bar saat jendelanya ditutup, dan memandu pengguna baru lewat onboarding sampai bisa membuat produksi pertama.

**Architecture:**
- Dispatcher CLI dan `serve()` dipindah ke `internal/app`, supaya `cmd/openace` (CLI) dan `cmd/openace-app` (aplikasi MyGo) memakai kode yang sama.
- Aplikasi memuat dashboard dari `http://127.0.0.1:<port>/`, seperti sekarang.
- Hal yang hanya ada di desktop masuk ke server lewat interface `server.Desktop`: dialog folder, ganti folder data, dan baca ulang PATH. Jadi halaman web tidak perlu binding MyGo.
- Prompt peran dan skill bawaan memanggil `openace ...` lewat folder `<home>/run/bin` di PATH sesi.

**Tech Stack:**
- Go 1.27.3+;
- `github.com/egoist/mygo` (v0.6.x, sama dengan enowX), dipasang sebagai `tool` di go.mod;
- modernc SQLite (sudah ada);
- React + Vite + vitest (sudah ada).

**Spec:** `docs/superpowers/specs/2026-11-25-openace-desktop-app-design.md`. Plan ini adalah **Tahap 1** di bagian
Tahapan spec. Tahap 2 (Windows) punya plan sendiri yang ditulis setelah tahap ini selesai.

## Global Constraints

- Semua teks UI, galat API, dan log untuk pengguna dalam Bahasa Indonesia. JSON camelCase. Galat API berbentuk
  `{"error": "<pesan>"}`.
- Server hanya loopback, dengan validasi Host dan CrossOriginProtection seperti sekarang.
- Kunci layanan tidak pernah masuk env agent, file produksi, prompt, log, respons API, atau event. API kredensial hanya
  mengembalikan `{provider, set, updatedAt}`.
- Folder data tetap `OPENACE_HOME` atau `~/.openace`. Konfigurasi aplikasi ada di
  `~/Library/Application Support/OpenACE/app.json`.
- Port default aplikasi 7878. Kalau terpakai, aplikasi memakai port loopback bebas lalu menyimpannya.
- `openace serve` dan semua perintah agent tetap bekerja seperti sekarang (rancangan VPS di `feat/linux-vps`
  bergantung pada `serve`).
- Perintah hook agent **tidak** diubah. `OPENACE_BIN` tetap diisi di setiap sesi.
- Node terkelola dipasang di `<home>/bin/node/`, dipakai **hanya** oleh render, dan tidak dimasukkan ke PATH sesi.
- Uji: jangan sentuh `./openace serve` milik pemilik di 127.0.0.1:7878, binary `./openace` di root repo, atau
  `~/.openace`. Server uji memakai port 7879 (atau `127.0.0.1:0` di tes Go) dengan home sementara. Socket Unix di
  macOS dibatasi sekitar 104 byte, jadi home di tes Go dibuat dengan `os.MkdirTemp("", "oa")`, bukan `t.TempDir()`
  yang path-nya panjang.
- Git: stage file satu per satu menurut namanya. Jangan stage `.DS_Store`, `.claude/`, `.superpowers/`,
  `web/tsconfig.tsbuildinfo`, atau `.gitignore`. Setelah build web, jalankan `git checkout web/dist/.gitkeep`. Commit
  diakhiri `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Keluaran build aplikasi masuk ke `build/` di root repo. Folder itu punya `.gitignore` sendiri (`*` dan
  `!.gitignore`), karena `.gitignore` root punya perubahan pemilik yang belum di-stage.
- Izin pemilik sudah ada untuk: memperbarui Go ke 1.27.3+, menambah modul MyGo, menjadikan `golang.org/x/sys`
  dependensi langsung, dan unduhan uji di home sementara (Node, `npm ci`, setup Remotion). Unduhan lain atau alat lain
  (misalnya `makensis`) perlu ditanyakan dulu.
- Semua tes hijau di akhir setiap task: `go test ./...` dan `cd web && npm test -- --run`.

## Review Focus

1. **Folder data sedang dipegang `openace serve` pemilik** saat aplikasi dibuka. Aplikasi tidak boleh menjalankan
   server kedua, menghapus socket milik server lain, atau menulis ke DB. Pengguna melihat penjelasan dan bisa memilih
   **Coba lagi** atau **Keluar**. Tes: Task 1 `TestStartRefusesBusyHome`.
2. **Port 7878 dipakai program lain** (bukan OpenACE) sementara folder data bebas. Aplikasi memakai port lain,
   menyimpannya di `app.json`, dan jendela memuat port itu. Tes: Task 6 `TestChooseListenerFallsBack` dan
   `TestControllerSavesPort`.
3. **Login shell bermasalah**: file rc mencetak teks, meminta input, atau hang. PATH proses tidak berubah, dan aplikasi
   tetap terbuka setelah paling lama 5 detik. Tes: Task 3 `TestReadTimesOut` dan `TestParseIgnoresNoise`.
4. **Unduhan Node gagal di tengah jalan atau checksum-nya salah** padahal Node terkelola lama masih dipakai. Node lama
   tetap utuh dan render tetap jalan. Tes: Task 4 `TestNodeInstallKeepsOldOnFailure`.
5. **Peran atau skill yang sudah diedit pemilik masih memakai `"$OPENACE_BIN"`.** Isinya tidak diubah, dan tetap jalan
   karena `OPENACE_BIN` masih diisi. Tes: Task 2 `TestEditedRoleKeepsOpenaceBin` dan
   `TestSessionEnvKeepsOpenaceBin`.

Juga dijaga: mengganti folder data ditolak selama ada tugas berjalan (Task 6 `TestUseHomeRefusedWhileBusy`).

---

### Task 1: Pindahkan dispatcher dan `serve()` ke `internal/app`

Refactor tanpa perubahan perilaku untuk `openace`.

**Files:**
- Create: `internal/app/run.go`. Isinya `Run` dan `IsCommand`, dipindah dari `cmd/openace/main.go`: `run`, `usage`, `checkLoopbackAddr`.
- Create: `internal/app/serve.go`. Isinya `Start`, `Running`, dan `Serve`, dari isi `serve()`. Fungsi
  `listenSocket`, `cleanupCloneProductions`, `customCloneTeam`, `removeProductionDirs`, dan `productionDirToRemove`
  ikut pindah ke sini.
- Modify: `cmd/openace/main.go`, menjadi `func main() { os.Exit(app.Run(os.Args[1:], os.Stdout, os.Stderr)) }`.
- Move: `cmd/openace/main_test.go` dan `cmd/openace/cleanup_test.go` ke `internal/app/` (`package app`).
- Test: `internal/app/serve_test.go`.

**Interfaces:**
- Produces:
  - `func Run(args []string, stdout, stderr io.Writer) int`, dengan perilaku sama dengan `run` sekarang.
  - `func IsCommand(name string) bool`, true untuk `version`, `serve`, `hook`, dan semua perintah agent yang dikenal
    `Run`.
  - `type Options struct { Addr string; Listener net.Listener; Stderr io.Writer }`. Kalau `Listener` tidak nil, ia
    dipakai dan `Addr` diabaikan. Task 5 menambah field `Desktop server.Desktop` (nil untuk `openace serve`).
  - `func Start(ctx context.Context, opts Options) (*Running, error)`, berisi semua langkah `serve()` sampai HTTP
    melayani.
  - `var ErrHomeBusy = errors.New("server lain sudah berjalan")`. `Start` mengembalikannya (dibungkus dengan path
    socket lewat `%w`) kalau socket di home masih menjawab.
  - `type Running struct` dengan:
    - `func (r *Running) URL() string`, misalnya `http://127.0.0.1:7878/`;
    - `func (r *Running) Done() <-chan error`, yang tertutup atau mengirim galat kalau HTTP berhenti sendiri;
    - `func (r *Running) Busy() int`, jumlah sesi yang masih hidup (`session.Manager`) ditambah tugas berstatus
      berjalan;
    - `func (r *Running) Stop() error`, dengan urutan shutdown yang sama persis dengan `serve()` sekarang dan aman
      dipanggil dua kali.
  - `func Serve(ctx context.Context, addr string, stderr io.Writer) error`, yaitu `Start`, lalu menunggu `ctx` atau
    `Done()`, lalu `Stop`. Mencetak `openace: http://<addr>` seperti sekarang.

- [ ] **Step 1: Pindahkan tes yang ada.** Pindahkan `main_test.go` dan `cleanup_test.go` ke `internal/app`, ganti
  package, dan ganti pemanggilan `run(` menjadi `Run(`.
- [ ] **Step 2: Tulis tes baru di `internal/app/serve_test.go`.**

```go
func TestStartStop(t *testing.T)            // home = os.MkdirTemp("", "oa"); t.Setenv("OPENACE_HOME", home)
                                             // Start(ctx, Options{Addr: "127.0.0.1:0"}) → GET r.URL()+"api/profiles" == 200
                                             // r.Busy() == 0; r.Stop() == nil; r.Stop() lagi == nil; socket file hilang
func TestStartRefusesBusyHome(t *testing.T) // Start pertama jalan; Start kedua di home yang sama → errors.Is(err, ErrHomeBusy)
                                             // socket milik yang pertama masih ada dan masih menjawab
func TestIsCommand(t *testing.T)            // true: "serve","hook","report","plan","director","version"; false: "", "-psn_0_1", "foo"
```

- [ ] **Step 3: Jalankan tes, pastikan gagal.** `go test ./internal/app/` harus FAIL (paketnya belum ada).
- [ ] **Step 4: Implementasikan.** Kode dipindah, bukan ditulis ulang. Pesan galat dan log tetap sama.
- [ ] **Step 5: Jalankan semua tes.** `go test ./... && go vet ./...` harus PASS. Lalu cek manual: build `go build -o
  /tmp/oa-cli ./cmd/openace`, jalankan `OPENACE_HOME=$(mktemp -d /tmp/oa.XXXX) /tmp/oa-cli serve --addr
  127.0.0.1:7879`, buka `http://127.0.0.1:7879/` (dashboard tampil), lalu Ctrl-C dan pastikan server berhenti bersih.
- [ ] **Step 6: Commit** `refactor: move the command dispatcher and serve into internal/app`.

---

### Task 2: Prompt netral shell dan perintah `openace` di PATH sesi

**Files:**
- Modify: `internal/session/session.go` (field `PathDir`, PATH sesi).
- Create: `internal/app/cmdlink.go` (symlink `<home>/run/bin/openace`). Modify: `internal/app/serve.go` (memanggilnya
  dan mengisi `mgr.PathDir`).
- Modify: `internal/catalog/roles.go`, `internal/catalog/prompt.go`, dan semua
  `internal/skills/builtin/*/SKILL.md` yang memuat `"$OPENACE_BIN"`, yaitu 21 file (lihat dengan
  `grep -l OPENACE_BIN internal/skills/builtin/*/SKILL.md`).
- Modify: `internal/skills/upgrade.go` (sum lama), `internal/catalog/roles.go` (`oldBuiltinRoles`).
- Test: `internal/session/session_test.go`, `internal/app/cmdlink_test.go`, `internal/catalog/catalog_test.go`,
  `internal/catalog/library_test.go`, `internal/skills/skills_test.go`.

**Interfaces:**
- Consumes: `Start` (Task 1).
- Produces:
  - `session.Manager.PathDir string`. Kalau tidak kosong, folder ini dipasang paling depan di variabel `PATH` env
    setiap sesi. Entri `PATH` lama diganti, bukan ditambah baris kedua.
  - `func EnsureCommandLink(dir, exe string) (string, error)` di `internal/app`. Fungsi ini membuat `dir` (0700) dan
    symlink `dir/openace` ke `exe` (yang sudah di-`EvalSymlinks`), mengganti symlink lama yang menunjuk ke tempat
    lain, lalu mengembalikan `dir`. Kalau di `dir/openace` ada file biasa, file itu tidak disentuh dan fungsi
    mengembalikan galat.
  - `Start` memanggil `EnsureCommandLink(filepath.Join(home.Dir(), "run", "bin"), bin)`. Kalau gagal, galatnya hanya
    dicatat ke stderr, dan sesi tetap berjalan dengan `OPENACE_BIN`.

- [ ] **Step 1: Catat versi lama sebelum mengubah teks apa pun.**
  - Untuk setiap SKILL.md bawaan yang akan diubah, tambahkan `shasum -a 256` versi sekarang ke `oldBuiltinSkills`,
    dengan komentar `// before shell-neutral commands`.
  - Untuk setiap peran di `Roles` yang teksnya akan berubah, salin versi sekarang ke `oldBuiltinRoles` dengan komentar
    yang sama.
- [ ] **Step 2: Tulis tes yang gagal.**

```go
// internal/catalog/catalog_test.go
func TestNoOpenaceBinInBuiltinPrompts(t *testing.T) // tidak ada Role di Roles, tidak ada konstanta di prompt.go
                                                    // (skillCommands, longTools, askRules, …), dan tidak ada prompt hasil
                                                    // TaskPrompt/DirectorPrompt untuk tiap peran yang memuat "$OPENACE_BIN"; semuanya memuat "openace "
func TestEditedRoleKeepsOpenaceBin(t *testing.T)    // peran versi lama + " Tambahan pemilik." → UpgradeBuiltinRoles tidak mengubahnya
// internal/skills/skills_test.go
func TestBuiltinSkillsAreShellNeutral(t *testing.T) // tidak ada SKILL.md bawaan tertanam yang memuat "$OPENACE_BIN"
// internal/session/session_test.go
func TestSessionPathDirFirst(t *testing.T)          // PathDir berisi skrip "openace" (echo shell-neutral-ok); sesi menjalankan
                                                    // `sh -c 'openace'` → keluaran memuat "shell-neutral-ok"; PATH di env hanya satu entri
func TestSessionEnvKeepsOpenaceBin(t *testing.T)    // env sesi tetap memuat OPENACE_BIN=<Bin>
// internal/app/cmdlink_test.go
func TestEnsureCommandLink(t *testing.T)            // baru → symlink ke exe; symlink lama ke tempat lain → diganti;
                                                    // dipanggil lagi → tidak berubah; file biasa di sana → galat, file utuh
```

  Ubah juga tes lama di `catalog_test.go` yang memeriksa `` `"$OPENACE_BIN" report --outcome done` `` dan yang
  sejenis, supaya memeriksa `` `openace report --outcome done` ``.
- [ ] **Step 3: Jalankan tes, pastikan gagal.** `go test ./internal/catalog/ ./internal/skills/ ./internal/session/
  ./internal/app/` harus FAIL.
- [ ] **Step 4: Implementasikan.**
  - Ganti setiap `"$OPENACE_BIN"` (beserta tanda kutipnya) menjadi `openace` di `roles.go`, `prompt.go`, dan 21
    SKILL.md bawaan. Isi teks lainnya tidak diubah.
  - `catalog_api.go:145` sudah menerima kedua bentuk, jadi tidak perlu diubah.
  - Tambahkan `PathDir` dan `EnsureCommandLink`, lalu sambungkan di `Start`.
- [ ] **Step 5: Jalankan semua tes.** `go test ./...` harus PASS, termasuk `TestUpgradeEveryOldBuiltinRole` dan
  tes upgrade skill yang sudah ada.
- [ ] **Step 6: Commit** `feat: shell-neutral openace commands in built-in prompts and skills`.

---

### Task 3: PATH dari login shell

**Files:**
- Create: `internal/loginpath/loginpath.go` (`//go:build !windows`), dengan header atribusi enowX
  (`daemon/loginpath_unix.go`, lisensi MIT, teksnya di `third_party/enowx/LICENSE`).
- Create: `internal/loginpath/loginpath_windows.go`, berisi stub yang tidak mengubah apa-apa. Isinya untuk Windows
  dibuat di Tahap 2.
- Modify: `README.md`, bagian Atribusi: tambahkan "pembacaan PATH login shell".
- Test: `internal/loginpath/loginpath_test.go`.

**Interfaces:**
- Produces:
  - `const marker = "__OPENACE_PATH__"`
  - `func Parse(out []byte) (string, bool)`, mengambil teks di antara dua penanda pertama. Kosong berarti false.
  - `func WithUserBin(path, home string) string`. Menambahkan `<home>/.local/bin` di depan kalau folder itu ada dan
    belum ada di `path`.
  - `func Read(ctx context.Context, shell string) (string, error)`. Menjalankan `shell -ilc "printf
    '__OPENACE_PATH__%s__OPENACE_PATH__' \"$PATH\""` dengan stdin kosong, membuang stderr, dan memakai `ctx` untuk
    batas waktu.
  - `func Apply(logf func(string, ...any)) bool`. Shell diambil dari `$SHELL` (atau `/bin/sh`), batas waktunya 5
    detik. Kalau berhasil, fungsi ini memanggil `os.Setenv("PATH", WithUserBin(path, home))` dan mengembalikan true.
    Kalau gagal, PATH tidak diubah, galatnya dicatat lewat `logf`, dan fungsi mengembalikan false.

- [ ] **Step 1: Tulis tes yang gagal.**

```go
func TestParseIgnoresNoise(t *testing.T)   // "Welcome!\n__OPENACE_PATH__/a:/b__OPENACE_PATH__\nbye" → "/a:/b", true;
                                           // tanpa penanda → false; penanda tanpa isi → false
func TestWithUserBin(t *testing.T)         // folder ada & belum di PATH → di depan; sudah ada → sama; folder tidak ada → sama
func TestReadFromFakeShell(t *testing.T)   // shell palsu (skrip sh yang mencetak teks lalu printf penanda + "/x:/y") → "/x:/y"
func TestReadTimesOut(t *testing.T)        // shell palsu `sleep 30`, ctx 200ms → galat dalam < 2 detik
func TestApplyKeepsPathOnFailure(t *testing.T) // SHELL=/nonexistent → false, os.Getenv("PATH") tidak berubah
```

- [ ] **Step 2: Jalankan tes, pastikan gagal.** `go test ./internal/loginpath/` harus FAIL.
- [ ] **Step 3: Implementasikan** sesuai Interfaces.
- [ ] **Step 4: Jalankan tes.** `go test ./internal/loginpath/` harus PASS, dan `GOOS=windows go vet
  ./internal/loginpath/` harus lulus.
- [ ] **Step 5: Commit** `feat: read the login shell's PATH`.

---

### Task 4: Node terkelola

**Files:**
- Create: `internal/tools/nodeinst/nodeinst.go`. Strukturnya mengikuti `internal/tools/fetch/install.go`: state,
  log 200 baris, single-flight, dan checksum.
- Create: `internal/tools/nodeinst/extract.go` (tar.gz dan zip yang aman).
- Modify: `internal/render/setup.go`. `nodePath` mencoba Node terkelola sebelum PATH.
- Modify: `internal/server/prereqs_api.go` dan `internal/server/server.go` (field `Config.Node`).
- Modify: `internal/app/serve.go`, yang membuat `&nodeinst.Installer{Home: home.Dir()}` dan meneruskannya ke `render.Manager` dan
  `server.Config`.
- Create: `web/src/prereqs.ts` (`nodeAction`). Modify: `web/src/api.ts` dan `web/src/components/RemotionSetup.tsx` (tombol **Pasang Node** / **Perbarui Node**).
- Test: `internal/tools/nodeinst/nodeinst_test.go`, `internal/render/render_test.go`,
  `internal/server/prereqs_api_test.go` (baru, atau di file tes prereqs yang sudah ada), `web/src/prereqs.test.ts`.

**Interfaces:**
- Produces:
  - `const Version = "<vNN.N.N>"`. Isinya rilis LTS terbaru di `https://nodejs.org/dist/index.json` saat implementasi
    (entri pertama dengan `lts` bukan `false`). Versinya minimal yang dibutuhkan Remotion template.
  - `type Installer struct { Home, BaseURL string; Client *http.Client; GOOS, GOARCH string }`. `BaseURL` kosong
    berarti `https://nodejs.org/dist`. `GOOS`/`GOARCH` kosong berarti `runtime.GOOS`/`runtime.GOARCH`.
  - `func (in *Installer) Archive() (string, error)`: `node-<V>-darwin-arm64.tar.gz`, `node-<V>-darwin-x64.tar.gz`,
    atau `node-<V>-win-x64.zip`. OS atau arsitektur lain mengembalikan `ErrUnsupported`.
  - `func (in *Installer) Install(ctx context.Context) error`:
    - mengunduh `<BaseURL>/<V>/<archive>` dan `<BaseURL>/<V>/SHASUMS256.txt`, lalu menolak kalau checksum tidak cocok
      atau baris checksum-nya tidak ada;
    - batas ukuran 200 MB dan batas waktu 15 menit;
    - mengekstrak ke `<home>/bin/.node-tmp-*`, lalu mengganti `<home>/bin/node` secara atomik: yang lama di-rename ke
      `.node-old-*`, yang baru di-rename ke `node`, lalu yang lama dihapus;
    - kalau gagal, `<home>/bin/node` lama tetap utuh;
    - galat `ErrRunning` kalau sedang memasang.
  - `func (in *Installer) Status() Status`, dengan `type Status struct { State string \`json:"state"\`; Log []string
    \`json:"log"\` }`. State-nya `absent`, `installing`, `ready`, atau `failed`, sama seperti yt-dlp.
  - `func (in *Installer) NodePath() string`, yaitu `<home>/bin/node/bin/node` (atau `<home>/bin/node/node.exe` di
    Windows) kalau file itu ada, selain itu `""`.
  - Ekstraksi menolak entri yang keluar dari folder tujuan (`..` atau path absolut) dan symlink yang targetnya keluar
    dari folder tujuan. Symlink di dalam folder (misalnya `bin/npm -> ../lib/node_modules/npm/bin/npm-cli.js`) tetap
    dibuat. Mode executable dipertahankan.
  - `render.Manager.Managed func() string`. Urutan `nodePath`: `NodeBin`, lalu `Managed()` kalau tidak kosong, lalu
    `node` di PATH. npm dan npx diambil dari folder Node yang dipilih, seperti `tool()` sekarang.
  - `server.Config.Node *nodeinst.Installer`.
  - `GET /api/prereqs` ditambah field `node: {path, version, managed, wanted, state, log}`. `managed` bernilai true
    kalau path sama dengan `NodePath()`, dan `wanted` berisi `nodeinst.Version`.
  - `POST /api/prereqs/node/install` menjawab 202, lalu pemasangan berjalan di goroutine dengan context server. Jawaban
    lain:
    - 409 `pemasangan Node sedang berjalan` kalau Node sedang dipasang;
    - 409 `Node tidak bisa dipasang selama setup Remotion atau render berjalan`. Kalau `render.Manager` belum punya
      cara untuk mengetahui ini, tambahkan `func (m *Manager) Busy() bool`;
    - 503 kalau `Config.Node` nil.
  - Sebaliknya, `POST /api/remotion/setup` ditolak 409 selama Node dipasang.

- [ ] **Step 1: Tulis tes yang gagal.** Arsip dibuat di dalam tes dengan `archive/tar` + `compress/gzip` dan
  `archive/zip`, lalu disajikan oleh `httptest.Server` bersama `SHASUMS256.txt`.

```go
func TestNodeArchiveNames(t *testing.T)               // darwin/arm64, darwin/amd64, windows/amd64 → nama di atas; linux/386 → ErrUnsupported
func TestNodeInstallVerifiesChecksum(t *testing.T)    // arsip benar → State "ready", NodePath() ada dan executable, symlink bin/npm ada
func TestNodeInstallRejectsBadChecksum(t *testing.T)  // sum salah → galat, State "failed", tidak ada <home>/bin/node
func TestNodeInstallRejectsEscapes(t *testing.T)      // entri "../evil" atau symlink ke "/etc/passwd" → galat, tidak ada file di luar
func TestNodeInstallKeepsOldOnFailure(t *testing.T)   // <home>/bin/node lama + unduhan 500 → node lama utuh, tidak ada sisa .node-tmp-*
func TestNodeInstallSingleFlight(t *testing.T)        // dua Install bersamaan → satu ErrRunning
func TestRenderPrefersManagedNode(t *testing.T)       // Managed() menunjuk skrip node palsu "v24.0.0" → Status().Node == "v24.0.0"
func TestPrereqsReportsNode(t *testing.T)             // GET /api/prereqs memuat node.state/managed; POST install → 202; saat render Busy → 409
```

  Tes web (`web/src/prereqs.test.ts`): `nodeAction(prereqs)` mengembalikan `"install"` kalau Node tidak ada atau
  versinya di bawah 18, `"update"` kalau Node terkelola dan versinya bukan `Version`, dan `null` kalau sudah cocok.
  Versi yang diharapkan dikirim server di field `node.wanted`, jadi tambahkan field itu juga.
- [ ] **Step 2: Jalankan tes, pastikan gagal.** `go test ./internal/tools/nodeinst/ ./internal/render/
  ./internal/server/` dan `cd web && npm test -- --run prereqs` harus FAIL.
- [ ] **Step 3: Implementasikan** sesuai Interfaces. Tombolnya ditaruh di `RemotionSetup.tsx`, di sebelah versi
  Node, dengan log pemasangan yang sama gayanya dengan log setup Remotion.
- [ ] **Step 4: Jalankan semua tes.** `go test ./...` dan `cd web && npm test -- --run` harus PASS.
- [ ] **Step 5: Commit** `feat: install and use a managed Node for rendering`.

---

### Task 5: API onboarding

**Files:**
- Create: `internal/server/desktop.go` (interface `Desktop`).
- Create: `internal/server/setup_api.go` dan `internal/server/setup_api_test.go`.
- Modify: `internal/server/server.go` (`Config.Desktop`), `internal/app/serve.go` (field baru `Options.Desktop server.Desktop`, diteruskan ke `server.Config.Desktop`).
- Modify: `internal/catalog/library.go`, menambah `func (l *Library) SetMissingDefaultProfile(ctx context.Context,
  profileID string) (int, error)`.

**Interfaces:**
- Consumes: `Start`/`Options.Desktop` (Task 1), `nodeinst` (Task 4), `agent.Presets`/`agent.Detect`,
  `render.Manager.Status`, dan store kredensial, profil, dan setting yang sudah ada.
- Produces:

```go
// internal/server/desktop.go
type Desktop interface {
	PickFolder(ctx context.Context) (string, error) // "" kalau dibatalkan
	UseHome(dir string) error                       // simpan app.json lalu nyalakan ulang server dengan home baru
	RefreshPath()                                   // baca ulang PATH login shell
}
```

- Setting `onboarding` di SQLite (lewat `GetSetting`/`PutSetting`) berisi JSON
  `{"finished": bool, "finishedAt": "<RFC3339>", "confirmed": ["data"], "skipped": ["keys"], "dismissed": ["render"]}`.
- Langkah: `data`, `agent`, `profile`, `keys`, `render`. Status setiap langkah adalah `ready`, `todo`, atau `skipped`,
  dihitung saat diminta:
  - `data` ready kalau ada di `confirmed`;
  - `agent` ready kalau minimal satu preset terdeteksi;
  - `profile` ready kalau ada minimal satu profil;
  - `keys` ready kalau kunci `gemini` terisi;
  - `render` ready kalau status Remotion `ready`;
  - selain itu `skipped` kalau ada di `skipped`, dan `todo` kalau tidak.
- Rute:
  - `GET /api/setup` menjawab
    `{desktop, home, homeHasData, productions, steps: {data,agent,profile,keys,render}, finished, show, reminders: []}`.
    - `show` = `desktop && !finished`.
    - `homeHasData` = ada profil atau produksi.
    - `reminders` berisi langkah yang statusnya bukan `ready` dan tidak ada di `dismissed`. Isinya hanya diisi kalau
      `finished`.
  - `POST /api/setup/step` dengan body `{step, action: "confirm"|"skip"}` menjawab 204. Step tidak dikenal dijawab 400
    `langkah tidak dikenal`.
  - `POST /api/setup/finish` dengan body `{later: bool}`. Kalau `later`, semua langkah yang bukan `ready` dimasukkan
    ke `skipped`. Lalu `finished=true`.
  - `POST /api/setup/restart` membuat `finished=false` dan mengosongkan `skipped` serta `dismissed`.
  - `POST /api/setup/dismiss` dengan body `{step}` menambahkan langkah itu ke `dismissed`.
  - `POST /api/setup/home/pick` menjawab `{path}`. Tanpa Desktop, jawabannya 404 `hanya di aplikasi desktop`.
  - `POST /api/setup/home` dengan body `{path}` memanggil `Desktop.UseHome`, lalu menjawab 202.
    - Path harus absolut. Kalau belum ada, folder dibuat dengan mode 0700.
    - 409 `masih ada tugas berjalan` kalau ada sesi atau tugas hidup.
    - Tanpa Desktop, jawabannya 404.
  - `POST /api/setup/path/refresh` memanggil `Desktop.RefreshPath()` kalau ada, lalu menjawab 204.
  - `POST /api/setup/signin` dengan body `{agentId}` menjalankan `preset.SignIn` di sesi baru tanpa profil
    (`ProfileID ""`), dengan folder `home.SessionDir(id)`, lewat `s.run`. Jawabannya `SessionInfo`.
    - 400 kalau agent tidak dikenal atau `SignIn` kosong.
    - 400 `<Nama> belum terpasang` kalau agent tidak terdeteksi.
  - `POST /api/setup/default-profile` dengan body `{profileId}` mengisi `DefaultProfileID` peran bawaan yang belum
    punya profil default. Jawabannya `{updated: n}`. Profil yang tidak ada dijawab 404.

- [ ] **Step 1: Tulis tes yang gagal** di `setup_api_test.go`. Desktop palsu merekam pemanggilan; server dibuat
  dengan helper tes server yang sudah ada.

```go
func TestSetupStatusFresh(t *testing.T)        // desktop palsu, DB kosong → show=true, steps.data="todo", profile="todo", homeHasData=false
func TestSetupStatusServeMode(t *testing.T)    // Desktop nil → desktop=false, show=false
func TestSetupConfirmSkipFinish(t *testing.T)  // confirm data → "ready"; finish{later:true} → keys "skipped", finished, show=false, reminders memuat "keys"
func TestSetupDismissAndRestart(t *testing.T)  // dismiss keys → reminders tanpa keys; restart → show=true, skipped kosong
func TestSetupUnknownStep(t *testing.T)        // step "x" → 400 "langkah tidak dikenal"
func TestSetupHomeNeedsDesktop(t *testing.T)   // Desktop nil → POST /api/setup/home dan /home/pick → 404
func TestSetupHomeCallsUseHome(t *testing.T)   // path relatif → 400; absolut baru → folder dibuat 0700, UseHome dipanggil, 202
func TestSetupHomeRefusedWhileBusy(t *testing.T) // sesi hidup → 409 "masih ada tugas berjalan", UseHome tidak dipanggil
func TestSetupSigninNotInstalled(t *testing.T) // agent tidak terdeteksi → 400 "<Nama> belum terpasang"
func TestSetupSigninStartsSession(t *testing.T)// LaunchOverride → sesi berjalan tanpa profileId, folder di sessions/
func TestSetupDefaultProfile(t *testing.T)     // dua peran tanpa default + satu dengan default → updated=2, yang ketiga tetap
func TestSetupStatusHidesKeys(t *testing.T)    // kunci gemini terisi → steps.keys="ready" dan respons tidak memuat nilai kunci
```

- [ ] **Step 2: Jalankan tes, pastikan gagal.** `go test ./internal/server/ -run Setup` harus FAIL.
- [ ] **Step 3: Implementasikan** sesuai Interfaces. Rute didaftarkan lewat `apiRoutes` di `init()`, seperti
  `prereqs_api.go`.
- [ ] **Step 4: Jalankan semua tes.** `go test ./...` harus PASS.
- [ ] **Step 5: Commit** `feat: onboarding API`.

---

### Task 6: Aplikasi MyGo (jendela, menu bar, folder data, keluar)

**Files:**
- Modify: `go.mod` dan `go.sum`. Jalankan `go get github.com/egoist/mygo@v0.6.2` (atau v0.6.x terbaru) dan `go get
  -tool github.com/egoist/mygo/cmd/mygo`. Ini menaikkan direktif `go` ke 1.27.3+. Toolchain-nya diunduh otomatis
  oleh `GOTOOLCHAIN=auto`, atau Go Homebrew diperbarui.
- Create: `internal/desktop/appconfig.go` (`app.json`), `internal/desktop/listen.go` (pilih port),
  `internal/desktop/controller.go` (server di dalam aplikasi, implementasi `server.Desktop`),
  `internal/desktop/links.go` (aturan navigasi).
- Create: `cmd/openace-app/main.go`, `cmd/openace-app/mygo.json`, `cmd/openace-app/resources/icon.png` (1024×1024),
  dan `cmd/openace-app/resources/tray.png` (template hitam di atas transparan, 32×32).
- Create: `build/.gitignore` (`*` dan `!.gitignore`).
- Test: `internal/desktop/*_test.go`.

**Interfaces:**
- Consumes: `app.Run`, `app.IsCommand`, `app.Start`, `app.Options`, `app.Running`, `app.ErrHomeBusy` (Task 1),
  `loginpath.Apply` (Task 3), `server.Desktop` (Task 5).
- Produces:
  - `type AppConfig struct { Home string \`json:"home"\`; Port int \`json:"port"\` }`
  - `func LoadConfig(path string) (AppConfig, error)`. File yang tidak ada berarti nilai nol tanpa galat.
  - `func SaveConfig(path string, c AppConfig) error`. Ditulis atomik (file sementara lalu rename) dengan mode 0600.
  - `func ChooseListener(preferred int) (net.Listener, int, error)`. Mencoba `127.0.0.1:<preferred>` (0 berarti 7878),
    dan kalau gagal memakai `127.0.0.1:0`.
  - `func IsAppURL(raw string, port int) bool`. True hanya untuk `http://127.0.0.1:<port>/...` dan
    `http://localhost:<port>/...`.
  - `type Runner interface { URL() string; Busy() int; Stop() error; Done() <-chan error }`. `*app.Running` memenuhi
    interface ini.
  - `type Controller struct` dengan:
    - field `ConfigPath string`. Di produksi isinya `$OPENACE_APP_CONFIG` kalau diisi (khusus uji dan pengembangan),
      selain itu `<App.Path(PathUserData)>/app.json`;
    - field `Start func(ctx context.Context, ln net.Listener) (Runner, error)`. Di produksi isinya memanggil
      `app.Start` dengan `Options{Listener: ln, Desktop: c}`. Di tes isinya fungsi palsu;
    - field `Pick func() (string, error)`. Di produksi isinya `mygo.Dialog.Open(mygo.OpenDialogOptions{Directory:
      true})`;
    - field `Reload func(url string)`. Memuat ulang jendela;
    - `func (c *Controller) Launch(ctx context.Context) (Runner, error)`. Membaca config, mengisi `OPENACE_HOME`
      kalau `Home` tidak kosong, memanggil `ChooseListener(cfg.Port)`, memanggil `Start`, lalu menyimpan port yang
      dipakai kalau berbeda;
    - `UseHome(dir string) error`. Mengembalikan `ErrBusy` (`masih ada tugas berjalan`) kalau `Busy() > 0`. Kalau
      tidak, ia menyimpan `Home`, menjalankan `Stop`, mengisi `OPENACE_HOME`, memanggil `Start` lagi di port yang sama,
      lalu `Reload`. Kalau start ulang gagal, ia kembali ke home lama, menyalakannya lagi, dan mengembalikan galatnya;
    - `PickFolder(ctx) (string, error)` dan `RefreshPath()`, sehingga `Controller` memenuhi `server.Desktop`.
- `cmd/openace-app/main.go`. Urutannya:
  1. Kalau `len(os.Args) > 1 && app.IsCommand(os.Args[1])`, jalankan `os.Exit(app.Run(os.Args[1:], os.Stdout,
     os.Stderr))` tanpa menyentuh MyGo. Ini menjaga `OPENACE_BIN` dan symlink `openace` tetap bekerja.
  2. `mygo.App.RequestSingleInstanceLock()`. Kalau false, keluar. `OnSecondInstance` memunculkan jendela.
  3. `loginpath.Apply`.
  4. `WhenReady`: jalankan `Controller.Launch`.
     - Kalau galatnya `app.ErrHomeBusy`, tampilkan `mygo.Dialog.Message` "OpenACE sudah berjalan untuk folder data
       ini (misalnya `openace serve` di terminal). Hentikan dulu, lalu coba lagi." dengan tombol **Coba lagi** /
       **Keluar**.
     - Galat lain ditampilkan dengan pesannya, lalu aplikasi keluar.
     - Kalau berhasil, buat jendela `mygo.NewWindow(WindowOptions{Title: "OpenACE", URL: r.URL(), Width: 1280, Height:
       800, MinWidth: 960, MinHeight: 600, StateKey: "main"})`.
  5. `OnClose` jendela memanggil `PreventDefault()` lalu `Hide()`, kecuali saat aplikasi sedang keluar.
     `mygo.App.OnWindowAllClosed` didaftarkan sebagai no-op. `OnActivate` memunculkan jendela.
  6. `Page().OnWillNavigate`: kalau `!IsAppURL`, panggil `PreventDefault()` lalu `go mygo.Shell.OpenExternal(url)`.
     Tautan `target=_blank` atau `window.open` juga dibuka di browser bawaan (pakai event jendela baru MyGo yang
     sesuai).
  7. Tray: `mygo.NewTray` dengan `tray.png` (`IconIsTemplate: true`). Menunya:
     - **Buka OpenACE**;
     - label nonaktif `N tugas berjalan`, diperbarui setiap 5 detik dari `Busy()`;
     - pemisah;
     - **Keluar**.
  8. Keluar (menu tray, Cmd+Q, atau menu aplikasi) memanggil `OnBeforeQuit`.
     - Kalau `Busy() > 0` dan belum dikonfirmasi: panggil `PreventDefault()`, lalu tampilkan dialog "Ada N tugas
       berjalan. Keluar akan menghentikan semuanya; tugas dilanjutkan saat OpenACE dibuka lagi." dengan tombol
       **Keluar** / **Batal**. Kalau pengguna memilih Keluar, tandai sudah dikonfirmasi lalu panggil
       `mygo.App.Quit()`. Bersihkan tanda itu di `OnQuitCanceled`.
     - Kalau `e.SessionEnding`, jangan bertanya.
     - Setelah `mygo.App.Run()` selesai, panggil `r.Stop()`.
- `mygo.json`: `{"name": "OpenACE", "identifier": "<pilihan builder, mis. dev.openace.app>", "version": "0.1.0",
  "copyright": "© 2026 OpenACE", "out": "../../build", "macos": {"minimumSystemVersion": "13.0"}}`. Ikon diambil dari
  `resources/icon.png`.

- [ ] **Step 1: Tambahkan MyGo ke go.mod.** Lalu `go build ./... && go test ./...` harus PASS dengan toolchain baru.
- [ ] **Step 2: Tulis tes yang gagal.**

```go
func TestConfigRoundTrip(t *testing.T)           // file tidak ada → nol, nil; Save lalu Load → sama; mode file 0600
func TestChooseListenerFallsBack(t *testing.T)   // port preferred dipegang listener lain → port lain, != preferred, bisa di-dial
func TestIsAppURL(t *testing.T)                  // http://127.0.0.1:7878/x true; port lain false; https://accounts.google.com false; localhost:7878 true
func TestControllerSavesPort(t *testing.T)       // config Port=p (dipegang orang lain) → Launch memakai port lain dan menyimpannya
func TestControllerSetsHome(t *testing.T)        // config Home=/tmp/x → OPENACE_HOME=/tmp/x sebelum Start dipanggil
func TestUseHomeRefusedWhileBusy(t *testing.T)   // Runner palsu Busy()=1 → ErrBusy, config tidak berubah, Stop tidak dipanggil
func TestUseHomeRestarts(t *testing.T)           // Busy()=0 → Stop lama, Start baru dengan OPENACE_HOME baru di port yang sama, Reload dipanggil, config.Home baru
func TestUseHomeRollsBack(t *testing.T)          // Start baru gagal → home lama dinyalakan lagi, config.Home tetap lama, galat dikembalikan
```

- [ ] **Step 3: Jalankan tes, pastikan gagal.** `go test ./internal/desktop/` harus FAIL.
- [ ] **Step 4: Implementasikan `internal/desktop`**, lalu jalankan `go test ./internal/desktop/` sampai PASS.
- [ ] **Step 5: Tulis `cmd/openace-app`** sesuai urutan di atas, lalu pastikan `go build ./cmd/openace-app` berhasil.
- [ ] **Step 6: Uji manual dengan home sementara.**
  - Jalankan `T=$(mktemp -d /tmp/oa.XXXX)`, lalu tulis `$T/app.json` berisi `{"home":"$T/home","port":7879}`.
  - Jalankan `OPENACE_APP_CONFIG=$T/app.json go tool mygo dev ./cmd/openace-app`, atau jalankan binary hasil
    `go build` dengan env yang sama.
  - Cek hal-hal berikut:
    - jendela menampilkan dashboard;
    - menutup jendela membuat ikon menu bar tetap ada, dan **Buka OpenACE** memunculkannya lagi;
    - membuka aplikasi kedua kali memunculkan jendela yang sama;
    - **Keluar** saat tidak ada tugas langsung keluar;
    - menjalankan `openace serve --addr 127.0.0.1:7879` di home yang sama lebih dulu membuat aplikasi menampilkan
      dialog "sudah berjalan".
  - Jangan pernah memakai `~/.openace`.
- [ ] **Step 7: Jalankan semua tes.** `go test ./... && go vet ./...` harus PASS.
- [ ] **Step 8: Commit** `feat: OpenACE desktop app shell with MyGo`.

---

### Task 7: Halaman onboarding

**Files:**
- Create: `web/src/setup.ts` (tipe dan helper murni) dan `web/src/setup.test.ts`.
- Create: `web/src/pages/Setup.tsx` (overlay layar penuh, enam langkah) dan `web/src/components/SetupReminder.tsx`.
- Modify: `web/src/api.ts` (fungsi untuk rute Task 5), `web/src/App.tsx` (menampilkan `Setup` saat `show` atau saat
  diminta, dan `SetupReminder` di atas konten), `web/src/nav.ts` (`openSetup()` dan `openNewProduction()`), halaman
  Agent (tombol **Jalankan setup lagi**), dan halaman Produksi (mendengar event `openNewProduction` untuk membuka form
  Produksi baru).

**Interfaces:**
- Consumes: rute Task 5, `GET /api/agents`, `POST /api/profiles`, `PUT /api/credentials/{provider}`,
  `GET/POST /api/prereqs...`, `POST /api/remotion/setup`, dan komponen yang ada: `ProfileForm`, `RemotionSetup`,
  `Terminal`, dan `components/ui/*`.
- Produces:
  - `type SetupStep = "data" | "agent" | "profile" | "keys" | "render"`;
    `type StepState = "ready" | "todo" | "skipped"`.
  - `type SetupStatus = { desktop: boolean; home: string; homeHasData: boolean; productions: number; steps:
    Record<SetupStep, StepState>; finished: boolean; show: boolean; reminders: SetupStep[] }`.
  - `const STEPS: SetupStep[] = ["data", "agent", "profile", "keys", "render"]`. Halaman menambahkan langkah ke-6,
    "Selesai".
  - `function firstOpenStep(s: SetupStatus): number`. Indeks langkah pertama yang bukan `ready`, atau 5 (Selesai)
    kalau semuanya ready.
  - `function canContinue(step: SetupStep, s: SetupStatus): boolean`. Langkah `data`, `agent`, dan `profile` hanya
    bisa Lanjut kalau `ready`. Langkah `keys` dan `render` selalu bisa, karena **Lewati** mencatat skip.
  - `function reminderText(step: SetupStep): string`. Teks Indonesia untuk pengingat, misalnya `keys` menjadi "Kunci
    Gemini belum diisi: suara Gemini dan mesin gambar Gemini belum bisa dipakai."
- Isi tiap langkah mengikuti spec bagian 7:
  - **Data:** tampilkan folder dan "Database: SQLite (openace.db)". Kalau ada data, tampilkan jumlah produksinya.
    Tombolnya **Pakai folder ini** (confirm) dan **Pilih folder lain**. Tombol kedua hanya muncul kalau `desktop`;
    ia memanggil `home/pick`, lalu `home`, lalu menunggu server kembali dengan polling `GET /api/setup` dan memuat
    ulang halaman.
  - **Agent:** daftar preset dengan status terpasang atau tidak.
    - Agent yang tidak terpasang menampilkan `install` beserta tombol **Salin** dan tautan `homepage`. Agent yang
      dipasang lewat npm diberi catatan bahwa Node harus dipasang lebih dulu dari nodejs.org.
    - **Cek lagi** memanggil `path/refresh`, lalu `GET /api/agents`.
    - **Buka terminal untuk login** memanggil `signin`, lalu menampilkan `Terminal` untuk sesi itu di dalam langkah.
    - Halaman tidak menulis bahwa agent sudah login.
  - **Profil:** kalau sudah ada profil, tampilkan daftarnya. Kalau belum, tampilkan `ProfileForm` dengan agent
    terdeteksi pertama. Setelah dibuat, panggil `default-profile`.
  - **Kunci:** input kunci Gemini (dianjurkan), ElevenLabs, dan OpenAI (opsional), disimpan lewat
    `PUT /api/credentials/{provider}`. Setelah disimpan, input dikosongkan dan hanya status "terisi" yang
    ditampilkan.
  - **Render:** status Node dengan tombol **Pasang Node** (Task 4), lalu `RemotionSetup`, lalu tombol yt-dlp
    (opsional).
  - **Selesai:** ringkasan status per langkah dan tombol **Buat produksi pertama**. Tombol ini memanggil
    `finish{later:false}`, menutup overlay, lalu `openNewProduction()`.
  - Di setiap langkah ada **Nanti saja**, yang memanggil `finish{later:true}` lalu menutup overlay. **Lewati** di
    langkah `keys` dan `render` memanggil `step{action:"skip"}`.
- `SetupReminder` menampilkan `reminders` sebagai satu baris pengingat. Setiap pengingat punya tombol **Bereskan**
  (membuka Setup di langkah itu) dan tombol tutup (`dismiss`).

- [ ] **Step 1: Tulis tes yang gagal** (`web/src/setup.test.ts`).

```ts
test("firstOpenStep lompat ke langkah pertama yang belum siap")  // data ready, agent todo → 1; semua ready → 5
test("canContinue mewajibkan data, agent, profil")               // profile todo → false; keys todo → true
test("reminderText punya teks untuk setiap langkah")              // STEPS.every(s => reminderText(s).length > 0)
```

- [ ] **Step 2: Jalankan tes, pastikan gagal.** `cd web && npm test -- --run setup` harus FAIL.
- [ ] **Step 3: Implementasikan `setup.ts`, `Setup.tsx`, dan `SetupReminder.tsx`,** lalu sambungkan di `App.tsx`,
  `nav.ts`, halaman Agent, dan halaman Produksi. Ikuti gaya komponen `ui/` dan `PageHeader` yang ada.
- [ ] **Step 4: Jalankan tes dan build.** `cd web && npm test -- --run && npm run build` harus PASS, lalu jalankan
  `git checkout web/dist/.gitkeep`.
- [ ] **Step 5: Uji di browser dengan server uji.**
  - Jalankan `OPENACE_HOME=$(mktemp -d /tmp/oa.XXXX) go run ./cmd/openace serve --addr 127.0.0.1:7879`.
  - Di mode serve, overlay tidak muncul sendiri, dan **Jalankan setup lagi** di halaman Agent membukanya.
  - Jalani langkah 1–4 dan 6. Lewati langkah render supaya tidak mengunduh di tahap ini.
  - Pastikan pengingat muncul setelah **Nanti saja**, dan form Produksi baru terbuka di langkah Selesai.
  - Cek dengan alat browser bawaan: tidak ada galat di console.
- [ ] **Step 6: Commit** `feat: onboarding page`.

---

### Task 8: Paket macOS, README, dan uji akhir

**Files:**
- Modify: `Makefile`. Tambahkan target `app` (alur di bawah) dan `app-dev` (`go tool mygo dev ./cmd/openace-app`).
- Modify: `README.md`. Tambahkan bagian "Aplikasi desktop":
  - cara memasang `.dmg`;
  - cara membuka aplikasi yang belum dinotarisasi (klik kanan lalu Buka, atau Pengaturan Sistem → Privasi &
    Keamanan → Buka Saja);
  - tray dan cara keluar;
  - lokasi `app.json`;
  - hubungan dengan `openace serve` (satu folder data hanya untuk satu server);
  - onboarding;
  - Node terkelola;
  - prompt yang sekarang memanggil `openace ...`.
- Test: tidak ada tes baru. Task ini membangun paket dan menjalankan uji akhir.

Alur `make app`:

```make
app:
	cd web && npm ci && npm run build
	@git checkout web/dist/.gitkeep 2>/dev/null || touch web/dist/.gitkeep
	go tool mygo build -platform darwin/universal -o build ./cmd/openace-app
```

- [ ] **Step 1: Tambahkan target dan README.**
- [ ] **Step 2: Jalankan `make app`.** Hasilnya harus ada di `build/` (`OpenACE.app` dan `openace-0.1.0.dmg`), lalu
  `git status` harus tidak memuat file `build/` selain `build/.gitignore`.
- [ ] **Step 3: Uji akhir dengan home sementara.** Unduhan di langkah ini sudah diizinkan pemilik.
  - Buka `OpenACE.app` dengan `OPENACE_APP_CONFIG` yang menunjuk ke config uji di `/tmp/oa.XXXX`. Pakai `open --env
    OPENACE_APP_CONFIG=... build/.../OpenACE.app`, yang tetap menguji PATH dari Finder/launchd.
  - Jalani onboarding penuh:
    - folder data;
    - agent terdeteksi lewat PATH login shell, padahal aplikasi dibuka dari Finder;
    - profil;
    - kunci Gemini, kalau pemilik memberikannya untuk uji (kalau tidak, lewati);
    - Pasang Node;
    - Siapkan Remotion.
  - Lalu buat satu produksi dari form yang terbuka dan pastikan tugas pertama berjalan di terminal sesi. Di dalam
    sesi, `openace task show` harus bekerja tanpa `$OPENACE_BIN`.
  - Tutup jendela: produksi tetap berjalan. **Keluar** harus meminta konfirmasi selama ada tugas berjalan.
  - Buka lagi aplikasi: Recover berjalan, dan onboarding tidak muncul lagi.
- [ ] **Step 4: Verifikasi akhir.** `go test ./... && go vet ./... && (cd web && npm test -- --run)` harus PASS, dan
  `GOOS=windows GOARCH=amd64 go vet ./internal/loginpath/ ./internal/tools/nodeinst/` harus lulus. Port Windows
  penuh ada di Tahap 2; paket lain memang belum bisa di-build untuk Windows.
- [ ] **Step 5: Commit** `feat: build the macOS app and document it`.
