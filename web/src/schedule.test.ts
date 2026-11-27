import { describe, expect, it } from "vitest"
import type { PlanItem } from "./api"
import { scheduleLine } from "./schedule"

const item = (p: Partial<PlanItem>) => ({ scheduleState: "", scheduleError: "", dueDate: "", ...p }) as PlanItem

describe("scheduleLine", () => {
  it("formats the due date of a scheduled item", () => {
    expect(scheduleLine(item({ scheduleState: "scheduled", dueDate: "2026-12-12" }))).toEqual({ tone: "muted", text: "Scheduled Dec 12, 2026" })
  })
  it("drops the leading zero of the day", () => {
    expect(scheduleLine(item({ scheduleState: "scheduled", dueDate: "2026-12-07" }))?.text).toBe("Scheduled Dec 7, 2026")
  })
  it("says a waiting item waits for its turn", () => {
    expect(scheduleLine(item({ scheduleState: "waiting" }))).toEqual({ tone: "muted", text: "Waiting for its turn" })
  })
  it("says the schedule is off", () => {
    expect(scheduleLine(item({ scheduleState: "off" }))).toEqual({ tone: "warn", text: "Auto schedule is off" })
  })
  it("carries the error of a failed item", () => {
    expect(scheduleLine(item({ scheduleState: "error", scheduleError: "ElevenLabs key is not set" }))).toEqual({
      tone: "error",
      text: "Couldn't schedule: ElevenLabs key is not set",
    })
  })
  it("has no line for items that are not planned", () => {
    expect(scheduleLine(item({ scheduleState: "" }))).toBeNull()
  })
  it("shows no date for a scheduled item without one", () => {
    expect(scheduleLine(item({ scheduleState: "scheduled" }))?.text).toBe("Scheduled")
  })
})
