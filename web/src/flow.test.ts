import { expect, test } from "vitest"
import { cleanStages, toggleAfter, unknownAfter, validateFlow } from "./flow"

const s = (id: string, after: string[] = [], role = "r") => ({ id, role, after })

test("validateFlow accepts a valid DAG", () => {
  expect(validateFlow([s("a"), s("b", ["a"]), s("c", ["a"]), s("d", ["b", "c"])])).toBeNull()
})

test("validateFlow rejects empty flow", () => {
  expect(validateFlow([])).toMatch(/stage/)
})

test("validateFlow rejects duplicate ids", () => {
  expect(validateFlow([s("a"), s("a")])).toMatch(/Duplicate/)
})

test("validateFlow rejects empty id or role", () => {
  expect(validateFlow([s("")])).toMatch(/id/)
  expect(validateFlow([s("a", [], "")])).toMatch(/role/)
})

test("validateFlow rejects unknown stage", () => {
  expect(validateFlow([s("a", ["x"])])).toMatch(/x/)
})

test("validateFlow rejects cycles and self-dependency", () => {
  expect(validateFlow([s("a", ["b"]), s("b", ["a"])])).toMatch(/cycle/)
  expect(validateFlow([s("a", ["a"])])).toMatch(/cycle/)
})

test("validateFlow trims ids consistently", () => {
  expect(validateFlow([s(" a "), s("b", ["a"])])).toBeNull()
  expect(validateFlow([s("a"), s(" a ")])).toMatch(/Duplicate/)
  expect(validateFlow([s(" a ", ["b"]), s("b", ["a"])])).toMatch(/cycle/)
})

test("cleanStages keeps stage outputs after an edit", () => {
  const edited = [
    { id: " research ", role: "researcher", after: null },
    { id: "compose ", role: "composer", after: [" research"], outputs: ["slides/*.png"] },
  ]
  expect(cleanStages(edited)).toEqual([
    { id: "research", role: "researcher", after: [] },
    { id: "compose", role: "composer", after: ["research"], outputs: ["slides/*.png"] },
  ])
})

test("toggleAfter adds and removes a known id", () => {
  expect(toggleAfter([], "a", ["a", "b"])).toEqual(["a"])
  expect(toggleAfter(["a"], "b", ["a", "b"])).toEqual(["a", "b"])
  expect(toggleAfter(["a", "b"], "a", ["a", "b"])).toEqual(["b"])
})

test("toggleAfter drops unknown, empty and duplicate ids", () => {
  expect(toggleAfter(["", "gone", "a", "a"], "b", ["a", "b"])).toEqual(["a", "b"])
  expect(toggleAfter(["", "a"], "a", ["a"])).toEqual([])
  // the result always passes the unknown-stage check
  const after = toggleAfter(["", "x"], "a", ["a"])
  expect(validateFlow([s("a"), s("b", after)])).toBeNull()
})

test("toggleAfter treats a null list as empty", () => {
  expect(toggleAfter(null, "a", ["a"])).toEqual(["a"])
})

test("unknownAfter lists ids that match no known stage, once each", () => {
  expect(unknownAfter(["a", "", "gone", "gone"], ["a", "b"])).toEqual(["", "gone"])
  expect(unknownAfter(null, ["a"])).toEqual([])
})
