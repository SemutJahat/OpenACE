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

// In-app navigations since load: lets goBack know whether history.back() stays inside the app.
let depth = 0

export function navigate(r: Route): void {
  depth++
  window.location.hash = routeHash(r)
}

export function goBack(fallback?: Route): void {
  if (depth > 0) {
    depth--
    window.history.back()
    return
  }
  navigate(fallback ?? { page: DEFAULT_PAGE })
}

function subscribe(cb: () => void): () => void {
  window.addEventListener("hashchange", cb)
  return () => window.removeEventListener("hashchange", cb)
}

const getHash = () => window.location.hash

/** The current route; re-renders on hashchange. */
export function useRoute(): Route {
  const hash = useSyncExternalStore(subscribe, getHash)
  return useMemo(() => parseHash(hash), [hash])
}
