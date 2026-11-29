import { useMemo, useSyncExternalStore } from "react"

export const PAGES = [
  "productions",
  "gallery",
  "planner",
  "personas",
  "copywriting",
  "visual",
  "roles",
  "teams",
  "skills",
  "assets",
  "agents",
  "quota",
  "keys",
  "image-engines",
  "voice",
  "video-tools",
  "social",
  "drive",
] as const

export type Page = (typeof PAGES)[number]
export type Route = { page: Page } | { page: "board"; id: string }

/** The page shown for an empty or unknown hash. */
export const DEFAULT_PAGE: Page = "productions"

const isPage = (s: string): s is Page => (PAGES as readonly string[]).includes(s)

/** Parse location.hash ("#/quota", "#/board/<id>") into a route; anything unknown is the default page. */
export function parseHash(hash: string): Route {
  const fallback: Route = { page: DEFAULT_PAGE }
  const path = hash.replace(/^#\/?/, "")
  const [head, ...rest] = path.split("/")
  if (head === "board") {
    if (rest.length !== 1 || rest[0] === "") return fallback
    try {
      return { page: "board", id: decodeURIComponent(rest[0]) }
    } catch {
      return fallback
    }
  }
  if (rest.length === 0 && isPage(head)) return { page: head }
  return fallback
}

export function routeHash(r: Route): string {
  return r.page === "board" ? `#/board/${encodeURIComponent(r.id)}` : `#/${r.page}`
}

// Each in-app navigation stores its position in history.state ({ oaIdx }), so goBack
// knows from the current entry (also after browser Back/Forward) whether back stays in the app.
const listeners = new Set<() => void>()
const notify = () => listeners.forEach((l) => l())

const histIdx = (): number => {
  const idx = (window.history.state as { oaIdx?: unknown } | null)?.oaIdx
  return typeof idx === "number" ? idx : 0
}

/** Go to a route as a new history entry. Navigating to the current hash is a no-op. */
export function navigate(r: Route): void {
  const hash = routeHash(r)
  if (window.location.hash === hash) return
  window.history.pushState({ oaIdx: histIdx() + 1 }, "", hash)
  notify() // pushState does not fire hashchange
}

/** Back to the previous in-app page; with none, replace the current entry with fallback (default page). */
export function goBack(fallback?: Route): void {
  if (histIdx() > 0) {
    window.history.back()
    return
  }
  window.history.replaceState({ oaIdx: 0 }, "", routeHash(fallback ?? { page: DEFAULT_PAGE }))
  notify()
}

function subscribe(cb: () => void): () => void {
  listeners.add(cb)
  window.addEventListener("hashchange", cb)
  window.addEventListener("popstate", cb)
  return () => {
    listeners.delete(cb)
    window.removeEventListener("hashchange", cb)
    window.removeEventListener("popstate", cb)
  }
}

const getHash = () => window.location.hash

/** The current route; re-renders on hashchange. */
export function useRoute(): Route {
  const hash = useSyncExternalStore(subscribe, getHash)
  return useMemo(() => parseHash(hash), [hash])
}
