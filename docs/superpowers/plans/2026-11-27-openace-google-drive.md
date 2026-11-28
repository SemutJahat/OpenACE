# Google Drive Archive Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Finished productions are uploaded to the owner's Google Drive automatically, verified by MD5, and their heavy local media is deleted.

**Architecture:** A new `internal/gdrive` package (a copy of the YouTube OAuth client with the `drive.file` scope, a Drive v3 REST client with resumable uploads, and pure archive planning). New server files add the connection routes, the archive run and a background worker. New React components add a settings tab and an Export panel section.

**Tech Stack:** Go standard library (net/http, crypto/md5, os.Root), Drive REST v3; React + TypeScript + shadcn, vitest.

**Spec:** `docs/superpowers/specs/2026-11-27-openace-google-drive-design.md`

## Global Constraints

- No new dependencies (Go or npm).
- No YouTube file is edited: `internal/tools/youtube/*`, `internal/server/youtube_api.go`, `youtube_api_test.go`. Calling the existing server helpers `openSealed`, `putSealed`, `scrub`, `oauthStates`, `productionForExport`, `openPackage` is allowed.
- `credentials_api.go` is not edited (PR #17 and the `multi-accounts` session own it).
- Existing files may change only as listed in the tasks: `server.go`, `internal/app/serve.go`, `web/src/api.ts`, `web/src/pages/Agents.tsx`, `web/src/components/ExportPanel.tsx`, `web/src/pages/Gallery.tsx`.
- All new user-facing text, comments and error strings are English.
- OAuth scope: `https://www.googleapis.com/auth/drive.file`.
- Nothing is deleted unless Drive reported the same size and `md5Checksum` as the local file, read during the same run, and the file is unchanged right before deletion.
- Deletion only under `renders/` and `export/<platform>/`, through an `os.Root` on the production folder.
- Do not commit or push until the owner asks. Never stage `.DS_Store`, `.claude/`, `web/tsconfig.tsbuildinfo`. After `npm run build`, run `git checkout web/dist/.gitkeep`.
- Done means: `go vet ./...`, `go test ./...`, `cd web && npx tsc -b`, `cd web && npx vitest run` all pass.

## Review Focus

1. Drive answers 200 but a file's `md5Checksum` differs from the local file → nothing is deleted, the state is `failed`. (Test in Task 4.)
2. A file is rewritten between verification and deletion, for example a re-render → that file is kept and the run reports it. (Test in Task 4.)
3. The server stops in the middle of an upload → the next start resumes from `drive.json` without uploading finished files again, and the stale `uploading` state does not block the run. (Test in Task 5.)
4. The Drive folder is trashed or deleted by the owner → the run fails with the "folder is gone" message and does not recreate the folder. (Test in Task 4.)
5. The owner turns automatic upload on while 15 productions are already done → none of them is touched. (Test in Task 5.)

---

### Task 1: `internal/gdrive` OAuth client

**Files:**
- Create: `internal/gdrive/oauth.go`
- Test: `internal/gdrive/oauth_test.go`

**Interfaces:**
- Produces:
  - `type Endpoints struct{ Auth, Token, Revoke, API, Upload string }`
  - `var Google = Endpoints{Auth: "https://accounts.google.com/o/oauth2/v2/auth", Token: "https://oauth2.googleapis.com/token", Revoke: "https://oauth2.googleapis.com/revoke", API: "https://www.googleapis.com/drive/v3", Upload: "https://www.googleapis.com/upload/drive/v3"}`
  - `const Scope = "https://www.googleapis.com/auth/drive.file"`
  - `type Client struct{ HTTP *http.Client; EP Endpoints; Sleep func(time.Duration) }`
  - `type App struct{ ClientID, ClientSecret string }`
  - `type TokenFunc func(context.Context) (string, error)`
  - `func NewPKCE() (verifier, challenge string, err error)`, `func NewState() (string, error)`
  - `func (c *Client) AuthURL(app App, redirect, state, challenge string) string`
  - `func (c *Client) Exchange(ctx, app App, code, verifier, redirect string) (refresh, access, scope string, err error)`
  - `func (c *Client) Access(ctx, app App, refresh string) (string, error)`
  - `func (c *Client) Revoke(ctx, token string) error`
  - `func (c *Client) About(ctx, access string) (email, name string, err error)` (GET `{API}/about?fields=user(emailAddress,displayName)`)
  - `var ErrRevoked = errors.New("Google Drive connection expired or was revoked")`
  - unexported `apiError(status int, body []byte, secrets ...string) error` producing `gdrive: <reason>: <message>` with secrets replaced by `[hidden]`; `netErr(err)` stripping the URL.

- [ ] **Step 1: Write the failing tests** in `oauth_test.go` with an `httptest` fake:
  - `TestAuthURL`: the query has `scope=Scope`, `access_type=offline`, `prompt=consent`, `code_challenge_method=S256`, plus the given state, redirect and challenge.
  - `TestExchangeAndAccess`: the token POST gets `grant_type=authorization_code` and `code_verifier`, and the results are returned. A refresh with `{"error":"invalid_grant"}` → `errors.Is(err, ErrRevoked)`. An exchange without `refresh_token` → error.
  - `TestAbout`: Bearer header sent; `{"user":{"emailAddress":"a@b.c","displayName":"A"}}` → `("a@b.c","A")`; 401 → error whose text does not contain the token.
  - `TestRevoke`: the form `token=` is posted; 400 → error.
- [ ] **Step 2: Run** `go test ./internal/gdrive/` → FAIL (package does not compile).
- [ ] **Step 3: Implement `oauth.go`** by copying `internal/tools/youtube/oauth.go` and changing: the package, the scope, `Channel` → `About`, the error prefixes `youtube:` → `gdrive:`, and English messages.
- [ ] **Step 4: Run** `go test ./internal/gdrive/` → PASS.

### Task 2: `internal/gdrive` Drive client (folders, files, resumable upload)

**Files:**
- Create: `internal/gdrive/drive.go`
- Test: `internal/gdrive/drive_test.go`

**Interfaces:**
- Consumes: `Client`, `TokenFunc`, `apiError`, `netErr` from Task 1.
- Produces:
  - `type File struct{ ID, Name string; Size int64; MD5 string; Trashed bool; Link string }` (JSON from Drive: `id`, `name`, `size` (string), `md5Checksum`, `trashed`, `webViewLink`)
  - `const fileFields = "id,name,size,md5Checksum,trashed,webViewLink"`
  - `func (c *Client) CreateFolder(ctx, tok TokenFunc, name, parent string) (File, error)`: POST `{API}/files?fields=…` with `mimeType: application/vnd.google-apps.folder`; `parent == ""` means My Drive's top.
  - `func (c *Client) GetFile(ctx, tok TokenFunc, id string) (File, error)`: GET `{API}/files/{id}?fields=…`; 404 → `ErrNotFound`.
  - `func (c *Client) Upload(ctx, tok TokenFunc, path, name, parent, replaceID string, onProgress func(sent, total int64)) (File, error)`: resumable. A new file is POST `{Upload}/files?uploadType=resumable&fields=…` with metadata `{name, parents:[parent]}`. Replacing a file is PATCH `{Upload}/files/{replaceID}?uploadType=resumable&fields=…` with metadata `{}`. Then PUT chunks to the `Location`.
  - `var ChunkSize int64 = 8 << 20`, `var RetryDelays = []time.Duration{1s, 2s, 4s, 8s, 16s}`
  - `var ErrNotFound = errors.New("gdrive: file not found")`, `var ErrQuota = errors.New("Google Drive storage is full")` (403 with reason `storageQuotaExceeded`)
  - Every call refreshes the token once on 401 by calling `tok` again.

- [ ] **Step 1: Write the failing tests** in `drive_test.go` against a fake Drive (`httptest`). The fake keeps uploaded bytes per session and answers 308 with `Range` until complete, then `{"id":"f1","name":…,"size":"N","md5Checksum":<md5 of bytes>}`.
  - `TestCreateFolder`: body has the folder mimeType and `parents:["p1"]`; with `parent==""` there is no `parents` key; returns the id and link.
  - `TestGetFileNotFound`: 404 → `errors.Is(err, ErrNotFound)`.
  - `TestUploadChunksAndProgress`: `ChunkSize = 256<<10`, a 600 KiB file → 3 PUTs with correct `Content-Range`; the returned `File.MD5` equals `md5` of the file; `onProgress` ends at `(total,total)`.
  - `TestUploadReplace`: `replaceID="f9"` → the session starts with PATCH `/files/f9`, and no `parents` is sent.
  - `TestUploadRetries5xx`: a first PUT answering 503 → retried after querying the offset (`bytes */N`); `Sleep` is called with `RetryDelays[0]`.
  - `TestUploadQuota`: session start 403 `{"error":{"errors":[{"reason":"storageQuotaExceeded"}],"message":"…"}}` → `errors.Is(err, ErrQuota)`.
  - `TestUpload401Refresh`: the first token is rejected with 401, the second accepted → success, `tok` called twice.
- [ ] **Step 2: Run** `go test ./internal/gdrive/` → FAIL.
- [ ] **Step 3: Implement `drive.go`.** Base the upload loop on `internal/tools/youtube/upload.go` (same 308, offset query, backoff and 401 handling), with `Content-Type` taken from `mime.TypeByExtension` (fallback `application/octet-stream`) and the result parsed into `File`.
- [ ] **Step 4: Run** `go test ./internal/gdrive/` → PASS.

### Task 3: `internal/gdrive` archive planning (pure)

**Files:**
- Create: `internal/gdrive/archive.go`
- Test: `internal/gdrive/archive_test.go`

**Interfaces:**
- Produces:
  - `type LocalFile struct{ Rel string; Size int64; MD5 string; Media bool }`. `Rel` is slash-separated, for example `export/instagram/video.mp4`. `Media` marks a file that may be deleted.
  - `func Collect(dir string, platforms []string) ([]LocalFile, error)`:
    - Opens `os.OpenRoot(dir)`.
    - For each platform takes the regular files directly in `export/<platform>/` whose name matches `^[A-Za-z0-9][A-Za-z0-9._-]*$`.
    - Takes the regular files directly in `renders/` with extension `.mp4 .mov .webm .png .jpg .jpeg` (case-insensitive).
    - Skips symlinks, subfolders, and missing folders.
    - `Media` is true for every `renders/` file, and for `export/*/video.mp4` and `export/*/slide-NN.png`.
    - Computes size and MD5. The result is sorted by `Rel`.
  - `type Placement struct{ Dir, Name string; Size int64; MD5 string; Rels []string }`. `Dir` is `""` for the production folder's top, otherwise the platform name or `renders`.
  - `func Layout(files []LocalFile) []Placement`:
    - Groups files by MD5.
    - A group with more than one file goes to `Dir ""` under the base name of its first `Rel`. A second distinct top-level file with the same name gets `-2`, `-3`, … before the extension.
    - A single file goes to `Dir` = its parent folder's name.
    - The result is sorted by `(Dir, Name)`.
  - `func FolderName(created time.Time, title, id string) string`: returns `created.Format("2006-01-02") + " " + title`. The title is trimmed of spaces, cut to 100 runes, and `/` becomes `-`. An empty title becomes `id`.
  - `func FileMD5(root *os.Root, rel string) (size int64, sum string, err error)`: also used by the server to recheck before deletion. Fails when the file is not regular (checked with Lstat).

- [ ] **Step 1: Write the failing tests:**
  - `TestCollect`:
    - Fixture: `renders/video.mp4`, `renders/contact.png`, `renders/notes.txt`; `export/youtube-shorts/{video.mp4,title.txt,files.json}`; `export/instagram/{video.mp4,caption.txt}`; `export/tiktok/sub/x.mp4`; a symlink `export/instagram/link.mp4`.
    - Expected: `notes.txt`, `sub/x.mp4` and `link.mp4` are absent.
    - `Media` is true exactly for `renders/video.mp4`, `renders/contact.png`, `export/youtube-shorts/video.mp4`, `export/instagram/video.mp4`.
    - MD5 values match `crypto/md5`.
  - `TestLayoutDedup`: three `video.mp4` with the same MD5 plus `instagram/caption.txt` → `[{Dir:"" Name:"video.mp4" Rels:3 items}, {Dir:"instagram" Name:"caption.txt"}]`.
  - `TestLayoutNameClash`: two groups of `video.mp4` with different MD5, each shared by two files → names `video.mp4` and `video-2.mp4`.
  - `TestFolderName`: `(2026-11-27, "  a/b  ", "x")` → `"2026-11-27 a-b"`; a 150-rune title is cut to 100 runes; `("", "id1")` → `"2026-11-27 id1"`.
- [ ] **Step 2: Run** `go test ./internal/gdrive/` → FAIL.
- [ ] **Step 3: Implement `archive.go`.**
- [ ] **Step 4: Run** `go test ./internal/gdrive/` → PASS.

### Task 4: Server connection routes, archive run and manual routes

**Files:**
- Create: `internal/server/gdrive_api.go` (connection, folder, auto toggle, status), `internal/server/gdrive_archive.go` (run, `drive.json`, manual routes)
- Modify: `internal/server/server.go`:
  - `Config.Drive *gdrive.Client` with the comment "nil makes the Drive routes answer 503";
  - one field `gdrive driveRuntime` in `Server`.
- Modify: `internal/app/serve.go:215`: add `Drive: &gdrive.Client{EP: gdrive.Google}`.
- Test: `internal/server/gdrive_api_test.go`, `internal/server/gdrive_archive_test.go`

**Interfaces:**
- Consumes: Tasks 1–3. Also `s.openSealed`, `s.putSealed`, `scrub`, `oauthStates`, `s.productionForExport`, `s.events.publish`, `s.needSecrets`, `s.beginProcLocked` / `s.procs`, and `s.cfg.Store.ListYouTubeUploads`.
- Produces:
  - Constants:
    - credentials `gdClientProvider = "gdrive-client"`, `gdTokenProvider = "gdrive-token"`;
    - settings `gdrive.account`, `gdrive.folderId`, `gdrive.folderName`, `gdrive.folderUrl`, `gdrive.auto`, `gdrive.autoSkip`.
  - `type driveRuntime struct{ mu sync.Mutex; oauth oauthStates; active map[string]*driveProgress }` (zero value ready).
  - Routes, registered in `init()` via `apiRoutes`:
    - `GET /api/gdrive`
    - `PUT|DELETE /api/gdrive/client`
    - `POST /api/gdrive/connect`
    - `GET /api/gdrive/callback`
    - `POST /api/gdrive/disconnect`
    - `PUT /api/gdrive/folder {name}`
    - `PUT /api/gdrive/auto {enabled}`
    - `GET|POST /api/productions/{id}/gdrive`
  - `type driveStatusJSON struct{ ClientSet bool "clientSet"; ClientID string "clientId"; Connected bool "connected"; Account string "account"; FolderID string "folderId"; FolderName string "folderName"; FolderURL string "folderUrl"; Auto bool "auto" }`, event `gdrive`.
  - `drive.json` / `driveState`: `{state: "uploading"|"done"|"failed", folderId, folderUrl, files: [{rel, size, md5, driveId}], error, attempts int, nextTry time, startedAt, finishedAt, bytesFreed int64}`.
  - `type driveArchiveJSON struct{ ProductionID "productionId"; State "state"; FolderURL "folderUrl"; Error "error"; BytesFreed "bytesFreed"; BytesSent "bytesSent"; BytesTotal "bytesTotal"; Active bool "active"; Archived bool "archived"; FinishedAt "finishedAt" }`. `Archived` = state `done` and no collectable media left. Event `gdriveArchive`.
  - `func (s *Server) archiveProduction(ctx context.Context, p store.Production) error`: one run (spec "What one archive run does", steps 1–7). It returns `errDriveBusy` when a run for p is active.
  - `func (s *Server) startArchive(p store.Production) (driveArchiveJSON, error)`: registers a proc, marks p active, and runs `archiveProduction` in a goroutine under `s.ctx`.
  - Messages, exact:
    - `"Google Drive is not active"` (503)
    - `"Set the Google Drive OAuth client first"`
    - `"Connect Google Drive on the Agents page"`
    - `"Create a Drive folder on the Agents page"`
    - `"The Drive folder is gone or in the trash; create a folder on the Agents page"`
    - `"Google Drive connection expired or was revoked; reconnect on the Agents page"`
    - `"Google Drive permission was not granted. Connect again and allow access to files OpenACE creates."`
    - `"The production is not finished"`
    - `"A YouTube upload of this production is running"`
    - `"The production changed while uploading"`
    - `"A file changed after upload and was kept: <rel>"`
    - `"Server stopped while uploading"`
    - `"Google Drive storage is full"`

- [ ] **Step 1: Write the failing connection tests** in `gdrive_api_test.go`, with a `fakeDrive` (`httptest`) that serves `/token`, `/revoke`, `/drive/about`, `/drive/files` (folders, GET by id) and `/upload/files` (resumable sessions), and keeps files in a map with their MD5:
  - `TestDriveDisabled503`: `Config.Drive` nil → `GET /api/gdrive` is 503.
  - `TestDriveClientValidation`: a missing value, surrounding spaces, or a wrong suffix → 400; a valid client → 204, and `GET` shows `clientSet` without the secret.
  - `TestDriveConnectFlow`:
    - connect returns an `authUrl` with `scope=drive.file` and a callback `/api/gdrive/callback` on 127.0.0.1;
    - the callback with a valid state → 200 page, `connected`, `account` = the fake email;
    - reusing the state → 400.
  - `TestDriveCallbackMissingScope`: a granted scope without drive.file → the token is revoked at `/revoke`, not connected, and the page shows the permission message.
  - `TestDriveFolderAndAuto`:
    - `PUT /api/gdrive/folder {"name":"OpenACE"}` → the fake has a folder with no parents, and status shows its name and URL;
    - `PUT /api/gdrive/auto {"enabled":true}` with 2 productions already `done` and 1 `active` → `gdrive.autoSkip` holds exactly the 2 done ids.
  - `TestDriveDisconnect`: revokes and clears the token and the account; the folder settings stay.
- [ ] **Step 2: Write the failing archive tests** in `gdrive_archive_test.go`. Fixture helper `driveProduction(t, e, status)`: a production with `renders/video.mp4`, `renders/contact.png`, four `export/<p>/video.mp4` with the same bytes, `export/youtube-shorts/title.txt`, `export/instagram/caption.txt`.
  - `TestArchiveFlow`:
    - `POST /api/productions/{id}/gdrive` → 202, then wait for a `gdriveArchive` event with `archived:true`;
    - Drive has one production folder named `FolderName(...)` inside the chosen folder, with `video.mp4` uploaded once at its top, plus `renders/contact.png`, `youtube-shorts/title.txt` and `instagram/caption.txt`;
    - locally, every `video.mp4` and `contact.png` is gone, while `title.txt`, `caption.txt` and `files.json` remain;
    - `drive.json` has state `done` and `bytesFreed` = 5×video + png.
  - `TestArchiveMD5MismatchKeepsAll`: the fake reports a wrong `md5Checksum` for one file → state `failed`, and every local file still exists.
  - `TestArchiveFileChangedBeforeDelete`: a hook between verification and deletion rewrites `renders/video.mp4` (expose `var driveBeforeDelete func()` in `gdrive_archive.go` for tests) → that file remains, the others are deleted, and the error names `renders/video.mp4`.
  - `TestArchiveRefusals`:
    - status `active` → 409 "The production is not finished";
    - a queued YouTube upload (`CreateYouTubeUpload`) → 409 "A YouTube upload of this production is running";
    - no folder set → 409;
    - a second POST while a run is active → 409.
  - `TestArchiveFolderTrashed`: the fake marks the chosen folder `trashed` → `failed` with the "folder is gone" message, and no new folder is created.
  - `TestArchiveProductionReactivated`: the hook sets the production back to `active` before deletion → nothing deleted, error "The production changed while uploading".
  - `TestArchiveReplacesChangedFile`: archive once; regenerate `renders/video.mp4` and the exports with new bytes; archive again → the same production folder is reused, and the top `video.mp4` was updated by PATCH on the same id.
  - `TestArchiveQuota`: 403 storageQuotaExceeded → `failed` "Google Drive storage is full", and files are kept.
  - `TestArchiveRevokedClearsToken`: a refresh answering invalid_grant → `failed` with the revoked message, the token is cleared, and a `gdrive` event shows `connected:false`.
- [ ] **Step 3: Run** `go test ./internal/server/ -run 'Drive|Archive'` → FAIL.
- [ ] **Step 4: Implement `gdrive_api.go`.**
  - Mirror the YouTube connection handlers with the Drive constants and the English messages.
  - Write a local copy of the callback URL builder that ends in `/api/gdrive/callback`, and a callback page titled `OpenACE · Google Drive` (`lang="en"`).
- [ ] **Step 5: Implement `gdrive_archive.go`.**
  - The run follows spec steps 1–7.
  - Write `drive.json` atomically through `os.Root` (temp file then rename).
  - Before uploading, reuse `driveId`s from `drive.json` whose md5 still matches a placement.
  - Before deleting, re-read the production status and its YouTube uploads.
  - Delete with `root.Remove(rel)` only for `LocalFile.Media` files, after `FileMD5` equals the verified values.
  - Publish progress at most every 500 ms.
  - Scrub tokens and the client secret from every stored or logged error.
- [ ] **Step 6: Run** `go test ./internal/server/ -run 'Drive|Archive'` → PASS, then `go test ./internal/server/` → PASS (the YouTube tests are untouched and still pass).

### Task 5: Automatic worker

**Files:**
- Create: `internal/server/gdrive_worker.go`
- Modify: `internal/server/server.go`: one line `s.startDriveWorker()` at the end of `New`, before `return s`.
- Test: `internal/server/gdrive_worker_test.go`

**Interfaces:**
- Consumes: `archiveProduction`, `driveState` (Task 4).
- Produces:
  - `func (s *Server) startDriveWorker()`: a no-op when `s.cfg.Drive == nil`. Otherwise it registers the loop with `s.procs` (under `setupMu` via `beginProcLocked`), then runs `sweepDrive` once and every `driveSweepEvery` until `s.ctx` is done.
  - `var driveSweepEvery = 2 * time.Minute`
  - `var driveRetryDelays = []time.Duration{30 * time.Minute, 2 * time.Hour, 12 * time.Hour}` (the last value repeats)
  - `func (s *Server) sweepDrive(ctx context.Context)`:
    - does nothing unless `gdrive.auto == "1"`, Drive is connected, and a folder is set;
    - eligible = status `done`, not in `gdrive.autoSkip`, `Collect` finds at least one `Media` file, and `drive.json` `nextTry` has passed;
    - runs archives one at a time;
    - on failure sets `attempts++` and `nextTry = now + driveRetryDelays[min(attempts-1, 2)]`.
  - On start, a `drive.json` left in state `uploading` (server killed) is treated as `failed` with "Server stopped while uploading" and is eligible immediately.

- [ ] **Step 1: Write the failing tests** (`driveSweepEvery` set small, a fake clock via `var driveNow = time.Now`):
  - `TestSweepSkipsOldProductions`: 2 productions done before `PUT auto {enabled:true}`, 1 active that becomes done afterwards → only the third is archived.
  - `TestSweepOffDoesNothing`: auto off → no Drive calls.
  - `TestSweepBackoff`: a failing upload → `attempts=1`, `nextTry=now+30m`; a sweep at +10m does nothing; at +31m it retries; the third failure sets +12h.
  - `TestSweepResumesInterrupted`: a `drive.json` in state `uploading` with one file's `driveId` already present on the fake → the next sweep finishes without re-uploading that file (the fake counts sessions).
  - `TestWorkerStopsOnClose`: `Close()` returns within `procWaitLimit` while the worker is idle.
- [ ] **Step 2: Run** `go test ./internal/server/ -run Sweep` → FAIL.
- [ ] **Step 3: Implement `gdrive_worker.go`** and add the `New` line.
- [ ] **Step 4: Run** `go vet ./... && go test ./...` → PASS.

### Task 6: Web UI

**Files:**
- Modify: `web/src/api.ts`:
  - append the types and functions at the end;
  - add `| { type: "gdrive"; data: DriveStatus } | { type: "gdriveArchive"; data: DriveArchiveStatus }` to `EventMessage`;
  - add `"gdrive", "gdriveArchive"` to `EVENT_TYPES`.
- Create: `web/src/driveView.ts`, `web/src/driveView.test.ts`, `web/src/components/GoogleDriveSettings.tsx`, `web/src/components/DriveArchive.tsx`
- Modify: `web/src/pages/Agents.tsx`: a trigger `<TabsTrigger value="gdrive">Google Drive</TabsTrigger>` and its `TabsContent` (forceMount, like YouTube).
- Modify: `web/src/components/ExportPanel.tsx`: render `<DriveArchive productionId={productionId} />` once, below the packages and above "Previous uploads".
- Modify: `web/src/pages/Gallery.tsx` (`GalleryMedia`): also fetch `getDriveArchive(productionId)`; when `archived`, render an "Open in Google Drive" link (with `folderUrl`) instead of the video.

**Interfaces:**
- Produces (in `api.ts`):
  - `interface DriveStatus { clientSet; clientId; connected; account; folderId; folderName; folderUrl; auto }`
  - `interface DriveArchiveStatus { productionId; state: "" | "uploading" | "done" | "failed"; folderUrl; error; bytesFreed; bytesSent; bytesTotal; active; archived; finishedAt }`
  - `getDrive`, `saveDriveClient(clientId, clientSecret)`, `deleteDriveClient`, `connectDrive`, `disconnectDrive`, `createDriveFolder(name)`, `setDriveAuto(enabled)`, `getDriveArchive(productionId)`, `startDriveArchive(productionId)`
- Produces (in `driveView.ts`):
  - `driveArchiveLabel(s: DriveArchiveStatus): string`, which returns:
    - `"Uploading to Drive"` while active;
    - `"Stored in Google Drive · <formatBytes(bytesFreed)> freed"` when archived;
    - `"Upload to Drive failed"` when failed;
    - `"Not in Google Drive"` otherwise.
  - `drivePercent(s): number`: 0–100 from `bytesSent/bytesTotal`.

- [ ] **Step 1: Write the failing test** `driveView.test.ts`. It covers the four labels, including the formatted bytes, and that `drivePercent` is 0 when `bytesTotal` is 0 and 50 for 5/10.
- [ ] **Step 2: Run** `cd web && npx vitest run src/driveView.test.ts` → FAIL.
- [ ] **Step 3: Implement** `api.ts` additions, `driveView.ts`, then the components:
  - **`GoogleDriveSettings.tsx`** follows `YouTubeSettings.tsx`: the same open-window-then-set-location connect flow, and the spec's "Settings tab" text verbatim:
    - steps "In Google Cloud Console, enable the Google Drive API (the YouTube project works)." and "Create an OAuth client of type Desktop app and paste it below.";
    - "Connected as {account}";
    - folder name input (default "OpenACE") with "Create folder" and an "Open in Drive" link;
    - checkbox "Upload finished productions automatically, then delete their local video and images" with hint "Applies to productions finished from now on. Older ones: use Upload to Drive in the Export panel.";
    - it listens to the `gdrive` event.
  - **`DriveArchive.tsx`** is a Card titled "Google Drive" showing:
    - the label;
    - a `ProgressBar` while active;
    - the error;
    - the folder link;
    - when archived, the note "The local video was deleted. Download it from Drive to upload it elsewhere.";
    - a button "Upload to Drive and free disk space", disabled when not connected, active, or archived, which opens a confirm dialog: "Upload this production to Google Drive, then delete its local video and images?" with buttons "Upload and delete" and "Cancel";
    - it listens to `gdriveArchive` for its production.
- [ ] **Step 4: Run** `cd web && npx tsc -b && npx vitest run` → PASS.
- [ ] **Step 5: Check in the browser.** Start the dev server (create a `.claude/launch.json` entry if none exists for this worktree). Then check:
  - the Google Drive tab renders;
  - the Export panel shows the Drive card;
  - the Gallery still renders.

### Task 7: Verification, real-account check, PR

- [ ] **Step 1: Run** `go vet ./... && go test ./... && (cd web && npx tsc -b && npx vitest run)` → all pass; paste the summary.
- [ ] **Step 2:** Ask the owner for their own OAuth client ID if they want a real upload tried. Without it, report the real Drive upload as not tried.
- [ ] **Step 3:** When the owner asks, commit (conventional commits, English, ending `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`), rebase on `main` once PR #17 has merged, push the branch, and open a PR. Never merge.
