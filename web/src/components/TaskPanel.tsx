import { useCallback, useEffect, useState } from "react"
import {
  answerTask,
  approveTask,
  fileURL,
  getTask,
  parseTags,
  safeHref,
  retryTask,
  saveArtifactAsAsset,
  stopTask,
  ASSET_KINDS,
  type ArtifactInfo,
  type Profile,
  type TaskEvent,
} from "../api"
import {
  canAnswer,
  canApprove,
  columnLabel,
  eventKindLabel,
  outcomeLabel,
  previewKind,
  retryProfile,
  waitingInTerminal,
  type TaskInfo,
} from "../board"
import { kindLabel } from "../labels"
import ReviewView from "./ReviewView"
import ProgressBar from "./ProgressBar"
import Terminal from "./Terminal"

// Batas jawaban di server adalah 8 KiB (byte); batas karakter ini hanya penahan awal.
const MAX_ANSWER = 8192

function SaveAssetForm({ productionId, a, onDone }: { productionId: string; a: ArtifactInfo; onDone: () => void }) {
  const base = a.path.split("/").pop() ?? a.path
  const [kind, setKind] = useState(previewKind(a.path) === "audio" ? "audio" : "character")
  const [name, setName] = useState(base.replace(/\.[^.]+$/, ""))
  const [description, setDescription] = useState("")
  const [tags, setTags] = useState("")
  const [error, setError] = useState("")
  const [saved, setSaved] = useState(false)

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    try {
      await saveArtifactAsAsset(productionId, { path: a.path, kind, name: name.trim(), description, tags: parseTags(tags) })
      setSaved(true)
    } catch (err) {
      setError((err as Error).message)
    }
  }

  if (saved)
    return (
      <p className="ok">
        Tersimpan ke aset. <button onClick={onDone}>Tutup</button>
      </p>
    )
  return (
    <form className="form save-asset" onSubmit={submit}>
      {error && <div className="error">{error}</div>}
      <label>
        Jenis
        <select value={kind} onChange={(e) => setKind(e.target.value)}>
          {ASSET_KINDS.map((k) => (
            <option key={k} value={k}>
              {kindLabel(k)}
            </option>
          ))}
        </select>
      </label>
      <label>
        Nama
        <input value={name} onChange={(e) => setName(e.target.value)} required />
      </label>
      <label>
        Deskripsi
        <input value={description} onChange={(e) => setDescription(e.target.value)} />
      </label>
      <label>
        Tag (pisahkan dengan koma)
        <input value={tags} onChange={(e) => setTags(e.target.value)} />
      </label>
      <div className="row">
        <button type="submit">Simpan</button>
        <button type="button" onClick={onDone}>
          Batal
        </button>
      </div>
    </form>
  )
}

function ArtifactItem({ productionId, a }: { productionId: string; a: ArtifactInfo }) {
  const [open, setOpen] = useState(false)
  const [saving, setSaving] = useState(false)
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
          {a.source?.url && (
            <>
              {" "}
              {safeHref(a.source.url) ? (
                <a className="badge" href={safeHref(a.source.url)!} target="_blank" rel="noopener noreferrer" title={a.source.creator}>
                  dari luar
                </a>
              ) : (
                <span className="badge" title={a.source.url}>
                  dari luar
                </span>
              )}
            </>
          )}
          {a.origin === "upload" && (
            <>
              {" "}
              <span className="badge">unggahan</span>
            </>
          )}
        </span>
        <span>
          {kind !== "none" && <button onClick={() => setOpen((o) => !o)}>{open ? "Tutup" : "Pratinjau"}</button>}{" "}
          {(kind === "image" || kind === "audio") && <button onClick={() => setSaving((v) => !v)}>Simpan ke aset</button>}{" "}
          <a href={url} target="_blank" rel="noreferrer">
            Buka
          </a>
        </span>
      </div>
      {saving && <SaveAssetForm productionId={productionId} a={a} onDone={() => setSaving(false)} />}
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
  tasks,
  progress,
  onClose,
}: {
  task: TaskInfo
  tasks: TaskInfo[]
  progress?: { stage: string; percent: number }
  profiles: Profile[]
  artifacts: ArtifactInfo[]
  onClose: () => void
}) {
  const [events, setEvents] = useState<TaskEvent[]>([])
  const [error, setError] = useState("")
  const [answer, setAnswer] = useState("")
  const [retryNote, setRetryNote] = useState("")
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

      {progress && <ProgressBar stage={progress.stage} percent={progress.percent} />}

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
            <button
              onClick={() =>
                act(async () => {
                  await retryTask(task.id, retryProfile(task, profileId), retryNote.trim() || undefined)
                  setRetryNote("")
                })
              }
            >
              Ulangi
            </button>
          </>
        )}
        {canApprove(task) && <button onClick={() => act(async () => void (await approveTask(task.id)))}>Setujui</button>}
      </div>
      {["needs_you", "failed", "done"].includes(task.status) && (
        <label className="retry-note">
          Catatan untuk percobaan berikutnya (opsional)
          <textarea value={retryNote} onChange={(e) => setRetryNote(e.target.value)} rows={2} maxLength={MAX_ANSWER} />
        </label>
      )}
      {task.awaitingApproval && <div className="banner">Menunggu persetujuan akhir</div>}

      {task.sessionId ? (
        <div className="panel-term">
          <Terminal key={task.sessionId} sessionId={task.sessionId} />
        </div>
      ) : (
        <p className="muted">Belum ada sesi untuk tugas ini.</p>
      )}

      {task.outcome && (
        <p>
          <b>Hasil:</b> {outcomeLabel(task.outcome)}
        </p>
      )}
      {task.note && (
        <p>
          <b>Catatan:</b> {task.note}
        </p>
      )}
      {task.retryNote && (
        <p className="retry-note-shown">
          <b>Catatan percobaan ini:</b> {task.retryNote}
        </p>
      )}
      {task.question && (
        <p>
          <b>Pertanyaan agent:</b> {task.question}
        </p>
      )}
      {waitingInTerminal(task) && <p className="muted">Agent menunggu di terminal. Ketik jawabannya di terminal di atas.</p>}
      {canAnswer(task) && (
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
          <textarea
            value={answer}
            onChange={(e) => setAnswer(e.target.value)}
            rows={2}
            maxLength={MAX_ANSWER}
            placeholder="Jawaban untuk agent"
          />
          <button type="submit" disabled={!answer.trim()}>
            Kirim jawaban
          </button>
        </form>
      )}

      {task.roleId === "reviewer" && <ReviewView task={task} tasks={tasks} act={act} />}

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
