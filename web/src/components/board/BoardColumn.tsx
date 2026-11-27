import type { ReactNode } from "react"
import { DoubleArrowLeftIcon } from "@radix-ui/react-icons"
import { Button } from "@/components/ui/button"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { cn } from "@/lib/utils"
import { plural } from "@/lib/plural"
import { columnMeta } from "@/statusMeta"
import type { Column } from "@/board"

/** The colored chip with icon and label that heads a column. */
function ColumnChip({ column, label }: { column: Column; label: string }) {
  const meta = columnMeta(column)
  const Icon = meta.icon
  return (
    <span className={cn("inline-flex items-center gap-1.5 rounded-md border px-2 py-0.5 text-xs font-medium", meta.chip)}>
      <Icon className="size-3.5" aria-hidden />
      {label}
    </span>
  )
}

/** A collapsed column: a narrow vertical rail with icon, count and label. Clicking it opens the column. */
export function BoardRail({ column, label, count, onExpand }: { column: Column; label: string; count: number; onExpand: () => void }) {
  const meta = columnMeta(column)
  const Icon = meta.icon
  return (
    <button
      type="button"
      data-slot="board-rail"
      data-column={column}
      onClick={onExpand}
      aria-label={`Open ${label} column (${plural(count, "card")})`}
      className="flex w-9 shrink-0 cursor-pointer flex-col items-center gap-2.5 self-stretch rounded-xl border bg-card/40 py-2.5 text-muted-foreground transition-colors outline-none hover:bg-accent/50 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
    >
      <span className={cn("grid size-6 place-items-center rounded-md border", meta.chip)}>
        <Icon className="size-3.5" aria-hidden />
      </span>
      <span className="text-xs font-medium tabular-nums">{count}</span>
      <span className="text-xs font-medium whitespace-nowrap [writing-mode:vertical-rl]">{label}</span>
    </button>
  )
}

/** An open column, 280px wide, with its own vertical scroll. */
export function BoardColumn({
  column,
  label,
  count,
  onCollapse,
  children,
}: {
  column: Column
  label: string
  count: number
  onCollapse: () => void
  children: ReactNode
}) {
  return (
    <section data-column={column} aria-label={label} className="flex w-[280px] shrink-0 flex-col rounded-xl border bg-card/40">
      <div className="flex items-center gap-2 px-2.5 pt-2.5 pb-2">
        <ColumnChip column={column} label={label} />
        <span className="text-xs text-muted-foreground tabular-nums">{count}</span>
        <Tooltip>
          <TooltipTrigger asChild>
            <Button variant="ghost" size="icon-xs" className="ml-auto text-muted-foreground" aria-label={`Collapse ${label} column`} onClick={onCollapse}>
              <DoubleArrowLeftIcon />
            </Button>
          </TooltipTrigger>
          <TooltipContent>Collapse column</TooltipContent>
        </Tooltip>
      </div>
      <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto px-2.5 pb-2.5">
        {count === 0 ? (
          <p className="rounded-lg border border-dashed px-3 py-6 text-center text-xs text-muted-foreground">No cards yet</p>
        ) : (
          children
        )}
      </div>
    </section>
  )
}
