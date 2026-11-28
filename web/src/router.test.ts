import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

type RouterModule = typeof import("./router")

let router: RouterModule
let loc: { hash: string }
let back: ReturnType<typeof vi.fn>

beforeEach(async () => {
  loc = { hash: "" }
  back = vi.fn()
  vi.stubGlobal("window", {
    location: loc,
    history: { back },
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  })
  // Fresh module per test so the in-app depth counter starts at 0.
  vi.resetModules()
  router = await import("./router")
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe("parseHash", () => {
  it("falls back to the default page for empty hashes", () => {
    for (const h of ["", "#", "#/"]) expect(router.parseHash(h)).toEqual({ page: router.DEFAULT_PAGE })
  })

  it("parses a page", () => {
    expect(router.parseHash("#/quota")).toEqual({ page: "quota" })
  })

  it("parses a board id", () => {
    expect(router.parseHash("#/board/abc%2F1")).toEqual({ page: "board", id: "abc/1" })
  })

  it("falls back for unknown or malformed hashes", () => {
    for (const h of ["#/board/", "#/sessions", "#xyz", "#/board/%E0%A4%A"]) {
      expect(router.parseHash(h)).toEqual({ page: router.DEFAULT_PAGE })
    }
  })
})

describe("routeHash", () => {
  it("round-trips every page and a board id", () => {
    const routes: import("./router").Route[] = [
      ...router.PAGES.map((page) => ({ page })),
      { page: "board", id: "a b/c?d#e" },
    ]
    for (const r of routes) expect(router.parseHash(router.routeHash(r))).toEqual(r)
    expect(router.routeHash({ page: "quota" })).toBe("#/quota")
    expect(router.routeHash({ page: "board", id: "x/y" })).toBe("#/board/x%2Fy")
  })
})

describe("goBack", () => {
  it("navigates to the default page when nothing in-app came before", () => {
    router.goBack()
    expect(loc.hash).toBe(router.routeHash({ page: router.DEFAULT_PAGE }))
    expect(back).not.toHaveBeenCalled()
  })

  it("navigates to the given fallback", () => {
    router.goBack({ page: "quota" })
    expect(loc.hash).toBe("#/quota")
  })

  it("uses history.back after an in-app navigate, once", () => {
    router.navigate({ page: "voice" })
    expect(loc.hash).toBe("#/voice")
    router.goBack()
    expect(back).toHaveBeenCalledTimes(1)
    router.goBack({ page: "keys" })
    expect(back).toHaveBeenCalledTimes(1)
    expect(loc.hash).toBe("#/keys")
  })
})
