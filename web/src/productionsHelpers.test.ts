import { expect, test } from "vitest"
import { columnCounts, needsYouCount, progressFraction, relativeTime } from "./productionsHelpers"

test("progressFraction counts selesai over all cards", () => {
  expect(progressFraction({ selesai: 1, backlog: 2, review: 1 })).toEqual({ done: 1, total: 4, percent: 25 })
  expect(progressFraction({ selesai: 2, gagal: 1 }).percent).toBe(67)
})

test("progressFraction handles empty or null counts", () => {
  expect(progressFraction(null)).toEqual({ done: 0, total: 0, percent: 0 })
  expect(progressFraction({})).toEqual({ done: 0, total: 0, percent: 0 })
})

test("needsYouCount reads butuh_kamu only", () => {
  expect(needsYouCount({ butuh_kamu: 3, review: 1 })).toBe(3)
  expect(needsYouCount(null)).toBe(0)
  expect(needsYouCount({ butuh_kamu: -2 })).toBe(0)
})

test("columnCounts keeps board order and drops zeros", () => {
  expect(columnCounts({ selesai: 2, backlog: 1, antre: 0 }).map((c) => `${c.label} ${c.n}`)).toEqual(["Backlog 1", "Selesai 2"])
})

test("relativeTime formats Indonesian units", () => {
  const now = Date.parse("2026-11-22T12:00:00Z")
  expect(relativeTime("2026-11-22T11:59:30Z", now)).toBe("baru saja")
  expect(relativeTime("2026-11-22T11:55:00Z", now)).toBe("5 menit lalu")
  expect(relativeTime("2026-11-22T09:00:00Z", now)).toBe("3 jam lalu")
  expect(relativeTime("2026-11-20T12:00:00Z", now)).toBe("2 hari lalu")
  expect(relativeTime("2026-08-22T12:00:00Z", now)).toBe("3 bulan lalu")
  expect(relativeTime("garbage", now)).toBe("")
})
