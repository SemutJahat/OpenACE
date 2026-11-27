import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import { BlendingModeIcon, MagnifyingGlassIcon, PlusIcon } from "@radix-ui/react-icons"
import {
  deleteVisualStyle,
  getVisualStyle,
  getVisualTaxonomy,
  listVisualStyles,
  safeHref,
  updateVisualStyle,
  visualFrameURL,
  type VisualStyle,
  type VisualTaxonomy,
} from "../api"
import { isInsideTerminal } from "../sheetGuards"
import { useEvents } from "../useEvents"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { EmptyState } from "@/components/app/EmptyState"
import { PageHeader } from "@/components/app/PageHeader"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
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

const HEX = /^#[0-9a-fA-F]{3,8}$/

function Signature({ s }: { s: VisualStyle["signature"] }) {
  const palette = (s?.palette ?? []).filter((h) => HEX.test(h))
  return (
    <div className="grid gap-2 rounded-md border bg-muted/40 p-3 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-muted-foreground">Palette:</span>
        {palette.length === 0 && <span>-</span>}
        {palette.map((h, i) => (
          <span key={`${h}-${i}`} className="flex items-center gap-1 text-xs">
            <span className="size-5 rounded border" style={{ backgroundColor: h }} aria-hidden />
            {h}
          </span>
        ))}
      </div>
      <div>
        <span className="text-muted-foreground">Typography: </span>
        {s?.typography || "-"}
      </div>
      <div>
        <span className="text-muted-foreground">Pacing: </span>
        {s?.pacing || "-"}
      </div>
      <div>
        <span className="text-muted-foreground">Camera: </span>
        {s?.camera || "-"}
      </div>
    </div>
  )
}

