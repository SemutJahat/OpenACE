import { useCallback, useEffect, useState } from "react"
import { exportZipURL, fileURL, getDriveArchive, getExport, getProduction, listProductions, listProfiles, type ExportPackage, type ProductionInfo, type Profile } from "../api"
import { DownloadIcon, ExternalLinkIcon, ImageIcon } from "@radix-ui/react-icons"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"
import { EmptyState } from "@/components/app/EmptyState"
import { PageHeader } from "@/components/app/PageHeader"
import { StatusBadge } from "@/components/app/StatusBadge"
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
    <div data-ui className="mx-auto max-w-6xl">
      <PageHeader title="Gallery" description="Finished videos and export packages, by platform." />
      {error && (
        <Alert variant="destructive" className="mb-4">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      {loading && (
        <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-4">
          {[0, 1, 2, 3].map((i) => (
            <Skeleton key={i} className="aspect-[9/16] rounded-xl" />
          ))}
        </div>
      )}
      {!loading && items.length === 0 && !error && (
        <EmptyState icon={ImageIcon} title="Gallery is empty" description="No finished or packaged productions yet." />
      )}
      <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-4">
        {items.map(({ production: p, packages }) => (
          <Card key={p.id} className="min-w-0 gap-0 overflow-hidden py-0">
            <div className="aspect-[9/16] bg-muted">
              <GalleryMedia productionId={p.id} />
            </div>
            <div className="grid min-w-0 grid-cols-1 gap-2 p-3">
              <div className="flex min-w-0 items-start justify-between gap-2">
                <div className="min-w-0 flex-1 truncate text-sm font-medium" title={p.title}>
                  {p.title}
                </div>
                <StatusBadge kind="production" status={p.status} className="shrink-0" />
              </div>
              {packages.length > 0 && (
                <div className="flex flex-wrap gap-1.5">
                  {packages.map((k) => (
                    <Button key={k.platform} asChild variant="outline" size="xs" className="max-w-full">
                      <a href={exportZipURL(p.id, k.platform)} download>
                        <DownloadIcon />
                        Zip {platformLabel(k.platform)}
                      </a>
                    </Button>
                  ))}
                </div>
              )}
              <Button variant="secondary" size="sm" onClick={() => setOpen(p.id)}>
                Open board
              </Button>
            </div>
          </Card>
        ))}
      </div>
    </div>
  )
}

/** The rendered video if there is one, otherwise the first slide. Artifact list comes from getProduction. */
function GalleryMedia({ productionId }: { productionId: string }) {
  const [media, setMedia] = useState<{ kind: "video" | "slide"; path: string } | null>(null)
  const [driveUrl, setDriveUrl] = useState("")
  useEffect(() => {
    let cancelled = false
    getDriveArchive(productionId)
      .then((d) => !cancelled && d.archived && setDriveUrl(d.folderUrl))
      .catch(() => {})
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
  if (driveUrl)
    return (
      <div className="flex size-full items-center justify-center p-3">
        <Button asChild variant="outline" size="sm">
          <a href={driveUrl} target="_blank" rel="noreferrer">
            <ExternalLinkIcon />
            Open in Google Drive
          </a>
        </Button>
      </div>
    )
  if (!media) return null
  if (media.kind === "video") return <video className="size-full object-cover" src={fileURL(productionId, media.path)} controls preload="metadata" />
  return <img className="size-full object-cover" src={fileURL(productionId, media.path)} alt="" />
}
