# OpenACE Produksi — Rencana Implementasi (Plan 2 dari 7)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Pemilik bisa membuat produksi dari template alur. Mesin pipeline lalu menurunkan tugas, menjalankan agent per peran sesuai urutan DAG, dan menentukan selesai/gagal dari laporan agent dan artefak wajib. Semua terlihat di kanban dengan panel detail kartu.

**Architecture:**
- **Paket baru:**
  - `internal/catalog` berisi data peran dan template bawaan, plus penyusun prompt tugas.
  - `internal/pipeline` adalah mesin deterministik. Ia memakai store dan sebuah `Starter` (antarmuka ke manajer sesi), sehingga bisa diuji tanpa PTY.
  - `internal/agentcli` adalah CLI yang dipanggil agent dari dalam sesinya.
- **Server:** ditambah API produksi/tugas dan endpoint socket agent.
- **UI:** ditambah halaman Produksi dan papan kanban.

**Tech Stack:**
- Go 1.27 dan paket yang sudah ada (tanpa dependensi baru).
- React 19 + Vite + TS dan `@xterm/xterm` yang sudah ada.

**Spec:** `docs/superpowers/specs/2026-11-21-openace-design.md` (§6.2, §6.5, §6.6, §6.11), milestone 2.

## Global Constraints

- Semua aturan Plan 1 tetap berlaku:
  - server hanya loopback;
  - Host divalidasi;
  - token sesi dibandingkan constant-time;
  - JSON camelCase;
  - teks UI dan pesan error dalam Bahasa Indonesia.
- **Status tugas** (disimpan): `backlog`, `queued`, `running`, `needs_you`, `done`, `failed`.
- **Kolom kanban** dihitung, tidak disimpan. `column(task, sessionState, roleID)`:

  | Kondisi | Kolom |
  |---|---|
  | `backlog` | `backlog` |
  | `queued` | `antre` |
  | `running` dan peran `reviewer` | `review` |
  | `running` dan sessionState `waiting` | `butuh_kamu` |
  | `running` lainnya | `dikerjakan` |
  | `needs_you` | `butuh_kamu` |
  | `done` | `selesai` |
  | `failed` | `gagal` |

  Label UI: Backlog, Antre, Dikerjakan, Butuh kamu, Review, Selesai, Gagal.
- **Outcome laporan** (dari enowX `GOAOutcomes`): `done`, `partly`, `nothing`, `blocked`, `refused`, `failed`.
- **Aturan selesai** (spec §6.6), dihitung oleh mesin, bukan agent:

  | Laporan | Hasil |
  |---|---|
  | `done` dan semua pola output wajib peran cocok minimal satu file di folder produksi | `done` |
  | `done` tetapi ada output yang kurang | `needs_you`, note `artefak wajib belum ada: <pola>` |
  | `failed` | `failed` |
  | `partly`, `nothing`, `blocked`, `refused` | `needs_you` |

  Tidak ada retry otomatis (dipilih pemilik). Pemilik mengulang lewat tombol Ulangi.
- **Giliran selesai tanpa laporan:** tugas `running` yang sesinya `done` (hook turn-end) selama 30 detik tanpa laporan jadi `needs_you` dengan note `giliran selesai tanpa laporan`. Kalau sesinya `exited` tanpa laporan, tugas jadi `failed` dengan note `sesi berakhir tanpa laporan`.
- **Setelah `done` atau `failed`,** sesi tugas dihentikan untuk membebaskan slot. Sesi tugas `needs_you` dibiarkan hidup supaya pemilik bisa mengetik.
- **Batas paralel:** `MaxParallel` default 3 (dipilih pemilik). Yang dihitung hanya tugas `running`.
- **Ulangi tugas:**
  - Tugas itu kembali ke `queued`, dengan `attempt+1`, laporan dikosongkan, dan profil opsional diganti.
  - Semua tugas sesudahnya di DAG (transitif) kembali ke `backlog`, dan sesi mereka yang hidup dihentikan.
  - Ulangi boleh dari `needs_you`, `failed`, dan `done`.
- **Folder produksi:** `<OPENACE_HOME>/productions/<id>/` dengan isi:
  - `brief.md`, `CLAUDE.md`, `AGENTS.md`;
  - subfolder `assets/ source/ research/ script/ design/ audio/ remotion/ renders/ export/`.

  Folder ini milik OpenACE, jadi:
  - Claude Code memercayai root `productions/` sekali;
  - Antigravity memercayai path persis folder produksi.

  Caranya sama dengan folder sesi, dan path harus di-resolve symlink-nya.
