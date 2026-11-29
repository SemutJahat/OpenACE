import type { TaskInfo } from "./board"
import type { SetupStatus, SetupStep } from "./setup"

export interface AgentInfo {
  id: string
  name: string
  installed: boolean
  path: string
  version: string
  signIn: string
  install: string
  homepage: string
  /** A hint shown on the agent card, e.g. why the bridge is off. */
  note?: string
}

export interface Profile {
  id: string
  name: string
  agentId: string
  model: string
  effort: string
  extraArgs: string[] | null
  createdAt: string
}

export interface NewProfile {
  name: string
  agentId: string
  model: string
  effort: string
  extraArgs: string[]
}

export interface AgentModel {
  id: string
  label: string
}

export interface AgentModels {
  models: AgentModel[]
  source: "cli" | "preset" | "bridge" | "none"
  error?: string
}

export interface SessionInfo {
  id: string
  profileId: string
  agentId: string
  dir: string
  state: string
  exitCode: number | null
  createdAt: string
}

export interface TeamStage {
  id: string
  role: string
  after: string[] | null
}

export interface Team {
  id: string
  name: string
  contentType: string
  stages: TeamStage[] | null
  roles: Record<string, string> | null
  imageEngines: Record<string, string> | null
  builtin: boolean
}

export interface RoleInfo {
  id: string
  name: string
  goal: string
  instructions: string
  outputs: string[] | null
  skills: string[] | null
  defaultProfileId: string
  inUse: boolean
  // usesImages: the role runs `openace image` (from the server, read-only).
  usesImages?: boolean
}

export interface SkillSummary {
  name: string
  description: string
  builtin: boolean
  edited: boolean
}

export interface SkillDetail extends SkillSummary {
  content: string
}

export interface ImageEngine {
  id: string
  name: string
  kind: "api" | "cli"
  provider: string
  model: string
  command: string
  baseUrl: string
  isDefault: boolean
}

export type RestKind = "rate" | "quota" | "refused"

/** One rest of an account for one use (image, tts, stt). until is "" for refused. */
export interface CredentialRest {
  use: string
  kind: RestKind
  until: string
  message: string
}

/** A stored key's account: never the key itself. */
export interface CredentialAccount {
  id: string
  label: string
  position: number
  updatedAt: string
  lastUsedAt: string
  rests: CredentialRest[]
}

export interface CredentialStatus {
  provider: string
  set: boolean
  updatedAt: string
  accounts: CredentialAccount[]
}

export type Settings = Record<string, string>

export const ASSET_KINDS = ["character", "location", "object", "style", "logo", "audio", "voice"] as const
export const ASSET_STATUSES = ["draft", "active", "archived"] as const

export interface AssetInfo {
  id: string
  kind: string
  name: string
  description: string
  status: string
  origin: string
  sourceProductionId: string
  sourceUrl: string
  tags: string[] | null
  version: number
  createdAt: string
  updatedAt: string
}

export interface AssetVersion {
  assetId: string
  version: number
  files: string[] | null
  meta: Record<string, string> | null
  createdAt: string
}

export interface AssetDetail {
  asset: AssetInfo
  versions: AssetVersion[] | null
  productions: { id: string; title: string; version: number }[] | null
}

export interface ProductionInfo {
  id: string
  kind?: string
  title: string
  brief: string
  templateId: string
  imageEngine?: string
  language: string
  platforms: string[] | null
  roles: Record<string, string> | null
  status: string
  createdAt: string
  taskCounts: Record<string, number> | null
  /** Only for status "done" (RFC3339). */
  doneAt?: string
  persona?: { id: string; name: string } | null
  copywriting?: { id: string; name: string } | null
  visualStyle?: { id: string; name: string } | null
}

export interface NewProduction {
  title: string
  brief: string
  teamId: string
  language?: string
  platforms: string[]
  roles: Record<string, string>
  imageEngine: string
  assetIds: string[]
  sourceUrls?: string[]
  sourceVideos?: string[]
  directorProfileId?: string
  goal?: string
  personaId?: string
  copywritingId?: string
  visualStyleId?: string
}

export interface ChatMessage {
  id: string | number
  productionId: string
  author: "owner" | "director" | "system"
  text: string
  at: string
}

export interface DirectorInfo {
  state: "none" | "running" | "ended"
  sessionId: string
  profileId: string
  startedAt: string
  messages: ChatMessage[] | null
}

export interface DirectorEvent {
  productionId: string
  state: DirectorInfo["state"]
  sessionId: string
  profileId: string
  startedAt: string
}

export interface ArtifactSource {
  url: string
  creator: string
  fetchedAt: string
}

export interface ArtifactInfo {
  path: string
  kind: string
  version: number
  origin: string
  taskId: string
  createdAt: string
  source?: ArtifactSource | null
}

export interface YtdlpStatus {
  path: string
  version: string
  managed: boolean
  state: string
  log: string[] | null
}

export interface FfmpegStatus {
  path: string
  source: string
}

export interface NodeStatus {
  path: string
  version: string
  managed: boolean
  wanted: string
  state: string
  log: string[] | null
}

export interface Prereqs {
  ytdlp: YtdlpStatus
  ffmpeg: FfmpegStatus
  node: NodeStatus
}

export interface UploadedVideo {
  token: string
  fileName: string
  size: number
}

/** href only for http(s); otherwise null so it shows as plain text. */
export function safeHref(u: string | null | undefined): string | null {
  if (!u) return null
  try {
    const p = new URL(u)
    return p.protocol === "http:" || p.protocol === "https:" ? u : null
  } catch {
    return null
  }
}

