import { useCallback, useEffect, useState } from "react"
import { toast } from "sonner"
import { connectYouTube, deleteYouTubeClient, disconnectYouTube, getYouTube, saveYouTubeClient, type YouTubeStatus } from "../api"
import { useEvents } from "../useEvents"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Skeleton } from "@/components/ui/skeleton"

export default function YouTubeSettings() {
  const [st, setSt] = useState<YouTubeStatus | null>(null)
  const [clientId, setClientId] = useState("")
  const [secret, setSecret] = useState("")
  const [error, setError] = useState("")
  const [authLink, setAuthLink] = useState("")

  const load = useCallback(async () => {
    try {
      setSt(await getYouTube())
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])
  useEvents((m) => {
    if (m.type === "youtube") setSt(m.data)
  }, load)

  async function act(fn: () => Promise<unknown>, okMsg: string) {
    setError("")
    try {
      await fn()
      toast.success(okMsg)
    } catch (e) {
      setError((e as Error).message)
      toast.error((e as Error).message)
    }
    await load()
  }

  function connect() {
    setError("")
    setAuthLink("")
    // Open the window straight in the click handler: Safari blocks a window.open
    // that is only called after an await.
    const w = window.open("", "_blank")
    connectYouTube()
      .then((r) => {
        if (w) {
          w.opener = null
          w.location.href = r.authUrl
        } else {
          setAuthLink(r.authUrl)
        }
      })
      .catch((e) => {
        w?.close()
        setError((e as Error).message)
        toast.error((e as Error).message)
      })
  }

  const save = () =>
    act(async () => {
      await saveYouTubeClient(clientId.trim(), secret.trim())
      // Cleared only once saved, so an error does not wipe the fields.
      setClientId("")
      setSecret("")
    }, "YouTube client saved.")

  return (
    <Card>
      <CardHeader>
        <CardTitle>YouTube</CardTitle>
        <CardDescription>Connect a YouTube channel through your own OAuth client for automatic uploads.</CardDescription>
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
          <p className={st.connected ? "text-sm text-emerald-400" : "text-sm text-amber-400"}>
            {st.connected ? `Connected to channel ${st.channel}` : "Not connected"}
          </p>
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
            <Button variant="outline" disabled={!st?.clientSet} onClick={() => act(deleteYouTubeClient, "YouTube client deleted.")}>
              Delete
            </Button>
            <Button variant="secondary" disabled={!st?.clientSet || st.connected} onClick={connect}>
              Connect
            </Button>
            <Button variant="outline" disabled={!st?.connected} onClick={() => act(disconnectYouTube, "YouTube disconnected.")}>
              Disconnect
            </Button>
          </div>
          {authLink && !st?.connected && (
            <a className="text-sm text-primary underline underline-offset-4" href={authLink} target="_blank" rel="noopener noreferrer">
              Open the Google permission page
            </a>
          )}
        </div>
        <p className="text-xs text-muted-foreground">A consent screen in Testing mode makes the connection expire after 7 days.</p>
      </CardContent>
    </Card>
  )
}
