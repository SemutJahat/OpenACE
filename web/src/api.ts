import type { TaskInfo } from "./board"

export interface AgentInfo {
  id: string
  name: string
  installed: boolean
  path: string
  version: string
  signIn: string
  install: string
  homepage: string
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

export interface SessionInfo {
  id: string
  profileId: string
  agentId: string
  dir: string
  state: string
  exitCode: number | null
  createdAt: string
}

export interface TemplateStage {
  id: string
  role: string
  after: string[] | null
}

export interface Template {
  id: string
  name: string
  contentType: string
  stages: TemplateStage[]
}

export interface RoleInfo {
  id: string
  name: string
  goal: string
  outputs: string[] | null
}

export interface ProductionInfo {
  id: string
  title: string
  brief: string
  templateId: string
  language: string
  platforms: string[] | null
  roles: Record<string, string> | null
  status: string
  createdAt: string
  taskCounts: Record<string, number> | null
}

export interface NewProduction {
  title: string
  brief: string
  templateId: string
  language: string
  platforms: string[]
  roles: Record<string, string>
}

export interface ArtifactInfo {
  path: string
  kind: string
  version: number
  origin: string
  taskId: string
  createdAt: string
}

export interface TaskEvent {
  kind: string
  text: string
  at: string
}

export interface NewSession {
  profileId: string
  dir?: string
  prompt?: string
}

export function encodeInput(data: string): string {
  return JSON.stringify({ type: "input", data })
}

export function closeMessage(code: number): string {
  return code === 1000 ? "[sesi selesai]" : "[koneksi terputus]"
}

export function encodeResize(cols: number, rows: number): string {
  return JSON.stringify({ type: "resize", cols, rows })
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, init)
  if (!res.ok) {
    let msg = `HTTP ${res.status}`
    try {
      const body = await res.json()
      if (body && typeof body.error === "string") msg = body.error
    } catch {
      /* body bukan JSON */
    }
    throw new Error(msg)
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

const json = (method: string, body: unknown): RequestInit => ({
  method,
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify(body),
})

export const listAgents = () => request<AgentInfo[]>("/api/agents")
export const listProfiles = () => request<Profile[]>("/api/profiles")
export const createProfile = (p: NewProfile) => request<Profile>("/api/profiles", json("POST", p))
export const deleteProfile = (id: string) =>
  request<void>(`/api/profiles/${encodeURIComponent(id)}`, { method: "DELETE" })
export const listSessions = () => request<SessionInfo[]>("/api/sessions")
export const createSession = (s: NewSession) => request<SessionInfo>("/api/sessions", json("POST", s))
export const killSession = (id: string) =>
  request<void>(`/api/sessions/${encodeURIComponent(id)}`, { method: "DELETE" })

export const listTemplates = () => request<Template[]>("/api/templates")
export const listRoles = () => request<RoleInfo[]>("/api/roles")
export const listProductions = () => request<ProductionInfo[]>("/api/productions")
export const createProduction = (p: NewProduction) =>
  request<{ production: ProductionInfo; tasks: TaskInfo[] }>("/api/productions", json("POST", p))
export const getProduction = (id: string) =>
  request<{ production: ProductionInfo; tasks: TaskInfo[]; artifacts: ArtifactInfo[] }>(
    `/api/productions/${encodeURIComponent(id)}`,
  )
export const getTask = (id: string) =>
  request<{ task: TaskInfo; events: TaskEvent[] }>(`/api/tasks/${encodeURIComponent(id)}`)
export const retryTask = (id: string, profileId?: string) =>
  request<void>(`/api/tasks/${encodeURIComponent(id)}/retry`, json("POST", profileId ? { profileId } : {}))
export const stopTask = (id: string) =>
  request<void>(`/api/tasks/${encodeURIComponent(id)}/stop`, { method: "POST" })
export const answerTask = (id: string, text: string) =>
  request<void>(`/api/tasks/${encodeURIComponent(id)}/answer`, json("POST", { text }))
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

export function parseEvent(raw: string): EventMessage | null {
  try {
    const m = JSON.parse(raw)
    if (!m || typeof m !== "object" || m.data == null || typeof m.data !== "object") return null
    if (m.type !== "session" && m.type !== "task" && m.type !== "production") return null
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
