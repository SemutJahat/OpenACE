# OpenACE

*Open Agentic Creator Environment.* A local app that runs CLI agents (Claude Code, Codex, Antigravity CLI) as one crew to make short 9:16 content, from research to the finished video and upload package. The full design is in [`docs/superpowers/specs/2026-11-21-openace-design.md`](docs/superpowers/specs/2026-11-21-openace-design.md).

## Getting started

**Prerequisites**

- The agent CLIs you want to use, installed and signed in by you. OpenACE does not install agents or sign you in to them.
- Node.js 18+ for rendering (can be installed with the **Install Node** button on the Video tools page).
- To build from source: Go 1.27 and Node 22+.

**Desktop app**

- **macOS (Apple Silicon and Intel):** the `.dmg` is on [GitHub Releases](https://github.com/SemutJahat/OpenACE/releases) for each version tag, or build it yourself with `make app` (output in `build/darwin-universal/`). The build is not notarized, so macOS blocks it on first launch: open **System Settings → Privacy & Security**, then click **Open Anyway**.
- **Windows (amd64 and arm64):** installers are on [GitHub Releases](https://github.com/SemutJahat/OpenACE/releases) for each version tag, or build one yourself with `make app-windows` (requires NSIS). The installer does not need administrator rights. The build is not signed, so in SmartScreen click **More info** → **Run anyway**.

On first launch the app walks you through six steps: data folder, agent detection, profile, Gemini key, install Node, and set up Remotion. Closing the window does not stop OpenACE; the app keeps running in the tray so productions continue. Quit from the tray menu.

**From source**

```sh
make build        # build the UI, then the Go binary with the UI embedded
./openace serve   # open http://127.0.0.1:7878
```

```sh
make dev          # Go server + Vite dev server (Vite proxies /api to :7878)
make test         # go test ./... and vitest
```

`openace serve --addr host:port` changes the address; only loopback is accepted.

**Data location.** All data (database, productions, skills, logs) lives in `~/.openace`, or in `OPENACE_HOME` if it is set. Only one server can serve a data folder at a time. To try things without touching your real data:

```sh
OPENACE_HOME=$(mktemp -d) ./openace serve
```

## How it works

A **Production** is one job that makes one piece of content. When you create a production you choose the team, language, platform, agent profile per role, image engine, and assets. Each role in the team becomes one task on the kanban board, and each task is run by one agent session in the production folder `<OPENACE_HOME>/productions/<id>/`.

**Language.** New productions default to English content (`en`). You can set any language code per production, and a production made from a persona writes in the persona's language.

**Built-in teams**

| Team | Flow |
|---|---|
| Title to Video | Researcher → Narration Writer → Narrator (voice + word alignment) → Storyboarder → Animator (Remotion scenes, renders `renders/video.mp4`) → Reviewer → Publisher |
| Carousel | Researcher → Scriptwriter → Designer (slide images) → Composer (renders `slides/*.png`) → Reviewer → Publisher |

You can change or add teams, roles (instructions, required outputs, default profile, skills), and skills on the **Teams**, **Roles**, and **Skills** pages. Built-in skills you have edited are never overwritten; **Restore built-in version** brings the original back.

**Board columns:** Backlog, Queued, In progress, Needs you, Review, Done, Failed. Click a card to see the live terminal, report, artifacts (with preview), and history, and to **Approve**, **Stop**, or **Retry** (optionally with a note and a different profile).

**Engine rules**

- **OpenACE decides when a task is done, not the agent.** A `done` report only counts as done when all of the role's required outputs exist. If any is missing, the card moves to Needs you.
- A `partly`, `nothing`, `blocked`, or `refused` report, an agent question (`openace ask`), or a turn that ends without a report moves the card to **Needs you**. Your answer is typed into the agent's terminal.
- **At most 3 agents run at the same time** across all productions; the rest wait in the queue.
- **No automatic retries.** Retry puts that task back in Queued and every later task back in Backlog.
- If the server stops in the middle of a production, then after it starts again, tasks whose session was lost move to Needs you and the queue is rescheduled.

**Reviewer.** The Reviewer scores the result (content, visual, technical) and writes `review.json`. If the verdict is `revisi` (revise), you choose **Run revision** (the named role's task is repeated with the fix notes), **Approve as is**, or **Retry with a note**; there is no limit on rounds. If the verdict is `lolos` (pass), the production waits for your **final approval**. Once approved, the production's draft assets become active and the Publisher starts.

**Director** (optional) is one agent session per production that watches the production and that you can chat with using the **Director** button on the board. It receives worker reports and can retry tasks (`director retry`) or answer worker questions, but it does not write production files. The Director does not count toward the 3-agent limit.

## Features

### Master Data, Personas, and Content Planner

- **Copywriting** and **Visual** analyze reference videos (YouTube, TikTok, Instagram links) into reusable script formats and visual styles. At most 10 videos per analysis; videos and formats that already exist are skipped. Visual analysis also breaks each reference down shot by shot into a Shot pattern, so Title to Video can remake its frame (rhythm, shot types, transitions) on a new topic; one video is enough.
- **Personas** store brand identity: colors, fonts, logo, and narration voice.
- **Content Planner** builds a calendar of content ideas per persona: pick a persona, copywriting, visual style, date range, and number of items per day, and the agent fills in a title and goal for each date. Items can be edited while their status is `Planned`. **Make video** starts a Title to Video production from that item.
- **Auto schedule** creates productions from items that are due (right away, or X days before their date). The number of scheduled productions running at once is set in the **Plans** sheet (1 to 5). If something is holding it back (for example an empty key or no voice chosen), a banner explains why, and the schedule continues by itself once it is fixed. Final approval stays with you.

### Assets

A library of characters, locations, logos, audio, and other material reused across productions. Every change adds a version. Assets selected in a production are copied to `assets/<id>/v<n>/` and their version is locked, so later changes do not affect a running production. Assets made by an agent stay **Draft** until you activate them (or until their production is approved).

### Export and YouTube

The Publisher writes the text for each platform (`youtube-shorts`, `instagram`, `facebook`, `tiktok`) to `export/<platform>/post.json`, then `openace export pack` checks platform limits and video duration and builds the package (video or slides, text, `subtitles.srt`). From the **Export** button on the board, each package can be downloaded as a zip. The **Gallery** page shows all finished productions.

**The Publisher never uploads.** A YouTube Shorts upload only happens when you click it in the Export panel (Private or Unlisted). One-time setup:

1. Create a project in Google Cloud Console and enable the YouTube Data API v3.
2. Configure the OAuth consent screen and add your account as a test user.
3. Create an OAuth client of type **Desktop app**.
4. On the Social accounts page, enter the Client ID and Client Secret, then **Connect**.

A consent screen in Testing mode makes the connection expire after 7 days, and a project that Google has not audited can only upload as Private. Instagram, Facebook, and TikTok are uploaded manually from the zip.

### Settings pages

The pages in the AI, Media, and Publish menus hold the setup:

| Page | Contents |
|---|---|
| Agents | Detected agents and agent profiles (agent, model, arguments). |
| Quota | Antigravity (bridge) Google accounts and how much of their quota is left. |
| Service keys | The `gemini` and `openai` keys: several labelled accounts per provider, tried in order. |
| Image engines | `gemini` (default, Gemini API), `codex-cli` (uses your Codex account quota), `gemini-bridge` (the Antigravity bridge built into OpenACE, default model `gemini-4-neon`, see Antigravity (bridge) below), or an engine you add. |
| Voice | Default narration voice and the TTS/transcription model. |
| Video tools | Remotion setup and the GPU option (see Render), Node, yt-dlp, and ffmpeg status. |
| Social accounts | YouTube OAuth client and channel connection. |
| Google Drive | Drive connection and the folder for archived productions. |

**Service keys are stored encrypted** (AES-256-GCM) with a key in `<OPENACE_HOME>/secret.key`, so protect that folder. Agents never see the keys: they are not in environment variables, files, prompts, or logs, and the server only uses them when an agent calls `openace tts`, `image`, `fetch`, or `transcribe`.

**Several accounts per key.** Each provider can hold several accounts, used in the listed order. When the provider answers that an account hit its limit, the server rests that account for that use (images, voice, or speech-to-text) and repeats the same call with the next one: 1 minute after a rate limit, 1 hour after a daily quota, and until the key is replaced after the key is refused. Other errors (a bad prompt, a provider outage) are returned at once and never move to the next account. Rests are kept in memory, so a restart clears them. Gemini limits belong to a Google Cloud project, not to a key, so extra Gemini keys only add capacity if they come from different projects.

**Voice.** Narration uses one of the 30 Gemini voices (a `gemini:<Name>` reference). The Gemini key covers the voice, the per-word timing for subtitles (transcription with `gemini-3.5-transcribe`), and the built-in image engine.

### Antigravity (bridge) agent

**Antigravity (bridge)** is an agent preset that runs the Codex CLI as the hands and your Google accounts as the model. OpenACE has a built-in bridge that signs in to Google with the Antigravity client's own sign-in and talks to Antigravity's backend (Google Cloud Code). It is served on OpenACE's own address under `/bridge/v1/`. Only agents OpenACE starts can use it: the bridge key is random per server start and is passed to the agent only as the environment variable `OPENACE_BRIDGE_KEY`.

- It uses the same quota as Antigravity on those accounts: what the bridge uses is no longer available in Antigravity itself, and the other way round.
- Codex must be installed. Codex's own login and quota are not used.
- Codex makes file edits through its shell tool: Codex 0.171 sends no `apply_patch` tool for these models.
- Google refuses (as "Resource has been exhausted") a request whose system text names the Codex CLI or OpenAI, so the bridge replaces those names in Codex's instructions with neutral words before sending them. The conversation itself is sent as written. This hides from Google that a third-party client is used, which may go against Antigravity's terms and puts the accounts at risk.
- There is no effort setting. The models offered are the ones your Google accounts can use in Antigravity, and Codex is told each model's context window.
- The Image engines page's `gemini-bridge` engine uses the same built-in bridge (no separate install, no port 20133). Images default to `gemini-4-neon`, which writes a detailed prompt that `gemini-3.1-flash-image` renders (if `gemini-4-neon` cannot be used, for example when its quota is spent, `gemini-3.1-flash-image` renders your prompt as written). `gemini-3.1-flash-image` can also be set directly in the engine's Model field. An engine whose address was left at the old `http://127.0.0.1:20133` also uses the built-in bridge; any other address is called as an external OpenAI-compatible server.

**Google accounts** (Quota page). Add as many accounts as you like:

- **Add account**: type a label and press Add account. OpenACE opens Google's sign-in page in your system browser; sign in and allow access. The browser then shows "Signed in. You can close this tab and return to OpenACE." and the account appears. A sign-in has a 5-minute limit, only one runs at a time, and it can be cancelled.
- While a sign-in waits, OpenACE listens for Google's answer on `127.0.0.1:51121`, the address the Antigravity client uses. If that port is busy (for example while Antigravity's own login runs), or the browser runs on another computer, the answer cannot reach OpenACE: copy the address the browser landed on (it starts with `http://127.0.0.1:51121/oauth-callback`, even if the page does not load) and paste it into **Paste the address you landed on**. The link **Open the sign-in page** opens the same page again if no browser window appeared.
- Statuses: **Ready**, **Resting until …** (quota used up; Gemini and Claude/GPT models rest separately), **Needs sign-in** (Google ended the sign-in), **Blocked** (for example, Google asks you to verify the account, or its Antigravity project could not be set up), each with its reason.
- The page updates every 60 seconds. The bridge reads models and quota from Google every 30 minutes and when you press **Refresh**.
- The order is the order of use: the first account is used until it runs out, then the next (fill-first).
- **Sign in again** renews the sign-in of an existing account; signing in with a different Google account is refused and changes nothing. **Delete** removes the stored sign-in.
- Sign-ins are sealed with the same `secret.key` as service keys and stored under `<OPENACE_HOME>/antigravity-bridge/`. They never reach the UI, logs, prompts, or the agent.
- The old Gemini web bridge is gone. Its folder `<OPENACE_HOME>/gemini-bridge/` is no longer used and can be deleted; add your accounts again with **Add account**.

**Waiting for quota.** When every account that can serve a pipeline task's model is out, the task waits ("Waiting for Google quota, resumes at …") instead of failing. One minute after the reset it resumes by itself and continues from the files already written. **Retry now** and **Stop** still work, and the wait survives a restart. Only pipeline tasks wait: a Director or a manual session just shows the error.

### Render (Remotion)

Rendering is run by the server, not by agents. Agents fill in the composition data or edit the React code in the production's `remotion/` folder, then call `openace render`.

- **One-time setup:** press **Set up Remotion** on the Video tools page. This downloads the Remotion package (~200 MB) and Chrome Headless Shell (~140 MB) to `<OPENACE_HOME>/remotion-template/`. A **Needs setup again** status appears when the package version changes.
- **Compositions:** `Motion` (Title to Video: animated scenes, per-word subtitles, source cards), `Main` (image scenes with motion), `Slide` 1080×1350 and `SlideSquare` 1080×1080 (carousel). Text is kept inside the 9:16 safe zone.
- **One render at a time** across the whole server. Time limits: video 900 seconds, still 120 seconds, frames 180 seconds.
- **GPU (optional, macOS):** the **Use the GPU for rendering** switch on the Video tools page uses VideoToolbox for encoding and the GPU to draw frames in Chrome. Off by default. It is not faster for ordinary videos (render time goes to capturing frames in Chrome) and files come out about 3× larger; it helps with heavy 3D/WebGL compositions. On Linux and Windows, rendering always uses the CPU.
- **Windows arm64:** rendering needs x64 Node from the **Install Node** button (it runs under emulation), because Remotion only has an x64 compositor for Windows.

**Remotion license:** free for individuals and companies of up to 3 employees; larger companies need a license. See <https://www.remotion.dev/license>.

### Download videos

`openace fetch <url>` gets metadata, transcript, and video from a YouTube, TikTok, or Instagram link into `source/<platform>-<id>/`. The transcript comes from the platform's subtitles; if there are none, the audio is transcribed with Gemini (`gemini-3.5-transcribe`, using the Gemini key). `openace transcribe <file>` transcribes a video or audio file in the production folder.

- Requires **yt-dlp** (install it from the Video tools page; the official binary's SHA-256 is checked) and **ffmpeg** (from the system, or the one bundled with Remotion).
- yt-dlp runs without browser cookies, so content that needs a login (common on Instagram) cannot be fetched.
- **Risk:** re-uploading other people's content can draw copyright claims, and downloading from YouTube violates its terms of service. How you use it is your decision; OpenACE records the origin of every outside file.

## `openace` commands for agents

Agents call these commands from inside a task session; OpenACE fills in the session variables and puts `openace` on the session's PATH. Tool permissions follow the role's skills: a role without the required skill is refused (403).

| Command | Purpose |
|---|---|
| `report --outcome <done\|partly\|nothing\|blocked\|refused\|failed> [--note]` | Report the task result. |
| `ask <question>` | Ask the owner; the card moves to Needs you. |
| `task show` | Show the task prompt again. |
| `artifact put <path>` / `list` / `get <path>` | Register and view production artifacts. |
| `skill show <name>` / `skill path <name>` | Read the skills of the task's role. |
| `tts --in <file> --out <file> [--voice] [--alignment <file>]` / `tts voices` | Text to speech with a Gemini voice, optionally with word alignment. |
| `image --prompt <text> --out <file> [--ref <file>]... [--size WxH] [--engine <id>]` / `image engines` | Generate an image. |
| `render video` / `render still` / `render frames` / `render probe` | Render an MP4, render a single PNG frame, make a contact sheet of several frames, and show media info. |
| `fetch <url>` / `transcribe <file>` / `frames <video>` | Fetch an outside video, transcribe it, and extract frames for analysis. |
| `copywriting ...` / `visual ...` / `plan save` | Save Master Data analysis results and Content Planner plans. |
| `asset list\|search\|show\|use\|save` | Find, use, and save assets. |
| `export pack --platform <id>` | Build the export package for one platform. |
| `say` / `director status\|retry\|answer` | Director sessions only. |

`openace hook` is called by agent hooks to report session status, and `openace version` prints the version. Exit codes: 0 success, 1 refused or failed, 2 misuse.

## What OpenACE changes in your agent configuration

So that sessions run without prompts nobody can answer, OpenACE writes to agent configuration files **only for the folders it created itself** (`<OPENACE_HOME>/sessions` and `<OPENACE_HOME>/productions`), and only while that agent is in use:

- **Claude Code:** marks both folders as trusted in `~/.claude.json` (or `$CLAUDE_CONFIG_DIR/.claude.json`).
- **Antigravity CLI:** adds the session and production folders to `trustedWorkspaces` in `~/.gemini/antigravity-cli/settings.json`, and removes entries whose folder no longer exists.
- **Codex:** writes a `trusted_hash` for the OpenACE hook command to `~/.codex/config.toml` (or `$CODEX_HOME/config.toml`).

Folders you choose yourself are never trusted automatically. One thing you still have to do yourself: the Claude Code preset uses `--dangerously-skip-permissions`, and you must accept that mode's prompt once (for example, run `claude --dangerously-skip-permissions` in a terminal and accept). OpenACE never accepts it on your behalf.

On Windows, Claude Code needs Git for Windows, and hooks are only installed for Claude Code.

## Limitations

- Remotion rendering is untested on Linux.
- Only YouTube Shorts can be uploaded directly; other platforms go through the zip.
- The Reviewer does not watch the video; it judges from media info, frame contact sheets, and text files.
- Background music and sound effects are not in the composition data yet (possible through React code).
- The 3-agent parallel limit cannot be changed from the UI yet.
- Built-in roles, teams, or skills that you delete come back after the server restarts.
- The long Bash timeout is only set for Claude Code; Codex and Antigravity may cut off a long `openace render` and then repeat it.

## Language

The UI, server messages, CLI output, and agent prompts are written in English. New work should keep it that way: do not add new Indonesian text. Some internal identifiers remain Indonesian on purpose (for example some team IDs and the board column keys such as `antre` and `dikerjakan`, and the `direncanakan` status). They must not be renamed.

## Attribution

Agent presets, hook definitions, and login-shell PATH reading are adapted from enowX (MIT license). Its license text is in [`third_party/enowx/LICENSE`](third_party/enowx/LICENSE).

The reference breakdown (shot-by-shot production-method taxonomy and remake routes) is adapted from [rea-video](https://github.com/JuneYaooo/rea-video) by JuneYaooo, Apache-2.0. No rea-video code is included.
