import { beforeEach, expect, test, vi } from "vitest"
import { needsYouLabel, openNewProduction, openProduction, openSetup, takePendingNewProduction, takePendingProduction, takePendingSetupStep, totalNeedsYou } from "./nav"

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

test("openSetup passes the step once", () => {
  const fn = vi.fn()
  window.addEventListener("openace:open-setup", fn)
  openSetup("keys")
  expect(fn).toHaveBeenCalledTimes(1)
  expect(takePendingSetupStep()).toBe("keys")
  expect(takePendingSetupStep()).toBeUndefined()
  openSetup()
  expect(takePendingSetupStep()).toBeUndefined()
})

test("openNewProduction leaves one request to take", () => {
  const fn = vi.fn()
  window.addEventListener("openace:open-new-production", fn)
  openNewProduction()
  expect(fn).toHaveBeenCalledTimes(1)
  expect(takePendingNewProduction()).toBe(true)
  expect(takePendingNewProduction()).toBe(false)
})

test("needsYouLabel uses the singular for one", () => {
  expect(needsYouLabel(1)).toBe("1 needs you")
  expect(needsYouLabel(3)).toBe("3 need you")
})

test("totalNeedsYou sums the counts and skips missing ones", () => {
  expect(totalNeedsYou({ productions: 2, planner: 1, visual: undefined })).toBe(3)
  expect(totalNeedsYou({})).toBe(0)
})
