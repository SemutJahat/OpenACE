import { useCallback, useEffect, useRef, useState } from "react"
import {
  createProduction,
  parseSourceUrls,
  RISK_TEXT,
  listProductions,
  listProfiles,
  listAssets,
  listImageEngines,
  listRoles,
  listTeams,
  type AssetInfo,
  type ImageEngine,
  type ProductionInfo,
  type Profile,
  type RoleInfo,
  type Team,
} from "../api"
import { COLUMNS, productionStatusLabel } from "../board"
import { useEvents } from "../useEvents"
import { useAssetThumbs, thumbKey } from "../useAssetThumbs"
import { AssetThumb } from "./Assets"
import Board from "./Board"
import SourceVideoInput from "../components/SourceVideoInput"
import { roleProfile } from "../roleProfile"

const PLATFORMS = [
  { id: "youtube-shorts", label: "YouTube Shorts" },
  { id: "instagram", label: "Instagram" },
  { id: "facebook", label: "Facebook" },
  { id: "tiktok", label: "TikTok" },
]

function NewProduction({
  teams,
  profiles,
  roleInfos,
  engines,
  assets,
  onCreated,
  onCancel,
}: {
  teams: Team[]
  profiles: Profile[]
  roleInfos: RoleInfo[]
  engines: ImageEngine[]
  assets: AssetInfo[]
  onCreated: (id: string) => void
  onCancel: () => void
}) {
  const [title, setTitle] = useState("")
  const [brief, setBrief] = useState("")
  const [teamId, setTeamId] = useState(teams[0]?.id ?? "")
  const [imageEngine, setImageEngine] = useState("")
  const [assetIds, setAssetIds] = useState<string[]>([])
  const thumbs = useAssetThumbs(assets)
  const [language, setLanguage] = useState("id")
  const [platforms, setPlatforms] = useState<string[]>([])
  const [roles, setRoles] = useState<Record<string, string>>({})
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  const [links, setLinks] = useState("")
  const [videos, setVideos] = useState<string[]>([])
  const [uploading, setUploading] = useState(false)
  const [directorProfileId, setDirectorProfileId] = useState("")

  const team = teams.find((t) => t.id === teamId)
  const roleIds = Array.from(new Set((team?.stages ?? []).map((s) => s.role)))
  // pilihan pemilik, lalu default team, lalu default peran, lalu profil pertama (string kosong dilewati)
  const profileFor = (r: string) => roleProfile(r, roles, team, roleInfos, profiles)

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    const parsed = parseSourceUrls(links)
    if (parsed.error) {
      setError(parsed.error)
      return
    }
    setBusy(true)
    try {
      const map: Record<string, string> = {}
      for (const r of roleIds) map[r] = profileFor(r)
      const res = await createProduction({ title, brief, teamId, language, platforms, roles: map, imageEngine, assetIds, sourceUrls: parsed.urls, sourceVideos: videos, ...(directorProfileId ? { directorProfileId } : {}) })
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
        Team
        <select
          value={teamId}
          onChange={(e) => {
            setTeamId(e.target.value)
            setRoles({})
          }}
          required
        >
          {teams.map((t) => (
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
          Profil untuk peran {roleInfos.find((x) => x.id === r)?.name ?? r}
          <select value={profileFor(r)} onChange={(e) => setRoles((cur) => ({ ...cur, [r]: e.target.value }))}>
            {profiles.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name} ({p.model || "default"})
              </option>
            ))}
          </select>
        </label>
      ))}
      <label>
        Mesin gambar (opsional)
        <select value={imageEngine} onChange={(e) => setImageEngine(e.target.value)}>
          <option value="">(default)</option>
          {engines.map((en) => (
            <option key={en.id} value={en.id}>
              {en.name}
            </option>
          ))}
        </select>
      </label>
      <label>
        Director (opsional)
        <select value={directorProfileId} onChange={(e) => setDirectorProfileId(e.target.value)}>
          <option value="">Tanpa Director</option>
          {profiles.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name} ({p.model || "default"})
            </option>
          ))}
        </select>
      </label>
      <label>
        Tautan referensi (satu per baris, maks 5)
        <textarea
          value={links}
          onChange={(e) => setLinks(e.target.value)}
          rows={3}
          placeholder="https://www.youtube.com/watch?v=..."
        />
      </label>
      {links.trim() && <p className="warn">{RISK_TEXT}</p>}
      <SourceVideoInput
        onChange={(tokens, busyNow) => {
          setVideos(tokens)
          setUploading(busyNow)
        }}
      />
      <fieldset className="platforms asset-pick">
        <legend>Aset (opsional)</legend>
        {assets.map((a) => (
          <label key={a.id} className="check asset-option">
            <input
              type="checkbox"
              checked={assetIds.includes(a.id)}
              onChange={(e) => setAssetIds((cur) => (e.target.checked ? [...cur, a.id] : cur.filter((x) => x !== a.id)))}
            />
            <AssetThumb asset={a} file={thumbs[thumbKey(a)]} className="small" />
            {a.name}
          </label>
        ))}
        {assets.length === 0 && <span className="muted">Belum ada aset aktif.</span>}
      </fieldset>
      <div className="row">
        <button type="submit" disabled={busy || uploading || !teamId || profiles.length === 0}>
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
  const [teams, setTeams] = useState<Team[]>([])
  const [engines, setEngines] = useState<ImageEngine[]>([])
  const [assets, setAssets] = useState<AssetInfo[]>([])
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [error, setError] = useState("")
  const [creating, setCreating] = useState(false)
  const [roleInfos, setRoleInfos] = useState<RoleInfo[]>([])
  const [open, setOpen] = useState("")
  const openRef = useRef("")
  openRef.current = open
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)

  const load = useCallback(async () => {
    try {
      const [p, t, pr, r, en, as] = await Promise.all([
        listProductions(),
        listTeams(),
        listProfiles(),
        listRoles(),
        listImageEngines(),
        listAssets({ status: "active" }),
      ])
      setProductions(p ?? [])
      setTeams(t ?? [])
      setEngines(en ?? [])
      setAssets(as ?? [])
      setProfiles(pr ?? [])
      setRoleInfos(r ?? [])
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])

  useEffect(() => {
    load()
    return () => clearTimeout(timer.current)
  }, [load])

  const refreshList = useCallback(() => {
    clearTimeout(timer.current)
    timer.current = setTimeout(() => {
      if (openRef.current) return // papan sedang terbuka, daftar dimuat saat kembali
      listProductions()
        .then((p) => {
          setProductions(p ?? [])
          setError("")
        })
        .catch((e) => setError((e as Error).message))
    }, 500)
  }, [])

  useEvents((m) => {
    if (m.type === "production" || m.type === "task") refreshList() // ringkasan jumlah per kolom ikut berubah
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
          teams={teams}
          profiles={profiles}
          roleInfos={roleInfos}
          engines={engines}
          assets={assets}
          onCreated={(id) => {
            setCreating(false)
            setOpen(id)
          }}
          onCancel={() => setCreating(false)}
        />
      )}
      <ul className="list">
        {productions.map((p) => {
          const tpl = teams.find((t) => t.id === p.templateId)
          return (
            <li key={p.id} onClick={() => setOpen(p.id)} className="prod-item">
              <span>
                <b>{p.title}</b> <span className="muted">· {tpl?.name ?? p.templateId}</span>{" "}
                <span className={`badge prod-${p.status}`}>{productionStatusLabel(p.status)}</span>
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
