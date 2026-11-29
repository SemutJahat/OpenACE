import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

type RouterModule = typeof import("./router")

let router: RouterModule
let loc: { hash: string }
let back: ReturnType<typeof vi.fn>

// A small in-memory session history: pushState/replaceState/back behave like a browser's.
beforeEach(async () => {
  loc = { hash: "" }
  const entries: { hash: string; state: unknown }[] = [{ hash: "", state: null }]
  let i = 0
  back = vi.fn(() => {
    if (i === 0) return
    i--
    loc.hash = entries[i].hash
  })
  vi.stubGlobal("window", {
    location: loc,
    history: {
      get state() {
        return entries[i].state
      },
      pushState(state: unknown, _t: string, url: string) {
        entries.length = i + 1
        entries.push({ hash: url, state })
        i++
        loc.hash = url
      },
      replaceState(state: unknown, _t: string, url: string) {
        entries[i] = { hash: url, state }
        loc.hash = url
      },
      back,
    },
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  })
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

  it("defaults to the dashboard, and the old productions hash falls back to it", () => {
    expect(router.DEFAULT_PAGE).toBe("dashboard")
    expect(router.parseHash("#/productions")).toEqual({ page: "dashboard" })
    expect(router.parseHash("#/dashboard")).toEqual({ page: "dashboard" })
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
    expect(loc.hash).toBe("")
    router.goBack({ page: "keys" })
    expect(back).toHaveBeenCalledTimes(1)
    expect(loc.hash).toBe("#/keys")
  })

  it("does not leave the app after browser Back returned to the entry page (stale depth)", () => {
    loc.hash = "#/board/x" // direct link
    router.navigate({ page: "quota" })
    window.history.back() // browser Back, on the board again
    router.goBack({ page: "dashboard" })
    expect(back).toHaveBeenCalledTimes(1) // only the browser Back above
    expect(loc.hash).toBe("#/dashboard")
  })

  it("navigating to the current hash adds no entry and does not enable back", () => {
    loc.hash = "#/quota"
    router.navigate({ page: "quota" })
    router.goBack({ page: "keys" })
    expect(back).not.toHaveBeenCalled()
    expect(loc.hash).toBe("#/keys")
  })
})
