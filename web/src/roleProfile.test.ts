import { expect, test } from "vitest"
import { roleProfile } from "./roleProfile"

const profiles = [{ id: "p1" }, { id: "p2" }]

test("roleProfile skips empty strings at every step", () => {
  // A built-in role with defaultProfileId "" and a team without a profile: the first profile.
  expect(roleProfile("researcher", {}, { roles: { researcher: "" } }, [{ id: "researcher", defaultProfileId: "" }], profiles)).toBe("p1")
  expect(roleProfile("researcher", { researcher: "" }, { roles: null }, [], profiles)).toBe("p1")
})

test("roleProfile order: chosen, team, role default, first profile", () => {
  const roles = [{ id: "r", defaultProfileId: "pr" }]
  expect(roleProfile("r", { r: "pc" }, { roles: { r: "pt" } }, roles, profiles)).toBe("pc")
  expect(roleProfile("r", {}, { roles: { r: "pt" } }, roles, profiles)).toBe("pt")
  expect(roleProfile("r", {}, { roles: { r: "" } }, roles, profiles)).toBe("pr")
  expect(roleProfile("r", {}, undefined, [], profiles)).toBe("p1")
  expect(roleProfile("r", {}, undefined, [], [])).toBe("")
})
