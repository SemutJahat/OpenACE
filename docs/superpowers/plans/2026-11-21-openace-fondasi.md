# OpenACE Fondasi — Rencana Implementasi (Plan 1 dari 7)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Membangun binary `openace` yang menjalankan agent CLI (Claude Code, Codex, Antigravity CLI, OpenCode) di PTY, melacak statusnya lewat hook masing-masing agent, dan menampilkan terminal live-nya di UI web. Plan ini juga menjalankan spike render Remotion.

**Architecture:** Satu binary Go. `openace serve` menyajikan HTTP API, WebSocket terminal, socket Unix untuk hook, dan UI React yang di-embed. `openace hook` dipanggil oleh hook agent dari dalam sesi dan melapor ke server lewat socket Unix, memakai token per sesi. Preset agent dan definisi hook diadaptasi dari enowX (MIT).

**Tech Stack:**
- Go 1.27, `modernc.org/sqlite`, `github.com/creack/pty`, `github.com/coder/websocket`
- React 19 + Vite + TypeScript, `@xterm/xterm` + `@xterm/addon-fit`
- Node 22+ dan Remotion v4 (khusus spike)

**Spec:** `docs/superpowers/specs/2026-11-21-openace-design.md`. Plan ini mencakup milestone 0 dan 1.

**Sumber enowX:** ekstrak `enowx-main.zip` ke folder sementara (misalnya `unzip -q enowx-main.zip -d /tmp/enowx`). File rujukan:
- `core/agent/presets.go`, `core/agent/hooks.go`, `core/agent/hooks_codex.go`
- `core/agent/settings.go` (flag model/effort)
- `core/session/session.go` (konstanta aktivitas)
- `proto/hooks.go` (nama event)

## Peta plan

| Plan | Isi | Milestone spec |
|---|---|---|
| **1 (ini)** | Spike Remotion, inti server, sesi agent di PTY, hook, terminal live | 0, 1 |
| 2 | Produksi, tugas, mesin pipeline, kanban + panel detail kartu | 2 |
| 3 | Peran, skill, team, mesin gambar, perpustakaan aset, `openace tts` | 3 |
| 4 | Render Remotion: template, `openace render`, skill `remotion-composition` | 4 |
| 5 | Cloner: `openace fetch` | 5 |
| 6 | Reviewer + Director | 6 |
| 7 | Ekspor + unggah YouTube | 7 |

Plan 2–7 ditulis setelah plan sebelumnya selesai, supaya bisa memakai antarmuka yang benar-benar sudah ada.

## Global Constraints

- Module path: `openace`. Go `1.27` di `go.mod`.
- Data disimpan di `OPENACE_HOME`, default `~/.openace`. Isinya `openace.db`, `openace.sock`, dan `sessions/<id>/` (folder default sesi).
- Server hanya listen di `127.0.0.1:7878` secara default (flag `--addr`).
- Env yang disuntikkan ke tiap sesi: `OPENACE_BIN` (path absolut binary), `OPENACE_SESSION`, `OPENACE_TOKEN` (32 byte acak, hex), `OPENACE_SOCKET`.
- Hook tidak boleh membuat agent gagal. `openace hook` selalu exit 0, termasuk saat server mati. Ke stdout ia hanya mencetak nilai `--reply` kalau flag itu diberikan (Antigravity CLI wajib menerima balasan JSON), dan tidak mencetak apa pun kalau tidak diberikan.
- Antigravity CLI (`agy`): dokumentasi resmi di https://antigravity.google/docs/cli/reference/ dan https://antigravity.google/docs/hooks/. Antigravity membaca `AGENTS.md` dan hook workspace di `.agents/hooks.json`.
- File yang diadaptasi dari enowX diberi komentar `// Adapted from enowX (MIT), <path asal>.`, dan lisensinya disalin ke `third_party/enowx/LICENSE`.
- UI dalam Bahasa Indonesia.
- Scrollback per sesi 2 MiB. Konstanta aktivitas: `activeFor = 1500ms`, `echoFor = 400ms`, `staleWorking = 15s` (dari enowX).

## Review Focus

