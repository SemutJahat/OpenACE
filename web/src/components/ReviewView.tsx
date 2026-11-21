import { useEffect, useState } from "react"
import { toast } from "sonner"
import { CheckCircledIcon, PaperPlaneIcon, UpdateIcon } from "@radix-ui/react-icons"
import { fileURL, retryTask } from "../api"
import type { TaskInfo } from "../board"
import { issuesByRole, parseReview, revisionNote, type Review } from "../review"
import { EmptyState } from "@/components/app/EmptyState"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import { cn } from "@/lib/utils"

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

  if (state === "loading")
    return (
      <div className="flex flex-col gap-3" aria-busy="true" aria-label="Memuat review">
        <Skeleton className="h-5 w-40" />
        <div className="grid grid-cols-3 gap-2">
          <Skeleton className="h-14" />
          <Skeleton className="h-14" />
          <Skeleton className="h-14" />
        </div>
        <Skeleton className="h-24 w-full" />
      </div>
    )
  if (!review) return <EmptyState icon={CheckCircledIcon} title="Belum ada review.json yang bisa dibaca." />

  const roleTask = (roleId: string) => (roleId === "reviewer" ? undefined : tasks.find((t) => t.roleId === roleId))
  const previous = ["queued", "running", "backlog"].includes(task.status)
  const pass = review.decision === "lolos"

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-sm font-medium">{previous ? "Review sebelumnya" : "Review"}</h3>
        <Badge
          variant="outline"
          className={cn(
            pass ? "border-emerald-500/30 bg-emerald-500/15 text-emerald-300" : "border-amber-500/30 bg-amber-500/15 text-amber-300",
          )}
        >
          {pass ? <CheckCircledIcon /> : <UpdateIcon />}
          <span className="sr-only">Keputusan:</span>
          {pass ? "Lolos" : "Revisi"}
        </Badge>
        {task.reviewRounds > 0 && <span className="text-xs text-muted-foreground">revisi ke-{task.reviewRounds} dari 3</span>}
      </div>

      <ul className="grid grid-cols-3 gap-2">
        {ASPECTS.map((a) => (
          <li key={a.key} className="rounded-lg border bg-card px-3 py-2">
            <div className="text-xs text-muted-foreground">{a.label}</div>
            <div className="text-lg font-semibold tabular-nums">
              {review.scores[a.key] ?? "-"}
              <span className="text-xs font-normal text-muted-foreground">/5</span>
            </div>
          </li>
        ))}
      </ul>

      {issuesByRole(review).map((g) => {
        const target = roleTask(g.role)
        return (
          <div key={g.role} className="flex flex-col gap-2 rounded-lg border bg-card p-3">
            <div className="text-sm font-medium">{target?.roleName ?? g.role}</div>
            <ul className="flex flex-col gap-1.5 text-sm">
              {g.issues.map((i, n) => (
                <li key={n} className="leading-snug">
                  {i.target && <code className="mr-1 rounded bg-muted px-1 py-0.5 font-mono text-xs">{i.target}</code>}
                  {i.problem} <span className="text-muted-foreground">→ {i.fix}</span>
                </li>
              ))}
            </ul>
            {target && openRole !== g.role && (
              <Button
                size="xs"
                variant="outline"
                className="self-start"
                onClick={() => {
                  setOpenRole(g.role)
                  setNote(revisionNote(g.issues))
                }}
              >
                Minta revisi ke {target.roleName}
              </Button>
            )}
            {target && openRole === g.role && (
              <div className="flex flex-col gap-2">
                <Textarea value={note} onChange={(e) => setNote(e.target.value)} rows={5} aria-label="Catatan revisi" />
                <div className="flex gap-2">
                  <Button
                    size="sm"
                    onClick={() =>
                      act(async () => {
                        await retryTask(target.id, undefined, note.trim() || undefined)
                        setOpenRole("")
                        toast.success(`Revisi dikirim ke ${target.roleName}`)
                      })
                    }
                  >
                    <PaperPlaneIcon />
                    Kirim revisi
                  </Button>
                  <Button size="sm" variant="ghost" onClick={() => setOpenRole("")}>
                    Batal
                  </Button>
                </div>
              </div>
            )}
          </div>
        )
      })}
    </div>
  )
}
