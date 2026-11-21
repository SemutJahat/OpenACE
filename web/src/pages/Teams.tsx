import { useCallback, useEffect, useState } from "react"
import {
  deleteTeam,
  listImageEngines,
  listProfiles,
  listRoles,
  listTeams,
  saveTeam,
  type ImageEngine,
  type Profile,
  type RoleInfo,
  type Team,
} from "../api"
import { newId } from "../ids"
import FlowEditor from "../components/FlowEditor"
import { validateFlow } from "../flow"

const CONTENT_TYPES = [
  { id: "video", label: "Video" },
  { id: "carousel", label: "Carousel" },
]

const EMPTY: Team = { id: "", name: "", contentType: "video", stages: [], roles: {}, imageEngines: {}, builtin: false }

function TeamEditor({
  team,
  isNew,
  roles,
  profiles,
  engines,
  existingIds,
  onSaved,
  onCancel,
}: {
  team: Team
  isNew: boolean
  roles: RoleInfo[]
  profiles: Profile[]
  engines: ImageEngine[]
  existingIds: string[]
  onSaved: () => void
  onCancel: () => void
}) {
  const [t, setT] = useState<Team>(team)
  const [error, setError] = useState("")
  useEffect(() => {
    setT(team)
    setError("")
  }, [team])

  const stages = t.stages ?? []
  const roleIds = Array.from(new Set(stages.map((s) => s.role).filter(Boolean)))
  const roleName = (id: string) => roles.find((r) => r.id === id)?.name ?? id

  const setMap = (key: "roles" | "imageEngines", role: string, value: string) => {
    const m = { ...(t[key] ?? {}) }
    if (value) m[role] = value
    else delete m[role]
    setT({ ...t, [key]: m })
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    const problem = validateFlow(stages)
    if (problem) return setError(problem)
    // buang pemetaan untuk peran yang tidak ada di alur
    const keep = (m: Record<string, string> | null) => Object.fromEntries(Object.entries(m ?? {}).filter(([k]) => roleIds.includes(k)))
    let id = t.id
    if (isNew) {
      const n = newId(t.name, existingIds)
      if (n.error) return setError(n.error)
      id = n.id!
    }
    const clean = stages.map((s) => ({ ...s, id: s.id.trim(), after: (s.after ?? []).map((a) => a.trim()) }))
    try {
      await saveTeam({ ...t, id, stages: clean, roles: keep(t.roles), imageEngines: keep(t.imageEngines) })
      onSaved()
    } catch (err) {
      setError((err as Error).message)
    }
  }

  async function remove() {
    setError("")
    try {
      await deleteTeam(t.id)
      onSaved()
    } catch (err) {
      setError((err as Error).message)
    }
  }

  return (
    <form className="form wide" onSubmit={submit}>
      <h3>{isNew ? "Team baru" : `Ubah team: ${team.name}`}</h3>
      {error && <div className="error">{error}</div>}
      <label>
        Nama
        <input value={t.name} onChange={(e) => setT({ ...t, name: e.target.value })} required />
      </label>
      <label>
        Jenis konten
        <select value={t.contentType} onChange={(e) => setT({ ...t, contentType: e.target.value })}>
          {CONTENT_TYPES.map((c) => (
            <option key={c.id} value={c.id}>
              {c.label}
            </option>
          ))}
        </select>
      </label>
      <h4>Alur</h4>
      <FlowEditor stages={stages} roles={roles} onChange={(s) => setT({ ...t, stages: s })} />
      {roleIds.length > 0 && <h4>Peran di alur</h4>}
      {roleIds.map((r) => (
        <div className="flow-stage" key={r}>
          <b>{roleName(r)}</b>
          <label>
            Profil
            <select value={t.roles?.[r] ?? ""} onChange={(e) => setMap("roles", r, e.target.value)}>
              <option value="">(pilih saat membuat produksi)</option>
              {profiles.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name} ({p.model || "default"})
                </option>
              ))}
            </select>
          </label>
          <label>
            Mesin gambar
            <select value={t.imageEngines?.[r] ?? ""} onChange={(e) => setMap("imageEngines", r, e.target.value)}>
              <option value="">(default)</option>
              {engines.map((en) => (
                <option key={en.id} value={en.id}>
                  {en.name}
                </option>
              ))}
            </select>
          </label>
        </div>
      ))}
      <div className="row">
        <button type="submit">Simpan</button>
        <button type="button" onClick={onCancel}>
          Batal
        </button>
        {!isNew && (
          <button type="button" onClick={remove} disabled={team.builtin} title={team.builtin ? "Team bawaan tidak bisa dihapus" : ""}>
            Hapus
          </button>
        )}
      </div>
    </form>
  )
}

export default function Teams() {
  const [teams, setTeams] = useState<Team[]>([])
  const [roles, setRoles] = useState<RoleInfo[]>([])
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [engines, setEngines] = useState<ImageEngine[]>([])
  const [error, setError] = useState("")
  const [editing, setEditing] = useState<Team | null>(null)
  const [isNew, setIsNew] = useState(false)

  const load = useCallback(async () => {
    try {
      const [t, r, p, e] = await Promise.all([listTeams(), listRoles(), listProfiles(), listImageEngines()])
      setTeams(t ?? [])
      setRoles(r ?? [])
      setProfiles(p ?? [])
      setEngines(e ?? [])
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])

  return (
    <div>
      <div className="board-head">
        <h2>Team</h2>
        <button
          onClick={() => {
            setEditing({ ...EMPTY })
            setIsNew(true)
          }}
        >
          Team baru
        </button>
      </div>
      {error && <div className="error">{error}</div>}
      <ul className="list">
        {teams.map((t) => (
          <li
            key={t.id}
            className={editing?.id === t.id && !isNew ? "selected prod-item" : "prod-item"}
            onClick={() => {
              setEditing(t)
              setIsNew(false)
            }}
          >
            <span>
              <b>{t.name}</b> <span className="muted">· {t.contentType}</span> {t.builtin && <span className="badge">bawaan</span>}
              <div className="muted">{(t.stages ?? []).map((s) => s.id).join(" → ")}</div>
            </span>
          </li>
        ))}
        {teams.length === 0 && <li className="muted">Belum ada team.</li>}
      </ul>
      {editing && (
        <TeamEditor
          team={editing}
          isNew={isNew}
          roles={roles}
          profiles={profiles}
          engines={engines}
          existingIds={teams.map((x) => x.id)}
          onCancel={() => setEditing(null)}
          onSaved={() => {
            setEditing(null)
            load()
          }}
        />
      )}
    </div>
  )
}