1. **CLI belum terpasang.** Memulai sesi harus gagal dengan pesan jelas, misalnya `agy tidak ditemukan di PATH`. Tidak boleh muncul sesi "mati" di daftar. Diuji di Task 5.
2. **Tab browser ditutup lalu dibuka lagi saat agent masih jalan.** Terminal harus menampilkan ulang isi sebelumnya dari scrollback. Diuji di Task 5 dan Task 6.
3. **Agent keluar atau crash.** State menjadi `exited` dengan exit code yang benar, dan WebSocket ditutup dengan rapi. Diuji di Task 5 dan Task 6.
4. **Server di-restart saat ada sesi berjalan.** Sesi lama di DB ditandai `exited` saat startup, bukan tetap `working` selamanya. Diuji di Task 2.
5. **Hook dengan token salah atau milik sesi lain.** Harus ditolak dengan 403, dan state tidak berubah. Diuji di Task 6.

---

### Task 1: Branch, housekeeping, dan spike Remotion (throwaway)

**Files:**
- Create: `.gitignore`, `spikes/remotion/` (proyek Remotion), `spikes/remotion/FINDINGS.md`
- Commit: `docs/superpowers/specs/2026-11-21-openace-design.md`, `Code to video dan ffmpeg.md`, plan ini

**Interfaces:** tidak ada. Spike ini berdiri sendiri, dan yang dipakai plan 4 hanyalah temuannya.

- [ ] **Step 1:** Buat branch: `git checkout -b feat/fondasi`.
- [ ] **Step 2:** Buat `.gitignore` berisi `enowx-main.zip`, `/web/node_modules/`, `/web/dist/`, `/spikes/**/node_modules/`, `/spikes/**/out/`, `/openace` (binary hasil build).
- [ ] **Step 3:** Di `spikes/remotion/`, buat proyek Remotion secara manual (non-interaktif): `npm init -y && npm i remotion @remotion/cli react react-dom typescript @types/react`. Lalu buat:
  - `src/index.ts` yang memanggil `registerRoot`;
  - `src/Root.tsx` dengan `<Composition id="Short" width={1080} height={1920} fps={30} durationInFrames={…}>`, diisi:
    - `<Img>` dari `public/bg.svg` dengan zoom pelan;
    - `<Audio>` dari `public/narration.wav`;
    - subtitle per kata dari `public/alignment.json`, dengan format `[{ "word": "Halo", "startMs": 0, "endMs": 400 }, …]`.

  Narasi dibuat dengan `say -o public/narration.wav --data-format=LEF32@22050 "Halo, ini uji coba OpenACE."`. Isi `alignment.json` diketik manual, kira-kira saja.
- [ ] **Step 4:** Render dengan `npx remotion render src/index.ts Short out/short.mp4`.
  Expected: file `out/short.mp4` jadi tanpa memakai ffmpeg sistem. Untuk membuktikannya, jalankan ulang dengan `PATH` tanpa `/opt/homebrew/bin` dan pastikan tetap berhasil.
- [ ] **Step 5:** Cek dengan `npx remotion ffprobe out/short.mp4`.
  Expected: ada stream video `h264`, `1080x1920`, `30 fps`, dan stream audio `aac`.
- [ ] **Step 6:** Tulis `FINDINGS.md` berisi:
  - versi Node dan Remotion;
  - apakah Chrome Headless Shell diunduh otomatis, dan ke mana;
  - waktu render;
  - hasil ffprobe;
  - kendala yang ditemui.

  Linux belum diuji di plan ini. Catat sebagai sisa pekerjaan untuk plan 4.
- [ ] **Step 7: Commit**

```bash
git add .gitignore docs "Code to video dan ffmpeg.md" spikes/remotion
git commit -m "chore: spec, plan, and Remotion render spike"
```

---

### Task 2: Kerangka Go, folder home, dan store SQLite

**Files:**
- Create: `go.mod`, `cmd/openace/main.go`, `internal/home/home.go`, `internal/store/store.go`, `internal/store/profiles.go`, `internal/store/sessions.go`, `third_party/enowx/LICENSE`
- Test: `internal/home/home_test.go`, `internal/store/store_test.go`

**Interfaces:**
- Produces:
  - `home.Dir() string` (pakai `OPENACE_HOME`, default `~/.openace`), `home.DBPath() string`, `home.SocketPath() string`, `home.SessionDir(id string) string`
  - `store.Open(path string) (*Store, error)` (menjalankan migrasi), `(*Store).Close() error`, `store.ErrNotFound`
  - `type AgentProfile struct { ID, Name, AgentID, Model, Effort string; ExtraArgs []string; CreatedAt time.Time }`
  - `(*Store).CreateProfile(ctx, AgentProfile) (AgentProfile, error)` (mengisi `ID` dan `CreatedAt`), `ListProfiles(ctx) ([]AgentProfile, error)`, `GetProfile(ctx, id string) (AgentProfile, error)`, `DeleteProfile(ctx, id string) error`
  - `type SessionRecord struct { ID, ProfileID, AgentID, Dir, State string; ExitCode *int; CreatedAt time.Time; EndedAt *time.Time }`
  - `(*Store).PutSession(ctx, SessionRecord) error` (upsert), `ListSessions(ctx) ([]SessionRecord, error)` (terbaru dulu), `MarkOrphansExited(ctx) (int, error)`
  - `cmd/openace`: dispatcher subperintah (`serve`, `hook`, `version`) dengan paket `flag` stdlib. Perintah yang tidak dikenal mencetak bantuan dan exit 2.

