import { useCallback, useEffect, useState } from "react"
import {
  createSession,
  killSession,
  listProfiles,
  listSessions,
  openEvents,
  type Profile,
  type SessionInfo,
} from "../api"
import Terminal from "../components/Terminal"

export default function Sessions() {
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [sessions, setSessions] = useState<SessionInfo[]>([])
  const [selected, setSelected] = useState("")
  const [error, setError] = useState("")
  const [profileId, setProfileId] = useState("")
  const [dir, setDir] = useState("")
  const [prompt, setPrompt] = useState("")

  const load = useCallback(async () => {
    try {
      const [p, s] = await Promise.all([listProfiles(), listSessions()])
      setProfiles(p ?? [])
      setSessions(s ?? [])
      setProfileId((cur) => cur || (p?.[0]?.id ?? ""))
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])

  useEffect(() => {
    load()
  }, [load])

  useEffect(() => {
    let ws: WebSocket | null = null
    let timer: ReturnType<typeof setTimeout> | undefined
    let closed = false
    let first = true
    const connect = () => {
      ws = openEvents((s) =>
        setSessions((cur) => {
          const i = cur.findIndex((x) => x.id === s.id)
          if (i < 0) return [s, ...cur]
          const next = cur.slice()
          next[i] = s
          return next
        }),
      )
      ws.onopen = () => {
        if (first) {
          first = false
          return
        }
        listSessions()
          .then((s) => setSessions(s ?? []))
          .catch((e) => setError((e as Error).message))
      }
      ws.onclose = () => {
        if (!closed) timer = setTimeout(connect, 2000)
      }
    }
    connect()
    return () => {
      closed = true
      clearTimeout(timer)
      ws?.close()
    }
  }, [])

  async function start(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    try {
      const s = await createSession({
        profileId,
        dir: dir || undefined,
        prompt: prompt || undefined,
      })
      setSessions((cur) => (cur.some((x) => x.id === s.id) ? cur : [s, ...cur]))
      setSelected(s.id)
      setPrompt("")
    } catch (err) {
      setError((err as Error).message)
    }
  }

  async function kill(id: string) {
    setError("")
    try {
      await killSession(id)
    } catch (err) {
      setError((err as Error).message)
    }
  }

  const profileName = (id: string) => profiles.find((p) => p.id === id)?.name ?? id

  return (
    <div className="split">
      <div className="left">
        <h2>Sesi</h2>
        {error && <div className="error">{error}</div>}
        <h3>Mulai sesi</h3>
        <form className="form" onSubmit={start}>
          <label>
            Profil
            <select value={profileId} onChange={(e) => setProfileId(e.target.value)} required>
              {profiles.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </select>
          </label>
          <label>
            Folder (opsional)
            <input value={dir} onChange={(e) => setDir(e.target.value)} />
          </label>
          <label>
            Prompt (opsional)
            <textarea value={prompt} onChange={(e) => setPrompt(e.target.value)} rows={3} />
          </label>
          <button type="submit" disabled={!profileId}>
            Mulai
          </button>
        </form>

        <ul className="list">
          {sessions.map((s) => (
            <li key={s.id} className={s.id === selected ? "selected" : ""} onClick={() => setSelected(s.id)}>
              <span>
                <span className={`badge state-${s.state}`}>{s.state}</span> {profileName(s.profileId)}
                <span className="muted"> · {s.dir}</span>
              </span>
              {s.state !== "exited" && (
                <button
                  onClick={(e) => {
                    e.stopPropagation()
                    kill(s.id)
                  }}
                >
                  Hentikan
                </button>
              )}
            </li>
          ))}
          {sessions.length === 0 && <li className="muted">Belum ada sesi.</li>}
        </ul>
      </div>
      <div className="right">
        {selected ? <Terminal key={selected} sessionId={selected} /> : <p className="muted">Pilih sesi untuk membuka terminal.</p>}
      </div>
    </div>
  )
}
