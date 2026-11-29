import { useCallback, useEffect, useMemo, useReducer, useRef, useState } from "react"
import { ArrowLeftIcon, ChatBubbleIcon, ExclamationTriangleIcon, ReloadIcon, UploadIcon } from "@radix-ui/react-icons"
import { fileURL, getProduction, listTeams, type ArtifactInfo, type ProductionInfo, type Profile } from "../api"
import {
  COLUMNS,
  duration,
  emptyProgress,
  groupByColumn,
  latestArtifact,
  previewKind,
  progressReducer,
  tracksProgress,
  type Column,
  type TaskInfo,
} from "../board"
import { attentionTasks, boardProgress, cardStatusText, collapsedColumns, taskPercent, type CollapseOverrides } from "../boardView"
import { StatusBadge } from "@/components/app/StatusBadge"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Progress } from "@/components/ui/progress"
import { Skeleton } from "@/components/ui/skeleton"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { BoardCard } from "@/components/board/BoardCard"
import { BoardColumn, BoardRail } from "@/components/board/BoardColumn"
import { useSheetState } from "@/components/board/useSheetState"
import DirectorPanel from "../components/DirectorPanel"
import ExportPanel from "../components/ExportPanel"
import TaskPanel from "../components/TaskPanel"
import { useEvents } from "../useEvents"
import { plural } from "@/lib/plural"

function BoardSkeleton() {
  return (
    <div className="flex min-h-0 flex-1 gap-3 overflow-hidden" aria-busy="true" aria-label="Loading board">
      {[0, 1, 2, 3].map((i) => (
        <div key={i} className="flex w-[280px] shrink-0 flex-col gap-2 rounded-xl border bg-card/40 p-2.5">
          <Skeleton className="h-5 w-28" />
          <Skeleton className="h-28 w-full" />
          <Skeleton className="h-28 w-full" />
        </div>
      ))}
      {[0, 1, 2].map((i) => (
        <Skeleton key={`r${i}`} className="w-11 shrink-0 rounded-xl" />
      ))}
    </div>
  )
}

