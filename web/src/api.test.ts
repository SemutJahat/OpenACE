import { afterEach, expect, test, vi } from "vitest"
import { closeMessage, createSession, encodeInput, encodeResize, parseEvent } from "./api"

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

test("parseEvent rejects bad messages", () => {
  expect(parseEvent("bukan json")).toBeNull()
  expect(parseEvent('{"id":"s1"}')).toBeNull()
  expect(parseEvent('{"type":"lain","data":{}}')).toBeNull()
  expect(parseEvent('{"type":"task"}')).toBeNull()
})