- [ ] **Step 1: Write the failing tests**

```go
func TestDirUsesEnv(t *testing.T) {
	t.Setenv("OPENACE_HOME", "/tmp/x")
	if home.Dir() != "/tmp/x" || home.DBPath() != "/tmp/x/openace.db" || home.SocketPath() != "/tmp/x/openace.sock" {
		t.Fatal(home.Dir(), home.DBPath(), home.SocketPath())
	}
}

func TestProfileRoundTrip(t *testing.T) {
	s := openTemp(t) // store.Open(filepath.Join(t.TempDir(), "t.db"))
	p, err := s.CreateProfile(ctx, store.AgentProfile{Name: "Gemini Neon", AgentID: "antigravity", Model: "gemini-4-neon", ExtraArgs: []string{"--debug"}})
	// err == nil, p.ID != "", GetProfile(p.ID) deep-equals p, ListProfiles has 1, DeleteProfile then GetProfile -> store.ErrNotFound
}

func TestMarkOrphansExited(t *testing.T) {
	s := openTemp(t)
	s.PutSession(ctx, store.SessionRecord{ID: "a", AgentID: "claude", State: "working"})
	s.PutSession(ctx, store.SessionRecord{ID: "b", AgentID: "claude", State: "exited"})
	n, _ := s.MarkOrphansExited(ctx)
	// n == 1; session "a" State == "exited", EndedAt != nil, ExitCode == nil
}
```

- [ ] **Step 2:** Jalankan `go test ./internal/...`. Expected: FAIL karena paket belum ada.
- [ ] **Step 3:** Implementasikan sesuai blok Interfaces.
  - Migrasi berupa slice SQL berurutan, dan versinya disimpan di `PRAGMA user_version`.
  - `ExtraArgs` disimpan sebagai JSON.
  - ID dibuat dari 8 byte acak, hex.
  - Waktu disimpan sebagai RFC3339Nano UTC.
  - Pakai `PRAGMA journal_mode=WAL` dan `busy_timeout=5000`.
- [ ] **Step 4:** Jalankan `go test ./internal/... && go build ./cmd/openace && ./openace version`. Expected: PASS, lalu mencetak `openace dev`.
- [ ] **Step 5: Commit** dengan pesan `feat: go skeleton, home dir, sqlite store`.

---

### Task 3: Preset agent dan susunan perintah

**Files:**
- Create: `internal/agent/presets.go` (diadaptasi dari enowX `core/agent/presets.go` + `settings.go`), `internal/agent/launch.go`, `internal/agent/detect.go`
- Test: `internal/agent/launch_test.go`

**Interfaces:**
- Produces:
  - `type Preset struct { ID, Name, Command string; Args, PromptFlag, SkipPermissions, ModelFlag, EffortFlag, SignIn []string; Install, Homepage string }`. `ModelFlag` dan `EffortFlag` memakai `%s` sebagai tempat nilai, seperti di enowX.
  - `var Presets []Preset`, berisi persis empat preset, dengan urutan `claude`, `codex`, `antigravity`, `opencode`. Preset `antigravity` tidak ada di enowX dan ditulis baru: `Name: "Antigravity CLI"`, `Command: "agy"`, `Install: "curl -fsSL https://antigravity.google/cli/install.sh | bash"`, `SignIn: {"agy"}` (login lewat browser saat pertama kali jalan), `Homepage: "https://antigravity.google/docs/cli/"`. `func Find(id string) (Preset, bool)`.
  - `type Launch struct { Argv []string; Env []string; Files map[string][]byte }`. `Files` berisi path relatif ke folder sesi; diisi oleh Task 4.
  - `func BuildLaunch(p Preset, model, effort, prompt string, extra []string) Launch`. Urutan argv: `Command`, `Args`, `SkipPermissions`, model, effort, `extra`, lalu prompt. Prompt ditaruh di belakang `PromptFlag` kalau ada, kalau tidak sebagai argumen posisi terakhir. Nilai kosong dilewati.
  - `func Detect(p Preset) (path, version string, err error)`: pakai `exec.LookPath`, lalu `<cmd> --version` dengan timeout 5 detik.
