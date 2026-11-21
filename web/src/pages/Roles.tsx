import { useCallback, useEffect, useState } from "react"
import { newId } from "../ids"
import { deleteRole, listProfiles, listRoles, listSkills, saveRole, type Profile, type RoleInfo, type SkillSummary } from "../api"

const EMPTY: RoleInfo = { id: "", name: "", goal: "", instructions: "", outputs: [], skills: [], defaultProfileId: "", inUse: false }

function RoleEditor({
  role,
  isNew,
  skills,
  profiles,
  existingIds,
  onSaved,
  onCancel,
}: {
  role: RoleInfo
  isNew: boolean
  skills: SkillSummary[]
  profiles: Profile[]
  existingIds: string[]
  onSaved: () => void
  onCancel: () => void
}) {
  const [r, setR] = useState<RoleInfo>(role)
  const [outputs, setOutputs] = useState((role.outputs ?? []).join("\n"))
  const [error, setError] = useState("")
  useEffect(() => {
    setR(role)
    setOutputs((role.outputs ?? []).join("\n"))
    setError("")
  }, [role])

  const chosen = r.skills ?? []
  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    try {
      let id = r.id
      if (isNew) {
        const n = newId(r.name, existingIds)
        if (n.error) return setError(n.error)
        id = n.id!
      }
      await saveRole({ ...r, id, outputs: outputs.split("\n").map((x) => x.trim()).filter(Boolean) })
      onSaved()
    } catch (err) {
      setError((err as Error).message)
    }
  }
  async function remove() {
    setError("")
    try {
      await deleteRole(r.id)
      onSaved()
    } catch (err) {
      setError((err as Error).message)
    }
  }

  return (
    <form className="form wide" onSubmit={submit}>
      <h3>{isNew ? "Peran baru" : `Ubah peran: ${role.name}`}</h3>
      {error && <div className="error">{error}</div>}
      <label>
        Nama
        <input value={r.name} onChange={(e) => setR({ ...r, name: e.target.value })} required />
      </label>
      <label>
        Tujuan
        <input value={r.goal} onChange={(e) => setR({ ...r, goal: e.target.value })} />
      </label>
      <label>
        Instruksi
        <textarea value={r.instructions} onChange={(e) => setR({ ...r, instructions: e.target.value })} rows={8} />
      </label>
      <label>
        Output wajib (satu pola per baris)
        <textarea value={outputs} onChange={(e) => setOutputs(e.target.value)} rows={3} placeholder="naskah.md" />
      </label>
      <fieldset className="platforms">
        <legend>Skill</legend>
        {skills.map((s) => (
          <label key={s.name} className="check" title={s.description}>
            <input
              type="checkbox"
              checked={chosen.includes(s.name)}
              onChange={(e) => setR({ ...r, skills: e.target.checked ? [...chosen, s.name] : chosen.filter((x) => x !== s.name) })}
            />
            {s.name}
          </label>
        ))}
        {skills.length === 0 && <span className="muted">Belum ada skill.</span>}
      </fieldset>
      <label>
        Profil default
        <select value={r.defaultProfileId} onChange={(e) => setR({ ...r, defaultProfileId: e.target.value })}>
          <option value="">(pilih saat membuat produksi)</option>
          {profiles.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name} ({p.model || "default"})
            </option>
          ))}
        </select>
      </label>
      <div className="row">
        <button type="submit">Simpan</button>
        <button type="button" onClick={onCancel}>
          Batal
        </button>
        {!isNew && (
          <button type="button" onClick={remove} disabled={r.inUse} title={r.inUse ? "Dipakai oleh team" : ""}>
            Hapus
          </button>
        )}
      </div>
      {!isNew && r.inUse && <div className="muted">Peran ini dipakai oleh team, jadi tidak bisa dihapus.</div>}
    </form>
  )
}

export default function Roles() {
  const [roles, setRoles] = useState<RoleInfo[]>([])
  const [skills, setSkills] = useState<SkillSummary[]>([])
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [error, setError] = useState("")
  const [editing, setEditing] = useState<RoleInfo | null>(null)
  const [isNew, setIsNew] = useState(false)

  const load = useCallback(async () => {
    try {
      const [r, s, p] = await Promise.all([listRoles(), listSkills(), listProfiles()])
      setRoles(r ?? [])
      setSkills(s ?? [])
      setProfiles(p ?? [])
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
        <h2>Peran</h2>
        <button
          onClick={() => {
            setEditing({ ...EMPTY })
            setIsNew(true)
          }}
        >
          Peran baru
        </button>
      </div>
      {error && <div className="error">{error}</div>}
      <ul className="list">
        {roles.map((r) => (
          <li
            key={r.id}
            className={editing?.id === r.id && !isNew ? "selected prod-item" : "prod-item"}
            onClick={() => {
              setEditing(r)
              setIsNew(false)
            }}
          >
            <span>
              <b>{r.name}</b> <span className="muted">· {r.goal}</span>
              <div className="muted">{(r.skills ?? []).join(", ") || "tanpa skill"}</div>
            </span>
          </li>
        ))}
        {roles.length === 0 && <li className="muted">Belum ada peran.</li>}
      </ul>
      {editing && (
        <RoleEditor
          role={editing}
          isNew={isNew}
          skills={skills}
          profiles={profiles}
          existingIds={roles.map((x) => x.id)}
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
