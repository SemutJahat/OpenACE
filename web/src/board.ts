export type Column = "backlog" | "antre" | "dikerjakan" | "butuh_kamu" | "review" | "selesai" | "gagal"

export const COLUMNS: { key: Column; label: string }[] = [
  { key: "backlog", label: "Backlog" },
  { key: "antre", label: "Queued" },
  { key: "dikerjakan", label: "In progress" },
  { key: "butuh_kamu", label: "Needs you" },
  { key: "review", label: "Review" },
  { key: "selesai", label: "Done" },
  { key: "gagal", label: "Failed" },
]

export interface TaskInfo {
  id: string
  productionId: string
  stageId: string
  roleId: string
  roleName: string
  status: string
  column: Column
  profileId: string
  sessionId: string
  sessionState: string
  attempt: number
  outcome: string
  note: string
  question: string
  retryNote: string
  reviewRounds: number
  awaitingApproval: boolean
  /** Non-empty while a Reviewer revision waits for the owner's decision. */
  pendingReview: string
  dependsOn: string[] | null
  startedAt: string
  endedAt: string
  createdAt: string
  /** When a task waiting for Google quota resumes (status waiting_quota). */
  waitUntil?: string
}

export function groupByColumn(tasks: TaskInfo[]): Record<Column, TaskInfo[]> {
  const out = {} as Record<Column, TaskInfo[]>
  for (const c of COLUMNS) out[c.key] = []
  for (const t of tasks) out[t.column]?.push(t)
  return out
}

export function duration(t: TaskInfo, now: number): string {
  if (!t.startedAt) return ""
  const start = Date.parse(t.startedAt)
  if (Number.isNaN(start)) return ""
  const end = t.endedAt ? Date.parse(t.endedAt) : now
  const s = Math.max(0, Math.floor(((Number.isNaN(end) ? now : end) - start) / 1000))
  if (s < 60) return `${s}s`
  const m = Math.floor(s / 60)
  if (m < 60) return s % 60 ? `${m}m ${s % 60}s` : `${m}m`
  const h = Math.floor(m / 60)
  return m % 60 ? `${h}h ${m % 60}m` : `${h}h`
}

const IMAGE = /\.(png|jpe?g|gif|webp|svg)$/i
const AUDIO = /\.(mp3|wav|ogg|m4a|aac|flac)$/i
const VIDEO = /\.(mp4|webm|mov|m4v)$/i
const TEXT = /\.(txt|md|json|srt|vtt|csv|yaml|yml)$/i

export type PreviewKind = "image" | "audio" | "video" | "text" | "none"

export function previewKind(path: string): PreviewKind {
  if (IMAGE.test(path)) return "image"
  if (AUDIO.test(path)) return "audio"
  if (VIDEO.test(path)) return "video"
  if (TEXT.test(path)) return "text"
  return "none"
}

const PRODUCTION_STATUS: Record<string, string> = {
  active: "Running",
  done: "Done",
  failed: "Failed",
  draft: "Draft",
}
export const productionStatusLabel = (s: string) => PRODUCTION_STATUS[s] ?? s

const EVENT_KIND: Record<string, string> = {
  status: "Status",
  report: "Report",
  ask: "Question",
  answer: "Answer",
  retry: "Retry",
  approve: "Approved",
  review: "Review",
  artifact: "Artifact",
}
export const eventKindLabel = (k: string) => EVENT_KIND[k] ?? k

export const columnLabel = (k: string) => COLUMNS.find((c) => c.key === k)?.label ?? k

const OUTCOME: Record<string, string> = {
  done: "Done",
  partly: "Partly done",
  nothing: "No result",
  blocked: "Blocked",
  refused: "Refused",
  failed: "Failed",
}
export const outcomeLabel = (o: string) => OUTCOME[o] ?? o