- Nilai flag dari enowX:

| Preset | SkipPermissions | ModelFlag | EffortFlag | PromptFlag |
|---|---|---|---|---|
| claude | `--dangerously-skip-permissions` | `--model %s` | `--effort %s` | — (posisi) |
| codex | `--dangerously-bypass-approvals-and-sandbox` | `-c model="%s"` | `-c model_reasoning_effort="%s"` | — (posisi) |
| antigravity | `--dangerously-skip-permissions` | `--model %s` | `--effort %s` | `-i` |
| opencode | `--auto` | `--model %s` | — | `--prompt` |

- [ ] **Step 1: Write the failing test** (table test `TestBuildLaunch`):

```go
{"claude", "opus", "high", "halo", nil} -> []string{"claude", "--dangerously-skip-permissions", "--model", "opus", "--effort", "high", "halo"}
{"codex", "gpt-x", "high", "halo", nil} -> []string{"codex", "--dangerously-bypass-approvals-and-sandbox", "-c", `model="gpt-x"`, "-c", `model_reasoning_effort="high"`, "halo"}
{"antigravity", "gemini-4-neon", "high", "halo", nil} -> []string{"agy", "--dangerously-skip-permissions", "--model", "gemini-4-neon", "--effort", "high", "-i", "halo"}
{"opencode", "x/y", "high", "", []string{"--debug"}} -> []string{"opencode", "--auto", "--model", "x/y", "--debug"} // effort dropped: opencode has no flag
```

Tambahkan juga `TestDetectMissing`: `Detect(Preset{Command: "openace-no-such-cli"})` mengembalikan error yang memuat `"tidak ditemukan di PATH"`.
- [ ] **Step 2:** Jalankan `go test ./internal/agent/`. Expected: FAIL.
- [ ] **Step 3:** Implementasikan. Isi `Install`, `SignIn`, dan `Homepage` disalin dari preset enowX.
- [ ] **Step 4:** Jalankan `go test ./internal/agent/`. Expected: PASS.
- [ ] **Step 5: Commit** dengan pesan `feat: agent presets and launch builder (adapted from enowX)`.

---

### Task 4: Hook agent (Claude Code, Codex, Antigravity CLI)

**Files:**
- Create: `internal/agent/hooks.go` (diadaptasi dari enowX `hooks.go`), `internal/agent/hooks_codex.go` (diadaptasi dari enowX `hooks_codex.go`), `internal/agent/hooks_antigravity.go` (baru)
- Modify: `internal/agent/launch.go`, supaya `BuildLaunch` menambahkan hook
- Test: `internal/agent/hooks_test.go`

**Interfaces:**
- Consumes: `Preset`, `Launch`, dan `BuildLaunch` dari Task 3.
- Produces:
  - Konstanta event: `EventSessionStart = "session.start"`, `EventPromptStart = "prompt.start"`, `EventToolAfter = "tool.after"`, `EventWaiting = "waiting"`, `EventTurnDone = "turn.done"`, `EventSessionEnd = "session.end"`.
  - Konstanta state: `StateWorking = "working"`, `StateWaiting = "waiting"`, `StateDone = "done"`.
  - `func eventCommand(event, state string) string`. Hasilnya `[ -z "$OPENACE_BIN" ] || "$OPENACE_BIN" hook --event <event> [--state <state>]`.
  - `func HookArgs(agentID string) []string`. Untuk claude: `--settings <json>`. Untuk codex: argumen `-c` seperti enowX (termasuk trust hash). Untuk agent lain: nil.
  - `func replyCommand(event, state, reply string) string`. Hasilnya `if [ -n "$OPENACE_BIN" ]; then "$OPENACE_BIN" hook --event <event> [--state <state>] --reply '<reply>'; else printf '%s' '<reply>'; fi`. Jadi Antigravity selalu menerima JSON, bahkan di luar OpenACE.
  - `func AntigravityHooks() []byte`. Isinya JSON untuk `.agents/hooks.json` di folder sesi, dengan satu entri bernama `"openace"`.
  - `BuildLaunch` menambahkan `HookArgs` setelah `SkipPermissions`, dan untuk antigravity mengisi `Launch.Files[".agents/hooks.json"] = AntigravityHooks()`.
- Pemetaan event:

