import { useCallback, useEffect, useMemo, useReducer, useRef, useState } from "react"
import { fileURL, getProduction, type ArtifactInfo, type ProductionInfo, type Profile } from "../api"
import {
  COLUMNS,
  duration,
  emptyProgress,
  groupByColumn,
  latestArtifact,
  previewKind,
  productionStatusLabel,
  progressReducer,
  tracksProgress,
  type TaskInfo,
} from "../board"
import ProgressBar from "../components/ProgressBar"
import DirectorPanel from "../components/DirectorPanel"
import ExportPanel from "../components/ExportPanel"
import TaskPanel from "../components/TaskPanel"
import { useEvents } from "../useEvents"

export default function Board({
  productionId,
  profiles,
  onBack,
}: {
  productionId: string
  profiles: Profile[]
  onBack: () => void
}) {
  const [production, setProduction] = useState<ProductionInfo | null>(null)
  const [tasks, setTasks] = useState<TaskInfo[]>([])
  const [artifacts, setArtifacts] = useState<ArtifactInfo[]>([])
  const [selected, setSelected] = useState("")
  const [error, setError] = useState("")
  const [directorOpen, setDirectorOpen] = useState(false)
  const [exportOpen, setExportOpen] = useState(false)
  const [progress, dispatchProgress] = useReducer(progressReducer, emptyProgress)
  const [now, setNow] = useState(() => Date.now())
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)

  const load = useCallback(async () => {
    try {
      const r = await getProduction(productionId)
      setProduction(r.production)
      setTasks(r.tasks ?? [])
      setArtifacts(r.artifacts ?? [])
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [productionId])

  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000)
    return () => {
      clearInterval(id)
      clearTimeout(timer.current)
    }
  }, [])

  useEffect(() => {
    load() // muat awal, supaya halaman tidak kosong kalau WS gagal tersambung
  }, [load])

  useEvents((m) => {
    if (m.type === "task" && m.data.productionId === productionId) {
      const t = m.data
      dispatchProgress({ kind: "task", taskId: t.id, status: t.status })
      setTasks((cur) => {
        const i = cur.findIndex((x) => x.id === t.id)
        if (i < 0) return [...cur, t]
        const next = cur.slice()
        next[i] = t
        return next
      })
      // artefak tidak punya event sendiri: muat ulang ringan (debounce)
      clearTimeout(timer.current)
      timer.current = setTimeout(load, 600)
    } else if (m.type === "taskProgress") {
      if (tracksProgress(m.data.tool)) dispatchProgress({ kind: "progress", taskId: m.data.taskId, stage: m.data.stage, percent: m.data.percent })
    } else if (m.type === "production" && m.data.id === productionId) {
      setProduction(m.data)
    }
  }, load)

  const grouped = useMemo(() => groupByColumn(tasks), [tasks])
  const profile = (id: string) => profiles.find((p) => p.id === id)
  const thumb = (t: TaskInfo) => {
    const last = latestArtifact(artifacts.filter((a) => a.taskId === t.id))
    return last && previewKind(last.path) === "image" ? fileURL(productionId, last.path, last.version) : ""
  }
  const sel = tasks.find((t) => t.id === selected)

  return (
    <div className="board-page">
      <div className="board-head">
        <button onClick={onBack}>Kembali</button>
        <h2>{production?.title ?? "Produksi"}</h2>
        {production && <span className={`badge prod-${production.status}`}>{productionStatusLabel(production.status)}</span>}
        {production && <button onClick={() => { setSelected(""); setExportOpen(false); setDirectorOpen((v) => !v) }}>Director</button>}
        {production && <button onClick={() => { setSelected(""); setDirectorOpen(false); setExportOpen((v) => !v) }}>Ekspor</button>}
      </div>
      {error && <div className="error">{error}</div>}
      {!production && !error && <p className="muted">Memuat...</p>}
      {production && (
      <div className="board-body">
        <div className="board">
          {COLUMNS.map((c) => (
            <section key={c.key} className="column">
              <h3>
                {c.label} <span className="muted">{grouped[c.key].length}</span>
              </h3>
              {grouped[c.key].map((t) => {
                const p = profile(t.profileId)
                const img = thumb(t)
                return (
                  <article
                    key={t.id}
                    className={`task-card${t.id === selected ? " selected" : ""}`}
                    onClick={() => setSelected(t.id)}
                  >
                    <b>{t.roleName}</b>
                    <div className="muted">{p ? `${p.name} · ${p.model || "default"}` : "tanpa profil"}</div>
                    {duration(t, now) && <div className="muted">{duration(t, now)}</div>}
                    {t.status === "running" && progress.byTask[t.id] && <ProgressBar {...progress.byTask[t.id]} />}
                    {t.note && <div className="note">{t.note}</div>}
                    {img && <img className="thumb" src={img} alt="" />}
                  </article>
                )
              })}
            </section>
          ))}
        </div>
        {sel && <TaskPanel key={sel.id} task={sel} progress={sel.status === "running" ? progress.byTask[sel.id] : undefined} profiles={profiles} artifacts={artifacts} tasks={tasks} onClose={() => setSelected("")} />}
        {!sel && exportOpen && <ExportPanel productionId={productionId} onClose={() => setExportOpen(false)} />}
        {!sel && !exportOpen && directorOpen && <DirectorPanel productionId={productionId} profiles={profiles} onClose={() => setDirectorOpen(false)} />}
      </div>
      )}
    </div>
  )
}
