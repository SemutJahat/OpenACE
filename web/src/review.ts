export interface ReviewIssue {
  role: string
  target: string
  problem: string
  fix: string
}

export interface Review {
  decision: "lolos" | "revisi"
  scores: Partial<Record<"isi" | "visual" | "teknis", number>>
  issues: ReviewIssue[]
}

const ASPECTS = ["isi", "visual", "teknis"] as const

const str = (v: unknown) => (typeof v === "string" ? v.trim() : "")

/** Toleran: JSON rusak atau keputusan tak dikenal menghasilkan null; skor dan issue yang salah dilewati. */
export function parseReview(text: string): Review | null {
  let raw: unknown
  try {
    raw = JSON.parse(text)
  } catch {
    return null
  }
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null
  const o = raw as Record<string, unknown>
  if (o.decision !== "lolos" && o.decision !== "revisi") return null
  const scores: Review["scores"] = {}
  if (o.scores && typeof o.scores === "object") {
    for (const a of ASPECTS) {
      const v = (o.scores as Record<string, unknown>)[a]
      if (typeof v === "number" && Number.isInteger(v) && v >= 1 && v <= 5) scores[a] = v
    }
  }
  const issues: ReviewIssue[] = []
  if (Array.isArray(o.issues)) {
    for (const i of o.issues) {
      if (!i || typeof i !== "object") continue
      const x = i as Record<string, unknown>
      const role = str(x.role)
      const problem = str(x.problem)
      const fix = str(x.fix)
      if (!role || !problem || !fix) continue
      issues.push({ role, target: str(x.target), problem, fix })
    }
  }
  return { decision: o.decision, scores, issues }
}

export function issuesByRole(r: Review): { role: string; issues: ReviewIssue[] }[] {
  const out: { role: string; issues: ReviewIssue[] }[] = []
  for (const i of r.issues) {
    const g = out.find((x) => x.role === i.role)
    if (g) g.issues.push(i)
    else out.push({ role: i.role, issues: [i] })
  }
  return out
}

/** Baris sama dengan yang ditulis mesin; `<target>: ` dihilangkan kalau target kosong. */
export function revisionNote(issues: ReviewIssue[]): string {
  return issues.map((i) => `- ${i.target ? `${i.target}: ` : ""}${i.problem} → ${i.fix}`).join("\n")
}
