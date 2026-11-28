import { useCallback, useEffect, useState } from "react"
import { toast } from "sonner"
import { connectDrive, createDriveFolder, deleteDriveClient, disconnectDrive, getDrive, saveDriveClient, setDriveAuto, type DriveStatus } from "../api"
import { useEvents } from "../useEvents"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Skeleton } from "@/components/ui/skeleton"

export default function GoogleDriveSettings() {
  const [st, setSt] = useState<DriveStatus | null>(null)
  const [clientId, setClientId] = useState("")
  const [secret, setSecret] = useState("")
  const [folder, setFolder] = useState("OpenACE")
  const [folderEdited, setFolderEdited] = useState(false)
  const [error, setError] = useState("")
  const [authLink, setAuthLink] = useState("")

  const apply = useCallback(
    (s: DriveStatus) => {
      setSt(s)
      if (s.folderName && !folderEdited) setFolder(s.folderName)
    },
    [folderEdited],
  )
  const load = useCallback(async () => {
    try {
      apply(await getDrive())
    } catch (e) {
      setError((e as Error).message)
    }
  }, [apply])
  useEffect(() => {
    load()
  }, [load])
  useEvents((m) => {
    if (m.type === "gdrive") apply(m.data)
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
    connectDrive()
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
      await saveDriveClient(clientId.trim(), secret.trim())
      // Cleared only once saved, so an error does not wipe the fields.
      setClientId("")
      setSecret("")
    }, "Google Drive client saved.")

  return (
    <Card>
      <CardHeader>
        <CardTitle>Google Drive</CardTitle>
        <CardDescription>Archive finished productions to your own Google Drive and free local disk space.</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <ol className="list-decimal space-y-1 pl-5 text-sm text-muted-foreground">
          <li>In Google Cloud Console, enable the Google Drive API (the YouTube project works).</li>
          <li>Create an OAuth client of type Desktop app and paste it below.</li>
        </ol>
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        {!st && !error && <Skeleton className="h-5 w-48" />}
        {st && (
          <p className={st.connected ? "text-sm text-emerald-400" : "text-sm text-amber-400"}>
            {st.connected ? `Connected as ${st.account}` : "Not connected"}
          </p>
        )}
        {st?.clientSet && <p className="text-sm text-muted-foreground">Client ID: {st.clientId}</p>}
        <div className="grid max-w-md gap-4">
          <div className="grid gap-2">
            <Label htmlFor="gd-client-id">Client ID</Label>
            <Input
              id="gd-client-id"
              value={clientId}
              onChange={(e) => setClientId(e.target.value)}
              autoComplete="off"
              placeholder={st?.clientSet ? "Replace Client ID" : "xxx.apps.googleusercontent.com"}
            />
          </div>
          <div className="grid gap-2">
            <Label htmlFor="gd-client-secret">Client Secret</Label>
            <Input
              id="gd-client-secret"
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
            <Button variant="outline" disabled={!st?.clientSet} onClick={() => act(deleteDriveClient, "Google Drive client deleted.")}>
              Delete
            </Button>
            <Button variant="secondary" disabled={!st?.clientSet || st.connected} onClick={connect}>
              Connect
            </Button>
            <Button variant="outline" disabled={!st?.connected} onClick={() => act(disconnectDrive, "Google Drive disconnected.")}>
              Disconnect
            </Button>
          </div>
          {authLink && !st?.connected && (
            <a className="text-sm text-primary underline underline-offset-4" href={authLink} target="_blank" rel="noopener noreferrer">
              Open the Google permission page
            </a>
          )}
        </div>
        {st?.connected && (
          <div className="grid max-w-md gap-4 border-t pt-4">
            <div className="grid gap-2">
              <Label htmlFor="gd-folder">Folder name</Label>
              <Input
                id="gd-folder"
                value={folder}
                onChange={(e) => {
                  setFolder(e.target.value)
                  setFolderEdited(true)
                }}
                autoComplete="off"
              />
              <div className="flex flex-wrap items-center gap-3">
                <Button
                  variant="secondary"
                  disabled={!folder.trim()}
                  onClick={() => act(() => createDriveFolder(folder.trim()).then(() => setFolderEdited(false)), "Folder ready.")}
                >
                  Create folder
                </Button>
                {st.folderUrl && (
                  <a className="text-sm text-primary underline underline-offset-4" href={st.folderUrl} target="_blank" rel="noreferrer">
                    Open in Drive
                  </a>
                )}
              </div>
            </div>
            <div className="grid gap-1">
              <div className="flex items-center gap-2">
                <Checkbox
                  id="gd-auto"
                  checked={st.auto}
                  onCheckedChange={(v) => act(() => setDriveAuto(v === true), "Setting saved.")}
                />
                <Label htmlFor="gd-auto" className="font-normal">
                  Upload finished productions automatically, then delete their local video and images
                </Label>
              </div>
              <p className="pl-6 text-xs text-muted-foreground">
                Applies to productions finished from now on. Older ones: use Upload to Drive in the Export panel.
              </p>
            </div>
          </div>
        )}
      </CardContent>
    </Card>
  )
}