export const MAX_SOURCE_URLS = 5
export const MAX_SOURCE_VIDEOS = 3
/** Limit of videos per Master Data analysis job. */
export const MAX_JOB_VIDEOS = 10
export const MAX_VIDEO_BYTES = 500 * 1024 * 1024

/** The risk text, the same as on the server; shown in the production form and the yt-dlp install dialog. */
export const RISK_TEXT =
  "Re-uploading someone else's script or assets as they are can draw copyright claims (Content ID, takedown, strike) on the target platform. Downloading from YouTube also breaks YouTube's terms of service. You decide how to use it; OpenACE records the origin of every external file."

const SOURCE_HOSTS = new Set([
  "youtube.com", "www.youtube.com", "m.youtube.com", "youtu.be",
  "tiktok.com", "www.tiktok.com", "m.tiktok.com", "vm.tiktok.com", "vt.tiktok.com",
  "instagram.com", "www.instagram.com",
])

export const BAD_SOURCE_HOST = "links must be from YouTube, TikTok, or Instagram"

/** One link per line: whitespace is trimmed, blank lines and duplicates are skipped; the error message is the same as the server's. */
export function parseSourceUrls(text: string, limit = MAX_SOURCE_URLS): { urls: string[]; error: string } {
  const urls: string[] = []
  for (const raw of text.split("\n")) {
    const line = raw.trim()
    if (!line || urls.includes(line)) continue
    let u: URL
    try {
      u = new URL(line)
    } catch {
      return { urls: [], error: BAD_SOURCE_HOST }
    }
    if ((u.protocol !== "http:" && u.protocol !== "https:") || !SOURCE_HOSTS.has(u.hostname)) {
      return { urls: [], error: BAD_SOURCE_HOST }
    }
    urls.push(line)
  }
  if (urls.length > limit) return { urls: [], error: `at most ${limit} reference links` }
  return { urls, error: "" }
}

/** Quick check before upload; "" means it passes. `count` = the number of videos already in the list. */
export function checkSourceVideo(f: { name: string; size: number }, count: number, max = MAX_SOURCE_VIDEOS): string {
  if (!/\.(mp4|mov|webm)$/i.test(f.name)) return "the file must be an MP4, MOV, or WebM video"
  if (f.size > MAX_VIDEO_BYTES) return "the video is larger than 500 MiB"
  if (count >= max) return `at most ${max} reference videos`
  return ""
}

export interface TaskEvent {
  kind: string
  text: string
  at: string
}

export interface TaskProgress {
  taskId: string
  tool: string
  stage: string
  percent: number
}

export interface RemotionStatus {
  node: string
  state: string
  log: string[] | null
  /** The render.gpu setting only applies on a macOS server. */
  gpuSupported: boolean
}

export interface NewSession {
  profileId: string
  dir?: string
  prompt?: string
}

export function parseTags(s: string): string[] {
  return s.split(",").map((t) => t.trim()).filter(Boolean)
}

const str = (v: unknown) => (typeof v === "string" ? v : "")
const REST_KINDS: readonly string[] = ["rate", "quota", "refused"]

function parseRests(raw: unknown): CredentialRest[] {
  if (!Array.isArray(raw)) return []
  const out: CredentialRest[] = []
  for (const r of raw) {
    if (!r || typeof r !== "object") continue
    const x = r as Record<string, unknown>
    if (typeof x.use !== "string" || typeof x.kind !== "string" || !REST_KINDS.includes(x.kind)) continue
    out.push({ use: x.use, kind: x.kind as RestKind, until: str(x.until), message: str(x.message) })
  }
  return out
}

function parseAccounts(raw: unknown): CredentialAccount[] {
  if (!Array.isArray(raw)) return []
  const out: CredentialAccount[] = []
  for (const r of raw) {
    if (!r || typeof r !== "object") continue
    const x = r as Record<string, unknown>
    if (typeof x.id !== "string") continue
    out.push({
      id: x.id,
      label: str(x.label),
      position: typeof x.position === "number" ? x.position : out.length,
      updatedAt: str(x.updatedAt),
      lastUsedAt: str(x.lastUsedAt),
      rests: parseRests(x.rests),
    })
  }
  return out
}

/** Only known fields, field by field: a key value never reaches the UI. */
export function parseCredentials(raw: unknown): CredentialStatus[] {
  if (!Array.isArray(raw)) return []
  const out: CredentialStatus[] = []
  for (const r of raw) {
    if (r && typeof r === "object" && typeof (r as CredentialStatus).provider === "string") {
      const c = r as Record<string, unknown>
      out.push({
        provider: c.provider as string,
        set: c.set === true,
        updatedAt: str(c.updatedAt),
        accounts: parseAccounts(c.accounts),
      })
    }
  }
  return out
}

export function buildAssetForm(v: { kind: string; name: string; description: string; tags: string; files: File[] }): FormData {
  const fd = new FormData()
  fd.append("kind", v.kind)
  fd.append("name", v.name.trim())
  fd.append("description", v.description)
  fd.append("tags", parseTags(v.tags).join(","))
  for (const f of v.files) fd.append("files", f, f.name)
  return fd
}

export function encodeInput(data: string): string {
  return JSON.stringify({ type: "input", data })
}

export function closeMessage(code: number): string {
  return code === 1000 ? "[session ended]" : "[connection lost]"
}

