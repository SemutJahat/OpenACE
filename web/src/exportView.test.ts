import { expect, test } from "vitest"
import { formatBytes, packedLabel, platformLabel, splitUploads, upsertUpload, uploadPercent, uploadStatusLabel, youtubeLink, isUploadActive } from "./exportView"
import type { UploadInfo } from "./api"

const up = (o: Partial<UploadInfo> = {}): UploadInfo => ({
  id: "u1", productionId: "p1", privacy: "private", status: "queued", videoId: "", error: "",
  bytesSent: 0, bytesTotal: 0, createdAt: "2026-01-01T00:00:00Z", updatedAt: "2026-01-01T00:00:00Z", ...o,
})

test("platformLabel", () => {
  expect(platformLabel("youtube-shorts")).toBe("YouTube Shorts")
  expect(platformLabel("instagram")).toBe("Instagram")
  expect(platformLabel("facebook")).toBe("Facebook")
  expect(platformLabel("tiktok")).toBe("TikTok")
  expect(platformLabel("other")).toBe("other")
})

test("formatBytes", () => {
  expect(formatBytes(0)).toBe("0 B")
  expect(formatBytes(512)).toBe("512 B")
  expect(formatBytes(1536)).toBe("1.5 KB")
  expect(formatBytes(5 * 1024 * 1024)).toBe("5.0 MB")
  expect(formatBytes(3 * 1024 ** 3)).toBe("3.0 GB")
})

test("uploadStatusLabel", () => {
  expect(uploadStatusLabel("queued")).toBe("Waiting")
  expect(uploadStatusLabel("uploading")).toBe("Uploading")
  expect(uploadStatusLabel("done")).toBe("Done")
  expect(uploadStatusLabel("failed")).toBe("Failed")
  expect(uploadStatusLabel("x")).toBe("x")
})

test("uploadPercent", () => {
  expect(uploadPercent(up())).toBe(0)
  expect(uploadPercent(up({ status: "uploading", bytesSent: 1, bytesTotal: 4 }))).toBe(25)
  expect(uploadPercent(up({ status: "uploading", bytesSent: 9, bytesTotal: 4 }))).toBe(100)
  expect(uploadPercent(up({ status: "done", bytesSent: 0, bytesTotal: 0 }))).toBe(100)
  expect(uploadPercent(up({ status: "failed", bytesSent: 2, bytesTotal: 4 }))).toBe(50)
})

test("youtubeLink and active", () => {
  expect(youtubeLink("abc")).toBe("https://youtu.be/abc")
  expect(isUploadActive(up())).toBe(true)
  expect(isUploadActive(up({ status: "uploading" }))).toBe(true)
  expect(isUploadActive(up({ status: "done" }))).toBe(false)
})

test("upsertUpload replaces by id and puts new first", () => {
  const a = up({ id: "a" })
  const b = up({ id: "b" })
  expect(upsertUpload([a], b).map((u) => u.id)).toEqual(["b", "a"])
  expect(upsertUpload([b, a], up({ id: "a", status: "done" }))[1].status).toBe("done")
})

test("packedLabel", () => {
  expect(packedLabel(null)).toBe("Not packaged yet")
  // Built from local time parts, so it passes in any time zone.
  const at = new Date(2026, 10, 22, 9, 5, 30).toISOString()
  expect(packedLabel({ packedAt: at })).toBe("Packaged 11/22/2026 9:05 AM")
  expect(packedLabel({ packedAt: "not a date" })).toBe("Packaged")
})

test("splitUploads: the newest next to the button, the rest history", () => {
  expect(splitUploads([])).toEqual({ latest: null, older: [] })
  const a = up({ id: "a" })
  const b = up({ id: "b" })
  const c = up({ id: "c" })
  expect(splitUploads([a])).toEqual({ latest: a, older: [] })
  expect(splitUploads([a, b, c])).toEqual({ latest: a, older: [b, c] })
})
