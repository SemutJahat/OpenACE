import { useCallback, useEffect, useState } from "react"
import {
  activateAsset,
  archiveAsset,
  ASSET_KINDS,
  ASSET_STATUSES,
  assetFileURL,
  buildAssetForm,
  createAsset,
  getAsset,
  listAssets,
  safeHref,
  updateAsset,
  type AssetDetail,
  type AssetInfo,
} from "../api"
import { originLabel } from "../board"
import { isAudioFile, isImageFile } from "../assets"
import { kindLabel, statusLabel } from "../labels"
import { thumbKey, useAssetThumbs } from "../useAssetThumbs"


/** Thumbnail aset: dicoba sebagai gambar dari berkas pertama; tersembunyi kalau tidak ada. */
export function AssetThumb({ asset, file, className }: { asset: AssetInfo; file?: string; className?: string }) {
  if (!file || !isImageFile(file)) return <div className={`asset-thumb empty ${className ?? ""}`}>{kindLabel(asset.kind)}</div>
  return <img className={`asset-thumb ${className ?? ""}`} src={assetFileURL(asset.id, asset.version, file)} alt={asset.name} loading="lazy" />
}

function AssetForm({
  asset,
  onDone,
  onCancel,
}: {
  asset?: AssetInfo
  onDone: () => void
  onCancel: () => void
}) {
  const [kind, setKind] = useState(asset?.kind ?? "character")
  const [name, setName] = useState(asset?.name ?? "")
  const [description, setDescription] = useState(asset?.description ?? "")
  const [tags, setTags] = useState((asset?.tags ?? []).join(", "))
  const [files, setFiles] = useState<File[]>([])
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    setBusy(true)
    try {
      const fd = buildAssetForm({ kind, name, description, tags, files })
      if (asset) await updateAsset(asset.id, fd)
      else await createAsset(fd)
      onDone()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="form" onSubmit={submit}>
      <h3>{asset ? `Edit aset (versi baru): ${asset.name}` : "Unggah aset"}</h3>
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
        <textarea value={description} onChange={(e) => setDescription(e.target.value)} rows={3} />
      </label>
      <label>
        Tag (pisahkan dengan koma)
        <input value={tags} onChange={(e) => setTags(e.target.value)} />
      </label>
      <label>
        {asset ? "File baru (opsional, membuat versi baru)" : "File (gambar atau audio, maks 25 MiB)"}
        <input type="file" multiple accept="image/*,audio/*" onChange={(e) => setFiles(Array.from(e.target.files ?? []))} required={!asset} />
      </label>
      <div className="row">
        <button type="submit" disabled={busy}>
          Simpan
        </button>
        <button type="button" onClick={onCancel}>
          Batal
        </button>
      </div>
    </form>
  )
}

