import { useEffect, useState } from "react"
import { toast } from "sonner"
import {
  deletePlanItem,
  listCopywritings,
  listVisualStyles,
  retrySchedule,
  updatePlanItem,
  type Copywriting,
  type PlanItem,
  type VisualStyle,
} from "../../api"
import { formatDateLong } from "../../calendar"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { scheduleLine } from "../../schedule"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Textarea } from "@/components/ui/textarea"
import { isInsideTerminal } from "../../sheetGuards"
import { itemSheetNotes } from "../../itemSheetNotes"
import { navigate } from "../../router"
import ProduceDialog from "./ProduceDialog"

export const ITEM_STATUS_LABEL: Record<PlanItem["status"], string> = {
  direncanakan: "Planned",
  diproduksi: "In production",
  selesai: "Done",
}

interface Option {
  id: string
  name: string
}

function RefSelect({
  id,
  label,
  value,
  name,
  missing,
  options,
  disabled,
  onChange,
}: {
  id: string
  label: string
  value: string
  name: string
  missing: boolean
  options: Option[]
  disabled: boolean
  onChange: (v: string) => void
}) {
  const listed = options.some((o) => o.id === value)
  return (
    <div className="grid gap-2">
      <Label htmlFor={id}>{label}</Label>
      <Select value={value} onValueChange={onChange} disabled={disabled}>
        <SelectTrigger id={id} className="w-full" aria-label={label}>
          <SelectValue placeholder="Choose" />
        </SelectTrigger>
        <SelectContent>
          {!listed && value && (
            <SelectItem value={value}>
              {name || "?"}
              {missing ? " (deleted)" : ""}
            </SelectItem>
          )}
          {options.map((o) => (
            <SelectItem key={o.id} value={o.id}>
              {o.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  )
}

function Body({
  item,
  onClose,
  onChanged,
  onViewJob,
}: {
  item: PlanItem
  onClose: () => void
  onChanged: () => void
  onViewJob: (jobId: string) => void
}) {
  const [cur, setCur] = useState(item)
  const [title, setTitle] = useState(item.title)
  const [goal, setGoal] = useState(item.goal)
  const [copies, setCopies] = useState<Copywriting[]>([])
  const [styles, setStyles] = useState<VisualStyle[]>([])
  const [saving, setSaving] = useState(false)
  const [confirm, setConfirm] = useState(false)
  const [producing, setProducing] = useState(false)
  const planned = cur.status === "direncanakan"
  const failed = cur.status === "diproduksi" && cur.canReproduce
  const notes = itemSheetNotes(cur)
  const sched = scheduleLine(cur)

  useEffect(() => {
    let live = true
    Promise.all([listCopywritings(), listVisualStyles()])
      .then(([c, v]) => {
        if (!live) return
        setCopies(c ?? [])
        setStyles(v ?? [])
      })
      .catch((e) => live && toast.error((e as Error).message))
    return () => {
      live = false
    }
  }, [])

  async function save(patch: Parameters<typeof updatePlanItem>[1], ok: string) {
    setSaving(true)
    try {
      const next = await updatePlanItem(item.id, patch)
      setCur(next)
      setTitle(next.title)
      setGoal(next.goal)
      toast.success(ok)
      onChanged()
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setSaving(false)
    }
  }

  async function retry() {
    setSaving(true)
    try {
      setCur(await retrySchedule(item.id))
      onChanged()
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      <SheetHeader className="gap-1 border-b p-4 pr-12">
        <SheetTitle className="truncate text-lg">{cur.title}</SheetTitle>
        <SheetDescription>{formatDateLong(cur.date)}</SheetDescription>
      </SheetHeader>
      <div className="grid min-h-0 flex-1 content-start gap-4 overflow-y-auto p-4">
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant="outline">{ITEM_STATUS_LABEL[cur.status]}</Badge>
          {cur.jobId && (
            <Button variant="link" className="h-auto p-0" onClick={() => onViewJob(cur.jobId)}>
              View job
            </Button>
          )}
          {notes.showProductionLink && (
            <Button variant="link" className="h-auto p-0" onClick={() => navigate({ page: "board", id: cur.productionId })}>
              View production
            </Button>
          )}
        </div>
        {sched && sched.tone !== "error" && (
          <p className={sched.tone === "warn" ? "text-sm text-amber-400" : "text-sm text-muted-foreground"}>{sched.text}</p>
        )}
        {sched?.tone === "error" && (
          <Alert variant="destructive">
            <AlertDescription className="grid gap-2">
              <span>{sched.text}</span>
              {cur.scheduleErrorStored && (
                <Button variant="outline" size="sm" className="justify-self-start" disabled={saving} onClick={retry}>
                  Try again
                </Button>
              )}
            </AlertDescription>
          </Alert>
        )}
        <div className="grid gap-2">
          <Label htmlFor="pi-title">Title</Label>
          <Input id="pi-title" disabled={!planned} value={title} onChange={(e) => setTitle(e.target.value)} />
        </div>
        <div className="grid gap-2">
          <Label htmlFor="pi-goal">Goal</Label>
          <Textarea id="pi-goal" disabled={!planned} value={goal} onChange={(e) => setGoal(e.target.value)} rows={4} />
        </div>
        {notes.lockedNote && <p className="text-sm text-muted-foreground">{notes.lockedNote}</p>}
        <div className="flex justify-end">
          <Button disabled={!planned || saving || !title.trim() || (title === cur.title && goal === cur.goal)} onClick={() => save({ title: title.trim(), goal }, "Saved")}>
            {saving ? "Saving..." : "Save"}
          </Button>
        </div>
        <p className="text-sm">
          <span className="text-muted-foreground">Persona: </span>
          {cur.personaName || "-"}
          {cur.personaMissing ? " (deleted)" : ""}
        </p>
        <RefSelect
          id="pi-copy"
          label="Copywriting"
          value={cur.copywritingId}
          name={cur.copywritingName}
          missing={cur.copywritingMissing}
          options={copies}
          disabled={!planned || saving}
          onChange={(v) => save({ copywritingId: v }, "Copywriting changed")}
        />
        <RefSelect
          id="pi-visual"
          label="Visual style"
          value={cur.visualStyleId}
          name={cur.visualStyleName}
          missing={cur.visualStyleMissing}
          options={styles}
          disabled={!planned || saving}
          onChange={(v) => save({ visualStyleId: v }, "Visual style changed")}
        />
        {notes.failedNote && <p className="text-sm text-muted-foreground">{notes.failedNote}</p>}
        <div className="flex justify-start gap-2">
          <Button disabled={!planned && !failed} onClick={() => setProducing(true)}>
            {failed ? "Make the video again" : "Make video"}
          </Button>
          <Button variant="destructive" disabled={!planned} onClick={() => setConfirm(true)}>
            Delete
          </Button>
        </div>
      </div>
      <ProduceDialog
        item={cur}
        open={producing}
        onOpenChange={setProducing}
        onDone={() => {
          // Server sets the item to diproduksi (in production): reload so the card and this sheet show it.
          onChanged()
          onClose()
        }}
      />
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title="Delete this item?"
        description={`"${cur.title}" will be removed from the calendar.`}
        confirmLabel="Delete"
        destructive
        onConfirm={async () => {
          try {
            await deletePlanItem(item.id)
          } catch (e) {
            toast.error((e as Error).message)
            throw e
          }
          toast.success("Item deleted")
          onChanged()
          onClose()
        }}
      />
    </>
  )
}

/** Side sheet to edit one calendar item. */
export default function ItemSheet({
  item,
  onClose,
  onChanged,
  onViewJob,
}: {
  item: PlanItem | null
  onClose: () => void
  onChanged: () => void
  onViewJob: (jobId: string) => void
}) {
  return (
    <Sheet open={!!item} onOpenChange={(o) => !o && onClose()}>
      <SheetContent
        data-ui
        className="w-full gap-0 p-0 sm:max-w-lg"
        onEscapeKeyDown={(e) => {
          if (isInsideTerminal(e.target)) e.preventDefault()
        }}
      >
        {item && <Body key={item.id} item={item} onClose={onClose} onChanged={onChanged} onViewJob={onViewJob} />}
      </SheetContent>
    </Sheet>
  )
}
