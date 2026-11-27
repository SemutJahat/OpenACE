import type { ExportManifest, UploadInfo } from "./api"

const PLATFORM_LABEL: Record<string, string> = {
  "youtube-shorts": "YouTube Shorts",
  instagram: "Instagram",
  facebook: "Facebook",
  tiktok: "TikTok",
}
export const platformLabel = (id: string) => PLATFORM_LABEL[id] ?? id

const pad = (n: number) => String(n).padStart(2, "0")

/**
 * Package status: "Not packaged yet" without files.json (a half-made package),
 * otherwise "Packaged <local date and time of packedAt>".
 */
export function packedLabel(manifest: Pick<ExportManifest, "packedAt"> | null): string {
  if (!manifest) return "Not packaged yet"
  const d = new Date(manifest.packedAt)
  if (Number.isNaN(d.getTime())) return "Packaged"
  const date = `${pad(d.getMonth() + 1)}/${pad(d.getDate())}/${d.getFullYear()}`
  const h12 = d.getHours() % 12 || 12
  return `Packaged ${date} ${h12}:${pad(d.getMinutes())} ${d.getHours() < 12 ? "AM" : "PM"}`
}

export function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`
  const units = ["KB", "MB", "GB"]
  let v = n / 1024
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v.toFixed(1)} ${units[i]}`
}

const UPLOAD_STATUS: Record<string, string> = {
  queued: "Waiting",
  uploading: "Uploading",
  done: "Done",
  failed: "Failed",
}
export const uploadStatusLabel = (s: string) => UPLOAD_STATUS[s] ?? s

export function uploadPercent(u: UploadInfo): number {
  if (u.status === "done") return 100
  if (u.bytesTotal <= 0) return 0
  return Math.min(100, Math.max(0, Math.round((u.bytesSent / u.bytesTotal) * 100)))
}

export const isUploadActive = (u: UploadInfo) => u.status === "queued" || u.status === "uploading"
export const youtubeLink = (videoId: string) => `https://youtu.be/${videoId}`

/** Replace the upload with the same id; a new one goes first (newest first). */
export function upsertUpload(list: UploadInfo[], u: UploadInfo): UploadInfo[] {
  const i = list.findIndex((x) => x.id === u.id)
  if (i < 0) return [u, ...list]
  const next = list.slice()
  next[i] = u
  return next
}

/**
 * The latest upload (the list is already newest first) shows under the upload
 * button so the result of a click is visible at once; the rest is history.
 */
export function splitUploads(list: UploadInfo[]): { latest: UploadInfo | null; older: UploadInfo[] } {
  return { latest: list[0] ?? null, older: list.slice(1) }
}
