# Free audio length and owner-approved revisions — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Narration audio is never judged by its length, and a Reviewer's `revisi` waits for the owner to run it.

**Architecture:**
- Audio length: text-only changes to two builtin skills and the Reviewer role, with their old versions recorded so unedited installs upgrade.
- Revisions: the pipeline engine stops a valid `revisi` review in `needs_you`, with a new task column `pending_review` that holds the round copy's path. A new `Engine.RunRevision` replays today's revision step from that copy.
- The server exposes the pending issues and a revise action, and the web task panel shows them with a **Jalankan revisi** button.

**Tech Stack:** Go 1.27 (pipeline, store, server, skills, catalog), React + TypeScript (web, vitest).

**Spec:** docs/superpowers/specs/2026-11-24-openace-kendali-revisi-design.md (Indonesian; the authority).

## Global Constraints

- User-facing copy is in Indonesian, using these exact strings:
  - task note suffix `Reviewer meminta revisi, menunggu keputusan pemilik`;
  - review event and notice `Review: revisi diminta untuk <Nama peran>, <Nama peran>, menunggu keputusan pemilik`;
  - board label `Menunggu keputusan revisi`;
  - button `Jalankan revisi`;
  - approve label on a pending review `Setujui apa adanya`.
- Revision notes: `Revisi dari Reviewer (revisi ke-<k>). Review lengkap: <round>`, then the issue lines as today.
- Re-review note: `Review ulang setelah revisi ke-<k>. Review sebelumnya: <round>. Periksa dulu apakah masalah di sana sudah diperbaiki.`
- `MaxReviewRounds` and the "batas 3 revisi" path are removed. `review_rounds` still counts.
- The Director is unchanged: `director retry` still redoes tasks without asking.
- Changed builtin skills and roles must have their previous text recorded (`oldBuiltinSkills` hashes in `internal/skills/upgrade.go`, `oldBuiltinRoles` in `internal/catalog`). Follow the pattern of commit efb37ab.
- No new dependencies.
- After any `npm run build`, run `git checkout web/dist/.gitkeep`.
- Never stage `.gitignore`, `.DS_Store`, `.claude/`, `.superpowers/` or `web/tsconfig.tsbuildinfo`.
- Commit messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Verify: `go build ./... && go vet ./... && go test -race ./...`, and in `web/`: `npx vitest run && npx tsc -b`.

## Review Focus

1. Clicking **Jalankan revisi** twice, or after the owner already chose Setujui or Ulangi, must give 409 and change nothing (Task 2 test `TestRunRevisionTwiceConflicts`).
2. A server restart while a revision is pending: Recover must keep the card pending, with no `sesi hilang` note (Task 2 test `TestPendingRevisionSurvivesRecover`).
3. The Director retries a named role, or the owner retries any upstream task, while a revision is pending: the review task goes back to backlog with `pending_review` cleared, so a later Setujui is not treated as a pending revision (Task 2 test `TestUpstreamRetryClearsPendingRevision`).
4. The round copy is missing or broken when the owner clicks: 400 with a clear message, the task stays pending, and nothing is retried (Task 2 test `TestRunRevisionBrokenCopy`).
5. A production that was mid-loop before the upgrade (a review in backlog with an old "dari 3" note, or awaiting approval after 3 rounds) keeps working: Setujui and Retry behave as before (Task 2 test `TestOldAwaitingApprovalStillApproves`).

---

### Task 1: Audio length is never judged

**Files:**
- Modify: `internal/skills/builtin/narration-tts/SKILL.md` (step 5).
- Modify: `internal/skills/builtin/review-rubric/SKILL.md`: the teknis check list, the Aspek table, and Keputusan.
- Modify: `internal/catalog/roles.go`, the current Reviewer Instructions.
- Modify: `internal/skills/upgrade.go`, the old hashes.
- Modify: the `oldBuiltinRoles` list.
- Test: existing upgrade tests in `internal/skills/` and `internal/catalog/`, plus the assertions below.

**Interfaces:** none consumed or produced.

