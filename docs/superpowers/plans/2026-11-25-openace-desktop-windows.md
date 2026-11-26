# OpenACE Desktop Windows Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** OpenACE desktop untuk Windows amd64 dan arm64, dengan installer NSIS, dibangun dari Mac.

**Architecture:** Kode khusus Unix dipisah ke file `_unix.go` / `_windows.go` di balik fungsi kecil yang sama di
kedua OS. Komponen Windows-nya: ConPTY untuk sesi agent, Job Object untuk pohon proses, directory junction untuk
`node_modules`, dan PATH dari registry. Agent memanggil perintah `openace` lewat exe konsol `bin\openace.exe` yang
ikut di folder instal.

**Tech Stack:** Go 1.27.3, MyGo v0.6.4, `golang.org/x/sys/windows` (dijadikan dependensi langsung; izin sudah ada di
spec tahap 1), NSIS 3.13 (`makensis` dari Homebrew).

**Spec:** `docs/superpowers/specs/2026-11-25-openace-desktop-windows-design.md` (dan bagian 5 dari
`docs/superpowers/specs/2026-11-25-openace-desktop-app-design.md`).

## Global Constraints

- Teks UI dan galat dalam Bahasa Indonesia. Komentar dan identifier kode dalam bahasa Inggris, seperti kode yang ada.
- Perilaku macOS/Linux tidak berubah. Setiap pemisahan memindahkan kode Unix apa adanya ke `_unix.go` (build tag
  `//go:build !windows`).
- `GOOS=windows GOARCH=amd64 go build ./...`, `GOOS=windows GOARCH=arm64 go build ./...`, `GOOS=windows go vet ./...`,
  `go vet ./...`, dan `go test ./...` bersih setelah tiap task yang menyentuh Go. Sebelum Task 8, cukup paket yang
  disentuh task itu.
- Proses anak di Windows dibuat dengan `CREATE_NO_WINDOW` (0x08000000), supaya aplikasi GUI tidak memunculkan
  jendela konsol untuk setiap node, ffmpeg, atau yt-dlp. Pengecualian: sesi ConPTY, yang punya konsolnya sendiri.
