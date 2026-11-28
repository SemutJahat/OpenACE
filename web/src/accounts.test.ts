import { expect, test } from "vitest"
import { moveId, restLine } from "./accounts"

const hhmm = (iso: string) => iso.slice(11, 16)

test("restLine names the use, the time and the reason", () => {
  expect(restLine({ use: "image", kind: "rate", until: "2026-11-27T14:05:00Z", message: "" }, hhmm)).toBe(
    "Images: resting until 14:05 (rate limit)",
  )
  expect(restLine({ use: "tts", kind: "quota", until: "2026-11-27T15:00:00Z", message: "x" }, hhmm)).toBe(
    "Voice: resting until 15:00 (quota)",
  )
  expect(restLine({ use: "stt", kind: "refused", until: "", message: "" }, hhmm)).toBe("Speech-to-text: refused")
  expect(restLine({ use: "other", kind: "rate", until: "2026-11-27T14:05:00Z", message: "" }, hhmm)).toBe(
    "other: resting until 14:05 (rate limit)",
  )
})

test("moveId moves one step and stops at the ends", () => {
  expect(moveId(["a", "b", "c"], "b", -1)).toEqual(["b", "a", "c"])
  expect(moveId(["a", "b", "c"], "b", 1)).toEqual(["a", "c", "b"])
  expect(moveId(["a", "b", "c"], "a", -1)).toEqual(["a", "b", "c"])
  expect(moveId(["a", "b", "c"], "c", 1)).toEqual(["a", "b", "c"])
  expect(moveId(["a", "b"], "z", 1)).toEqual(["a", "b"])
})
