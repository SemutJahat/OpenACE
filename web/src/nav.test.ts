import { beforeEach, expect, test, vi } from "vitest"
import { needsYouLabel, openNewProduction, openSetup, takePendingNewProduction, takePendingSetupStep, totalNeedsYou } from "./nav"
import { navigate } from "./router"

vi.mock("./router", () => ({ navigate: vi.fn(), DEFAULT_PAGE: "productions" }))

beforeEach(() => {
  vi.stubGlobal("window", new EventTarget())
  takePendingNewProduction()
  vi.mocked(navigate).mockClear()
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

test("openNewProduction goes to Productions and leaves one request to take", () => {
  const fn = vi.fn()
  window.addEventListener("openace:open-new-production", fn)
  openNewProduction()
  expect(navigate).toHaveBeenCalledWith({ page: "productions" })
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
