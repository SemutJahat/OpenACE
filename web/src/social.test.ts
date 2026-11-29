import { expect, test } from "vitest"
import type { SocialAccount } from "./api"
import { defaultChannel, groupByPlatform } from "./social"

const yt = (id: string, personaId: string, connected: boolean): SocialAccount => ({
  id,
  platform: "youtube",
  name: id,
  handle: "",
  url: "",
  personaId,
  personaName: "",
  externalId: "",
  connected,
})
const ig: SocialAccount = { ...yt("ig", "b", false), platform: "instagram" }
const other = yt("x", "other", true)

test("defaultChannel mirrors the server's default pick", () => {
  const cases: [string, SocialAccount[], string | undefined, string][] = [
    ["one connected", [yt("a", "b", true), other], "b", "a"],
    ["connected and disconnected", [yt("a", "b", false), yt("c", "b", true), other], "b", "c"],
    ["two connected", [yt("a", "b", true), yt("c", "b", true)], "b", ""],
    ["none for the brand", [other, ig], "b", ""],
    ["no brand", [yt("a", "", true)], undefined, ""],
    ["empty brand", [yt("a", "", true)], "", ""],
    ["nothing connected", [yt("a", "b", false), ig], "b", ""],
    ["nothing at all", [], undefined, ""],
  ]
  for (const [name, accts, persona, want] of cases) expect(defaultChannel(accts, persona), name).toBe(want)
})

test("groupByPlatform always has the four platforms", () => {
  expect(groupByPlatform([])).toEqual({ youtube: [], instagram: [], facebook: [], tiktok: [] })
  const g = groupByPlatform([yt("a", "", true), ig, yt("c", "", false)])
  expect(g.youtube.map((a) => a.id)).toEqual(["a", "c"])
  expect(g.instagram).toEqual([ig])
  expect(g.facebook).toEqual([])
})
