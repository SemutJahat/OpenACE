import { describe, expect, test } from "vitest"
import { COLUMNS, productionStatusLabel } from "./board"
import { COLUMN_META, columnMeta, PRODUCTION_STATUS_META, productionStatusMeta, sessionStateMeta } from "./statusMeta"

describe("statusMeta", () => {
  test("every column has meta with the COLUMNS label", () => {
    expect(Object.keys(COLUMN_META).sort()).toEqual(COLUMNS.map((c) => c.key).sort())
    for (const c of COLUMNS) {
      const m = columnMeta(c.key)
      expect(m.label).toBe(c.label)
      expect(m.icon).toBeTruthy()
      for (const k of ["text", "chip", "dot", "badge"] as const) expect(m[k]).not.toBe("")
    }
  })

  test("butuh_kamu is amber", () => {
    expect(columnMeta("butuh_kamu").chip).toContain("amber")
    expect(columnMeta("butuh_kamu").dot).toContain("amber")
  })

  test("production statuses have meta and the board labels", () => {
    for (const s of ["active", "done", "failed", "draft"]) {
      expect(s in PRODUCTION_STATUS_META).toBe(true)
      expect(productionStatusMeta(s).label).toBe(productionStatusLabel(s))
    }
    expect(productionStatusMeta("active").badge).toContain("blue")
    expect(productionStatusMeta("done").badge).toContain("emerald")
    expect(productionStatusMeta("failed").badge).toContain("red")
    expect(productionStatusMeta("draft").badge).toContain("zinc")
  })

  test("unknown status falls back to neutral meta with the raw label", () => {
    for (const m of [columnMeta("aneh"), productionStatusMeta("aneh"), sessionStateMeta("aneh")]) {
      expect(m.label).toBe("aneh")
      expect(m.icon).toBeTruthy()
      expect(m.badge).toContain("zinc")
    }
    // inherited object keys are not statuses
    expect(columnMeta("toString").label).toBe("toString")
    expect(productionStatusMeta("constructor").label).toBe("constructor")
  })

  test("session states keep the raw state as label", () => {
    expect(sessionStateMeta("waiting").label).toBe("waiting")
    expect(sessionStateMeta("waiting").badge).toContain("amber")
  })
})
