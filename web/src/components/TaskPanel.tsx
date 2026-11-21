import { useCallback, useEffect, useState } from "react"
import {
  answerTask,
  fileURL,
  getTask,
  retryTask,
  stopTask,
  type ArtifactInfo,
  type Profile,
  type TaskEvent,
} from "../api"
import { columnLabel, eventKindLabel, previewKind, type TaskInfo } from "../board"
import Terminal from "./Terminal"

function ArtifactItem({ productionId, a }: { productionId: string; a: ArtifactInfo }) {
  const [open, setOpen] = useState(false)
  const [text, setText] = useState("")
  const kind = previewKind(a.path)
  const url = fileURL(productionId, a.path, a.version)

  useEffect(() => {
    if (!open || kind !== "text") return
    let live = true
    setText("Memuat...")
    fetch(url)
      .then((r) => (r.ok ? r.text() : Promise.reject(new Error(`HTTP ${r.status}`))))
      .then((t) => live && setText(t))
      .catch((e) => live && setText(`Gagal memuat: ${(e as Error).message}`))
    return () => {
      live = false
    }
  }, [open, kind, url])

  return (
    <li className="artifact">
      <div className="artifact-head">
        <span>
          {a.path} <span className="muted">v{a.version}</span>
        </span>
        <span>
          {kind !== "none" && <button onClick={() => setOpen((o) => !o)}>{open ? "Tutup" : "Pratinjau"}</button>}{" "}
          <a href={url} target="_blank" rel="noreferrer">
            Buka
          </a>
        </span>
      </div>
      {open && kind === "text" && <pre className="preview">{text}</pre>}
      {open && kind === "image" && <img className="preview" src={url} alt={a.path} />}
      {open && kind === "audio" && <audio className="preview" src={url} controls />}
      {open && kind === "video" && <video className="preview" src={url} controls />}
    </li>
  )
}

export default function TaskPanel({
  task,
  profiles,
  artifacts,
  onClose,
}: {
  task: TaskInfo
  profiles: Profile[]
  artifacts: ArtifactInfo[]
  onClose: () => void
}) {
  const [events, setEvents] = useState<TaskEvent[]>([])
  const [error, setError] = useState("")
  const [answer, setAnswer] = useState("")
  const [profileId, setProfileId] = useState(task.profileId)

  useEffect(() => setProfileId(task.profileId), [task.id, task.profileId])

  const loadEvents = useCallback(() => {
    getTask(task.id)
      .then((r) => setEvents(r.events ?? []))
      .catch((e) => setError((e as Error).message))
  }, [task.id])

  // muat ulang riwayat saat tugas berubah (event task mengubah salah satu field ini)
  useEffect(() => {
    loadEvents()
  }, [loadEvents, task.status, task.column, task.attempt, task.note, task.outcome, task.endedAt])

  const act = async (fn: () => Promise<void>) => {
    setError("")
    try {
      await fn()
      loadEvents()
    } catch (e) {
      setError((e as Error).message)
    }
  }

  const live = !!task.sessionId && task.sessionState !== "exited" && task.sessionState !== ""
  const mine = artifacts.filter((a) => a.taskId === task.id)
  const profileName = (id: string) => profiles.find((p) => p.id === id)?.name ?? id

  return (
    <aside className="task-panel">
      <div className="panel-head">
        <h3>
          {task.roleName} <span className="muted">· percobaan {task.attempt}</span>
        </h3>
        <button onClick={onClose}>Tutup</button>
      </div>
      {error && <div className="error">{error}</div>}
      <div className="muted">
        {profileName(task.profileId) || "tanpa profil"} · {columnLabel(task.column)}
      </div>

      <div className="actions">
        {task.status === "running" && <button onClick={() => act(() => stopTask(task.id))}>Hentikan</button>}
        {["needs_you", "failed", "done"].includes(task.status) && (
          <>
            <select value={profileId} onChange={(e) => setProfileId(e.target.value)} aria-label="Profil untuk ulangi">
          {profiles.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name} ({p.model || "default"})
            </option>
          ))}
        </select>
            <button onClick={() => act(() => retryTask(task.id, profileId || undefined))}>Ulangi</button>
          </>
        )}
      </div>

      {task.sessionId ? (
        <div className="panel-term">
          <Terminal key={task.sessionId} sessionId={task.sessionId} />
        </div>
      ) : (
        <p className="muted">Belum ada sesi untuk tugas ini.</p>
      )}

      {task.outcome && (
        <p>
          <b>Hasil:</b> {task.outcome}
        </p>
      )}
      {task.note && (
        <p>
          <b>Catatan:</b> {task.note}
        </p>
      )}
      {task.question && (
        <p>
          <b>Pertanyaan agent:</b> {task.question}
        </p>
      )}
      {task.column === "butuh_kamu" && live && (
        <form
          className="answer"
          onSubmit={(e) => {
            e.preventDefault()
            const text = answer.trim()
            if (!text) return
            act(async () => {
              await answerTask(task.id, text)
              setAnswer("")
            })
          }}
        >
          <textarea value={answer} onChange={(e) => setAnswer(e.target.value)} rows={2} placeholder="Jawaban untuk agent" />
          <button type="submit" disabled={!answer.trim()}>
            Kirim jawaban
          </button>
        </form>
      )}

      <h4>Artefak</h4>
      <ul className="list-plain">
        {mine.map((a) => (
          <ArtifactItem key={`${a.path}@${a.version}`} productionId={task.productionId} a={a} />
        ))}
        {mine.length === 0 && <li className="muted">Belum ada artefak.</li>}
      </ul>

      <h4>Riwayat</h4>
      <ul className="list-plain events">
        {events.map((ev, i) => (
          <li key={i}>
            <span className="muted">{new Date(ev.at).toLocaleTimeString("id-ID")}</span> <b>{eventKindLabel(ev.kind)}</b> {ev.text}
          </li>
        ))}
        {events.length === 0 && <li className="muted">Belum ada riwayat.</li>}
      </ul>
    </aside>
  )
}
