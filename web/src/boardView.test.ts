import { describe, expect, test } from "vitest"
import { groupByColumn, type TaskInfo } from "./board"
import {
  attentionTasks,
  boardProgress,
  cardIsBusy,
  cardStatusText,
  collapsedByDefault,
  collapsedColumns,
  taskPercent,
  taskTabs,
} from "./boardView"

const t = (over: Partial<TaskInfo>): TaskInfo => ({
  id: "t1", productionId: "p1", stageId: "s1", roleId: "researcher", roleName: "Researcher",
  status: "queued", column: "antre", profileId: "", sessionId: "", sessionState: "", attempt: 1,
  outcome: "", note: "", question: "", retryNote: "", reviewRounds: 0, awaitingApproval: false, pendingReview: "", dependsOn: [], startedAt: "", endedAt: "", createdAt: "", ...over,
})

describe("cardStatusText", () => {
  test("follows the column for ordinary states", () => {
    expect(cardStatusText(t({ status: "backlog", column: "backlog" }))).toBe("Belum dimulai")
    expect(cardStatusText(t({ status: "queued", column: "antre" }))).toBe("Menunggu giliran")
    expect(cardStatusText(t({ status: "running", column: "dikerjakan", sessionId: "s", sessionState: "working" }))).toBe("Sedang bekerja")
    expect(cardStatusText(t({ status: "running", column: "review", roleId: "reviewer" }))).toBe("Sedang mereview")
    expect(cardStatusText(t({ status: "done", column: "selesai" }))).toBe("Selesai")
    expect(cardStatusText(t({ status: "failed", column: "gagal" }))).toBe("Gagal")
  })

  test("a pending Reviewer revision outranks the final approval label", () => {
    expect(
      cardStatusText(t({ status: "needs_you", column: "butuh_kamu", awaitingApproval: true, pendingReview: "round-1" })),
    ).toBe("Menunggu keputusan revisi")
  })

  test("says what a Butuh kamu card waits for", () => {
    expect(cardStatusText(t({ status: "needs_you", column: "butuh_kamu", awaitingApproval: true, sessionId: "s", sessionState: "idle" }))).toBe(
      "Menunggu persetujuan akhir",
    )
    expect(cardStatusText(t({ status: "needs_you", column: "butuh_kamu", sessionId: "s", sessionState: "idle", question: "?" }))).toBe(
      "Menunggu jawabanmu",
    )
    // session gone: no answer box, the owner retries or approves
    expect(cardStatusText(t({ status: "needs_you", column: "butuh_kamu", sessionId: "s", sessionState: "" }))).toBe("Butuh tindakanmu")
    expect(cardStatusText(t({ status: "running", column: "butuh_kamu", sessionId: "s", sessionState: "waiting" }))).toBe("Menunggu di terminal")
  })

  test("falls back to the raw status for an unknown column", () => {
    expect(cardStatusText(t({ status: "weird", column: "x" as TaskInfo["column"] }))).toBe("weird")
  })
})

test("cardIsBusy only for a running agent that is not waiting", () => {
  expect(cardIsBusy(t({ status: "running", sessionId: "s", sessionState: "working" }))).toBe(true)
  expect(cardIsBusy(t({ status: "running", sessionId: "s", sessionState: "waiting" }))).toBe(false)
  expect(cardIsBusy(t({ status: "needs_you" }))).toBe(false)
})

test("boardProgress counts Selesai cards out of all cards", () => {
  expect(boardProgress([])).toEqual({ done: 0, total: 0, percent: 0 })
  const tasks = [t({ id: "a", column: "selesai" }), t({ id: "b", column: "gagal" }), t({ id: "c", column: "antre" })]
  expect(boardProgress(tasks)).toEqual({ done: 1, total: 3, percent: 33 })
  expect(boardProgress([t({ column: "selesai" })])).toEqual({ done: 1, total: 1, percent: 100 })
})

test("attentionTasks keeps only Butuh kamu cards in order", () => {
  const tasks = [t({ id: "a", column: "butuh_kamu" }), t({ id: "b", column: "antre" }), t({ id: "c", column: "butuh_kamu" })]
  expect(attentionTasks(tasks).map((x) => x.id)).toEqual(["a", "c"])
})

describe("collapsedColumns", () => {
  test("empty columns start collapsed, columns with cards start open", () => {
    expect(collapsedByDefault(0)).toBe(true)
    expect(collapsedByDefault(2)).toBe(false)
    const c = collapsedColumns(groupByColumn([t({ column: "antre" })]), {})
    expect(c.antre).toBe(false)
    expect(c.backlog).toBe(true)
    expect(Object.keys(c)).toEqual(["backlog", "antre", "dikerjakan", "butuh_kamu", "review", "selesai", "gagal"])
  })

  test("a manual choice wins both ways", () => {
    const c = collapsedColumns(groupByColumn([t({ column: "antre" })]), { antre: true, gagal: false })
    expect(c.antre).toBe(true)
    expect(c.gagal).toBe(false)
  })
})

test("taskPercent only returns a real progress value for a running task", () => {
  const byTask = { t1: { stage: "rendering", percent: 42 } }
  expect(taskPercent(t({ status: "running" }), byTask)).toBe(42)
  expect(taskPercent(t({ status: "running", id: "other" }), byTask)).toBeUndefined()
  expect(taskPercent(t({ status: "done" }), byTask)).toBeUndefined()
})

test("taskTabs adds Review only for a reviewer task", () => {
  expect(taskTabs(t({}))).toEqual(["ringkasan", "terminal", "artefak", "riwayat"])
  expect(taskTabs(t({ roleId: "reviewer" }))).toEqual(["ringkasan", "terminal", "artefak", "riwayat", "review"])
})
