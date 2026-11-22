import type { ReactNode } from "react"
import { cn } from "@/lib/utils"
import type { StatusIcon } from "@/statusMeta"

export interface EmptyStateProps {
  /** A Radix icon component (not an element), e.g. `icon={VideoIcon}`. */
  icon?: StatusIcon
  title: ReactNode
  description?: ReactNode
  /** Optional call to action, e.g. a Button. */
  action?: ReactNode
  className?: string
}

/** Centered placeholder for an empty list, in a dashed box. */
export function EmptyState({ icon: Icon, title, description, action, className }: EmptyStateProps) {
  return (
    <div
      data-slot="empty-state"
      className={cn(
        "flex flex-col items-center justify-center gap-3 rounded-xl border border-dashed px-6 py-12 text-center",
        className,
      )}
    >
      {Icon && (
        <div className="flex size-10 items-center justify-center rounded-full bg-muted text-muted-foreground">
          <Icon className="size-5" />
        </div>
      )}
      <div className="space-y-1">
        <div className="font-medium">{title}</div>
        {description && <div className="max-w-sm text-sm text-muted-foreground">{description}</div>}
      </div>
      {action}
    </div>
  )
}