- **Cwd dan instruksi tugas:**
  - Semua tugas berjalan dengan cwd di folder produksi.
  - `CLAUDE.md` dan `AGENTS.md` berisi aturan umum produksi yang sama untuk semua tugas, supaya tugas paralel tidak saling timpa.
  - Detail tugas ada di prompt awal dan bisa dibaca ulang lewat `"$OPENACE_BIN" task show`.
- **Env tambahan sesi tugas:** `OPENACE_TASK=<task id>`. `OPENACE_SESSION`, `OPENACE_TOKEN`, `OPENACE_BIN` dan `OPENACE_SOCKET` tetap seperti Plan 1.
- **Perintah agent:**
  - `openace report --outcome <o> [--note <teks>]`
  - `openace ask <pertanyaan>`
  - `openace artifact put <path> [--kind <k>]`
  - `openace artifact list`
  - `openace artifact get <path>`
  - `openace task show`

  Aturan:
  - Semuanya lewat socket Unix yang sama dengan hook, path `POST /agent/<aksi>`.
  - Exit code: 0 sukses, 1 ditolak/gagal (pesan ke stderr), 2 salah pakai.
  - Berbeda dengan `openace hook`, perintah ini boleh gagal.
- **Auth socket agent:**
  - `session` dan `token` harus cocok (constant-time).
  - Sesi masih hidup, dan sesi itu memang sesi aktif tugas `task`.
  - Laporan untuk tugas yang sudah tidak `running`/`needs_you` ditolak dengan 409.
- **Path artefak dan file:**
  - Path selalu relatif ke folder produksi.
  - Path absolut, `..`, dan symlink yang keluar dari folder produksi ditolak.
- **Template bawaan Plan 2** (dipilih pemilik): hanya `riset-naskah` (Researcher → Scriptwriter), karena peran lain butuh alat dari plan berikutnya (gambar/TTS: Plan 3, render: Plan 4, Cloner: Plan 5, Reviewer: Plan 6, ekspor: Plan 7).
  - Data semua sembilan peran sudah ada di katalog.
  - Template lain ditambahkan oleh plan yang membawa alatnya.
- **Pemetaan peran → profil disimpan per produksi** (dipilih di form produksi baru). Team yang bisa diedit menyusul di Plan 3 dan nantinya mengisi pemetaan ini.

## Review Focus

1. **Server mati saat produksi jalan.** Saat start, tugas `running` dan `needs_you` yang sesinya sudah tidak ada jadi `needs_you` dengan note `sesi hilang saat server mati`. Tugas `queued` dijadwalkan lagi. Diuji di Task 4 (`TestRecoverAfterRestart`).
2. **Laporan palsu atau ganda.** Token sesi lain, tugas yang bukan miliknya, laporan kedua setelah `done`, dan laporan setelah Hentikan harus ditolak, dan status tidak berubah. Diuji di Task 4 dan Task 6.
3. **Path keluar folder produksi** lewat `artifact put` atau endpoint file (`../`, path absolut, symlink ke luar) ditolak. Diuji di Task 2 (`SafeJoin`) dan Task 6.
4. **Ulangi saat tugas sesudahnya sedang jalan.** Sesi hilir dihentikan dan statusnya kembali ke `backlog`, tanpa sesi yatim. Diuji di Task 4 (`TestRetryResetsDownstream`).
5. **Agent selesai giliran tapi lupa lapor.** Kartu tidak boleh diam di Dikerjakan selamanya. Diuji di Task 4 (`TestTurnDoneWithoutReport`).

---

## Peta file

| File | Task |
|---|---|
| `internal/session/*` (stop halus, log saat exit, lepas dari registry) | 1 |
| `internal/server/term.go`, `internal/server/events.go` | 1 |
| `internal/store/productions.go`, `tasks.go`, `artifacts.go`, `safepath.go` + migrasi 2 | 2 |
| `internal/catalog/roles.go`, `templates.go`, `prompt.go` | 3 |
| `internal/pipeline/engine.go`, `column.go` | 4 |
| `internal/agentcli/agentcli.go`, `cmd/openace/main.go` (subperintah baru) | 5 |
| `internal/server/productions.go`, `agentsock.go`, `files.go`, wiring di `server.go` dan `main.go` | 6 |
| `web/src/api.ts`, `pages/Productions.tsx`, `pages/Board.tsx`, `components/TaskPanel.tsx`, `App.tsx`, `styles.css` | 7 |
| `README.md` | 8 |

Gelombang paralel: A = Task 1, 2, 3, 5, 7. B = Task 4. C = Task 6. D = Task 8.

