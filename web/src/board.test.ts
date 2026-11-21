import { expect, test } from "vitest"
import { COLUMNS, duration, eventKindLabel, groupByColumn, latestArtifact, previewKind, productionStatusLabel, type TaskInfo } from "./board"

const t = (over: Partial<TaskInfo>): TaskInfo => ({
  id: "t1", productionId: "p1", stageId: "s1", roleId: "researcher", roleName: "Researcher",
  status: "queued", column: "antre", profileId: "", sessionId: "", sessionState: "", attempt: 1,
  outcome: "", note: "", question: "", dependsOn: [], startedAt: "", endedAt: "", createdAt: "", ...over,
})

test("groupByColumn keeps all columns in order even when empty", () => {
  const g = groupByColumn([])
  expect(Object.keys(g)).toEqual(["backlog", "antre", "dikerjakan", "butuh_kamu", "review", "selesai", "gagal"])
  expect(COLUMNS.map((c) => c.label)).toEqual(["Backlog", "Antre", "Dikerjakan", "Butuh kamu", "Review", "Selesai", "Gagal"])
  for (const k of Object.keys(g)) expect(g[k as keyof typeof g]).toEqual([])
})

test("groupByColumn groups by server column", () => {
  const g = groupByColumn([t({ id: "a", column: "antre" }), t({ id: "b", column: "gagal" }), t({ id: "c", column: "antre" })])
  expect(g.antre.map((x) => x.id)).toEqual(["a", "c"])
  expect(g.gagal.map((x) => x.id)).toEqual(["b"])
})

test("groupByColumn ignores unknown column", () => {
  expect(groupByColumn([t({ column: "aneh" as never })]).backlog).toEqual([])
})

test("duration", () => {
  const now = Date.parse("2026-01-01T00:10:00Z")
  expect(duration(t({}), now)).toBe("")
  expect(duration(t({ startedAt: "2026-01-01T00:09:55Z" }), now)).toBe("5d")
  expect(duration(t({ startedAt: "2026-01-01T00:07:30Z" }), now)).toBe("2m 30d")
  expect(duration(t({ startedAt: "2026-01-01T00:00:00Z", endedAt: "2026-01-01T01:02:03Z" }), now)).toBe("1j 2m")
  expect(duration(t({ startedAt: "2026-01-01T00:11:00Z" }), now)).toBe("0d")
})

test("previewKind by extension", () => {
  expect(previewKind("a/b.PNG")).toBe("image")
  expect(previewKind("x.md")).toBe("text")
  expect(previewKind("x.json")).toBe("text")
  expect(previewKind("x.mp3")).toBe("audio")
  expect(previewKind("x.mp4")).toBe("video")
  expect(previewKind("x.bin")).toBe("none")
})

test("labels are Indonesian", () => {
  expect(productionStatusLabel("active")).toBe("Berjalan")
  expect(productionStatusLabel("done")).toBe("Selesai")
  expect(productionStatusLabel("aneh")).toBe("aneh")
  expect(eventKindLabel("report")).toBe("Laporan")
  expect(eventKindLabel("retry")).toBe("Ulangi")
  expect(eventKindLabel("zzz")).toBe("zzz")
})

test("latestArtifact picks latest createdAt then version", () => {
  const a = (path: string, version: number, createdAt: string) => ({ path, kind: "", version, origin: "", taskId: "t", createdAt })
  expect(latestArtifact([a("x", 2, "2026-01-01"), a("y", 1, "2026-02-01")])?.path).toBe("y")
  expect(latestArtifact([a("x", 1, "2026-01-01"), a("y", 2, "2026-01-01")])?.path).toBe("y")
  expect(latestArtifact([])).toBeUndefined()
})