- [ ] **Step 1: Failing tests.**
  - In `internal/skills`: the builtin `narration-tts` does not contain `10 persen`, and contains `Durasi tidak dibatasi`.
  - The builtin `review-rubric` does not contain `Durasi sesuai batas platform` or `durasi sesuai platform`, and contains `Durasi bukan alasan` + "`revisi`".
  - In `internal/catalog`: the builtin Reviewer Instructions do not contain `dan durasi`.
  - The previous Reviewer text is in `oldBuiltinRoles`, so the existing upgrade test still upgrades it.
- [ ] **Step 2: Run** `go test ./internal/skills/ ./internal/catalog/`. Expect FAIL.
- [ ] **Step 3: Edit the texts.**
  - **narration-tts step 5** becomes: `5. Catat durasi file audio narasi (`.mp3` atau `.wav`) untuk laporan. Durasi tidak dibatasi: jangan bandingkan dengan target panjang atau storyboard, dan jangan report `partly` karena durasi.` Grep the skill for any other duration-based `partly` wording and remove it.
  - **review-rubric:**
    - drop the line `Durasi sesuai batas platform di skill `platform-specs`.`;
    - the teknis row becomes `ada audio, rasio benar, file bisa diputar`;
    - add under Keputusan: `- Durasi bukan alasan `revisi`. Tulis durasinya di laporan saja.`
  - **Reviewer Instructions:** `kualitas audio, dan durasi` becomes `dan kualitas audio` (the sentence reads `Nilai kesesuaian isi, konsistensi visual, dan kualitas audio.`).
  - Record the old hashes and the old role, as in efb37ab.
- [ ] **Step 4: Run** `go test -race ./internal/skills/ ./internal/catalog/`. Expect PASS.
- [ ] **Step 5: Commit** `feat: stop judging narration by its length`.

### Task 2: Engine and store — a revision waits for the owner

**Files:**
- Modify: `internal/store/store.go` (new migration: `ALTER TABLE tasks ADD COLUMN pending_review TEXT NOT NULL DEFAULT '';`).
- Modify: `internal/store/tasks.go` (field, columns, insert and update).
- Modify: `internal/pipeline/engine.go` (`review`, `RunRevision`, `PendingRevision`, and the clearing sites).
- Modify: `internal/pipeline/review.go` (notes; remove `MaxReviewRounds`).
- Test: `internal/pipeline/review_test.go`, `internal/store/` tests.

**Interfaces:**
- Produces:
  - `store.Task.PendingReview string` (column `pending_review`).
  - `func (e *Engine) RunRevision(ctx context.Context, taskID string) error`:
    - `ErrConflict` unless the task is `needs_you` with a non-empty `PendingReview`;
    - an error wrapping `ErrBadInput` with the message `review tidak bisa dibaca: <reason>` when the copy is missing or does not parse. The task is unchanged in that case.
  - `func (e *Engine) PendingRevision(ctx context.Context, taskID string) (round string, issues []ReviewIssue, err error)`:
    - `ErrConflict` when nothing is pending;
    - `issues` holds only the issues whose role `revisionRoles` keeps.

