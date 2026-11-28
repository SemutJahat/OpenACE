# Upstream

Embedded copy of gemini-stealth-bridge (gsb), MIT licensed (see `LICENSE`, unchanged).

- URL: https://github.com/azrinaldi/gemini-stealth-bridge
- Version: v0.4.5
- Commit: 075da54

Copied packages: `config`, `cookies`, `gemini`, `prompt`, `server`, `toolbridge`, `transport`
(with their tests and testdata). Imports rewritten from
`github.com/azrinaldi/gemini-stealth-bridge/internal/` to `openace/internal/gembridge/`.

## Dropped

- `cmd/gsb` and `internal/webui` (not copied).
- `cookies/chrome_sqlite.go`: `ReadChromeCookies`, `FindChromeCookieDB`, `ReadBrowserCookies`,
  `FindBrowserCookieDB` and the browser cookie decryption code. Only the pure helpers
  `ParseProfileHint`, `browserFromDBPath`, `isKnownBrowser`, `normalizeInputPath`, `expandPercentEnv`
  were kept, in `cookies/profile_hint.go` (used by `gemini.SetProvenance`).
- `server.ServeHTTP` routes: `/mcp` and `/v1/mcp`, `/`, `/ui`, `/dashboard` (web UI),
  `/v1/videos/generations` and `/videos/generations`, `/v1/admin/*`. The Go functions behind them
  (`HandleMCP`, `HandleVideoGeneration`, `HandleAdmin` and its helpers) stay in the code, unrouted.
- `server.HandleWebUI` (depended on the dropped `webui` package).
- The `chrome-live` fallback in `server/accounts.go` (`LoadCredentials`) that read the Chrome cookie DB.
- Tests removed because they only covered dropped code:
  - cookies: `TestFindBrowserCookieDB_WindowsAndProfileDirs`, `TestReadBrowserCookies_WindowsLocalStateDPAPI`,
    `TestSQLiteImportFiltersExpired`, `TestDetectActiveProfileLock`, `TestSessionCookieHint`,
    `TestKeychainServicesFor`, `TestFindBrowserCookieDB_Arc`, `TestFindChromeCookieDB_PrefersSignedInProfile`,
    `TestDecryptCookieBytes_AES128CBC_CookieOctetAndChrome130Prefix` (and its helper),
    `TestKeyringCommandTimeout`, `TestSQLiteWALAndURISpecialChars`.
  - server: all `TestMCP*` (`mcp_test.go`), `TestWebUIRemoteAccessGateAndRateLimit`,
    `TestAdminConfigPatchAndEnvFilePersistence`, `TestAdminAccountLifecycleAndWriteOnlyCookies`,
    `TestConfigPatchMoveAndConcurrentReadersNoRace`, `TestHealthyProbeClearsQuarantinedAndPersists`
    (all go through dropped HTTP routes), `TestCheckRouterMetadataScript` (needs upstream `scripts/`).

## Local changes

1. Copied the packages above from commit 075da54 and rewrote the import path.
2. Removed the dropped routes, files, functions and tests listed above. Trimmed tests that mixed
   kept and dropped behavior: `TestDefensiveCrossSiteGeneration` (no `/videos/generations`, `/mcp`),
   `TestAccountPlanDetectionInStatusMap` (no `/ui` check), `TestSuccessAndRotateClearStickyExpired`
   (no admin rotate step).
3. `transport/client.go`: no longer reads the env vars `BRIDGE_DUMP_REQUEST` and `BRIDGE_DISABLE_IPV6`
   (both treated as off; `Config.DumpRequestDir` and `Config.IPv6Mode` still apply).
4. Ran `gofmt` over the copy (import order after the path rewrite, plus upstream formatting drift).
5. `cookies/seal.go` (new), `cookies/jar.go` (`SaveCredentialFile`, `LoadAccountFile`), `server/cache.go`: account files
   and `session-cache.json` are sealed at rest through a package-level `cookies.SetSealer` (prefix `OASEAL1\n`); with
   no sealer set the behaviour is upstream's plain files. A plain file is refused while a sealer is set.
