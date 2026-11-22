# OpenACE on a Linux VPS (Dokploy, login + HTTPS)

## Why

The owner runs OpenACE on a Mac today. They also want it on their ARM VPS (arm64, Ubuntu, Dokploy already installed) so it runs all the time and can be opened from anywhere, through a domain with HTTPS and a login. Windows is out of scope for now.

## Goals

- One Docker image, arm64 and amd64, that Dokploy builds straight from the GitHub repo and serves on the owner's domain with HTTPS (Dokploy's Traefik and Let's Encrypt).
- A public mode in OpenACE, switched on only by configuration, where every page, API call, WebSocket and file needs the owner's login.
- Everything that must survive a redeploy lives in one volume: OpenACE's home (database, secret key, productions, assets, skills, Remotion template, yt-dlp), and the agent CLIs' logins and config.
- The full pipeline works in the container: agents in PTYs, hooks over the Unix socket, TTS, image engines, Remotion render, yt-dlp/ffmpeg fetch, export zips, YouTube upload.

## Non-goals and anti-goals

- No Windows support (later).
- No multi-user: exactly one owner account. No sign-up, no roles.
- The Mac stays as it is: loopback only, no login. Nothing about local use may get worse.
- Anti-goal: an OpenACE that faces the internet without a login. The dashboard can run shells, so public mode must fail closed. If public mode is set up wrong (no password configured, no public URL), the server refuses to start; it never serves unauthenticated.
- No reliance on Dokploy or Traefik settings for security. Traefik only terminates TLS and forwards; the app itself enforces login and the allowed host.

## Constraints

- Go 1.27 binary with the web UI embedded (go:embed), same as today. No new Go modules: password hashing uses the standard library (`crypto/pbkdf2` with SHA-256, `crypto/rand`, `crypto/subtle`).
- The web UI uses the existing stack (React 19, Tailwind v4, shadcn/ui, Radix Icons only). UI copy in Indonesian.
- `GOOS=linux GOARCH=arm64` already builds today; keep `GOOS=darwin` and `GOOS=linux` (amd64, arm64) building. Windows build stays broken; that is accepted.
- Agent CLIs refuse their skip-permissions flags as root (Claude Code does), so the container runs as a non-root user.
- Agents must never see provider API keys, as today. The login password hash and session secrets are never sent to the UI or to agents (keep them out of the agent environment).
- The hook socket path must stay under the Unix socket path limit (about 108 bytes on Linux).

## Approaches considered

1. **One Docker image, login built into OpenACE (chosen by the owner).** Security lives in the app, so a changed or broken Dokploy setting can't open the dashboard. Costs the most code: login, sessions, host check, public YouTube redirect.
2. **Same image, Dokploy Basic Auth in front.** Almost no code, but a browser popup with no logout, and removing that one Dokploy setting exposes a shell-running dashboard to the internet. Rejected.
3. **Binary on the VPS host under systemd, Dokploy only routing.** Dokploy can't deploy it from git or show its logs, Traefik routing has to be written by hand, and agents run on the host without container isolation. Rejected.

## Design

### Configuration (public mode)

- Public mode is on when `OPENACE_PUBLIC_URL` is set (for example `https://ace.example.com`). It must be an `https://` URL with a host and no path. Its host is the only allowed `Host`.
- In public mode:
  - `--addr` may be any address (the image uses `0.0.0.0:7878`). Outside public mode, the existing loopback-only check stays.
  - `OPENACE_PASSWORD_HASH` is required. Without it, or if it does not parse, `serve` exits with a clear error.
- `openace hash-password` reads a password from stdin (no echo when stdin is a terminal) and prints the encoded hash, for example `pbkdf2-sha256$600000$<salt b64>$<hash b64>`. Salt is 16 random bytes; the iteration count is stored in the string so it can grow later. The owner runs it once (locally or with `docker run --rm <image> hash-password`) and pastes the result into Dokploy's environment. A minimum password length of 12 is enforced by the command.

### Login and sessions

- Sessions are stored server-side in SQLite (new `auth_sessions` table, schema 9 → 10): the SHA-256 of a 32-byte random token, created time, last-seen time, expiry, and user agent. The cookie holds only the token.
- Cookie `openace_session`: `HttpOnly`, `Secure`, `SameSite=Lax`, `Path=/`, 30-day lifetime. Lax is needed so the cookie is sent on the top-level redirect back from Google during the YouTube connect.
- Endpoints (public mode only; outside public mode they return 404):
  - `GET /api/auth/status` → `{ "public": true, "loggedIn": bool }`. In local mode the UI learns `public: false` from the same endpoint (it returns `{ "public": false, "loggedIn": true }` there, so it is the one route that exists in both modes).
  - `POST /api/auth/login` `{ "password": "..." }` → 204 and sets the cookie, or 401 `password salah`. Compared in constant time against the hash.
  - `POST /api/auth/logout` → deletes the session row and clears the cookie.
