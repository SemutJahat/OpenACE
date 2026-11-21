import { describe, expect, test } from "vitest"
import { isInsideTerminal } from "./sheetGuards"

/** A fake element: `closest` matches when `selector` is one of `ancestors`. */
const el = (ancestors: string[]) =>
  ({ closest: (sel: string) => (ancestors.includes(sel) ? ({} as Element) : null) }) as unknown as EventTarget

describe("isInsideTerminal", () => {
  test("true for a target inside the terminal", () => {
    expect(isInsideTerminal(el(['[data-slot="terminal"]']))).toBe(true)
  })

  test("false for a target outside the terminal", () => {
    expect(isInsideTerminal(el(['[data-slot="sheet-content"]']))).toBe(false)
  })

  test("false for null or a target without closest", () => {
    expect(isInsideTerminal(null)).toBe(false)
    expect(isInsideTerminal({} as EventTarget)).toBe(false)
  })
})
