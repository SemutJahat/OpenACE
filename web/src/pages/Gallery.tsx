import { useCallback, useEffect, useState } from "react"
import { exportZipURL, fileURL, getExport, getProduction, listProductions, listProfiles, type ExportPackage, type ProductionInfo, type Profile } from "../api"
import { productionStatusLabel } from "../board"
import { platformLabel } from "../exportView"
import Board from "./Board"

interface Item {
  production: ProductionInfo
  packages: ExportPackage[]
}

const MAX_ITEMS = 30

export default function Gallery() {
  const [items, setItems] = useState<Item[]>([])
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [open, setOpen] = useState("")
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState("")

  const load = useCallback(async () => {
    try {
      const [list, pr] = await Promise.all([listProductions(), listProfiles()])
      setProfiles(pr ?? [])
      const recent = (list ?? [])
        .slice()
        .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
        .slice(0, MAX_ITEMS)
      const got = await Promise.all(
        recent.map(async (p): Promise<Item> => {
          try {
            return { production: p, packages: (await getExport(p.id)).packages ?? [] }
          } catch {
            return { production: p, packages: [] }
          }
        }),
      )
      setItems(got.filter((i) => i.production.status === "done" || i.packages.length > 0))
      setError("")
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    load()
  }, [load])

  if (open) return <Board productionId={open} profiles={profiles} onBack={() => { setOpen(""); load() }} />

  return (
    <div>
      <h2>Galeri</h2>
      {error && <div className="error">{error}</div>}
      {loading && <p className="muted">Memuat...</p>}
      {!loading && items.length === 0 && !error && <p className="muted">Belum ada produksi selesai atau berpaket.</p>}
      <div className="cards">
        {items.map(({ production: p, packages }) => (
          <div className="card gallery-item" key={p.id}>
            <h3>{p.title}</h3>
            <span className={`badge prod-${p.status}`}>{productionStatusLabel(p.status)}</span>
            <GalleryMedia productionId={p.id} />
            <div className="row">
              {packages.map((k) => (
                <a key={k.platform} href={exportZipURL(p.id, k.platform)} download>
                  Zip {platformLabel(k.platform)}
                </a>
              ))}
            </div>
            <button onClick={() => setOpen(p.id)}>Buka papan</button>
          </div>
        ))}
      </div>
    </div>
  )
}

/** Video render kalau ada; kalau tidak, slide pertama. Daftar artefak dari getProduction. */
function GalleryMedia({ productionId }: { productionId: string }) {
  const [media, setMedia] = useState<{ kind: "video" | "slide"; path: string } | null>(null)
  useEffect(() => {
    let cancelled = false
    getProduction(productionId)
      .then((r) => {
        const paths = new Set((r.artifacts ?? []).map((a) => a.path))
        const slide = [...paths].filter((x) => /^slides\/[^/]+\.png$/.test(x)).sort()[0]
        const m = paths.has("renders/video.mp4")
          ? ({ kind: "video", path: "renders/video.mp4" } as const)
          : slide
            ? ({ kind: "slide", path: slide } as const)
            : null
        if (!cancelled) setMedia(m)
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [productionId])
  if (!media) return null
  if (media.kind === "video") return <video className="gallery-media" src={fileURL(productionId, media.path)} controls preload="metadata" />
  return <img className="gallery-media" src={fileURL(productionId, media.path)} alt="" />
}
