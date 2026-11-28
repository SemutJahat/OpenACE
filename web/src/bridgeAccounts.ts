import type { BridgeAccount, BridgeQuota } from "./api"

/** Picks the entry with the latest (or earliest) resetAt; an unreadable time never beats a readable one. */
function pick(list: BridgeQuota[], latest: boolean): BridgeQuota | undefined {
  let best: BridgeQuota | undefined
  let bestMs = NaN
  for (const q of list) {
    const ms = Date.parse(q.resetAt ?? "")
    if (!best || (!Number.isNaN(ms) && (Number.isNaN(bestMs) || (latest ? ms > bestMs : ms < bestMs)))) {
      best = q
      bestMs = ms
    }
  }
  return best
}

/** The quota entry that decides when a resting account serves again: the latest reset of an exhausted
 * real window (all must reset), else the earliest per-model cooldown. */
function restingEntry(quota: BridgeQuota[]): BridgeQuota | undefined {
  return (
    pick(quota.filter((q) => q.remaining === 0 && q.total > 0), true) ??
    pick(quota.filter((q) => q.total === 0), false)
  )
}

/** One status line for an account, e.g. "Resting until 14:05 (5h window used up)". */
export function statusLine(a: BridgeAccount, fmt: (iso: string) => string): string {
  switch (a.status) {
    case "ready":
      return "Ready"
    case "resting": {
      const q = restingEntry(a.quota)
      if (!q) return `Resting (${a.reason})`
      return `Resting until ${fmt(q.resetAt ?? "")} (${a.reason || `${q.label} used up`})`
    }
    case "needs_sign_in":
      return `Needs sign-in (${a.reason})`
    case "blocked":
      return `Blocked (${a.reason})`
  }
  return a.status
}

/** One quota line: "5h window 30/100, resets 14:05", or "<model> cooldown until 14:05". */
export function quotaLine(q: BridgeQuota, fmt: (iso: string) => string): string {
  if (q.total === 0) return `${q.label} until ${fmt(q.resetAt ?? "")}`
  return `${q.label} ${q.remaining}/${q.total}, resets ${fmt(q.resetAt ?? "")}`
}

/** True for the error fetch throws when its AbortSignal fires. */
export const isAbort = (e: unknown): boolean => e instanceof Error && e.name === "AbortError"

/** What to tell the user while a sign-in waits: the callback port is either ours or taken. */
export function loginHint(listening: boolean): string {
  return listening
    ? "Finish signing in in your browser. This page updates by itself."
    : "Port 51121 is busy, so OpenACE cannot catch the sign-in by itself. After you sign in, copy the address of the page you land on and paste it below."
}
