# Google Drive archive for finished productions

Date: 2026-11-27. Status: design, waiting for the owner's approval.

## Why

The owner wants to save local disk. A finished production is stored in the owner's own Google Drive, and once it is safely
there, its heavy media is deleted from the local disk.

Today a production folder is mostly one video stored five times. Measured on the owner's machine: the largest production
is 345 MB, of which `renders/video.mp4` and the four `export/<platform>/video.mp4` copies are 5 × 67 MB, all with the same
MD5. Everything else (script, brief, audio, Remotion project, captions) is about 11 MB. `~/.openace/productions` holds
15 productions, 642 MB in all.

## Goals

- Connect one Google account through the owner's own OAuth client (Desktop app), the same way YouTube is connected.
- Pick the Drive folder productions go into.
- When a production finishes, upload it to Drive automatically, verify every file, then delete its local media.
- A manual "Upload to Drive" button for productions that finished before automatic upload was turned on, and to retry
  after a failure.
- Show the Drive status and a link in the Export panel, and in the Gallery when the local video is gone.

## Non-goals

- More than one Google Drive account.
- An `openace` command or Publisher instruction for Drive (the `feat/english-agents` branch owns roles and skills).
- Downloading a production back from Drive, or re-uploading to YouTube from Drive.
- Removing the duplicate video copies made by `export pack` (worth doing as its own change).
- Deleting anything outside `renders/` and `export/`.

## Anti-goals (a failure even if it "works")

- A local file deleted that is not verifiably on Drive. A file counts as safe only when Drive reports the same size and
  MD5 as the local file, read again during the same run.
- The 15 productions that already exist being uploaded and stripped silently the moment the toggle is turned on.
- Any change to how YouTube behaves.
- A failed upload that retries in a tight loop, or that blocks other productions forever.

## Decisions made with the owner

| Question | Answer |
|---|---|
| Why | Save local disk; Drive becomes the archive. |
| What is deleted after upload | Option A: the media in `renders/` and the video and slide files in `export/<platform>/`. Text files (script, captions, `post.json`, `subtitles.srt`, `files.json`), the database rows and history stay. |
| When | Automatically when a production becomes `done`. |
| YouTube | Option A: delete right away. Uploading to YouTube after that means doing it by hand from Drive. |
| How to build it | Way 2: Drive code fully separate from YouTube, with the OAuth code copied, not shared. No YouTube file is touched. |

## Approaches considered

1. **Share YouTube's OAuth code, separate Drive connection.** Move PKCE, state, token exchange and revoke into a shared
   package used by both. Least duplicated code, but it edits `internal/tools/youtube` and `youtube_api.go`, which open
   PR #17 is translating.
2. **Fully separate Drive code, OAuth copied (chosen by the owner).** No YouTube file is touched, so nothing collides with
   PR #17, at the cost of about 150 lines of OAuth code kept twice.
3. **Add the Drive scope to the YouTube connection.** One Google sign-in, but it changes YouTube's behaviour (everyone
   reconnects, Drive must be the channel's account). Ruled out by the brief.

## Design

### Packages and files

New files (the code lives here):

- `internal/gdrive/oauth.go`: a copy of the loopback + PKCE OAuth client from `internal/tools/youtube/oauth.go`
  (`NewPKCE`, `NewState`, `AuthURL`, `Exchange`, `Access`, `Revoke`, `ErrRevoked`), with the scope
  `https://www.googleapis.com/auth/drive.file` and English error text.
- `internal/gdrive/drive.go`: the Drive v3 REST client: `About` (account email and name), `CreateFolder`, `GetFile`
  (id, name, size, md5Checksum, trashed, webViewLink), and `Upload` (resumable upload with progress, chunked, retrying
  5xx and network errors with backoff like the YouTube uploader; returns id, size, md5Checksum).
- `internal/gdrive/*_test.go`: tests against a fake Google server.
- `internal/server/gdrive_api.go`: routes, credentials, connection status, the folder, the manual upload route.
- `internal/server/gdrive_archive.go`: the archive run for one production (upload, verify, delete) and the background
  worker for automatic uploads.
- `internal/server/gdrive_api_test.go`, `gdrive_archive_test.go`: tests with a fake Google server, in the style of
  `newFakeGoogle` in the YouTube tests.
- `web/src/components/GoogleDriveSettings.tsx`: the settings tab.
- `web/src/components/DriveArchive.tsx`: the Drive section of the Export panel.

Small additions to existing files (only these):

- `internal/server/server.go`: a `Drive *gdrive.Client` field in `Config` (nil makes the Drive routes answer 503), the
  OAuth state holder for Drive, and one line starting the worker in `New`.
- `internal/app/serve.go`: `Drive: &gdrive.Client{EP: gdrive.Google}`.
- `web/src/pages/Agents.tsx`: one "Google Drive" tab.
- `web/src/api.ts`: types and functions appended at the end.
- `web/src/components/ExportPanel.tsx`: one line rendering `<DriveArchive productionId=… />`.
- `web/src/pages/Gallery.tsx`: show an "Open in Google Drive" link when the production is archived and the local video
  is gone.