export function encodeResize(cols: number, rows: number): string {
  return JSON.stringify({ type: "resize", cols, rows })
}

/** HTTPError is what request() throws for a non-OK answer: the server's
 * message, plus the HTTP status for callers that need it. */
export class HTTPError extends Error {
  readonly status: number
  constructor(message: string, status: number) {
    super(message)
    this.name = "HTTPError"
    this.status = status
  }
}

/** httpStatus is the HTTP status of a failed request, or undefined for
 * other errors (e.g. no network). */
export const httpStatus = (e: unknown): number | undefined => (e instanceof HTTPError ? e.status : undefined)

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, init)
  if (!res.ok) {
    let msg = `HTTP ${res.status}`
    try {
      const body = await res.json()
      if (body && typeof body.error === "string") msg = body.error
    } catch {
      /* body is not JSON */
    }
    throw new HTTPError(msg, res.status)
  }
  if (res.status === 204) return undefined as T
  // 202 and the like can come without a body.
  const text = await res.text()
  return (text ? JSON.parse(text) : undefined) as T
}

const json = (method: string, body: unknown): RequestInit => ({
  method,
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify(body),
})

export const listAgents = () => request<AgentInfo[]>("/api/agents")
export const listProfiles = () => request<Profile[]>("/api/profiles")
export const createProfile = (p: NewProfile) => request<Profile>("/api/profiles", json("POST", p))
export const updateProfile = (id: string, p: Omit<NewProfile, "agentId">) =>
  request<Profile>(`/api/profiles/${encodeURIComponent(id)}`, json("PUT", p))
export const listAgentModels = (agentId: string) =>
  request<AgentModels>(`/api/agents/${encodeURIComponent(agentId)}/models`)
export const deleteProfile = (id: string) =>
  request<void>(`/api/profiles/${encodeURIComponent(id)}`, { method: "DELETE" })
export const listSessions = () => request<SessionInfo[]>("/api/sessions")
export const createSession = (s: NewSession) => request<SessionInfo>("/api/sessions", json("POST", s))
export const killSession = (id: string) =>
  request<void>(`/api/sessions/${encodeURIComponent(id)}`, { method: "DELETE" })

export const getRemotion = () => request<RemotionStatus>("/api/remotion")
export const setupRemotion = () => request<void>("/api/remotion/setup", { method: "POST" })

export const listTeams = () => request<Team[]>("/api/teams")
export const listRoles = () => request<RoleInfo[]>("/api/roles")
const enc = encodeURIComponent
export const saveTeam = (t: Team) => request<void>(`/api/teams/${enc(t.id)}`, json("PUT", t))
export const deleteTeam = (id: string) => request<void>(`/api/teams/${enc(id)}`, { method: "DELETE" })
export const saveRole = (r: RoleInfo) => request<void>(`/api/roles/${enc(r.id)}`, json("PUT", r))
export const deleteRole = (id: string) => request<void>(`/api/roles/${enc(id)}`, { method: "DELETE" })
export const listSkills = () => request<SkillSummary[]>("/api/skills")
export const getSkill = (name: string) => request<SkillDetail>(`/api/skills/${enc(name)}`)
export const saveSkill = (name: string, content: string) =>
  request<void>(`/api/skills/${enc(name)}`, json("PUT", { content }))
export const importSkill = (dir: string) => request<unknown>("/api/skills/import", json("POST", { dir }))
export const resetSkill = (name: string) => request<void>(`/api/skills/${enc(name)}/reset`, { method: "POST" })
export const deleteSkill = (name: string) => request<void>(`/api/skills/${enc(name)}`, { method: "DELETE" })

export const listImageEngines = () => request<ImageEngine[]>("/api/image-engines")
export const saveImageEngine = (e: ImageEngine) => request<void>(`/api/image-engines/${enc(e.id)}`, json("PUT", e))
export const deleteImageEngine = (id: string) => request<void>(`/api/image-engines/${enc(id)}`, { method: "DELETE" })
export const setDefaultImageEngine = (id: string) =>
  request<void>(`/api/image-engines/${enc(id)}/default`, { method: "POST" })

export const getSettings = () => request<Settings>("/api/settings")
export const saveSettings = (s: Settings) => request<void>("/api/settings", json("PUT", s))
export const listCredentials = async () => parseCredentials(await request<unknown>("/api/credentials"))
export const saveCredential = (provider: string, value: string) =>
  request<void>(`/api/credentials/${enc(provider)}`, json("PUT", { value }))
export const deleteCredential = (provider: string) =>
  request<void>(`/api/credentials/${enc(provider)}`, { method: "DELETE" })
export const addAccount = async (provider: string, label: string, value: string) => {
  await request<unknown>(`/api/credentials/${enc(provider)}/accounts`, json("POST", { label, value }))
}
export const updateAccount = (provider: string, id: string, change: { label?: string; value?: string }) =>
  request<void>(`/api/credentials/${enc(provider)}/accounts/${enc(id)}`, json("PATCH", change))
export const deleteAccount = (provider: string, id: string) =>
  request<void>(`/api/credentials/${enc(provider)}/accounts/${enc(id)}`, { method: "DELETE" })
export const reorderAccounts = (provider: string, ids: string[]) =>
  request<void>(`/api/credentials/${enc(provider)}/order`, json("PUT", { ids }))

export interface BridgeQuota {
  label: string
  remaining: number
  /** 0 for a per-model cooldown, which has no window size. */
  total: number
  /** Omitted when Google did not say. */
  resetAt?: string
}

