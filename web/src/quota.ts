/** Time left until resetAt as "4d 14h 10m", "2h 5m", "45m" or "under 1m". "" when unknown or past. */
export function resetsIn(resetAt: string | undefined, now: Date): string {
  if (!resetAt) return ""
  const ms = Date.parse(resetAt) - now.getTime()
  if (Number.isNaN(ms) || ms <= 0) return ""
  const mins = Math.floor(ms / 60_000)
  if (mins < 1) return "under 1m"
  const d = Math.floor(mins / 1440)
  const h = Math.floor((mins % 1440) / 60)
  const m = mins % 60
  if (d > 0) return `${d}d ${h}h ${m}m`
  if (h > 0) return `${h}h ${m}m`
  return `${m}m`
}

/** Bar colour for a percent left: good at 50 and up, warn from 15 to 49, low under 15. */
export function quotaTone(remaining: number): "good" | "warn" | "low" {
  if (remaining >= 50) return "good"
  if (remaining >= 15) return "warn"
  return "low"
}
