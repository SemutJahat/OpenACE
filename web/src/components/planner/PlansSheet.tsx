import { useCallback, useEffect, useState } from "react"
import { toast } from "sonner"
import { deletePlan, listPlans, type Plan } from "../../api"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Skeleton } from "@/components/ui/skeleton"
import { formatDateID } from "../../calendar"
import { isInsideTerminal } from "../../sheetGuards"

export const PLAN_STATUS: Record<Plan["status"], { label: string; cls: string }> = {
  menyusun: { label: "Menyusun", cls: "border-blue-500/30 bg-blue-500/10 text-blue-300" },
  siap: { label: "Siap", cls: "border-emerald-500/30 bg-emerald-500/10 text-emerald-300" },
  gagal: { label: "Gagal", cls: "border-red-500/30 bg-red-500/10 text-red-300" },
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
          <SheetTitle className="text-lg">Rencana</SheetTitle>
          <SheetDescription>Semua rencana konten, terbaru dulu.</SheetDescription>
        </SheetHeader>
        <div className="grid min-h-0 flex-1 content-start gap-2 overflow-y-auto p-4">
          {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
          {!plans && !error && <Skeleton className="h-20 w-full" />}
          {plans && plans.length === 0 && <p className="text-sm text-muted-foreground">Belum ada rencana.</p>}
          {plans?.map((p) => (
            <div key={p.id} className="grid gap-2 rounded-lg border p-3">
              <div className="flex items-center justify-between gap-2">
                <span className="min-w-0 truncate font-medium">
                  {p.personaName || "-"}
                  {p.personaMissing ? " (dihapus)" : ""}
                </span>
                <Badge variant="outline" className={PLAN_STATUS[p.status].cls}>
                  {PLAN_STATUS[p.status].label}
                </Badge>
              </div>
              <div className="text-sm text-muted-foreground">
                {formatDateID(p.startDate)} – {formatDateID(p.endDate)} · {p.itemCount} item
                {p.rebuilding ? " · sedang disusun ulang" : ""}
              </div>
              <div className="flex justify-end gap-2">
                {p.jobId && (
                  <Button variant="outline" size="sm" onClick={() => onViewJob(p.jobId)}>
                    Lihat job
                  </Button>
                )}
                <Button variant="destructive" size="sm" onClick={() => setTarget(p)}>
                  Hapus
                </Button>
              </div>
            </div>
          ))}
        </div>
        <ConfirmDialog
          open={!!target}
          onOpenChange={(o) => !o && setTarget(null)}
          title="Hapus rencana ini?"
          description={`Rencana ${target ? formatDateID(target.startDate) : ""} – ${target ? formatDateID(target.endDate) : ""} dan semua itemnya akan dihapus, termasuk item yang belum diproduksi dan yang produksinya gagal. Produksi yang sudah dibuat tetap ada.${target?.status === "menyusun" ? " Job yang sedang berjalan akan dihentikan." : ""}`}
          confirmLabel="Hapus"
          destructive
          onConfirm={async () => {
            if (!target) return
            try {
              await deletePlan(target.id)
            } catch (e) {
              toast.error((e as Error).message)
              throw e
            }
            toast.success("Rencana dihapus")
            load()
            onChanged()
          }}
        />
      </SheetContent>
    </Sheet>
  )
}
