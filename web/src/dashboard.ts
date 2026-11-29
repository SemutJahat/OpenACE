import type { BridgeAccount, PlanItem, ProductionInfo } from "./api"
import { todayISO } from "./calendar"
import { needsYouCount } from "./productionsHelpers"

export interface DashboardCounts {
  needsYou: number
  running: number
  doneWeek: number
  scheduled: number
}

const DAY = 86_400_000
// Production statuses are "active" | "done" | "failed" | "draft" (statusMeta.ts); only "active" is running.
const isActive = (p: ProductionInfo) => p.status === "active"

/** YYYY-MM-DD of `today` plus `days`, by calendar arithmetic (no time zone). */
const addDays = (today: string, days: number) =>
  new Date(Date.parse(`${today}T00:00:00Z`) + days * DAY).toISOString().slice(0, 10)

/** Planned items from today through today+6, by date then slot. */
export function upcomingItems(items: PlanItem[], today: string): PlanItem[] {
  const last = addDays(today, 6)
  return items
    .filter((i) => i.status === "direncanakan" && i.date >= today && i.date <= last)
    .sort((a, b) => a.date.localeCompare(b.date) || a.slot - b.slot)
}

export function dashboardCounts(ps: ProductionInfo[], items: PlanItem[], now: Date): DashboardCounts {
  const from = now.getTime() - 7 * DAY
  return {
    needsYou: ps.reduce((n, p) => n + needsYouCount(p.taskCounts), 0),
    running: ps.filter(isActive).length,
    doneWeek: ps.filter((p) => {
      const t = p.doneAt ? Date.parse(p.doneAt) : NaN
      return t >= from && t <= now.getTime()
    }).length,
    scheduled: upcomingItems(items, todayISO(now)).length,
  }
}

/** Active productions first (newest first), then the rest newest first. */
export function pickProductions(ps: ProductionInfo[], n: number): ProductionInfo[] {
  const byNew = (a: ProductionInfo, b: ProductionInfo) => Date.parse(b.createdAt) - Date.parse(a.createdAt)
  const active = ps.filter(isActive).sort(byNew)
  const rest = ps.filter((p) => !isActive(p)).sort(byNew)
  return [...active, ...rest].slice(0, n)
}

export function bridgeSummary(as: BridgeAccount[]) {
  const s = { ready: 0, resting: 0, attention: 0, disabled: 0 }
  for (const a of as) {
    if (a.status === "ready") s.ready++
    else if (a.status === "resting") s.resting++
    else if (a.status === "disabled") s.disabled++
    else s.attention++
  }
  return s
}

/** The quota window with the lowest percent left, across accounts that are not disabled. Per-model cooldowns (no window size) are skipped. */
export function lowestQuota(as: BridgeAccount[]) {
  let best: { accountId: string; label: string; quota: string; percent: number } | null = null
  for (const a of as) {
    if (a.status === "disabled") continue
    for (const q of a.quota ?? []) {
      if (q.total <= 0) continue
      const percent = Math.max(0, Math.min(100, Math.round((q.remaining / q.total) * 100)))
      if (!best || percent < best.percent) best = { accountId: a.id, label: a.label, quota: q.label, percent }
    }
  }
  return best
}

/** "12% left", the Dashboard's lowest-quota figure. */
export const quotaLeftText = (percent: number) => `${percent}% left`

/** "3 ready · 1 resting · 2 need attention · 1 off"; the attention and off parts appear only when above zero. */
export function bridgeLine(s: ReturnType<typeof bridgeSummary>): string {
  let line = `${s.ready} ready · ${s.resting} resting`
  if (s.attention > 0) line += ` · ${s.attention} need attention`
  if (s.disabled > 0) line += ` · ${s.disabled} off`
  return line
}

/** Merge settled source results into the previous data: a rejected source keeps its previous list. `error` is the first failure's message ("" when none). */
export function mergeSettled<T extends { [K in keyof T]: unknown[] }>(
  prev: T,
  results: { [K in keyof T]: PromiseSettledResult<T[K] | null> },
): { data: T; error: string } {
  const data = { ...prev }
  let error = ""
  for (const k of Object.keys(prev) as (keyof T)[]) {
    const r = results[k]
    if (r.status === "fulfilled") data[k] = (r.value ?? []) as T[keyof T]
    else if (!error) error = (r.reason as Error | undefined)?.message ?? String(r.reason)
  }
  return { data, error }
}