---

### Task 1: Sisa Plan 1 — stop halus, log terminal sesi yang selesai, event list

**Files:**
- Modify: `internal/session/session.go`, `internal/server/term.go`, `internal/server/events.go`
- Test: `internal/session/session_test.go`, `internal/server/server_test.go`

**Interfaces:**
- Produces:
  - `Manager.LogDir string`. Kalau diisi, saat proses keluar backlog ring ditulis ke `<LogDir>/<id>.log` (mode 0600, maksimal 2 MiB), lalu sesi dilepas dari registry. Ring tidak lagi ditahan setelah exit. Urutannya: exited dan onChange tetap terjadi sebelum `Done()` ditutup, dan log sudah tertulis sebelum `Done()` ditutup.
  - `Manager.Kill(id)` mengirim SIGTERM ke process group, menunggu 3 detik, lalu SIGKILL kalau masih hidup.
  - `serve` mengisi `LogDir = <home>/logs`.
  - WS terminal untuk sesi yang tidak hidup: kalau `<LogDir>/<id>.log` ada, kirim isinya lalu tutup dengan 1000. Kalau tidak ada, 404 seperti sekarang.

- [ ] **Step 1: Tes gagal**
  - `TestLogWrittenOnExit`: proses `printf hi` selesai, lalu `<LogDir>/<id>.log` berisi `hi`, dan `Get(id)` mengembalikan `false` setelah `Done()`.
  - `TestKillGraceful`: proses yang menangkap TERM lalu menulis `bye` dan exit. Setelah `Kill`, log berisi `bye`.
  - `TestKillEscalates`: proses yang mengabaikan TERM tetap mati dalam waktu kurang dari 5 detik.
  - Di server, `TestTermServesLogOfEndedSession`: setelah sesi selesai, WS terminal menerima isi log lalu close 1000.
- [ ] **Step 2:** Jalankan `go test ./internal/session/ ./internal/server/`. Expected: FAIL.
- [ ] **Step 3:** Implementasikan.
- [ ] **Step 4:** Jalankan `go test -race ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat: graceful stop and persisted terminal log for ended sessions`.

---

### Task 2: Store — produksi, tugas, event tugas, artefak

**Files:**
- Create: `internal/store/productions.go`, `internal/store/tasks.go`, `internal/store/artifacts.go`, `internal/store/safepath.go`
- Modify: `internal/store/store.go` (tambah migrasi kedua; migrasi pertama jangan diubah)
- Test: `internal/store/production_test.go`, `internal/store/safepath_test.go`

**Interfaces:**
- Produces:
  - `type Production struct { ID, Title, Brief, TemplateID, Language, Dir, Status string; Platforms []string; Roles map[string]string /* roleID → profileID */; CreatedAt time.Time }`. Status: `active`, `done`.
  - `CreateProduction(ctx, Production) (Production, error)` mengisi ID dan CreatedAt.
  - `GetProduction(ctx, id) (Production, error)`.
  - `ListProductions(ctx) ([]Production, error)`, terbaru dulu.
  - `SetProductionStatus(ctx, id, status) error`.
  - `type Task struct { ID, ProductionID, StageID, RoleID, ProfileID, Status, SessionID, Outcome, Note, Question string; DependsOn []string /* task IDs */; Attempt int; StartedAt, EndedAt *time.Time; CreatedAt time.Time }`.
  - `CreateTasks(ctx, []Task) ([]Task, error)` dijalankan dalam satu transaksi dan mengisi ID. `DependsOn` boleh berisi `StageID` di input. Store menerjemahkannya ke ID tugas dari batch yang sama.
  - `GetTask`, `ListTasks(ctx, productionID)` (urut CreatedAt lalu ID), `ListTasksByStatus(ctx, statuses ...string)`, `UpdateTask(ctx, Task) error` (seluruh baris).
  - `type TaskEvent struct { ID, TaskID, Kind, Text string; At time.Time }`. Kind: `status`, `report`, `ask`, `answer`, `retry`, `artifact`.
  - `AddTaskEvent(ctx, TaskEvent) error` dan `ListTaskEvents(ctx, taskID) ([]TaskEvent, error)` (urut waktu).
  - `type Artifact struct { ID, ProductionID, TaskID, Path, Kind, Origin string; Version int; CreatedAt time.Time }`.
  - `PutArtifact(ctx, Artifact) (Artifact, error)`: Version = versi terakhir untuk (ProductionID, Path) + 1.
  - `ListArtifacts(ctx, productionID) ([]Artifact, error)`: hanya versi terakhir per path.
  - `func SafeJoin(root, rel string) (string, error)`:
    - menolak path absolut, `..` yang keluar, dan path kosong;
    - kalau target atau parent-nya ada, melakukan EvalSymlinks dan memastikan hasilnya masih di dalam root (root juga di-resolve);
    - mengembalikan path absolut.

