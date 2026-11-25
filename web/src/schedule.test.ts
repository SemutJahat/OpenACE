import { describe, expect, it } from "vitest"
import type { PlanItem } from "./api"
import { scheduleLine } from "./schedule"

const item = (p: Partial<PlanItem>) => ({ scheduleState: "", scheduleError: "", dueDate: "", ...p }) as PlanItem

describe("scheduleLine", () => {
  it("formats the due date of a scheduled item", () => {
    expect(scheduleLine(item({ scheduleState: "scheduled", dueDate: "2026-12-12" }))).toEqual({ tone: "muted", text: "Dijadwalkan 12 Des 2026" })
  })
  it("drops the leading zero of the day", () => {
    expect(scheduleLine(item({ scheduleState: "scheduled", dueDate: "2026-12-07" }))?.text).toBe("Dijadwalkan 7 Des 2026")
  })
  it("says a waiting item waits for its turn", () => {
    expect(scheduleLine(item({ scheduleState: "waiting" }))).toEqual({ tone: "muted", text: "Menunggu giliran" })
  })
  it("says the schedule is off", () => {
    expect(scheduleLine(item({ scheduleState: "off" }))).toEqual({ tone: "warn", text: "Jadwal otomatis mati" })
  })
  it("carries the error of a failed item", () => {
    expect(scheduleLine(item({ scheduleState: "error", scheduleError: "kunci ElevenLabs belum diisi" }))).toEqual({
      tone: "error",
      text: "Gagal dijadwalkan: kunci ElevenLabs belum diisi",
    })
  })
  it("has no line for items that are not planned", () => {
    expect(scheduleLine(item({ scheduleState: "" }))).toBeNull()
  })
  it("shows no date for a scheduled item without one", () => {
    expect(scheduleLine(item({ scheduleState: "scheduled" }))?.text).toBe("Dijadwalkan")
  })
})
