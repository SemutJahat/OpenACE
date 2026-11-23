import { beforeEach, expect, test, vi } from "vitest"
import { openProduction, takePendingProduction } from "./nav"

beforeEach(() => {
  vi.stubGlobal("window", new EventTarget())
  takePendingProduction()
})

test("openProduction fires the event once", () => {
  const fn = vi.fn()
  window.addEventListener("openace:open-production", fn)
  openProduction("p1")
  expect(fn).toHaveBeenCalledTimes(1)
})

test("takePendingProduction returns the id, then null", () => {
  openProduction("p1")
  expect(takePendingProduction()).toBe("p1")
  expect(takePendingProduction()).toBeNull()
})
