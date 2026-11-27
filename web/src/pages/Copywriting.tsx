import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { FileTextIcon, MagnifyingGlassIcon, PlusIcon } from "@radix-ui/react-icons"
import { deleteCopywriting, getCopywriting, listCopywritings, safeHref, updateCopywriting, type Copywriting } from "../api"
import { isInsideTerminal } from "../sheetGuards"
import { useEvents } from "../useEvents"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { EmptyState } from "@/components/app/EmptyState"
import { PageHeader } from "@/components/app/PageHeader"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Textarea } from "@/components/ui/textarea"
import GenerateDialog from "../components/masterdata/GenerateDialog"
import JobStrip from "../components/masterdata/JobStrip"

const fmtDate = (iso: string) => {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? "" : d.toLocaleDateString("en-US", { day: "numeric", month: "short", year: "numeric" })
}

function Detail({ id, onClose, onChanged }: { id: string; onClose: () => void; onChanged: () => void }) {
  const [item, setItem] = useState<Copywriting | null>(null)
  const [error, setError] = useState("")
  const [name, setName] = useState("")
  const [format, setFormat] = useState("")
  const [saving, setSaving] = useState(false)
  const [confirm, setConfirm] = useState(false)

  useEffect(() => {
    let live = true
    getCopywriting(id)
      .then((c) => {
        if (!live) return
        setItem(c)
        setName(c.name)
        setFormat(c.format ?? "")
      })
      .catch((e) => live && setError((e as Error).message))
    return () => {
      live = false
    }
  }, [id])

  async function save() {
    setSaving(true)
    try {
      const c = await updateCopywriting(id, { name: name.trim(), format })
      setItem(c)
      toast.success("Format saved")
      onChanged()
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setSaving(false)
    }
  }

  const href = safeHref(item?.source.url)
  return (
    <>
      <SheetHeader className="gap-1 border-b p-4 pr-12">
        <SheetTitle className="truncate text-lg">{item?.name ?? "Copywriting"}</SheetTitle>
        <SheetDescription>{item ? `${item.source.platform} · ${item.signature.hookType}` : "Loading..."}</SheetDescription>
      </SheetHeader>
      <div className="min-h-0 flex-1 overflow-y-auto p-4">
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        {!item && !error && <Skeleton className="h-40 w-full" />}
        {item && (
          <Tabs defaultValue="format">
            <TabsList>
              <TabsTrigger value="format">Format</TabsTrigger>
              <TabsTrigger value="transkrip">Transcript</TabsTrigger>
              <TabsTrigger value="sumber">Source</TabsTrigger>
            </TabsList>
            <TabsContent value="format" className="mt-4 grid gap-3">
              <div className="grid gap-2">
                <Label htmlFor="cw-name">Name</Label>
                <Input id="cw-name" value={name} onChange={(e) => setName(e.target.value)} />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="cw-format">Format</Label>
                <Textarea id="cw-format" value={format} onChange={(e) => setFormat(e.target.value)} rows={16} className="font-mono text-sm" />
              </div>
              <div className="flex justify-between gap-2">
                <Button variant="destructive" onClick={() => setConfirm(true)}>
                  Delete
                </Button>
                <Button disabled={saving || !name.trim()} onClick={save}>
                  {saving ? "Saving..." : "Save"}
                </Button>
              </div>
            </TabsContent>
            <TabsContent value="transkrip" className="mt-4">
              <pre className="max-h-[60vh] overflow-auto whitespace-pre-wrap rounded-md border bg-muted/40 p-3 text-sm">
                {item.transcript || "No transcript."}
              </pre>
            </TabsContent>
            <TabsContent value="sumber" className="mt-4 grid gap-2 text-sm">
              <div>
                <span className="text-muted-foreground">Link: </span>
                {href ? (
                  <a href={href} target="_blank" rel="noopener noreferrer" className="break-all underline">
                    {item.source.url}
                  </a>
                ) : (
                  <span className="break-all">{item.source.url || "-"}</span>
                )}
              </div>
              <div>
                <span className="text-muted-foreground">Creator: </span>
                {item.source.creator || "-"}
              </div>
              <div>
                <span className="text-muted-foreground">Title: </span>
                {item.source.title || "-"}
              </div>
              <div>
                <span className="text-muted-foreground">Job: </span>
                {item.productionExists ? item.productionId : "job not available"}
              </div>
            </TabsContent>
          </Tabs>
        )}
      </div>
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title="Delete this copywriting?"
        description={`"${item?.name ?? ""}" will be permanently deleted.`}
        confirmLabel="Delete"
        destructive
        onConfirm={async () => {
          try {
            await deleteCopywriting(id)
          } catch (e) {
            toast.error((e as Error).message)
            throw e
          }
          toast.success("Copywriting deleted")
          onChanged()
          onClose()
        }}
      />
    </>
  )
}

