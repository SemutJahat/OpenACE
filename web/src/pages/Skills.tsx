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
name: nama-skill
description: Satu kalimat tentang kapan skill ini dipakai.
---

# Judul skill

Tulis langkah-langkah praktisnya di sini.
`

const NAME_RE = /^name:\s*(.+)$/m

const originLabel = (s: SkillSummary) => (s.builtin && !s.edited ? "bawaan" : s.builtin ? "diubah" : "buatan sendiri")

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
      toast.error(`Gagal membuka skill: ${(e as Error).message}`)
    }
  }

  /** Menjalankan aksi, memberi toast, dan memuat ulang daftar; melempar ulang kalau gagal. */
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
      if (!name) throw new Error("Frontmatter harus berisi name.")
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
    }, "Skill disimpan.").catch(() => {})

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
        title="Skill"
        description="Panduan SKILL.md yang bisa dipasang ke peran."
        actions={
          <>
            <Button variant="outline" onClick={() => setImporting(true)}>
              <DownloadIcon /> Impor
            </Button>
            <Button onClick={startNew}>
              <PlusIcon /> Skill baru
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
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-24 rounded-xl" />
          ))}
        </div>
      ) : skills.length === 0 ? (
        <EmptyState
          icon={LightningBoltIcon}
          title="Belum ada skill"
          description="Buat skill baru atau impor dari folder."
          action={
            <Button onClick={startNew}>
              <PlusIcon /> Skill baru
            </Button>
          }
        />
      ) : (
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {skills.map((s) => (
            <Card
              key={s.name}
              role="button"
              tabIndex={0}
              aria-label={`Ubah skill ${s.name}`}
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
                  <span className="min-w-0 flex-1 truncate font-medium">{s.name}</span>
                  <Badge variant={s.builtin && !s.edited ? "outline" : "secondary"}>{originLabel(s)}</Badge>
                </div>
                <p className="line-clamp-2 text-sm text-muted-foreground">{s.description}</p>
              </CardContent>
            </Card>
          ))}
        </div>
      )}

      <Sheet open={sheetOpen} onOpenChange={(o) => !o && close()}>
        <SheetContent data-ui className="w-[720px] gap-0 sm:max-w-[720px]">
          <SheetHeader>
            <SheetTitle>{isNew ? "Skill baru" : current?.name}</SheetTitle>
            <SheetDescription>{isNew ? "Tulis SKILL.md dengan frontmatter name dan description." : "Ubah isi SKILL.md."}</SheetDescription>
          </SheetHeader>
          <div className="flex-1 overflow-y-auto px-4 pb-4">
            <Textarea
              aria-label="Isi SKILL.md"
              className="h-full min-h-[420px] font-mono text-xs"
              value={content}
              onChange={(e) => setContent(e.target.value)}
              spellCheck={false}
            />
          </div>
          <SheetFooter className="flex-row border-t">
            <Button onClick={save} disabled={busy}>
              Simpan
            </Button>
            <Button variant="outline" onClick={close}>
              Tutup
            </Button>
            {!isNew && current?.builtin && (
              <Button variant="outline" className="ml-auto" onClick={() => setConfirmReset(true)} disabled={busy}>
                Kembalikan ke bawaan
              </Button>
            )}
            {!isNew && current && !current.builtin && (
              <Button variant="destructive" className="ml-auto" onClick={() => setConfirmDelete(true)} disabled={busy}>
                Hapus
              </Button>
            )}
          </SheetFooter>
        </SheetContent>
      </Sheet>

      <ConfirmDialog
        open={confirmReset}
        onOpenChange={setConfirmReset}
        title={`Kembalikan ${current?.name ?? "skill"} ke bawaan?`}
        description="Perubahanmu pada skill ini akan hilang."
        confirmLabel="Kembalikan"
        onConfirm={() =>
          act(async () => {
            if (!current) return
            await resetSkill(current.name)
            await open(current.name)
          }, "Dikembalikan ke bawaan.")
        }
      />
      <ConfirmDialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        title={`Hapus skill ${current?.name ?? ""}?`}
        description="Skill yang dihapus tidak bisa dikembalikan."
        confirmLabel="Hapus"
        destructive
        onConfirm={() =>
          act(async () => {
            if (!current) return
            await deleteSkill(current.name)
            close()
          }, "Skill dihapus.")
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
              }, "Skill diimpor.").catch(() => {})
            }}
          >
            <DialogHeader>
              <DialogTitle>Impor skill</DialogTitle>
              <DialogDescription>Impor dari folder yang berisi SKILL.md.</DialogDescription>
            </DialogHeader>
            <LibraryField label="Impor dari folder (path absolut)" htmlFor="skill-dir">
              <Input id="skill-dir" value={dir} onChange={(e) => setDir(e.target.value)} placeholder="/Users/saya/skills/nama-skill" required />
            </LibraryField>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setImporting(false)}>
                Batal
              </Button>
              <Button type="submit" disabled={busy}>
                Impor
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
