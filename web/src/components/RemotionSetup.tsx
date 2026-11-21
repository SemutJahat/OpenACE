import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { getRemotion, setupRemotion, type RemotionStatus } from "../api"
import { remotionStateLabel } from "../board"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"
import { cn } from "@/lib/utils"

export default function RemotionSetup() {
  const [st, setSt] = useState<RemotionStatus | null>(null)
  const [error, setError] = useState("")
  const logRef = useRef<HTMLPreElement>(null)

  const load = useCallback(async () => {
    try {
      setSt(await getRemotion())
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])

  const installing = st?.state === "installing"
  useEffect(() => {
    if (!installing) return
    const id = setInterval(load, 2000)
    return () => clearInterval(id)
  }, [installing, load])

  const lines = st?.log ?? []
  useEffect(() => {
    const el = logRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [lines.length])

  async function setup() {
    setError("")
    try {
      await setupRemotion()
      toast.success("Penyiapan Remotion dimulai.")
    } catch (e) {
      setError((e as Error).message)
      toast.error((e as Error).message)
    }
    await load()
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Remotion</CardTitle>
        <CardDescription>Mesin render untuk video slide. Dipasang sekali ke folder OpenACE.</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        {!st && !error && <Skeleton className="h-16 w-full" />}
        {st && (
          <>
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <span className="font-medium">Node.js:</span>
              <span className="text-muted-foreground">{st.node || "Node.js tidak ditemukan"}</span>
              <span className="font-medium">Status:</span>
              <Badge
                variant="outline"
                className={cn(
                  st.state === "ready"
                    ? "border-emerald-500/30 bg-emerald-500/15 text-emerald-300"
                    : "border-amber-500/30 bg-amber-500/15 text-amber-300",
                )}
              >
                {remotionStateLabel(st.state)}
              </Badge>
            </div>
            <Button disabled={installing || !st.node} onClick={setup}>
              {st.state === "ready" || st.state === "outdated" || st.state === "failed" ? "Siapkan ulang" : "Siapkan Remotion"}
            </Button>
            <p className="text-xs text-muted-foreground">
              Mengunduh paket Remotion (~200 MB) dan Chrome Headless Shell (~140 MB) ke folder OpenACE.
            </p>
            {lines.length > 0 && (
              <pre ref={logRef} className="max-h-64 overflow-auto rounded-md border bg-muted/40 p-3 font-mono text-xs">
                {lines.join("\n")}
              </pre>
            )}
          </>
        )}
      </CardContent>
    </Card>
  )
}
