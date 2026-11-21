import { useCallback, useEffect, useState } from "react"
import {
  createProfile,
  deleteProfile,
  listAgents,
  listProfiles,
  type AgentInfo,
  type Profile,
} from "../api"
import ClonerPrereqs from "../components/ClonerPrereqs"
import RemotionSetup from "../components/RemotionSetup"
import ToolSettings from "../components/ToolSettings"
import YouTubeSettings from "../components/YouTubeSettings"

export default function Agents() {
  const [agents, setAgents] = useState<AgentInfo[]>([])
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [error, setError] = useState("")
  const [name, setName] = useState("")
  const [agentId, setAgentId] = useState("")
  const [model, setModel] = useState("")
  const [effort, setEffort] = useState("")
  const [extra, setExtra] = useState("")

  const load = useCallback(async () => {
    try {
      const [a, p] = await Promise.all([listAgents(), listProfiles()])
      setAgents(a ?? [])
      setProfiles(p ?? [])
      setAgentId((cur) => cur || (a?.[0]?.id ?? ""))
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])

  useEffect(() => {
    load()
  }, [load])

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    try {
      await createProfile({
        name,
        agentId,
        model,
        effort,
        extraArgs: extra.split(/\s+/).filter(Boolean),
      })
      setName("")
      setModel("")
      setEffort("")
      setExtra("")
      await load()
    } catch (err) {
      setError((err as Error).message)
    }
  }

  async function remove(id: string) {
    setError("")
    try {
      await deleteProfile(id)
      await load()
    } catch (err) {
      setError((err as Error).message)
    }
  }

  return (
    <div>
      <h2>Agent</h2>
      <div className="cards">
        {agents.map((a) => (
          <div className="card" key={a.id}>
            <h3>{a.name}</h3>
            <p className={a.installed ? "ok" : "warn"}>
              {a.installed ? `Terpasang · v${a.version}` : "Belum terpasang"}
            </p>
            {a.installed && a.path && <p className="muted">{a.path}</p>}
            {!a.installed && a.install && <pre>{a.install}</pre>}
            {a.homepage && (
              <a href={a.homepage} target="_blank" rel="noreferrer">
                {a.homepage}
              </a>
            )}
          </div>
        ))}
      </div>

      <h2>Profil</h2>
      {error && <div className="error">{error}</div>}
      <ul className="list">
        {profiles.map((p) => (
          <li key={p.id}>
            <span>
              <strong>{p.name}</strong> · {p.agentId}
              {p.model && ` · ${p.model}`}
              {p.effort && ` · ${p.effort}`}
              {p.extraArgs && p.extraArgs.length > 0 && ` · ${p.extraArgs.join(" ")}`}
            </span>
            <button onClick={() => remove(p.id)}>Hapus</button>
          </li>
        ))}
        {profiles.length === 0 && <li className="muted">Belum ada profil.</li>}
      </ul>

      <h3>Profil baru</h3>
      <form className="form" onSubmit={submit}>
        <label>
          Nama
          <input value={name} onChange={(e) => setName(e.target.value)} required />
        </label>
        <label>
          Agent
          <select value={agentId} onChange={(e) => setAgentId(e.target.value)} required>
            {agents.map((a) => (
              <option key={a.id} value={a.id}>
                {a.name}
              </option>
            ))}
          </select>
        </label>
        <label>
          Model
          <input value={model} onChange={(e) => setModel(e.target.value)} />
        </label>
        <label>
          Effort
          <input value={effort} onChange={(e) => setEffort(e.target.value)} />
        </label>
        <label>
          Argumen tambahan
          <input value={extra} onChange={(e) => setExtra(e.target.value)} placeholder="--debug --foo" />
        </label>
        <button type="submit">Simpan profil</button>
      </form>

      <ToolSettings />
      <YouTubeSettings />
      <RemotionSetup />
      <ClonerPrereqs />
    </div>
  )
}
