import { expect, test } from "vitest"
import { applySectionExample, emptyIdentity, filledCount, normalizeHex, PERSONA_EXAMPLE, validatePersona } from "./persona"

test("normalizeHex", () => {
  expect(normalizeHex("f38020")).toBe("#F38020")
  expect(normalizeHex("#abcdef")).toBe("#ABCDEF")
  expect(normalizeHex("#abc")).toBeNull()
  expect(normalizeHex("zzzzzz")).toBeNull()
})

test("validatePersona", () => {
  expect(validatePersona({ name: " ", identity: emptyIdentity() })).toEqual({ name: "Nama wajib diisi" })
  const identity = { ...emptyIdentity(), colors: [{ name: "a", hex: "#F38020", role: "" }, { name: "b", hex: "12", role: "" }] }
  expect(validatePersona({ name: "x", identity })).toEqual({ "colors.1": "Hex harus #RRGGBB" })
})

test("applySectionExample keeps filled fields", () => {
  const id = { ...emptyIdentity(), vision: "Visiku sendiri" }
  const out = applySectionExample(id, "cerita")
  expect(out.vision).toBe("Visiku sendiri")
  expect(out.mission).toBe(PERSONA_EXAMPLE.identity.mission)
  expect(out.slogan).toBe("")
  const d = applySectionExample({ ...emptyIdentity(), fonts: { heading: "Mine", body: "" } }, "desain")
  expect(d.fonts).toEqual({ heading: "Mine", body: PERSONA_EXAMPLE.identity.fonts.body })
  expect(d.colors).toHaveLength(3)
})

test("filledCount", () => {
  const empty = filledCount({ name: "Brand", description: "", identity: emptyIdentity() })
  expect(empty.filled).toBe(1)
  const full = filledCount(PERSONA_EXAMPLE)
  expect(full.filled).toBe(full.total)
})

test("example matches the spec", () => {
  expect(PERSONA_EXAMPLE.identity.slogan).toBe("Sains ringan sebelum kopimu dingin")
  expect(PERSONA_EXAMPLE.identity.audience).toBe("Pekerja 20–35 tahun yang penasaran tapi sibuk")
  expect(PERSONA_EXAMPLE.identity.colors.map((c) => c.role)).toEqual(["utama", "aksen", "latar"])
})