- [ ] **Step 1: Tes gagal**
  - `TestProductionRoundTrip`: Platforms dan Roles kembali utuh.
  - `TestCreateTasksResolvesStageDeps`: dua tugas dengan DependsOn `["research"]`, lalu tugas kedua menunjuk ID tugas pertama.
  - `TestUpdateTask`.
  - `TestArtifactVersions`: put dua kali path yang sama, lalu list mengembalikan satu baris dengan Version 2.
  - `TestTaskEventsOrdered`.
  - `TestSafeJoin` dengan tabel kasus:
    - `a/b.md` ok;
    - `../x` ditolak;
    - `/etc/passwd` ditolak;
    - `a/../../x` ditolak;
    - symlink `out → /tmp` lalu `out/x` ditolak;
    - path yang belum ada di dalam root ok.
- [ ] **Step 2:** Jalankan `go test ./internal/store/`. Expected: FAIL.
- [ ] **Step 3:** Implementasikan. Slice dan map disimpan sebagai JSON TEXT, waktu memakai `timeLayout` yang sudah ada.
- [ ] **Step 4:** Jalankan `go test -race ./internal/store/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat: store productions, tasks, task events and artifacts`.

---

### Task 3: Katalog peran, template, dan prompt tugas

**Files:**
- Create: `internal/catalog/roles.go`, `internal/catalog/templates.go`, `internal/catalog/prompt.go`
- Test: `internal/catalog/catalog_test.go`

**Interfaces:**
- Produces:
  - `type Role struct { ID, Name, Goal, Instructions string; Outputs []string }`. Outputs berisi pola glob relatif ke folder produksi.
  - `var Roles []Role` berisi sembilan peran dari spec §6.3 dengan ID: `researcher`, `cloner`, `scriptwriter`, `designer`, `narrator`, `composer`, `publisher`, `reviewer`, `director`. Output utama mengikuti tabel §6.3:
    - researcher: `research/research.md`;
    - scriptwriter: `script/script.md`, `script/storyboard.json`;
    - cloner: `source/transcript.md`, `source/blueprint.md`;
    - designer: `design/style.md`;
    - narrator: `audio/*.mp3`, `audio/alignment.json`;
    - composer: `renders/*.mp4`;
    - publisher: `export/*/*`;
    - reviewer: `review.json`;
    - director: tanpa output.
  - Instructions berisi 3–6 kalimat dalam Bahasa Indonesia per peran.
  - `func FindRole(id string) (Role, bool)`.
  - `type Stage struct { ID, Role string; After []string }` dan `type Template struct { ID, Name, ContentType string; Stages []Stage }`.
  - `var Templates []Template` berisi satu template: `{ID: "riset-naskah", Name: "Riset & Naskah", ContentType: "video", Stages: [{research, researcher}, {script, scriptwriter, After: [research]}]}`.
  - `func FindTemplate(id string) (Template, bool)`.
  - `func (t Template) Validate() error` menolak role tidak dikenal, After yang menunjuk stage tidak ada, ID ganda, dan siklus.
  - `func TaskPrompt(in PromptInput) string` dengan `type PromptInput struct { Role Role; Production store.Production; Inputs []string /* output wajib dari tahap sebelumnya */; Note string /* catatan ulang dari pemilik, boleh kosong */ }`. Prompt dalam bahasa produksi (default Indonesia) memuat:
    - peran dan tujuannya;
    - instruksi peran;
    - judul dan brief, atau tunjukan ke `brief.md`;
    - daftar file input;
    - daftar output wajib;
    - catatan ulang kalau ada;
    - aturan lapor yang menyebut persis `"$OPENACE_BIN" artifact put <path>`, `"$OPENACE_BIN" report --outcome done --note "<ringkasan>"`, `"$OPENACE_BIN" ask "<pertanyaan>"`, dan daftar outcome yang sah.
  - `func ProductionInstructions(p store.Production) string` adalah isi `CLAUDE.md`/`AGENTS.md`. Isinya aturan umum (kerja hanya di folder ini, tulis output ke subfolder yang benar, selalu lapor lewat `report`) dan perintah `"$OPENACE_BIN" task show` untuk membaca ulang tugas.

