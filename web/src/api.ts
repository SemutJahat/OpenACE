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

function wsURL(path: string): string {
  const proto = location.protocol === "https:" ? "wss:" : "ws:"
  return `${proto}//${location.host}${path}`
}

export function openEvents(onSession: (s: SessionInfo) => void): WebSocket {
  const ws = new WebSocket(wsURL("/api/events"))
  ws.onmessage = (e) => {
    try {
      onSession(JSON.parse(e.data as string) as SessionInfo)
    } catch {
      /* abaikan pesan rusak */
    }
  }
  return ws
}

export function openTerm(id: string): WebSocket {
  const ws = new WebSocket(wsURL(`/api/sessions/${encodeURIComponent(id)}/term`))
  ws.binaryType = "arraybuffer"
  return ws
}
