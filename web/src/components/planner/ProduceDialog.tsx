import { useState } from "react"
import { toast } from "sonner"
import { produceItem, type PlanItem } from "../../api"
import { RoleSelects, useTitleVideoRoles } from "./RolePicker"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"

/** "Make video": pick a profile per role of the title-to-video team, then start the production for this calendar item. */
export default function ProduceDialog({
  item,
  open,
  onOpenChange,
  onDone,
}: {
  item: PlanItem
  open: boolean
  onOpenChange: (v: boolean) => void
  onDone: () => void
}) {
  const { team, roleInfos, profiles, roles, setRoles } = useTitleVideoRoles(open, item.planId)
  const [busy, setBusy] = useState(false)

  const roleIds = Object.keys(roles)
  const disabled = busy || !team || roleIds.length === 0 || roleIds.some((r) => !roles[r])

  async function submit() {
    setBusy(true)
    try {
      await produceItem(item.id, roles)
      toast.success(`Production started: ${item.title}`)
      onDone()
      onOpenChange(false)
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(o) => !busy && onOpenChange(o)}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Make video</DialogTitle>
          <DialogDescription>{item.title}</DialogDescription>
        </DialogHeader>
        <div className="grid gap-4">
          <RoleSelects roles={roles} roleInfos={roleInfos} profiles={profiles} onChange={(r, v) => setRoles((cur) => ({ ...cur, [r]: v }))} />
        </div>
        <DialogFooter>
          <Button variant="outline" disabled={busy} onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button disabled={disabled} onClick={submit}>
            {busy ? "Starting..." : "Make video"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
