import { useCallback, useEffect, useRef, useState } from "react"
import { getPrereqs, installYtdlp, RISK_TEXT, type Prereqs } from "../api"
import { prereqLabel } from "../board"

const FFMPEG_SOURCE: Record<string, string> = { system: "sistem", remotion: "bawaan Remotion" }

export default function ClonerPrereqs() {
  const [st, setSt] = useState<Prereqs | null>(null)
  const [error, setError] = useState("")
  const [confirming, setConfirming] = useState(false)
  const logRef = useRef<HTMLPreElement>(null)
  // Setelah 202 server bisa baru beralih ke "installing" sebentar kemudian: pantau sampai selesai.
  const [watching, setWatching] = useState(false)
  const watch = useRef({ seen: false, polls: 0 })

  const load = useCallback(async () => {
    try {
      setSt(await getPrereqs())
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])

  const installing = st?.ytdlp.state === "installing" || watching
  const state = st?.ytdlp.state
  useEffect(() => {
    if (!watching) return
    const w = watch.current
    if (state === "installing") w.seen = true
    // selesai: sudah terlihat installing lalu ready/failed, atau 10 polling tanpa pernah installing
    if ((w.seen && (state === "ready" || state === "failed")) || (!w.seen && w.polls >= 10)) {
      setWatching(false)
      return
    }
    const id = setTimeout(() => {
      w.polls++
      load()
    }, 1000)
    return () => clearTimeout(id)
  }, [watching, state, st, load])

  const lines = st?.ytdlp.log ?? []
  useEffect(() => {
    const el = logRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [lines.length])

  async function install() {
    setConfirming(false)
    setError("")
    try {
      await installYtdlp()
      watch.current = { seen: false, polls: 0 }
      setWatching(true)
    } catch (e) {
      setError((e as Error).message)
    }
    await load()
  }

  const y = st?.ytdlp
  const f = st?.ffmpeg
  const installed = y && y.path !== ""
  return (
    <section>
      <h2>Prasyarat Cloner</h2>
      {error && <div className="error">{error}</div>}
      {st && y && f && (
        <>
          <h3>yt-dlp</h3>
          <p>
            <b>Status:</b> <span className={y.state === "ready" ? "ok" : "warn"}>{prereqLabel(y.state)}</span>
            {installed && (
              <>
                {" "}
                · {y.version && `v${y.version} · `}
                {y.managed ? "terkelola OpenACE" : "dari sistem"}
              </>
            )}
          </p>
          {installed && <p className="muted">{y.path}</p>}
          <p className="row">
            <button disabled={installing} onClick={() => setConfirming(true)}>
              {y.managed ? "Perbarui yt-dlp" : "Pasang yt-dlp"}
            </button>
          </p>
          {confirming && (
            <div className="confirm" role="dialog" aria-label="Konfirmasi pasang yt-dlp">
              <p>
                OpenACE akan mengunduh yt-dlp dari rilis resmi yt-dlp di GitHub (sekitar 35 MB) ke folder OpenACE.
              </p>
              <p className="warn">{RISK_TEXT}</p>
              <div className="row">
                <button onClick={install}>{y.managed ? "Unduh dan perbarui" : "Unduh dan pasang"}</button>
                <button type="button" onClick={() => setConfirming(false)}>
                  Batal
                </button>
              </div>
            </div>
          )}
          {lines.length > 0 && (
            <pre ref={logRef} className="remotion-log">
              {lines.join("\n")}
            </pre>
          )}

          <h3>ffmpeg</h3>
          {f.path ? (
            <p>
              <span className="ok">Ditemukan</span> · {FFMPEG_SOURCE[f.source] ?? f.source}
              <span className="muted"> · {f.path}</span>
            </p>
          ) : (
            <p className="warn">
              Tidak ditemukan: meta dan subtitle tetap bisa, tetapi video terbaik dan transkripsi audio butuh ffmpeg (mis.{" "}
              <code>brew install ffmpeg</code>) atau Remotion yang sudah disiapkan.
            </p>
          )}
        </>
      )}
    </section>
  )
}
