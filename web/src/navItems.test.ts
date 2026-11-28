import { expect, test } from "vitest"
import { NAV } from "./navItems"
import { PAGES } from "./router"

const ids = (group: string) => NAV.find((g) => g.group === group)?.items.map((i) => i.id)

test("NAV groups are in the agreed order", () => {
  expect(NAV.map((g) => g.group)).toEqual(["Overview", "Work", "Brand", "Master Data", "Crew", "AI", "Media", "Publish"])
})

test("Overview holds the dashboard and Work no longer has Productions", () => {
  expect(ids("Overview")).toEqual(["dashboard"])
  expect(ids("Work")).toEqual(["gallery", "planner"])
})

test("every page appears exactly once in NAV", () => {
  const all = NAV.flatMap((g) => g.items.map((i) => i.id))
  expect([...all].sort()).toEqual([...PAGES].sort())
  expect(new Set(all).size).toBe(all.length)
})

test("AI, Media and Publish hold the split Agents pages", () => {
  expect(ids("AI")).toEqual(["agents", "quota", "keys"])
  expect(ids("Media")).toEqual(["image-engines", "voice", "video-tools"])
  expect(ids("Publish")).toEqual(["social", "drive"])
})
