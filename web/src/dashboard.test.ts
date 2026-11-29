import { expect, test } from "vitest"
import type { BridgeAccount, PlanItem, ProductionInfo } from "./api"
import { bridgeLine, bridgeSummary, quotaLeftText, dashboardCounts, lowestQuota, mergeSettled, pickProductions, upcomingItems } from "./dashboard"

const now = new Date("2026-11-28T12:00:00Z")

const prod = (id: string, status: string, createdAt: string, extra: Partial<ProductionInfo> = {}) =>
  ({ id, status, createdAt, title: id, taskCounts: null, ...extra }) as ProductionInfo
const item = (id: string, date: string, slot: number, status = "direncanakan") =>
  ({ id, date, slot, status }) as PlanItem
const acct = (id: string, status: BridgeAccount["status"], quota: BridgeAccount["quota"] = []) =>
  ({ id, label: id, status, quota }) as BridgeAccount

test("dashboardCounts", () => {
  const ps = [
    prod("a", "active", "2026-11-27T00:00:00Z", { taskCounts: { butuh_kamu: 2 } }),
    prod("b", "active", "2026-11-26T00:00:00Z", { taskCounts: { butuh_kamu: 1 } }),
    prod("c", "done", "2026-11-20T00:00:00Z", { doneAt: "2026-11-22T13:00:00Z" }),
    prod("d", "done", "2026-11-20T00:00:00Z", { doneAt: "2026-11-21T11:00:00Z" }),
    prod("e", "failed", "2026-11-20T00:00:00Z"),
  ]
  const c = dashboardCounts(ps, [item("i", "2026-11-28", 0), item("j", "2026-12-05", 0)], now)
  expect(c).toEqual({ needsYou: 3, running: 2, doneWeek: 1, scheduled: 1 })
})

test("dashboardCounts uses the local date for today", () => {
  const local = new Date(2026, 10, 28, 1, 0)
  expect(dashboardCounts([], [item("i", "2026-11-28", 0), item("p", "2026-11-27", 0)], local).scheduled).toBe(1)
})

test("pickProductions puts active first", () => {
  const ps = [
    prod("d1", "done", "2026-11-25T00:00:00Z"),
    prod("a1", "active", "2026-11-10T00:00:00Z"),
    prod("d2", "done", "2026-11-27T00:00:00Z"),
    prod("a2", "active", "2026-11-12T00:00:00Z"),
    prod("d3", "done", "2026-11-26T00:00:00Z"),
  ]
  expect(pickProductions(ps, 4).map((p) => p.id)).toEqual(["a2", "a1", "d2", "d3"])
})

test("bridgeSummary and lowestQuota", () => {
  expect(bridgeSummary([acct("1", "ready"), acct("2", "resting"), acct("3", "needs_sign_in"), acct("4", "disabled")])).toEqual({
    ready: 1,
    resting: 1,
    attention: 1,
    disabled: 1,
  })
  const off = [acct("1", "disabled", [{ label: "5h", remaining: 0, total: 10, resetAt: "" }]), acct("2", "disabled")]
  expect(bridgeSummary(off)).toEqual({ ready: 0, resting: 0, attention: 0, disabled: 2 })
  expect(lowestQuota(off)).toBeNull()
  expect(
    lowestQuota([
      acct("x", "ready", [{ label: "5h", remaining: 7, total: 10, resetAt: "" }]),
      acct("y", "ready", [{ label: "week", remaining: 3, total: 10, resetAt: "" }]),
      ...off,
    ]),
  ).toEqual({ accountId: "y", label: "y", quota: "week", percent: 30 })
})

test("upcomingItems", () => {
  const items = [
    item("late", "2026-12-04", 1),
    item("x", "2026-12-05", 0),
    item("done", "2026-11-29", 0, "selesai"),
    item("b", "2026-11-28", 1),
    item("a", "2026-11-28", 0),
    item("past", "2026-11-27", 0),
  ]
  expect(upcomingItems(items, "2026-11-28").map((i) => i.id)).toEqual(["a", "b", "late"])
})

test("mergeSettled keeps the previous list for a rejected source", () => {
  const prev = { a: [1], b: [2] }
  const ok = (value: number[] | null): PromiseSettledResult<number[] | null> => ({ status: "fulfilled", value })
  const bad: PromiseSettledResult<number[] | null> = { status: "rejected", reason: new Error("boom") }
  expect(mergeSettled(prev, { a: bad, b: ok([3]) })).toEqual({ data: { a: [1], b: [3] }, error: "boom" })
  expect(mergeSettled(prev, { a: ok(null), b: ok([]) })).toEqual({ data: { a: [], b: [] }, error: "" })
})

test("bridgeLine names turned-off accounts", () => {
  expect(bridgeLine(bridgeSummary([acct("1", "disabled"), acct("2", "disabled")]))).toBe("0 ready · 0 resting · 2 off")
  expect(bridgeLine(bridgeSummary([acct("1", "ready"), acct("2", "resting"), acct("3", "blocked"), acct("4", "disabled")]))).toBe(
    "1 ready · 1 resting · 1 need attention · 1 off",
  )
  expect(bridgeLine(bridgeSummary([acct("1", "ready")]))).toBe("1 ready · 0 resting")
})

test("lowestQuota is a percent and skips cooldowns", () => {
  const low = lowestQuota([
    acct("a", "ready", [
      { label: "cool", remaining: 0, total: 0 },
      { label: "weekly", remaining: 12, total: 100 },
    ]),
    acct("b", "ready", [{ label: "5h", remaining: 5, total: 10 }]),
  ])
  expect(low?.percent).toBe(12)
  expect(quotaLeftText(low!.percent)).toBe("12% left")
})
