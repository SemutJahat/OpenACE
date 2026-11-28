import { ClockIcon, EyeOpenIcon, ReloadIcon } from "@radix-ui/react-icons"
import type { Profile } from "@/api"
import { AgentAvatar } from "@/components/app/AgentAvatar"
import { ProgressRing } from "@/components/app/ProgressRing"
import { cn } from "@/lib/utils"
import { columnMeta } from "@/statusMeta"
import { progressLabel, type TaskInfo } from "@/board"
import { cardIsBusy, cardStatusText, waitLine } from "@/boardView"
import { fmtClock } from "@/components/ServiceKeys"

/** One task on the board: role, agent, status line, note, thumbnail and meta icons. */
export function BoardCard({
  task,
  profile,
  thumb,
  duration,
  progress,
  selected,
  onOpen,
}: {
  task: TaskInfo
  profile?: Profile
  /** Image URL of the task's latest artifact, or "". */
  thumb: string
  /** Formatted run time, or "". */
  duration: string
  /** Real tool progress of a running task, if any. */
  progress?: { stage: string; percent: number }
  selected: boolean
  onOpen: () => void
}) {
  const meta = columnMeta(task.column)
  const label = progress ? progressLabel(progress.stage, progress.percent) : ""
  const hasMeta = task.attempt > 1 || task.reviewRounds > 0 || !!duration
  return (
    <button
      type="button"
      data-slot="board-card"
      data-task={task.id}
      aria-current={selected || undefined}
      onClick={onOpen}
      className={cn(
        "flex w-full cursor-pointer flex-col gap-2 rounded-lg border bg-card p-2.5 text-left text-sm text-card-foreground shadow-xs transition-colors outline-none",
        "hover:border-foreground/20 hover:bg-accent/40 focus-visible:ring-2 focus-visible:ring-ring",
        selected && "border-transparent ring-2 ring-ring",
      )}
    >
      <div className="flex items-start justify-between gap-2">
        <span className="min-w-0 leading-snug font-medium break-words">{task.roleName}</span>
        {progress && <ProgressRing value={progress.percent} size={22} label={label} className="shrink-0" />}
      </div>

      <div className="flex min-w-0 items-center gap-2">
        <AgentAvatar name={profile?.name ?? ""} size="sm" />
        <div className="min-w-0 text-xs leading-tight">
          {profile ? (
            <>
              <div className="truncate" title={profile.name}>
                {profile.name}
              </div>
              <div className="truncate text-muted-foreground" title={profile.model || "default"}>
                {profile.model || "default"}
              </div>
            </>
          ) : (
            <div className="text-muted-foreground">no profile</div>
          )}
        </div>
      </div>

      <div className="flex min-w-0 flex-col gap-1">
        <div className="flex items-center gap-1.5 text-xs">
          <span className={cn("size-2 shrink-0 rounded-full", meta.dot, cardIsBusy(task) && "animate-pulse")} aria-hidden />
          <span className={cn("truncate", meta.text)}>{cardStatusText(task)}</span>
        </div>
        {waitLine(task, fmtClock) && (
          <span className="text-xs text-muted-foreground">{waitLine(task, fmtClock)}</span>
        )}
        {label && <span className="text-xs text-muted-foreground tabular-nums">{label}</span>}
      </div>

      {task.note && <p className="line-clamp-2 text-xs text-muted-foreground">{task.note}</p>}

      {thumb && <img className="max-h-28 w-full rounded-md border object-cover" src={thumb} alt="" loading="lazy" />}

      {hasMeta && (
        <div className="flex items-center gap-3 text-xs text-muted-foreground tabular-nums">
          {task.attempt > 1 && (
            <span className="inline-flex items-center gap-1" title={`Attempt ${task.attempt}`}>
              <ReloadIcon className="size-3" aria-hidden />
              <span className="sr-only">{"Attempt "}</span>
              {task.attempt}
            </span>
          )}
          {task.reviewRounds > 0 && (
            <span className="inline-flex items-center gap-1" title={`Revision ${task.reviewRounds}`}>
              <EyeOpenIcon className="size-3" aria-hidden />
              <span className="sr-only">{"Revision "}</span>
              {task.reviewRounds}
            </span>
          )}
          {duration && (
            <span className="ml-auto inline-flex items-center gap-1" title="Run time">
              <ClockIcon className="size-3" aria-hidden />
              {duration}
            </span>
          )}
        </div>
      )}
    </button>
  )
}
