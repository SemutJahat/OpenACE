import { plural } from "@/lib/plural"
import { COLUMNS } from "./board"

type Counts = Record<string, number> | null | undefined

/** The number of cards in one column; a negative or non-number value counts as 0. */
const count = (c: Counts, key: string) => {
  const n = c?.[key]
  return typeof n === "number" && n > 0 ? n : 0
}

export const totalTasks = (c: Counts) => (c ? Object.keys(c).reduce((sum, k) => sum + count(c, k), 0) : 0)

export const needsYouCount = (c: Counts) => count(c, "butuh_kamu")

/** Done / total cards; percent is rounded 0..100 and 0 when there are no cards yet. */
export function progressFraction(c: Counts): { done: number; total: number; percent: number } {
  const total = totalTasks(c)
  const done = count(c, "selesai")
  return { done, total, percent: total === 0 ? 0 : Math.round((done / total) * 100) }
}

/** The non-zero count per column, in board column order. */
export function columnCounts(c: Counts): { key: string; label: string; n: number }[] {
  return COLUMNS.map((col) => ({ key: col.key, label: col.label, n: count(c, col.key) })).filter((x) => x.n > 0)
}

/** Short relative time in English, e.g. "3 minutes ago". An invalid date gives "". */
export function relativeTime(iso: string, now: number = Date.now()): string {
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return ""
  const s = Math.max(0, Math.floor((now - t) / 1000))
  if (s < 60) return "just now"
  const m = Math.floor(s / 60)
  if (m < 60) return `${plural(m, "minute")} ago`
  const h = Math.floor(m / 60)
  if (h < 24) return `${plural(h, "hour")} ago`
  const d = Math.floor(h / 24)
  if (d < 30) return `${plural(d, "day")} ago`
  const mo = Math.floor(d / 30)
  if (mo < 12) return `${plural(mo, "month")} ago`
  return `${plural(Math.floor(d / 365), "year")} ago`
}
