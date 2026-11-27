import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import {
  getPrereqs,
  getRemotion,
  getSettings,
  installNode,
  saveSettings,
  setupRemotion,
  type NodeStatus,
  type RemotionStatus,
} from "../api"
import { nodeAction } from "../prereqs"
import { remotionStateLabel } from "../board"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Label } from "@/components/ui/label"
import { Skeleton } from "@/components/ui/skeleton"
import { Switch } from "@/components/ui/switch"
import { readyBadge } from "../statusMeta"

export default function RemotionSetup() {
  const [st, setSt] = useState<RemotionStatus | null>(null)
  const [node, setNode] = useState<NodeStatus | null>(null)
  const [gpu, setGpu] = useState(false)
  const [error, setError] = useState("")
  // Setelah 202 server bisa baru beralih ke "installing" sebentar kemudian: pantau sampai selesai.
  const [watching, setWatching] = useState(false)
  const watch = useRef({ seen: false, polls: 0 })
  const logRef = useRef<HTMLPreElement>(null)
  const nodeLogRef = useRef<HTMLPreElement>(null)

  const load = useCallback(async () => {
    try {
      const [r, p, s] = await Promise.all([getRemotion(), getPrereqs(), getSettings()])
      setSt(r)
      setNode(p.node)
      setGpu(s["render.gpu"] === "on")
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])

  const nodeState = node?.state
  const nodeInstalling = nodeState === "installing" || watching
  const installing = st?.state === "installing"
  useEffect(() => {
    if (!installing) return
    const id = setInterval(load, 2000)
    return () => clearInterval(id)
  }, [installing, load])
  // Pantau pemasangan Node selama server melaporkan "installing", dan sesaat setelah dimulai
  // sampai terlihat selesai.
  useEffect(() => {
    const w = watch.current
    if (watching) {
      if (nodeState === "installing") w.seen = true
      if ((w.seen && (nodeState === "ready" || nodeState === "failed")) || (!w.seen && w.polls >= 10)) {
        setWatching(false)
        return
      }
    } else if (nodeState !== "installing") return
    const id = setTimeout(() => {
      if (watching) w.polls++
      load()
    }, 1000)
    return () => clearTimeout(id)
  }, [watching, nodeState, node, load])

  const lines = st?.log ?? []
  useEffect(() => {
    const el = logRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [lines.length])
  const nodeLines = node?.log ?? []
  useEffect(() => {
    const el = nodeLogRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [nodeLines.length])

  async function setupNode() {
    setError("")
    try {
      await installNode()
      watch.current = { seen: false, polls: 0 }
      setWatching(true)
      toast.success("Pemasangan Node dimulai.")
    } catch (e) {
      setError((e as Error).message)
      toast.error((e as Error).message)
    }
    await load()
  }

  async function toggleGpu(on: boolean) {
    setGpu(on)
    try {
      await saveSettings({ "render.gpu": on ? "on" : "" })
      toast.success(on ? "Render memakai GPU." : "Render memakai CPU.")
    } catch (e) {
      setGpu(!on)
      toast.error((e as Error).message)
    }
  }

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

  const action = node ? nodeAction({ node }) : null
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
              {action && (
                <Button size="sm" variant="outline" disabled={nodeInstalling} onClick={setupNode}>
                  {action === "install" ? "Pasang Node" : "Perbarui Node"}
                </Button>
              )}
              <span className="font-medium">Status:</span>
              <Badge
                variant="outline"
                className={readyBadge(st.state === "ready")}
              >
                {remotionStateLabel(st.state)}
              </Badge>
            </div>
            {nodeLines.length > 0 && (
              <pre ref={nodeLogRef} className="max-h-64 overflow-auto rounded-md border bg-muted/40 p-3 font-mono text-xs">
                {nodeLines.join("\n")}
              </pre>
            )}
            <Button disabled={installing || nodeInstalling || !st.node} onClick={setup}>
              {st.state === "ready" || st.state === "outdated" || st.state === "failed" ? "Siapkan ulang" : "Siapkan Remotion"}
            </Button>
            <p className="text-xs text-muted-foreground">
              Mengunduh paket Remotion (~200 MB) dan Chrome Headless Shell (~140 MB) ke folder OpenACE.
            </p>
            {st.gpuSupported && (
              <div className="space-y-1">
                <div className="flex items-center gap-2">
                  <Switch id="render-gpu" checked={gpu} onCheckedChange={toggleGpu} />
                  <Label htmlFor="render-gpu" className="text-sm">
                    Pakai GPU untuk render
                  </Label>
                </div>
                <p className="text-xs text-muted-foreground">
                  Encode video dengan VideoToolbox dan gambar frame di Chrome lewat GPU. Untuk video slide biasa
                  tidak lebih cepat dan file jadi sekitar 3× lebih besar; berguna untuk komposisi berat 3D/WebGL.
                </p>
              </div>
            )}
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
