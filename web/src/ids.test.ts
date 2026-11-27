import { expect, test } from "vitest"
import { newId, slug } from "./ids"

test("slug normalizes names", () => {
  expect(slug(" Title & Video! ")).toBe("title-video")
  expect(slug("???")).toBe("")
})

test("newId rejects empty slug and collisions", () => {
  expect(newId("???", ["a"]).error).toMatch(/letters|numbers/)
  expect(newId("Title Video", ["title-video"]).error).toMatch(/already exists/)
  expect(newId("New", ["old"])).toEqual({ id: "new" })
})

test("newId with raw: keeps name as-is (skills) but still checks collisions", () => {
  expect(newId("my-skill", ["my-skill"], false).error).toMatch(/already exists/)
  expect(newId("my-skill", [], false)).toEqual({ id: "my-skill" })
})
