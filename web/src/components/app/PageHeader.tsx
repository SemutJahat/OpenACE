import type { ReactNode } from "react"
import { cn } from "@/lib/utils"

export interface PageHeaderProps {
  /** Page title, e.g. "Productions". */
  title: ReactNode
  /** One short line under the title. */
  description?: ReactNode
  /** Buttons on the right (e.g. a "New production" Button). */
  actions?: ReactNode
  className?: string
}

/** The header every page starts with: title and description left, actions right. */
export function PageHeader({ title, description, actions, className }: PageHeaderProps) {
  return (
    <header data-slot="page-header" className={cn("mb-6 flex items-start justify-between gap-4", className)}>
      <div className="min-w-0 space-y-1">
        <h1 data-slot="page-header-title" className="truncate text-2xl font-semibold tracking-tight">
          {title}
        </h1>
        {description && (
          <p data-slot="page-header-description" className="text-sm text-muted-foreground">
            {description}
          </p>
        )}
      </div>
      {actions && <div className="flex shrink-0 items-center gap-2">{actions}</div>}
    </header>
  )
}
