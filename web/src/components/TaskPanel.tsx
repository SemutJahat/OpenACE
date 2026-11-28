import { useCallback, useEffect, useState, type ReactNode } from "react"
import { toast } from "sonner"
import {
  ArchiveIcon,
  CheckIcon,
  ClockIcon,
  ExclamationTriangleIcon,
  ExternalLinkIcon,
  EyeClosedIcon,
  EyeOpenIcon,
  FileIcon,
  InfoCircledIcon,
  PaperPlaneIcon,
  ReloadIcon,
  StopIcon,
} from "@radix-ui/react-icons"
import {
  answerTask,
  approveTask,
  fileURL,
  getRevision,
  getTask,
  reviseTask,
  parseTags,
  safeHref,
  retryTask,
  saveArtifactAsAsset,
  stopTask,
  ASSET_KINDS,
  type ArtifactInfo,
  type RevisionIssue,
  type Profile,
  type TaskEvent,
} from "../api"
import {
  canAnswer,
  canApprove,
  columnLabel,
  eventKindLabel,
  outcomeLabel,
  previewKind,
  retryProfile,
  waitingInTerminal,
  type TaskInfo,
} from "../board"
import { taskTabs, waitLine, type TaskTab } from "../boardView"
import { fmtClock } from "./ServiceKeys"
import { kindLabel } from "../labels"
import { AgentAvatar } from "@/components/app/AgentAvatar"
import { EmptyState } from "@/components/app/EmptyState"
import { StatusBadge } from "@/components/app/StatusBadge"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Separator } from "@/components/ui/separator"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Textarea } from "@/components/ui/textarea"
import ReviewView from "./ReviewView"
import ProgressBar from "./ProgressBar"
import Terminal from "./Terminal"
import { isInsideTerminal } from "../sheetGuards"

// The server limits an answer to 8 KiB (bytes); this character limit is only an early guard.
const MAX_ANSWER = 8192

const TAB_LABEL: Record<TaskTab, string> = {
  ringkasan: "Summary",
  terminal: "Terminal",
  artefak: "Artifacts",
  riwayat: "History",
  review: "Review",
}