- [ ] **Step 1: Failing tests** in `review_test.go`, using the existing rig:
  - Rename `TestReviewRevisiRetriesNamedRole` to `TestReviewRevisiWaitsForOwner`. After a `revisi` report:
    - the review task is `needs_you` with `AwaitingApproval == true` and `PendingReview == "reviews/round-1.json"`;
    - its note ends with `; Reviewer meminta revisi, menunggu keputusan pemilik`;
    - the design task is still `done` with `Attempt` unchanged;
    - the review session was stopped with grace;
    - a `review` event and a notice read `Review: revisi diminta untuk Designer, menunggu keputusan pemilik`.
  - `TestRunRevisionRetriesNamedRole`: after `RunRevision`, the old expectations of the renamed test hold, with the new note texts:
    - design `queued` with `Attempt+1` and RetryNote `Revisi dari Reviewer (revisi ke-1). Review lengkap: reviews/round-1.json\n- design/s3.png: karakter berbeda → buat ulang s3\n- warna pucat → naikkan kontras`;
    - review `backlog` with RetryNote `Review ulang setelah revisi ke-1. Review sebelumnya: reviews/round-1.json. Periksa dulu apakah masalah di sana sudah diperbaiki.`;
    - `ReviewRounds == 1`, `PendingReview == ""`, `AwaitingApproval == false`;
    - event `revisi ke-1: Designer`.
  - `TestRunRevisionTwiceConflicts`: a second `RunRevision` gives `ErrConflict`. So does `RunRevision` after `Approve`, and on a `lolos` review.
  - `TestApprovePendingRevisionIsFinal`: `Approve` on a pending review gives `done`, activates drafts as the final approval does today, and clears `PendingReview`.
  - `TestRunRevisionBrokenCopy`: delete or corrupt `reviews/round-1.json`, then `RunRevision` returns `errors.Is(err, ErrBadInput)` with the `review tidak bisa dibaca:` prefix. The task is still pending, and no task attempt changed.
  - `TestPendingRevisionSurvivesRecover`: after `Recover`, the task is still pending with its note unchanged.
  - `TestUpstreamRetryClearsPendingRevision`: `RetryWithNote` on the design task (as the Director would) puts the review task in backlog with `PendingReview == ""` and `AwaitingApproval == false`. The same holds for `Retry` on the review task itself.
  - `TestNoRoundCap`: four `revisi` reviews, each followed by `RunRevision`, all wait for the owner. `ReviewRounds` reaches 4, and none is auto-approved.
  - `TestOldAwaitingApprovalStillApproves`: a review task saved with `AwaitingApproval` and the old `batas 3 revisi tercapai` note (with `PendingReview` empty) still approves and activates drafts.
  - `PendingRevision` returns `reviews/round-1.json` and only the designer issues (the `editor` issue is dropped).
  - Update `TestReviewStopsAfterThreeRounds` and `TestOwnerRetryDoesNotCountRound` to the new flow, or remove them where the new tests cover them.
  - Store test: `PendingReview` round-trips through create, update and get.
- [ ] **Step 2: Run** `go test ./internal/pipeline/ ./internal/store/`. Expect FAIL.
- [ ] **Step 3: Implement.**
  - In `review`, a valid `revisi` saves the task as above, the way the `lolos` branch does (`saveReview` with the new text, forget, then `StopSession(sid, true)`, then `schedule`), and does not call `revise`.
  - Move today's revision block (named roles, notes, `revise`, the review back to backlog, events and notices) into a helper that `RunRevision` calls after re-reading and re-parsing the copy at `filepath.Join(p.Dir, t.PendingReview)` with the production's current roles.
  - Wherever `AwaitingApproval` is set to false, also set `PendingReview = ""`.
  - Remove `MaxReviewRounds` and `noteRoundsUsed`. Add `noteAwaitRevision = "Reviewer meminta revisi, menunggu keputusan pemilik"`.
- [ ] **Step 4: Run** `go test -race ./internal/pipeline/ ./internal/store/`. Expect PASS. Then run the whole suite, since the server and Director tests read these notes.
- [ ] **Step 5: Commit** `feat: wait for the owner before running a Reviewer revision`.

### Task 3: Server — pending issues and the revise action