- [ ] **Step 1: Tes gagal**
  - `TestAllTemplatesValid`.
  - `TestValidateRejectsCycle`, `TestValidateRejectsUnknownRole`.
  - `TestRolesHaveOutputs` (semua kecuali director).
  - `TestTaskPromptMentionsReportAndOutputs`: prompt memuat `report --outcome done`, tiap pola output, dan tiap input.
  - `TestProductionInstructionsMentionsTaskShow`.
- [ ] **Step 2:** Jalankan `go test ./internal/catalog/`. Expected: FAIL.
- [ ] **Step 3:** Implementasikan.
- [ ] **Step 4:** Jalankan `go test ./internal/catalog/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat: built-in roles, flow templates and task prompts`.

---

### Task 4: Mesin pipeline

**Files:**
- Create: `internal/pipeline/engine.go`, `internal/pipeline/column.go`
- Test: `internal/pipeline/engine_test.go`, `internal/pipeline/column_test.go`

**Interfaces:**
- Consumes: store (Task 2) dan catalog (Task 3).
- Produces:
  - `type Starter interface`:
    - `StartTask(t store.Task, p store.Production, prompt string) (sessionID string, err error)`
    - `StopSession(sessionID string)`
    - `Inject(sessionID, text string) error`
    - `SessionState(sessionID string) (state string, alive bool)`
  - `type Engine struct { Store *store.Store; Starter Starter; MaxParallel int; Now func() time.Time; OnChange func(store.Task) }`
  - `NewProduction(ctx, NewProduction) (store.Production, []store.Task, error)`:
    - membuat folder produksi berikut subfolder, `brief.md`, `CLAUDE.md` dan `AGENTS.md`;
    - menyimpan produksi;
    - menurunkan satu tugas per stage dengan `ProfileID` dari `Roles[stage.Role]`, lalu memanggil `Schedule`.
  - `NewProduction` menolak template tidak dikenal, dan peran tanpa profil.
  - `type NewProduction struct { Title, Brief, TemplateID, Language string; Platforms []string; Roles map[string]string; Root string /* <home>/productions, resolved */ }`
  - `Schedule(ctx) error`:
    - `backlog` jadi `queued` kalau semua DependsOn `done`;
    - `queued` dimulai (urut CreatedAt) selama jumlah `running` < MaxParallel: `StartTask` dengan `catalog.TaskPrompt`, status `running`, simpan `SessionID` dan `StartedAt`;
    - kalau `StartTask` gagal, tugas jadi `needs_you` dengan note berisi errornya;
    - kalau semua tugas produksi `done`, produksi jadi `done`.
  - `Report(ctx, sessionID, taskID, outcome, note string) error`:
    - mengembalikan `ErrForbidden` kalau sessionID bukan sesi aktif tugas;
    - mengembalikan `ErrConflict` kalau status bukan `running`/`needs_you`, dan `ErrBadOutcome` untuk outcome tidak sah;
    - menerapkan aturan selesai (Global Constraints), mencatat event `report`, dan menghentikan sesi kalau status akhirnya `done`/`failed`, lalu `Schedule`.
  - `Ask(ctx, sessionID, taskID, question string) error`: tugas jadi `needs_you`, `Question` diisi, dan event `ask` dicatat.
  - `Answer(ctx, taskID, text string) error`: `Inject(sessionID, text+"\r")`, `Question` dikosongkan, status kembali ke `running`, dan event `answer` dicatat. Kalau sesi sudah mati, mengembalikan `ErrConflict`.
  - `SessionChanged(ctx, sessionID, state string, exitCode *int)` dipanggil server dari onChange sesi:
    - mencatat kapan sesi masuk `done`;
    - kalau `exited` sementara tugas `running`, tugas jadi `failed` dengan note `sesi berakhir tanpa laporan`;
    - kalau `exited` sementara tugas `needs_you`, status tetap, SessionID dikosongkan, dan note ditambah `sesi berakhir`.
  - `Tick(ctx)` dipanggil server tiap 5 detik:
    - tugas `running` yang sesinya `done` lebih dari 30 detik tanpa laporan jadi `needs_you` dengan note `giliran selesai tanpa laporan`;
    - lalu memanggil `Schedule`.
  - `Retry(ctx, taskID, profileID string) error`: aturan Ulangi (Global Constraints), event `retry`, lalu `Schedule`.
  - `Stop(ctx, taskID) error`: menghentikan sesi, tugas jadi `failed` dengan note `dihentikan pemilik`.
  - `Recover(ctx) error` dijalankan sekali saat start (Review Focus 1), lalu `Schedule`.
  - `TaskPromptFor(ctx, taskID) (string, error)` untuk `openace task show`.
  - `func Column(t store.Task, sessionState string) string` mengikuti tabel kolom di Global Constraints.
  - Setiap perubahan tugas memanggil `OnChange(task)` setelah tersimpan.
  - Engine memakai satu mutex; semua metode publik aman dipakai bersamaan.

