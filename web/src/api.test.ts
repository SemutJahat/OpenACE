import { afterEach, expect, test, vi } from "vitest"
import { HTTPError, installYtdlp, refreshBridgeAccounts, setupStep, finishSetup, switchHome, signinAgent, httpStatus, listTTSVoices, buildAssetForm, closeMessage, connectYouTubeChannel, createSession, createSocialAccount, deleteSocialAccount, deleteYouTubeClient, listSocialAccounts, updateSocialAccount, encodeInput, encodeResize, exportZipURL, getExport, getYouTube, parseCredentials, parseEvent, parseTags, retryTask, saveYouTubeClient, uploadYouTube } from "./api"

afterEach(() => vi.unstubAllGlobals())

test("encodes terminal messages", () => {
  expect(encodeInput("ls\r")).toBe('{"type":"input","data":"ls\\r"}')
  expect(encodeResize(120, 32)).toBe('{"type":"resize","cols":120,"rows":32}')
})

test("apiError surfaces server message", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response(JSON.stringify({ error: "agy not found in PATH" }), { status: 400 })),
  )
  await expect(createSession({ profileId: "p1" })).rejects.toThrow("agy not found in PATH")
})

test("failed requests carry the HTTP status", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response(JSON.stringify({ error: "Gemini key is not set" }), { status: 400 })),
  )
  const err = await listTTSVoices().catch((e: unknown) => e)
  expect(err).toBeInstanceOf(HTTPError)
  expect(err).toBeInstanceOf(Error)
  expect((err as Error).message).toBe("Gemini key is not set")
  expect(httpStatus(err)).toBe(400)
  vi.stubGlobal("fetch", vi.fn(async () => new Response("bad gateway", { status: 502 })))
  expect(httpStatus(await listTTSVoices().catch((e: unknown) => e))).toBe(502)
  expect(httpStatus(new Error("jaringan putus"))).toBeUndefined()
})

test("closeMessage distinguishes normal close from drops", () => {
  expect(closeMessage(1000)).toBe("[session ended]")
  expect(closeMessage(1006)).toBe("[connection lost]")
})

test("parseEvent parses typed messages", () => {
  expect(parseEvent('{"type":"task","data":{"id":"t1"}}')).toEqual({ type: "task", data: { id: "t1" } })
  expect(parseEvent('{"type":"session","data":{"id":"s1"}}')?.type).toBe("session")
  expect(parseEvent('{"type":"production","data":{}}')?.type).toBe("production")
})

test("parseEvent accepts taskProgress", () => {
  const raw = '{"type":"taskProgress","data":{"taskId":"t1","tool":"render","stage":"rendering","percent":40}}'
  expect(parseEvent(raw)?.type).toBe("taskProgress")
})

test("parseEvent rejects bad messages", () => {
  expect(parseEvent("not json")).toBeNull()
  expect(parseEvent('{"id":"s1"}')).toBeNull()
  expect(parseEvent('{"type":"other","data":{}}')).toBeNull()
  expect(parseEvent('{"type":"task"}')).toBeNull()
})

test("parseCredentials normalizes and never exposes values", () => {
  const list = parseCredentials([
    { provider: "gemini", set: true, updatedAt: "2026-01-01T00:00:00Z", value: "rahasia" },
    { provider: "openai", set: false },
    { not: "credentials" },
  ])
  expect(list).toEqual([
    { provider: "gemini", set: true, updatedAt: "2026-01-01T00:00:00Z", accounts: [] },
    { provider: "openai", set: false, updatedAt: "", accounts: [] },
  ])
  expect(JSON.stringify(list)).not.toContain("rahasia")
  expect(parseCredentials(null)).toEqual([])
})

test("parseCredentials keeps accounts and rests, never a value", () => {
  const list = parseCredentials([
    {
      provider: "gemini",
      set: true,
      updatedAt: "2026-01-02T00:00:00Z",
      value: "k0",
      accounts: [
        {
          id: "a1",
          label: "Default",
          position: 0,
          updatedAt: "2026-01-01T00:00:00Z",
          lastUsedAt: "2026-01-03T00:00:00Z",
          value: "k1",
          rests: [
            { use: "image", kind: "rate", until: "2026-01-03T00:01:00Z", message: "slow down", value: "k2" },
            { use: "stt", kind: "refused", message: "" },
            { use: "tts", kind: "weird" },
          ],
        },
        { id: "a2", label: "B", position: 1, updatedAt: "2026-01-02T00:00:00Z" },
        { label: "no id" },
      ],
    },
  ])
  expect(list).toEqual([
    {
      provider: "gemini",
      set: true,
      updatedAt: "2026-01-02T00:00:00Z",
      accounts: [
        {
          id: "a1",
          label: "Default",
          position: 0,
          updatedAt: "2026-01-01T00:00:00Z",
          lastUsedAt: "2026-01-03T00:00:00Z",
          rests: [
            { use: "image", kind: "rate", until: "2026-01-03T00:01:00Z", message: "slow down" },
            { use: "stt", kind: "refused", until: "", message: "" },
          ],
        },
        { id: "a2", label: "B", position: 1, updatedAt: "2026-01-02T00:00:00Z", lastUsedAt: "", rests: [] },
      ],
    },
  ])
  expect(JSON.stringify(list)).not.toMatch(/k0|k1|k2/)
})

