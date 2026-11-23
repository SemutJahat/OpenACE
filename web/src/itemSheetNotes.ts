import type { PlanItem } from "./api"

export interface ItemSheetNotes {
  /** Shown when the item cannot be edited; null when it can be edited or produced again. */
  lockedNote: string | null
  /** Shown when the item can be produced again. */
  failedNote: string | null
  showProductionLink: boolean
}

/** The copy and link the item sheet shows for the item's production state. */
export function itemSheetNotes(it: Pick<PlanItem, "status" | "productionId" | "productionStatus" | "canReproduce">): ItemSheetNotes {
  const reproducible = it.status === "diproduksi" && it.canReproduce
  const missing = it.productionStatus === "missing"
  return {
    lockedNote: it.status !== "direncanakan" && !reproducible ? "Konten ini sudah di-generate dan tidak bisa diubah." : null,
    failedNote: reproducible ? (missing ? "Produksi sebelumnya sudah dihapus." : "Produksi sebelumnya gagal.") : null,
    showProductionLink: !!it.productionId && !missing,
  }
}
