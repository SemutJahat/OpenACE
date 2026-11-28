import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import { CalendarIcon, ChevronLeftIcon, ChevronRightIcon, ClockIcon, ExclamationTriangleIcon, ExternalLinkIcon, PlusIcon, TimerIcon, TrashIcon } from "@radix-ui/react-icons"
import { deletePlan, getScheduleSettings, listPersonas, listPlanItems, listPlans, type Persona, type Plan, type PlanItem } from "../api"
import {
  DAY_NAMES,
  formatDateLong,
  MONTH_NAMES,
  groupByDate,
  inMonth,
  monthGrid,
  personaColor,
  ribbonDays,
  splitCards,
  todayISO,
} from "../calendar"
import { navigate } from "../router"
import { scheduleLine, setupPage } from "../schedule"
import { useEvents } from "../useEvents"
import { cn } from "@/lib/utils"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { EmptyState } from "@/components/app/EmptyState"
import { PageHeader } from "@/components/app/PageHeader"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import JobStrip from "../components/masterdata/JobStrip"
import ItemSheet from "../components/planner/ItemSheet"
import NewPlanDialog from "../components/planner/NewPlanDialog"
import PlansSheet from "../components/planner/PlansSheet"

const ALL = "all"

const DOT: Record<PlanItem["status"], string> = {
  direncanakan: "bg-slate-400",
  diproduksi: "bg-amber-400",
  selesai: "bg-emerald-400",
}

function Card({ item, onOpen }: { item: PlanItem; onOpen: (i: PlanItem) => void }) {
  const missing = item.personaMissing || item.copywritingMissing || item.visualStyleMissing
  const sched = scheduleLine(item)
  return (
    <button
      type="button"
      onClick={() => onOpen(item)}
      title={item.title}
      className={cn(
        "flex w-full min-w-0 items-center gap-1.5 rounded border px-1.5 py-0.5 text-left text-xs hover:brightness-125 focus-visible:outline-2 focus-visible:outline-ring",
        personaColor(item.personaId),
        missing && "ring-1 ring-red-500",
      )}
    >
      <span className={cn("size-1.5 shrink-0 rounded-full", DOT[item.status])} aria-label={item.status} />
      <span className="min-w-0 flex-1 truncate">{item.title}</span>
      {sched && item.scheduleState !== "off" && (
        <span title={sched.text} className={cn("shrink-0", item.scheduleState === "error" ? "text-destructive" : "text-muted-foreground")}>
          {item.scheduleState === "scheduled" && <ClockIcon className="size-3" />}
          {item.scheduleState === "waiting" && <TimerIcon className="size-3" />}
          {item.scheduleState === "error" && <ExclamationTriangleIcon className="size-3" />}
        </span>
      )}
    </button>
  )
}

