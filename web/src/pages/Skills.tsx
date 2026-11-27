import { useCallback, useEffect, useState } from "react"
import { DownloadIcon, LightningBoltIcon, PlusIcon } from "@radix-ui/react-icons"
import { toast } from "sonner"
import { newId } from "../ids"
import { deleteSkill, getSkill, importSkill, listSkills, resetSkill, saveSkill, type SkillDetail, type SkillSummary } from "../api"
import { PageHeader } from "@/components/app/PageHeader"
import { EmptyState } from "@/components/app/EmptyState"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import { LibraryField } from "@/components/libraryFields"

const NEW_TEMPLATE = `---
name: skill-name
description: One sentence about when this skill is used.
---

# Skill title

Write the practical steps here.
`

const NAME_RE = /^name:\s*(.+)$/m

const originLabel = (s: SkillSummary) => (s.builtin && !s.edited ? "built-in" : s.builtin ? "edited" : "custom")

export default function Skills() {
  const [skills, setSkills] = useState<SkillSummary[]>([])
  const [error, setError] = useState("")
  const [loaded, setLoaded] = useState(false)
  const [current, setCurrent] = useState<SkillDetail | null>(null)
  const [isNew, setIsNew] = useState(false)
  // Separate from `current`/`isNew`, which stay set while the Sheet slides out so it doesn't go blank.
  const [sheetOpen, setSheetOpen] = useState(false)
  const [content, setContent] = useState("")
  const [dir, setDir] = useState("")
  const [importing, setImporting] = useState(false)
  const [busy, setBusy] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [confirmReset, setConfirmReset] = useState(false)

  const load = useCallback(async () => {
    try {
      setSkills((await listSkills()) ?? [])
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

  async function open(name: string) {
    try {
      const d = await getSkill(name)
      setCurrent(d)
      setContent(d.content)
      setIsNew(false)
      setSheetOpen(true)
    } catch (e) {
      toast.error(`Couldn't open skill: ${(e as Error).message}`)
    }
  }

  /** Runs the action, shows a toast and reloads the list; rethrows on failure. */
  async function act(fn: () => Promise<void>, ok: string) {
    setBusy(true)
    try {
      await fn()
      toast.success(ok)
      await load()
    } catch (e) {
      toast.error((e as Error).message)
      throw e
    } finally {
      setBusy(false)
    }
  }

  const save = () =>
    act(async () => {
      const name = isNew ? content.match(NAME_RE)?.[1]?.trim() : current?.name
      if (!name) throw new Error("The frontmatter must include a name.")
      if (isNew) {
        const n = newId(name, skills.map((x) => x.name), false)
        if (n.error) throw new Error(n.error)
      }
      await saveSkill(name, content)
      if (isNew) {
        setIsNew(false)
        setCurrent(await getSkill(name))
      } else if (current) {
        setCurrent(await getSkill(current.name))
      }
    }, "Skill saved.").catch(() => {})

  const startNew = () => {
    setCurrent(null)
    setIsNew(true)
    setContent(NEW_TEMPLATE)
    setSheetOpen(true)
  }
  const close = () => setSheetOpen(false)

  return (
    <div data-ui>
      <PageHeader
        title="Skills"
        description="SKILL.md guides you can attach to roles."
        actions={
          <>
            <Button variant="outline" onClick={() => setImporting(true)}>
              <DownloadIcon /> Import
            </Button>
            <Button onClick={startNew}>
              <PlusIcon /> New skill
            </Button>
          </>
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
            <Skeleton key={i} className="h-24 rounded-xl" />
          ))}
        </div>
      ) : skills.length === 0 ? (
        <EmptyState
          icon={LightningBoltIcon}
          title="No skills yet"
          description="Create a new skill or import one from a folder."
          action={
            <Button onClick={startNew}>
              <PlusIcon /> New skill
            </Button>
          }
        />
      ) : (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {skills.map((s) => (
            <Card
              key={s.name}
              role="button"
              tabIndex={0}
              aria-label={`Edit skill ${s.name}`}
              className="cursor-pointer py-4 transition-colors hover:bg-accent/40 focus-visible:ring-2 focus-visible:ring-ring"
              onClick={() => open(s.name)}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === " ") {
                  e.preventDefault()
                  open(s.name)
                }
              }}
            >
              <CardContent className="space-y-2 px-4">
                <div className="flex items-center gap-2">
                  <span className="min-w-0 flex-1 truncate font-medium" title={s.name}>
                    {s.name}
                  </span>
                  <Badge variant={s.builtin && !s.edited ? "outline" : "secondary"}>{originLabel(s)}</Badge>
                </div>
                <p className="line-clamp-2 text-sm text-muted-foreground">{s.description}</p>
              </CardContent>
            </Card>
          ))}
        </div>
      )}

      <Sheet open={sheetOpen} onOpenChange={(o) => !o && close()}>
        <SheetContent data-ui className="w-full gap-0 sm:max-w-[720px]">
          <SheetHeader>
            <SheetTitle>{isNew ? "New skill" : current?.name}</SheetTitle>
            <SheetDescription>{isNew ? "Write a SKILL.md with name and description frontmatter." : "Edit the SKILL.md contents."}</SheetDescription>
          </SheetHeader>
          <div className="flex-1 overflow-y-auto px-4 pb-4">
            <Textarea
              aria-label="SKILL.md contents"
              className="h-full min-h-[420px] font-mono text-xs"
              value={content}
              onChange={(e) => setContent(e.target.value)}
              spellCheck={false}
            />
          </div>
          <SheetFooter className="flex-row border-t">
            <Button onClick={save} disabled={busy}>
              Save
            </Button>
            <Button variant="outline" onClick={close}>
              Close
            </Button>
            {!isNew && current?.builtin && (
              <Button variant="outline" className="ml-auto" onClick={() => setConfirmReset(true)} disabled={busy}>
                Restore built-in version
              </Button>
            )}
            {!isNew && current && !current.builtin && (
              <Button variant="destructive" className="ml-auto" onClick={() => setConfirmDelete(true)} disabled={busy}>
                Delete
              </Button>
            )}
          </SheetFooter>
        </SheetContent>
      </Sheet>

      <ConfirmDialog
        open={confirmReset}
        onOpenChange={setConfirmReset}
        title={`Restore the built-in version of ${current?.name ?? "this skill"}?`}
        description="Your changes to this skill will be lost."
        confirmLabel="Restore"
        onConfirm={() =>
          act(async () => {
            if (!current) return
            await resetSkill(current.name)
            await open(current.name)
          }, "Restored the built-in version.")
        }
      />
      <ConfirmDialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        title={`Delete skill ${current?.name ?? ""}?`}
        description="A deleted skill can't be restored."
        confirmLabel="Delete"
        destructive
        onConfirm={() =>
          act(async () => {
            if (!current) return
            await deleteSkill(current.name)
            close()
          }, "Skill deleted.")
        }
      />

      <Dialog open={importing} onOpenChange={setImporting}>
        <DialogContent data-ui>
          <form
            className="grid gap-4"
            onSubmit={(e) => {
              e.preventDefault()
              act(async () => {
                await importSkill(dir)
                setDir("")
                setImporting(false)
              }, "Skill imported.").catch(() => {})
            }}
          >
            <DialogHeader>
              <DialogTitle>Import skill</DialogTitle>
              <DialogDescription>Import from a folder that contains a SKILL.md.</DialogDescription>
            </DialogHeader>
            <LibraryField label="Import from folder (absolute path)" htmlFor="skill-dir">
              <Input id="skill-dir" value={dir} onChange={(e) => setDir(e.target.value)} placeholder="/Users/me/skills/skill-name" required />
            </LibraryField>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setImporting(false)}>
                Cancel
              </Button>
              <Button type="submit" disabled={busy}>
                Import
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
