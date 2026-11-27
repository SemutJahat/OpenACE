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
    expect(n.lockedNote).toMatch(/can't be changed/)
    expect(n.failedNote).toBeNull()
    expect(n.showProductionLink).toBe(true)
  })
  test("failed production: failed note, no locked note", () => {
    const n = itemSheetNotes({ ...base, productionStatus: "failed", canReproduce: true })
    expect(n.lockedNote).toBeNull()
    expect(n.failedNote).toBe("The previous production failed.")
    expect(n.showProductionLink).toBe(true)
  })
  test("missing production: deleted note, no link", () => {
    const n = itemSheetNotes({ ...base, productionStatus: "missing", canReproduce: true })
    expect(n.lockedNote).toBeNull()
    expect(n.failedNote).toBe("The previous production was deleted.")
    expect(n.showProductionLink).toBe(false)
  })
})
