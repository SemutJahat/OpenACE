import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { getPrereqs, installYtdlp, RISK_TEXT, type Prereqs } from "../api"
import { prereqLabel } from "../board"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Separator } from "@/components/ui/separator"
import { Skeleton } from "@/components/ui/skeleton"
import { cn } from "@/lib/utils"
import { readyBadge, TONE_TEXT } from "../statusMeta"

const FFMPEG_SOURCE: Record<string, string> = { system: "system", remotion: "bundled with Remotion" }

export default function ClonerPrereqs() {
  const [st, setSt] = useState<Prereqs | null>(null)
  const [error, setError] = useState("")
  const [confirming, setConfirming] = useState(false)
  const logRef = useRef<HTMLPreElement>(null)
  // After a 202 the server may only switch to "installing" a moment later: keep watching until it finishes.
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
  // Poll while the server reports "installing" (e.g. the page was opened mid-install),
  // and also right after install() until the install is seen to finish.
  useEffect(() => {
    const w = watch.current
    if (watching) {
      if (state === "installing") w.seen = true
      // finished: saw installing and then ready/failed, or 10 polls without ever seeing installing
      if ((w.seen && (state === "ready" || state === "failed")) || (!w.seen && w.polls >= 10)) {
        setWatching(false)
        return
      }
    } else if (state !== "installing") return
    const id = setTimeout(() => {
      if (watching) w.polls++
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
    setError("")
    try {
      await installYtdlp()
      watch.current = { seen: false, polls: 0 }
      setWatching(true)
      toast.success("yt-dlp install started.")
    } catch (e) {
      setError((e as Error).message)
      toast.error((e as Error).message)
    }
    await load()
  }

  const y = st?.ytdlp
  const f = st?.ffmpeg
  const installed = y && y.path !== ""
  return (
    <Card>
      <CardHeader>
        <CardTitle>Video download requirements</CardTitle>
        <CardDescription>Tools for downloading the reference videos that the Copywriting Analyst and Visual Analyst study: yt-dlp and ffmpeg.</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        {!st && !error && <Skeleton className="h-24 w-full" />}
        {st && y && f && (
          <>
            <div className="space-y-3">
              <h3 className="text-sm font-semibold">yt-dlp</h3>
              <div className="flex flex-wrap items-center gap-2 text-sm">
                <span className="font-medium">Status:</span>
                <Badge
                  variant="outline"
                  className={readyBadge(y.state === "ready")}
                >
                  {prereqLabel(y.state)}
                </Badge>
                {installed && (
                  <span className="text-muted-foreground">
                    · {y.version && `v${y.version} · `}
                    {y.managed ? "managed by OpenACE" : "from the system"}
                  </span>
                )}
              </div>
              {installed && <p className="text-xs text-muted-foreground">{y.path}</p>}
              <Button disabled={installing} onClick={() => setConfirming(true)}>
                {y.managed ? "Update yt-dlp" : "Install yt-dlp"}
              </Button>
              <ConfirmDialog
                open={confirming}
                onOpenChange={setConfirming}
                title="Confirm yt-dlp install"
                description="OpenACE will download yt-dlp from the official yt-dlp release on GitHub (about 35 MB) into the OpenACE folder."
                confirmLabel={y.managed ? "Download and update" : "Download and install"}
                onConfirm={install}
              >
                <p className="text-sm text-amber-400">{RISK_TEXT}</p>
              </ConfirmDialog>
              {lines.length > 0 && (
                <pre ref={logRef} className="max-h-64 overflow-auto rounded-md border bg-muted/40 p-3 font-mono text-xs">
                  {lines.join("\n")}
                </pre>
              )}
            </div>

            <Separator />

            <div className="space-y-2">
              <h3 className="text-sm font-semibold">ffmpeg</h3>
              {f.path ? (
                <p className="text-sm">
                  <span className={TONE_TEXT.success}>Found</span> · {FFMPEG_SOURCE[f.source] ?? f.source}
                  <span className="text-muted-foreground"> · {f.path}</span>
                </p>
              ) : (
                <p className={cn("text-sm", TONE_TEXT.warning)}>
                  Not found: metadata and subtitles still work, but the best-quality video and audio transcription need ffmpeg (e.g.{" "}
                  <code className="rounded bg-muted px-1">brew install ffmpeg</code>) or a Remotion that is already set up.
                </p>
              )}
            </div>
          </>
        )}
      </CardContent>
    </Card>
  )
}