- [ ] **Step 1: Tes gagal** (pakai fake `Starter` yang mencatat panggilan, store di `t.TempDir()`, dan `Now` yang bisa dimajukan):
  - `TestNewProductionCreatesFolderAndTasks`.
  - `TestScheduleRespectsDepsAndLimit`: template uji tiga stage dengan dua stage paralel dan MaxParallel 1. Hanya satu yang jalan; setelah yang pertama `done`, yang berikutnya mulai.
  - `TestReportDoneNeedsArtifacts`: `done` tanpa file jadi `needs_you` dengan note memuat pola. Setelah file dibuat, tugas diulang dan `done`.
  - `TestReportOutcomes`: tabel outcome ke status.
  - `TestReportForbiddenAndConflict`: sesi lain, laporan kedua, dan laporan setelah Stop.
  - `TestTurnDoneWithoutReport`.
  - `TestExitWithoutReportFails`.
  - `TestRetryResetsDownstream`: hilir yang `running` dihentikan lewat `StopSession` dan kembali ke `backlog`.
  - `TestAskAnswerInjects`.
  - `TestRecoverAfterRestart`.
  - `TestColumn`: tabel.
  - `TestProductionDoneWhenAllDone`.
- [ ] **Step 2:** Jalankan `go test ./internal/pipeline/`. Expected: FAIL.
- [ ] **Step 3:** Implementasikan.
- [ ] **Step 4:** Jalankan `go test -race ./internal/pipeline/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat: deterministic pipeline engine`.

---

### Task 5: CLI agent (`report`, `ask`, `artifact`, `task show`)

**Files:**
- Create: `internal/agentcli/agentcli.go`
- Modify: `cmd/openace/main.go` (tambah subperintah `report`, `ask`, `artifact`, `task`)
- Test: `internal/agentcli/agentcli_test.go`, `cmd/openace/main_test.go`

**Interfaces:**
- Produces:
  - `func Run(cmd string, args []string, env func(string) string, stdout, stderr io.Writer) int`.
  - Request ke `POST http://unix/agent/<aksi>` di `OPENACE_SOCKET`. Badan JSON selalu berisi `{session, token, task}` dari env, ditambah:

    | Perintah | Aksi | Badan tambahan | Respons |
    |---|---|---|---|
    | `report` | `report` | `{outcome, note}` | — |
    | `ask` | `ask` | `{question}` | — |
    | `artifact put <path> [--kind k]` | `artifact-put` | `{path, kind}` | `{version}`, dicetak `<path> v<version>` |
    | `artifact list` | `artifact-list` | — | `[{path, kind, version}]`, dicetak satu per baris |
    | `artifact get <path>` | `artifact-get` | `{path}` | `{abs}`, mencetak path absolut |
    | `task show` | `task` | — | `{prompt}`, dicetak apa adanya |

  - Error:
    - env hilang: stderr `openace: bukan sesi tugas OpenACE (OPENACE_TASK kosong)`, exit 1;
    - respons non-2xx: stderr berisi pesan dari server, exit 1;
    - flag salah: exit 2.
  - `ask` setelah sukses mencetak `pertanyaan terkirim; jawabannya akan diketik ke sesi ini`.
  - Kontrak server (dipenuhi Task 6):
    - error dikembalikan sebagai `{"error": "<pesan>"}` dengan status 400/403/409;
    - sukses 200 dengan JSON di atas, atau 204.

- [ ] **Step 1: Tes gagal** dengan server Unix socket palsu di `os.MkdirTemp("", "oa")`:
  - `TestReportSendsBody`.
  - `TestArtifactPutPrintsVersion`.
  - `TestServerErrorExit1`: stderr memuat pesan server.
  - `TestMissingEnvExit1`.
  - `TestBadFlagsExit2`.
  - `TestTaskShowPrintsPrompt`.
  - Di `cmd/openace`: subperintah baru terdaftar di bantuan.
- [ ] **Step 2:** Jalankan `go test ./internal/agentcli/ ./cmd/openace/`. Expected: FAIL.
- [ ] **Step 3:** Implementasikan.
- [ ] **Step 4:** Jalankan `go test -race ./internal/agentcli/ ./cmd/openace/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat: agent commands report, ask, artifact and task show`.

