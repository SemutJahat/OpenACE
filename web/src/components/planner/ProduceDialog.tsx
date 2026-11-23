import { useEffect, useState } from "react"
import { toast } from "sonner"
import { listProfiles, listRoles, listTeams, produceItem, type PlanItem, type Profile, type RoleInfo, type Team } from "../../api"
import { rolePrefill } from "../../rolePrefill"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"

const TEAM_ID = "judul-ke-video"

/** "Buat video": pick a profile per role of the title-to-video team, then start the production for this calendar item. */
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
  const [team, setTeam] = useState<Team | null>(null)
  const [roleInfos, setRoleInfos] = useState<RoleInfo[]>([])
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [roles, setRoles] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (!open) return
    let live = true
    Promise.all([listTeams(), listRoles(), listProfiles()])
      .then(([t, r, p]) => {
        if (!live) return
        const tm = (t ?? []).find((x) => x.id === TEAM_ID) ?? null
        const ri = r ?? []
        const pr = p ?? []
        setTeam(tm)
        setRoleInfos(ri)
        setProfiles(pr)
        setRoles(tm ? rolePrefill(tm, ri, pr) : {})
        if (!tm) toast.error("Team judul-ke-video tidak ditemukan")
      })
      .catch((e) => live && toast.error((e as Error).message))
    return () => {
      live = false
    }
  }, [open])

  const roleIds = Object.keys(roles)
  const disabled = busy || !team || roleIds.length === 0 || roleIds.some((r) => !roles[r])

  async function submit() {
    setBusy(true)
    try {
      await produceItem(item.id, roles)
      toast.success(`Produksi dimulai: ${item.title}`)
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
          <DialogTitle>Buat video</DialogTitle>
          <DialogDescription>{item.title}</DialogDescription>
        </DialogHeader>
        <div className="grid gap-4">
          {roleIds.map((r) => {
            const label = `Profil untuk peran ${roleInfos.find((x) => x.id === r)?.name ?? r}`
            return (
              <div key={r} className="grid gap-2">
                <Label>{label}</Label>
                <Select value={roles[r]} onValueChange={(v) => setRoles((cur) => ({ ...cur, [r]: v }))}>
                  <SelectTrigger className="w-full" aria-label={label}>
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
            )
          })}
          {profiles.length === 0 && <p className="text-sm text-muted-foreground">Buat profil dulu di halaman Agent.</p>}
        </div>
        <DialogFooter>
          <Button variant="outline" disabled={busy} onClick={() => onOpenChange(false)}>
            Batal
          </Button>
          <Button disabled={disabled} onClick={submit}>
            {busy ? "Memulai..." : "Buat video"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
