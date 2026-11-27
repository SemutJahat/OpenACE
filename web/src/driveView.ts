import type { DriveArchiveStatus } from "./api"
import { formatBytes } from "./exportView"

export function driveArchiveLabel(s: DriveArchiveStatus): string {
  if (s.active) return "Uploading to Drive"
  if (s.archived) return `Stored in Google Drive · ${formatBytes(s.bytesFreed)} freed`
  if (s.state === "failed") return "Upload to Drive failed"
  if (s.state === "done") return "Partly in Google Drive (new media since the last upload)"
  return "Not in Google Drive"
}

export function drivePercent(s: DriveArchiveStatus): number {
  if (s.bytesTotal <= 0) return 0
  return Math.min(100, Math.max(0, Math.round((s.bytesSent / s.bytesTotal) * 100)))
}