---

### Task 6: Server — API produksi/tugas, socket agent, file produksi, wiring

**Files:**
- Create: `internal/server/productions.go`, `internal/server/agentsock.go`, `internal/server/files.go`
- Modify: `internal/server/server.go`, `internal/server/events.go`, `internal/server/hooksock.go`, `internal/server/api.go` (trust umum), `cmd/openace/main.go`
- Test: `internal/server/productions_test.go`, `internal/server/agentsock_test.go`

**Interfaces:**
- Consumes: Engine dan Column (Task 4), catalog (Task 3), store (Task 2), kontrak socket (Task 5), Manager.LogDir (Task 1).
- Produces:
  - `Config.Pipeline *pipeline.Engine`. Server menyediakan `Starter` yang memakai Manager. `StartTask`:
    - membangun launch dari profil (atau `LaunchOverride`);
    - Env tambahan `OPENACE_TASK`;
    - cwd di folder produksi;
    - trust seperti folder sesi: Claude memercayai root `productions/`, Antigravity memercayai folder produksi;
    - TrustCodexHooks untuk codex;
    - mendaftarkan sesi ke `live` dan store.
  - `Inject` menulis ke PTY.
  - `SessionChanged` meneruskan ke `Engine.SessionChanged`.
  - Rute HTTP baru:

    | Rute | Isi |
    |---|---|
    | `GET /api/templates` | `[{id, name, contentType, stages:[{id, role, after}]}]` |
    | `GET /api/roles` | `[{id, name, goal, outputs}]` |
    | `GET /api/productions` | `[ProductionJSON]`, ProductionJSON = `{id, title, brief, templateId, language, platforms, roles, status, createdAt, taskCounts:{<column>: n}}` |
    | `POST /api/productions` | `{title, brief, templateId, language, platforms, roles}` → 201 `{production, tasks}`. Error validasi 400 |
    | `GET /api/productions/{id}` | `{production, tasks:[TaskJSON], artifacts:[ArtifactJSON]}` |
    | `GET /api/tasks/{id}` | `{task: TaskJSON, events:[{kind, text, at}]}` |
    | `POST /api/tasks/{id}/retry` | `{profileId?}` → 204 |
    | `POST /api/tasks/{id}/stop` | 204 |
    | `POST /api/tasks/{id}/answer` | `{text}` → 204 |
    | `GET /api/productions/{id}/files/{path...}` | isi file lewat `SafeJoin`, Content-Type dari ekstensi, 404 kalau tidak ada |

    - TaskJSON = `{id, productionId, stageId, roleId, roleName, status, column, profileId, sessionId, sessionState, attempt, outcome, note, question, dependsOn, startedAt, endedAt, createdAt}`.
    - ArtifactJSON = `{path, kind, version, origin, taskId, createdAt}`.
  - `/api/events` mengirim pesan bertipe `{type: "session"|"task"|"production", data}`. Tipe `session` berisi SessionInfo seperti sebelumnya.
  - Endpoint socket `POST /agent/{aksi}` sesuai kontrak Task 5. Auth: Global Constraints. Error memakai `{"error"}` dengan 403 (auth), 409 (konflik) dan 400 (input).
  - `artifact-put`:
    - `SafeJoin`, file harus ada (400 `file tidak ada`);
    - Origin `task:<taskID>`;
    - event `artifact` dicatat.
  - `serve`:
    - membuat Engine dengan `Root = <home>/productions` (resolved) dan MaxParallel 3;
    - menjalankan `Recover`;
    - menjalankan goroutine `Tick` tiap 5 detik yang berhenti saat ctx selesai;
    - mengisi `Manager.LogDir`.

- [ ] **Step 1: Tes gagal** (pakai `LaunchOverride` yang menjalankan `/bin/sh -c` script tiruan agent; script itu memanggil binary `openace` hasil `go build` di TestMain lewat `$OPENACE_BIN`):
  - `TestProductionFlowEndToEnd`: script tahap research menulis `research/research.md`, lalu `artifact put`, lalu `report --outcome done`. Tahap script ikut berjalan, dan produksi akhirnya `done`. Event WS bertipe `task` diterima.
  - `TestAgentSocketRejectsForeignToken`.
  - `TestAgentSocketRejectsOtherTask`.
  - `TestFilesRejectsTraversal`: `..%2f`, path absolut, dan symlink.
  - `TestRetryAndStopRoutes`.
  - `TestAnswerInjectsIntoPTY`: script `read x; echo got:$x` menerima jawaban.
  - `TestTemplatesAndRoles`.
  - `TestProductionTrustUsesResolvedRoot`, memakai TrustHome.
