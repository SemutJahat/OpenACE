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
 * Status paket: "Belum dipaketkan" tanpa files.json (paket setengah jadi),
 * kalau ada "Dipaketkan <tanggal waktu lokal packedAt>".
 */
export function packedLabel(manifest: Pick<ExportManifest, "packedAt"> | null): string {
  if (!manifest) return "Belum dipaketkan"
  const d = new Date(manifest.packedAt)
  if (Number.isNaN(d.getTime())) return "Dipaketkan"
  const date = `${pad(d.getDate())}/${pad(d.getMonth() + 1)}/${d.getFullYear()}`
  return `Dipaketkan ${date} ${pad(d.getHours())}.${pad(d.getMinutes())}`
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
  return `${v.toFixed(1).replace(".", ",")} ${units[i]}`
}

const UPLOAD_STATUS: Record<string, string> = {
  queued: "Menunggu",
  uploading: "Mengunggah",
  done: "Selesai",
  failed: "Gagal",
}
export const uploadStatusLabel = (s: string) => UPLOAD_STATUS[s] ?? s

export function uploadPercent(u: UploadInfo): number {
  if (u.status === "done") return 100
  if (u.bytesTotal <= 0) return 0
  return Math.min(100, Math.max(0, Math.round((u.bytesSent / u.bytesTotal) * 100)))
}

export const isUploadActive = (u: UploadInfo) => u.status === "queued" || u.status === "uploading"
export const youtubeLink = (videoId: string) => `https://youtu.be/${videoId}`

/** Ganti unggahan dengan id yang sama; yang baru ditaruh paling depan (terbaru dulu). */
export function upsertUpload(list: UploadInfo[], u: UploadInfo): UploadInfo[] {
  const i = list.findIndex((x) => x.id === u.id)
  if (i < 0) return [u, ...list]
  const next = list.slice()
  next[i] = u
  return next
}

/**
 * Unggahan terbaru (daftar sudah urut terbaru dulu) tampil di bawah tombol
 * unggah supaya hasil klik langsung terlihat; sisanya jadi riwayat.
 */
export function splitUploads(list: UploadInfo[]): { latest: UploadInfo | null; older: UploadInfo[] } {
  return { latest: list[0] ?? null, older: list.slice(1) }
}
