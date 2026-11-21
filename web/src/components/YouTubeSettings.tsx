import { useCallback, useEffect, useState } from "react"
import { connectYouTube, deleteYouTubeClient, disconnectYouTube, getYouTube, saveYouTubeClient, type YouTubeStatus } from "../api"
import { useEvents } from "../useEvents"

export default function YouTubeSettings() {
  const [st, setSt] = useState<YouTubeStatus | null>(null)
  const [clientId, setClientId] = useState("")
  const [secret, setSecret] = useState("")
  const [error, setError] = useState("")

  const load = useCallback(async () => {
    try {
      setSt(await getYouTube())
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])
  useEvents((m) => {
    if (m.type === "youtube") setSt(m.data)
  }, load)

  async function act(fn: () => Promise<unknown>) {
    setError("")
    try {
      await fn()
    } catch (e) {
      setError((e as Error).message)
    }
    setSecret("") // rahasia tidak disimpan di UI setelah dikirim
    await load()
  }

  async function connect() {
    setError("")
    try {
      const r = await connectYouTube()
      window.open(r.authUrl, "_blank", "noopener")
    } catch (e) {
      setError((e as Error).message)
    }
  }

  const save = () =>
    act(async () => {
      await saveYouTubeClient(clientId.trim(), secret.trim())
      setClientId("")
    })

  return (
    <section>
      <h2>YouTube</h2>
      <ol>
        <li>Buka Google Cloud Console, buat proyek, lalu aktifkan YouTube Data API v3.</li>
        <li>Buat OAuth consent screen dan tambahkan akunmu sebagai test user.</li>
        <li>Buat OAuth client dengan tipe Desktop app, lalu tempel Client ID dan Client Secret di bawah.</li>
      </ol>
      {error && <div className="error">{error}</div>}
      <p className={st?.connected ? "ok" : "warn"}>
        {st?.connected ? `Tersambung ke kanal ${st.channel}` : "Belum tersambung"}
      </p>
      {st?.clientSet && <p className="muted">Client ID: {st.clientId}</p>}
      <div className="form">
        <label>
          Client ID
          <input value={clientId} onChange={(e) => setClientId(e.target.value)} autoComplete="off" placeholder={st?.clientSet ? "Ganti Client ID" : "xxx.apps.googleusercontent.com"} />
        </label>
        <label>
          Client Secret
          <input type="password" autoComplete="off" value={secret} onChange={(e) => setSecret(e.target.value)} placeholder={st?.clientSet ? "Ganti secret" : "Tempel secret"} />
        </label>
        <span className="row">
          <button disabled={!clientId.trim() || !secret.trim()} onClick={save}>
            Simpan
          </button>
          <button disabled={!st?.clientSet} onClick={() => act(deleteYouTubeClient)}>
            Hapus
          </button>
          <button disabled={!st?.clientSet || st.connected} onClick={connect}>
            Sambungkan
          </button>
          <button disabled={!st?.connected} onClick={() => act(disconnectYouTube)}>
            Putuskan
          </button>
        </span>
      </div>
      <p className="muted">Consent screen dalam mode Testing membuat sambungan kedaluwarsa setelah 7 hari.</p>
    </section>
  )
}
