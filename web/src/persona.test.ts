import { expect, test } from "vitest"
import { applySectionExample, emptyIdentity, filledCount, normalizeHex, normalizeIdentity, PERSONA_EXAMPLE, validatePersona } from "./persona"

test("normalizeHex", () => {
  expect(normalizeHex("f38020")).toBe("#F38020")
  expect(normalizeHex("#abcdef")).toBe("#ABCDEF")
  expect(normalizeHex("#abc")).toBeNull()
  expect(normalizeHex("zzzzzz")).toBeNull()
})

test("validatePersona", () => {
  expect(validatePersona({ name: " ", identity: emptyIdentity() })).toEqual({ name: "Name is required" })
  const identity = { ...emptyIdentity(), colors: [{ name: "a", hex: "#F38020", role: "" }, { name: "b", hex: "12", role: "" }] }
  expect(validatePersona({ name: "x", identity })).toEqual({ "colors.1": "Hex must be #RRGGBB" })
})

test("applySectionExample keeps filled fields", () => {
  const id = { ...emptyIdentity(), vision: "My own vision" }
  const out = applySectionExample({ name: "", description: "", identity: id }, "cerita")
  expect(out.identity.vision).toBe("My own vision")
  expect(out.identity.mission).toBe(PERSONA_EXAMPLE.identity.mission)
  expect(out.identity.slogan).toBe("")
  expect(out.name).toBe("")
  expect(out.description).toBe("")
  const d = applySectionExample({ name: "", description: "", identity: { ...emptyIdentity(), fonts: { heading: "Mine", body: "" } } }, "desain")
  expect(d.identity.fonts).toEqual({ heading: "Mine", body: PERSONA_EXAMPLE.identity.fonts.body })
  expect(d.identity.colors).toHaveLength(3)
})

test("applySectionExample fills empty name and description in Dasar", () => {
  const out = applySectionExample({ name: " ", description: "", identity: emptyIdentity() }, "dasar")
  expect(out.name).toBe(PERSONA_EXAMPLE.name)
  expect(out.description).toBe(PERSONA_EXAMPLE.description)
  expect(out.identity.slogan).toBe(PERSONA_EXAMPLE.identity.slogan)
  const kept = applySectionExample({ name: "My brand", description: "My description", identity: emptyIdentity() }, "dasar")
  expect(kept.name).toBe("My brand")
  expect(kept.description).toBe("My description")
})

test("filledCount", () => {
  const empty = filledCount({ name: "Brand", description: "", identity: emptyIdentity() })
  expect(empty.filled).toBe(1)
  const full = filledCount(PERSONA_EXAMPLE)
  expect(full.filled).toBe(full.total)
})

test("example matches the spec", () => {
  expect(PERSONA_EXAMPLE.identity.slogan).toBe("Easy science before your coffee gets cold")
  expect(PERSONA_EXAMPLE.identity.audience).toBe("Curious but busy workers aged 20–35")
  expect(PERSONA_EXAMPLE.identity.colors.map((c) => c.role)).toEqual(["primary", "accent", "background"])
})

test("normalizeIdentity fills nulls and missing keys", () => {
  const a = normalizeIdentity({ colors: null } as never)
  expect(a).toEqual(emptyIdentity())
  expect(normalizeIdentity({})).toEqual(emptyIdentity())
  expect(normalizeIdentity(null)).toEqual(emptyIdentity())
  const b = normalizeIdentity({ slogan: "x", fonts: { heading: "H" } as never, colors: [{ name: "a", hex: "#000000", role: "" }] })
  expect(b.slogan).toBe("x")
  expect(b.fonts).toEqual({ heading: "H", body: "" })
  expect(b.colors).toHaveLength(1)
  expect(() => filledCount({ name: "", description: "", identity: normalizeIdentity({ colors: null } as never) })).not.toThrow()
})