export default function CopywritingPage() {
  const [items, setItems] = useState<Copywriting[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState("")
  const [search, setSearch] = useState("")
  const [q, setQ] = useState("")
  const [selected, setSelected] = useState("")
  const [sheetOpen, setSheetOpen] = useState(false)
  const [generate, setGenerate] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const evTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)

  useEffect(() => {
    const t = setTimeout(() => setQ(search.trim()), 300)
    return () => clearTimeout(t)
  }, [search])

  const load = useCallback(async () => {
    try {
      setItems((await listCopywritings(q || undefined)) ?? [])
      setError("")
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setLoading(false)
    }
  }, [q])

  useEffect(() => {
    load()
  }, [load])
  useEffect(
    () => () => {
      clearTimeout(timer.current)
      clearTimeout(evTimer.current)
    },
    [],
  )

  useEvents((m) => {
    if (m.type !== "copywriting") return
    clearTimeout(evTimer.current)
    evTimer.current = setTimeout(load, 500)
  }, load)

  const open = (id: string) => {
    setSelected(id)
    setSheetOpen(true)
  }
  const close = () => {
    setSheetOpen(false)
    clearTimeout(timer.current)
    timer.current = setTimeout(() => setSelected(""), 320)
  }

  return (
    <div data-ui className="mx-auto max-w-6xl">
      <PageHeader
        title="Copywriting"
        description="Copywriting formats from viral videos, ready to reuse."
        actions={
          <>
            <div className="relative min-w-48 flex-1 sm:min-w-0 sm:flex-none">
              <MagnifyingGlassIcon className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
              <Input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Search copywriting"
                aria-label="Search copywriting"
                className="w-full pl-8 sm:w-56"
              />
            </div>
            <Button onClick={() => setGenerate(true)}>
              <PlusIcon />
              Generate
            </Button>
          </>
        }
      />
      <JobStrip kind="copywriting" />
      {error && (
        <Alert variant="destructive" className="mb-4">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      {loading && (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3" aria-busy="true">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-28 rounded-xl" />
          ))}
        </div>
      )}
      {!loading && items.length === 0 && !error && (
        <EmptyState
          icon={FileTextIcon}
          title={q ? "No matches" : "No copywriting yet"}
          description={q ? "Try a different keyword." : "Paste a few viral video links and an agent will work out their copywriting format."}
          action={
            !q && (
              <Button onClick={() => setGenerate(true)}>
                <PlusIcon />
                Generate
              </Button>
            )
          }
        />
      )}
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
        {items.map((c) => (
          <Card key={c.id} className="min-w-0 gap-0 p-0">
            <button
              type="button"
              onClick={() => open(c.id)}
              className="grid min-w-0 gap-1 rounded-xl p-4 text-left hover:bg-accent/40 focus-visible:outline-2 focus-visible:outline-ring"
            >
              <span className="truncate font-medium" title={c.name}>
                {c.name}
              </span>
              <span className="truncate text-sm text-muted-foreground">
                {[c.source.platform, c.source.creator].filter(Boolean).join(" · ")}
              </span>
              <span className="truncate text-sm">{c.signature.hookType}</span>
              <span className="text-xs text-muted-foreground">{fmtDate(c.createdAt)}</span>
            </button>
          </Card>
        ))}
      </div>
      <Sheet open={sheetOpen} onOpenChange={(o) => !o && close()}>
        <SheetContent
          data-ui
          className="w-full gap-0 p-0 sm:max-w-2xl"
          onEscapeKeyDown={(e) => {
            if (isInsideTerminal(e.target)) e.preventDefault()
          }}
        >
          {selected && <Detail key={selected} id={selected} onClose={close} onChanged={load} />}
        </SheetContent>
      </Sheet>
      <GenerateDialog kind="copywriting" open={generate} onOpenChange={setGenerate} onStarted={() => {}} />
    </div>
  )
}