| Agent | Event agent → (event OpenACE, state) |
|---|---|
| claude | `SessionStart`→(session.start,"") · `UserPromptSubmit`→(prompt.start,working) · `PostToolUse`/`PostToolUseFailure`→(tool.after,working) · `Notification` matcher `permission_prompt\|elicitation_dialog`→(waiting,waiting) · `Stop`→(turn.done,done) · `SessionEnd`→(session.end,"") |
| codex | Port `codexHookArgs` dan `codexNotify` dari enowX apa adanya, lalu ganti `ENOWX_BIN` menjadi `OPENACE_BIN` |
| antigravity | `SessionStart`→(session.start,"") dengan balasan `{}` · `PreInvocation`→(prompt.start,working) dengan balasan `{}` · `PostToolUse` matcher `"*"`→(tool.after,working) dengan balasan `{}` · `Stop`→(turn.done,done) dengan balasan `{"decision":"stop"}` (selain `"continue"` berarti boleh berhenti). Timeout 5 (detik). `SessionStart`, `PreInvocation`, dan `Stop` berupa daftar handler datar tanpa matcher. `PostToolUse` memakai `matcher` + `hooks`. Antigravity tidak punya event "menunggu pengguna", jadi status itu bergantung pada fallback layar. |

- [ ] **Step 1: Write the failing tests**

```go
func TestClaudeHookArgs(t *testing.T) {
	a := HookArgs("claude") // len 2, a[0] == "--settings"; json.Unmarshal(a[1]) → hooks["Stop"][0].Hooks[0].Command == `[ -z "$OPENACE_BIN" ] || "$OPENACE_BIN" hook --event turn.done --state done`
}
func TestAntigravityHooks(t *testing.T) {
	// unmarshal AntigravityHooks(): ["openace"]["Stop"][0].Command contains `hook --event turn.done --state done --reply '{"decision":"stop"}'`, .Timeout == 5
	// ["openace"]["PostToolUse"][0].Matcher == "*"
}
func TestReplyCommandOutsideOpenACE(t *testing.T) {
	// exec `sh -c replyCommand("turn.done","done",`{"decision":"stop"}`)` with OPENACE_BIN unset → stdout == `{"decision":"stop"}`
}
func TestBuildLaunchAddsAntigravityFile(t *testing.T) {
	l := BuildLaunch(mustFind("antigravity"), "", "", "", nil) // l.Files[".agents/hooks.json"] != nil
}
func TestNoHooksForOpencode(t *testing.T) { /* HookArgs("opencode") == nil */ }
```

- [ ] **Step 2:** Jalankan `go test ./internal/agent/`. Expected: FAIL.
- [ ] **Step 3:** Implementasikan. Port bagian Codex beserta tes asalnya yang relevan dari `core/agent/hooks_test.go`.
- [ ] **Step 4:** Jalankan `go test ./internal/agent/`. Expected: PASS.
- [ ] **Step 5: Commit** dengan pesan `feat: turn hooks for claude, codex, antigravity`.

---

### Task 5: Manajer sesi PTY

**Files:**
- Create: `internal/session/ring.go`, `internal/session/session.go`, `internal/session/state.go`
- Test: `internal/session/session_test.go`, `internal/session/state_test.go`

**Interfaces:**
- Consumes: `agent.Launch` dari Task 3.
- Produces:
  - `type State string`. Nilainya: `StateStarting = "starting"`, `StateWorking = "working"`, `StateWaiting = "waiting"`, `StateDone = "done"`, `StateIdle = "idle"`, `StateExited = "exited"`.
  - `type Spec struct { ID, Dir string; Launch agent.Launch; Env []string; Cols, Rows uint16 }`.
  - `func NewManager(onChange func(*Session)) *Manager`. Ada field `Now func() time.Time`, default `time.Now`, supaya bisa diganti di tes. Ada juga field `Bin, Socket string`, yang diisi `serve` dan disuntikkan sebagai `OPENACE_BIN` dan `OPENACE_SOCKET`.
  - `(*Manager).Start(Spec) (*Session, error)`:
    - membuat `Dir` dan menulis `Launch.Files` ke dalamnya;
    - menambahkan env `OPENACE_SESSION`, `OPENACE_TOKEN`, `OPENACE_BIN`, `OPENACE_SOCKET`;
    - kalau binary tidak ditemukan, mengembalikan error yang memuat `"<cmd> tidak ditemukan di PATH"` dan tidak mendaftarkan sesi.
  - `(*Manager).Get(id) (*Session, bool)`, `List() []*Session`, `Kill(id) error`, `CloseAll()`.
  - `(*Session)`: `ID()`, `Token()`, `State() State`, `ExitCode() (int, bool)`, `Write([]byte) error`, `Resize(cols, rows uint16) error`, `Subscribe() (backlog []byte, ch <-chan []byte, cancel func())` (`ch` ditutup saat sesi selesai), `Done() <-chan struct{}`, `OnHook(event string, state State)`.
