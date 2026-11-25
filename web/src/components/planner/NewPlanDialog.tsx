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
          <SelectValue placeholder={`Pilih ${label.toLowerCase()}`} />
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

/** Form "Rencana baru": the Content Planner agent drafts the calendar from a persona, a copywriting and a visual style. */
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
      toast.success("Content Planner mulai menyusun rencana")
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
          <DialogTitle>Rencana baru</DialogTitle>
          <DialogDescription>Agent menyusun judul dan tujuan konten per tanggal dari persona, copywriting, dan gaya visual yang dipilih.</DialogDescription>
        </DialogHeader>
        <div className="grid gap-4">
          <Pick
            id="plan-persona"
            label="Persona"
            value={personaId}
            onChange={setPersonaId}
            options={personas}
            empty="Belum ada persona — buat di halaman Persona."
          />
          <Pick
            id="plan-copy"
            label="Copywriting"
            value={copywritingId}
            onChange={setCopywritingId}
            options={copies}
            empty="Belum ada copywriting — tambahkan di Master Data › Copywriting."
          />
          <Pick
            id="plan-visual"
            label="Gaya visual"
            value={visualStyleId}
            onChange={setVisualStyleId}
            options={styles}
            empty="Belum ada gaya visual — tambahkan di Master Data › Visual."
          />
          <div className="grid grid-cols-3 gap-3">
            <div className="grid gap-2">
              <Label htmlFor="plan-start">Mulai tanggal</Label>
              <Input id="plan-start" type="date" value={startDate} onChange={(e) => setStartDate(e.target.value)} />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="plan-days">Jumlah hari</Label>
              <Input id="plan-days" type="number" min={1} max={31} value={days} onChange={(e) => setDays(Math.min(31, num(e.target.value, 1)))} />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="plan-per">Per hari</Label>
              <Input id="plan-per" type="number" min={1} max={5} value={perDay} onChange={(e) => setPerDay(Math.min(5, num(e.target.value, 1)))} />
            </div>
          </div>
          <div className="grid gap-2">
            <Label id="plan-mode-label">Kapan konten dibuat</Label>
            <div role="radiogroup" aria-labelledby="plan-mode-label" className="flex flex-wrap items-center gap-2">
              <Button type="button" role="radio" aria-checked={mode === "now"} variant={mode === "now" ? "default" : "outline"} onClick={() => setMode("now")}>
                Saat itu juga
              </Button>
              <Button
                type="button"
                role="radio"
                aria-checked={mode === "before"}
                variant={mode === "before" ? "default" : "outline"}
                onClick={() => setMode("before")}
              >
                <span>X hari sebelum tanggalnya</span>
              </Button>
              {mode === "before" && (
                <Input
                  type="number"
                  min={1}
                  max={30}
                  value={daysBefore}
                  onChange={(e) => setDaysBefore(Math.min(30, num(e.target.value, 1)))}
                  aria-label="Jumlah hari sebelum tanggalnya"
                  className="w-20"
                />
              )}
            </div>
          </div>
          <div className="grid gap-2">
            <Label htmlFor="plan-direction">Arahan (opsional)</Label>
            <Textarea id="plan-direction" value={direction} onChange={(e) => setDirection(e.target.value)} rows={3} />
          </div>
          <div className="grid gap-2">
            <Label htmlFor="plan-profile">Profil agent</Label>
            <Select value={profileId} onValueChange={setProfileId}>
              <SelectTrigger id="plan-profile" className="w-full" aria-label="Profil agent">
                <SelectValue placeholder="Pilih profil" />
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
            <Label htmlFor="plan-auto">Jadwal otomatis</Label>
          </div>
          <p className="-mt-2 text-sm text-muted-foreground">Konten yang sudah waktunya dibuat otomatis jadi video, lalu menunggu persetujuan akhirmu. Pilih profil agent untuk tiap peran:</p>
          <RoleSelects roles={roles} roleInfos={roleInfos} profiles={roleProfiles} onChange={(r, v) => setRoles((cur) => ({ ...cur, [r]: v }))} />
        </div>
        <DialogFooter>
          <Button variant="outline" disabled={busy} onClick={() => onOpenChange(false)}>
            Batal
          </Button>
          <Button disabled={disabled} onClick={submit}>
            {busy ? "Memulai..." : "Mulai menyusun"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
