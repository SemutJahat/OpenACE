import { useCallback, useEffect, useState } from "react"
import { ArrowRightIcon, LayersIcon, PlusIcon } from "@radix-ui/react-icons"
import { toast } from "sonner"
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
import { cleanStages, validateFlow } from "../flow"
import { showImageEngine } from "../teamEditor"
import { PageHeader } from "@/components/app/PageHeader"
import { EmptyState } from "@/components/app/EmptyState"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Separator } from "@/components/ui/separator"
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Skeleton } from "@/components/ui/skeleton"
import { LibraryField, LibrarySelect } from "@/components/libraryFields"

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
  const [busy, setBusy] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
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
    if (problem) {
      setError(problem)
      return
    }
    // drop mappings for roles that are not in the flow
    const keep = (m: Record<string, string> | null) => Object.fromEntries(Object.entries(m ?? {}).filter(([k]) => roleIds.includes(k)))
    let id = t.id
    if (isNew) {
      const n = newId(t.name, existingIds)
      if (n.error) {
        setError(n.error)
        return
      }
      id = n.id!
    }
    const clean = cleanStages(stages)
    setBusy(true)
    try {
      await saveTeam({ ...t, id, stages: clean, roles: keep(t.roles), imageEngines: keep(t.imageEngines) })
      toast.success("Team saved.")
      onSaved()
    } catch (err) {
      setError((err as Error).message)
      toast.error(`Couldn't save team: ${(err as Error).message}`)
    } finally {
      setBusy(false)
    }
  }

  async function remove() {
    setError("")
    try {
      await deleteTeam(t.id)
      toast.success("Team deleted.")
      onSaved()
    } catch (err) {
      setError((err as Error).message)
      toast.error(`Couldn't delete team: ${(err as Error).message}`)
      throw err
    }
  }

  return (
    <form className="flex min-h-0 flex-1 flex-col" onSubmit={submit}>
      <SheetHeader>
        <SheetTitle>{isNew ? "New team" : `Edit team: ${team.name}`}</SheetTitle>
        <SheetDescription>Set the stage flow, roles, profiles and image engines for this team.</SheetDescription>
      </SheetHeader>
      <div className="flex-1 space-y-5 overflow-y-auto px-4 pb-4">
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        <div className="grid gap-4 sm:grid-cols-2">
          <LibraryField label="Name" htmlFor="team-name">
            <Input id="team-name" value={t.name} onChange={(e) => setT({ ...t, name: e.target.value })} required />
          </LibraryField>
          <LibraryField label="Content type">
            <LibrarySelect
              value={t.contentType}
              onChange={(v) => setT({ ...t, contentType: v })}
              options={CONTENT_TYPES.map((c) => ({ value: c.id, label: c.label }))}
              ariaLabel="Content type"
            />
          </LibraryField>
        </div>
        <Separator />
        <section className="space-y-3">
          <h3 className="text-sm font-medium">Flow</h3>
          <FlowEditor stages={stages} roles={roles} onChange={(s) => setT({ ...t, stages: s })} />
        </section>
        {roleIds.length > 0 && (
          <section className="space-y-3">
            <Separator />
            <h3 className="text-sm font-medium">Roles in the flow</h3>
            {roleIds.map((r) => (
              <div key={r} className="rounded-lg border bg-card/50 p-3">
                <div className="mb-2 text-sm font-medium">{roleName(r)}</div>
                <div className="grid gap-3 sm:grid-cols-2">
                  <LibraryField label="Profile">
                    <LibrarySelect
                      value={t.roles?.[r] ?? ""}
                      onChange={(v) => setMap("roles", r, v)}
                      emptyLabel="(choose when creating a production)"
                      options={profiles.map((p) => ({ value: p.id, label: `${p.name} (${p.model || "default"})` }))}
                      ariaLabel={`Profile ${roleName(r)}`}
                    />
                  </LibraryField>
                  {showImageEngine(
                    roles.find((x) => x.id === r),
                    t.imageEngines?.[r],
                  ) && (
                    <LibraryField label="Image engine">
                      <LibrarySelect
                        value={t.imageEngines?.[r] ?? ""}
                        onChange={(v) => setMap("imageEngines", r, v)}
                        emptyLabel="(default)"
                        options={engines.map((en) => ({ value: en.id, label: en.name }))}
                        ariaLabel={`Image engine ${roleName(r)}`}
                      />
                    </LibraryField>
                  )}
                </div>
              </div>
            ))}
          </section>
        )}
        {!isNew && team.builtin && <p className="text-sm text-muted-foreground">Built-in teams can't be deleted.</p>}
      </div>
      <SheetFooter className="flex-row border-t">
        <Button type="submit" disabled={busy}>
          Save
        </Button>
        <Button type="button" variant="outline" onClick={onCancel}>
          Cancel
        </Button>
        {!isNew && (
          <Button
            type="button"
            variant="destructive"
            className="ml-auto"
            onClick={() => setConfirmDelete(true)}
            disabled={team.builtin}
            title={team.builtin ? "Built-in teams can't be deleted" : ""}
          >
            Delete
          </Button>
        )}
      </SheetFooter>
      <ConfirmDialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        title={`Delete team ${team.name}?`}
        description="A deleted team can't be restored."
        confirmLabel="Delete"
        destructive
        onConfirm={remove}
      />
    </form>
  )
}

