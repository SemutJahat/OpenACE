import { useCallback, useEffect, useState } from "react"
import { IdCardIcon, PlusIcon } from "@radix-ui/react-icons"
import { toast } from "sonner"
import { newId } from "../ids"
import { deleteRole, listProfiles, listRoles, listSkills, saveRole, type Profile, type RoleInfo, type SkillSummary } from "../api"
import { PageHeader } from "@/components/app/PageHeader"
import { EmptyState } from "@/components/app/EmptyState"
import { AgentAvatar } from "@/components/app/AgentAvatar"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import { LibraryField, LibrarySelect } from "@/components/libraryFields"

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
  const [busy, setBusy] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  useEffect(() => {
    setR(role)
    setOutputs((role.outputs ?? []).join("\n"))
    setError("")
  }, [role])

  const chosen = r.skills ?? []
  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    setBusy(true)
    try {
      let id = r.id
      if (isNew) {
        const n = newId(r.name, existingIds)
        if (n.error) {
          setError(n.error)
          return
        }
        id = n.id!
      }
      await saveRole({ ...r, id, outputs: outputs.split("\n").map((x) => x.trim()).filter(Boolean) })
      toast.success("Role saved.")
      onSaved()
    } catch (err) {
      setError((err as Error).message)
      toast.error(`Couldn't save role: ${(err as Error).message}`)
    } finally {
      setBusy(false)
    }
  }
  async function remove() {
    setError("")
    try {
      await deleteRole(r.id)
      toast.success("Role deleted.")
      onSaved()
    } catch (err) {
      setError((err as Error).message)
      toast.error(`Couldn't delete role: ${(err as Error).message}`)
      throw err
    }
  }

  return (
    <form className="flex min-h-0 flex-1 flex-col" onSubmit={submit}>
      <SheetHeader>
        <SheetTitle>{isNew ? "New role" : `Edit role: ${role.name}`}</SheetTitle>
        <SheetDescription>A role sets the goal, instructions and skills for one agent in a team flow.</SheetDescription>
      </SheetHeader>
      <div className="flex-1 space-y-4 overflow-y-auto px-4 pb-4">
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        <LibraryField label="Name" htmlFor="role-name">
          <Input id="role-name" value={r.name} onChange={(e) => setR({ ...r, name: e.target.value })} required />
        </LibraryField>
        <LibraryField label="Goal" htmlFor="role-goal">
          <Input id="role-goal" value={r.goal} onChange={(e) => setR({ ...r, goal: e.target.value })} />
        </LibraryField>
        <LibraryField label="Instructions" htmlFor="role-instructions">
          <Textarea id="role-instructions" value={r.instructions} onChange={(e) => setR({ ...r, instructions: e.target.value })} rows={8} />
        </LibraryField>
        <LibraryField label="Required outputs (one pattern per line)" htmlFor="role-outputs">
          <Textarea id="role-outputs" value={outputs} onChange={(e) => setOutputs(e.target.value)} rows={3} placeholder="script.md" />
        </LibraryField>
        <fieldset className="grid gap-2">
          <legend className="mb-1 text-sm font-medium">Skill</legend>
          <div className="grid gap-2 sm:grid-cols-2">
            {skills.map((s) => (
              <Label key={s.name} title={s.description} className="cursor-pointer rounded-md border p-2 font-normal">
                <Checkbox
                  checked={chosen.includes(s.name)}
                  onCheckedChange={(v) => setR({ ...r, skills: v === true ? [...chosen, s.name] : chosen.filter((x) => x !== s.name) })}
                />
                {s.name}
              </Label>
            ))}
          </div>
          {skills.length === 0 && <span className="text-sm text-muted-foreground">No skills yet.</span>}
        </fieldset>
        <LibraryField label="Default profile">
          <LibrarySelect
            value={r.defaultProfileId}
            onChange={(v) => setR({ ...r, defaultProfileId: v })}
            emptyLabel="(choose when creating a production)"
            options={profiles.map((p) => ({ value: p.id, label: `${p.name} (${p.model || "default"})` }))}
            ariaLabel="Default profile"
          />
        </LibraryField>
        {!isNew && r.inUse && <p className="text-sm text-muted-foreground">This role is used by a team, so it can't be deleted.</p>}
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
            disabled={r.inUse}
            title={r.inUse ? "Used by a team" : ""}
          >
            Delete
          </Button>
        )}
      </SheetFooter>
      <ConfirmDialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        title={`Delete role ${role.name}?`}
        description="A deleted role can't be restored."
        confirmLabel="Delete"
        destructive
        onConfirm={remove}
      />
    </form>
  )
}