- Aturan state (`state.go`, fungsi murni `next(...)` yang mudah diuji):
  - Hook `prompt.start` atau `tool.after` → working. Hook `waiting` → waiting. Hook `turn.done` → done. Sesi yang sudah pernah menerima hook disebut "ber-hook".
  - **Sesi ber-hook** tetap memakai state dari hook. Pengecualian: kalau state `working` dan tidak ada output selama `staleWorking` (15 detik), state jadi `done`.
  - **Sesi tanpa hook**: ada output dalam `activeFor` (1,5 detik) terakhir → `working`, kecuali output itu muncul dalam `echoFor` (400 ms) setelah input pengguna (echo ketikan). Selain itu → `idle`.
  - Proses selesai → `exited` (final), dan exit code disimpan.
  - `onChange` dipanggil hanya kalau state benar-benar berubah.

- [ ] **Step 1: Write the failing tests**

```go
func TestStartEchoExit(t *testing.T)        // Launch{Argv: {"sh","-c","echo halo; exit 3"}} → backlog/ch eventually contains "halo"; <-Done(); State()==StateExited; ExitCode()==(3,true)
func TestSubscribeAfterOutputGetsBacklog(t *testing.T) // output "satu", wait, then Subscribe → backlog contains "satu"
func TestRingKeepsTail(t *testing.T)        // ring cap 8, write "0123456789" → Bytes()=="23456789"
func TestMissingBinary(t *testing.T)        // Argv {"openace-no-such-cli"} → err contains "tidak ditemukan di PATH"; len(m.List())==0
func TestEnvInjected(t *testing.T)          // sh -c 'echo $OPENACE_SESSION:$OPENACE_TOKEN' → output == s.ID()+":"+s.Token()
func TestFilesWritten(t *testing.T)         // Launch.Files {".agents/hooks.json": "{}"} → file exists in Dir
func TestStateRules(t *testing.T)           // table over next(): hooked turn.done→done; hooked working + 16s quiet→done; unhooked output 1s ago→working; unhooked output 300ms after input→idle; exited stays exited
```

- [ ] **Step 2:** Jalankan `go test ./internal/session/`. Expected: FAIL.
- [ ] **Step 3:** Implementasikan.
  - Spawn dengan `pty.StartWithSize` dari creack/pty. Ukuran default 120×32.
  - Satu goroutine membaca PTY, menulis ke ring 2 MiB, lalu fan-out ke semua subscriber. Channel subscriber dibuffer 64. Kalau subscriber penuh, frame-nya dibuang supaya sesi tidak macet.
  - Satu ticker 150 ms mengevaluasi `next(...)`.
  - Token dibuat dengan `crypto/rand`.
- [ ] **Step 4:** Jalankan `go test -race ./internal/session/`. Expected: PASS.
- [ ] **Step 5: Commit** dengan pesan `feat: pty session manager with hook and activity states`.

---

### Task 6: Server: API, WebSocket terminal, dan socket hook

**Files:**
- Create: `internal/server/server.go`, `internal/server/api.go`, `internal/server/term.go`, `internal/server/events.go`, `internal/server/hooksock.go`, `internal/hookcli/hookcli.go`
- Modify: `cmd/openace/main.go`, untuk menyambungkan `serve` dan `hook`
- Test: `internal/server/server_test.go`, `internal/hookcli/hookcli_test.go`

**Interfaces:**
- Consumes: `store.*` (Task 2), `agent.Presets/Find/BuildLaunch/Detect` (Task 3–4), `session.Manager/Session` (Task 5).
- Produces:
  - `type Config struct { Store *store.Store; Sessions *session.Manager; Bin string; Web fs.FS }`
  - `func New(cfg Config) *Server`, `(*Server).Handler() http.Handler`, `(*Server).ServeHooks(ln net.Listener) error`
  - `type SessionInfo struct { ID, ProfileID, AgentID, Dir, State string; ExitCode *int; CreatedAt time.Time }`. Ini bentuk JSON yang dipakai UI.
- Rute HTTP (JSON, error sebagai `{"error": "<pesan>"}`):

