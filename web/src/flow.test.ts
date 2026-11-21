import { expect, test } from "vitest"
import { cleanStages, validateFlow } from "./flow"

const s = (id: string, after: string[] = [], role = "r") => ({ id, role, after })

test("validateFlow accepts a valid DAG", () => {
  expect(validateFlow([s("a"), s("b", ["a"]), s("c", ["a"]), s("d", ["b", "c"])])).toBeNull()
})

test("validateFlow rejects empty flow", () => {
  expect(validateFlow([])).toMatch(/tahap/)
})

test("validateFlow rejects duplicate ids", () => {
  expect(validateFlow([s("a"), s("a")])).toMatch(/ganda/)
})

test("validateFlow rejects empty id or role", () => {
  expect(validateFlow([s("")])).toMatch(/id/)
  expect(validateFlow([s("a", [], "")])).toMatch(/peran/)
})

test("validateFlow rejects unknown stage", () => {
  expect(validateFlow([s("a", ["x"])])).toMatch(/x/)
})

test("validateFlow rejects cycles and self-dependency", () => {
  expect(validateFlow([s("a", ["b"]), s("b", ["a"])])).toMatch(/siklus/)
  expect(validateFlow([s("a", ["a"])])).toMatch(/siklus/)
})

test("validateFlow trims ids consistently", () => {
  expect(validateFlow([s(" a "), s("b", ["a"])])).toBeNull()
  expect(validateFlow([s("a"), s(" a ")])).toMatch(/ganda/)
  expect(validateFlow([s(" a ", ["b"]), s("b", ["a"])])).toMatch(/siklus/)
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