export default function Roles() {
  const [roles, setRoles] = useState<RoleInfo[]>([])
  const [skills, setSkills] = useState<SkillSummary[]>([])
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [error, setError] = useState("")
  const [loaded, setLoaded] = useState(false)
  // `editing` stays set while the Sheet slides out, so its content doesn't go blank;
  // `editSeq` remounts the editor for every open.
  const [editing, setEditing] = useState<RoleInfo | null>(null)
  const [sheetOpen, setSheetOpen] = useState(false)
  const [editSeq, setEditSeq] = useState(0)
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
    } finally {
      setLoaded(true)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])

  const openEditor = (r: RoleInfo, fresh: boolean) => {
    setEditing(r)
    setIsNew(fresh)
    setEditSeq((n) => n + 1)
    setSheetOpen(true)
  }
  const startNew = () => openEditor({ ...EMPTY }, true)

  return (
    <div data-ui>
      <PageHeader
        title="Roles"
        description="Roles used by the stages in team flows."
        actions={
          <Button onClick={startNew}>
            <PlusIcon /> New role
          </Button>
        }
      />
      {error && (
        <Alert variant="destructive" className="mb-4">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      {!loaded ? (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-28 rounded-xl" />
          ))}
        </div>
      ) : roles.length === 0 ? (
        <EmptyState
          icon={IdCardIcon}
          title="No roles yet"
          description="Create your first role to use in a team flow."
          action={
            <Button onClick={startNew}>
              <PlusIcon /> New role
            </Button>
          }
        />
      ) : (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {roles.map((r) => (
            <Card
              key={r.id}
              role="button"
              tabIndex={0}
              aria-label={`Edit role ${r.name}`}
              className="cursor-pointer py-4 transition-colors hover:bg-accent/40 focus-visible:ring-2 focus-visible:ring-ring"
              onClick={() => openEditor(r, false)}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === " ") {
                  e.preventDefault()
                  openEditor(r, false)
                }
              }}
            >
              <CardContent className="flex gap-3 px-4">
                <AgentAvatar name={r.name} />
                <div className="min-w-0 flex-1 space-y-2">
                  <div>
                    <div className="truncate font-medium" title={r.name}>
                      {r.name}
                    </div>
                    <p className="line-clamp-2 text-sm text-muted-foreground">{r.goal || "No goal"}</p>
                  </div>
                  <div className="flex flex-wrap gap-1">
                    {(r.skills ?? []).map((s) => (
                      <Badge key={s} variant="secondary">
                        {s}
                      </Badge>
                    ))}
                    {(r.skills ?? []).length === 0 && <span className="text-xs text-muted-foreground">no skills</span>}
                    {r.inUse && <Badge variant="outline">used by a team</Badge>}
                  </div>
                </div>
              </CardContent>
            </Card>
          ))}
        </div>
      )}
      <Sheet open={sheetOpen} onOpenChange={setSheetOpen}>
        <SheetContent data-ui className="w-[560px] gap-0 sm:max-w-[560px]">
          {editing && (
            <RoleEditor
              key={editSeq}
              role={editing}
              isNew={isNew}
              skills={skills}
              profiles={profiles}
              existingIds={roles.map((x) => x.id)}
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