/** A model (or, with model "", the whole account) that rests until `until`. */
export interface BridgeCooldown {
  model: string
  until: string
}

export interface BridgeAccount {
  id: string
  label: string
  email: string
  status: "ready" | "resting" | "needs_sign_in" | "blocked" | "disabled"
  reason: string
  models: string[]
  quota: BridgeQuota[]
  lastUsedAt?: string
  /** False when the owner turned the account off. */
  enabled: boolean
  /** When Google last answered this account's quota read; omitted when never. */
  lastRefreshedAt?: string
  cooldowns: BridgeCooldown[]
}

export const listBridgeAccounts = () => request<BridgeAccount[]>("/api/bridge/accounts")
export interface BridgeLogin {
  id: string
  authUrl: string
  /** False when port 51121 is busy: the user pastes the landing address instead. */
  listening: boolean
}
export const startBridgeLogin = (opts: { label?: string; account?: string }) =>
  request<BridgeLogin>("/api/bridge/logins", json("POST", opts))
/** Blocks until the sign-in finishes (up to 5 minutes); abort with the signal. */
export const waitBridgeLogin = (id: string, signal?: AbortSignal) =>
  request<BridgeAccount>(`/api/bridge/logins/${enc(id)}/wait`, { method: "POST", signal })
export const submitBridgeLoginCode = (id: string, url: string) =>
  request<void>(`/api/bridge/logins/${enc(id)}/code`, json("POST", { url }))
export const cancelBridgeLogin = (id: string) => request<void>(`/api/bridge/logins/${enc(id)}`, { method: "DELETE" })
export const renameBridgeAccount = (id: string, label: string) =>
  request<void>(`/api/bridge/accounts/${enc(id)}`, json("PATCH", { label }))
export const setBridgeAccountEnabled = (id: string, enabled: boolean) =>
  request<void>(`/api/bridge/accounts/${enc(id)}`, json("PATCH", { enabled }))
/** Live models and quota for one account. */
export const refreshBridgeAccount = (id: string) =>
  request<void>(`/api/bridge/accounts/${enc(id)}/refresh`, { method: "POST" })
export const reorderBridgeAccounts = (ids: string[]) =>
  request<void>("/api/bridge/accounts/order", json("PUT", { ids }))
export const deleteBridgeAccount = (id: string) =>
  request<void>(`/api/bridge/accounts/${enc(id)}`, { method: "DELETE" })
/** Live models and quota. The owner's refresh also lifts verification blocks; an automatic one
 * ({ auto: true }) leaves them. */
export const refreshBridgeAccounts = (opts: { auto?: boolean } = {}) =>
  request<void>(`/api/bridge/accounts/refresh${opts.auto ? "?auto=1" : ""}`, { method: "POST" })

export interface AssetFilter {
  kind?: string
  status?: string
  q?: string
}
export const listAssets = (f: AssetFilter = {}) => {
  const qs = new URLSearchParams()
  if (f.kind) qs.set("kind", f.kind)
  if (f.status) qs.set("status", f.status)
  if (f.q) qs.set("q", f.q)
  const s = qs.toString()
  return request<AssetInfo[]>(`/api/assets${s ? `?${s}` : ""}`)
}
export const getAsset = (id: string) => request<AssetDetail>(`/api/assets/${enc(id)}`)
export const createAsset = (fd: FormData) => request<AssetInfo>("/api/assets", { method: "POST", body: fd })
export const updateAsset = (id: string, fd: FormData) =>
  request<AssetInfo>(`/api/assets/${enc(id)}`, { method: "PUT", body: fd })
export const activateAsset = (id: string) => request<void>(`/api/assets/${enc(id)}/activate`, { method: "POST" })
export const archiveAsset = (id: string) => request<void>(`/api/assets/${enc(id)}/archive`, { method: "POST" })
export const deleteAsset = (id: string) => request<void>(`/api/assets/${enc(id)}`, { method: "DELETE" })
export const assetFileURL = (id: string, version: number, name: string) =>
  `/api/assets/${enc(id)}/v/${version}/files/${enc(name)}`
export const saveArtifactAsAsset = (
  productionId: string,
  body: { path: string; kind: string; name: string; description: string; tags: string[] },
) => request<AssetInfo>(`/api/productions/${enc(productionId)}/artifacts/save-asset`, json("POST", body))

/** XMLHttpRequest, not fetch, so there is upload progress. Same-origin, no special headers. */
export function uploadSourceVideo(file: File, onProgress: (percent: number) => void, signal?: AbortSignal): Promise<UploadedVideo> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open("POST", "/api/uploads/source-video")
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && e.total > 0) onProgress(Math.round((e.loaded / e.total) * 100))
    }
    xhr.onerror = () => reject(new Error("connection lost during upload"))
    xhr.onabort = () => reject(new Error("upload canceled"))
    if (signal) {
      if (signal.aborted) return reject(new Error("upload canceled"))
      signal.addEventListener("abort", () => xhr.abort(), { once: true })
    }
    xhr.onload = () => {
      let body: unknown
      try {
        body = JSON.parse(xhr.responseText)
      } catch {
        /* not JSON */
      }
      if (xhr.status >= 200 && xhr.status < 300 && body && typeof (body as UploadedVideo).token === "string") {
        resolve(body as UploadedVideo)
        return
      }
      const msg = body && typeof (body as { error?: unknown }).error === "string" ? (body as { error: string }).error : `HTTP ${xhr.status}`
      reject(new Error(msg))
    }
    const fd = new FormData()
    fd.append("file", file, file.name)
    xhr.send(fd)
  })
}

