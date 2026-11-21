import { expect, test } from "vitest"
import { newId, slug } from "./ids"

test("slug normalizes names", () => {
  expect(slug(" Riset & Naskah! ")).toBe("riset-naskah")
  expect(slug("???")).toBe("")
})

test("newId rejects empty slug and collisions", () => {
  expect(newId("???", ["a"]).error).toMatch(/kosong|huruf/)
  expect(newId("Riset Naskah", ["riset-naskah"]).error).toMatch(/sudah ada/)
  expect(newId("Baru", ["lama"])).toEqual({ id: "baru" })
})

test("newId with raw: keeps name as-is (skills) but still checks collisions", () => {
  expect(newId("my-skill", ["my-skill"], false).error).toMatch(/sudah ada/)
  expect(newId("my-skill", [], false)).toEqual({ id: "my-skill" })
})