function SaveAssetForm({ productionId, a, onDone }: { productionId: string; a: ArtifactInfo; onDone: () => void }) {
  const base = a.path.split("/").pop() ?? a.path
  const [kind, setKind] = useState(previewKind(a.path) === "audio" ? "audio" : "character")
  const [name, setName] = useState(base.replace(/\.[^.]+$/, ""))
  const [description, setDescription] = useState("")
  const [tags, setTags] = useState("")
  const [error, setError] = useState("")
  const [saved, setSaved] = useState(false)
  const [busy, setBusy] = useState(false)
  const id = `save-${a.path}-${a.version}`

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    setBusy(true)
    try {
      await saveArtifactAsAsset(productionId, { path: a.path, kind, name: name.trim(), description, tags: parseTags(tags) })
      setSaved(true)
      toast.success("Saved to assets")
    } catch (err) {
      setError((err as Error).message)
      toast.error((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  if (saved)
    return (
      <div className="flex items-center gap-2 rounded-md border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-sm text-emerald-300">
        <CheckIcon />
        Saved to assets.
        <Button variant="ghost" size="xs" className="ml-auto" onClick={onDone}>
          Close
        </Button>
      </div>
    )
  return (
    <form className="flex flex-col gap-3 rounded-md border bg-muted/30 p-3" onSubmit={submit}>
      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      <div className="grid grid-cols-2 gap-3">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-kind`}>Type</Label>
          <Select value={kind} onValueChange={setKind}>
            <SelectTrigger id={`${id}-kind`} size="sm" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {ASSET_KINDS.map((k) => (
                <SelectItem key={k} value={k}>
                  {kindLabel(k)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-name`}>Name</Label>
          <Input id={`${id}-name`} className="h-8" value={name} onChange={(e) => setName(e.target.value)} required />
        </div>
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-desc`}>Description</Label>
        <Input id={`${id}-desc`} className="h-8" value={description} onChange={(e) => setDescription(e.target.value)} />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-tags`}>Tags (separated by commas)</Label>
        <Input id={`${id}-tags`} className="h-8" value={tags} onChange={(e) => setTags(e.target.value)} />
      </div>
      <div className="flex gap-2">
        <Button type="submit" size="sm" disabled={busy}>
          Save
        </Button>
        <Button type="button" size="sm" variant="ghost" onClick={onDone}>
          Cancel
        </Button>
      </div>
    </form>
  )
}

function ArtifactItem({ productionId, a }: { productionId: string; a: ArtifactInfo }) {
  const [open, setOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [text, setText] = useState<string | null>(null)
  const kind = previewKind(a.path)
  const url = fileURL(productionId, a.path, a.version)

  useEffect(() => {
    if (!open || kind !== "text") return
    let live = true
    setText(null)
    fetch(url)
      .then((r) => (r.ok ? r.text() : Promise.reject(new Error(`HTTP ${r.status}`))))
      .then((t) => live && setText(t))
      .catch((e) => live && setText(`Couldn't load: ${(e as Error).message}`))
    return () => {
      live = false
    }
  }, [open, kind, url])

  const href = a.source?.url ? safeHref(a.source.url) : null
  return (
    <li className="flex flex-col gap-2 rounded-lg border bg-card p-3">
      <div className="flex items-start gap-2">
        <FileIcon className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden />
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1.5">
          <span className="font-mono text-xs break-all">{a.path}</span>
          <Badge variant="secondary" className="tabular-nums">
            v{a.version}
          </Badge>
          {a.source?.url &&
            (href ? (
              <Badge variant="outline" asChild>
                <a href={href} target="_blank" rel="noopener noreferrer" title={a.source.creator}>
                  External
                </a>
              </Badge>
            ) : (
              <Badge variant="outline" title={a.source.url}>
                External
              </Badge>
            ))}
          {a.origin === "upload" && <Badge variant="outline">Uploaded</Badge>}
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-1">
        {kind !== "none" && (
          <Button variant="ghost" size="xs" onClick={() => setOpen((o) => !o)}>
            {open ? <EyeClosedIcon /> : <EyeOpenIcon />}
            {open ? "Close" : "Preview"}
          </Button>
        )}
        {(kind === "image" || kind === "audio") && (
          <Button variant="ghost" size="xs" onClick={() => setSaving((v) => !v)}>
            <ArchiveIcon />
            Save to assets
          </Button>
        )}
        <Button variant="ghost" size="xs" asChild>
          <a href={url} target="_blank" rel="noreferrer">
            <ExternalLinkIcon />
            Open
          </a>
        </Button>
      </div>
      {saving && <SaveAssetForm productionId={productionId} a={a} onDone={() => setSaving(false)} />}
      {open && kind === "text" &&
        (text === null ? (
          <div className="flex flex-col gap-1.5">
            <Skeleton className="h-3 w-full" />
            <Skeleton className="h-3 w-5/6" />
            <Skeleton className="h-3 w-2/3" />
          </div>
        ) : (
          <pre className="max-h-80 overflow-auto rounded-md bg-muted/40 p-3 text-xs whitespace-pre-wrap">{text}</pre>
        ))}
      {open && kind === "image" && <img className="max-h-80 w-full rounded-md border object-contain" src={url} alt={a.path} />}
      {open && kind === "audio" && <audio className="w-full" src={url} controls />}
      {open && kind === "video" && <video className="max-h-80 w-full rounded-md bg-black" src={url} controls />}
    </li>
  )
}

/** A label/value row in the summary. */
function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[9rem_1fr] gap-3 text-sm">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="min-w-0 break-words whitespace-pre-wrap">{children}</dd>
    </div>
  )
}

