import { useCallback, useEffect, useRef, useState } from "react"
import {
  exportZipURL,
  fileURL,
  getExport,
  getYouTube,
  uploadYouTube,
  type ExportInfo,
  type UploadInfo,
  type YouTubeStatus,
} from "../api"
import { formatBytes, isUploadActive, packedLabel, platformLabel, splitUploads, uploadPercent, uploadStatusLabel, upsertUpload, youtubeLink } from "../exportView"
import { useEvents } from "../useEvents"
import ProgressBar from "./ProgressBar"

const YT = "youtube-shorts"

export default function ExportPanel({ productionId, onClose }: { productionId: string; onClose: () => void }) {
  const [info, setInfo] = useState<ExportInfo | null>(null)
  const [uploads, setUploads] = useState<UploadInfo[]>([])
  const [yt, setYt] = useState<YouTubeStatus | null>(null)
  const [title, setTitle] = useState("")
  const [privacy, setPrivacy] = useState<"private" | "unlisted">("private")
  const [kids, setKids] = useState(false)
  const [synthetic, setSynthetic] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [uploadError, setUploadError] = useState("")
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)

  const load = useCallback(async () => {
    try {
      const r = await getExport(productionId)
      setInfo(r)
      setUploads(r.uploads ?? [])
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [productionId])

  const loadYt = useCallback(async () => {
    try {
      setYt(await getYouTube())
    } catch {
      setYt(null)
    }
  }, [])

  useEffect(() => {
    load()
    loadYt()
    return () => clearTimeout(timer.current)
  }, [load, loadYt])

  // Judul dibaca ulang setiap kali paket youtube-shorts dipaketkan ulang.
  const ytPackedAt = (info?.packages ?? []).find((p) => p.platform === YT)?.manifest?.packedAt ?? ""
  useEffect(() => {
    if (!ytPackedAt) {
      setTitle("")
      return
    }
    let cancelled = false
    fetch(fileURL(productionId, `export/${YT}/title.txt`), { cache: "no-store" })
      .then((r) => (r.ok ? r.text() : ""))
      .then((t) => !cancelled && setTitle(t.trim()))
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [productionId, ytPackedAt])

  useEvents((m) => {
    if (m.type === "youtubeUpload" && m.data.productionId === productionId) {
      const u = m.data
      setUploads((cur) => upsertUpload(cur, u))
    } else if (m.type === "youtube") {
      setYt(m.data)
    } else if (m.type === "task" && m.data.productionId === productionId) {
      clearTimeout(timer.current) // paket ditulis Publisher: muat ulang ringan
      timer.current = setTimeout(load, 800)
    }
  }, () => {
    load()
    loadYt()
  })

  const active = uploads.some(isUploadActive)
  const connected = !!yt?.connected

  async function upload() {
    setBusy(true)
    setUploadError("")
    try {
      const u = await uploadYouTube(productionId, { privacy, madeForKids: kids, syntheticMedia: synthetic })
      setUploads((cur) => upsertUpload(cur, u))
    } catch (e) {
      setUploadError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const packages = info?.packages ?? []
  const { latest, older } = splitUploads(uploads)
  return (
    <aside className="task-panel export-panel">
      <div className="panel-head">
        <h3>Ekspor</h3>
        <button onClick={onClose}>Tutup</button>
      </div>
      {error && <div className="error">{error}</div>}
      {info && packages.length === 0 && <p className="muted">Belum ada paket. Paket dibuat Publisher setelah persetujuan akhir.</p>}
      {packages.map((p) => (
        <section key={p.platform} className="export-pack">
          <h4>{platformLabel(p.platform)}</h4>
          <p className={p.manifest ? "muted" : "warn"}>{packedLabel(p.manifest)}</p>
          <ul className="list">
            {(p.files ?? []).map((f) => (
              <li key={f.name}>
                <a href={fileURL(productionId, `export/${p.platform}/${f.name}`)} target="_blank" rel="noreferrer">
                  {f.name}
                </a>
                <span className="muted">{formatBytes(f.bytes)}</span>
              </li>
            ))}
            {(p.files ?? []).length === 0 && <li className="muted">Folder kosong.</li>}
          </ul>
          {p.manifest && (
            <a href={exportZipURL(productionId, p.platform)} download>
              Unduh zip
            </a>
          )}
          {p.manifest && p.platform === YT && (
            <div className="yt-upload">
              {title && (
                <p>
                  <b>Judul:</b> {title}
                </p>
              )}
              <label>
                Privasi
                <select value={privacy} onChange={(e) => setPrivacy(e.target.value as "private" | "unlisted")}>
                  <option value="private">Private</option>
                  <option value="unlisted">Unlisted</option>
                </select>
              </label>
              <label className="check">
                <input type="checkbox" checked={kids} onChange={(e) => setKids(e.target.checked)} /> Konten untuk anak
              </label>
              <label className="check">
                <input type="checkbox" checked={synthetic} onChange={(e) => setSynthetic(e.target.checked)} /> Berisi konten sintetis/AI yang realistis
              </label>
              <button onClick={upload} disabled={!connected || active || busy}>
                Unggah ke YouTube
              </button>
              {busy && <p className="muted">Memulai unggahan…</p>}
              {uploadError && <div className="error">{uploadError}</div>}
              {latest && (
                <div className="upload-item upload-latest">
                  <UploadItem u={latest} />
                </div>
              )}
              {!connected && <p className="warn">Sambungkan YouTube di halaman Agent</p>}
              <p className="muted">Proyek Google yang belum lolos audit hanya bisa mengunggah sebagai Private.</p>
            </div>
          )}
        </section>
      ))}
      {older.length > 0 && (
        <section className="export-uploads">
          <h4>Unggahan sebelumnya</h4>
          <ul className="list">
            {older.map((u) => (
              <li key={u.id} className="upload-item">
                <UploadItem u={u} />
              </li>
            ))}
          </ul>
        </section>
      )}
    </aside>
  )
}

/** Status, progres, galat, dan tautan satu unggahan YouTube. */
function UploadItem({ u }: { u: UploadInfo }) {
  return (
    <>
      <span>
        <b>{uploadStatusLabel(u.status)}</b> · {u.privacy === "unlisted" ? "Unlisted" : "Private"}
      </span>
      {isUploadActive(u) && <ProgressBar stage={uploadStatusLabel(u.status)} percent={uploadPercent(u)} />}
      {u.error && <div className="error">{u.error}</div>}
      {u.status === "done" && u.videoId && (
        <a href={youtubeLink(u.videoId)} target="_blank" rel="noreferrer">
          {youtubeLink(u.videoId)}
        </a>
      )}
    </>
  )
}