6. `server/admin.go`: the import and delete logic moved out of the (unrouted) HTTP handlers into
   `(*Server).ImportAccount(ctx, ImportRequest) (*AccountState, error)` and
   `(*Server).DeleteAccount(id) (int, error)` (`ErrAccountNotFound`); `handleAdminImportAccount` and
   `handleAdminDeleteAccount` are now thin wrappers over them (`ImportInputError` → 400, not found → 404).
   Behaviour changes inside the import: with no explicit id, an already loaded account with the same email
   keeps its id (its file is replaced instead of a second file being written and coalesced by the loader);
   an optional `ImportRequest.Check(email, id)` runs after the probe and before anything is replaced; a
   payload parse error is reported as a fixed text (the parser's error could quote a cookie character);
   a context ended during the 1.2 s retry wait returns the context error instead of the first probe error.
   `probeSingleAccount` takes the email from any client with an `Email() string` method, not only
   `*gemini.AccountClient` (so a fake upstream can report one).
7. `server/bridge_api.go` (new): `SetClientFactory`, `AccountViews`/`AccountView` (a locked copy of an
   account's state, no cookies), `Now`, `SpentQuotaForModel`, `LooksLikeAuthFailure`, and
   `SetAccountPriority` (sets `AccountPriority` and reorders the loaded accounts, in memory only; the
   upstream move handler wrote `config.env`, which the bridge never reads).
8. `server/admin.go`: the import probe-failure log line prints only the error code (`probeErrorCode`:
   the `transport.UpstreamError` code, `cancelled`, `timeout` or `error`), never the error text, which
   can echo upstream content.
9. `server/media.go`: media URLs can carry a base path for a server mounted under a path. New
   `WithBasePath(ctx, p)` (context key `basePathKey`); `withRequestBaseURL` appends that path to
   `scheme://host`, so `requestBaseURL` and every proxy URL built from it (`registerMedia`) read
   `http://<Host>/bridge/v1/media/<id>` for a request through `Bridge.Handler()`. Without the mark the
   URL is upstream's. `mediaDownloadCommand` accepts a clean path before `/v1/media/` (new helper
   `validBasePath`: "" or `/seg[/seg...]`, no empty, `.` or `..` segment, no backslash) instead of
   requiring the path to start with `/v1/media/`. The other media URL checks needed no change:
   `HandleGetMedia` and the `ServeHTTP` route see the path after `Bridge.Handler()` strips `/bridge`;
   the `strings.Contains(..., "/v1/media/")` checks match the prefixed URL; the
   `TrimPrefix(url, requestBaseURL(ctx)+"/v1/media/")` lookups use the same prefixed base the URL was
   built with.
10. `server/media.go`: `mediaDownloadCommand` adds `-H "Authorization: Bearer $OPENACE_BRIDGE_KEY"` (an env-var
    reference in double quotes, never the key value) when the URL has a base path, i.e. when the request came
    through `Bridge.Handler()` (see item 9). Without a base path the command is upstream's. Without this the
    agent's `local_download_cmd` got 401 from the embedded bridge.
11. `server/media.go`, `chat.go`, `responses.go`: the key reference of item 10 is decided by provenance, not URL
    shape. `mediaDownloadCommand` and `formatDirectMediaToolContinuation` take the request base URL and add the
    header only when the URL starts with `<base>/v1/media/`. The rewrite skips (`rewriteFrameMedia` and the image
    stream loop) use new `isOwnMediaURL` (same prefix test) instead of `strings.Contains(url, "/v1/media/")`, so a
    foreign URL that merely contains `/v1/media/` is proxied and never receives the key.
12. `gemini/media_download.go`: `mediaURL` allows any https host ending in `.usercontent.google.com` instead of only
    `contribution.usercontent.google.com`. A generated image's URL (`lh3.googleusercontent.com/gg-dl/<token>`)
    answers 302 to `work.fife.usercontent.google.com/rd-gg-dl/<token>`, which upstream's list rejected ("media
    redirect is not an allowed HTTPS URL", HTTP 502 from `/v1/media/<id>` and `/v1/images/generations`). The other
    rules are unchanged (https, no userinfo, port empty or 443). The account cookie is sent to hosts ending in
    `.google.com`, as before, so the redirected fetch carries it. New test `gemini/media_url_test.go`, and an e2e
    regression (`TestDownloadMediaFollowsGgDlRedirectToFife`).
