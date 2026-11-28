import { useCallback, useEffect, useState } from "react"
import {
  createProduction,
  listAssets,
  listCopywritings,
  listImageEngines,
  listPersonas,
  listProfiles,
  listRoles,
  listTeams,
  listVisualStyles,
  type AssetInfo,
  type Copywriting,
  type ImageEngine,
  type Persona,
  type Profile,
  type RoleInfo,
  type Team,
  type VisualStyle,
} from "../api"
import { toast } from "sonner"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Textarea } from "@/components/ui/textarea"
import { useAssetThumbs, thumbKey } from "../useAssetThumbs"
import { AssetThumb } from "../pages/Assets"
import { Pick } from "./planner/NewPlanDialog"
import { roleProfile } from "../roleProfile"

const TITLE_TEAM = "judul-ke-video"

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
  onBusyChange,
}: {
  teams: Team[]
  profiles: Profile[]
  roleInfos: RoleInfo[]
  engines: ImageEngine[]
  assets: AssetInfo[]
  onCreated: (id: string) => void
  onCancel: () => void
  /** Reports whether the form is submitting. */
  onBusyChange?: (busy: boolean) => void
}) {
  const [title, setTitle] = useState("")
  const [brief, setBrief] = useState("")
  // Analysis teams (Master Data) have their own path, not this form.
  const pickable = teams.filter((t) => t.contentType !== "analisis")
  const [teamId, setTeamId] = useState(pickable[0]?.id ?? "")
  const [imageEngine, setImageEngine] = useState("")
  const [assetIds, setAssetIds] = useState<string[]>([])
  const thumbs = useAssetThumbs(assets)
  const [language, setLanguage] = useState("en")
  const [platforms, setPlatforms] = useState<string[]>([])
  const [roles, setRoles] = useState<Record<string, string>>({})
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  const [directorProfileId, setDirectorProfileId] = useState("")
  const [goal, setGoal] = useState("")
  const [personas, setPersonas] = useState<Persona[]>([])
  const [copies, setCopies] = useState<Copywriting[]>([])
  const [styles, setStyles] = useState<VisualStyle[]>([])
  const [personaId, setPersonaId] = useState("")
  const [copywritingId, setCopywritingId] = useState("")
  const [visualStyleId, setVisualStyleId] = useState("")

  useEffect(() => {
    onBusyChange?.(busy)
  }, [busy, onBusyChange])
  useEffect(() => () => onBusyChange?.(false), [onBusyChange])

  const team = teams.find((t) => t.id === teamId)
  const titleVideo = teamId === TITLE_TEAM
  useEffect(() => {
    if (!titleVideo) return
    let live = true
    Promise.all([listPersonas(), listCopywritings(), listVisualStyles()])
      .then(([pe, cw, vs]) => {
        if (!live) return
        setPersonas(pe ?? [])
        setCopies(cw ?? [])
        setStyles(vs ?? [])
      })
      .catch((e) => live && toast.error((e as Error).message))
    return () => {
      live = false
    }
  }, [titleVideo])
  const roleIds = Array.from(new Set((team?.stages ?? []).map((s) => s.role)))
  // the owner's choice, then the team default, then the role default, then the first profile (empty strings are skipped)
  const profileFor = (r: string) => roleProfile(r, roles, team, roleInfos, profiles)

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    setBusy(true)
    try {
      const map: Record<string, string> = {}
      for (const r of roleIds) map[r] = profileFor(r)
      const res = await createProduction({ title, brief, teamId, ...(titleVideo ? {} : { language }), platforms, roles: map, imageEngine, assetIds, ...(directorProfileId ? { directorProfileId } : {}), ...(titleVideo ? { goal: goal.trim(), personaId, copywritingId, visualStyleId } : {}) })
      toast.success("Production created")
      onCreated(res.production.id)
    } catch (err) {
      setError((err as Error).message)
      toast.error(`Couldn't create the production: ${(err as Error).message}`)
    } finally {
      setBusy(false)
    }
  }

  const DEFAULT = "__default"
  return (
    <form className="grid gap-4" onSubmit={submit}>
      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      <div className="grid gap-2">
        <Label htmlFor="prod-title">Title</Label>
        <Input id="prod-title" value={title} onChange={(e) => setTitle(e.target.value)} required />
      </div>
      {titleVideo ? (
        <>
          <div className="grid gap-2">
            <Label htmlFor="prod-goal">Goal (optional)</Label>
            <Textarea id="prod-goal" value={goal} onChange={(e) => setGoal(e.target.value)} rows={3} />
          </div>
          <Pick
            id="prod-persona"
            label="Persona"
            value={personaId}
            onChange={setPersonaId}
            options={personas}
            empty="No personas yet. Create one on the Personas page."
          />
          <Pick
            id="prod-copy"
            label="Copywriting"
            value={copywritingId}
            onChange={setCopywritingId}
            options={copies}
            empty="No copywriting yet. Add one in Master Data › Copywriting."
          />
          <Pick
            id="prod-visual"
            label="Visual style"
            value={visualStyleId}
            onChange={setVisualStyleId}
            options={styles}
            empty="No visual styles yet. Add one in Master Data › Visual."
          />
        </>
      ) : (
        <div className="grid gap-2">
          <Label htmlFor="prod-brief">Brief</Label>
          <Textarea id="prod-brief" value={brief} onChange={(e) => setBrief(e.target.value)} rows={5} required />
        </div>
      )}
      <div className="grid grid-cols-2 gap-4">
        <div className="grid gap-2">
          <Label>Team</Label>
          <Select
            value={teamId}
            onValueChange={(v) => {
              setTeamId(v)
              setRoles({})
            }}
          >
            <SelectTrigger className="w-full" aria-label="Team">
              <SelectValue placeholder="Choose a team" />
            </SelectTrigger>
            <SelectContent>
              {pickable.map((t) => (
                <SelectItem key={t.id} value={t.id}>
                  {t.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        {titleVideo ? (
          <p className="self-end pb-2 text-sm text-muted-foreground">The persona's language is used.</p>
        ) : (
          <div className="grid gap-2">
            <Label htmlFor="prod-language">Content language</Label>
            <Input id="prod-language" value={language} onChange={(e) => setLanguage(e.target.value)} required />
          </div>
        )}
      </div>
      <fieldset className="grid gap-2">
        <legend className="mb-2 text-sm font-medium">Platform</legend>
        <div className="grid grid-cols-2 gap-2">
          {PLATFORMS.map((p) => (
            <Label key={p.id} className="flex items-center gap-2 rounded-md border px-3 py-2 font-normal">
              <Checkbox
                checked={platforms.includes(p.id)}
                onCheckedChange={(c) => setPlatforms((cur) => (c === true ? [...cur.filter((x) => x !== p.id), p.id] : cur.filter((x) => x !== p.id)))}
              />
              {p.label}
            </Label>
          ))}
        </div>
      </fieldset>
      {roleIds.map((r) => (
        <div key={r} className="grid gap-2">
          <Label>Profile for the {roleInfos.find((x) => x.id === r)?.name ?? r} role</Label>
          <Select value={profileFor(r)} onValueChange={(v) => setRoles((cur) => ({ ...cur, [r]: v }))}>
            <SelectTrigger className="w-full" aria-label={`Profile for the ${roleInfos.find((x) => x.id === r)?.name ?? r} role`}>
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
        </div>
      ))}
      <div className="grid grid-cols-2 gap-4">
        <div className="grid gap-2">
          <Label>Image engine (optional)</Label>
          <Select value={imageEngine || DEFAULT} onValueChange={(v) => setImageEngine(v === DEFAULT ? "" : v)}>
            <SelectTrigger className="w-full" aria-label="Image engine">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={DEFAULT}>(default)</SelectItem>
              {engines.map((en) => (
                <SelectItem key={en.id} value={en.id}>
                  {en.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="grid gap-2">
          <Label>Director (optional)</Label>
          <Select value={directorProfileId || DEFAULT} onValueChange={(v) => setDirectorProfileId(v === DEFAULT ? "" : v)}>
            <SelectTrigger className="w-full" aria-label="Director">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={DEFAULT}>No Director</SelectItem>
              {profiles.map((p) => (
                <SelectItem key={p.id} value={p.id}>
                  {p.name} ({p.model || "default"})
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>
      <fieldset className="grid gap-2">
        <legend className="mb-2 text-sm font-medium">Assets (optional)</legend>
        <div className="grid max-h-56 gap-2 overflow-auto sm:grid-cols-2">
          {assets.map((a) => (
            <Label key={a.id} className="flex items-center gap-2 rounded-md border px-2 py-1.5 font-normal">
              <Checkbox
                checked={assetIds.includes(a.id)}
                onCheckedChange={(c) => setAssetIds((cur) => (c === true ? [...cur.filter((x) => x !== a.id), a.id] : cur.filter((x) => x !== a.id)))}
              />
              <AssetThumb asset={a} file={thumbs[thumbKey(a)]} className="small" />
              <span className="min-w-0 truncate">{a.name}</span>
            </Label>
          ))}
        </div>
        {assets.length === 0 && <span className="text-sm text-muted-foreground">No active assets yet.</span>}
      </fieldset>
      {profiles.length === 0 && <p className="text-sm text-muted-foreground">Create a profile on the Agents page first.</p>}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" disabled={busy || !teamId || profiles.length === 0 || (titleVideo && (!personaId || !copywritingId || !visualStyleId))}>
          {busy ? "Creating..." : "Create production"}
        </Button>
      </DialogFooter>
    </form>
  )
}

/** The "New production" dialog. It loads its own teams, profiles, roles, engines and assets each time it opens. */
export function NewProductionDialog({
  open,
  onOpenChange,
  onCreated,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  onCreated: (id: string) => void
}) {
  const [data, setData] = useState<{
    teams: Team[]
    profiles: Profile[]
    roleInfos: RoleInfo[]
    engines: ImageEngine[]
    assets: AssetInfo[]
  } | null>(null)
  const [error, setError] = useState("")
  // The dialog can't be dismissed by outside click or Esc while the form is submitting.
  const [formBusy, setFormBusy] = useState(false)

  const load = useCallback(async () => {
    try {
      const [teams, profiles, roleInfos, engines, assets] = await Promise.all([
        listTeams(),
        listProfiles(),
        listRoles(),
        listImageEngines(),
        listAssets({ status: "active" }),
      ])
      setData({ teams: teams ?? [], profiles: profiles ?? [], roleInfos: roleInfos ?? [], engines: engines ?? [], assets: assets ?? [] })
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])

  // Reload on every open: setup may have just created the first profile. The form mounts only
  // once the lists are here, since it picks its first team when it mounts.
  useEffect(() => {
    if (!open) return
    setData(null)
    load()
  }, [open, load])

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        data-ui
        className="max-h-[90vh] overflow-y-auto sm:max-w-2xl"
        onInteractOutside={(e) => {
          if (formBusy) e.preventDefault()
        }}
        onEscapeKeyDown={(e) => {
          if (formBusy) e.preventDefault()
        }}
      >
        <DialogHeader>
          <DialogTitle>New production</DialogTitle>
          <DialogDescription>Fill in the brief and choose the team that will do the work.</DialogDescription>
        </DialogHeader>
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        {data ? (
          <NewProduction
            {...data}
            onCreated={(id) => {
              onOpenChange(false)
              onCreated(id)
            }}
            onCancel={() => onOpenChange(false)}
            onBusyChange={setFormBusy}
          />
        ) : (
          !error && <p className="text-sm text-muted-foreground">Loading...</p>
        )}
      </DialogContent>
    </Dialog>
  )
}