test("buildAssetForm builds multipart with comma tags and files", () => {
  const f = new File(["x"], "a.png", { type: "image/png" })
  const fd = buildAssetForm({ kind: "character", name: " Budi ", description: "d", tags: "a, b ,,c", files: [f] })
  expect(fd.get("kind")).toBe("character")
  expect(fd.get("name")).toBe("Budi")
  expect(fd.get("description")).toBe("d")
  expect(fd.get("tags")).toBe("a,b,c")
  expect(fd.getAll("files").length).toBe(1)
})

test("parseTags splits and trims", () => {
  expect(parseTags(" a, b ,,c ")).toEqual(["a", "b", "c"])
  expect(parseTags("")).toEqual([])
})

import { checkSourceVideo, parseSourceUrls, uploadSourceVideo } from "./api"
import { originLabel, prereqLabel, progressLabel } from "./board"

const BAD_HOST = "links must be from YouTube, TikTok, or Instagram"

test("parseSourceUrls trims, drops blanks and duplicates", () => {
  const r = parseSourceUrls("  https://youtu.be/abc  \n\n https://youtu.be/abc\nhttps://www.tiktok.com/@a/video/1 \n")
  expect(r.error).toBe("")
  expect(r.urls).toEqual(["https://youtu.be/abc", "https://www.tiktok.com/@a/video/1"])
  expect(parseSourceUrls("")).toEqual({ urls: [], error: "" })
})

test("parseSourceUrls rejects wrong hosts and schemes with the server message", () => {
  for (const u of ["http://127.0.0.1/x", "file:///etc/passwd", "https://youtube.com.evil.test/x", "ftp://youtube.com/x", "-oexec", "https://example.com"]) {
    expect(parseSourceUrls(u).error).toBe(BAD_HOST)
  }
  expect(parseSourceUrls("HTTPS://WWW.YOUTUBE.COM/watch?v=1").error).toBe("")
  expect(parseSourceUrls("https://vt.tiktok.com/abc\nhttps://instagram.com/reel/x\nhttp://m.youtube.com/x").urls).toHaveLength(3)
})

test("parseSourceUrls allows at most 5 links", () => {
  const five = Array.from({ length: 5 }, (_, i) => `https://youtu.be/${i}`).join("\n")
  expect(parseSourceUrls(five).error).toBe("")
  expect(parseSourceUrls(five + "\nhttps://youtu.be/6").error).toBe("at most 5 reference links")
})

test("checkSourceVideo validates extension, size and count", () => {
  const MiB = 1024 * 1024
  expect(checkSourceVideo({ name: "a.MP4", size: 10 }, 0)).toBe("")
  expect(checkSourceVideo({ name: "a.mov", size: 10 }, 2)).toBe("")
  expect(checkSourceVideo({ name: "a.webm", size: 500 * MiB }, 0)).toBe("")
  expect(checkSourceVideo({ name: "a.avi", size: 10 }, 0)).toBe("the file must be an MP4, MOV, or WebM video")
  expect(checkSourceVideo({ name: "mp4", size: 10 }, 0)).toBe("the file must be an MP4, MOV, or WebM video")
  expect(checkSourceVideo({ name: "a.mp4", size: 500 * MiB + 1 }, 0)).toBe("the video is larger than 500 MiB")
  expect(checkSourceVideo({ name: "a.mp4", size: 10 }, 3)).toBe("at most 3 reference videos")
})

test("uploadSourceVideo posts one file field with progress", async () => {
  const sent: { method?: string; url?: string; body?: FormData; headers: string[] } = { headers: [] }
  class FakeXHR {
    upload: { onprogress?: (e: { lengthComputable: boolean; loaded: number; total: number }) => void } = {}
    onload?: () => void
    onerror?: () => void
    status = 200
    responseText = '{"token":"t1","fileName":"a.mp4","size":4}'
    open(m: string, u: string) { sent.method = m; sent.url = u }
    setRequestHeader(k: string) { sent.headers.push(k) }
    send(b: FormData) {
      sent.body = b
      this.upload.onprogress?.({ lengthComputable: true, loaded: 2, total: 4 })
      this.onload?.()
    }
  }
  vi.stubGlobal("XMLHttpRequest", FakeXHR)
  const seen: number[] = []
  const r = await uploadSourceVideo(new File(["abcd"], "a.mp4"), (p) => seen.push(p))
  expect(r).toEqual({ token: "t1", fileName: "a.mp4", size: 4 })
  expect(sent.method).toBe("POST")
  expect(sent.url).toBe("/api/uploads/source-video")
  expect((sent.body?.get("file") as File).name).toBe("a.mp4")
  expect(sent.headers).toEqual([])
  expect(seen).toEqual([50])
})