export default function TaskPanel({
  task,
  profiles,
  artifacts,
  tasks,
  progress,
  onClose,
  open = true,
}: {
  task: TaskInfo
  tasks: TaskInfo[]
  progress?: { stage: string; percent: number }
  profiles: Profile[]
  artifacts: ArtifactInfo[]
  onClose: () => void
  /** The Sheet is shown; false lets it slide out before the parent unmounts it. */
  open?: boolean
}) {
  const [events, setEvents] = useState<TaskEvent[] | null>(null)
  const [error, setError] = useState("")
  const [answer, setAnswer] = useState("")
  const [retryNote, setRetryNote] = useState("")
  const [profileId, setProfileId] = useState(task.profileId)
  const [tab, setTab] = useState<TaskTab>("ringkasan")
  const [busy, setBusy] = useState("")
  const [issues, setIssues] = useState<RevisionIssue[]>([])
  const [issuesError, setIssuesError] = useState("")

  useEffect(() => setProfileId(task.profileId), [task.id, task.profileId])

  const loadEvents = useCallback(() => {
    getTask(task.id)
      .then((r) => {
        setEvents(r.events ?? [])
        setError("")
      })
      .catch((e) => setError((e as Error).message))
  }, [task.id])

  // reload the history when the task changes (a task event changes one of these fields)
  useEffect(() => {
    loadEvents()
  }, [loadEvents, task.status, task.column, task.attempt, task.note, task.outcome, task.endedAt])

  // the issues a pending revision would apply, shown so the owner can decide
  useEffect(() => {
    if (!task.pendingReview) {
      setIssues([])
      setIssuesError("")
      return
    }
    let live = true
    setIssuesError("")
    getRevision(task.id)
      .then((r) => live && setIssues(r.issues ?? []))
      .catch((e) => {
        if (!live) return
        setIssues([])
        setIssuesError((e as Error).message)
      })
    return () => {
      live = false
    }
  }, [task.id, task.pendingReview])

  /** Runs an action; failure always shows a toast, success shows `ok` when given. */
  const act = async (fn: () => Promise<void>, ok?: string, name = "") => {
    setBusy(name)
    try {
      await fn()
      if (ok) toast.success(ok)
      loadEvents()
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setBusy("")
    }
  }

  const tabs = taskTabs(task)
  const mine = artifacts.filter((a) => a.taskId === task.id)
  const prof = profiles.find((p) => p.id === task.profileId)
  const canRetry = ["needs_you", "failed", "done", "waiting_quota"].includes(task.status)
  const waiting = waitLine(task, fmtClock)
  const stoppable = task.status === "running" || task.status === "waiting_quota"

  return (
    <Sheet open={open} onOpenChange={(o) => !o && onClose()}>
      <SheetContent
        data-ui
        className="w-full gap-0 p-0 sm:max-w-[560px]"
        onEscapeKeyDown={(e) => {
          if (isInsideTerminal(e.target)) e.preventDefault()
        }}
      >
        <SheetHeader className="gap-2 border-b p-4 pr-12">
          <div className="flex flex-wrap items-center gap-2">
            <SheetTitle className="text-lg">{task.roleName}</SheetTitle>
            <StatusBadge kind="column" status={task.column} />
          </div>
          {waiting && <p className="text-xs text-muted-foreground">{waiting}</p>}
          <SheetDescription asChild>
            <div className="flex min-w-0 items-center gap-2">
              <AgentAvatar name={prof?.name ?? ""} size="sm" />
              <span className="truncate">
                {prof ? `${prof.name} · ${prof.model || "default"}` : task.profileId || "no profile"}
              </span>
              <span aria-hidden>·</span>
              <span className="shrink-0">attempt {task.attempt}</span>
            </div>
          </SheetDescription>
        </SheetHeader>

        <Tabs value={tab} onValueChange={(v) => setTab(v as TaskTab)} className="min-h-0 flex-1 gap-0">
          <div className="border-b px-4 py-2">
            <TabsList className="w-full">
              {tabs.map((k) => (
                <TabsTrigger key={k} value={k}>
                  {TAB_LABEL[k]}
                  {k === "artefak" && mine.length > 0 && <span className="text-xs text-muted-foreground tabular-nums">{mine.length}</span>}
                </TabsTrigger>
              ))}
            </TabsList>
          </div>

          <TabsContent value="ringkasan" className="min-h-0 overflow-y-auto">
            <div className="flex flex-col gap-4 p-4">
              {progress && <ProgressBar stage={progress.stage} percent={progress.percent} />}

              {task.pendingReview && (
                <>
                  <Alert className="border-amber-500/30 bg-amber-500/10 text-amber-200">
                    <ExclamationTriangleIcon />
                    <AlertTitle>Waiting for your revision decision</AlertTitle>
                    <AlertDescription className="text-amber-200/80">
                      The Reviewer asked for a revision. Run the revision, Approve as is, or Retry with a note.
                    </AlertDescription>
                  </Alert>
                  {issuesError && (
                    <p className="text-sm text-muted-foreground">Couldn't load the list of issues: {issuesError}</p>
                  )}
                  {issues.length > 0 && (
                    <ul className="flex list-disc flex-col gap-1 pl-5 text-sm">
                      {issues.map((i, n) => (
                        <li key={n}>
                          {i.roleName} · {i.target ? `${i.target}: ` : ""}
                          {i.problem} → {i.fix}
                        </li>
                      ))}
                    </ul>
                  )}
                </>
              )}
              {task.awaitingApproval && !task.pendingReview && (
                <Alert className="border-amber-500/30 bg-amber-500/10 text-amber-200">
                  <ExclamationTriangleIcon />
                  <AlertTitle>Waiting for your final approval</AlertTitle>
                  <AlertDescription className="text-amber-200/80">Check the result, then Approve or Retry.</AlertDescription>
                </Alert>
              )}

              {waitingInTerminal(task) && (
                <Alert className="border-amber-500/30 bg-amber-500/10 text-amber-200">
                  <InfoCircledIcon />
                  <AlertTitle>The agent is waiting in the terminal</AlertTitle>
                  <AlertDescription className="text-amber-200/80">
                    <p>Type the answer in the terminal.</p>
                    <Button size="xs" variant="outline" className="mt-1" onClick={() => setTab("terminal")}>
                      Open terminal
                    </Button>
                  </AlertDescription>
                </Alert>
              )}

              <dl className="flex flex-col gap-2.5">
                <Field label="Status">{columnLabel(task.column)}</Field>
                {task.outcome && <Field label="Result">{outcomeLabel(task.outcome)}</Field>}
                {task.note && <Field label="Note">{task.note}</Field>}
                {task.retryNote && <Field label="Note for this attempt">{task.retryNote}</Field>}
              </dl>

              {(task.question || canAnswer(task)) && (
                <div className="flex flex-col gap-3 rounded-lg border border-amber-500/30 bg-amber-500/5 p-3">
                  {task.question && (
                    <div className="text-sm">
                      <div className="mb-1 text-xs font-medium text-amber-300">Question from the agent</div>
                      <p className="whitespace-pre-wrap">{task.question}</p>
                    </div>
                  )}
                  {canAnswer(task) && (
                    <form
                      className="flex flex-col gap-2"
                      onSubmit={(e) => {
                        e.preventDefault()
                        const text = answer.trim()
                        if (!text) return
                        act(
                          async () => {
                            await answerTask(task.id, text)
                            setAnswer("")
                          },
                          "Answer sent",
                          "answer",
                        )
                      }}
                    >
                      <Textarea
                        value={answer}
                        onChange={(e) => setAnswer(e.target.value)}
                        rows={3}
                        maxLength={MAX_ANSWER}
                        placeholder="Answer for the agent"
                        aria-label="Answer for the agent"
                      />
                      <Button type="submit" size="sm" className="self-end" disabled={!answer.trim() || busy === "answer"}>
                        <PaperPlaneIcon />
                        Send answer
                      </Button>
                    </form>
                  )}
                </div>
              )}

              {(stoppable || canApprove(task) || canRetry) && (
                <>
                  <Separator />
                  <div className="flex flex-col gap-3">
                    <h3 className="text-sm font-medium">Actions</h3>
                    {(stoppable || canApprove(task)) && (
                      <div className="flex flex-wrap gap-2">
                        {task.pendingReview && (
                          <Button
                            size="sm"
                            disabled={!!busy}
                            onClick={() => act(async () => void (await reviseTask(task.id)), "Revision started", "revise")}
                          >
                            <ReloadIcon />
                            Run revision
                          </Button>
                        )}
                        {canApprove(task) && (
                          <Button
                            size="sm"
                            disabled={!!busy}
                            onClick={() => act(async () => void (await approveTask(task.id)), "Task approved", "approve")}
                          >
                            <CheckIcon />
                            {task.pendingReview ? "Approve as is" : "Approve"}
                          </Button>
                        )}
                        {stoppable && (
                          <Button
                            size="sm"
                            variant="outline"
                            className="text-destructive hover:text-destructive"
                            disabled={!!busy}
                            onClick={() => act(() => stopTask(task.id), "Task stopped", "stop")}
                          >
                            <StopIcon />
                            Stop
                          </Button>
                        )}
                      </div>
                    )}
                    {canRetry && (
                      <div className="flex flex-col gap-2 rounded-lg border p-3">
                        <Label htmlFor={`retry-note-${task.id}`}>Note for the next attempt (optional)</Label>
                        <Textarea
                          id={`retry-note-${task.id}`}
                          value={retryNote}
                          onChange={(e) => setRetryNote(e.target.value)}
                          rows={2}
                          maxLength={MAX_ANSWER}
                        />
                        <div className="flex flex-wrap items-center gap-2">
                          <Select value={profileId} onValueChange={setProfileId}>
                            <SelectTrigger size="sm" className="min-w-0 flex-1" aria-label="Profile for retry">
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
                          <Button
                            size="sm"
                            variant="secondary"
                            disabled={!!busy}
                            onClick={() =>
                              act(
                                async () => {
                                  await retryTask(task.id, retryProfile(task, profileId), retryNote.trim() || undefined)
                                  setRetryNote("")
                                },
                                "Task retried",
                                "retry",
                              )
                            }
                          >
                            <ReloadIcon />
                            {task.status === "waiting_quota" ? "Retry now" : "Retry"}
                          </Button>
                        </div>
                      </div>
                    )}
                  </div>
                </>
              )}
            </div>
          </TabsContent>

          {/* The terminal stays mounted (forceMount) so its connection is not dropped when switching tabs. */}
          <TabsContent value="terminal" forceMount className="flex min-h-0 flex-col p-4 data-[state=inactive]:hidden">
            {task.sessionId ? (
              <Terminal key={task.sessionId} sessionId={task.sessionId} />
            ) : (
              <EmptyState icon={ClockIcon} title="No session for this task yet." />
            )}
          </TabsContent>

          <TabsContent value="artefak" className="min-h-0 overflow-y-auto">
            <div className="p-4">
              {mine.length === 0 ? (
                <EmptyState icon={FileIcon} title="No artifacts yet." />
              ) : (
                <ul className="flex flex-col gap-2">
                  {mine.map((a) => (
                    <ArtifactItem key={`${a.path}@${a.version}`} productionId={task.productionId} a={a} />
                  ))}
                </ul>
              )}
            </div>
          </TabsContent>

          <TabsContent value="riwayat" className="min-h-0 overflow-y-auto">
            <div className="flex flex-col gap-3 p-4">
              {error && (
                <Alert variant="destructive">
                  <ExclamationTriangleIcon />
                  <AlertTitle>Couldn't load the history</AlertTitle>
                  <AlertDescription>{error}</AlertDescription>
                </Alert>
              )}
              {events === null && !error && (
                <div className="flex flex-col gap-2">
                  <Skeleton className="h-4 w-full" />
                  <Skeleton className="h-4 w-4/5" />
                  <Skeleton className="h-4 w-3/5" />
                </div>
              )}
              {events && events.length === 0 && <EmptyState icon={ClockIcon} title="No history yet." />}
              {events && events.length > 0 && (
                <ol className="relative flex flex-col gap-3 border-l pl-4">
                  {events.map((ev, i) => (
                    <li key={i} className="relative text-sm">
                      <span className="absolute top-1.5 -left-[21px] size-2 rounded-full bg-muted-foreground/60" aria-hidden />
                      <div className="flex items-center gap-2">
                        <Badge variant="secondary">{eventKindLabel(ev.kind)}</Badge>
                        <span className="text-xs text-muted-foreground tabular-nums">{new Date(ev.at).toLocaleTimeString("en-US")}</span>
                      </div>
                      {ev.text && <p className="mt-1 break-words whitespace-pre-wrap">{ev.text}</p>}
                    </li>
                  ))}
                </ol>
              )}
            </div>
          </TabsContent>

          {task.roleId === "reviewer" && (
            <TabsContent value="review" className="min-h-0 overflow-y-auto">
              <div className="p-4">
                <ReviewView task={task} tasks={tasks} act={act} />
              </div>
            </TabsContent>
          )}
        </Tabs>
      </SheetContent>
    </Sheet>
  )
}
