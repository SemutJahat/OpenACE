import { expect, test } from "vitest"
import type { ProductionInfo } from "./api"
import { jobState, needsYouCount, parseJobLinks, skipSummary } from "./masterdata"

const prod = (status: string, taskCounts: Record<string, number> | null): ProductionInfo => ({
  id: "p", title: "t", brief: "", templateId: "", language: "id", platforms: null, roles: null,
  status, createdAt: "", taskCounts,
})

test("jobState maps counts and status", () => {
  expect(jobState(prod("running", { butuh_kamu: 1, gagal: 1 }))).toEqual({ label: "Butuh kamu", tone: "needs", needsYou: 1 })
  expect(jobState(prod("running", { gagal: 1 }))).toMatchObject({ label: "Gagal", tone: "failed", needsYou: 0 })
  expect(jobState(prod("done", {}))).toMatchObject({ label: "Selesai", tone: "done" })
  expect(jobState(prod("running", null))).toMatchObject({ label: "Berjalan", tone: "running" })
  expect(jobState(prod("failed", {}))).toMatchObject({ label: "Gagal", tone: "failed", needsYou: 0 })
})

test("needsYouCount sums butuh_kamu", () => {
  expect(needsYouCount([prod("running", { butuh_kamu: 2 }), prod("done", null), prod("running", { butuh_kamu: 1 })])).toBe(3)
  expect(needsYouCount([])).toBe(0)
})

test("skipSummary", () => {
  expect(skipSummary([])).toBe("")
  expect(skipSummary([{ video: "a", reason: "x" }, { video: "b", reason: "y" }])).toBe("2 video dilewati")
})

test("parseJobLinks limits to 10 and rejects bad hosts", () => {
  const link = (i: number) => `https://youtu.be/v${i}`
  const ten = Array.from({ length: 10 }, (_, i) => link(i)).join("\n")
  expect(parseJobLinks(ten).urls).toHaveLength(10)
  expect(parseJobLinks(`${ten}\n${link(11)}`).error).toBe("paling banyak 10 tautan referensi")
  expect(parseJobLinks("https://example.com/x").error).not.toBe("")
})