export default function Board({
  productionId,
  profiles,
  onBack,
}: {
  productionId: string
  profiles: Profile[]
  onBack: () => void
}) {
  const [production, setProduction] = useState<ProductionInfo | null>(null)
  const [tasks, setTasks] = useState<TaskInfo[]>([])
  const [artifacts, setArtifacts] = useState<ArtifactInfo[]>([])
  const [teamName, setTeamName] = useState("")
  const [selected, setSelected] = useState("")
  const [error, setError] = useState("")
  const [collapse, setCollapse] = useState<CollapseOverrides>({})
  const taskSheet = useSheetState()
  const director = useSheetState()
  const exporter = useSheetState()
  const [progress, dispatchProgress] = useReducer(progressReducer, emptyProgress)
  const [now, setNow] = useState(() => Date.now())
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)

  const load = useCallback(async () => {
    try {
      const r = await getProduction(productionId)
      setProduction(r.production)
      setTasks(r.tasks ?? [])
      setArtifacts(r.artifacts ?? [])
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [productionId])

  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000)
    return () => {
      clearInterval(id)
      clearTimeout(timer.current)
    }
  }, [])

  useEffect(() => {
    load() // initial load, so the page is not empty if the WebSocket fails to connect
  }, [load])

  // the team name is only decoration in the board header: errors are ignored, the template id is the fallback
  const templateId = production?.templateId ?? ""
  useEffect(() => {
    if (!templateId) return
    let live = true
    listTeams()
      .then((ts) => live && setTeamName(ts.find((t) => t.id === templateId)?.name ?? ""))
      .catch(() => {})
    return () => {
      live = false
    }
  }, [templateId])

  useEvents((m) => {
    if (m.type === "task" && m.data.productionId === productionId) {
      const t = m.data
      dispatchProgress({ kind: "task", taskId: t.id, status: t.status })
      setTasks((cur) => {
        const i = cur.findIndex((x) => x.id === t.id)
        if (i < 0) return [...cur, t]
        const next = cur.slice()
        next[i] = t
        return next
      })
      // artifacts have no event of their own: light reload (debounced)
      clearTimeout(timer.current)
      timer.current = setTimeout(load, 600)
    } else if (m.type === "taskProgress") {
      if (tracksProgress(m.data.tool)) dispatchProgress({ kind: "progress", taskId: m.data.taskId, stage: m.data.stage, percent: m.data.percent })
    } else if (m.type === "production" && m.data.id === productionId) {
      setProduction(m.data)
    }
  }, load)

  const grouped = useMemo(() => groupByColumn(tasks), [tasks])
  const collapsed = useMemo(() => collapsedColumns(grouped, collapse), [grouped, collapse])
  const done = useMemo(() => boardProgress(tasks), [tasks])
  const attention = useMemo(() => attentionTasks(tasks), [tasks])
  const profile = (id: string) => profiles.find((p) => p.id === id)
  const thumb = (t: TaskInfo) => {
    const last = latestArtifact(artifacts.filter((a) => a.taskId === t.id))
    return last && previewKind(last.path) === "image" ? fileURL(productionId, last.path, last.version) : ""
  }
  const sel = tasks.find((t) => t.id === selected)
  const setCollapsed = (c: Column, v: boolean) => setCollapse((cur) => ({ ...cur, [c]: v }))

  // one Sheet at a time: opening one closes the others
  const openTask = (id: string) => {
    director.hide()
    exporter.hide()
    setSelected(id)
    taskSheet.show()
  }
  const openDirector = () => {
    taskSheet.hide()
    exporter.hide()
    director.show()
  }
  const openExport = () => {
    taskSheet.hide()
    director.hide()
    exporter.show()
  }

  return (
    <div data-ui className="flex h-full min-w-0 flex-col gap-3">
      <header className="flex flex-wrap items-center gap-x-4 gap-y-3">
        <div className="flex min-w-0 items-center gap-2">
          <Tooltip>
            <TooltipTrigger asChild>
              <Button variant="ghost" size="icon-sm" aria-label="Back" onClick={onBack}>
                <ArrowLeftIcon />
              </Button>
            </TooltipTrigger>
            <TooltipContent>Back</TooltipContent>
          </Tooltip>
          <div className="min-w-0">
            <div className="flex min-w-0 items-center gap-2">
              <h1 className="truncate text-xl font-semibold tracking-tight">{production?.title ?? "Production"}</h1>
              {production && <StatusBadge kind="production" status={production.status} />}
            </div>
            {production && (
              <p className="truncate text-sm text-muted-foreground">Team {teamName || production.templateId || "-"}</p>
            )}
            {production?.persona && (
              <p className="truncate text-sm text-muted-foreground">
                {production.persona.name} · {production.copywriting?.name ?? "-"} · {production.visualStyle?.name ?? "-"}
              </p>
            )}
          </div>
        </div>

        {production && (
          <div className="ml-auto flex flex-wrap items-center gap-4">
            <div className="flex w-48 flex-col gap-1.5">
              <div className="flex items-baseline justify-between text-xs">
                <span className="text-muted-foreground">Progress</span>
                <span className="font-medium tabular-nums">
                  {done.done}/{done.total} done
                </span>
              </div>
              <Progress value={done.percent} aria-label={`${done.done} of ${plural(done.total, "card")} done`} className="h-1.5" />
            </div>
            <div className="flex items-center gap-2">
              <Button variant={director.open ? "secondary" : "outline"} size="sm" onClick={openDirector}>
                <ChatBubbleIcon />
                Director
              </Button>
              <Button variant={exporter.open ? "secondary" : "outline"} size="sm" onClick={openExport}>
                <UploadIcon />
                Export
              </Button>
            </div>
          </div>
        )}
      </header>

      {error && (
        <Alert variant="destructive">
          <ExclamationTriangleIcon />
          <AlertTitle>Couldn't load the production</AlertTitle>
          <AlertDescription>
            <p>{error}</p>
            <Button variant="outline" size="xs" className="mt-1" onClick={() => load()}>
              <ReloadIcon />
              Try again
            </Button>
          </AlertDescription>
        </Alert>
      )}

      {!production && !error && <BoardSkeleton />}

      {production && attention.length > 0 && (
        <div
          role="status"
          className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2.5 text-sm text-amber-200"
        >
          <span className="inline-flex items-center gap-2 font-medium">
            <ExclamationTriangleIcon className="size-4 text-amber-400" aria-hidden />
            {plural(attention.length, "card")} {attention.length === 1 ? "needs" : "need"} you
          </span>
          <div className="flex flex-wrap gap-1.5">
            {attention.map((t) => (
              <Button
                key={t.id}
                variant="outline"
                size="xs"
                className="border-amber-500/30 bg-amber-500/10 text-amber-100 hover:bg-amber-500/20 hover:text-amber-50"
                onClick={() => openTask(t.id)}
              >
                {t.roleName}
                <span className="text-amber-300/80">· {cardStatusText(t)}</span>
              </Button>
            ))}
          </div>
        </div>
      )}

      {production && (
        <div className="flex min-h-0 flex-1 gap-2 overflow-x-auto pb-2 sm:gap-3">
          {COLUMNS.map((c) => {
            const list = grouped[c.key]
            if (collapsed[c.key])
              return <BoardRail key={c.key} column={c.key} label={c.label} count={list.length} onExpand={() => setCollapsed(c.key, false)} />
            return (
              <BoardColumn key={c.key} column={c.key} label={c.label} count={list.length} onCollapse={() => setCollapsed(c.key, true)}>
                {list.map((t) => {
                  const pct = taskPercent(t, progress.byTask)
                  return (
                    <BoardCard
                      key={t.id}
                      task={t}
                      profile={profile(t.profileId)}
                      thumb={thumb(t)}
                      duration={duration(t, now)}
                      progress={pct === undefined ? undefined : progress.byTask[t.id]}
                      selected={taskSheet.open && t.id === selected}
                      onOpen={() => openTask(t.id)}
                    />
                  )
                })}
              </BoardColumn>
            )
          })}
        </div>
      )}

      {taskSheet.mounted && sel && (
        <TaskPanel
          key={sel.id}
          open={taskSheet.open}
          task={sel}
          progress={sel.status === "running" ? progress.byTask[sel.id] : undefined}
          profiles={profiles}
          artifacts={artifacts}
          tasks={tasks}
          onClose={taskSheet.hide}
        />
      )}
      {production && exporter.mounted && <ExportPanel open={exporter.open} productionId={productionId} personaId={production.persona?.id} onClose={exporter.hide} />}
      {production && director.mounted && (
        <DirectorPanel open={director.open} productionId={productionId} profiles={profiles} onClose={director.hide} />
      )}
    </div>
  )
}