| Metode + path | Isi |
|---|---|
| `GET /api/agents` | `[{id, name, installed, path, version, signIn, install, homepage}]` dari `Detect` |
| `GET /api/profiles`, `POST /api/profiles`, `DELETE /api/profiles/{id}` | CRUD `AgentProfile`. `agentId` harus salah satu preset, kalau tidak 400. |
| `POST /api/sessions` `{profileId, dir?, prompt?}` | Kalau `dir` kosong → `home.SessionDir(id)`. Error dari `Start` (misalnya CLI tidak ada) → 400 dengan pesannya. Sukses → 201 `SessionInfo`. |
| `GET /api/sessions` | Sesi aktif dari manager, ditambah riwayat dari store |
| `DELETE /api/sessions/{id}` | Kill |
| `GET /api/sessions/{id}/term` (WS) | Server→klien: frame biner. Frame pertama berisi backlog, lalu output live. Klien→server: teks JSON `{"type":"input","data":"…"}` atau `{"type":"resize","cols":N,"rows":N}`. Saat sesi selesai, server menutup WS dengan status 1000. |
| `GET /api/events` (WS) | Server→klien: `SessionInfo` (JSON teks) setiap kali state berubah |
| `GET /*` | File dari `cfg.Web`. Path yang tidak ada → `index.html`. |

- Socket hook (Unix, `home.SocketPath()`, mode 0600): `POST /hook` dengan body `{"session","token","event","state","payload"}`. Kalau token tidak cocok dengan sesi → 403, dan `OnHook` tidak dipanggil. Kalau cocok → 204.
- `hookcli.Run(args []string, env func(string) string, stdin io.Reader, stdout io.Writer) int`. Fungsi ini membaca flag `--event`, `--state`, dan `--reply`, membaca stdin (maksimal 1 MiB), lalu POST ke `OPENACE_SOCKET` dengan timeout 3 detik. **Selalu mengembalikan 0.** Ke `stdout` ia hanya menulis nilai `--reply` apa adanya, dan itu terjadi walaupun POST gagal.
- `openace serve` menjalankan, berurutan: `MarkOrphansExited`, listener hook, lalu HTTP. Setiap perubahan state di-persist lewat `PutSession`. Saat SIGINT, menjalankan `CloseAll` dan menghapus file socket.

- [ ] **Step 1: Write the failing tests** (memakai `httptest.Server`, store sementara, dan preset tes `sh`):

```go
func TestCreateSessionMissingCLI(t *testing.T) // profile agentId "antigravity" with PATH="" → POST /api/sessions = 400, body.error contains "tidak ditemukan di PATH"; GET /api/sessions empty
func TestTermBacklogOnReconnect(t *testing.T)  // session running `sh -c 'echo halo; sleep 5'`; connect WS, read "halo", close; reconnect → first binary frame contains "halo"
func TestTermInputAndExit(t *testing.T)        // session `cat`; send {"type":"input","data":"abc\n"} → receive "abc"; Kill → WS closes with status 1000; GET /api/sessions shows state "exited"
func TestHookTokenRejected(t *testing.T)       // POST /hook wrong token → 403 and session State unchanged; right token + event turn.done state done → 204 and State()=="done"
func TestHookCLIAlwaysZero(t *testing.T)       // hookcli.Run with OPENACE_SOCKET pointing nowhere → returns 0, stdout empty; with --reply '{}' → returns 0, stdout == "{}"
```

Untuk membuat sesi di tes, tambahkan field `Config.LaunchOverride func(store.AgentProfile, string) agent.Launch` (nil di produksi). Jangan membuat preset tes masuk ke `agent.Presets`.
- [ ] **Step 2:** Jalankan `go test -race ./internal/server/ ./internal/hookcli/`. Expected: FAIL.
- [ ] **Step 3:** Implementasikan. Pakai `http.ServeMux` dengan pola metode Go 1.22+ dan `coder/websocket`.
- [ ] **Step 4:** Jalankan `go test -race ./...`. Expected: PASS.
- [ ] **Step 5: Commit** dengan pesan `feat: http api, terminal websocket, hook socket`.

---

### Task 7: UI web: halaman Agent dan Sesi dengan terminal live

**Files:**
- Create: `web/` (Vite React TS): `web/src/main.tsx`, `web/src/App.tsx`, `web/src/api.ts`, `web/src/pages/Agents.tsx`, `web/src/pages/Sessions.tsx`, `web/src/components/Terminal.tsx`, `web/src/styles.css`, `web/embed.go`
- Modify: `cmd/openace/main.go` (pakai `web.Dist`), `Makefile` (baru)
- Test: `web/src/api.test.ts` (vitest)