test("uploadSourceVideo surfaces the server error", async () => {
  class FakeXHR {
    upload = {}
    onload?: () => void
    onerror?: () => void
    status = 413
    responseText = '{"error":"the video is larger than 500 MiB"}'
    open() {}
    send() { this.onload?.() }
  }
  vi.stubGlobal("XMLHttpRequest", FakeXHR)
  await expect(uploadSourceVideo(new File(["x"], "a.mp4"), () => {})).rejects.toThrow("the video is larger than 500 MiB")
})

test("prereqLabel covers each yt-dlp state", () => {
  expect(prereqLabel("absent")).toBe("Not installed")
  expect(prereqLabel("installing")).toBe("Installing…")
  expect(prereqLabel("ready")).toBe("Ready")
  expect(prereqLabel("failed")).toBe("Failed")
  expect(prereqLabel("x")).toBe("x")
})

test("originLabel names asset origins", () => {
  expect(originLabel("upload")).toBe("Uploaded")
  expect(originLabel("role")).toBe("Made by a role")
  expect(originLabel("external")).toBe("External")
  expect(originLabel("owner")).toBe("owner")
})

test("progressLabel names fetch and transcribe stages", () => {
  expect(progressLabel("meta", 0)).toBe("Metadata 0%")
  expect(progressLabel("captions", 100)).toBe("Captions 100%")
  expect(progressLabel("transcribe", 0)).toBe("Transcript 0%")
  expect(progressLabel("download", 42.4)).toBe("Download 42%")
})

import { RISK_TEXT, safeHref } from "./api"

test("RISK_TEXT is the exact Global Constraints text", () => {
  expect(RISK_TEXT).toBe(
    "Re-uploading someone else's script or assets as they are can draw copyright claims (Content ID, takedown, strike) on the target platform. Downloading from YouTube also breaks YouTube's terms of service. You decide how to use it; OpenACE records the origin of every external file.",
  )
})

test("safeHref allows only http and https", () => {
  expect(safeHref("https://youtu.be/a")).toBe("https://youtu.be/a")
  expect(safeHref("http://x.test")).toBe("http://x.test")
  for (const u of ["javascript:alert(1)", "data:text/html,x", "file:///etc/passwd", "not a url", "", null, undefined]) {
    expect(safeHref(u)).toBeNull()
  }
})

test("uploadSourceVideo aborts the XHR when the signal fires", async () => {
  let aborted = false
  class FakeXHR {
    upload = {}
    onabort?: () => void
    open() {}
    send() {}
    abort() { aborted = true; this.onabort?.() }
  }
  vi.stubGlobal("XMLHttpRequest", FakeXHR)
  const ac = new AbortController()
  const p = uploadSourceVideo(new File(["x"], "a.mp4"), () => {}, ac.signal)
  ac.abort()
  await expect(p).rejects.toThrow("upload canceled")
  expect(aborted).toBe(true)
})

test("parseEvent accepts chat and director", () => {
  expect(parseEvent('{"type":"chat","data":{"id":"1","author":"owner","text":"hai"}}')?.type).toBe("chat")
  expect(parseEvent('{"type":"director","data":{"productionId":"p1","state":"running"}}')?.type).toBe("director")
})

test("retryTask sends profileId and note in the body", async () => {
  const calls: { url: string; body: unknown }[] = []
  const orig = globalThis.fetch
  globalThis.fetch = (async (url: string, init: RequestInit) => {
    calls.push({ url, body: JSON.parse(init.body as string) })
    return new Response(null, { status: 204 })
  }) as typeof fetch
  try {
    await retryTask("t1")
    await retryTask("t1", "pr", "perbaiki hook")
    await retryTask("t1", undefined, "catatan")
  } finally {
    globalThis.fetch = orig
  }
  expect(calls[0]).toEqual({ url: "/api/tasks/t1/retry", body: {} })
  expect(calls[1].body).toEqual({ profileId: "pr", note: "perbaiki hook" })
  expect(calls[2].body).toEqual({ note: "catatan" })
})

