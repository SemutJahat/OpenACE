import { describe, expect, it } from "vitest"
import { plural } from "./plural"

describe("plural", () => {
  it("uses the singular for exactly one", () => expect(plural(1, "task")).toBe("1 task"))
  it("adds s by default", () => {
    expect(plural(0, "task")).toBe("0 tasks")
    expect(plural(3, "task")).toBe("3 tasks")
  })
  it("takes an irregular plural", () => expect(plural(2, "story", "stories")).toBe("2 stories"))
})
