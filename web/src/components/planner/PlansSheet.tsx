import { useCallback, useEffect, useState } from "react"
import { toast } from "sonner"
import { deletePlan, getScheduleSettings, listPlans, saveScheduleSettings, updatePlanSchedule, type Plan } from "../../api"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Skeleton } from "@/components/ui/skeleton"
import { Switch } from "@/components/ui/switch"
import { formatDateLong } from "../../calendar"
import { plural } from "@/lib/plural"
import { isInsideTerminal } from "../../sheetGuards"
import { RoleSelects, useTitleVideoRoles } from "./RolePicker"

export const PLAN_STATUS: Record<Plan["status"], { label: string; cls: string }> = {
  menyusun: { label: "Drafting", cls: "border-blue-500/30 bg-blue-500/10 text-blue-300" },
  siap: { label: "Ready", cls: "border-emerald-500/30 bg-emerald-500/10 text-emerald-300" },
  gagal: { label: "Failed", cls: "border-red-500/30 bg-red-500/10 text-red-300" },
}

type ProfileEdit = { plan: Plan; enable: boolean }

/** Picks the profile per role of a plan, prefilled from its stored roles; `enable` also switches the schedule on. */
function EnableDialog({ edit, onClose, onSaved }: { edit: ProfileEdit | null; onClose: () => void; onSaved: () => void }) {
  const plan = edit?.plan ?? null
  const enable = !!edit?.enable
  const { team, roleInfos, profiles, roles, setRoles } = useTitleVideoRoles(!!plan, plan?.id)
  const [busy, setBusy] = useState(false)
  const disabled = busy || !team || Object.keys(roles).length === 0 || Object.values(roles).some((v) => !v)
  return (
    <Dialog open={!!plan} onOpenChange={(o) => !busy && !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{enable ? "Turn on auto schedule" : "Change profiles"}</DialogTitle>
          <DialogDescription>Choose an agent profile for each role the scheduled production uses.</DialogDescription>
        </DialogHeader>
        <div className="grid gap-4">
          <RoleSelects roles={roles} roleInfos={roleInfos} profiles={profiles} onChange={(r, v) => setRoles((cur) => ({ ...cur, [r]: v }))} />
        </div>
        <DialogFooter>
          <Button variant="outline" disabled={busy} onClick={onClose}>
            Cancel
          </Button>
          <Button
            disabled={disabled}
            onClick={async () => {
              if (!plan) return
              setBusy(true)
              try {
                await updatePlanSchedule(plan.id, enable ? { autoEnabled: true, roles } : { roles })
                onSaved()
                onClose()
              } catch (e) {
                toast.error((e as Error).message)
              } finally {
                setBusy(false)
              }
            }}
          >
            {busy ? "Saving..." : enable ? "Turn on" : "Save"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

/** Side sheet listing every plan, newest first. */
export default function PlansSheet({
  open,
  onOpenChange,
  version,
  onChanged,
  onViewJob,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** Bumped by the page when plans may have changed. */
  version: number
  onChanged: () => void
  onViewJob: (jobId: string) => void
}) {
  const [plans, setPlans] = useState<Plan[] | null>(null)
  const [error, setError] = useState("")
  const [target, setTarget] = useState<Plan | null>(null)
  const [enabling, setEnabling] = useState<ProfileEdit | null>(null)
  const [parallel, setParallel] = useState(1)
  const [parallelText, setParallelText] = useState("1")

  const load = useCallback(() => {
    listPlans()
      .then((p) => {
        setPlans(p ?? [])
        setError("")
      })
      .catch((e) => setError((e as Error).message))
  }, [])

  useEffect(() => {
    if (open) load()
  }, [open, version, load])
  useEffect(() => {
    if (!open) return
    getScheduleSettings()
      .then((s) => {
        setParallel(s.parallel)
        setParallelText(String(s.parallel))
      })
      .catch((e) => toast.error((e as Error).message))
  }, [open])

  async function toggle(p: Plan, on: boolean) {
    if (on && Object.keys(p.roles ?? {}).length === 0) {
      setEnabling({ plan: p, enable: true })
      return
    }
    try {
      await updatePlanSchedule(p.id, { autoEnabled: on })
      load()
      onChanged()
    } catch (e) {
      toast.error((e as Error).message)
    }
  }

  async function commitParallel() {
    const t = parallelText.trim()
    if (t === "" || !Number.isFinite(Number(t))) {
      setParallelText(String(parallel))
      return
    }
    const n = Math.min(5, Math.max(1, Math.floor(Number(t))))
    if (n === parallel) {
      setParallelText(String(n))
      return
    }
    try {
      const saved = (await saveScheduleSettings(n)).parallel
      setParallel(saved)
      setParallelText(String(saved))
      onChanged()
    } catch (e) {
      toast.error((e as Error).message)
      setParallelText(String(parallel))
    }
  }

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        data-ui
        className="w-full gap-0 p-0 sm:max-w-lg"
        onEscapeKeyDown={(e) => {
          if (isInsideTerminal(e.target)) e.preventDefault()
        }}
      >
        <SheetHeader className="gap-1 border-b p-4 pr-12">
          <SheetTitle className="text-lg">Plans</SheetTitle>
          <SheetDescription>All content plans, newest first.</SheetDescription>
        </SheetHeader>
        <div className="grid min-h-0 flex-1 content-start gap-2 overflow-y-auto p-4">
          <div className="flex items-center justify-between gap-3 rounded-lg border p-3">
            <Label htmlFor="plans-parallel">Scheduled productions at the same time</Label>
            <Input id="plans-parallel" type="number" min={1} max={5} className="w-20" value={parallelText}
              onChange={(e) => setParallelText(e.target.value)}
              onBlur={commitParallel}
              onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
            />
          </div>
          {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
          {!plans && !error && <Skeleton className="h-20 w-full" />}
          {plans && plans.length === 0 && <p className="text-sm text-muted-foreground">No plans yet.</p>}
          {plans?.map((p) => (
            <div key={p.id} className="grid gap-2 rounded-lg border p-3">
              <div className="flex items-center justify-between gap-2">
                <span className="min-w-0 truncate font-medium">
                  {p.personaName || "-"}
                  {p.personaMissing ? " (deleted)" : ""}
                </span>
                <Badge variant="outline" className={PLAN_STATUS[p.status].cls}>
                  {PLAN_STATUS[p.status].label}
                </Badge>
              </div>
              <div className="text-sm text-muted-foreground">
                {formatDateLong(p.startDate)} – {formatDateLong(p.endDate)} · {plural(p.itemCount, "item")}
                {p.rebuilding ? " · being redrafted" : ""}
              </div>
              <div className="flex items-center gap-2">
                <Switch id={`auto-${p.id}`} checked={p.autoEnabled} onCheckedChange={(on) => toggle(p, on)} />
                <Label htmlFor={`auto-${p.id}`} className="text-sm">
                  Auto schedule
                </Label>
              </div>
              {p.scheduleBlock && <p className="text-sm text-destructive">{p.scheduleBlock}</p>}
              <div className="flex justify-end gap-2">
                {p.jobId && (
                  <Button variant="outline" size="sm" onClick={() => onViewJob(p.jobId)}>
                    View job
                  </Button>
                )}
                <Button variant="outline" size="sm" onClick={() => setEnabling({ plan: p, enable: false })}>
                  Change profiles
                </Button>
                <Button variant="destructive" size="sm" onClick={() => setTarget(p)}>
                  Delete
                </Button>
              </div>
            </div>
          ))}
        </div>
        <EnableDialog edit={enabling} onClose={() => setEnabling(null)} onSaved={() => { load(); onChanged() }} />
        <ConfirmDialog
          open={!!target}
          onOpenChange={(o) => !o && setTarget(null)}
          title="Delete this plan?"
          description={`The plan for ${target ? formatDateLong(target.startDate) : ""} – ${target ? formatDateLong(target.endDate) : ""} and all its items will be deleted, including items not yet produced and items whose production failed. Productions already made are kept.${target?.status === "menyusun" ? " The running job will be stopped." : ""}`}
          confirmLabel="Delete"
          destructive
          onConfirm={async () => {
            if (!target) return
            try {
              await deletePlan(target.id)
            } catch (e) {
              toast.error((e as Error).message)
              throw e
            }
            toast.success("Plan deleted")
            load()
            onChanged()
          }}
        />
      </SheetContent>
    </Sheet>
  )
}
