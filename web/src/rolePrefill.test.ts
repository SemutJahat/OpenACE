import { expect, test } from "vitest"
import type { Profile, RoleInfo, Team } from "./api"
import { rolePrefill } from "./rolePrefill"

const profiles = [{ id: "p1" }, { id: "p2" }] as Profile[]
const roles = [
  { id: "a", defaultProfileId: "p2" },
  { id: "b", defaultProfileId: "p2" },
  { id: "c", defaultProfileId: "gone" },
] as RoleInfo[]
const team = (r: Record<string, string>) =>
  ({ stages: [{ role: "a" }, { role: "b" }, { role: "c" }], roles: r }) as unknown as Team

test("team profile wins over the role default", () => {
  expect(rolePrefill(team({ a: "p1" }), roles, profiles).a).toBe("p1")
})

test("role default is used when the team has none", () => {
  expect(rolePrefill(team({ a: "p1" }), roles, profiles).b).toBe("p2")
})

test("an unknown profile gives an empty string", () => {
  expect(rolePrefill(team({}), roles, profiles).c).toBe("")
  expect(rolePrefill(team({ a: "nope" }), roles, profiles).a).toBe("")
})
