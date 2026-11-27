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
  // After the 202 the server may only switch to "installing" a moment later: keep watching until it is done.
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
  // Watch the Node install while the server reports "installing", and for a moment after it
  // starts, until it is seen to finish.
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
      toast.success("Node install started.")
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
      toast.success(on ? "Rendering now uses the GPU." : "Rendering now uses the CPU.")
    } catch (e) {
      setGpu(!on)
      toast.error((e as Error).message)
    }
  }

  async function setup() {
    setError("")
    try {
      await setupRemotion()
      toast.success("Remotion setup started.")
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
        <CardDescription>The render engine for slide videos. Installed once into the OpenACE folder.</CardDescription>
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
              <span className="text-muted-foreground">{st.node || "Node.js not found"}</span>
              {action && (
                <Button size="sm" variant="outline" disabled={nodeInstalling} onClick={setupNode}>
                  {action === "install" ? "Install Node" : "Update Node"}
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
              {st.state === "ready" || st.state === "outdated" || st.state === "failed" ? "Set up again" : "Set up Remotion"}
            </Button>
            <p className="text-xs text-muted-foreground">
              Downloads the Remotion package (~200 MB) and Chrome Headless Shell (~140 MB) into the OpenACE folder.
            </p>
            {st.gpuSupported && (
              <div className="space-y-1">
                <div className="flex items-center gap-2">
                  <Switch id="render-gpu" checked={gpu} onCheckedChange={toggleGpu} />
                  <Label htmlFor="render-gpu" className="text-sm">
                    Use the GPU for rendering
                  </Label>
                </div>
                <p className="text-xs text-muted-foreground">
                  Encodes video with VideoToolbox and draws frames in Chrome on the GPU. For ordinary slide videos
                  it is not faster and files come out about 3× larger; useful for heavy 3D/WebGL compositions.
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
