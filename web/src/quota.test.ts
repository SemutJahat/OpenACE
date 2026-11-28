import { describe, expect, it } from "vitest"
import { quotaTone, resetsIn } from "./quota"

const now = new Date("2026-11-28T12:00:00Z")

describe("resetsIn", () => {
  it("shows days, hours and minutes", () => {
    expect(resetsIn("2026-12-03T02:10:00Z", now)).toBe("4d 14h 10m")
  })
  it("shows hours and minutes", () => {
    expect(resetsIn("2026-11-28T14:05:00Z", now)).toBe("2h 5m")
  })
  it("shows minutes only", () => {
    expect(resetsIn("2026-11-28T12:45:00Z", now)).toBe("45m")
  })
  it("says under 1m for a few seconds", () => {
    expect(resetsIn("2026-11-28T12:00:30Z", now)).toBe("under 1m")
  })
  it("is empty when unknown, unreadable or past", () => {
    expect(resetsIn(undefined, now)).toBe("")
    expect(resetsIn("nope", now)).toBe("")
    expect(resetsIn("2026-11-28T11:00:00Z", now)).toBe("")
  })
})

describe("quotaTone", () => {
  it("splits at 50 and 15", () => {
    expect(quotaTone(100)).toBe("good")
    expect(quotaTone(50)).toBe("good")
    expect(quotaTone(49)).toBe("warn")
    expect(quotaTone(15)).toBe("warn")
    expect(quotaTone(14)).toBe("low")
    expect(quotaTone(0)).toBe("low")
  })
})
