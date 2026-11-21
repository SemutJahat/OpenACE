import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { DownloadIcon, ExclamationTriangleIcon, ExternalLinkIcon, FileIcon, ReloadIcon, UploadIcon } from "@radix-ui/react-icons"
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
import { EmptyState } from "@/components/app/EmptyState"
import { ProgressRing } from "@/components/app/ProgressRing"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Separator } from "@/components/ui/separator"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Skeleton } from "@/components/ui/skeleton"
import { cn } from "@/lib/utils"
import ProgressBar from "./ProgressBar"

const YT = "youtube-shorts"

const UPLOAD_TONE: Record<string, string> = {
  queued: "border-slate-500/30 bg-slate-500/15 text-slate-300",
  uploading: "border-blue-500/30 bg-blue-500/15 text-blue-300",
  done: "border-emerald-500/30 bg-emerald-500/15 text-emerald-300",
  failed: "border-red-500/30 bg-red-500/15 text-red-300",
}

export default function ExportPanel({
  productionId,
  onClose,
  open = true,
}: {
  productionId: string
  onClose: () => void
  /** The Sheet is shown; false lets it slide out before the parent unmounts it. */
  open?: boolean
}) {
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
      toast.success("Unggahan ke YouTube dimulai")
    } catch (e) {
      setUploadError((e as Error).message)
      toast.error((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const packages = info?.packages ?? []
  const { latest, older } = splitUploads(uploads)
  return (
    <Sheet open={open} onOpenChange={(o) => !o && onClose()}>
      <SheetContent data-ui className="w-full gap-0 p-0 sm:max-w-[560px]">
        <SheetHeader className="border-b p-4 pr-12">
          <SheetTitle className="text-lg">Ekspor</SheetTitle>
          <SheetDescription>Paket per platform dan unggahan ke YouTube.</SheetDescription>
        </SheetHeader>

        <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-4">
          {error && (
            <Alert variant="destructive">
              <ExclamationTriangleIcon />
              <AlertTitle>Gagal memuat ekspor</AlertTitle>
              <AlertDescription>
                <p>{error}</p>
                <Button variant="outline" size="xs" className="mt-1" onClick={() => load()}>
                  <ReloadIcon />
                  Coba lagi
                </Button>
              </AlertDescription>
            </Alert>
          )}
          {!info && !error && (
            <div className="flex flex-col gap-3" aria-busy="true" aria-label="Memuat ekspor">
              <Skeleton className="h-36 w-full rounded-xl" />
              <Skeleton className="h-36 w-full rounded-xl" />
            </div>
          )}
          {info && packages.length === 0 && (
            <EmptyState icon={UploadIcon} title="Belum ada paket." description="Paket dibuat Publisher setelah persetujuan akhir." />
          )}

          {packages.map((p) => (
            <Card key={p.platform} data-platform={p.platform} className="gap-4 py-4">
              <CardHeader className="px-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <CardTitle>{platformLabel(p.platform)}</CardTitle>
                  <div className="flex items-center gap-2">
                    <Badge
                      variant="outline"
                      className={cn(
                        p.manifest
                          ? "border-emerald-500/30 bg-emerald-500/15 text-emerald-300"
                          : "border-amber-500/30 bg-amber-500/15 text-amber-300",
                      )}
                    >
                      {packedLabel(p.manifest)}
                    </Badge>
                    {p.manifest && (
                      <Button variant="outline" size="xs" asChild>
                        <a href={exportZipURL(productionId, p.platform)} download>
                          <DownloadIcon />
                          Unduh zip
                        </a>
                      </Button>
                    )}
                  </div>
                </div>
              </CardHeader>
              <CardContent className="flex flex-col gap-4 px-4">
                <ul className="flex flex-col divide-y rounded-md border text-sm">
                  {(p.files ?? []).map((f) => (
                    <li key={f.name} className="flex items-center gap-2 px-3 py-1.5">
                      <FileIcon className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />
                      <a
                        className="min-w-0 flex-1 truncate hover:underline"
                        href={fileURL(productionId, `export/${p.platform}/${f.name}`)}
                        target="_blank"
                        rel="noreferrer"
                      >
                        {f.name}
                      </a>
                      <span className="shrink-0 text-xs text-muted-foreground tabular-nums">{formatBytes(f.bytes)}</span>
                    </li>
                  ))}
                  {(p.files ?? []).length === 0 && <li className="px-3 py-2 text-muted-foreground">Folder kosong.</li>}
                </ul>

                {p.manifest && p.platform === YT && (
                  <div className="flex flex-col gap-3">
                    <Separator />
                    {title && (
                      <p className="text-sm">
                        <span className="text-muted-foreground">Judul:</span> <span className="font-medium">{title}</span>
                      </p>
                    )}
                    <div className="flex items-center gap-3">
                      <Label htmlFor="yt-privacy" className="w-16 shrink-0">
                        Privasi
                      </Label>
                      <Select value={privacy} onValueChange={(v) => setPrivacy(v as "private" | "unlisted")}>
                        <SelectTrigger id="yt-privacy" size="sm" className="w-40">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="private">Private</SelectItem>
                          <SelectItem value="unlisted">Unlisted</SelectItem>
                        </SelectContent>
                      </Select>
                    </div>
                    <div className="flex items-center gap-2">
                      <Checkbox id="yt-kids" checked={kids} onCheckedChange={(v) => setKids(v === true)} />
                      <Label htmlFor="yt-kids" className="font-normal">
                        Konten untuk anak
                      </Label>
                    </div>
                    <div className="flex items-center gap-2">
                      <Checkbox id="yt-synthetic" checked={synthetic} onCheckedChange={(v) => setSynthetic(v === true)} />
                      <Label htmlFor="yt-synthetic" className="font-normal">
                        Berisi konten sintetis/AI yang realistis
                      </Label>
                    </div>
                    <Button className="self-start" onClick={upload} disabled={!connected || active || busy}>
                      {busy ? <ReloadIcon className="animate-spin" /> : <UploadIcon />}
                      Unggah ke YouTube
                    </Button>
                    {/* Hasil klik langsung terlihat: status unggahan terbaru tepat di bawah tombol. */}
                    {busy && <p className="text-sm text-muted-foreground">Memulai unggahan…</p>}
                    {uploadError && (
                      <Alert variant="destructive">
                        <ExclamationTriangleIcon />
                        <AlertDescription>{uploadError}</AlertDescription>
                      </Alert>
                    )}
                    {latest && (
                      <div data-upload="latest" className="rounded-lg border bg-muted/20 p-3">
                        <UploadItem u={latest} />
                      </div>
                    )}
                    {!connected && <p className="text-sm text-amber-400">Sambungkan YouTube di halaman Agent</p>}
                    <p className="text-xs text-muted-foreground">Proyek Google yang belum lolos audit hanya bisa mengunggah sebagai Private.</p>
                  </div>
                )}
              </CardContent>
            </Card>
          ))}

          {older.length > 0 && (
            <section className="flex flex-col gap-2">
              <h3 className="text-sm font-medium">Unggahan sebelumnya</h3>
              <ul className="flex flex-col gap-2">
                {older.map((u) => (
                  <li key={u.id} className="rounded-lg border p-3">
                    <UploadItem u={u} />
                  </li>
                ))}
              </ul>
            </section>
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}

/** Status, progres, galat, dan tautan satu unggahan YouTube. */
function UploadItem({ u }: { u: UploadInfo }) {
  const activeNow = isUploadActive(u)
  const pct = uploadPercent(u)
  return (
    <div className="flex flex-col gap-2 text-sm">
      <div className="flex items-center gap-2">
        <Badge variant="outline" className={UPLOAD_TONE[u.status] ?? ""}>
          {uploadStatusLabel(u.status)}
        </Badge>
        <span className="text-muted-foreground">{u.privacy === "unlisted" ? "Unlisted" : "Private"}</span>
        {u.status === "uploading" && (
          <ProgressRing value={pct} size={18} label={`${uploadStatusLabel(u.status)} ${pct}%`} className="ml-auto" />
        )}
      </div>
      {activeNow && <ProgressBar stage={uploadStatusLabel(u.status)} percent={pct} />}
      {u.error && <p className="text-destructive whitespace-pre-wrap">{u.error}</p>}
      {u.status === "done" && u.videoId && (
        <a className="inline-flex items-center gap-1 self-start text-blue-400 hover:underline" href={youtubeLink(u.videoId)} target="_blank" rel="noreferrer">
          <ExternalLinkIcon className="size-3.5" aria-hidden />
          {youtubeLink(u.videoId)}
        </a>
      )}
    </div>
  )
}