**Files:**
- Modify: `internal/server/server.go` (routes).
- Modify: `internal/server/productions.go` (`taskJSON` gains `pendingReview`, plus two handlers).
- Modify: `internal/server/director.go` (the Director's status JSON gains `pendingReview`).
- Test: `internal/server/` (follow the existing approve and retry handler tests).

**Interfaces:**
- Consumes: Task 2's `RunRevision`, `PendingRevision` and `store.Task.PendingReview`.
- Produces:
  - `GET /api/tasks/{id}/revision` → 200 `{"round": string, "issues": [{"role", "roleName", "target", "problem", "fix"}]}`. `roleName` comes from the library, falling back to the role id. 409 when nothing is pending.
  - `POST /api/tasks/{id}/revise` → 200 with the task JSON after `RunRevision`. Errors use `writeTaskError`: 409 conflict, 400 for `ErrBadInput` with its message.
  - Task JSON field `pendingReview: string`.

- [ ] **Step 1: Failing tests.**
  - **Revision route:** with a pending review, `GET` returns the round and the designer issue with `roleName "Designer"`.
  - **Revise, then repeat:** `POST revise` gives 200, the designer task is queued, and a second `POST` gives 409.
  - **Not pending:** `GET` on a task with nothing pending gives 409.
  - **Broken copy:** `POST revise` gives 400 with `review tidak bisa dibaca`.
  - **Task JSON:** carries `pendingReview`.
  - **Director status:** its task entries carry `pendingReview`.
- [ ] **Step 2: Run** `go test ./internal/server/ -run 'Revis|Director|TaskJSON'`. Expect FAIL.
- [ ] **Step 3: Implement** the handlers in the style of `approveTask`, and call `s.flushProductions()` after `RunRevision`.
- [ ] **Step 4: Run** `go test -race ./internal/server/`. Expect PASS.
- [ ] **Step 5: Commit** `feat: show and run a pending Reviewer revision through the API`.

### Task 4: Web panel, README

**Files:**
- Modify: `web/src/api.ts`, `web/src/board.ts` (`pendingReview: string`), `web/src/boardView.ts:10`, `web/src/components/TaskPanel.tsx`.
- Modify: `README.md` (the review loop section: Setujui and Ulangi wording, the 3-round limit, the Narrator `partly` wording about duration).
- Test: the existing `boardView` vitest (add cases).

**Interfaces:**
- Consumes: Task 3's routes and the JSON field.
- Produces:
  - `getRevision(id: string): Promise<{ round: string; issues: RevisionIssue[] }>`;
  - `reviseTask(id: string): Promise<Task>`;
  - `RevisionIssue = { role: string; roleName: string; target: string; problem: string; fix: string }`.

- [ ] **Step 1: Failing vitest.** The board label for a task with `pendingReview` set and `awaitingApproval: true` is `Menunggu keputusan revisi`. With `awaitingApproval` only, it stays `Menunggu persetujuan akhir`.
- [ ] **Step 2: Run** `npx vitest run src/boardView` (in `web/`). Expect FAIL.
- [ ] **Step 3: Implement.**
  - **Board label:** `boardView` checks `pendingReview` before `awaitingApproval`.
  - **Alert:** when `task.pendingReview`, TaskPanel shows an amber Alert titled `Menunggu keputusan revisi`, with the description `Reviewer meminta revisi. Jalankan revisi, Setujui apa adanya, atau Ulangi dengan catatan.` in place of the final-approval alert.
  - **Issue list:** under the alert, the issues from `getRevision` (fetched when the panel opens a pending task), one line each: `<roleName> · <target>: <problem> → <fix>`, without `<target>: ` when the target is empty.
  - **Buttons:** a `Jalankan revisi` button through `act(() => reviseTask(id), "Revisi dijalankan", "revise")`. The Setujui button reads `Setujui apa adanya` while pending.
  - **README:**
    - the revision loop now waits for the owner;
    - the three choices;
    - no round limit;
    - the Narrator does not report `partly` for duration;
    - the Reviewer does not judge duration;
    - the Director still retries on its own.
- [ ] **Step 4: Run** `npx vitest run && npx tsc -b` in `web/`, then `go test ./...`. Expect PASS.
- [ ] **Step 5: Controller check (offline).**
  - Set up a temp home behind a short symlink on port 7879.
  - Seed a production whose review task is pending: write `reviews/round-1.json`, then use sqlite to set `status='needs_you'`, `awaiting_approval=1` and `pending_review`.
  - Check that the card label, the issue list and **Jalankan revisi** work in the browser pane.
  - No agent may run: use profiles for an agent that is not installed.
- [ ] **Step 6: Commit** `feat: let the owner run or skip a Reviewer revision from the task panel`.