export default function ContentPlanner() {
  const now = new Date()
  const [year, setYear] = useState(now.getFullYear())
  const [month0, setMonth0] = useState(now.getMonth())
  const [personaId, setPersonaId] = useState(ALL)
  const [personas, setPersonas] = useState<Persona[]>([])
  const [items, setItems] = useState<PlanItem[]>([])
  const [plans, setPlans] = useState<Plan[]>([])
  const [error, setError] = useState("")
  const [selected, setSelected] = useState<PlanItem | null>(null)
  const [newOpen, setNewOpen] = useState(false)
  const [plansOpen, setPlansOpen] = useState(false)
  const [plansVersion, setPlansVersion] = useState(0)
  const [focusId, setFocusId] = useState("")
  const [failedDelete, setFailedDelete] = useState<Plan | null>(null)
  const [popover, setPopover] = useState("")
  const [block, setBlock] = useState("")
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const reqId = useRef(0)
  const setupTarget = setupPage(block)

  const grid = useMemo(() => monthGrid(year, month0), [year, month0])
  const first = grid[0][0]
  const last = grid[grid.length - 1][6]
  const today = todayISO()
  const byDate = useMemo(() => groupByDate(items), [items])

  const load = useCallback(async () => {
    const id = ++reqId.current
    try {
      const [it, pl] = await Promise.all([listPlanItems(first, last, personaId === ALL ? undefined : personaId), listPlans()])
      if (id !== reqId.current) return
      setItems(it ?? [])
      setPlans(pl ?? [])
      setPlansVersion((v) => v + 1)
      setError("")
    } catch (e) {
      if (id === reqId.current) setError((e as Error).message)
    }
  }, [first, last, personaId])

  useEffect(() => {
    load()
  }, [load])
  useEffect(() => () => clearTimeout(timer.current), [])
  useEffect(() => {
    listPersonas()
      .then((p) => setPersonas(p ?? []))
      .catch(() => {})
  }, [])

  const loadBlock = useCallback(() => {
    getScheduleSettings()
      .then((s) => setBlock(s.block))
      .catch(() => {}) // the banner is a hint; the calendar shows load errors itself
  }, [])
  useEffect(() => {
    loadBlock()
    const t = setInterval(loadBlock, 60_000)
    return () => clearInterval(t)
  }, [loadBlock])

  const loadRef = useRef(load)
  loadRef.current = load
  // Calendar states change with the date (scheduled -> waiting), without an event.
  useEffect(() => {
    const t = setInterval(() => loadRef.current(), 60_000)
    return () => clearInterval(t)
  }, [])
  useEvents((m) => {
    if (m.type === "plan") loadBlock()
    if (m.type !== "plan" && m.type !== "task" && m.type !== "production") return
    clearTimeout(timer.current)
    timer.current = setTimeout(() => loadRef.current(), 500)
  }, load)

  const shift = (delta: number) => {
    const d = new Date(year, month0 + delta, 1)
    setYear(d.getFullYear())
    setMonth0(d.getMonth())
  }
  const goToday = () => {
    const d = new Date()
    setYear(d.getFullYear())
    setMonth0(d.getMonth())
  }
  const viewJob = useCallback((jobId: string) => {
    setPlansOpen(false)
    setSelected(null)
    setFocusId(jobId)
  }, [])
  const focusDone = useCallback(() => setFocusId(""), [])

  const empty = items.length === 0 && plans.length === 0 && !error
  return (
    <div data-ui className="mx-auto max-w-6xl">
      <PageHeader
        className="flex-col items-stretch"
        title="Content Planner"
        description="A content calendar for each persona, drafted by agents and open to your edits."
        actions={
          <div className="flex w-full flex-wrap items-center gap-2">
            <Button variant="outline" size="icon" onClick={() => shift(-1)} aria-label="Previous month">
              <ChevronLeftIcon />
            </Button>
            <span className="min-w-32 text-center text-sm font-medium" aria-live="polite">
              {MONTH_NAMES[month0]} {year}
            </span>
            <Button variant="outline" size="icon" onClick={() => shift(1)} aria-label="Next month">
              <ChevronRightIcon />
            </Button>
            <Button variant="outline" onClick={goToday}>
              Today
            </Button>
            <Select value={personaId} onValueChange={setPersonaId}>
              <SelectTrigger className="w-44" aria-label="Filter by persona">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>All personas</SelectItem>
                {personas.map((p) => (
                  <SelectItem key={p.id} value={p.id}>
                    {p.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Button variant="outline" onClick={() => setPlansOpen(true)}>
              Plans
            </Button>
            <Button onClick={() => setNewOpen(true)}>
              <PlusIcon />
              New plan
            </Button>
          </div>
        }
      />
      <JobStrip kind="plan" label="Content Planner jobs" focusId={focusId} onFocusDone={focusDone} />
      {error && (
        <Alert variant="destructive" className="mb-4">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      {block && (
        <Alert variant="destructive" className="mb-4">
          <AlertDescription>
            {block}
            {setupTarget && (
              <>
                {" "}
                <Button variant="link" className="h-auto p-0 text-destructive underline" onClick={() => navigate({ page: setupTarget.page })}>
                  Open the {setupTarget.label} page
                </Button>
              </>
            )}
          </AlertDescription>
        </Alert>
      )}
      {empty && (
        <EmptyState
          icon={CalendarIcon}
          title="No plans yet"
          description="Create a new plan and an agent will fill the calendar with content ideas by date."
          action={
            <Button onClick={() => setNewOpen(true)}>
              <PlusIcon />
              New plan
            </Button>
          }
        />
      )}
      <div className="overflow-hidden rounded-lg border" role="grid" aria-label={`Calendar for ${MONTH_NAMES[month0]} ${year}`}>
        <div className="grid grid-cols-7 border-b bg-muted/30 text-center text-xs font-medium text-muted-foreground" role="row">
          {DAY_NAMES.map((n) => (
            <div key={n} className="py-1.5" role="columnheader">
              {n}
            </div>
          ))}
        </div>
        {grid.map((week) => {
          const ribbons = plans
            .filter((p) => personaId === ALL || p.personaId === personaId)
            .map((p) => ({ plan: p, span: ribbonDays(p, week) }))
            .filter((r) => r.span && (r.plan.status !== "siap" || r.plan.rebuilding))
          return (
            <div key={week[0]} className="border-b last:border-b-0">
              {ribbons.map(({ plan, span }) => {
                const label = plan.status === "gagal" ? "Drafting failed" : plan.status === "menyusun" ? "Drafting…" : plan.personaName
                const compact = span!.from === span!.to
                const canView = plan.status !== "siap" && !!plan.jobId
                const canDelete = plan.status === "gagal"
                return (
                  <div key={plan.id} className="grid grid-cols-7 gap-px px-px pt-px">
                    <div
                      style={{ gridColumn: `${span!.from + 1} / ${span!.to + 2}` }}
                      title={compact ? (plan.rebuilding && plan.status !== "menyusun" ? `${label} (being redrafted)` : label) : undefined}
                      className={cn(
                        "flex min-w-0 items-center rounded px-2 py-0.5 text-xs",
                        compact ? "justify-center gap-1" : "gap-2",
                        plan.status === "gagal"
                          ? "bg-red-500/15 text-red-300"
                          : plan.status === "menyusun"
                            ? "bg-blue-500/15 text-blue-300"
                            : "bg-muted text-muted-foreground",
                      )}
                    >
                      {compact ? (
                        <span aria-hidden className="size-2 shrink-0 rounded-full bg-current" />
                      ) : (
                        <span className="truncate" title={label}>
                          {label}
                        </span>
                      )}
                      {plan.rebuilding && plan.status !== "menyusun" && !compact && (
                        <Badge variant="outline" className="h-4 px-1 text-[10px]">
                          being redrafted
                        </Badge>
                      )}
                      {canView &&
                        (compact ? (
                          <Button variant="ghost" size="icon" className="size-4 shrink-0" title="View job" aria-label="View job" onClick={() => viewJob(plan.jobId)}>
                            <ExternalLinkIcon className="size-3" />
                          </Button>
                        ) : (
                          <Button variant="link" size="sm" className="h-auto shrink-0 p-0 text-xs" onClick={() => viewJob(plan.jobId)}>
                            View job
                          </Button>
                        ))}
                      {canDelete &&
                        (compact ? (
                          <Button variant="ghost" size="icon" className="size-4 shrink-0 text-red-300" title="Delete" aria-label="Delete" onClick={() => setFailedDelete(plan)}>
                            <TrashIcon className="size-3" />
                          </Button>
                        ) : (
                          <Button variant="link" size="sm" className="h-auto shrink-0 p-0 text-xs text-red-300" onClick={() => setFailedDelete(plan)}>
                            Delete
                          </Button>
                        ))}
                    </div>
                  </div>
                )
              })}
              <div className="grid grid-cols-7" role="row">
                {week.map((date) => {
                  const list = byDate.get(date) ?? []
                  const { shown, more } = splitCards(list)
                  const inside = inMonth(date, year, month0)
                  return (
                    <div
                      key={date}
                      role="gridcell"
                      className={cn("min-h-28 min-w-0 border-l p-1 first:border-l-0", date === today && "bg-primary/5")}
                    >
                      <div
                        className={cn(
                          "mb-1 flex size-5 items-center justify-center rounded-full text-xs",
                          !inside && "text-muted-foreground/50",
                          date === today && "bg-primary font-semibold text-primary-foreground",
                        )}
                        aria-current={date === today ? "date" : undefined}
                      >
                        {Number(date.slice(8))}
                      </div>
                      <div className="grid gap-1">
                        {shown.map((it) => (
                          <Card key={it.id} item={it} onOpen={setSelected} />
                        ))}
                        {more > 0 && (
                          <Popover open={popover === date} onOpenChange={(o) => setPopover(o ? date : "")}>
                            <PopoverTrigger asChild>
                              <Button variant="ghost" size="sm" className="h-5 justify-start px-1.5 text-xs text-muted-foreground">
                                +{more} more
                              </Button>
                            </PopoverTrigger>
                            <PopoverContent className="grid w-64 gap-1 p-2">
                              <div className="px-1 pb-1 text-xs font-medium text-muted-foreground">{formatDateLong(date)}</div>
                              {list.map((it) => (
                                <Card
                                  key={it.id}
                                  item={it}
                                  onOpen={(i) => {
                                    setPopover("")
                                    setSelected(i)
                                  }}
                                />
                              ))}
                            </PopoverContent>
                          </Popover>
                        )}
                      </div>
                    </div>
                  )
                })}
              </div>
            </div>
          )
        })}
      </div>
      <ItemSheet item={selected} onClose={() => setSelected(null)} onChanged={load} onViewJob={viewJob} />
      <PlansSheet open={plansOpen} onOpenChange={setPlansOpen} version={plansVersion} onChanged={load} onViewJob={viewJob} />
      <NewPlanDialog open={newOpen} onOpenChange={setNewOpen} onCreated={load} />
      <ConfirmDialog
        open={!!failedDelete}
        onOpenChange={(o) => !o && setFailedDelete(null)}
        title="Delete the failed plan?"
        description="This plan will be removed from the calendar."
        confirmLabel="Delete"
        destructive
        onConfirm={async () => {
          if (!failedDelete) return
          try {
            await deletePlan(failedDelete.id)
          } catch (e) {
            toast.error((e as Error).message)
            throw e
          }
          toast.success("Plan deleted")
          load()
        }}
      />
    </div>
  )
}
