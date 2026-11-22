import { MAX_JOB_VIDEOS, parseSourceUrls, type JobSkip, type ProductionInfo } from "./api"

export type JobTone = "running" | "needs" | "done" | "failed"

/** Status satu job analisis dari hitungan task-nya. */
export function jobState(p: ProductionInfo): { label: string; tone: JobTone; needsYou: number } {
  const needsYou = p.taskCounts?.butuh_kamu ?? 0
  if (needsYou > 0) return { label: "Butuh kamu", tone: "needs", needsYou }
  if ((p.taskCounts?.gagal ?? 0) > 0) return { label: "Gagal", tone: "failed", needsYou }
  if (p.status === "done") return { label: "Selesai", tone: "done", needsYou }
  if (p.status === "failed") return { label: "Gagal", tone: "failed", needsYou }
  return { label: "Berjalan", tone: "running", needsYou }
}

export const needsYouCount = (list: ProductionInfo[]): number =>
  list.reduce((n, p) => n + (p.taskCounts?.butuh_kamu ?? 0), 0)

export const skipSummary = (skipped: JobSkip[]): string =>
  skipped.length === 0 ? "" : `${skipped.length} video dilewati`

/** Seperti parseSourceUrls, dengan batas MAX_JOB_VIDEOS. */
export const parseJobLinks = (text: string) => parseSourceUrls(text, MAX_JOB_VIDEOS)