- [ ] **Step 2:** Jalankan `go test ./internal/server/`. Expected: FAIL.
- [ ] **Step 3:** Implementasikan.
- [ ] **Step 4:** Jalankan `go test -race ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat: production and task api, agent socket, production files`.

---

### Task 7: UI — Produksi, kanban, panel detail kartu

**Files:**
- Create: `web/src/pages/Productions.tsx`, `web/src/pages/Board.tsx`, `web/src/components/TaskPanel.tsx`
- Modify: `web/src/api.ts`, `web/src/App.tsx`, `web/src/styles.css`, `web/src/pages/Sessions.tsx` (event bertipe)
- Test: `web/src/api.test.ts`, `web/src/board.test.ts`

**Interfaces:**
- Consumes: semua rute dan bentuk JSON di Task 6, persis.
- Produces UI (Bahasa Indonesia):
  - **Navigasi:** Produksi (default), Agent, Sesi.
  - **Produksi:**
    - daftar produksi berisi judul, template, status, dan ringkasan jumlah per kolom;
    - tombol "Produksi baru" membuka form berisi judul, brief (textarea), template, bahasa (default `id`), checkbox platform (YouTube Shorts, Instagram, Facebook, TikTok), dan satu dropdown profil per peran di template (default profil pertama);
    - setelah dibuat, papan produksi itu langsung dibuka.
  - **Papan:**
    - tujuh kolom berurutan: Backlog, Antre, Dikerjakan, Butuh kamu, Review, Selesai, Gagal;
    - kartu berisi nama peran, nama profil + model, durasi (dari startedAt sampai endedAt atau sekarang), note singkat, dan thumbnail kalau artefak terakhir tugas itu gambar;
    - papan diperbarui live dari event `task`.
  - **Panel detail** (klik kartu, panel kanan):
    - `Terminal` untuk `task.sessionId`. Komponen yang ada sudah menangani sesi hidup maupun log sesi selesai dari Task 1;
    - note, outcome, dan question;
    - kotak jawaban yang tampil kalau `column === "butuh_kamu"` dan sesi masih hidup;
    - daftar artefak tugas dengan preview menurut ekstensi lewat rute files: teks/md/json di `<pre>`, gambar `<img>`, audio `<audio>`, video `<video>`;
    - riwayat event;
    - tombol Hentikan (kalau running), dan Ulangi dengan dropdown profil.
  - `openEvents` diubah ke pesan bertipe. Daftar dimuat ulang **setelah** WS terbuka, supaya perubahan di antara fetch dan open tidak hilang.
  - `export function groupByColumn(tasks: TaskInfo[]): Record<Column, TaskInfo[]>` dan `export function duration(t: TaskInfo, now: number): string` dibuat murni supaya bisa diuji.

- [ ] **Step 1: Tes gagal**
  - `groupByColumn`: semua kolom ada walau kosong, dan urutannya benar.
  - `duration`.
  - Parsing pesan event bertipe.
- [ ] **Step 2:** Jalankan `cd web && npx vitest run`. Expected: FAIL.
- [ ] **Step 3:** Implementasikan.
- [ ] **Step 4:** Jalankan `npx vitest run && npx tsc --noEmit && npm run build`. Expected: PASS.
- [ ] **Step 5: Commit** `feat: productions page, kanban board and task panel`.

---

### Task 8: README dan verifikasi E2E di app asli

**Files:**
- Modify: `README.md`

- [ ] **Step 1:** README: bagian Produksi dan kanban, perintah agent, folder produksi, dan catatan trust untuk folder produksi. Sisa pekerjaan diperbarui.
- [ ] **Step 2 (controller, browser pane):** `make build`, jalankan server, buat produksi "Riset & Naskah" dengan profil Claude Haiku untuk kedua peran. Pastikan:
  - kartu bergerak dari Antre ke Dikerjakan ke Selesai;
  - Scriptwriter mulai setelah Researcher selesai;
  - panel menampilkan terminal live, lalu log setelah selesai, plus preview `research.md`;
  - produksi berstatus `done`.
- [ ] **Step 3 (controller):** Ulangi tugas Researcher. Scriptwriter harus kembali ke Backlog lalu jalan lagi.
- [ ] **Step 4 (controller):** Ulangi produksi dengan peran Scriptwriter memakai Codex atau Antigravity.
- [ ] **Step 5: Commit** `docs: productions, kanban and agent commands`.
