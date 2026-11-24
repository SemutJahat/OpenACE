import { describe, expect, test } from "vitest"
import {
  canAnswer,
  canApprove,
  showDirectorChat,
  COLUMNS,
  duration,
  eventKindLabel,
  groupByColumn,
  latestArtifact,
  emptyProgress,
  outcomeLabel,
  progressLabel,
  progressReducer,
  tracksProgress,
  remotionStateLabel,
  previewKind,
  productionStatusLabel,
  retryProfile,
  sessionLive,
  type TaskInfo,
  waitingInTerminal,
} from "./board"

const t = (over: Partial<TaskInfo>): TaskInfo => ({
  id: "t1", productionId: "p1", stageId: "s1", roleId: "researcher", roleName: "Researcher",
  status: "queued", column: "antre", profileId: "", sessionId: "", sessionState: "", attempt: 1,
  outcome: "", note: "", question: "", retryNote: "", reviewRounds: 0, awaitingApproval: false, pendingReview: "", dependsOn: [], startedAt: "", endedAt: "", createdAt: "", ...over,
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

test("outcome labels are Indonesian", () => {
  expect(outcomeLabel("done")).toBe("Selesai")
  expect(outcomeLabel("partly")).toBe("Sebagian")
  expect(outcomeLabel("nothing")).toBe("Tidak ada hasil")
  expect(outcomeLabel("blocked")).toBe("Terhambat")
  expect(outcomeLabel("refused")).toBe("Ditolak")
  expect(outcomeLabel("failed")).toBe("Gagal")
  expect(outcomeLabel("aneh")).toBe("aneh")
})

test("sessionLive needs a session that has not ended", () => {
  expect(sessionLive(t({ sessionId: "s", sessionState: "waiting" }))).toBe(true)
  expect(sessionLive(t({ sessionId: "s", sessionState: "exited" }))).toBe(false)
  expect(sessionLive(t({ sessionId: "s", sessionState: "" }))).toBe(false)
  expect(sessionLive(t({ sessionId: "", sessionState: "working" }))).toBe(false)
})

test("canAnswer: only needs_you with a live session, question or not", () => {
  expect(canAnswer(t({ status: "needs_you", column: "butuh_kamu", sessionId: "s", sessionState: "idle" }))).toBe(true)
  expect(canAnswer(t({ status: "needs_you", sessionId: "s", sessionState: "waiting", question: "Apa?" }))).toBe(true)
  // its session ended: the saved log shows, but no answer box
  expect(canAnswer(t({ status: "needs_you", sessionId: "s", sessionState: "" }))).toBe(false)
  // running but waiting in its terminal: type there instead
  const waiting = t({ status: "running", column: "butuh_kamu", sessionId: "s", sessionState: "waiting" })
  expect(canAnswer(waiting)).toBe(false)
  expect(waitingInTerminal(waiting)).toBe(true)
  expect(waitingInTerminal(t({ status: "running", sessionId: "s", sessionState: "working" }))).toBe(false)
  expect(waitingInTerminal(t({ status: "needs_you", sessionId: "s", sessionState: "waiting" }))).toBe(false)
})

test("retryProfile sends a profile only when it changed", () => {
  expect(retryProfile(t({ profileId: "p1" }), "p1")).toBeUndefined()
  expect(retryProfile(t({ profileId: "p1" }), "")).toBeUndefined()
  expect(retryProfile(t({ profileId: "p1" }), "p2")).toBe("p2")
})

test("latestArtifact compares timestamps as dates, not strings", () => {
  const a = (path: string, createdAt: string) => ({ path, kind: "", version: 1, origin: "", taskId: "t", createdAt })
  // string comparison would pick "x" ("...+07:00" sorts after "...Z" at same prefix), dates pick "y"
  expect(latestArtifact([a("x", "2026-01-01T10:00:00+07:00"), a("y", "2026-01-01T05:00:00Z")])?.path).toBe("y")
})

describe("tool progress", () => {
  test("tracksProgress accepts render, fetch and transcribe", () => {
    expect(tracksProgress("render")).toBe(true)
    expect(tracksProgress("fetch")).toBe(true)
    expect(tracksProgress("transcribe")).toBe(true)
    expect(tracksProgress("lain")).toBe(false)
    expect(tracksProgress(undefined)).toBe(false)
  })
  test("progressLabel names the fetch and transcribe stages", () => {
    expect(progressLabel("meta", 0)).toBe("Metadata 0%")
    expect(progressLabel("captions", 0)).toBe("Subtitle 0%")
    expect(progressLabel("transcribe", 0)).toBe("Transkrip 0%")
    expect(progressLabel("download", 37)).toBe("Unduh 37%")
  })
  test("a fetch event shows on the card, then the next stage replaces it", () => {
    let s = progressReducer(emptyProgress, { kind: "task", taskId: "t1", status: "running" })
    s = progressReducer(s, { kind: "progress", taskId: "t1", stage: "meta", percent: 0 })
    expect(s.byTask.t1).toEqual({ stage: "meta", percent: 0 })
    s = progressReducer(s, { kind: "progress", taskId: "t1", stage: "meta", percent: 100 })
    s = progressReducer(s, { kind: "progress", taskId: "t1", stage: "download", percent: 12 })
    expect(s.byTask.t1).toEqual({ stage: "download", percent: 12 })
  })
})

describe("render progress", () => {
  test("progressLabel names the stage", () => {
    expect(progressLabel("bundling", 10)).toBe("Menyiapkan 10%")
    expect(progressLabel("rendering", 42)).toBe("Merender 42%")
    expect(progressLabel("encoding", 99)).toBe("Encode 99%")
    expect(progressLabel("lain", 5)).toBe("lain 5%")
  })
  test("remotionStateLabel", () => {
    expect(remotionStateLabel("absent")).toBe("Belum disiapkan")
    expect(remotionStateLabel("installing")).toBe("Sedang disiapkan…")
    expect(remotionStateLabel("ready")).toBe("Siap")
    expect(remotionStateLabel("failed")).toBe("Gagal")
    expect(remotionStateLabel("outdated")).toBe("Perlu disiapkan ulang")
  })
  test("first event seen being non-running clears progress", () => {
    let s = progressReducer(emptyProgress, { kind: "progress", taskId: "t1", stage: "rendering", percent: 40 })
    s = progressReducer(s, { kind: "task", taskId: "t1", status: "needs_you" })
    expect(s.byTask.t1).toBeUndefined()
  })
  test("reducer updates, clears at 100, clears on status change", () => {
    let s = progressReducer(emptyProgress, { kind: "task", taskId: "t1", status: "running" })
    s = progressReducer(s, { kind: "progress", taskId: "t1", stage: "rendering", percent: 40 })
    expect(s.byTask.t1).toEqual({ stage: "rendering", percent: 40 })
    s = progressReducer(s, { kind: "progress", taskId: "t1", stage: "rendering", percent: 60 })
    expect(s.byTask.t1.percent).toBe(60)
    s = progressReducer(s, { kind: "task", taskId: "t1", status: "running" })
    expect(s.byTask.t1).toBeDefined()
    s = progressReducer(s, { kind: "task", taskId: "t1", status: "needs_you" })
    expect(s.byTask.t1).toBeUndefined()
    s = progressReducer(s, { kind: "progress", taskId: "t2", stage: "encoding", percent: 100 })
    expect(s.byTask.t2).toBeUndefined()
  })
})

test("canApprove: only needs_you", () => {
  expect(canApprove(t({ status: "needs_you" }))).toBe(true)
  for (const s of ["queued", "running", "done", "failed", "backlog"]) expect(canApprove(t({ status: s }))).toBe(false)
})

test("showDirectorChat: past messages show even without a Director", () => {
  // "Director gagal dimulai: …" is stored while no Director ever ran
  expect(showDirectorChat("none", 1)).toBe(true)
  expect(showDirectorChat("none", 0)).toBe(false)
  expect(showDirectorChat("running", 0)).toBe(true)
  expect(showDirectorChat("ended", 0)).toBe(true)
})