function Detail({ id, onClose, onChanged }: { id: string; onClose: () => void; onChanged: () => void }) {
  const [item, setItem] = useState<VisualStyle | null>(null)
  const [error, setError] = useState("")
  const [name, setName] = useState("")
  const [summary, setSummary] = useState("")
  const [style, setStyle] = useState("")
  const [saving, setSaving] = useState(false)
  const [confirm, setConfirm] = useState(false)

  useEffect(() => {
    let live = true
    getVisualStyle(id)
      .then((v) => {
        if (!live) return
        setItem(v)
        setName(v.name)
        setSummary(v.summary ?? "")
        setStyle(v.style ?? "")
      })
      .catch((e) => live && setError((e as Error).message))
    return () => {
      live = false
    }
  }, [id])

  async function save() {
    setSaving(true)
    try {
      const v = await updateVisualStyle(id, { name: name.trim(), summary, style })
      setItem(v)
      toast.success("Style saved")
      onChanged()
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      <SheetHeader className="gap-1 border-b p-4 pr-12">
        <SheetTitle className="truncate text-lg">{item?.name ?? "Visual style"}</SheetTitle>
        <SheetDescription>{item ? `${item.family} · ${item.artStyle}` : "Loading..."}</SheetDescription>
      </SheetHeader>
      <div className="min-h-0 flex-1 overflow-y-auto p-4">
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        {!item && !error && <Skeleton className="h-40 w-full" />}
        {item && (
          <Tabs defaultValue="gaya">
            <TabsList>
              <TabsTrigger value="gaya">Style</TabsTrigger>
              <TabsTrigger value="frame">Frame</TabsTrigger>
              <TabsTrigger value="sumber">Sources</TabsTrigger>
            </TabsList>
            <TabsContent value="gaya" className="mt-4 grid gap-3">
              <Signature s={item.signature} />
              <div className="grid gap-2">
                <Label htmlFor="vs-name">Name</Label>
                <Input id="vs-name" value={name} onChange={(e) => setName(e.target.value)} />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="vs-summary">Summary</Label>
                <Textarea id="vs-summary" value={summary} onChange={(e) => setSummary(e.target.value)} rows={3} />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="vs-style">Style</Label>
                <Textarea id="vs-style" value={style} onChange={(e) => setStyle(e.target.value)} rows={14} className="font-mono text-sm" />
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
            <TabsContent value="frame" className="mt-4">
              {item.frames.length === 0 ? (
                <p className="text-sm text-muted-foreground">No frames.</p>
              ) : (
                <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4">
                  {item.frames.map((f) => (
                    <a
                      key={f}
                      href={visualFrameURL(item.id, f)}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="block overflow-hidden rounded-md border focus-visible:outline-2 focus-visible:outline-ring"
                    >
                      <img
                        src={visualFrameURL(item.id, f)}
                        alt={`Frame ${f}`}
                        loading="lazy"
                        className="aspect-[9/16] w-full object-cover"
                      />
                    </a>
                  ))}
                </div>
              )}
            </TabsContent>
            <TabsContent value="sumber" className="mt-4 grid gap-4 text-sm">
              {item.sources.length === 0 && <p className="text-muted-foreground">No sources.</p>}
              {item.sources.map((s, i) => {
                const href = safeHref(s.url)
                return (
                  <div key={`${s.key}-${i}`} className="grid gap-1 rounded-md border p-3">
                    <div className="font-medium">{s.title || s.key}</div>
                    <div>
                      <span className="text-muted-foreground">Link: </span>
                      {href ? (
                        <a href={href} target="_blank" rel="noopener noreferrer" className="break-all underline">
                          {s.url}
                        </a>
                      ) : (
                        <span className="break-all">{s.url || "-"}</span>
                      )}
                    </div>
                    <div>
                      <span className="text-muted-foreground">Creator: </span>
                      {[s.platform, s.creator].filter(Boolean).join(" · ") || "-"}
                    </div>
                  </div>
                )
              })}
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
        title="Delete this visual style?"
        description={`"${item?.name ?? ""}" and its frames will be permanently deleted.`}
        confirmLabel="Delete"
        destructive
        onConfirm={async () => {
          try {
            await deleteVisualStyle(id)
          } catch (e) {
            toast.error((e as Error).message)
            throw e
          }
          toast.success("Visual style deleted")
          onChanged()
          onClose()
        }}
      />
    </>
  )
}

const chip = (active: boolean) =>
  `rounded-full border px-3 py-1 text-sm transition-colors focus-visible:outline-2 focus-visible:outline-ring ${
    active ? "border-primary bg-primary text-primary-foreground" : "hover:bg-accent"
  }`

export default function VisualPage() {
  const [items, setItems] = useState<VisualStyle[]>([])
  const [taxonomy, setTaxonomy] = useState<VisualTaxonomy | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState("")
  const [search, setSearch] = useState("")
  const [q, setQ] = useState("")
  const [family, setFamily] = useState("")
  const [artStyle, setArtStyle] = useState("")
  const [selected, setSelected] = useState("")
  const [sheetOpen, setSheetOpen] = useState(false)
  const [generate, setGenerate] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const evTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const seq = useRef(0)

  useEffect(() => {
    const t = setTimeout(() => setQ(search.trim()), 300)
    return () => clearTimeout(t)
  }, [search])

  useEffect(() => {
    getVisualTaxonomy()
      .then(setTaxonomy)
      .catch(() => {})
  }, [])

  const load = useCallback(async () => {
    const n = ++seq.current
    try {
      const list = (await listVisualStyles(q || undefined, family || undefined)) ?? []
      if (n !== seq.current) return
      setItems(list)
      setError("")
    } catch (e) {
      if (n === seq.current) setError((e as Error).message)
    } finally {
      if (n === seq.current) setLoading(false)
    }
  }, [q, family])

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
    if (m.type !== "visualStyle") return
    clearTimeout(evTimer.current)
    evTimer.current = setTimeout(load, 500)
  }, load)

  const artStyles = useMemo(() => taxonomy?.families.find((f) => f.name === family)?.artStyles ?? [], [taxonomy, family])
  const shown = useMemo(
    () => (artStyle ? items.filter((v) => v.artStyle.toLowerCase() === artStyle.toLowerCase()) : items),
    [items, artStyle],
  )
  const filtered = !!(q || family || artStyle)

  const pickFamily = (f: string) => {
    setFamily(f)
    setArtStyle("")
  }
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
        title="Visual"
        description="Visual styles from viral videos, ready to reuse."
        actions={
          <>
            <div className="relative min-w-48 flex-1 sm:min-w-0 sm:flex-none">
              <MagnifyingGlassIcon className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
              <Input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Search visual styles"
                aria-label="Search visual styles"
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
      <JobStrip kind="visual" />
      <div className="mb-4 grid gap-2">
        <div className="flex flex-wrap gap-2" role="group" aria-label="Filter by family">
          <button type="button" aria-pressed={family === ""} className={chip(family === "")} onClick={() => pickFamily("")}>
            All
          </button>
          {(taxonomy?.families ?? []).map((f) => (
            <button key={f.name} type="button" aria-pressed={family === f.name} className={chip(family === f.name)} onClick={() => pickFamily(f.name)}>
              {f.name}
            </button>
          ))}
        </div>
        {artStyles.length > 0 && (
          <div className="flex flex-wrap gap-2" role="group" aria-label="Filter by art style">
            {artStyles.map((a) => (
              <button
                key={a}
                type="button"
                aria-pressed={artStyle === a}
                className={chip(artStyle === a)}
                onClick={() => setArtStyle(artStyle === a ? "" : a)}
              >
                {a}
              </button>
            ))}
          </div>
        )}
      </div>
      {error && (
        <Alert variant="destructive" className="mb-4">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      {loading && (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3" aria-busy="true">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-56 rounded-xl" />
          ))}
        </div>
      )}
      {!loading && shown.length === 0 && !error && (
        <EmptyState
          icon={BlendingModeIcon}
          title={filtered ? "No matches" : "No visual styles yet"}
          description={filtered ? "Try a different filter or keyword." : "Paste a few video links and an agent will work out their visual style."}
          action={
            !filtered && (
              <Button onClick={() => setGenerate(true)}>
                <PlusIcon />
                Generate
              </Button>
            )
          }
        />
      )}
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
        {shown.map((v) => (
          <Card key={v.id} className="min-w-0 gap-0 overflow-hidden p-0">
            <button
              type="button"
              onClick={() => open(v.id)}
              className="grid min-w-0 gap-2 rounded-xl p-3 text-left hover:bg-accent/40 focus-visible:outline-2 focus-visible:outline-ring"
            >
              {v.frames.length > 0 && (
                <div className="grid grid-cols-4 gap-1">
                  {v.frames.slice(0, 4).map((f) => (
                    <img
                      key={f}
                      src={visualFrameURL(v.id, f)}
                      alt=""
                      loading="lazy"
                      className="aspect-[9/16] w-full rounded object-cover"
                    />
                  ))}
                </div>
              )}
              <span className="truncate font-medium" title={v.name}>
                {v.name}
              </span>
              {v.summary && <span className="line-clamp-2 text-sm text-muted-foreground">{v.summary}</span>}
              <div className="flex flex-wrap gap-1">
                <Badge variant="secondary">{v.family}</Badge>
                <Badge variant="outline">{v.artStyle}</Badge>
              </div>
            </button>
          </Card>
        ))}
      </div>
      <Sheet open={sheetOpen} onOpenChange={(o) => !o && close()}>
        <SheetContent
          data-ui
          className="w-full gap-0 p-0 sm:max-w-3xl"
          onEscapeKeyDown={(e) => {
            if (isInsideTerminal(e.target)) e.preventDefault()
          }}
        >
          {selected && <Detail key={selected} id={selected} onClose={close} onChanged={load} />}
        </SheetContent>
      </Sheet>
      <GenerateDialog kind="visual" open={generate} onOpenChange={setGenerate} onStarted={() => {}} />
    </div>
  )
}
