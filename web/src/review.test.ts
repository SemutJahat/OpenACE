import { expect, test } from "vitest"
import { issuesByRole, parseReview, revisionNote } from "./review"

const good = JSON.stringify({
  decision: "revisi",
  scores: { isi: 4, visual: 2, teknis: 5 },
  issues: [
    { role: "designer", target: "design/s3.png", problem: "karakter berbeda", fix: "buat ulang s3" },
    { role: "writer", problem: "hook lemah", fix: "tulis ulang hook" },
    { role: "designer", target: "design/s4.png", problem: "teks terpotong", fix: "kecilkan font" },
  ],
})

test("parseReview reads a valid review", () => {
  const r = parseReview(good)!
  expect(r.decision).toBe("revisi")
  expect(r.scores).toEqual({ isi: 4, visual: 2, teknis: 5 })
  expect(r.issues).toHaveLength(3)
  expect(r.issues[1]).toEqual({ role: "writer", target: "", problem: "hook lemah", fix: "tulis ulang hook" })
})

test("parseReview returns null for broken input", () => {
  expect(parseReview("bukan json")).toBeNull()
  expect(parseReview("[]")).toBeNull()
  expect(parseReview("null")).toBeNull()
  expect(parseReview('{"decision":"mungkin"}')).toBeNull()
})

test("parseReview ignores bad fields", () => {
  const r = parseReview(
    JSON.stringify({
      decision: "lolos",
      scores: { isi: 9, visual: 3.5, teknis: "5", lain: 2 },
      issues: [{ role: "writer", problem: "", fix: "x" }, "x", { role: "writer", problem: "p", fix: "f" }],
    }),
  )!
  expect(r.scores).toEqual({})
  expect(r.issues).toEqual([{ role: "writer", target: "", problem: "p", fix: "f" }])
  expect(parseReview('{"decision":"lolos"}')!.issues).toEqual([])
})

test("issuesByRole groups in first-seen order", () => {
  const g = issuesByRole(parseReview(good)!)
  expect(g.map((x) => x.role)).toEqual(["designer", "writer"])
  expect(g[0].issues).toHaveLength(2)
})

test("revisionNote uses the machine line format", () => {
  const g = issuesByRole(parseReview(good)!)
  expect(revisionNote(g[0].issues)).toBe(
    "- design/s3.png: karakter berbeda → buat ulang s3\n- design/s4.png: teks terpotong → kecilkan font",
  )
  expect(revisionNote(g[1].issues)).toBe("- hook lemah → tulis ulang hook")
})
