import { beforeEach, expect, test, vi } from "vitest"
import { openNewProduction, openProduction, openSetup, takePendingNewProduction, takePendingProduction, takePendingSetupStep } from "./nav"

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
