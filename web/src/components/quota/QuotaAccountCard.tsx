import { useState, type ReactNode } from "react"
import {
  ActivityLogIcon,
  ArrowDownIcon,
  ArrowUpIcon,
  Pencil1Icon,
  PersonIcon,
  ReloadIcon,
  TrashIcon,
} from "@radix-ui/react-icons"
import type { BridgeAccount, BridgeQuota } from "../../api"
import { quotaTone, resetsIn } from "../../quota"
import { TONE_BADGE } from "../../statusMeta"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Progress } from "@/components/ui/progress"
import { Switch } from "@/components/ui/switch"
import { cn } from "@/lib/utils"

const BAR: Record<ReturnType<typeof quotaTone>, string> = {
  good: "[&_[data-slot=progress-indicator]]:bg-emerald-400",
  warn: "[&_[data-slot=progress-indicator]]:bg-amber-400",
  low: "[&_[data-slot=progress-indicator]]:bg-red-400",
}

const STATUS_LABEL: Record<string, { label: string; badge: string }> = {
  resting: { label: "Resting", badge: TONE_BADGE.warning },
  needs_sign_in: { label: "Needs sign-in", badge: TONE_BADGE.danger },
  blocked: { label: "Blocked", badge: TONE_BADGE.danger },
  disabled: { label: "Off", badge: TONE_BADGE.neutral },
}

/** "Nov 28, 2026, 7:30 PM", or "" for a time that does not parse. */
function stamp(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? "" : d.toLocaleString([], { dateStyle: "medium", timeStyle: "short" })
}

/** The percent left of a window; null for a per-model cooldown, which has no window size. */
function percentLeft(q: BridgeQuota): number | null {
  if (q.total <= 0) return null
  return Math.max(0, Math.min(100, Math.round((q.remaining / q.total) * 100)))
}

function QuotaRow({ q, now }: { q: BridgeQuota; now: Date }) {
  const pct = percentLeft(q)
  if (pct === null) return null
  const reset = resetsIn(q.resetAt, now)
  return (
    <div className="space-y-1">
      <div className="flex items-baseline justify-between gap-3 text-sm">
        <span className="min-w-0 truncate" title={q.label}>
          {q.label}
        </span>
        <span className="shrink-0 tabular-nums">{pct}% left</span>
      </div>
      <Progress value={pct} className={cn("h-2 bg-muted", BAR[quotaTone(pct)])} aria-label={`${q.label} quota left`} />
      {reset && <div className="text-right text-xs text-muted-foreground">Resets in {reset}</div>}
    </div>
  )
}

/** Models, last use and cooldowns, in a popover. */
function Activity({ a, now }: { a: BridgeAccount; now: Date }) {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button size="icon-sm" variant="ghost" aria-label={`Activity for ${a.label}`}>
          <ActivityLogIcon />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-80 max-w-[calc(100vw-2rem)] space-y-3 text-sm">
        <div>
          <div className="text-xs font-medium text-muted-foreground uppercase">Last used</div>
          <div>{(a.lastUsedAt && stamp(a.lastUsedAt)) || "Not used yet"}</div>
        </div>
        <div>
          <div className="text-xs font-medium text-muted-foreground uppercase">Cooldowns</div>
          {a.cooldowns.length === 0 ? (
            <div>None</div>
          ) : (
            <ul className="space-y-0.5">
              {a.cooldowns.map((c) => {
                const left = resetsIn(c.until, now)
                return (
                  <li key={c.model || "account"} className="break-words">
                    {c.model || "Whole account"}: {left ? `back in ${left}` : "ending now"}
                  </li>
                )
              })}
            </ul>
          )}
        </div>
        <div>
          <div className="text-xs font-medium text-muted-foreground uppercase">Models</div>
          {a.models.length === 0 ? (
            <div>None listed</div>
          ) : (
            <div className="break-words">{a.models.join(", ")}</div>
          )}
        </div>
      </PopoverContent>
    </Popover>
  )
}

export interface QuotaAccountCardProps {
  account: BridgeAccount
  index: number
  count: number
  now: Date
  /** A sign-in is running: account-changing buttons wait. */
  busy: boolean
  refreshing: boolean
  /** The sign-in panel, when this account is signing in again. */
  signing?: ReactNode
  onToggle: (on: boolean) => void
  onRefresh: () => void
  onDelete: () => void
  onMove: (dir: -1 | 1) => void
  onRename: (label: string) => Promise<boolean>
  onSignIn: () => void
}

