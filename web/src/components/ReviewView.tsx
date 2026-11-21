import { useEffect, useState } from "react"
import { fileURL, retryTask } from "../api"
import type { TaskInfo } from "../board"
import { issuesByRole, parseReview, revisionNote, type Review } from "../review"

const ASPECTS: { key: "isi" | "visual" | "teknis"; label: string }[] = [
  { key: "isi", label: "Isi" },
  { key: "visual", label: "Visual" },
  { key: "teknis", label: "Teknis" },
]

export default function ReviewView({
  task,
  tasks,
  act,
}: {
  task: TaskInfo
  tasks: TaskInfo[]
  act: (fn: () => Promise<void>) => Promise<void>
}) {
  const [review, setReview] = useState<Review | null>(null)
  const [state, setState] = useState<"loading" | "ok" | "none">("loading")
  const [openRole, setOpenRole] = useState("")
  const [note, setNote] = useState("")

  // review.json ditulis ulang tiap ronde: muat ulang saat tugas berubah
  useEffect(() => {
    let live = true
    fetch(fileURL(task.productionId, "review.json"), { cache: "no-store" })
      .then((r) => (r.ok ? r.text() : Promise.reject(new Error(`HTTP ${r.status}`))))
      .then((t) => {
        if (!live) return
        const r = parseReview(t)
        setReview(r)
        setState(r ? "ok" : "none")
      })
      .catch(() => live && setState("none"))
    return () => {
      live = false
    }
  }, [task.productionId, task.status, task.reviewRounds, task.attempt, task.note, task.endedAt])

  if (state === "loading") return <p className="muted">Memuat review...</p>
  if (!review) return <p className="muted">Belum ada review.json yang bisa dibaca.</p>

  const roleTask = (roleId: string) => (roleId === "reviewer" ? undefined : tasks.find((t) => t.roleId === roleId))
  const previous = ["queued", "running", "backlog"].includes(task.status)

  return (
    <div className="review-view">
      <h4>{previous ? "Review sebelumnya" : "Review"}</h4>
      <p>
        <b>Keputusan:</b> {review.decision === "lolos" ? "Lolos" : "Revisi"}
        {task.reviewRounds > 0 && <span className="muted"> · revisi ke-{task.reviewRounds} dari 3</span>}
      </p>
      <ul className="list-plain review-scores">
        {ASPECTS.map((a) => (
          <li key={a.key}>
            {a.label}: <b>{review.scores[a.key] ?? "-"}</b>/5
          </li>
        ))}
      </ul>
      {issuesByRole(review).map((g) => {
        const target = roleTask(g.role)
        return (
          <div key={g.role} className="review-role">
            <b>{target?.roleName ?? g.role}</b>
            <ul className="list-plain">
              {g.issues.map((i, n) => (
                <li key={n}>
                  {i.target && <code>{i.target}</code>} {i.problem} <span className="muted">→ {i.fix}</span>
                </li>
              ))}
            </ul>
            {target && openRole !== g.role && (
              <button
                onClick={() => {
                  setOpenRole(g.role)
                  setNote(revisionNote(g.issues))
                }}
              >
                Minta revisi ke {target.roleName}
              </button>
            )}
            {target && openRole === g.role && (
              <div className="answer">
                <textarea value={note} onChange={(e) => setNote(e.target.value)} rows={5} aria-label="Catatan revisi" />
                <div className="row">
                  <button
                    onClick={() =>
                      act(async () => {
                        await retryTask(target.id, undefined, note.trim() || undefined)
                        setOpenRole("")
                      })
                    }
                  >
                    Kirim revisi
                  </button>
                  <button onClick={() => setOpenRole("")}>Batal</button>
                </div>
              </div>
            )}
          </div>
        )
      })}
    </div>
  )
}