test("export and youtube api calls", async () => {
  const calls: { url: string; method: string; body: unknown }[] = []
  const orig = globalThis.fetch
  globalThis.fetch = (async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? "GET", body: init?.body ? JSON.parse(init.body as string) : undefined })
    if (url.endsWith("/connect")) return new Response(JSON.stringify({ authUrl: "https://a" }), { status: 200 })
    if (url.endsWith("/export") || url === "/api/youtube") return new Response("{}", { status: 200 })
    if (url === "/api/social-accounts" && !init?.method) return new Response("[]", { status: 200 })
    if (url === "/api/social-accounts" || (url.startsWith("/api/social-accounts/") && init?.method === "PUT")) return new Response("{}", { status: 200 })
    return new Response(null, { status: 204 })
  }) as typeof fetch
  try {
    await getExport("p 1")
    await getYouTube()
    await saveYouTubeClient("id.apps.googleusercontent.com", "sec")
    await deleteYouTubeClient()
    expect(await connectYouTubeChannel()).toEqual({ authUrl: "https://a" })
    await connectYouTubeChannel("a 1")
    await listSocialAccounts()
    await createSocialAccount("instagram", { name: "IG", handle: "@ig", url: "https://i.example", personaId: "b" })
    await updateSocialAccount("a 1", { name: "IG", handle: "", url: "", personaId: "" })
    await deleteSocialAccount("a 1")
    await uploadYouTube("p1", { privacy: "unlisted", madeForKids: false, syntheticMedia: true, accountId: "a1" })
  } finally {
    globalThis.fetch = orig
  }
  expect(calls).toEqual([
    { url: "/api/productions/p%201/export", method: "GET", body: undefined },
    { url: "/api/youtube", method: "GET", body: undefined },
    { url: "/api/youtube/client", method: "PUT", body: { clientId: "id.apps.googleusercontent.com", clientSecret: "sec" } },
    { url: "/api/youtube/client", method: "DELETE", body: undefined },
    { url: "/api/social-accounts/youtube/connect", method: "POST", body: {} },
    { url: "/api/social-accounts/youtube/connect", method: "POST", body: { accountId: "a 1" } },
    { url: "/api/social-accounts", method: "GET", body: undefined },
    { url: "/api/social-accounts", method: "POST", body: { platform: "instagram", name: "IG", handle: "@ig", url: "https://i.example", personaId: "b" } },
    { url: "/api/social-accounts/a%201", method: "PUT", body: { name: "IG", handle: "", url: "", personaId: "" } },
    { url: "/api/social-accounts/a%201", method: "DELETE", body: undefined },
    { url: "/api/productions/p1/youtube", method: "POST", body: { privacy: "unlisted", madeForKids: false, syntheticMedia: true, accountId: "a1" } },
  ])
  expect(exportZipURL("p1", "youtube-shorts")).toBe("/api/productions/p1/export/youtube-shorts/zip")
})

test("parseEvent accepts youtube events", () => {
  expect(parseEvent('{"type":"youtubeUpload","data":{"id":"u"}}')?.type).toBe("youtubeUpload")
  expect(parseEvent('{"type":"youtube","data":{"connected":true}}')?.type).toBe("youtube")
})

test("an empty 202 answer resolves without parsing a body", async () => {
  vi.stubGlobal("fetch", vi.fn(async () => new Response(null, { status: 202 })))
  await expect(installYtdlp()).resolves.toBeUndefined()
})

test("setup routes send the right method and body", async () => {
  const fetchMock = vi.fn(async () => new Response(null, { status: 204 }))
  vi.stubGlobal("fetch", fetchMock)
  await setupStep("keys", "skip")
  await finishSetup(true)
  await switchHome("/Users/a/data")
  await signinAgent("claude")
  const calls = fetchMock.mock.calls as unknown as [string, RequestInit][]
  expect(calls.map(([u, i]) => [u, i.method, i.body])).toEqual([
    ["/api/setup/step", "POST", '{"step":"keys","action":"skip"}'],
    ["/api/setup/finish", "POST", '{"later":true}'],
    ["/api/setup/home", "POST", '{"path":"/Users/a/data"}'],
    ["/api/setup/signin", "POST", '{"agentId":"claude"}'],
  ])
})

test("the automatic bridge refresh is marked so it keeps verification blocks", async () => {
  const fetchMock = vi.fn(async () => new Response(null, { status: 204 }))
  vi.stubGlobal("fetch", fetchMock)
  await refreshBridgeAccounts()
  await refreshBridgeAccounts({ auto: true })
  const calls = fetchMock.mock.calls as unknown as [string, RequestInit][]
  expect(calls.map(([u, i]) => [u, i.method])).toEqual([
    ["/api/bridge/accounts/refresh", "POST"],
    ["/api/bridge/accounts/refresh?auto=1", "POST"],
  ])
})
