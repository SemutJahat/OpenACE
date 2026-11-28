import { expect, test } from "vitest"
import { driveArchiveLabel, drivePercent } from "./driveView"
import type { DriveArchiveStatus } from "./api"

const st = (o: Partial<DriveArchiveStatus> = {}): DriveArchiveStatus => ({
  productionId: "p1", state: "", folderUrl: "", error: "", bytesFreed: 0, bytesSent: 0, bytesTotal: 0,
  active: false, archived: false, finishedAt: null, ...o,
})

test("driveArchiveLabel", () => {
  expect(driveArchiveLabel(st({ state: "uploading", active: true }))).toBe("Uploading to Drive")
  expect(driveArchiveLabel(st({ state: "done", archived: true, bytesFreed: 5 * 1024 * 1024 }))).toBe("Stored in Google Drive · 5.0 MB freed")
  expect(driveArchiveLabel(st({ state: "failed" }))).toBe("Upload to Drive failed")
  expect(driveArchiveLabel(st({ state: "done", archived: false, folderUrl: "https://drive.example/f" }))).toBe(
    "Partly in Google Drive (new media since the last upload)",
  )
  expect(driveArchiveLabel(st())).toBe("Not in Google Drive")
})

test("drivePercent", () => {
  expect(drivePercent(st({ bytesTotal: 0, bytesSent: 5 }))).toBe(0)
  expect(drivePercent(st({ bytesTotal: 10, bytesSent: 5 }))).toBe(50)
  expect(drivePercent(st({ bytesTotal: 10, bytesSent: 50 }))).toBe(100)
})