- Every other `/api/*` route, both WebSockets (`/api/events`, terminals) and production files need a valid session in public mode; otherwise 401 JSON. The static UI files (index.html, JS, CSS) are served without a session: they hold no data.
- Rate limit on login: at most 5 failed attempts per client IP per 15 minutes, and at most 30 failed attempts in total per 15 minutes, in memory. When exceeded, 429 with `terlalu banyak percobaan, coba lagi nanti`. The client IP is the right-most `X-Forwarded-For` entry in public mode (the app is only reachable through Traefik), else `RemoteAddr`.
- Expired session rows are deleted on start and on login.
- Changing the password logs out every device [builder's call]: the server stores a fingerprint of `OPENACE_PASSWORD_HASH` (SHA-256 of the string) and deletes all session rows on start when it changed.
- If something else proxies in front of Traefik (for example Cloudflare), the right-most `X-Forwarded-For` entry is that proxy, so the per-IP limit acts like the global one. That is still safe, so the design keeps it [builder's call].

### Host and origin checks

- `localOnly` becomes a host check that, in public mode, accepts only the host of `OPENACE_PUBLIC_URL` (case-insensitive, port ignored), and in local mode keeps today's loopback names.
- `http.NewCrossOriginProtection` stays. Behind Traefik the browser's `Origin` and the forwarded `Host` are the public domain, so it keeps working; verify this on the VPS. WebSocket `Accept` keeps its default origin check for the same reason.

### YouTube on the VPS

- The connect flow builds its redirect from `OPENACE_PUBLIC_URL` in public mode: `https://<host>/api/youtube/callback`. Local mode keeps the loopback redirect.
- Google's "Desktop app" clients only allow loopback redirects, so on the VPS the owner creates a "Web application" OAuth client with that redirect URI and enters its client ID and secret on the Agent page, as today. PKCE and the single-use state stay. The Agent page shows the exact redirect URI to register when in public mode.
- The callback needs a valid session like any other route.

### Web UI

- On load the app calls `/api/auth/status`. When `public` is true and `loggedIn` is false, it shows a login page (OpenACE logo, password field, "Masuk" button, error text) instead of the shell. Any 401 from the API later sends the user back to it.
- In public mode the sidebar footer gets a "Keluar" button.
- Text that assumes a Mac, such as `brew install ffmpeg`, gains the Linux equivalent where relevant; in the container, ffmpeg is already installed.

### Docker image

- `Dockerfile` at the repo root, multi-stage:
  - **web build:** Node, `npm ci` and `npm run build` in `web/`.
  - **Go build:** the Go toolchain, `CGO_ENABLED=0`, embedding the built UI.
  - **runtime:** Debian bookworm-slim with:
    - Node.js LTS and npm (Remotion setup runs `npm install` in the home folder);
    - ffmpeg, git, curl, ca-certificates, tini;
    - the system libraries Chrome Headless Shell needs for Remotion on Linux, plus fonts (Noto, including emoji) so captions render;
    - Claude Code and Codex installed at build time to a path on `PATH` that the volume does not cover.
- A non-root user `openace` (uid 1000). `HOME=/data/home` and `OPENACE_HOME=/data/openace`, both inside one volume at `/data`, which the image creates and owns, so a new named volume starts with the right owner. Agent logins (`~/.claude`, `~/.codex`, ...) therefore persist.
- Entrypoint `tini -- openace serve --addr 0.0.0.0:7878`. `EXPOSE 7878`. A Docker `HEALTHCHECK` hits a new `GET /healthz` that returns 200 `ok` and nothing else. It skips both the login and the host check, because the health check sends `Host: localhost:7878`.
- `.dockerignore` keeps out node_modules, dist output, spikes, .git and local data.

### Dokploy setup (documented in the README, done by the owner)

- Create an Application from the GitHub repo, build type Dockerfile.
- Environment: `OPENACE_PUBLIC_URL` and `OPENACE_PASSWORD_HASH`.
- Volume: a named volume mounted at `/data`.
- Domain: the owner's domain, container port 7878, HTTPS with Let's Encrypt.
- After the first deploy: sign the agent CLIs in once from Dokploy's container terminal (`claude auth login`, `codex login --device-auth`). Enter provider keys and the YouTube Web client on the Agent page.

### Local (Mac) behavior

Unchanged: no `OPENACE_PUBLIC_URL` means loopback only, no login, the Desktop-app YouTube flow, and `/api/auth/status` reporting `public: false`.

## Verification

- Go tests for: the hash format and verification, the `hash-password` length rule, refusal to start in public mode without a valid hash or with a non-https URL, the host check in both modes, 401 on every protected route (including WebSocket upgrades and files) without a session, login, logout, expiry, the rate limit, and the public callback URL. Existing tests stay green.
- Vitest for any new pure UI helpers. `tsc`, build and `go vet` for darwin and linux/arm64.
- On the owner's VPS (arm64): build the image, run it under Dokploy on the owner's domain, then check:
  - the login works and the dashboard is unreachable without it (including `curl` to the API and the WebSocket);
  - Remotion setup and a render succeed;
  - yt-dlp installs and a fetch works;
  - one short production runs end to end with an agent the owner signed in;
  - the data survives a redeploy.

  The owner signs in the agent CLIs and enters keys and passwords themselves.

## Left to the builder

- Exact Debian package list for Chrome Headless Shell and fonts, Node version, and how Claude Code and Codex are installed in the image (official installers or npm), as long as the constraints above hold.
- Layout of the login page and the "Keluar" placement, within the existing visual system.
- Session last-seen update frequency and the cleanup schedule.