- Commit: stage file satu per satu menurut namanya. Jangan stage `.DS_Store`, `.claude/`, `.superpowers/`,
  `web/tsconfig.tsbuildinfo`, atau `.gitignore` root. Pesan commit diakhiri baris kosong lalu
  `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Setelah build web, jalankan `git checkout web/dist/.gitkeep`. Di worktree, `web/node_modules` boleh berupa symlink
  ke checkout utama, dan `npm ci` tidak boleh dijalankan di sana.
- Jangan sentuh `./openace serve` milik pemilik di 127.0.0.1:7878, `./openace` di root repo, atau `~/.openace`.
- Kode yang diadaptasi dari MyGo (MIT) diberi atribusi di `third_party/mygo/LICENSE` dan disebut di header file.

## Review Focus

1. **Agent `.cmd` (shim npm: `codex.cmd`, `opencode.cmd`) dijalankan di ConPTY.** Harus jalan lewat
   `cmd.exe /d /s /c`, dengan argumen yang mengandung spasi dan kutip tetap utuh. Tes:
   `TestWindowsCommandLineForCmdShim` (Task 3).
2. **Env Windows berisi `Path=` (bukan `PATH=`).** Sesi harus mendapat tepat satu kunci PATH dengan `<home>\run\bin`
   atau `bin\` di depan. Tes: `TestPathFirstCaseInsensitive` (Task 3).
3. **Membatalkan render atau unduhan di Windows.** Seluruh pohon proses (node → chrome) harus mati, dan `Run`
   kembali. Tes: `TestJobKillsTree` (Task 1, hanya jalan di Windows).
4. **Folder data sudah punya `remotion-template/node_modules` dan production lama dengan junction.** Junction yang
   menunjuk ke tempat lama diganti. Folder `node_modules` asli tetap dibiarkan. Tes: `TestLinkDirReplacesJunction`
   (Task 4, Windows).
5. **Registry PATH berisi `%USERPROFILE%\...` (REG_EXPAND_SZ) dan entri kosong.** Variabel diperluas, entri kosong
   dibuang, dan entri PATH proses yang tidak ada di registry tetap disimpan di belakang. Tes: `TestMergePath`
   (Task 5).

---

### Task 1: `internal/proc` di Windows (Job Object) dan CLI gambar

**Files:**
- Create: `internal/proc/job_windows.go`, `internal/proc/proc_unix.go`, `internal/proc/proc_windows.go`,
  `internal/proc/proc_windows_test.go`
- Modify: `internal/proc/proc.go` (sisakan yang lintas OS), `internal/tools/image/cli.go:160-180`
- Create: `internal/tools/image/cli_unix.go`, `internal/tools/image/cli_windows.go`

**Interfaces:**
- Produces (Windows saja, `job_windows.go`):
  - `type Job struct` dengan `func NewJob() (*Job, error)`. Job dibuat dengan
    `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`.
  - `func (j *Job) Assign(p *os.Process) error`, `func (j *Job) Terminate()`, dan `func (j *Job) Close() error`.
    `Close` juga mengakhiri proses yang masih ada di job.
- Produces (lintas OS, `proc.go`): `Command` dan `Cmd.Run` tidak berubah dari luar. `Run` memanggil `c.start()`
  (per OS), lalu `c.Cmd.Wait()`.
- Produces (`internal/tools/image`): `func isolate(cmd *exec.Cmd) (start func() error, cleanup func())`.
  - Unix: Setpgid. `Cancel` dan `cleanup` mengirim SIGKILL ke grup, seperti sekarang.
  - Windows: `CREATE_NEW_PROCESS_GROUP|CREATE_NO_WINDOW`. `start` menjalankan `cmd.Start` lalu memasukkan proses ke
    Job. `Cancel` dan `cleanup` memanggil `Job.Terminate`/`Close`.

- [ ] **Step 1: Pindahkan kode Unix.** `syscall.SysProcAttr`, `terminate`, `snapshot`, `kill`, dan `descendants`
  pindah apa adanya ke `proc_unix.go` (`//go:build !windows`). Tambahkan `func (c *Cmd) start() error` yang memanggil
  `c.Cmd.Start()`. Command per OS: `func sysAttr() *syscall.SysProcAttr`.
- [ ] **Step 2: Tulis tes Windows yang gagal** di `proc_windows_test.go`:

```go
func TestJobKillsTree(t *testing.T) {
	// Command(ctx, "cmd.exe", "/c", "start /b ping -n 60 127.0.0.1 >nul & ping -n 60 127.0.0.1 >nul")
	// cancel ctx after 500 ms; Run returns within 10 s, and afterwards the
	// command's Job reports ActiveProcesses == 0
	// (QueryInformationJobObject, JobObjectBasicAccountingInformation).
}
```

- [ ] **Step 3: Implementasikan `proc_windows.go`.**
  - `sysAttr` mengembalikan `CreationFlags: CREATE_NEW_PROCESS_GROUP|CREATE_NO_WINDOW`.
  - `start` membuat Job, menjalankan `Cmd.Start`, lalu `Assign`. Kalau `Assign` gagal, proses dibunuh dan galatnya
    dikembalikan.
  - `terminate` (Cancel) langsung memanggil `Job.Terminate()`. Windows tidak punya SIGTERM yang bisa dikirim dari
    proses GUI tanpa konsol, jadi tidak ada masa tenggang. Nilai `Grace` tetap dipakai sebagai `WaitDelay`.
  - Di akhir, `kill` memanggil `Job.Close()`.
- [ ] **Step 4: Pisahkan `image/cli.go`** lewat `isolate` dengan perilaku di atas. Tes Unix yang ada tetap lulus.
- [ ] **Step 5: Verifikasi.**
  `go test ./internal/proc/ ./internal/tools/image/ && GOOS=windows go vet ./internal/proc/ ./internal/tools/image/`.
  Expected: ok, tanpa keluaran vet.
