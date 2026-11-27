import { describe, expect, it } from "vitest"
import type { Plan, PlanItem } from "./api"
import { DAY_NAMES, MONTH_NAMES, PERSONA_COLORS, addDays, formatDateLong, groupByDate, inMonth, monthGrid, personaColor, ribbonDays, splitCards, todayISO } from "./calendar"

describe("calendar", () => {
  it("monthGrid covers November 2026 in 6 Monday-first weeks", () => {
    const g = monthGrid(2026, 10)
    expect(g).toHaveLength(6)
    expect(g[0][0]).toBe("2026-10-26")
    expect(g[0][6]).toBe("2026-11-01")
    expect(g[5][0]).toBe("2026-11-30")
    expect(g[5][6]).toBe("2026-12-06")
  })
  it("monthGrid is 4 weeks for February 2027", () => {
    const g = monthGrid(2027, 1)
    expect(g).toHaveLength(4)
    expect(g[0][0]).toBe("2027-02-01")
    expect(g[3][6]).toBe("2027-02-28")
  })
  it("addDays crosses year and month borders", () => {
    expect(addDays("2026-12-31", 1)).toBe("2027-01-01")
    expect(addDays("2026-03-01", -1)).toBe("2026-02-28")
  })
  it("todayISO uses the local date", () => {
    expect(todayISO(new Date(2026, 10, 24, 23, 59))).toBe("2026-11-24")
  })
  it("formatDateLong", () => {
    expect(formatDateLong("2026-11-24")).toBe("Tuesday, November 24, 2026")
    expect(formatDateLong("2027-01-01")).toBe("Friday, January 1, 2027")
  })
  it("month and day names are English, Monday first", () => {
    expect(DAY_NAMES).toEqual(["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"])
    expect(MONTH_NAMES[0]).toBe("January")
    expect(MONTH_NAMES[11]).toBe("December")
  })
  it("inMonth", () => {
    expect(inMonth("2026-11-30", 2026, 10)).toBe(true)
    expect(inMonth("2026-12-01", 2026, 10)).toBe(false)
  })
  it("splitCards", () => {
    expect(splitCards([1, 2, 3, 4, 5])).toEqual({ shown: [1, 2, 3], more: 2 })
    expect(splitCards([1]).more).toBe(0)
  })
  it("personaColor is stable and from the palette", () => {
    expect(personaColor("abc")).toBe(personaColor("abc"))
    expect(PERSONA_COLORS.includes(personaColor("xyz"))).toBe(true)
    expect(PERSONA_COLORS).toHaveLength(8)
  })
  it("ribbonDays gives the column span within a week", () => {
    const week = ["2026-11-23", "2026-11-24", "2026-11-25", "2026-11-26", "2026-11-27", "2026-11-28", "2026-11-29"]
    const plan = { startDate: "2026-11-25", endDate: "2026-11-27" } as Plan
    expect(ribbonDays(plan, week)).toEqual({ from: 2, to: 4 })
    const next = { startDate: "2026-11-30", endDate: "2026-12-02" } as Plan
    expect(ribbonDays(next, week)).toBeNull()
  })
  it("groupByDate keeps input order", () => {
    const mk = (id: string, date: string) => ({ id, date }) as PlanItem
    const m = groupByDate([mk("a", "2026-11-01"), mk("b", "2026-11-02"), mk("c", "2026-11-01")])
    expect(m.get("2026-11-01")!.map((i) => i.id)).toEqual(["a", "c"])
  })
})
