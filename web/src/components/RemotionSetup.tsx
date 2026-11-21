import { useCallback, useEffect, useRef, useState } from "react"
import { getRemotion, setupRemotion, type RemotionStatus } from "../api"
import { remotionStateLabel } from "../board"

export default function RemotionSetup() {
  const [st, setSt] = useState<RemotionStatus | null>(null)
  const [error, setError] = useState("")
  const logRef = useRef<HTMLPreElement>(null)

  const load = useCallback(async () => {
    try {
      setSt(await getRemotion())
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])

  const installing = st?.state === "installing"
  useEffect(() => {
    if (!installing) return
    const id = setInterval(load, 2000)
    return () => clearInterval(id)
  }, [installing, load])

  const lines = st?.log ?? []
  useEffect(() => {
    const el = logRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [lines.length])

  async function setup() {
    setError("")
    try {
      await setupRemotion()
    } catch (e) {
      setError((e as Error).message)
    }
    await load()
  }

  return (
    <section>
      <h2>Remotion</h2>
      {error && <div className="error">{error}</div>}
      {st && (
        <>
          <p>
            <b>Node.js:</b> {st.node || "Node.js tidak ditemukan"} · <b>Status:</b>{" "}
            <span className={st.state === "ready" ? "ok" : "warn"}>{remotionStateLabel(st.state)}</span>
          </p>
          <p className="row">
            <button disabled={installing || !st.node} onClick={setup}>
              {st.state === "ready" || st.state === "outdated" || st.state === "failed" ? "Siapkan ulang" : "Siapkan Remotion"}
            </button>
          </p>
          <p className="muted">Mengunduh paket Remotion (~200 MB) dan Chrome Headless Shell (~140 MB) ke folder OpenACE.</p>
          {lines.length > 0 && (
            <pre ref={logRef} className="remotion-log">
              {lines.join("\n")}
            </pre>
          )}
        </>
      )}
    </section>
  )
}