- [ ] **Step 6: Commit** `feat: end process trees with Job Objects on Windows`.

---

### Task 2: Membuka file tanpa mengikuti symlink, lintas OS

**Files:**
- Create: `internal/safeopen/safeopen.go`, `safeopen_unix.go`, `safeopen_windows.go`, `safeopen_test.go`
- Modify: `internal/tools/image/engine.go:110`, `internal/server/tools_image.go:197`, `internal/pipeline/review.go:140`

**Interfaces:**
- Produces:
  - `func NoFollow(path string) (*os.File, error)`. Hanya membaca, dan menolak symlink pada komponen terakhir.
    - Unix: `O_RDONLY|O_NOFOLLOW|O_NONBLOCK`.
    - Windows: `Lstat` menolak `ModeSymlink|ModeIrregular` (reparse point), lalu `os.Open`, lalu `os.SameFile` antara
      hasil `Lstat` dan `f.Stat()`. Kalau berbeda, file ditutup dan galatnya dikembalikan.
  - `func NonBlock(path string) (*os.File, error)`. Unix: `O_RDONLY|O_NONBLOCK`. Windows: `os.Open`, karena Windows
    tidak punya FIFO.

- [ ] **Step 1: Tulis tes** di `safeopen_test.go`:
  - `TestNoFollowRefusesSymlink`: membuat symlink ke file biasa. `NoFollow(link)` harus galat dan `NoFollow(file)`
    berhasil. Di Windows, `t.Skip` kalau `os.Symlink` gagal karena tidak punya hak.
  - `TestNonBlockRegular`: `NonBlock(file)` membaca isinya.
- [ ] **Step 2: Jalankan** `go test ./internal/safeopen/`. Expected: FAIL (paket belum ada).
- [ ] **Step 3: Implementasikan**, lalu ganti tiga pemanggil. Galat yang dilihat pengguna tetap sama
  (`ErrNoOutput`, `errFileAbsent`, `errReviewUnread`/`errReviewMissing`). Untuk review, `errors.Is(err, os.ErrNotExist)`
  harus tetap bekerja lewat `NonBlock`.
- [ ] **Step 4: Verifikasi.** `go test ./internal/safeopen/ ./internal/tools/image/ ./internal/server/ ./internal/pipeline/`
  dan `GOOS=windows go vet ./internal/safeopen/`. Expected: ok.
- [ ] **Step 5: Commit** `refactor: open files without following symlinks on every OS`.

---

### Task 3: Sesi agent di ConPTY, dan `pathFirst` tanpa membedakan huruf

**Files:**
- Create: `internal/session/term.go` (interface), `term_unix.go` (creack/pty + exec, dipindah dari `session.go`),
  `term_windows.go` (ConPTY + Job), `term_windows_test.go`, `third_party/mygo/LICENSE`
- Modify: `internal/session/session.go` (pakai `term`, hapus `syscall`/`pty`), `internal/session/session_test.go`
  (tes pathFirst)
- Modify: `go.mod` (`golang.org/x/sys` menjadi dependensi langsung)

**Interfaces:**
- Consumes: `proc.Job` (Task 1) di Windows.
- Produces (`term.go`):

```go
// term is an agent process running in a pseudo-terminal.
type term interface {
	io.ReadWriter
	Resize(cols, rows uint16) error
	// Wait waits for the process and returns its exit code (128+signal when a
	// signal ended it on Unix).
	Wait() int
	// Terminate asks the process tree to end: SIGTERM to its group on Unix,
	// closing the pseudo console on Windows.
	Terminate()
	// Kill ends the whole process tree now.
	Kill()
	// Close closes the terminal; Read then returns an error once drained.
	Close() error
}

// startTerm runs path with argv (argv[0] is the name the program sees) in dir,
// with env, in a new cols×rows pseudo-terminal.
func startTerm(path string, argv, env []string, dir string, cols, rows uint16) (term, error)
```