export const getPrereqs = () => request<Prereqs>("/api/prereqs")
export const installNode = () => request<void>("/api/prereqs/node/install", { method: "POST" })
export const installYtdlp = () => request<void>("/api/prereqs/yt-dlp/install", { method: "POST" })

export const getSetup = () => request<SetupStatus>("/api/setup")
export const setupStep = (step: SetupStep, action: "confirm" | "skip") =>
  request<void>("/api/setup/step", json("POST", { step, action }))
export const finishSetup = (later: boolean) => request<void>("/api/setup/finish", json("POST", { later }))
export const restartSetup = () => request<void>("/api/setup/restart", { method: "POST" })
export const dismissReminder = (step: SetupStep) => request<void>("/api/setup/dismiss", json("POST", { step }))
/** Opens the desktop app's folder dialog; path is "" when cancelled. */
export const pickHome = () => request<{ path: string }>("/api/setup/home/pick", { method: "POST" })
/** Restarts the server on another data folder (desktop app only). */
export const switchHome = (path: string) => request<void>("/api/setup/home", json("POST", { path }))
export const refreshPath = () => request<void>("/api/setup/path/refresh", { method: "POST" })
export const signinAgent = (agentId: string) => request<SessionInfo>("/api/setup/signin", json("POST", { agentId }))
export const setDefaultProfile = (profileId: string) =>
  request<{ updated: number }>("/api/setup/default-profile", json("POST", { profileId }))

export const listProductions = (kind = "content") =>
  request<ProductionInfo[]>(`/api/productions?kind=${encodeURIComponent(kind)}`)
export const createProduction = (p: NewProduction) =>
  request<{ production: ProductionInfo; tasks: TaskInfo[] }>("/api/productions", json("POST", p))
export const getProduction = (id: string) =>
  request<{ production: ProductionInfo; tasks: TaskInfo[]; artifacts: ArtifactInfo[] }>(
    `/api/productions/${encodeURIComponent(id)}`,
  )
export const getTask = (id: string) =>
  request<{ task: TaskInfo; events: TaskEvent[] }>(`/api/tasks/${encodeURIComponent(id)}`)
export const retryTask = (id: string, profileId?: string, note?: string) =>
  request<void>(
    `/api/tasks/${encodeURIComponent(id)}/retry`,
    json("POST", { ...(profileId ? { profileId } : {}), ...(note ? { note } : {}) }),
  )
export const approveTask = (id: string) =>
  request<TaskInfo>(`/api/tasks/${encodeURIComponent(id)}/approve`, { method: "POST" })
export interface RevisionIssue {
  role: string
  roleName: string
  target: string
  problem: string
  fix: string
}
export const getRevision = (id: string) =>
  request<{ round: string; issues: RevisionIssue[] }>(`/api/tasks/${encodeURIComponent(id)}/revision`)
export const reviseTask = (id: string) =>
  request<TaskInfo>(`/api/tasks/${encodeURIComponent(id)}/revise`, { method: "POST" })
export const getDirector = (prodId: string) => request<DirectorInfo>(`/api/productions/${enc(prodId)}/director`)
export const startDirector = (prodId: string, profileId: string) =>
  request<DirectorInfo>(`/api/productions/${enc(prodId)}/director`, json("POST", { profileId }))
export const stopDirector = (prodId: string) =>
  request<void>(`/api/productions/${enc(prodId)}/director`, { method: "DELETE" })
export const sendDirectorMessage = (prodId: string, text: string) =>
  request<ChatMessage>(`/api/productions/${enc(prodId)}/director/messages`, json("POST", { text }))
export const stopTask = (id: string) =>
  request<void>(`/api/tasks/${encodeURIComponent(id)}/stop`, { method: "POST" })
export const answerTask = (id: string, text: string) =>
  request<void>(`/api/tasks/${encodeURIComponent(id)}/answer`, json("POST", { text }))
export interface ExportFile {
  name: string
  bytes: number
}
export interface ExportManifest {
  platform: string
  files: ExportFile[] | null
  seconds?: number
  srt?: boolean
  packedAt: string
}
export interface ExportPackage {
  platform: string
  manifest: ExportManifest | null
  files: ExportFile[] | null
}
export interface UploadInfo {
  id: string
  productionId: string
  accountId?: string
  privacy: string
  status: string
  videoId: string
  error: string
  bytesSent: number
  bytesTotal: number
  createdAt: string
  updatedAt: string
}
export interface ExportInfo {
  packages: ExportPackage[] | null
  uploads: UploadInfo[] | null
}
/** The YouTube OAuth client; channels are social accounts. */
export interface YouTubeStatus {
  clientSet: boolean
  clientId: string
}
export interface YouTubeUploadOptions {
  privacy: "private" | "unlisted"
  madeForKids: boolean
  syntheticMedia: boolean
  /** The social account (channel) to upload to; the server picks the brand's only channel when empty. */
  accountId?: string
}
export type SocialPlatform = "youtube" | "instagram" | "facebook" | "tiktok"
export interface SocialAccount {
  id: string
  platform: SocialPlatform
  name: string
  handle: string
  url: string
  personaId: string
  personaName: string
  externalId: string
  /** Meaningful for YouTube only: a token is stored for the channel. */
  connected: boolean
}
export interface SocialAccountInput {
  name: string
  handle: string
  url: string
  personaId: string
}

