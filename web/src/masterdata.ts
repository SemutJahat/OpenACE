import { plural } from "@/lib/plural"
import { MAX_JOB_VIDEOS, parseSourceUrls, type JobSkip, type ProductionInfo } from "./api"

export type JobTone = "running" | "needs" | "done" | "failed"

/** The status of one analysis job from its task counts. */
export function jobState(p: ProductionInfo): { label: string; tone: JobTone; needsYou: number } {
  const needsYou = p.taskCounts?.butuh_kamu ?? 0
  if (needsYou > 0) return { label: "Needs you", tone: "needs", needsYou }
  if ((p.taskCounts?.gagal ?? 0) > 0) return { label: "Failed", tone: "failed", needsYou }
  if (p.status === "done") return { label: "Done", tone: "done", needsYou }
  if (p.status === "failed") return { label: "Failed", tone: "failed", needsYou }
  return { label: "Running", tone: "running", needsYou }
}

export const needsYouCount = (list: ProductionInfo[]): number =>
  list.reduce((n, p) => n + (p.taskCounts?.butuh_kamu ?? 0), 0)

export const skipSummary = (skipped: JobSkip[]): string =>
  skipped.length === 0 ? "" : `${plural(skipped.length, "video")} skipped`

/** Like parseSourceUrls, with the MAX_JOB_VIDEOS limit. */
export const parseJobLinks = (text: string) => parseSourceUrls(text, MAX_JOB_VIDEOS)