- Produces (lintas OS): `func pathFirst(env []string, dir string) []string`. Di Windows kuncinya dicocokkan tanpa
  membedakan huruf (`strings.EqualFold` pada bagian sebelum `=`). Hasilnya ditulis sebagai `Path=`. Di OS lain, hanya
  `PATH=`, seperti sekarang. Pembeda OS-nya `runtime.GOOS`, supaya dua cabang bisa diuji di Mac lewat fungsi internal
  `pathFirstFor(env, dir string, fold bool)`.
- Produces (Windows): `func commandLine(path string, argv []string) string`.
  - Kalau ekstensi `path` adalah `.cmd` atau `.bat` (huruf apa pun), hasilnya
    `cmd.exe /d /s /c "<path quoted> <args quoted>"`, dengan kutip luar untuk `/s`.
  - Kalau bukan, hasilnya `syscall.EscapeArg` per argumen, dengan `argv[0]` diganti `path`.

- [ ] **Step 1: Tulis tes yang gagal.**

```go
func TestPathFirstCaseInsensitive(t *testing.T) {
	got := pathFirstFor([]string{"A=1", `Path=C:\x`, `PATH=C:\y`}, `C:\bin`, true)
	// want: []string{"A=1", `Path=C:\bin;C:\y`}  (last one wins, one key only)
}
func TestPathFirstUnixUnchanged(t *testing.T) {
	got := pathFirstFor([]string{"Path=/x", "PATH=/y"}, "/bin2", false)
	// want: []string{"Path=/x", "PATH=/bin2:/y"}
}
```

  Gunakan `string(os.PathListSeparator)` hanya di cabang yang sesuai OS. Untuk tes yang deterministik di Mac,
  `pathFirstFor` menerima pemisah sebagai parameter: `pathFirstFor(env, dir string, fold bool, sep string)`.
  Di `term_windows_test.go`:

