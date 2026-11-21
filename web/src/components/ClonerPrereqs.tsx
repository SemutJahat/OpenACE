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
  // Pantau selama server melaporkan "installing" (mis. halaman dibuka saat pemasangan berjalan),
  // dan juga sesaat setelah install() sampai pemasangan terlihat selesai.
  useEffect(() => {
    const w = watch.current
    if (watching) {
      if (state === "installing") w.seen = true
      // selesai: sudah terlihat installing lalu ready/failed, atau 10 polling tanpa pernah installing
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
      toast.success("Pemasangan yt-dlp dimulai.")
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
        <CardTitle>Prasyarat Cloner</CardTitle>
        <CardDescription>Alat yang dibutuhkan untuk mengambil dan meniru video: yt-dlp dan ffmpeg.</CardDescription>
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
                  className={cn(
                    y.state === "ready"
                      ? "border-emerald-500/30 bg-emerald-500/15 text-emerald-300"
                      : "border-amber-500/30 bg-amber-500/15 text-amber-300",
                  )}
                >
                  {prereqLabel(y.state)}
                </Badge>
                {installed && (
                  <span className="text-muted-foreground">
                    · {y.version && `v${y.version} · `}
                    {y.managed ? "terkelola OpenACE" : "dari sistem"}
                  </span>
                )}
              </div>
              {installed && <p className="text-xs text-muted-foreground">{y.path}</p>}
              <Button disabled={installing} onClick={() => setConfirming(true)}>
                {y.managed ? "Perbarui yt-dlp" : "Pasang yt-dlp"}
              </Button>
              <ConfirmDialog
                open={confirming}
                onOpenChange={setConfirming}
                title="Konfirmasi pasang yt-dlp"
                description="OpenACE akan mengunduh yt-dlp dari rilis resmi yt-dlp di GitHub (sekitar 35 MB) ke folder OpenACE."
                confirmLabel={y.managed ? "Unduh dan perbarui" : "Unduh dan pasang"}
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
                  <span className="text-emerald-400">Ditemukan</span> · {FFMPEG_SOURCE[f.source] ?? f.source}
                  <span className="text-muted-foreground"> · {f.path}</span>
                </p>
              ) : (
                <p className="text-sm text-amber-400">
                  Tidak ditemukan: meta dan subtitle tetap bisa, tetapi video terbaik dan transkripsi audio butuh ffmpeg (mis.{" "}
                  <code className="rounded bg-muted px-1">brew install ffmpeg</code>) atau Remotion yang sudah disiapkan.
                </p>
              )}
            </div>
          </>
        )}
      </CardContent>
    </Card>
  )
}