export const getExport = (productionId: string) =>
  request<ExportInfo>(`/api/productions/${encodeURIComponent(productionId)}/export`)
export const exportZipURL = (productionId: string, platform: string) =>
  `/api/productions/${encodeURIComponent(productionId)}/export/${encodeURIComponent(platform)}/zip`
export const getYouTube = () => request<YouTubeStatus>("/api/youtube")
export const saveYouTubeClient = (clientId: string, clientSecret: string) =>
  request<void>("/api/youtube/client", json("PUT", { clientId, clientSecret }))
export const deleteYouTubeClient = () => request<void>("/api/youtube/client", { method: "DELETE" })
export const listSocialAccounts = () => request<SocialAccount[]>("/api/social-accounts")
export const createSocialAccount = (platform: Exclude<SocialPlatform, "youtube">, a: SocialAccountInput) =>
  request<SocialAccount>("/api/social-accounts", json("POST", { platform, ...a }))
/** Replaces handle, url and brand, so every field is always sent. */
export const updateSocialAccount = (id: string, a: SocialAccountInput) =>
  request<SocialAccount>(`/api/social-accounts/${encodeURIComponent(id)}`, json("PUT", a))
export const deleteSocialAccount = (id: string) =>
  request<void>(`/api/social-accounts/${encodeURIComponent(id)}`, { method: "DELETE" })
/** Starts the Google consent flow for a new channel, or reconnects accountId. */
export const connectYouTubeChannel = (accountId?: string) =>
  request<{ authUrl: string }>("/api/social-accounts/youtube/connect", json("POST", accountId ? { accountId } : {}))
export const uploadYouTube = (productionId: string, o: YouTubeUploadOptions) =>
  request<UploadInfo>(`/api/productions/${encodeURIComponent(productionId)}/youtube`, json("POST", o))

export const fileURL = (productionId: string, path: string, version?: number) =>
  `/api/productions/${encodeURIComponent(productionId)}/files/${path.split("/").map(encodeURIComponent).join("/")}${version ? `?v=${version}` : ""}`

function wsURL(path: string): string {
  const proto = location.protocol === "https:" ? "wss:" : "ws:"
  return `${proto}//${location.host}${path}`
}

export type EventMessage =
  | { type: "session"; data: SessionInfo }
  | { type: "task"; data: TaskInfo }
  | { type: "production"; data: ProductionInfo }
  | { type: "taskProgress"; data: TaskProgress }
  | { type: "chat"; data: ChatMessage }
  | { type: "director"; data: DirectorEvent }
  | { type: "youtubeUpload"; data: UploadInfo }
  | { type: "youtube"; data: YouTubeStatus }
  | { type: "social"; data: SocialAccount[] }
  | { type: "gdrive"; data: DriveStatus }
  | { type: "gdriveArchive"; data: DriveArchiveStatus }
  | { type: "copywriting" | "visualStyle" | "persona" | "plan"; data: { id: string; deleted?: boolean } }

const EVENT_TYPES = new Set(["session", "task", "production", "taskProgress", "chat", "director", "youtubeUpload", "youtube", "social", "gdrive", "gdriveArchive", "copywriting", "visualStyle", "persona", "plan"])

export function parseEvent(raw: string): EventMessage | null {
  try {
    const m = JSON.parse(raw)
    if (!m || typeof m !== "object" || m.data == null || typeof m.data !== "object") return null
    if (!EVENT_TYPES.has(m.type)) return null
    return m as EventMessage
  } catch {
    return null
  }
}

export function openEvents(onMessage: (m: EventMessage) => void, onOpen?: () => void): WebSocket {
  const ws = new WebSocket(wsURL("/api/events"))
  ws.onopen = () => onOpen?.()
  ws.onmessage = (e) => {
    const m = parseEvent(e.data as string)
    if (m) onMessage(m)
  }
  return ws
}

export function openTerm(id: string): WebSocket {
  const ws = new WebSocket(wsURL(`/api/sessions/${encodeURIComponent(id)}/term`))
  ws.binaryType = "arraybuffer"
  return ws
}

// ---- Master Data (Copywriting, Visual) and Persona ----

export type MasterKind = "copywriting" | "visual"

export interface SourceInfo {
  key: string
  url: string
  platform: string
  creator: string
  title: string
}

export interface CopySignature {
  hookType: string
  structure: string[]
  ctaPattern: string
  persuasion: string
  length: string
}

/** `format` and `transcript` are filled only in the detail, not in the list. */
export interface Copywriting {
  id: string
  name: string
  language: string
  source: SourceInfo
  signature: CopySignature
  format?: string
  transcript?: string
  productionId: string
  productionExists: boolean
  createdAt: string
  updatedAt: string
}

export interface VisualSignature {
  palette: string[]
  typography: string
  pacing: string
  camera: string
}

/** `style` is filled only in the detail, not in the list. */
export interface VisualStyle {
  id: string
  name: string
  summary: string
  family: string
  artStyle: string
  signature: VisualSignature
  style?: string
  frames: string[]
  sources: SourceInfo[]
  productionId: string
  productionExists: boolean
  createdAt: string
  updatedAt: string
}

export interface VisualTaxonomy {
  families: { name: string; artStyles: string[] }[]
}

export interface JobSkip {
  video: string
  reason: string
}

export interface MasterJobResult {
  job: ProductionInfo | null
  tasks?: TaskInfo[]
  skipped: JobSkip[]
}