function AssetDetailView({ id, onChanged, onClose }: { id: string; onChanged: () => void; onClose: () => void }) {
  const [d, setD] = useState<AssetDetail | null>(null)
  const [error, setError] = useState("")
  const [editing, setEditing] = useState(false)

  const load = useCallback(async () => {
    try {
      setD(await getAsset(id))
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [id])
  useEffect(() => {
    load()
  }, [load])

  async function act(fn: () => Promise<void>) {
    setError("")
    try {
      await fn()
      await load()
      onChanged()
    } catch (e) {
      setError((e as Error).message)
    }
  }

  if (!d) return <div className="asset-detail">{error ? <div className="error">{error}</div> : <p className="muted">Memuat...</p>}</div>
  const a = d.asset
  const versions = [...(d.versions ?? [])].sort((x, y) => y.version - x.version)
  return (
    <div className="asset-detail">
      <div className="panel-head">
        <h3>
          {a.name} <span className="badge">{kindLabel(a.kind)}</span> <span className="badge">{statusLabel(a.status)}</span>{" "}
          {a.origin && <span className="badge">{originLabel(a.origin)}</span>}
        </h3>
        <button onClick={onClose}>Tutup</button>
      </div>
      {error && <div className="error">{error}</div>}
      {a.origin === "external" && a.sourceUrl && (
        <p className="muted">
          Sumber:{" "}
          {safeHref(a.sourceUrl) ? (
            <a href={safeHref(a.sourceUrl)!} target="_blank" rel="noopener noreferrer">
              {a.sourceUrl}
            </a>
          ) : (
            a.sourceUrl
          )}
        </p>
      )}
      {a.description && <p>{a.description}</p>}
      <div className="muted">{(a.tags ?? []).map((t) => `#${t}`).join(" ")}</div>
      <div className="actions">
        {a.status !== "active" && <button onClick={() => act(() => activateAsset(a.id))}>Aktifkan</button>}
        {a.status !== "archived" && <button onClick={() => act(() => archiveAsset(a.id))}>Arsipkan</button>}
        <button onClick={() => setEditing((v) => !v)}>Edit</button>
      </div>
      {editing && (
        <AssetForm
          asset={a}
          onCancel={() => setEditing(false)}
          onDone={() => {
            setEditing(false)
            load()
            onChanged()
          }}
        />
      )}
      <h4>Versi</h4>
      {versions.map((v) => (
        <div key={v.version} className="asset-version">
          <b>v{v.version}</b> <span className="muted">{v.createdAt && new Date(v.createdAt).toLocaleString("id-ID")}</span>
          <ul className="list-plain">
            {(v.files ?? []).map((f) => {
              const url = assetFileURL(a.id, v.version, f)
              return (
                <li key={f}>
                  <a href={url} target="_blank" rel="noreferrer">
                    {f}
                  </a>
                  {isImageFile(f) && <img className="preview" src={url} alt={f} />}
                  {isAudioFile(f) && <audio className="preview" src={url} controls />}
                </li>
              )
            })}
          </ul>
        </div>
      ))}
      <h4>Dipakai oleh produksi</h4>
      <ul className="list-plain">
        {(d.productions ?? []).map((p) => (
          <li key={p.id}>
            {p.title} <span className="muted">· v{p.version}</span>
          </li>
        ))}
        {(d.productions ?? []).length === 0 && <li className="muted">Belum dipakai.</li>}
      </ul>
    </div>
  )
}

export default function Assets() {
  const [assets, setAssets] = useState<AssetInfo[]>([])
  const [kind, setKind] = useState("")
  const [status, setStatus] = useState("")
  const [q, setQ] = useState("")
  const [error, setError] = useState("")
  const [uploading, setUploading] = useState(false)
  const [open, setOpen] = useState("")
  const thumbs = useAssetThumbs(assets)

  const load = useCallback(async () => {
    try {
      const list = (await listAssets({ kind, status, q })) ?? []
      setAssets(list)
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [kind, status, q])

  useEffect(() => {
    const t = setTimeout(load, 200)
    return () => clearTimeout(t)
  }, [load])

  return (
    <div>
      <div className="board-head">
        <h2>Aset</h2>
        {!uploading && <button onClick={() => setUploading(true)}>Unggah aset</button>}
      </div>
      {error && <div className="error">{error}</div>}
      {uploading && (
        <AssetForm
          onCancel={() => setUploading(false)}
          onDone={() => {
            setUploading(false)
            load()
          }}
        />
      )}
      <div className="row filters">
        <select value={kind} onChange={(e) => setKind(e.target.value)} aria-label="Filter jenis">
          <option value="">Semua jenis</option>
          {ASSET_KINDS.map((k) => (
            <option key={k} value={k}>
              {kindLabel(k)}
            </option>
          ))}
        </select>
        <select value={status} onChange={(e) => setStatus(e.target.value)} aria-label="Filter status">
          <option value="">Status (tanpa diarsipkan)</option>
          {ASSET_STATUSES.map((s) => (
            <option key={s} value={s}>
              {statusLabel(s)}
            </option>
          ))}
        </select>
        <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Cari nama, deskripsi, tag" aria-label="Cari" />
      </div>
      <div className="split">
        <div className="left wide-left">
          <div className="asset-grid">
            {assets.map((a) => (
              <div key={a.id} className={`asset-card ${open === a.id ? "selected" : ""}`} onClick={() => setOpen(a.id)}>
                <AssetThumb asset={a} file={thumbs[thumbKey(a)]} />
                <b>{a.name}</b>
                <span className="muted">
                  {kindLabel(a.kind)} · {statusLabel(a.status)}{a.origin && a.origin !== "owner" ? ` · ${originLabel(a.origin)}` : ""}
                </span>
              </div>
            ))}
          </div>
          {assets.length === 0 && <p className="muted">Belum ada aset.</p>}
        </div>
        <div className="right">{open && <AssetDetailView key={open} id={open} onChanged={load} onClose={() => setOpen("")} />}</div>
      </div>
    </div>
  )
}
