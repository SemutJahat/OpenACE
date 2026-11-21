import { afterEach, expect, test, vi } from "vitest"
import { buildAssetForm, closeMessage, createSession, encodeInput, encodeResize, parseCredentials, parseEvent, parseTags } from "./api"

afterEach(() => vi.unstubAllGlobals())

test("encodes terminal messages", () => {
  expect(encodeInput("ls\r")).toBe('{"type":"input","data":"ls\\r"}')
  expect(encodeResize(120, 32)).toBe('{"type":"resize","cols":120,"rows":32}')
})

test("apiError surfaces server message", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response(JSON.stringify({ error: "agy tidak ditemukan di PATH" }), { status: 400 })),
  )
  await expect(createSession({ profileId: "p1" })).rejects.toThrow("agy tidak ditemukan di PATH")
})

test("closeMessage distinguishes normal close from drops", () => {
  expect(closeMessage(1000)).toBe("[sesi selesai]")
  expect(closeMessage(1006)).toBe("[koneksi terputus]")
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
  expect(parseEvent("bukan json")).toBeNull()
  expect(parseEvent('{"id":"s1"}')).toBeNull()
  expect(parseEvent('{"type":"lain","data":{}}')).toBeNull()
  expect(parseEvent('{"type":"task"}')).toBeNull()
})

test("parseCredentials normalizes and never exposes values", () => {
  const list = parseCredentials([
    { provider: "gemini", set: true, updatedAt: "2026-01-01T00:00:00Z", value: "rahasia" },
    { provider: "openai", set: false },
    { bukan: "kredensial" },
  ])
  expect(list).toEqual([
    { provider: "gemini", set: true, updatedAt: "2026-01-01T00:00:00Z" },
    { provider: "openai", set: false, updatedAt: "" },
  ])
  expect(JSON.stringify(list)).not.toContain("rahasia")
  expect(parseCredentials(null)).toEqual([])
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