export interface PersonaColor {
  name: string
  hex: string
  role: string
}

export interface PersonaIdentity {
  slogan: string
  story: string
  vision: string
  mission: string
  culture: string
  audience: string
  offerings: string
  personality: string
  tone: string
  language: string
  communication: string
  behavior: string
  colors: PersonaColor[]
  fonts: { heading: string; body: string }
  sensory: string
  designNotes: string
  /** Gemini voice reference (gemini:<Name>); empty means the default voice. */
  voice: string
}

export interface Persona {
  id: string
  name: string
  description: string
  identity: Partial<PersonaIdentity>
  logo: boolean
  /** Accounts linked to this brand; only the single-persona read carries it. */
  socialAccounts?: SocialAccount[]
  createdAt: string
  updatedAt: string
}

export interface PersonaInput {
  name: string
  description: string
  identity: PersonaIdentity
}

const qs = (p: Record<string, string | undefined>) => {
  const u = new URLSearchParams()
  for (const [k, v] of Object.entries(p)) if (v) u.set(k, v)
  const s = u.toString()
  return s ? `?${s}` : ""
}

export const listCopywritings = (q?: string) => request<Copywriting[]>(`/api/copywritings${qs({ q })}`)
export const getCopywriting = (id: string) => request<Copywriting>(`/api/copywritings/${encodeURIComponent(id)}`)
export const updateCopywriting = (id: string, body: { name: string; format: string }) =>
  request<Copywriting>(`/api/copywritings/${encodeURIComponent(id)}`, json("PUT", body))
export const deleteCopywriting = (id: string) =>
  request<void>(`/api/copywritings/${encodeURIComponent(id)}`, { method: "DELETE" })

export const listVisualStyles = (q?: string, family?: string) =>
  request<VisualStyle[]>(`/api/visual-styles${qs({ q, family })}`)
export const getVisualStyle = (id: string) => request<VisualStyle>(`/api/visual-styles/${encodeURIComponent(id)}`)
export const updateVisualStyle = (id: string, body: { name: string; summary: string; style: string }) =>
  request<VisualStyle>(`/api/visual-styles/${encodeURIComponent(id)}`, json("PUT", body))
export const deleteVisualStyle = (id: string) =>
  request<void>(`/api/visual-styles/${encodeURIComponent(id)}`, { method: "DELETE" })
export const visualFrameURL = (id: string, name: string) =>
  `/api/visual-styles/${encodeURIComponent(id)}/frames/${encodeURIComponent(name)}`
export const getVisualTaxonomy = () => request<VisualTaxonomy>("/api/visual-taxonomy")

/** Error from startMasterJob; `skipped` is filled when the server refuses the job and reports the skipped videos. */
export class MasterJobError extends Error {
  skipped: JobSkip[]
  constructor(message: string, skipped: JobSkip[]) {
    super(message)
    this.skipped = skipped
  }
}

export async function startMasterJob(
  kind: MasterKind,
  body: { sourceUrls: string[]; sourceVideos: string[]; profileId: string; name?: string },
): Promise<MasterJobResult> {
  const res = await fetch(`/api/masterdata/${encodeURIComponent(kind)}/jobs`, json("POST", body))
  let data: unknown
  try {
    data = await res.json()
  } catch {
    /* body is not JSON */
  }
  const d = (data ?? {}) as { error?: unknown; skipped?: JobSkip[] | null }
  if (!res.ok) {
    const msg = typeof d.error === "string" ? d.error : `HTTP ${res.status}`
    if (Array.isArray(d.skipped)) throw new MasterJobError(msg, d.skipped)
    throw new Error(msg)
  }
  const r = data as MasterJobResult
  return { ...r, skipped: r.skipped ?? [] }
}

export const listPersonas = () => request<Persona[]>("/api/personas")
export const getPersona = (id: string) => request<Persona>(`/api/personas/${encodeURIComponent(id)}`)
export const createPersona = (p: PersonaInput) => request<Persona>("/api/personas", json("POST", p))
export const updatePersona = (id: string, p: PersonaInput) =>
  request<Persona>(`/api/personas/${encodeURIComponent(id)}`, json("PUT", p))
export const deletePersona = (id: string) =>
  request<void>(`/api/personas/${encodeURIComponent(id)}`, { method: "DELETE" })
export const uploadPersonaLogo = (id: string, file: File) => {
  const fd = new FormData()
  fd.append("file", file, file.name)
  return request<Persona>(`/api/personas/${encodeURIComponent(id)}/logo`, { method: "PUT", body: fd })
}
export const personaLogoURL = (id: string, version: string) =>
  `/api/personas/${encodeURIComponent(id)}/logo?v=${encodeURIComponent(version)}`

// ---- Content Planner ----

export type PlanStatus = "menyusun" | "siap" | "gagal"
export type PlanItemStatus = "direncanakan" | "diproduksi" | "selesai"

export interface Plan {
  id: string
  personaId: string
  personaName: string
  personaMissing: boolean
  copywritingId: string
  copywritingName: string
  copywritingMissing: boolean
  visualStyleId: string
  visualStyleName: string
  visualStyleMissing: boolean
  startDate: string
  endDate: string
  days: number
  perDay: number
  generateMode: "now" | "before"
  generateDaysBefore: number
  direction: string
  jobId: string
  status: PlanStatus
  rebuilding: boolean
  itemCount: number
  createdAt: string
  autoEnabled: boolean
  /** Profile per role of the title-to-video team, used by the scheduler. */
  roles: Record<string, string>
  /** Why the schedule of this plan can't run; "" when nothing blocks it or auto is off. */
  scheduleBlock: string
}

