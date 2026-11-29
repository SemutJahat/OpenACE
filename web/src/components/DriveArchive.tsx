import { useCallback, useEffect, useState } from "react"
import { toast } from "sonner"
import { ExternalLinkIcon, UploadIcon } from "@radix-ui/react-icons"
import { getDrive, getDriveArchive, startDriveArchive, type DriveArchiveStatus, type DriveStatus } from "../api"
import { driveArchiveLabel, drivePercent } from "../driveView"
import { navigate } from "../router"
import { useEvents } from "../useEvents"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import ProgressBar from "./ProgressBar"

export default function DriveArchive({ productionId }: { productionId: string }) {
  const [st, setSt] = useState<DriveArchiveStatus | null>(null)
  const [drive, setDrive] = useState<DriveStatus | null>(null)
  const [error, setError] = useState("")
  const [confirm, setConfirm] = useState(false)
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    try {
      setSt(await getDriveArchive(productionId))
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
    try {
      setDrive(await getDrive())
    } catch {
      setDrive(null)
    }
  }, [productionId])
  useEffect(() => {
    load()
  }, [load])
  useEvents((m) => {
    if (m.type === "gdriveArchive" && m.data.productionId === productionId) setSt(m.data)
    else if (m.type === "gdrive") setDrive(m.data)
  }, load)

  async function start() {
    setConfirm(false)
    setBusy(true)
    setError("")
    try {
      setSt(await startDriveArchive(productionId))
      toast.success("Upload to Drive started")
    } catch (e) {
      setError((e as Error).message)
      toast.error((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const active = !!st?.active
  const archived = !!st?.archived
  const connected = !!drive?.connected
  return (
    <Card className="gap-4 py-4">
      <CardHeader className="px-4">
        <CardTitle>Google Drive</CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-3 px-4 text-sm">
        {st && <p>{driveArchiveLabel(st)}</p>}
        {st && active && <ProgressBar stage={driveArchiveLabel(st)} percent={drivePercent(st)} />}
        {(error || st?.error) && (
          <Alert variant="destructive">
            <AlertDescription className="whitespace-pre-wrap">{error || st?.error}</AlertDescription>
          </Alert>
        )}
        {st?.folderUrl && (
          <a className="inline-flex items-center gap-1 self-start text-blue-400 hover:underline" href={st.folderUrl} target="_blank" rel="noreferrer">
            <ExternalLinkIcon className="size-3.5" aria-hidden />
            Open in Google Drive
          </a>
        )}
        {archived && <p className="text-muted-foreground">The local video was deleted. Download it from Drive to upload it elsewhere.</p>}
        <Button className="self-start" disabled={!connected || active || archived || busy} onClick={() => setConfirm(true)}>
          <UploadIcon />
          Upload to Drive and free disk space
        </Button>
        {!connected && drive && (
          <Button className="self-start" variant="link" size="sm" onClick={() => navigate({ page: "drive" })}>
            Connect Google Drive
          </Button>
        )}
      </CardContent>
      <Dialog open={confirm} onOpenChange={setConfirm}>
        <DialogContent data-ui>
          <DialogHeader>
            <DialogTitle>Upload to Google Drive</DialogTitle>
            <DialogDescription>Upload this production to Google Drive, then delete its local video and images?</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setConfirm(false)}>
              Cancel
            </Button>
            <Button variant="destructive" onClick={start}>
              Upload and delete
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Card>
  )
}