/** The task's session still runs (an ended one is gone from the server: state ""). */
export const sessionLive = (t: TaskInfo) => !!t.sessionId && t.sessionState !== "" && t.sessionState !== "exited"

/** The answer box shows for a needs_you task whose session still runs, question or not. */
export const canAnswer = (t: TaskInfo) => t.status === "needs_you" && sessionLive(t)

/** Approve: only for Needs you tasks. */
export const canApprove = (t: TaskInfo) => t.status === "needs_you"

/** The Director chat shows while a Director runs or ran, and without one when
 * messages exist (such as "Director failed to start: …"). */
export const showDirectorChat = (state: string, messages: number) => state !== "none" || messages > 0

/** A running agent waits for input in its terminal: the owner types there. */
export const waitingInTerminal = (t: TaskInfo) => t.status === "running" && sessionLive(t) && t.sessionState === "waiting"

/** The profile to send with Retry: only when it differs from the task's own. */
export const retryProfile = (t: TaskInfo, selected: string) => (selected && selected !== t.profileId ? selected : undefined)

export function latestArtifact<T extends { version: number; createdAt: string }>(list: T[]): T | undefined {
  let best: T | undefined
  const ts = (a: T) => Date.parse(a.createdAt) || 0
  for (const a of list) {
    if (!best || ts(a) > ts(best) || (ts(a) === ts(best) && a.version >= best.version)) best = a
  }
  return best
}

const STAGE: Record<string, string> = { bundling: "Preparing", rendering: "Rendering", encoding: "Encoding",
  meta: "Metadata", captions: "Captions", transcribe: "Transcript", download: "Download" }

/** Tools whose taskProgress events show on the task card. */
const PROGRESS_TOOLS = new Set(["render", "fetch", "transcribe"])
export const tracksProgress = (tool: string | undefined) => tool !== undefined && PROGRESS_TOOLS.has(tool)

export function progressLabel(stage: string, percent: number): string {
  return `${STAGE[stage] ?? stage} ${Math.round(percent)}%`
}

const REMOTION_STATE: Record<string, string> = {
  absent: "Not set up",
  installing: "Setting up…",
  ready: "Ready",
  failed: "Failed",
  outdated: "Needs setup again",
}
export const remotionStateLabel = (s: string) => REMOTION_STATE[s] ?? s

const PREREQ_STATE: Record<string, string> = {
  absent: "Not installed",
  installing: "Installing…",
  ready: "Ready",
  failed: "Failed",
}
export const prereqLabel = (s: string) => PREREQ_STATE[s] ?? s

const ORIGIN: Record<string, string> = { upload: "Uploaded", role: "Made by a role", external: "External" }
export const originLabel = (o: string) => ORIGIN[o] ?? o

export interface ProgressState {
  /** Tool progress (render, fetch, transcribe) per running task. */
  byTask: Record<string, { stage: string; percent: number }>
  /** The last status of each task, to detect status changes. */
  status: Record<string, string>
}
export const emptyProgress: ProgressState = { byTask: {}, status: {} }

export type ProgressAction =
  | { kind: "progress"; taskId: string; stage: string; percent: number }
  | { kind: "task"; taskId: string; status: string }

/** Progress goes away at percent 100, and when a task event has a status other than running or a changed status; a running event with the same status does not remove it. */
export function progressReducer(s: ProgressState, a: ProgressAction): ProgressState {
  if (a.kind === "progress") {
    const byTask = { ...s.byTask }
    if (a.percent >= 100) delete byTask[a.taskId]
    else byTask[a.taskId] = { stage: a.stage, percent: a.percent }
    return { ...s, byTask }
  }
  const prev = s.status[a.taskId]
  const status = { ...s.status, [a.taskId]: a.status }
  if (!(a.taskId in s.byTask) || (a.status === "running" && (prev === undefined || prev === a.status))) return { ...s, status }
  const byTask = { ...s.byTask }
  delete byTask[a.taskId]
  return { byTask, status }
}
