import { useEffect, useMemo, useState } from "react"
import { toast } from "sonner"
import { ExclamationTriangleIcon } from "@radix-ui/react-icons"
import {
  listProfiles,
  listRoles,
  MAX_JOB_VIDEOS,
  MasterJobError,
  RISK_TEXT,
  startMasterJob,
  type JobSkip,
  type MasterJobResult,
  type MasterKind,
  type Profile,
} from "../../api"
import { parseJobLinks, skipSummary } from "../../masterdata"
import { plural } from "@/lib/plural"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Textarea } from "@/components/ui/textarea"
import SourceVideoInput from "../SourceVideoInput"

const ANALYST: Record<MasterKind, string> = { copywriting: "copy-analyst", visual: "visual-analyst" }
const MIN_VISUAL = 2

/** "Generate" form: links and reference videos go to the analyst, and the result becomes a job in JobStrip. */
export default function GenerateDialog({
  kind,
  open,
  onOpenChange,
  onStarted,
}: {
  kind: MasterKind
  open: boolean
  onOpenChange: (open: boolean) => void
  onStarted: (r: MasterJobResult) => void
}) {
  const [links, setLinks] = useState("")
  const [videos, setVideos] = useState<string[]>([])
  const [uploading, setUploading] = useState(false)
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [profileId, setProfileId] = useState("")
  const [name, setName] = useState("")
  const [busy, setBusy] = useState(false)
  const [skips, setSkips] = useState<JobSkip[]>([])

  // SourceVideoInput remounts empty on reopen and never reports it, so drop the form state when the dialog closes.
  useEffect(() => {
    if (open) return
    setLinks("")
    setVideos([])
    setUploading(false)
    setName("")
    setSkips([])
  }, [open])

  useEffect(() => {
    if (!open) return
    let live = true
    Promise.all([listProfiles(), listRoles()])
      .then(([pr, roles]) => {
        if (!live) return
        const list = pr ?? []
        setProfiles(list)
        const def = (roles ?? []).find((r) => r.id === ANALYST[kind])?.defaultProfileId ?? ""
        setProfileId((cur) => cur || (list.some((p) => p.id === def) ? def : (list[0]?.id ?? "")))
      })
      .catch((e) => live && toast.error((e as Error).message))
    return () => {
      live = false
    }
  }, [open, kind])

  const parsed = useMemo(() => parseJobLinks(links), [links])
  const total = parsed.urls.length + videos.length
  const tooFew = kind === "visual" && total < MIN_VISUAL
  const problem = parsed.error
    ? parsed.error
    : total > MAX_JOB_VIDEOS
      ? `At most ${plural(MAX_JOB_VIDEOS, "video")} per job`
      : kind === "visual" && total < MIN_VISUAL
        ? `Visual needs at least ${plural(MIN_VISUAL, "video")}`
        : ""
  const disabled = busy || uploading || total === 0 || total > MAX_JOB_VIDEOS || tooFew || !!parsed.error || !profileId

  async function submit() {
    setBusy(true)
    setSkips([])
    try {
      const r = await startMasterJob(kind, {
        sourceUrls: parsed.urls,
        sourceVideos: videos,
        profileId,
        ...(kind === "visual" && name.trim() ? { name: name.trim() } : {}),
      })
      if (r.job) {
        toast.success("Analysis job started", { description: skipSummary(r.skipped) || undefined })
        onStarted(r)
        onOpenChange(false)
      } else {
        toast.info("All videos have already been analyzed")
        setSkips(r.skipped)
      }
    } catch (e) {
      toast.error((e as Error).message)
      if (e instanceof MasterJobError) setSkips(e.skipped)
    } finally {
      setBusy(false)
    }
  }

  const id = `gen-${kind}`
  return (
    <Dialog open={open} onOpenChange={(o) => !busy && onOpenChange(o)}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Generate {kind === "visual" ? "visual style" : "copywriting format"}</DialogTitle>
          <DialogDescription>
            Paste links to viral videos or upload the videos, and an agent will break them down. Up to {plural(MAX_JOB_VIDEOS, "video")}.
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-4">
          <div className="grid gap-2">
            <Label htmlFor={`${id}-links`}>Video links (one per line)</Label>
            <Textarea
              id={`${id}-links`}
              value={links}
              onChange={(e) => setLinks(e.target.value)}
              rows={4}
              placeholder="https://www.youtube.com/watch?v=..."
            />
          </div>
          {links.trim() && (
            <Alert>
              <ExclamationTriangleIcon />
              <AlertDescription>{RISK_TEXT}</AlertDescription>
            </Alert>
          )}
          <SourceVideoInput
            max={MAX_JOB_VIDEOS}
            onChange={(tokens, busyNow) => {
              setVideos(tokens)
              setUploading(busyNow)
            }}
          />
          <div className="grid gap-2">
            <Label htmlFor={`${id}-profile`}>Agent profile</Label>
            <Select value={profileId} onValueChange={setProfileId}>
              <SelectTrigger id={`${id}-profile`} className="w-full" aria-label="Agent profile">
                <SelectValue placeholder="Choose a profile" />
              </SelectTrigger>
              <SelectContent>
                {profiles.map((p) => (
                  <SelectItem key={p.id} value={p.id}>
                    {p.name} ({p.model || "default"})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {kind === "visual" && (
            <div className="grid gap-2">
              <Label htmlFor={`${id}-name`}>Style name (optional)</Label>
              <Input id={`${id}-name`} value={name} onChange={(e) => setName(e.target.value)} />
            </div>
          )}
          {problem && (parsed.error || total > 0) && (
            <p role="alert" className="text-sm text-destructive">
              {problem}
            </p>
          )}
          {skips.length > 0 && (
            <ul className="grid gap-1 rounded-md border p-3 text-sm" aria-label="Skipped videos">
              {skips.map((s, i) => (
                <li key={i} className="min-w-0">
                  <span className="break-all font-medium">{s.video}</span>
                  <span className="text-muted-foreground">: {s.reason}</span>
                </li>
              ))}
            </ul>
          )}
        </div>
        <DialogFooter>
          <Button variant="outline" disabled={busy} onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button disabled={disabled} onClick={submit}>
            {busy ? "Starting..." : "Start analysis"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