**Interfaces:**
- Consumes: semua rute di Task 6.
- Produces:
  - `web.Dist fs.FS`, yaitu `//go:embed all:dist` lalu `fs.Sub(..., "dist")`.
  - `make build` menjalankan `cd web && npm ci && npm run build`, lalu `go build -o openace ./cmd/openace`.
  - `make dev` menjalankan `openace serve` dan Vite dev server dengan proxy `/api` ke `127.0.0.1:7878` (termasuk WS).
- Isi UI (Bahasa Indonesia, tanpa router; navigasi kiri dengan dua item):
  - **Agent:** kartu tiap preset dengan status (`Terpasang · v…` / `Belum terpasang`, plus perintah install dan link). Di bawahnya daftar profil dan form "Profil baru" (nama, agent, model, effort, argumen tambahan) serta tombol hapus.
  - **Sesi:** form "Mulai sesi" (pilih profil, folder opsional, prompt opsional) dan daftar sesi dengan badge state (warna per state), diperbarui live lewat `/api/events`. Klik sesi membuka panel `Terminal` di kanan.
  - Komponen `Terminal` memakai xterm.js + fit addon. Ketikan dikirim sebagai `input`, dan perubahan ukuran dikirim sebagai `resize`. Saat WS tertutup, terminal menampilkan baris `[sesi selesai]`.
  - Error dari API ditampilkan apa adanya di atas form.

- [ ] **Step 1: Write the failing test**

```ts
test("encodes terminal messages", () => {
  expect(encodeInput("ls\r")).toBe('{"type":"input","data":"ls\\r"}')
  expect(encodeResize(120, 32)).toBe('{"type":"resize","cols":120,"rows":32}')
})
test("apiError surfaces server message", async () => {
  // mock fetch → 400 {"error":"agy tidak ditemukan di PATH"}; createSession rejects with Error("agy tidak ditemukan di PATH")
})
```

- [ ] **Step 2:** Jalankan `cd web && npx vitest run`. Expected: FAIL.
- [ ] **Step 3:** Implementasikan `api.ts` (`encodeInput`, `encodeResize`, `listAgents`, `listProfiles`, `createProfile`, `deleteProfile`, `listSessions`, `createSession`, `killSession`, `openEvents`, `openTerm`), lalu halaman dan komponennya.
- [ ] **Step 4:** Jalankan `cd web && npx vitest run && cd .. && make build`. Expected: PASS, dan binary `openace` jadi.
- [ ] **Step 5: Commit** dengan pesan `feat: web ui for agents and live sessions`.

---

### Task 8: Verifikasi ujung ke ujung di app asli

**Files:**
- Create: `README.md`, berisi cara build/jalan, prasyarat (Go 1.27, Node 22+), catatan lisensi Remotion, dan atribusi enowX.

- [ ] **Step 1:** Jalankan `OPENACE_HOME=$(mktemp -d) ./openace serve`, lalu buka `http://127.0.0.1:7878` di browser pane.
- [ ] **Step 2:** Di halaman Agent, pastikan Claude Code dan Codex tampil "Terpasang", dan Antigravity CLI tampil "Belum terpasang" (sesuai mesin saat plan ditulis).
- [ ] **Step 3:** Buat profil "Claude · default" lalu mulai sesi dengan prompt `balas dengan kata OK saja`. Pastikan:
  - terminal live tampil;
  - badge berubah `working`, lalu `done` (bukti hook Claude jalan);
  - menutup dan membuka lagi panel terminal menampilkan isi sebelumnya.
- [ ] **Step 4:** Ulangi langkah 3 dengan profil Codex.
- [ ] **Step 5:** Buat profil Antigravity dan mulai sesi. Expected: muncul pesan error `agy tidak ditemukan di PATH`, dan tidak ada sesi baru di daftar.
  - Kalau pemilik mengizinkan pemasangan Antigravity CLI dan sudah login, ulangi langkah 3 dengan profil ini.
  - Prompt "trust workspace" saat pertama kali jalan dijawab lewat terminal live.
  - Pastikan badge berubah `working`, lalu `done`.
  - Kalau belum dipasang, catat di README sebagai sisa pekerjaan.
- [ ] **Step 6:** Matikan server saat ada sesi berjalan, lalu nyalakan lagi. Sesi lama harus tampil `exited`.
- [ ] **Step 7: Commit** dengan pesan `docs: readme and e2e verification notes`.