export interface PlanItem {
  id: string
  planId: string
  jobId: string
  date: string
  slot: number
  title: string
  goal: string
  personaId: string
  personaName: string
  personaMissing: boolean
  copywritingId: string
  copywritingName: string
  copywritingMissing: boolean
  visualStyleId: string
  visualStyleName: string
  visualStyleMissing: boolean
  status: PlanItemStatus
  productionId: string
  /** "" without a link, else the linked production's status, or "missing" when it is gone. */
  productionStatus: string
  /** The item may be produced again (its video failed). */
  canReproduce: boolean
  scheduleState: "" | "off" | "scheduled" | "waiting" | "error"
  scheduleError: string
  /** True when the error is the stored one, so Retry applies. */
  scheduleErrorStored: boolean
  /** YYYY-MM-DD, "" for mode now. */
  dueDate: string
}

export interface NewPlan {
  personaId: string
  copywritingId: string
  visualStyleId: string
  startDate: string
  days: number
  perDay: number
  generateMode: "now" | "before"
  generateDaysBefore: number
  direction: string
  profileId: string
  autoEnabled: boolean
  roles: Record<string, string>
}

export const createPlan = (p: NewPlan) => request<{ plan: Plan; job: ProductionInfo }>("/api/plans", json("POST", p))
export const listPlans = () => request<Plan[]>("/api/plans")
export const listPlanItems = (from: string, to: string, personaId?: string) =>
  request<PlanItem[]>(`/api/plan-items${qs({ from, to, personaId })}`)
export const updatePlanItem = (
  id: string,
  patch: Partial<Pick<PlanItem, "title" | "goal" | "copywritingId" | "visualStyleId">>,
) => request<PlanItem>(`/api/plan-items/${encodeURIComponent(id)}`, json("PATCH", patch))
export const deletePlanItem = (id: string) =>
  request<void>(`/api/plan-items/${encodeURIComponent(id)}`, { method: "DELETE" })
export const deletePlan = (id: string) => request<void>(`/api/plans/${encodeURIComponent(id)}`, { method: "DELETE" })

export const updatePlanSchedule = (id: string, patch: { autoEnabled?: boolean; roles?: Record<string, string> }) =>
  request<Plan>(`/api/plans/${encodeURIComponent(id)}`, json("PATCH", patch))
export const retrySchedule = (itemId: string) =>
  request<PlanItem>(`/api/plan-items/${encodeURIComponent(itemId)}/retry-schedule`, { method: "POST" })

export interface ScheduleSettings {
  parallel: number
  block: string
}
export const getScheduleSettings = () => request<ScheduleSettings>("/api/settings/schedule")
export const saveScheduleSettings = (parallel: number) =>
  request<ScheduleSettings>("/api/settings/schedule", json("PUT", { parallel }))

export const produceItem = (id: string, roles: Record<string, string>) =>
  request<{ production: ProductionInfo; tasks: TaskInfo[]; item: PlanItem }>(
    `/api/plan-items/${encodeURIComponent(id)}/produce`,
    json("POST", { roles }),
  )

export interface TTSVoice {
  id: string
  name: string
  labels: Record<string, string>
  provider: "gemini"
}
export interface TTSVoiceList {
  voices: TTSVoice[]
}
export const listTTSVoices = () => request<TTSVoiceList>("/api/tts/voices")

export interface DriveStatus {
  clientSet: boolean
  clientId: string
  connected: boolean
  account: string
  folderId: string
  folderName: string
  folderUrl: string
  auto: boolean
}
export interface DriveArchiveStatus {
  productionId: string
  state: "" | "uploading" | "done" | "failed"
  folderUrl: string
  error: string
  bytesFreed: number
  bytesSent: number
  bytesTotal: number
  active: boolean
  archived: boolean
  finishedAt: string | null
}

export const getDrive = () => request<DriveStatus>("/api/gdrive")
export const saveDriveClient = (clientId: string, clientSecret: string) =>
  request<void>("/api/gdrive/client", json("PUT", { clientId, clientSecret }))
export const deleteDriveClient = () => request<void>("/api/gdrive/client", { method: "DELETE" })
export const connectDrive = () => request<{ authUrl: string }>("/api/gdrive/connect", { method: "POST" })
export const disconnectDrive = () => request<void>("/api/gdrive/disconnect", { method: "POST" })
export const createDriveFolder = (name: string) => request<DriveStatus>("/api/gdrive/folder", json("PUT", { name }))
export const setDriveAuto = (enabled: boolean) => request<DriveStatus>("/api/gdrive/auto", json("PUT", { enabled }))
export interface RecentUpload {
  productionId: string
  title: string
  /** RFC3339. */
  at: string
  youtube: UploadInfo | null
  drive: DriveArchiveStatus | null
}
export const listRecentUploads = (limit?: number) =>
  request<RecentUpload[]>(`/api/uploads/recent${qs({ limit: limit === undefined ? undefined : String(limit) })}`)

export const getDriveArchive = (productionId: string) =>
  request<DriveArchiveStatus>(`/api/productions/${encodeURIComponent(productionId)}/gdrive`)
export const startDriveArchive = (productionId: string) =>
  request<DriveArchiveStatus>(`/api/productions/${encodeURIComponent(productionId)}/gdrive`, { method: "POST" })