export default function Teams() {
  const [teams, setTeams] = useState<Team[]>([])
  const [roles, setRoles] = useState<RoleInfo[]>([])
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [engines, setEngines] = useState<ImageEngine[]>([])
  const [error, setError] = useState("")
  const [loaded, setLoaded] = useState(false)
  // `editing` stays set while the Sheet slides out, so its content doesn't go blank;
  // `editSeq` remounts the editor for every open.
  const [editing, setEditing] = useState<Team | null>(null)
  const [sheetOpen, setSheetOpen] = useState(false)
  const [editSeq, setEditSeq] = useState(0)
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
    } finally {
      setLoaded(true)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])

  const openEditor = (t: Team, fresh: boolean) => {
    setEditing(t)
    setIsNew(fresh)
    setEditSeq((n) => n + 1)
    setSheetOpen(true)
  }
  const startNew = () => openEditor({ ...EMPTY }, true)
  const edit = (t: Team) => openEditor(t, false)

  return (
    <div data-ui>
      <PageHeader
        title="Teams"
        description="The stage flow and roles for one content type."
        actions={
          <Button onClick={startNew}>
            <PlusIcon /> New team
          </Button>
        }
      />
      {error && (
        <Alert variant="destructive" className="mb-4">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      {!loaded ? (
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-32 rounded-xl" />
          ))}
        </div>
      ) : teams.length === 0 ? (
        <EmptyState
          icon={LayersIcon}
          title="No teams yet"
          description="Create a team to set up a stage flow and roles."
          action={
            <Button onClick={startNew}>
              <PlusIcon /> New team
            </Button>
          }
        />
      ) : (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {teams.map((t) => (
            <Card
              key={t.id}
              role="button"
              tabIndex={0}
              aria-label={`Edit team ${t.name}`}
              className="min-w-0 cursor-pointer py-4 transition-colors hover:bg-accent/40 focus-visible:ring-2 focus-visible:ring-ring"
              onClick={() => edit(t)}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === " ") {
                  e.preventDefault()
                  edit(t)
                }
              }}
            >
              <CardContent className="min-w-0 space-y-3 px-4">
                <div className="flex min-w-0 items-center gap-2">
                  <span className="min-w-0 flex-1 truncate font-medium" title={t.name}>
                    {t.name}
                  </span>
                  <Badge variant="secondary">{t.contentType}</Badge>
                  {t.builtin && <Badge variant="outline">built-in</Badge>}
                </div>
                <div className="flex flex-wrap items-center gap-1 text-xs text-muted-foreground">
                  {(t.stages ?? []).map((s, i) => (
                    <span key={`${s.id}-${i}`} className="flex items-center gap-1">
                      {i > 0 && <ArrowRightIcon aria-hidden className="size-3" />}
                      <span className="rounded bg-muted px-1.5 py-0.5 break-all">{s.id}</span>
                    </span>
                  ))}
                  {(t.stages ?? []).length === 0 && <span>No stages yet</span>}
                </div>
              </CardContent>
            </Card>
          ))}
        </div>
      )}
      <Sheet open={sheetOpen} onOpenChange={setSheetOpen}>
        <SheetContent data-ui className="w-[640px] gap-0 sm:max-w-[640px]">
          {editing && (
            <TeamEditor
              key={editSeq}
              team={editing}
              isNew={isNew}
              roles={roles}
              profiles={profiles}
              engines={engines}
              existingIds={teams.map((x) => x.id)}
              onCancel={() => setSheetOpen(false)}
              onSaved={() => {
                setSheetOpen(false)
                load()
              }}
            />
          )}
        </SheetContent>
      </Sheet>
    </div>
  )
}