Routes register themselves through `apiRoutes` in `init()`, as the YouTube routes do. The Drive settings are written
only by the Drive routes, so `settingKeys` in `credentials_api.go` is not edited.

### Connection

- Credentials, sealed like YouTube's and kept out of the ordinary key list: `gdrive-client` (clientId, clientSecret) and
  `gdrive-token` (refreshToken, scope).
  `credentialProviders` in `credentials_api.go` is an explicit list, so these names never appear in the ordinary key list.
- Settings: `gdrive.account` (email shown in the UI), `gdrive.folderId`, `gdrive.folderName`, `gdrive.folderUrl`,
  `gdrive.auto` ("1" or empty), `gdrive.autoSkip` (JSON list of production ids, see Automatic uploads).
- Routes, mirroring YouTube: `GET /api/gdrive`, `PUT|DELETE /api/gdrive/client`, `POST /api/gdrive/connect`,
  `GET /api/gdrive/callback`, `POST /api/gdrive/disconnect`. The callback is `/api/gdrive/callback` on the loopback
  address, with the same single-use state, PKCE and checks as the YouTube callback. When the granted scopes lack
  `drive.file`, the token is revoked and nothing is kept.
- The owner may paste the same Desktop client used for YouTube; the Drive API must then be enabled in that Google Cloud
  project. The UI says so.
- Events: `gdrive` (status, like `youtube`).

### The folder

`drive.file` only lets OpenACE see files and folders it created, so it cannot list the owner's existing folders.
"Picking a folder" therefore means: the owner types a name (default "OpenACE") and clicks **Create folder**; OpenACE
creates it at the top of My Drive and stores its id. The owner may move that folder anywhere in Drive afterwards; access
is kept. Creating a new folder replaces the stored one; the old folder and what is in it stay in Drive.

Before each archive run the folder is checked with `GetFile`. When it is gone or trashed, the run fails with
"The Drive folder is gone or in the trash; create a folder on the Agents page" and automatic uploads pause until a folder
is set. No folder is recreated silently.

`PUT /api/gdrive/folder {name}` creates the folder. `PUT /api/gdrive/auto {enabled}` sets `gdrive.auto` and, when
turning it on, adds the productions already `done` to `gdrive.autoSkip`.

### What one archive run does

For production P with folder dir D:

1. **Refuse** when P is not `done`, Drive is not connected or has no folder, another run for P is active, or a YouTube
   upload for P is queued or uploading (it reads `video.mp4`).
2. **Collect** the files: every regular file directly in each `export/<platform>/` (the names `openPackage` accepts), and
   the media files directly in `renders/` (`.mp4`, `.mov`, `.webm`, `.png`, `.jpg`, `.jpeg`). Symlinks and subfolders
   are skipped, as in `openPackage`. Each file's size and MD5 are computed now.
3. **Lay out in Drive:** one folder per production inside the chosen folder, named `YYYY-MM-DD <title>` (production
   creation date, title trimmed to 100 characters, `/` replaced). Inside it:
   - a file whose MD5 appears in more than one place (the video, normally) is uploaded **once**, at the production
     folder's top, under its file name (`video.mp4`; a second distinct file with the same name gets a short suffix);
   - every other file goes into a subfolder named after its platform (`youtube-shorts/`, `instagram/`, …) or `renders/`.
   So the video costs 67 MB of upload and quota, not 335 MB.
4. **Upload** the files not yet uploaded, one at a time, publishing progress events.
5. **Verify** every file of the plan with `GetFile`: Drive's size and `md5Checksum` must equal the local values from
   step 2, and the file must not be trashed. Any mismatch fails the run, and nothing is deleted.
6. **Delete** the local media: the files under `renders/` collected in step 2, and the video and slide files in
   `export/<platform>/` (`video.mp4`, `slide-NN.png`). Before deleting, the run checks again that P is still `done` and
   that no YouTube upload for P is queued or uploading; otherwise it stops with nothing deleted and the state `failed`
   ("The production changed while uploading"). Each file is checked again right before deletion: still a regular file,
   same size and MD5 as verified. A file that changed is kept, and the run reports it. Deletion goes through an
   `os.Root` opened on the production folder, so nothing outside `renders/` and `export/<platform>/` can be reached.
   (A YouTube upload that starts in the instant between that check and the delete still works on macOS and Linux,
   where an open file survives deletion; on Windows the delete fails and the file is kept.)
7. **Record** the result in `D/drive.json`, publish a `gdriveArchive` event.

`drive.json` holds: state (`uploading`, `done`, `failed`), the production folder's id and link, each planned file
(local path, size, md5, Drive id), the error, started and finished times, and the bytes freed. It lets an interrupted
run resume without uploading finished files again. It is never trusted for deletion: step 5 always asks Drive again.

Afterwards the production keeps its text and history. Nothing outside the production folder reads its `renders/` (checked:
only the render tools write there, and only `export pack` reads `renders/video.mp4`, during the production).