```go
func TestWindowsCommandLineForCmdShim(t *testing.T) {
	got := commandLine(`C:\npm\codex.CMD`, []string{"codex", "-c", `model="gpt 5"`, "a b"})
	// want: `cmd.exe /d /s /c ""C:\npm\codex.CMD" -c "model=\"gpt 5\"" "a b""`
}
func TestConPTYEcho(t *testing.T) {
	// startTerm(cmd.exe, ["cmd.exe","/c","echo hello"], os.Environ(), t.TempDir(), 80, 24)
	// read until "hello" appears (5s timeout); Wait() == 0
}
```

- [ ] **Step 2: Jalankan** `go test ./internal/session/ -run PathFirst`. Expected: FAIL (`pathFirstFor` belum ada).
- [ ] **Step 3: Pindahkan kode Unix ke `term_unix.go`.** Ini mencakup `pty.StartWithSize`, `pty.Setsize`, `signal`
  (SIGTERM/SIGKILL ke grup), dan `exitCode` dengan `WaitStatus`. `Session` menyimpan `t term` sebagai pengganti
  `cmd`/`ptmx`.
  - `s.signal(SIGTERM)` menjadi `s.t.Terminate()`, dan `s.signal(SIGKILL)` menjadi `s.t.Kill()`.
  - `cmd.Wait` plus `exitCode` menjadi `s.t.Wait()`.
  - Urutan wait/drain/close di `session.go` tidak berubah.
- [ ] **Step 4: Implementasikan `term_windows.go`**, diadaptasi dari MyGo `pty_windows.go` dengan atribusi.
  - Pseudo console dibuat dengan pipa, lalu `CreateProcess` memakai `STARTUPINFOEX` dan atribut pseudoconsole.
  - Proses dibuat `CREATE_SUSPENDED`, dimasukkan ke Job, lalu `ResumeThread`, supaya tidak ada turunan yang lolos
    sebelum masuk Job.
  - `Terminate` menutup pseudo console, `Kill` memanggil `Job.Terminate`, dan `Close` menutup pseudo console lalu Job.
  - `Wait` memakai `WaitForSingleObject` plus `GetExitCodeProcess`.
  - Pakai `golang.org/x/sys/windows` untuk API yang tersedia di sana (`CreatePseudoConsole`, `ResizePseudoConsole`,
    `ClosePseudoConsole`, `NewProcThreadAttributeList`).
- [ ] **Step 5: Verifikasi.** `go test ./internal/session/`, `GOOS=windows go vet ./internal/session/`, dan
  `GOOS=windows GOARCH=arm64 go build ./internal/session/`. Expected: ok.
- [ ] **Step 6: Commit** `feat: run agent sessions in ConPTY on Windows`.

---

### Task 4: `node_modules` Remotion lewat junction di Windows

**Files:**
- Create: `internal/render/link_unix.go`, `internal/render/link_windows.go`, `internal/render/link_windows_test.go`
- Modify: `internal/render/media.go:104-123` (`ensureNodeModulesLink` memanggil `linkDir`)

**Interfaces:**
- Produces: `func linkDir(link, target string) error`. `target` sudah absolut.
  - Unix: badan `ensureNodeModulesLink` yang sekarang dipindah apa adanya.
  - Windows:
    - Kalau `link` tidak ada, buat junction.
    - Kalau `link` adalah reparse point (`ModeSymlink|ModeIrregular`) dan `os.Readlink` (setelah prefiks `\??\`
      dibuang dan dibandingkan dengan `strings.EqualFold`) tidak sama dengan target, junction dihapus dengan
      `os.Remove` lalu dibuat ulang.
    - Folder asli dibiarkan.
    - Junction dibuat dengan `cmd.exe /d /c mklink /J <link> <target>` (`CREATE_NO_WINDOW`), dan keluarannya masuk ke
      galat kalau gagal.

- [ ] **Step 1: Tulis tes Windows.** `TestLinkDirReplacesJunction`: membuat dua folder target, `linkDir` ke A, lalu ke
  B. `os.ReadDir(link)` harus melihat isi B. Folder asli di `link` dibiarkan.
- [ ] **Step 2: Implementasikan dan pisahkan.**
- [ ] **Step 3: Verifikasi.** `go test ./internal/render/` dan `GOOS=windows go vet ./internal/render/`. Expected: ok.
- [ ] **Step 4: Commit** `feat: link Remotion node_modules with a junction on Windows`.

---

### Task 5: PATH dari registry, dan Node win-arm64

**Files:**
- Modify: `internal/loginpath/loginpath_windows.go`, `internal/loginpath/loginpath.go` (pindahkan `Read`/`Apply`
  Unix ke `loginpath_unix.go` kalau perlu, supaya `Valid`/`Parse` tetap lintas OS)
- Create: `internal/loginpath/merge.go`, `internal/loginpath/merge_test.go`
- Modify: `internal/tools/nodeinst/nodeinst.go:101-112`, `internal/tools/nodeinst/nodeinst_test.go`

**Interfaces:**
- Produces (lintas OS, `merge.go`):
  `func MergePath(machine, user, current string, sep string, expand func(string) string, fold bool) string`.
  - Urutannya: machine, lalu user, lalu entri `current` yang belum ada.
  - Setiap entri di-`expand` dan di-`TrimSpace`. Entri kosong dibuang.
  - Duplikat dibuang. Dengan `fold`, perbandingan tidak membedakan huruf dan mengabaikan `\` di akhir.
- Produces (Windows): `Apply(logf)` membaca `HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment\Path`
  dan `HKCU\Environment\Path` lewat `golang.org/x/sys/windows/registry`, lalu memanggil `MergePath`. `expand`-nya
  `registry.ExpandString`. Hasilnya `os.Setenv("PATH", ...)`. Kalau kedua kunci gagal dibaca, PATH dibiarkan,
  `logf` dipanggil, dan `Apply` mengembalikan false.
- Produces (`nodeinst`): `Archive()` mengenal `windows/arm64`, yaitu `node-<Version>-win-arm64.zip`.

- [ ] **Step 1: Tulis tes.**

```go
func TestMergePath(t *testing.T) {
	exp := func(s string) string { return strings.ReplaceAll(s, "%USERPROFILE%", `C:\Users\a`) }
	got := MergePath(`C:\Windows;;C:\Git\cmd\`, `%USERPROFILE%\.local\bin;c:\windows`, `C:\Temp\x;C:\Git\cmd`, ";", exp, true)
	// want: `C:\Windows;C:\Git\cmd\;C:\Users\a\.local\bin;C:\Temp\x`
}
```

  Di `nodeinst_test.go`, tambah kasus tabel `{"windows","arm64","node-"+Version+"-win-arm64.zip"}`.
- [ ] **Step 2: Jalankan dan pastikan gagal.** `go test ./internal/loginpath/ ./internal/tools/nodeinst/`.
- [ ] **Step 3: Implementasikan.**
- [ ] **Step 4: Verifikasi.** `go test` untuk kedua paket dan `GOOS=windows go vet ./internal/loginpath/`.
  Expected: ok.
- [ ] **Step 5: Commit** `feat: read PATH from the registry on Windows; Node for win-arm64`.

---

### Task 6: Agent di Windows (hook, perintah pasang, Git for Windows)

**Files:**
- Modify: `internal/agent/hooks.go` (`HookArgs`), `internal/agent/launch.go:36-39`, `internal/agent/presets.go`
  (field baru), `internal/agent/hooks_test.go`, `internal/server/api.go:267` (Codex trust hanya kalau ada hook),
  `internal/server/setup_api.go` (field `gitBash`), dan berkas yang mengirim daftar agent ke web (`install`) serta
  tesnya
- Modify: `web/src/pages/Setup.tsx` (peringatan Git for Windows), `web/src/lib/api.ts` (tipe), dan tes vitest Setup

**Interfaces:**
- Produces:
  - `func HooksFor(id, goos string) bool`. Di `windows`, hanya `claude` yang true. Di OS lain, perilakunya sama
    dengan sekarang.
  - `HookArgs(id)` dan berkas `.agents/hooks.json` Antigravity memakai `HooksFor(id, runtime.GOOS)`. Untuk tes,
    pakai fungsi internal `hookArgsFor(id, goos string) []string` dan `buildLaunchFor(..., goos string)`.
  - `Preset.InstallWindows string`. Isinya:
    - claude: `irm https://claude.ai/install.ps1 | iex`
    - codex: `npm install -g @openai/codex`
    - opencode: `npm install -g opencode-ai`
    - antigravity: kosong (UI hanya menampilkan tautan Homepage)
  - `func (p Preset) InstallFor(goos string) string` mengembalikan `InstallWindows` di Windows dan `Install` di OS
    lain. API yang sekarang mengirim `install` memakai `InstallFor(runtime.GOOS)`.
  - `GET /api/setup` menambah `"gitBashMissing": bool`. Nilainya true hanya kalau `runtime.GOOS == "windows"`,
    `claude` ditemukan, dan `exec.LookPath("bash")` serta `exec.LookPath("git")` sama-sama gagal. Logikanya ada di
    `func gitBashMissing(goos string, look func(string) (string, error)) bool`, supaya bisa diuji.
  - Setup.tsx, langkah Agent: kalau `gitBashMissing`, tampilkan:
    `Claude Code di Windows butuh Git for Windows (Git Bash). Pasang dari https://git-scm.com/downloads/win, lalu tekan Cek lagi.`

- [ ] **Step 1: Tulis tes yang gagal.**
  - `TestNoHooksOnWindowsExceptClaude`: `hookArgsFor("codex","windows") == nil`,
    `hookArgsFor("claude","windows") != nil`, `hookArgsFor("codex","darwin") != nil`.
  - `buildLaunchFor(antigravity, ..., "windows").Files == nil`.
  - `TestInstallFor`: claude windows mengembalikan perintah `irm`, darwin mengembalikan `curl ...`.
  - `TestGitBashMissing`: tabel goos × look.
  - Vitest: teks peringatan muncul kalau `gitBashMissing: true`.
- [ ] **Step 2: Jalankan dan pastikan gagal.** `go test ./internal/agent/ ./internal/server/ -run 'Windows|InstallFor|GitBash'`.
- [ ] **Step 3: Implementasikan.**
- [ ] **Step 4: Verifikasi.** `go test ./internal/agent/ ./internal/server/` dan `cd web && npm test -- --run`.
  Expected: ok.
- [ ] **Step 5: Commit** `feat: Windows agent hooks, install commands and Git for Windows check`.

---

### Task 7: Perintah `openace` dan aplikasi di Windows

**Files:**
- Modify: `internal/app/cmdlink.go` (pindah ke `cmdlink_unix.go`), `internal/app/serve.go:145-196`,
  `internal/app/cmdlink_test.go` (build tag Unix)
- Create: `internal/app/cmdlink_windows.go`, `internal/app/cmdlink_windows_test.go`
- Modify: `internal/desktop/cli.go`, `internal/desktop/cli_test.go`
- Modify: `cmd/openace-app/main.go` (Stop di OnQuit), `cmd/openace-app/session_other.go` (komentar)

**Interfaces:**
- Produces:
  - `func CommandPath(runBin, exe string) (bin, dir string, err error)`. Ini menggantikan pemanggilan
    `EnsureCommandLink` di `Start`. `bin` dipakai untuk `server.Config.Bin` (`OPENACE_BIN`), dan `dir` untuk
    `mgr.PathDir`.
    - Unix: `bin = exe`, `dir = EnsureCommandLink(runBin, exe)`.
    - Windows: `bin = <dir(exe)>\bin\openace.exe` kalau ada, dan `dir` adalah folder itu.
    - Kalau tidak ada, dan nama exe (tanpa beda huruf) adalah `openace.exe`, maka `bin = exe` dan `dir = dir(exe)`.
    - Kalau tidak keduanya, galatnya `perintah openace: bin\openace.exe tidak ada di samping <exe>`. Galat ini
      dilaporkan sebagai `CommandLinkError`, dan `bin` tetap `exe`.
  - `desktop.WantsCLI`: nama dasar tanpa `.exe` (ekstensinya dicocokkan tanpa membedakan huruf) yang persis
    `openace` dihitung sebagai CLI.
  - `main.go`: `mygo.App.OnQuit(func(){ stop() })`. `stop` adalah `sync.OnceValue` yang membungkus `c.Stop()`.
    Panggilan setelah `Run` memakai `stop` yang sama, jadi server hanya dihentikan sekali.

- [ ] **Step 1: Tulis tes.**
  - `TestWantsCLI`, kasus tambahan untuk argv tanpa argumen:
    - `C:\x\openace.exe` → true;
    - `C:\x\openace.EXE` → true;
    - `C:\x\OpenACE.exe` → false (exe aplikasi);
    - `/a/openace` → true.

    Aturannya: ekstensi `.exe` dibuang tanpa membedakan huruf, lalu nama dasarnya dibandingkan persis dengan
    `openace` (huruf dibedakan). Dengan begitu exe aplikasi `OpenACE.exe` tetap membuka GUI.
  - `TestCommandPathWindows` (Windows): folder sementara berisi `OpenACE.exe` dan `bin\openace.exe`, harus
    mengembalikan `bin\openace.exe` dan foldernya.
- [ ] **Step 2: Jalankan dan pastikan gagal.** `go test ./internal/desktop/ -run WantsCLI`.
- [ ] **Step 3: Implementasikan.** Komentar `session_other.go` disesuaikan: di Windows, MyGo tidak memanggil
  OnBeforeQuit saat logout, dan server dihentikan di OnQuit.
- [ ] **Step 4: Verifikasi.** `go test ./internal/app/ ./internal/desktop/ ./cmd/openace-app/` dan
  `GOOS=windows go vet ./internal/app/ ./internal/desktop/ ./cmd/openace-app/`. Expected: ok.
- [ ] **Step 5: Commit** `feat: openace command and clean quit for the Windows app`.

---

### Task 8: Tes dan vet bersih untuk Windows

**Files:**
- Modify: file tes yang memakai `sh`, `syscall.Kill`, `Mkfifo`, atau `os.Symlink`. Daftarnya:
  `grep -rlE '"sh"|/bin/sh|syscall\.|Mkfifo|os\.Symlink' --include='*_test.go' .`

**Interfaces:**
- Produces: `internal/testutil` **tidak** dibuat. Tiap tes memakai pola berikut, sesuai paling dekat:
  - Seluruh file tes khusus Unix diberi `//go:build !windows`. Contohnya `review_fifo_test.go` dan tes `proc` yang
    memakai sinyal.
  - Tes yang memakai skrip `sh` sebagai agent atau alat palsu memanggil
    `if runtime.GOOS == "windows" { t.Skip("butuh sh") }`.
  - Tes symlink di Windows memakai `t.Skip` kalau `os.Symlink` gagal.

- [ ] **Step 1: Jalankan** `GOOS=windows go vet ./... 2>&1 | head -50` dan catat semua galat.
- [ ] **Step 2: Perbaiki** sampai `GOOS=windows GOARCH=amd64 go vet ./...` dan `GOOS=windows GOARCH=arm64 go vet ./...`
  tidak mengeluarkan apa pun.
- [ ] **Step 3: Verifikasi.** `go vet ./... && go test ./...`, lalu kedua `go build` Windows. Expected: semuanya
  bersih.
- [ ] **Step 4: Commit** `test: build and vet the test suite for Windows`.

---

### Task 9: Build Windows, installer, CI, dan README

**Files:**
- Modify: `Makefile` (target `app-windows`), `cmd/openace-app/mygo.json` (bagian `windows` kalau perlu, misalnya
  ikon)
- Create: `cmd/openace-app/resources/.gitignore` (isi: `windows-*/`), `.github/workflows/test.yml`
- Modify: `README.md` (bagian aplikasi desktop: Windows, SmartScreen, Git for Windows untuk Claude Code, dan perintah
  `openace` di `bin\`)

**Interfaces:**
- `make app-windows`:

```make
app-windows:
	cd web && npm ci && npm run build
	@git checkout web/dist/.gitkeep 2>/dev/null || touch web/dist/.gitkeep
	GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o cmd/openace-app/resources/windows-amd64/bin/openace.exe ./cmd/openace
	GOOS=windows GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o cmd/openace-app/resources/windows-arm64/bin/openace.exe ./cmd/openace
	go tool mygo build -platform windows/amd64,windows/arm64 -o ../../build ./cmd/openace-app
```

- Workflow (`on: [push, pull_request]`):
  - Matriks `windows-latest` dan `macos-latest`.
  - `actions/setup-go` dengan `go-version-file: go.mod`, lalu `go vet ./...` dan `go test ./...`.
  - `web/dist` cukup berisi `.gitkeep` yang ada. Kalau embed butuh isi, buat `web/dist/index.html` kosong.

- [ ] **Step 1: Build web dan installer di worktree.**
  - Jalankan `npm run build` saja, bukan `npm ci`.
  - Jalankan kedua `go build` `openace.exe` dan `go tool mygo build` seperti di atas.
  - Expected: `build/` berisi `OpenACE Setup 0.1.0 amd64.exe` dan `OpenACE Setup 0.1.0 arm64.exe`.
- [ ] **Step 2: Periksa isi installer** dengan `7z l` kalau ada. Kalau tidak, periksa isi folder build MyGo untuk
  `windows-amd64`. Harus ada `OpenACE.exe` dan `bin/openace.exe`. Periksa juga subsystem PE kedua exe lewat
  `go tool` atau skrip Go kecil di scratchpad: `OpenACE.exe` = GUI (2), `openace.exe` = konsol (3).
- [ ] **Step 3: Tulis workflow dan README.** `git checkout web/dist/.gitkeep`.
- [ ] **Step 4: Verifikasi akhir.**
  - `go vet ./... && go test ./...`
  - `GOOS=windows GOARCH=amd64 go vet ./...` dan `GOOS=windows GOARCH=arm64 go vet ./...`
  - `cd web && npm test -- --run`
  - Expected: semuanya bersih.
- [ ] **Step 5: Commit** `build: Windows app and NSIS installers`.
