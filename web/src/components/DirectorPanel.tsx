import { useCallback, useEffect, useRef, useState } from "react"
import {
  getDirector,
  sendDirectorMessage,
  startDirector,
  stopDirector,
  type ChatMessage,
  type DirectorInfo,
  type Profile,
} from "../api"
import { showDirectorChat } from "../board"
import { useEvents } from "../useEvents"
import Terminal from "./Terminal"

const MAX_MESSAGE = 8192

export default function DirectorPanel({
  productionId,
  profiles,
  onClose,
}: {
  productionId: string
  profiles: Profile[]
  onClose: () => void
}) {
  const [info, setInfo] = useState<DirectorInfo | null>(null)
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [error, setError] = useState("")
  const [profileId, setProfileId] = useState("")
  const [text, setText] = useState("")
  const [term, setTerm] = useState(false)
  const end = useRef<HTMLDivElement>(null)

  const load = useCallback(async () => {
    try {
      const d = await getDirector(productionId)
      setInfo(d)
      setMessages(d.messages ?? [])
    } catch (e) {
      setError((e as Error).message)
    }
  }, [productionId])

  useEffect(() => {
    load()
  }, [load])

  useEffect(() => {
    if (!profileId && profiles.length > 0) setProfileId(profiles[0].id)
  }, [profiles, profileId])

  // setelah berhenti, tawarkan profil Director sebelumnya
  const prevProfile = info?.profileId
  useEffect(() => {
    if (prevProfile && profiles.some((p) => p.id === prevProfile)) setProfileId(prevProfile)
  }, [prevProfile, profiles])

  useEvents((m) => {
    if (m.type === "chat" && m.data.productionId === productionId) {
      setMessages((cur) => (cur.some((x) => String(x.id) === String(m.data.id)) ? cur : [...cur, m.data]))
    } else if (m.type === "director" && m.data.productionId === productionId) {
      const d = m.data
      setInfo((cur) => ({
        messages: cur?.messages ?? null,
        state: d.state,
        sessionId: d.sessionId,
        profileId: d.profileId,
        startedAt: d.startedAt,
      }))
    }
  }, load)

  useEffect(() => {
    end.current?.scrollIntoView?.({ block: "end" })
  }, [messages.length])

  const act = async (fn: () => Promise<unknown>) => {
    setError("")
    try {
      await fn()
    } catch (e) {
      setError((e as Error).message)
    }
  }

  const start = () =>
    act(async () => {
      setInfo(await startDirector(productionId, profileId))
      setTerm(false)
      await load()
    })

  const state = info?.state ?? "none"
  const chat = info && showDirectorChat(state, messages.length) && (
    <div className="chat-list">
      {messages.map((m) => (
        <div key={m.id} className={`chat-msg chat-${m.author}`}>
          {m.text}
        </div>
      ))}
      {messages.length === 0 && <p className="muted">Belum ada pesan.</p>}
      <div ref={end} />
    </div>
  )

  return (
    <aside className="task-panel director-panel">
      <div className="panel-head">
        <h3>Director</h3>
        <button onClick={onClose}>Tutup</button>
      </div>
      {error && <div className="error">{error}</div>}
      {!info && !error && <p className="muted">Memuat...</p>}

      {state === "none" && chat}
      {info && state === "none" && (
        <div className="answer">
          <p className="muted">Director adalah agent yang memantau produksi ini dan bisa kamu ajak bicara.</p>
          <select value={profileId} onChange={(e) => setProfileId(e.target.value)} aria-label="Profil Director">
            {profiles.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name} ({p.model || "default"})
              </option>
            ))}
          </select>
          <button disabled={!profileId} onClick={start}>
            Mulai Director
          </button>
        </div>
      )}

      {info && state !== "none" && (
        <>
          {state === "ended" && (
            <div className="banner">
              <b>Director berhenti</b>{" "}
              <select value={profileId} onChange={(e) => setProfileId(e.target.value)} aria-label="Profil Director">
                {profiles.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name} ({p.model || "default"})
                  </option>
                ))}
              </select>{" "}
              <button disabled={!profileId} onClick={start}>
                Mulai lagi
              </button>
            </div>
          )}
          {chat}
          {state === "running" && (
            <>
              <form
                className="answer"
                onSubmit={(e) => {
                  e.preventDefault()
                  const t = text.trim()
                  if (!t) return
                  act(async () => {
                    await sendDirectorMessage(productionId, t)
                    setText("")
                  })
                }}
              >
                <textarea
                  value={text}
                  onChange={(e) => setText(e.target.value)}
                  rows={2}
                  maxLength={MAX_MESSAGE}
                  placeholder="Pesan untuk Director"
                />
                <button type="submit" disabled={!text.trim()}>
                  Kirim
                </button>
              </form>
              <div className="actions">
                <button onClick={() => setTerm((v) => !v)}>{term ? "Sembunyikan terminal" : "Lihat terminal"}</button>
                <button onClick={() => act(async () => {
                    await stopDirector(productionId)
                    await load()
                  })}>Hentikan Director</button>
              </div>
              {term && info.sessionId && (
                <div className="panel-term">
                  <Terminal key={info.sessionId} sessionId={info.sessionId} />
                </div>
              )}
            </>
          )}
        </>
      )}
    </aside>
  )
}
