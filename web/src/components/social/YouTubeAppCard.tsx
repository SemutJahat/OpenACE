import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { deleteYouTubeClient, getYouTube, saveYouTubeClient, type YouTubeStatus } from "../../api"
import { useEvents } from "../../useEvents"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Skeleton } from "@/components/ui/skeleton"

/** The OAuth client every YouTube channel connects through. */
export function YouTubeAppCard({ onChanged, onStatus }: { onChanged: () => void; onStatus?: (s: YouTubeStatus) => void }) {
  const [st, setSt] = useState<YouTubeStatus | null>(null)
  const [clientId, setClientId] = useState("")
  const [secret, setSecret] = useState("")
  const [error, setError] = useState("")
  const [confirmDelete, setConfirmDelete] = useState(false)
  const seq = useRef(0)

  const load = useCallback(async () => {
    const s = ++seq.current
    try {
      const r = await getYouTube()
      if (s !== seq.current) return
      setSt(r)
      onStatus?.(r)
      setError("")
    } catch (e) {
      if (s === seq.current) setError((e as Error).message)
    }
  }, [onStatus])
  useEffect(() => {
    load()
  }, [load])
  useEvents((m) => {
    if (m.type === "youtube") {
      setSt(m.data)
      onStatus?.(m.data)
    }
  }, load)

  async function save() {
    setError("")
    try {
      await saveYouTubeClient(clientId.trim(), secret.trim())
      // Cleared only once saved, so an error does not wipe the fields.
      setClientId("")
      setSecret("")
      toast.success("YouTube app saved. Reconnect your channels.")
    } catch (e) {
      setError((e as Error).message)
      toast.error((e as Error).message)
    }
    await load()
    onChanged()
  }

  async function remove() {
    try {
      await deleteYouTubeClient()
      toast.success("YouTube app deleted")
    } catch (e) {
      toast.error((e as Error).message)
      throw e
    } finally {
      await load()
      onChanged()
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>YouTube app</CardTitle>
        <CardDescription>The OAuth client your YouTube channels connect through. Create it once in Google Cloud.</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <ol className="list-decimal space-y-1 pl-5 text-sm text-muted-foreground">
          <li>Open Google Cloud Console, create a project, then enable the YouTube Data API v3.</li>
          <li>Create an OAuth consent screen and add your account as a test user.</li>
          <li>Create an OAuth client of type Desktop app, then paste the Client ID and Client Secret below.</li>
        </ol>
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        {!st && !error && <Skeleton className="h-5 w-48" />}
        {st && (
          <p className={st.clientSet ? "text-sm text-emerald-400" : "text-sm text-amber-400"}>{st.clientSet ? "App saved" : "No app yet"}</p>
        )}
        {st?.clientSet && <p className="text-sm break-all text-muted-foreground">Client ID: {st.clientId}</p>}
        <div className="grid max-w-md gap-4">
          <div className="grid gap-2">
            <Label htmlFor="yt-client-id">Client ID</Label>
            <Input
              id="yt-client-id"
              value={clientId}
              onChange={(e) => setClientId(e.target.value)}
              autoComplete="off"
              placeholder={st?.clientSet ? "Replace Client ID" : "xxx.apps.googleusercontent.com"}
            />
          </div>
          <div className="grid gap-2">
            <Label htmlFor="yt-client-secret">Client Secret</Label>
            <Input
              id="yt-client-secret"
              type="password"
              autoComplete="off"
              value={secret}
              onChange={(e) => setSecret(e.target.value)}
              placeholder={st?.clientSet ? "Replace secret" : "Paste secret"}
            />
          </div>
          <div className="flex flex-wrap gap-2">
            <Button disabled={!clientId.trim() || !secret.trim()} onClick={save}>
              Save
            </Button>
            <Button variant="outline" disabled={!st?.clientSet} onClick={() => setConfirmDelete(true)}>
              Delete
            </Button>
          </div>
        </div>
        <p className="text-xs text-muted-foreground">A consent screen in Testing mode makes a connection expire after 7 days.</p>
      </CardContent>
      <ConfirmDialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        title="Delete the YouTube app?"
        description="Every connected channel is disconnected too. Channels stay listed, and you reconnect them once a new app is saved."
        confirmLabel="Delete"
        destructive
        onConfirm={remove}
      />
    </Card>
  )
}
