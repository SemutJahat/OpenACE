import type { ProductionInfo } from "../../api"
import { Card, CardContent } from "@/components/ui/card"
import { Progress } from "@/components/ui/progress"
import { StatusBadge } from "@/components/app/StatusBadge"
import { columnCounts, needsYouCount, progressFraction, relativeTime } from "../../productionsHelpers"
import { navigate } from "../../router"

/** One production as a clickable card; opens its board. */
export function ProductionCard({ p, teamName }: { p: ProductionInfo; teamName: string }) {
  const prog = progressFraction(p.taskCounts)
  const need = needsYouCount(p.taskCounts)
  const cols = columnCounts(p.taskCounts)
  const open = () => navigate({ page: "board", id: p.id })
  return (
    <Card
      role="button"
      tabIndex={0}
      onClick={open}
      onKeyDown={(e) => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault()
          open()
        }
      }}
      className="min-w-0 cursor-pointer gap-3 py-3 transition-colors hover:bg-accent/40 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
    >
      <CardContent className="grid min-w-0 grid-cols-1 gap-2.5 px-4">
        <div className="flex min-w-0 items-start justify-between gap-2">
          <div className="min-w-0 flex-1">
            <div className="truncate font-medium" title={p.title}>
              {p.title}
            </div>
            <div className="truncate text-xs text-muted-foreground">{teamName}</div>
          </div>
          <StatusBadge kind="production" status={p.status} className="shrink-0" />
        </div>
        <div className="grid gap-1">
          <div className="flex justify-between text-xs text-muted-foreground">
            <span>Done</span>
            <span>
              {prog.done}/{prog.total}
            </span>
          </div>
          <Progress value={prog.percent} className="h-1.5" aria-label="Production progress" />
        </div>
        <div className="flex min-w-0 items-end justify-between gap-2 text-xs text-muted-foreground">
          <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
            {need > 0 && (
              <span className="shrink-0 rounded-full border border-amber-500/30 bg-amber-500/15 px-2 py-0.5 font-medium text-amber-300">
                {need} {need === 1 ? "needs" : "need"} you
              </span>
            )}
            {cols.length === 0
              ? "No tasks yet"
              : cols.map((c) => (
                  <span key={c.key}>
                    {c.label} <span className="text-foreground">{c.n}</span>
                  </span>
                ))}
          </div>
          <span className="shrink-0 whitespace-nowrap">{relativeTime(p.createdAt)}</span>
        </div>
      </CardContent>
    </Card>
  )
}
