import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { DownloadIcon, ExclamationTriangleIcon, ExternalLinkIcon, FileIcon, ReloadIcon, UploadIcon } from "@radix-ui/react-icons"
import {
  exportZipURL,
  fileURL,
  getExport,
  listSocialAccounts,
  uploadYouTube,
  type ExportInfo,
  type SocialAccount,
  type UploadInfo,
} from "../api"
import { formatBytes, isUploadActive, packedLabel, platformLabel, splitUploads, uploadPercent, uploadStatusLabel, upsertUpload, youtubeLink } from "../exportView"
import { navigate } from "../router"
import { defaultChannel } from "../social"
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
import ProgressBar from "./ProgressBar"
import DriveArchive from "./DriveArchive"
import { readyBadge, uploadStatusBadge } from "../statusMeta"

const YT = "youtube-shorts"

export default function ExportPanel({
  productionId,
  personaId,
  onClose,
  open = true,
}: {
  productionId: string
  /** The production's brand: its only connected channel is pre-selected. */
  personaId?: string
  onClose: () => void
  /** The Sheet is shown; false lets it slide out before the parent unmounts it. */
  open?: boolean
}) {
  const [info, setInfo] = useState<ExportInfo | null>(null)
  const [uploads, setUploads] = useState<UploadInfo[]>([])
  const [accounts, setAccounts] = useState<SocialAccount[]>([])
  const [picked, setPicked] = useState("")
  const [title, setTitle] = useState("")
  const [privacy, setPrivacy] = useState<"private" | "unlisted">("private")
  const [kids, setKids] = useState(false)
  const [synthetic, setSynthetic] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [uploadError, setUploadError] = useState("")
  const [accountsError, setAccountsError] = useState(false)
  const accountsSeq = useRef(0)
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

  /** A failed reload keeps the channels on screen; a newer load (or event) wins over an older response. */
  const loadAccounts = useCallback(async () => {
    const seq = ++accountsSeq.current
    try {
      const list = await listSocialAccounts()
      if (seq !== accountsSeq.current) return
      setAccounts(list)
      setAccountsError(false)
    } catch {
      if (seq === accountsSeq.current) setAccountsError(true)
    }
  }, [])

  useEffect(() => {
    load()
    loadAccounts()
    return () => clearTimeout(timer.current)
  }, [load, loadAccounts])

  // The title is re-read every time the youtube-shorts package is repacked.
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
    } else if (m.type === "social") {
      accountsSeq.current++ // an older reload must not overwrite this list
      setAccounts(m.data)
      setAccountsError(false)
    } else if (m.type === "task" && m.data.productionId === productionId) {
      clearTimeout(timer.current) // the Publisher writes the package: light reload
      timer.current = setTimeout(load, 800)
    }
  }, () => {
    load()
    loadAccounts()
  })

  const active = uploads.some(isUploadActive)
  const channels = accounts.filter((a) => a.platform === "youtube")
  // The owner's pick wins while that channel still exists; otherwise the brand's only connected channel.
  const channelId = channels.some((a) => a.id === picked) ? picked : defaultChannel(accounts, personaId)
  const connected = channels.some((a) => a.id === channelId && a.connected)

  async function upload() {
    setBusy(true)
    setUploadError("")
    try {
      const u = await uploadYouTube(productionId, { privacy, madeForKids: kids, syntheticMedia: synthetic, accountId: channelId })
      setUploads((cur) => upsertUpload(cur, u))
      toast.success("YouTube upload started")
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
          <SheetTitle className="text-lg">Export</SheetTitle>
          <SheetDescription>Packages by platform and the YouTube upload.</SheetDescription>
        </SheetHeader>

        <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-4">
          {error && (
            <Alert variant="destructive">
              <ExclamationTriangleIcon />
              <AlertTitle>Couldn't load the export</AlertTitle>
              <AlertDescription>
                <p>{error}</p>
                <Button variant="outline" size="xs" className="mt-1" onClick={() => load()}>
                  <ReloadIcon />
                  Try again
                </Button>
              </AlertDescription>
            </Alert>
          )}
          {!info && !error && (
            <div className="flex flex-col gap-3" aria-busy="true" aria-label="Loading export">
              <Skeleton className="h-36 w-full rounded-xl" />
              <Skeleton className="h-36 w-full rounded-xl" />
            </div>
          )}
          {info && packages.length === 0 && (
            <EmptyState icon={UploadIcon} title="No packages yet." description="The Publisher builds packages after the final approval." />
          )}

          {packages.map((p) => (
            <Card key={p.platform} data-platform={p.platform} className="gap-4 py-4">
              <CardHeader className="px-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <CardTitle>{platformLabel(p.platform)}</CardTitle>
                  <div className="flex items-center gap-2">
                    <Badge
                      variant="outline"
                      className={readyBadge(!!p.manifest)}
                    >
                      {packedLabel(p.manifest)}
                    </Badge>
                    {p.manifest && (
                      <Button variant="outline" size="xs" asChild>
                        <a href={exportZipURL(productionId, p.platform)} download>
                          <DownloadIcon />
                          Download zip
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
                  {(p.files ?? []).length === 0 && <li className="px-3 py-2 text-muted-foreground">Empty folder.</li>}
                </ul>

                {p.manifest && p.platform === YT && (
                  <div className="flex flex-col gap-3">
                    <Separator />
                    {title && (
                      <p className="text-sm">
                        <span className="text-muted-foreground">Title:</span> <span className="font-medium">{title}</span>
                      </p>
                    )}
                    <div className="flex items-center gap-3">
                      <Label htmlFor="yt-channel" className="w-16 shrink-0">
                        Channel
                      </Label>
                      <Select value={channelId} onValueChange={setPicked} disabled={channels.length === 0}>
                        <SelectTrigger id="yt-channel" size="sm" className="w-full max-w-60">
                          <SelectValue placeholder={channels.length === 0 ? "No channels" : "Choose a channel"} />
                        </SelectTrigger>
                        <SelectContent>
                          {channels.map((a) => (
                            <SelectItem key={a.id} value={a.id} disabled={!a.connected}>
                              {a.name}
                              {a.connected ? "" : " (reconnect)"}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                    <div className="flex items-center gap-3">
                      <Label htmlFor="yt-privacy" className="w-16 shrink-0">
                        Privacy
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
                        Made for kids
                      </Label>
                    </div>
                    <div className="flex items-center gap-2">
                      <Checkbox id="yt-synthetic" checked={synthetic} onCheckedChange={(v) => setSynthetic(v === true)} />
                      <Label htmlFor="yt-synthetic" className="font-normal">
                        Contains realistic synthetic/AI content
                      </Label>
                    </div>
                    <Button className="self-start" onClick={upload} disabled={!connected || active || busy}>
                      {busy ? <ReloadIcon className="animate-spin" /> : <UploadIcon />}
                      Upload to YouTube
                    </Button>
                    {/* The result of the click shows right away: the latest upload status sits just under the button. */}
                    {busy && <p className="text-sm text-muted-foreground">Starting upload…</p>}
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
                    {accountsError && <p className="text-xs text-muted-foreground">Couldn't refresh the channel list.</p>}
                    {!connected && (
                      <Button className="self-start" variant="link" size="sm" onClick={() => navigate({ page: "social" })}>
                        {channels.length === 0 ? "Connect a YouTube channel" : "Manage channels"}
                      </Button>
                    )}
                    <p className="text-xs text-muted-foreground">A Google project that has not passed audit can only upload as Private.</p>
                  </div>
                )}
              </CardContent>
            </Card>
          ))}

          <DriveArchive productionId={productionId} />

          {older.length > 0 && (
            <section className="flex flex-col gap-2">
              <h3 className="text-sm font-medium">Previous uploads</h3>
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

/** Status, progress, error and link of one YouTube upload. */
function UploadItem({ u }: { u: UploadInfo }) {
  const activeNow = isUploadActive(u)
  const pct = uploadPercent(u)
  return (
    <div className="flex flex-col gap-2 text-sm">
      <div className="flex items-center gap-2">
        <Badge variant="outline" className={uploadStatusBadge(u.status)}>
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