- `DriveArchive` (in the Export panel) fetches `GET /api/productions/{id}/gdrive`. When archived, it shows "Stored in
  Google Drive" with the link, the bytes freed, and the note "The local video was deleted. Download it from Drive to
  upload it elsewhere."
- The YouTube route and the zip are left as they are (no YouTube file is touched). Uploading an archived production to
  YouTube fails with the route's existing "package missing" error; the zip holds only the text files.
- The Gallery fetches the Drive status per card (it already fetches the export list per card). When archived, the card
  shows an "Open in Google Drive" link instead of the video player. Artifact rows are not changed.

**A production re-run after it was archived** (a task retry sets it back to `active`, then it becomes `done` again with
new media) is archived again: it is eligible whenever it is `done` and has collectable media on disk. The run reuses
the Drive production folder from `drive.json`; a file whose name already exists there with different content replaces
that file's content (Drive files.update), so the Drive folder mirrors the latest version.

### Automatic uploads

A background worker started in `New`, stopped by `Close`:

- Every 2 minutes, and once at start, it lists productions and picks those that are `done`, are **not in
  `gdrive.autoSkip`**, have collectable media on disk, and are not waiting out a failure.
- It runs one archive at a time, registered with `procs` like a YouTube upload, so `Close` waits for it and an
  interrupted run is marked failed with "Server stopped while uploading".
- A failed production is retried after 30 minutes, then 2 hours, then every 12 hours; the attempt count lives in
  `drive.json`. When the token is revoked, the connection is cleared (like YouTube) and the worker idles until
  reconnected.
- With `gdrive.auto` off, or Drive not connected, it does nothing.

**`gdrive.autoSkip`** is a JSON list of production ids written when the toggle is turned on: every production that is
already `done` at that moment. So the 15 existing productions stay untouched, while a production that is still running
when the toggle goes on is archived once it finishes. Turning the toggle off and on again adds the productions that
finished while it was off to the list; the manual button covers them. A manual run removes the production from the list
only in the sense that it no longer matters: once archived, it has no media left to collect.

### Manual upload

`POST /api/productions/{id}/gdrive` starts the same archive run in the background and answers 202 with the status.
`GET /api/productions/{id}/gdrive` returns the `drive.json` status (and live progress). The Export panel button is
labelled "Upload to Drive and free disk space" and asks for confirmation, since it deletes local media.

### Settings tab

A "Google Drive" tab on the Agents page, styled like the YouTube tab:

```
Google Drive
Store finished productions in your Google Drive and free local disk space.
 1. In Google Cloud Console, enable the Google Drive API (the YouTube project works).
 2. Create an OAuth client of type Desktop app and paste it below.
[Client ID] [Client Secret]  [Save] [Delete] [Connect] [Disconnect]
Connected as owner@gmail.com
Folder: OpenACE  ↗ Open in Drive      [folder name] [Create folder]
[x] Upload finished productions automatically, then delete their local video and images
    Applies to productions finished from now on. Older ones: use Upload to Drive in the Export panel.
```

### Errors and edge cases

- Drive quota full (403 `storageQuotaExceeded`): the run fails with a clear message, nothing is deleted.
- A file larger than Drive allows, or a 4xx other than auth: fail, keep files, report.
- Network errors and 5xx: retried within the upload; after the retries, the run fails and waits for the next attempt.
- The production is deleted while archiving: the run stops; nothing in Drive is removed.
- A production whose media is already gone (archived before) and is archived again: only the files still present are
  collected; the existing Drive folder from `drive.json` is reused.
- All new user-facing text is English. Existing Indonesian strings in other files are left to PR #17.
- Production folders are always `<home>/productions/<id>` (made by the engine), but deletion does not rely on it: it
  goes through `os.Root` on the production's folder.

## Testing

- `internal/gdrive`: OAuth URL and exchange, About, CreateFolder, resumable upload (chunks, resume after 308, retry on 5xx,
  progress), GetFile, error mapping (`invalid_grant`, quota), against a fake server.
- `internal/server`: connect and callback (state, PKCE, missing scope revokes), folder creation, the archive run (dedup
  layout, verification, deletion only of media, text kept), MD5 mismatch keeps everything, a file changed between verify
  and delete is kept, YouTube upload active refuses (at start and before deleting), the production going back to
  `active` mid-run deletes nothing, `autoSkip` excludes productions done before the toggle while a running one is
  archived when it finishes, a re-run production is archived again into the same Drive folder, failure backoff, revoked
  token clears the connection, resume after interruption.
- `go vet ./...`, `go test ./...`, `npx tsc -b`, `npx vitest run` pass.
- A real upload is tried only with the owner's own client ID; what was not tried is reported.

## Left to the builder

- Chunk size, retry counts and backoff details of the uploader.
- Exact progress event cadence (YouTube uses 500 ms).
- The suffix scheme for two distinct files with the same name at the production folder's top.
- Unit-test structure.
