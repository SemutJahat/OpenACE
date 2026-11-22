import { describe, expect, test } from "vitest"
import { COLUMNS, productionStatusLabel } from "./board"
import {
  assetStatusBadge,
  COLUMN_META,
  columnMeta,
  directorStateMeta,
  PRODUCTION_STATUS_META,
  productionStatusMeta,
  readyBadge,
  sessionStateMeta,
  TONE_BADGE,
  TONE_TEXT,
  uploadStatusBadge,
} from "./statusMeta"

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

describe("tones and small status maps", () => {
  test("tones reuse the column colors", () => {
    expect(TONE_BADGE.success).toBe(COLUMN_META.selesai.badge)
    expect(TONE_BADGE.warning).toBe(COLUMN_META.butuh_kamu.badge)
    expect(TONE_BADGE.info).toBe(COLUMN_META.dikerjakan.badge)
    expect(TONE_BADGE.danger).toBe(COLUMN_META.gagal.badge)
    expect(TONE_BADGE.neutral).toBe(COLUMN_META.backlog.badge)
    expect(TONE_TEXT.success).toContain("emerald")
    expect(TONE_TEXT.warning).toContain("amber")
  })

  test("readyBadge is emerald when ready, amber otherwise", () => {
    expect(readyBadge(true)).toContain("emerald")
    expect(readyBadge(false)).toContain("amber")
  })

  test("Director states keep their labels and colors", () => {
    expect(directorStateMeta("running")).toEqual({ label: "Berjalan", badge: TONE_BADGE.info })
    expect(directorStateMeta("ended")).toEqual({ label: "Berhenti", badge: TONE_BADGE.neutral })
    // no badge before the Director starts, nor for an unknown state
    expect(directorStateMeta("none")).toBeUndefined()
    expect(directorStateMeta("toString")).toBeUndefined()
  })

  test("upload statuses", () => {
    expect(uploadStatusBadge("queued")).toContain("slate")
    expect(uploadStatusBadge("uploading")).toContain("blue")
    expect(uploadStatusBadge("done")).toContain("emerald")
    expect(uploadStatusBadge("failed")).toContain("red")
    expect(uploadStatusBadge("aneh")).toContain("zinc")
    expect(uploadStatusBadge("constructor")).toContain("zinc")
  })

  test("asset statuses", () => {
    expect(assetStatusBadge("draft")).toContain("zinc")
    expect(assetStatusBadge("active")).toContain("emerald")
    expect(assetStatusBadge("archived")).toContain("amber")
    expect(assetStatusBadge("aneh")).toContain("zinc")
    expect(assetStatusBadge("hasOwnProperty")).toContain("zinc")
  })
})
