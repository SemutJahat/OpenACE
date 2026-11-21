import { useCallback, useEffect, useState } from "react"
import {
  createProduction,
  listProductions,
  listProfiles,
  listTemplates,
  type ProductionInfo,
  type Profile,
  type Template,
} from "../api"
import { COLUMNS } from "../board"
import { useEvents } from "../useEvents"
import Board from "./Board"

const PLATFORMS = [
  { id: "youtube-shorts", label: "YouTube Shorts" },
  { id: "instagram", label: "Instagram" },
  { id: "facebook", label: "Facebook" },
  { id: "tiktok", label: "TikTok" },
]

function NewProduction({
  templates,
  profiles,
  onCreated,
  onCancel,
}: {
  templates: Template[]
  profiles: Profile[]
  onCreated: (id: string) => void
  onCancel: () => void
}) {
  const [title, setTitle] = useState("")
  const [brief, setBrief] = useState("")
  const [templateId, setTemplateId] = useState(templates[0]?.id ?? "")
  const [language, setLanguage] = useState("id")
  const [platforms, setPlatforms] = useState<string[]>([])
  const [roles, setRoles] = useState<Record<string, string>>({})
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)

  const tpl = templates.find((t) => t.id === templateId)
  const roleIds = Array.from(new Set((tpl?.stages ?? []).map((s) => s.role)))
  const roleProfile = (r: string) => roles[r] ?? profiles[0]?.id ?? ""

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    setBusy(true)
    try {
      const map: Record<string, string> = {}
      for (const r of roleIds) map[r] = roleProfile(r)
      const res = await createProduction({ title, brief, templateId, language, platforms, roles: map })
      onCreated(res.production.id)
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="form" onSubmit={submit}>
      <h3>Produksi baru</h3>
      {error && <div className="error">{error}</div>}
      <label>
        Judul
        <input value={title} onChange={(e) => setTitle(e.target.value)} required />
      </label>
      <label>
        Brief
        <textarea value={brief} onChange={(e) => setBrief(e.target.value)} rows={5} required />
      </label>
      <label>
        Template
        <select value={templateId} onChange={(e) => setTemplateId(e.target.value)} required>
          {templates.map((t) => (
            <option key={t.id} value={t.id}>
              {t.name}
            </option>
          ))}
        </select>
      </label>
      <label>
        Bahasa
        <input value={language} onChange={(e) => setLanguage(e.target.value)} required />
      </label>
      <fieldset className="platforms">
        <legend>Platform</legend>
        {PLATFORMS.map((p) => (
          <label key={p.id} className="check">
            <input
              type="checkbox"
              checked={platforms.includes(p.id)}
              onChange={(e) => setPlatforms((cur) => (e.target.checked ? [...cur, p.id] : cur.filter((x) => x !== p.id)))}
            />
            {p.label}
          </label>
        ))}
      </fieldset>
      {roleIds.map((r) => (
        <label key={r}>
          Profil untuk peran {r}
          <select value={roleProfile(r)} onChange={(e) => setRoles((cur) => ({ ...cur, [r]: e.target.value }))}>
            {profiles.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name} ({p.model || "default"})
              </option>
            ))}
          </select>
        </label>
      ))}
      <div className="row">
        <button type="submit" disabled={busy || !templateId || profiles.length === 0}>
          Buat produksi
        </button>
        <button type="button" onClick={onCancel}>
          Batal
        </button>
      </div>
      {profiles.length === 0 && <div className="muted">Buat profil dulu di halaman Agent.</div>}
    </form>
  )
}

export default function Productions() {
  const [productions, setProductions] = useState<ProductionInfo[]>([])
  const [templates, setTemplates] = useState<Template[]>([])
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [error, setError] = useState("")
  const [creating, setCreating] = useState(false)
  const [open, setOpen] = useState("")

  const load = useCallback(async () => {
    try {
      const [p, t, pr] = await Promise.all([listProductions(), listTemplates(), listProfiles()])
      setProductions(p ?? [])
      setTemplates(t ?? [])
      setProfiles(pr ?? [])
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])

  useEffect(() => {
    load()
  }, [load])

  useEvents((m) => {
    if (m.type === "production") {
      const p = m.data
      setProductions((cur) => {
        const i = cur.findIndex((x) => x.id === p.id)
        if (i < 0) return [p, ...cur]
        const next = cur.slice()
        next[i] = p
        return next
      })
    } else if (m.type === "task") {
      load() // ringkasan jumlah per kolom ikut berubah
    }
  }, load)

  if (open) return <Board productionId={open} profiles={profiles} onBack={() => { setOpen(""); load() }} />

  return (
    <div>
      <div className="board-head">
        <h2>Produksi</h2>
        {!creating && <button onClick={() => setCreating(true)}>Produksi baru</button>}
      </div>
      {error && <div className="error">{error}</div>}
      {creating && (
        <NewProduction
          templates={templates}
          profiles={profiles}
          onCreated={(id) => {
            setCreating(false)
            setOpen(id)
          }}
          onCancel={() => setCreating(false)}
        />
      )}
      <ul className="list">
        {productions.map((p) => {
          const tpl = templates.find((t) => t.id === p.templateId)
          return (
            <li key={p.id} onClick={() => setOpen(p.id)} className="prod-item">
              <span>
                <b>{p.title}</b> <span className="muted">· {tpl?.name ?? p.templateId}</span>{" "}
                <span className={`badge prod-${p.status}`}>{p.status}</span>
                <div className="muted">
                  {COLUMNS.filter((c) => p.taskCounts?.[c.key]).map((c) => `${c.label} ${p.taskCounts?.[c.key]}`).join(" · ") ||
                    "Belum ada tugas"}
                </div>
              </span>
            </li>
          )
        })}
        {productions.length === 0 && <li className="muted">Belum ada produksi.</li>}
      </ul>
    </div>
  )
}
