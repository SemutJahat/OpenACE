import { describe, expect, test } from "vitest"
import { avatarColor, initials } from "./AgentAvatar"

describe("AgentAvatar helpers", () => {
  test("initials", () => {
    expect(initials("Claude Opus")).toBe("CO")
    expect(initials("codex")).toBe("CO")
    expect(initials("gemini-pro")).toBe("GP")
    expect(initials("  ")).toBe("?")
  })
  test("color is stable per name", () => {
    expect(avatarColor("Penulis")).toBe(avatarColor("Penulis"))
    expect(avatarColor("Penulis")).toMatch(/^bg-/)
  })
})