/** One Google account: who it is, its quota windows and its controls. */
export function QuotaAccountCard(p: QuotaAccountCardProps) {
  const { account: a } = p
  const [editing, setEditing] = useState<string | null>(null)
  const status = a.status === "ready" ? null : STATUS_LABEL[a.status]
  const orphan = a.status === "needs_sign_in" && !a.email
  const windows = a.quota.filter((q) => q.total > 0)
  return (
    <Card className={cn("gap-3 py-4", !a.enabled && "opacity-75")}>
      <CardContent className="space-y-4 px-4">
        <div className="flex flex-wrap items-start justify-between gap-x-3 gap-y-2">
          <div className="flex min-w-0 flex-1 basis-56 items-start gap-3">
            <span className="mt-0.5 flex size-9 shrink-0 items-center justify-center rounded-full bg-muted text-muted-foreground">
              <PersonIcon />
            </span>
            <div className="min-w-0 space-y-0.5">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-sm font-medium break-words">{a.label}</span>
                <Badge variant="outline">Antigravity</Badge>
                {status && (
                  <Badge variant="outline" className={status.badge} title={a.reason || undefined}>
                    {status.label}
                  </Badge>
                )}
              </div>
              {a.email && <div className="text-xs break-all text-muted-foreground">{a.email}</div>}
              <div className="text-xs text-muted-foreground">
                {a.lastRefreshedAt && stamp(a.lastRefreshedAt)
                  ? `Last refreshed: ${stamp(a.lastRefreshedAt)}`
                  : "Not refreshed yet"}
              </div>
              {a.reason && a.status !== "ready" && a.status !== "disabled" && (
                <div className="text-xs break-words text-muted-foreground">{a.reason}</div>
              )}
            </div>
          </div>
          <div className="flex max-w-full flex-wrap items-center gap-1 max-sm:w-full">
            <Button
              size="icon-sm"
              variant="ghost"
              disabled={p.index === 0 || p.busy}
              aria-label={`Move ${a.label} up`}
              onClick={() => p.onMove(-1)}
            >
              <ArrowUpIcon />
            </Button>
            <Button
              size="icon-sm"
              variant="ghost"
              disabled={p.index === p.count - 1 || p.busy}
              aria-label={`Move ${a.label} down`}
              onClick={() => p.onMove(1)}
            >
              <ArrowDownIcon />
            </Button>
            <Button size="icon-sm" variant="ghost" aria-label={`Rename ${a.label}`} onClick={() => setEditing(a.label)}>
              <Pencil1Icon />
            </Button>
            <Activity a={a} now={p.now} />
            <Button
              size="icon-sm"
              variant="ghost"
              disabled={p.refreshing || p.busy}
              aria-label={`Refresh ${a.label}`}
              onClick={p.onRefresh}
            >
              <ReloadIcon className={p.refreshing ? "animate-spin" : undefined} />
            </Button>
            <Button
              size="icon-sm"
              variant="ghost"
              disabled={p.busy}
              aria-label={`Delete ${a.label}`}
              onClick={p.onDelete}
            >
              <TrashIcon />
            </Button>
            <Switch
              className="ml-1"
              checked={a.enabled}
              disabled={p.busy}
              aria-label={`${a.label} active`}
              onCheckedChange={p.onToggle}
            />
          </div>
        </div>
        {editing !== null && (
          <form
            className="flex flex-wrap items-center gap-2"
            onSubmit={async (ev) => {
              ev.preventDefault()
              if (editing.trim() && (await p.onRename(editing.trim()))) setEditing(null)
            }}
          >
            <Input
              autoFocus
              autoComplete="off"
              className="h-8 w-56 max-w-full"
              maxLength={60}
              value={editing}
              onChange={(ev) => setEditing(ev.target.value)}
              placeholder="Label"
              aria-label={`New label for ${a.label}`}
            />
            <Button size="sm" type="submit" disabled={!editing.trim()}>
              Save
            </Button>
            <Button size="sm" type="button" variant="ghost" onClick={() => setEditing(null)}>
              Cancel
            </Button>
          </form>
        )}
        {(a.status === "needs_sign_in" || a.status === "blocked") && !orphan && (
          <Button size="sm" variant="outline" disabled={p.busy} onClick={p.onSignIn}>
            Sign in again
          </Button>
        )}
        {p.signing}
        {windows.length > 0 && (
          <div className="space-y-3">
            <div className="text-xs font-medium tracking-wide text-muted-foreground">QUOTA WINDOWS</div>
            {windows.map((q) => (
              <QuotaRow key={q.label} q={q} now={p.now} />
            ))}
          </div>
        )}
      </CardContent>
    </Card>
  )
}
