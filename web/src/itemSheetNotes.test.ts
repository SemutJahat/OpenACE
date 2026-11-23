import { describe, expect, test } from "vitest"
import { itemSheetNotes } from "./itemSheetNotes"

const base = { status: "diproduksi", productionId: "p1", productionStatus: "active", canReproduce: false } as const

describe("itemSheetNotes", () => {
  test("planned item: no notes", () => {
    const n = itemSheetNotes({ ...base, status: "direncanakan", productionId: "", productionStatus: "" })
    expect(n).toEqual({ lockedNote: null, failedNote: null, showProductionLink: false })
  })
  test("locked item keeps the locked note and link", () => {
    const n = itemSheetNotes({ ...base })
    expect(n.lockedNote).toMatch(/tidak bisa diubah/)
    expect(n.failedNote).toBeNull()
    expect(n.showProductionLink).toBe(true)
  })
  test("failed production: failed note, no locked note", () => {
    const n = itemSheetNotes({ ...base, productionStatus: "failed", canReproduce: true })
    expect(n.lockedNote).toBeNull()
    expect(n.failedNote).toBe("Produksi sebelumnya gagal.")
    expect(n.showProductionLink).toBe(true)
  })
  test("missing production: deleted note, no link", () => {
    const n = itemSheetNotes({ ...base, productionStatus: "missing", canReproduce: true })
    expect(n.lockedNote).toBeNull()
    expect(n.failedNote).toBe("Produksi sebelumnya sudah dihapus.")
    expect(n.showProductionLink).toBe(false)
  })
})
