import { useEffect, useState } from "react"
import { toast } from "sonner"
import {
  createPlan,
  listCopywritings,
  listPersonas,
  listProfiles,
  listRoles,
  listVisualStyles,
  type Copywriting,
  type Persona,
  type Profile,
  type VisualStyle,
} from "../../api"
import { todayISO } from "../../calendar"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Textarea } from "@/components/ui/textarea"
import { RoleSelects, useTitleVideoRoles } from "./RolePicker"

interface Option {
  id: string
  name: string
}

export function Pick({
  id,
  label,
  value,
  onChange,
  options,
  empty,
}: {
  id: string
  label: string
  value: string
  onChange: (v: string) => void
  options: Option[]
  empty: string
}) {
  return (
    <div className="grid gap-2">
      <Label htmlFor={id}>{label}</Label>
      <Select value={value} onValueChange={onChange} disabled={options.length === 0}>
        <SelectTrigger id={id} className="w-full" aria-label={label}>
          <SelectValue placeholder={`Choose ${label.toLowerCase()}`} />
        </SelectTrigger>
        <SelectContent>
          {options.map((o) => (
            <SelectItem key={o.id} value={o.id}>
              {o.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {options.length === 0 && <p className="text-sm text-muted-foreground">{empty}</p>}
    </div>
  )
}

/** "New plan" form: the Content Planner agent drafts the calendar from a persona, a copywriting and a visual style. */
export default function NewPlanDialog({
  open,
  onOpenChange,
  onCreated,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onCreated: () => void
}) {
  const [personas, setPersonas] = useState<Persona[]>([])
  const [copies, setCopies] = useState<Copywriting[]>([])
  const [styles, setStyles] = useState<VisualStyle[]>([])
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [personaId, setPersonaId] = useState("")
  const [copywritingId, setCopywritingId] = useState("")
  const [visualStyleId, setVisualStyleId] = useState("")
  const [profileId, setProfileId] = useState("")
  const [startDate, setStartDate] = useState(() => todayISO())
  const [days, setDays] = useState(7)
  const [perDay, setPerDay] = useState(1)
  const [mode, setMode] = useState<"now" | "before">("now")
  const [daysBefore, setDaysBefore] = useState(1)
  const [direction, setDirection] = useState("")
  const [busy, setBusy] = useState(false)
  const [auto, setAuto] = useState(true)
  const { roleInfos, profiles: roleProfiles, roles, setRoles } = useTitleVideoRoles(open)

  useEffect(() => {
    if (!open) return
    setStartDate(todayISO())
    let live = true
    Promise.all([listPersonas(), listCopywritings(), listVisualStyles(), listProfiles(), listRoles()])
      .then(([pe, cw, vs, pr, roles]) => {
        if (!live) return
        const p = pe ?? []
        const c = cw ?? []
        const v = vs ?? []
        const prof = pr ?? []
        const def = (roles ?? []).find((r) => r.id === "content-planner")?.defaultProfileId ?? ""
        setPersonas(p)
        setCopies(c)
        setStyles(v)
        setProfiles(prof)
        setPersonaId((cur) => (p.some((x) => x.id === cur) ? cur : (p[0]?.id ?? "")))
        setCopywritingId((cur) => (c.some((x) => x.id === cur) ? cur : (c[0]?.id ?? "")))
        setVisualStyleId((cur) => (v.some((x) => x.id === cur) ? cur : (v[0]?.id ?? "")))
        setProfileId((cur) => (prof.some((x) => x.id === cur) ? cur : prof.some((x) => x.id === def) ? def : (prof[0]?.id ?? "")))
      })
      .catch((e) => live && toast.error((e as Error).message))
    return () => {
      live = false
    }
  }, [open])

  const disabled =
    busy || !personaId || !copywritingId || !visualStyleId || !profileId || !startDate || days < 1 || days > 31 || perDay < 1 || perDay > 5 || (auto && Object.values(roles).some((v) => !v)) || (mode === "before" && (daysBefore < 1 || daysBefore > 30))

  async function submit() {
    setBusy(true)
    try {
      await createPlan({
        personaId,
        copywritingId,
        visualStyleId,
        startDate,
        days,
        perDay,
        generateMode: mode,
        generateDaysBefore: mode === "before" ? daysBefore : 0,
        direction: direction.trim(),
        profileId,
        autoEnabled: auto,
        roles: Object.fromEntries(Object.entries(roles).filter(([, v]) => v)),
      })
      toast.success("Content Planner started drafting the plan")
      onCreated()
      onOpenChange(false)
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const num = (v: string, min: number) => Math.max(min, Math.floor(Number(v)) || min)
  return (
    <Dialog open={open} onOpenChange={(o) => !busy && onOpenChange(o)}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>New plan</DialogTitle>
          <DialogDescription>An agent drafts content titles and goals for each date from the persona, copywriting, and visual style you pick.</DialogDescription>
        </DialogHeader>
        <div className="grid gap-4">
          <Pick
            id="plan-persona"
            label="Persona"
            value={personaId}
            onChange={setPersonaId}
            options={personas}
            empty="No personas yet. Create one on the Personas page."
          />
          <Pick
            id="plan-copy"
            label="Copywriting"
            value={copywritingId}
            onChange={setCopywritingId}
            options={copies}
            empty="No copywriting yet. Add one in Master Data › Copywriting."
          />
          <Pick
            id="plan-visual"
            label="Visual style"
            value={visualStyleId}
            onChange={setVisualStyleId}
            options={styles}
            empty="No visual styles yet. Add one in Master Data › Visual."
          />
          <div className="grid grid-cols-3 gap-3">
            <div className="grid gap-2">
              <Label htmlFor="plan-start">Start date</Label>
              <Input id="plan-start" type="date" value={startDate} onChange={(e) => setStartDate(e.target.value)} />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="plan-days">Number of days</Label>
              <Input id="plan-days" type="number" min={1} max={31} value={days} onChange={(e) => setDays(Math.min(31, num(e.target.value, 1)))} />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="plan-per">Per day</Label>
              <Input id="plan-per" type="number" min={1} max={5} value={perDay} onChange={(e) => setPerDay(Math.min(5, num(e.target.value, 1)))} />
            </div>
          </div>
          <div className="grid gap-2">
            <Label id="plan-mode-label">When to make the content</Label>
            <div role="radiogroup" aria-labelledby="plan-mode-label" className="flex flex-wrap items-center gap-2">
              <Button type="button" role="radio" aria-checked={mode === "now"} variant={mode === "now" ? "default" : "outline"} onClick={() => setMode("now")}>
                Right away
              </Button>
              <Button
                type="button"
                role="radio"
                aria-checked={mode === "before"}
                variant={mode === "before" ? "default" : "outline"}
                onClick={() => setMode("before")}
              >
                <span>X days before its date</span>
              </Button>
              {mode === "before" && (
                <Input
                  type="number"
                  min={1}
                  max={30}
                  value={daysBefore}
                  onChange={(e) => setDaysBefore(Math.min(30, num(e.target.value, 1)))}
                  aria-label="Number of days before its date"
                  className="w-20"
                />
              )}
            </div>
          </div>
          <div className="grid gap-2">
            <Label htmlFor="plan-direction">Direction (optional)</Label>
            <Textarea id="plan-direction" value={direction} onChange={(e) => setDirection(e.target.value)} rows={3} />
          </div>
          <div className="grid gap-2">
            <Label htmlFor="plan-profile">Agent profile</Label>
            <Select value={profileId} onValueChange={setProfileId}>
              <SelectTrigger id="plan-profile" className="w-full" aria-label="Agent profile">
                <SelectValue placeholder="Choose a profile" />
              </SelectTrigger>
              <SelectContent>
                {profiles.map((p) => (
                  <SelectItem key={p.id} value={p.id}>
                    {p.name} ({p.model || "default"})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="flex items-center gap-2">
            <Checkbox id="plan-auto" checked={auto} onCheckedChange={(c) => setAuto(c === true)} />
            <Label htmlFor="plan-auto">Auto schedule</Label>
          </div>
          <p className="-mt-2 text-sm text-muted-foreground">Content that is due is turned into a video automatically, then waits for your final approval. Choose an agent profile for each role:</p>
          <RoleSelects roles={roles} roleInfos={roleInfos} profiles={roleProfiles} onChange={(r, v) => setRoles((cur) => ({ ...cur, [r]: v }))} />
        </div>
        <DialogFooter>
          <Button variant="outline" disabled={busy} onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button disabled={disabled} onClick={submit}>
            {busy ? "Starting..." : "Start drafting"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
