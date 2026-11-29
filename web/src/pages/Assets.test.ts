import { expect, test } from "vitest"
import { usedByText } from "./Assets"

test("usedByText", () => {
  expect(usedByText(0)).toBe("")
  expect(usedByText(1)).toBe("Used by 1 production; their copies stay intact.")
  expect(usedByText(2)).toBe("Used by 2 productions; their copies stay intact.")
})
