import type { ReactNode } from "react"
import { Badge } from "@/components/ui/badge"
import { cn } from "@/lib/utils"
import { columnMeta, productionStatusMeta, sessionStateMeta } from "@/statusMeta"

export interface StatusBadgeProps {
  /** Which status map to read: a board column key, a production status or a session state. */
  kind: "column" | "production" | "session"
  /** The raw value, e.g. "butuh_kamu", "active", "waiting". Unknown values get a neutral badge. */
  status: string
  /** Show the status icon before the label. Default true. */
  showIcon?: boolean
  /** Replaces the label text (colors and icon still follow `status`). */
  children?: ReactNode
  className?: string
}

/** A colored outline badge with icon and label, from statusMeta. */
export function StatusBadge({ kind, status, showIcon = true, children, className }: StatusBadgeProps) {
  const meta = kind === "column" ? columnMeta(status) : kind === "production" ? productionStatusMeta(status) : sessionStateMeta(status)
  const Icon = meta.icon
  return (
    <Badge variant="outline" data-status={status} className={cn(meta.badge, className)}>
      {showIcon && <Icon aria-hidden />}
      {children ?? meta.label}
    </Badge>
  )
}
