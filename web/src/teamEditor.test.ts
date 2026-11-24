import { describe, expect, it } from "vitest"
import type { RoleInfo } from "./api"
import { showImageEngine } from "./teamEditor"

const role = (usesImages?: boolean): RoleInfo => ({
  id: "r",
  name: "R",
  goal: "",
  instructions: "",
  outputs: [],
  skills: [],
  defaultProfileId: "",
  inUse: false,
  usesImages,
})

describe("showImageEngine", () => {
  it("shows the field for roles that make images", () => {
    expect(showImageEngine(role(true), undefined)).toBe(true)
  })
  it("hides it for roles that do not", () => {
    expect(showImageEngine(role(false), undefined)).toBe(false)
    expect(showImageEngine(role(undefined), "")).toBe(false)
    expect(showImageEngine(undefined, undefined)).toBe(false)
  })
  it("keeps a stored engine visible", () => {
    expect(showImageEngine(role(false), "gemini")).toBe(true)
  })
})
