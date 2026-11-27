import { useCallback, useEffect, useReducer, useRef, useState } from "react"
import { toast } from "sonner"
import { getProduction, listProductions, listProfiles, type ArtifactInfo, type MasterKind, type ProductionInfo, type Profile } from "../../api"
import { emptyProgress, progressReducer, tracksProgress, type TaskInfo } from "../../board"
import { jobState, type JobTone } from "../../masterdata"
import { useEvents } from "../../useEvents"
import { relativeTime } from "../../productionsHelpers"
import { ProgressRing } from "@/components/app/ProgressRing"
import { Badge } from "@/components/ui/badge"
import TaskPanel from "../TaskPanel"

const MAX_SHOWN = 6
const DAY_MS = 24 * 60 * 60 * 1000

const TONE: Record<JobTone, string> = {
  running: "border-blue-500/30 bg-blue-500/10 text-blue-300",
  needs: "border-amber-500/30 bg-amber-500/10 text-amber-300",
  done: "border-emerald-500/30 bg-emerald-500/10 text-emerald-300",
  failed: "border-red-500/30 bg-red-500/10 text-red-300",
}

/** Jobs that are running, need the owner, or finished in the last 24 hours; newest first, at most MAX_SHOWN. */
function visibleJobs(list: ProductionInfo[], now: number): ProductionInfo[] {
  return list
    .filter((p) => {
      const s = jobState(p)
      if (s.tone === "running" || s.tone === "needs") return true
      const t = Date.parse(p.createdAt)
      return Number.isNaN(t) || now - t < DAY_MS
    })
    .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
    .slice(0, MAX_SHOWN)
}

function percent(p: ProductionInfo): number {
  const c = p.taskCounts ?? {}
  const total = Object.values(c).reduce((n, v) => n + v, 0)
  return total === 0 ? 0 : ((c.selesai ?? 0) / total) * 100
}

/** List of analysis jobs for one Master Data kind; clicking one opens its task card. */
export default function JobStrip({
  kind,
  label = "Analysis jobs",
  focusId,
  onFocusDone,
}: {
  kind: MasterKind | "plan"
  label?: string
  focusId?: string
  onFocusDone?: () => void
}) {
  const [jobs, setJobs] = useState<ProductionInfo[]>([])
  const [open, setOpen] = useState<{ task: TaskInfo; tasks: TaskInfo[]; artifacts: ArtifactInfo[]; profiles: Profile[] } | null>(null)
  const [progress, dispatchProgress] = useReducer(progressReducer, emptyProgress)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const openId = useRef("")

  const load = useCallback(() => {
    listProductions(kind)
      .then((p) => setJobs(visibleJobs(p ?? [], Date.now())))
      .catch(() => {}) // the strip is only a hint; the page shows its own errors
  }, [kind])

  const openJob = useCallback(async (id: string, quiet = false) => {
    try {
      const [r, profiles] = await Promise.all([getProduction(id), listProfiles()])
      const tasks = r.tasks ?? []
      if (tasks.length === 0) {
        if (!quiet) toast.error("This job failed to start and has no tasks")
        return
      }
      openId.current = id
      setOpen({ task: tasks[0], tasks, artifacts: r.artifacts ?? [], profiles: profiles ?? [] })
    } catch {
      /* the card does not open; the strip stays visible */
    }
  }, [])

  useEffect(() => () => clearTimeout(timer.current), [])

  useEffect(() => {
    if (!focusId) return
    openJob(focusId).finally(() => onFocusDone?.())
  }, [focusId, openJob, onFocusDone])

  useEvents((m) => {
    if (m.type === "task") dispatchProgress({ kind: "task", taskId: m.data.id, status: m.data.status })
    else if (m.type === "taskProgress") {
      if (tracksProgress(m.data.tool)) dispatchProgress({ kind: "progress", taskId: m.data.taskId, stage: m.data.stage, percent: m.data.percent })
    }
    if (m.type !== "production" && m.type !== "task" && m.type !== "taskProgress") return
    clearTimeout(timer.current)
    timer.current = setTimeout(() => {
      load()
      if (openId.current) openJob(openId.current, true)
    }, 500)
  }, load)

  if (jobs.length === 0 && !open) return null

  const live = open ? (open.tasks.find((t) => t.id === open.task.id) ?? open.task) : undefined
  return (
    <section aria-label={label} className="mb-4 grid gap-2">
      <ul className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
        {jobs.map((p) => {
          const s = jobState(p)
          return (
            <li key={p.id}>
              <button
                type="button"
                onClick={() => openJob(p.id)}
                className="flex w-full min-w-0 items-center gap-3 rounded-lg border bg-card px-3 py-2 text-left hover:bg-accent/40 focus-visible:outline-2 focus-visible:outline-ring"
              >
                <ProgressRing value={percent(p)} label={`${p.title}: ${Math.round(percent(p))}%`} />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium" title={p.title}>
                    {p.title}
                  </span>
                  <span className="block text-xs text-muted-foreground">{relativeTime(p.createdAt)}</span>
                </span>
                <Badge variant="outline" className={TONE[s.tone]}>
                  {s.label}
                </Badge>
              </button>
            </li>
          )
        })}
      </ul>
      {open && live && (
        <TaskPanel
          key={live.id}
          open
          task={live}
          progress={live.status === "running" ? progress.byTask[live.id] : undefined}
          profiles={open.profiles}
          artifacts={open.artifacts}
          tasks={open.tasks}
          onClose={() => {
            openId.current = ""
            setOpen(null)
          }}
        />
      )}
    </section>
  )
}
