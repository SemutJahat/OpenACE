import { describe, expect, it } from "vitest"
import { modelChoices } from "./modelChoices"

const list = [
  { id: "a", label: "A" },
  { id: "b", label: "B" },
]

describe("modelChoices", () => {
  it("returns the list unchanged for an empty current", () => {
    expect(modelChoices(list, "")).toEqual(list)
  })
  it("returns the list unchanged when current is listed", () => {
    expect(modelChoices(list, "b")).toEqual(list)
  })
  it("prepends an unlisted current", () => {
    expect(modelChoices(list, "my-model")).toEqual([{ id: "my-model", label: "my-model" }, ...list])
  })
})
